# T08 · 上手体验包

> 分支：`t08-onboarding`　基线：`main`（含 P3/P4/P5/T06）

目标是把“知道 tracekit 能查日志”变成“5 分钟内自己跑出一条排障命令”。交付三块：

1. `example/demo/seed`：确定性、带真实感的数据集生成器。
2. README「快速上手（3 步）」：build → capture → query。
3. README「常见问题 FAQ」：落盘时机、空结果、分段、管道、容量与时间边界。

## 1. 数据集生成器

```bash
go run ./example/demo/seed -dir ./traces -events 2000
```

生成器不启动 HTTP 服务，直接用 `tracekit.Event.MarshalJSON()` 写出与库一致的
NDJSON。每个请求生成一条 trace：

| 事件 | 内容 |
| --- | --- |
| `http.request.start` / `http.request.done` | method/path/peer/status/dur/bytes/ok |
| `cache.get` | key/hit/dur |
| `db.query` | op/table/rows/ok/dur，少量 deadlock |
| `ext.call` | target/ok/dur，少量 timeout |
| `queue.enqueue` / `dequeue` | queue/len/dur |
| `queue.drop` / `queue.retry` | reason/len/attempt，约 12% 请求 |

参数：

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `-dir` | `./traces` | 输出目录 |
| `-events` | `2000` | 目标事件数，最后一个请求可能略超 |
| `-window` | `15m` | 事件分布在 `now-window .. now` |
| `-segment-bytes` | `256 KiB` | 单段字节数，滚动出多个文件 |
| `-seed` | `7` | 固定后输出可复现 |

设计约束：

- **可复现**：同一 `-seed`/`-now`/`-window` 产生逐字节相同的文件（含文件名）。
- **不破坏现场**：只 `os.Create` 自己的 `tracekit-*.ndjson`，从不删除其它
  segment；重复运行会累加，文档建议换目录或显式清理演示目录。
- **不超时间窗**：最后一个请求为子事件预留 100ms，避免生成 `now` 之后的时间戳。
- **有错误路径**：4xx/5xx、queue.drop、DB deadlock、外部 timeout，保证
  `--level warn`、`--kv 'status>=500'`、`--event 'queue.*'` 都有命中。
- **覆盖分段**：默认 256 KiB，约 540 KiB 的 2000 条事件会生成 3 个段，能练习
  `--dir` 跨段合并与 `tail` 轮转。

内部结构：`generate(options)` 是可测试的核心，`main` 只解析 flag、打印摘要和
下一条可复制命令；`Now` 可由测试注入固定时间。

## 2. README 快速上手

新增在 README 最前面的「快速上手（3 步）」：

1. `go build -o ./bin/tracekit ./cmd/tracekit` + `version`
2. `go run ./example/demo/seed -dir ./traces -events 2000`
   （或启动 demo 服务 + curl）
3. `query --last 30m --level warn --format text`、5xx 查询、`stats`、`tail`

同时把原「接入三步」改名为「接入自己的服务（三步）」，删掉重复标题，避免和
“5 分钟上手”混淆。

## 3. FAQ

覆盖 9 个高频问题：

- 查询为空：目录、时间窗、最低级别、event glob、未 flush。
- 落盘时机与 `kill -9`、ring 满丢最旧、`Stats`。
- 多分段命名与读取顺序。
- 重复生成/清理数据的边界。
- `dur` 为纳秒、`--kv 'dur>=5ms'`。
- 多项目目录布局与 `tail --project`。
- stdin 管道与 `-` 唯一输入源。
- 热路径非阻塞、`Dropped`/`LastError`。
- `--since/--until` 闭区间与时间格式。

## 4. 测试

| 测试 | 覆盖 |
| --- | --- |
| `TestGenerateDatasetRealistic` | 事件数/trace 数/分段数、时间窗、事件与级别分布、200/404/500、trace 父子结构、`queue.*` warn 查询 |
| `TestGenerateDatasetDeterministic` | 相同参数下文件名与每行内容逐字节一致 |
| `TestGenerateDatasetKeepsForeignFiles` | 不删除已有 segment |
| `TestGenerateOptionsValidation` | 空目录、非正 events/window/segment、超大 events |

`example/demo/seed` 是普通 `main` 包，随 `go test ./...` 一起执行；无网络、
无外部依赖。

## 5. 兼容性

- 不修改库、CLI、事件 schema；生成器只用公开的 `tracekit.Event`/`MarshalJSON`。
- 新增文件均在 `example/`、README 与本文档中，不影响既有 API。
- `./traces/` 已在 `.gitignore`，快速上手不会污染工作区。
