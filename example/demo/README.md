# tracekit 接入示例：demo 服务

一个只用 stdlib 的 HTTP 服务，演示最小接入面：

```go
tr, _ := tracekit.Init(tracekit.Config{Dir: "./traces"})
defer tr.Close()

ctx, root := tracekit.StartSpanContext(r.Context(), "demo.job")
defer tracekit.EndSpanContext(ctx)
tracekit.EmitSpan(root, tracekit.LevelInfo, "demo.job.start", tracekit.Str("id", id))
```

每个 `/job` 请求产生一条 root span 和 load/compute/save 子 span；`fail=1`
走错误路径（fatal/error 事件 + 500）。事件落盘为 `traces/tracekit-*.ndjson`。

## 运行

```bash
# 本仓库根目录
go run ./example/demo -addr :8080 -dir ./traces
```

另开终端：

```bash
curl -s 'localhost:8080/job?id=42'
curl -s 'localhost:8080/job?id=43&fail=1'
curl -s localhost:8080/healthz
```

## 联调查询工具

```bash
# 汇总
go run ./cmd/tracekit stats --dir ./traces
go run ./cmd/tracekit stats --dir ./traces --by event --top 5 --json

# 实时跟随
go run ./cmd/tracekit tail --dir ./traces -n 0 --level info

# 历史查询：某个 trace / 失败路径
go run ./cmd/tracekit query --dir ./traces --event 'demo.job.*' --since 2026-12-12T00:00:00Z
go run ./cmd/tracekit query --dir ./traces --event 'demo.stage.error'
```

## 接入清单（给其他项目抄）

1. 启动时 `tracekit.Init(Config{Dir: ..., Capacity: 65536})`，退出时 `Close()`。
2. 在模块边界/错误路径/状态迁移处 `Emit` 或 `StartSpanContext`。
3. 热路径只传 `Str/Int/Uint/Bool/Float/Dur` 产生的 `Field`，不要 `interface{}`。
4. 事件名用稳定的 `模块.动作` 形式（如 `queue.enqueue`、`nat.create`），便于 `--event 'queue.*'`。
5. 每个项目 CI 加一条 smoke：启动 → 触发事件 → `Flush` → `query` 断言 ≥1 条。
