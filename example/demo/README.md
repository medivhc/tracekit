# tracekit 接入示例：demo 服务与数据集生成器

`example/demo` 有两个入口，共享同一套事件 schema：

- `example/demo`：只用 stdlib 的 HTTP 服务，演示最小接入面与关键路径埋点。
- `example/demo/seed`：确定性数据集生成器，不启服务也能得到一份带真实感的
  NDJSON，用来练习 `query`/`stats`/`tail` 或写回归测试。

服务端接入只有几行：

```go
tr, _ := tracekit.Init(tracekit.Config{Dir: "./traces"})
defer tr.Close()

ctx, root := tracekit.StartSpanContext(r.Context(), "demo.job")
defer tracekit.EndSpanContext(ctx)
tracekit.EmitSpan(root, tracekit.LevelInfo, "demo.job.start", tracekit.Str("id", id))
```

每个 `/job` 请求产生一条 root span 和 load/compute/save 子 span；`fail=1`
走错误路径（fatal/error 事件 + 500）。事件落盘为 `traces/tracekit-*.ndjson`。

## 方式一：先生成一份演示数据（推荐）

不需要启动服务，几秒钟就能得到可查询的数据：

```bash
# 本仓库根目录
go run ./example/demo/seed -dir ./traces -events 2000
```

生成器默认：

- 约 2000 条事件、280 条 trace，分布在最近 15 分钟；
- 每个请求覆盖 HTTP start/done、cache、DB、外部调用、queue 的
  enqueue/dequeue/drop/retry；
- 含慢调用、4xx/5xx、`queue.drop`、DB deadlock、外部调用 timeout 等路径；
- 按 256 KiB 滚动分段，文件名/字段与库写出的 NDJSON 完全一致；
- 固定 `-seed` 时输出可复现，适合快照测试。

常用参数：

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `-dir` | `./traces` | 输出目录，不存在会创建 |
| `-events` | `2000` | 目标事件数（最后一个请求可能略超） |
| `-window` | `15m` | 事件分布在 `now-window .. now` |
| `-segment-bytes` | `262144` | 单段约多少字节后滚动 |
| `-seed` | `7` | 固定后输出确定 |

生成器只写新的 `tracekit-*.ndjson`，不会删除目录里的其它文件。需要干净数据时
换一个目录（例如 `-dir ./traces-a`）；演示目录也可以先 `rm -rf ./traces`。

## 方式二：启动真实服务

```bash
go run ./example/demo -addr :8080 -dir ./traces
```

另开终端触发请求：

```bash
curl -s 'localhost:8080/job?id=42'
curl -s 'localhost:8080/job?id=43&fail=1'
curl -s localhost:8080/healthz
```

## 联调查询工具

```bash
# 最近告警 / 错误，人类可读
go run ./cmd/tracekit query --dir ./traces --last 30m --level warn --format text

# 某个 trace（从上一步输出里拿 trace=...）
go run ./cmd/tracekit query --dir ./traces --trace 0x9f00000000000031 --format text

# 失败请求与慢查询（默认输出 JSONL，可接 jq）
go run ./cmd/tracekit query --dir ./traces --event 'http.request.done' --kv 'status>=500'
go run ./cmd/tracekit query --dir ./traces --event 'db.query' --kv 'dur>=5ms' | jq -c '{event, kv}'

# 队列丢弃
go run ./cmd/tracekit query --dir ./traces --event 'queue.*' --kv 'reason=backpressure'

# 汇总
go run ./cmd/tracekit stats --dir ./traces
go run ./cmd/tracekit stats --dir ./traces --by event --top 5 --json

# 实时跟随（服务运行时）
go run ./cmd/tracekit tail --dir ./traces -n 0 --level info
```

更多参数见 `go run ./cmd/tracekit query --help`；过滤语法、输出格式和常见问题
见仓库根目录 [README](../../README.md) 的「快速上手」与「常见问题 FAQ」。

## 接入清单（给其他项目抄）

1. 启动时 `tracekit.Init(Config{Dir: ..., Capacity: 65536})`，退出时 `Close()`。
2. 在模块边界/错误路径/状态迁移处 `Emit` 或 `StartSpanContext`。
3. 热路径只传 `Str/Int/Uint/Bool/Float/Dur` 产生的 `Field`，不要 `interface{}`。
4. 事件名用稳定的 `模块.动作` 形式（如 `queue.enqueue`、`nat.create`），便于 `--event 'queue.*'`。
5. 每个项目 CI 加一条 smoke：启动 → 触发事件 → `Flush` → `query` 断言 ≥1 条。
