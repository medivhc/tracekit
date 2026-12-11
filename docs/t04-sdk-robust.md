# T-04 · SDK 易用性与健壮性

> 分支：`t04-sdk-robust`　基线：`main`（T-01 + P1 + P2 + T-03）

T-04 不新增事件类型，也不改变 NDJSON schema；目标是让 SDK 在**多写入端、
ring 写满、关闭竞态、错误返回**这四类真实场景下行为可预期，并给出最小接入面。

## 1. 交付物

| 交付 | 位置 | 说明 |
| --- | --- | --- |
| 最小 Go SDK | [`sdk/go/tracekitx/minimal.go`](../sdk/go/tracekitx/minimal.go) | `New` + `Trace/Debug/Info/Warn/Error/Fatal` |
| 关闭语义 | [`ring.go`](../ring.go) / [`sink.go`](../sink.go) | `Rejected` 计数、`ErrClosed`、`LastError`、`Stats.Closed` |
| 并发安全测试 | [`ring_test.go`](../ring_test.go)、[`sdk/go/tracekitx/robust_test.go`](../sdk/go/tracekitx/robust_test.go) | 多 writer、Close 竞态、ring 满计数 |
| 示例 1 | [`example/sdk-minimal`](../example/sdk-minimal) | 最小可用程序：`New` + Info/Warn + 查询 |
| 示例 2 | [`example/sdk-http`](../example/sdk-http) | HTTP 中间件 + context span + 错误事件 |
| 示例 3 | [`example/sdk-workers`](../example/sdk-workers) | 多 goroutine 写入 + ring 满 + 关闭后拒绝 |
| 基准 | [`docs/benchmarks.md`](benchmarks.md) | 并行 emit、关闭后 emit、SDK 错误路径 |

## 2. 多写入端并发安全

`Emit` 不持有全局锁：每个 writer 用 `writePos.Add(1)` 领取唯一序号，再对目标槽
`TryLock`。因此任意数量的 goroutine 可以同时写同一个 `Tracer`，不会阻塞业务。

保证：

- `Stats.Emitted` 精确等于被接受的 emit 次数（含 `span.start/span.end`）；
- 并发写入的事件不会互相覆盖（序号唯一 + 槽锁）；
- `Close` 与并发 `Emit` 可同时发生：`Close` 设置关闭水位后等待 in-flight
  writer 清零，再做最后一次 drain；水位之后到达的 emit 不写 ring，只增加
  `Stats.Rejected`。

回归测试：

- `TestRuntimeConcurrentWriters`：16 goroutine × 1000 事件，逐 worker 校验条数；
- `TestCloseConcurrentWithWritersKeepsAccounting`：一个 writer 触发 `Close`，其余
  仍在写，校验 `Emitted + Rejected == 总尝试数`；
- `-race` 全仓库通过。

## 3. ring 满策略（丢弃计数）

写满后的行为固定为**丢最旧、不阻塞、可观测**：

| 计数器 | 含义 |
| --- | --- |
| `Stats.Emitted` | 被接受的 emit 次数（进入 ring） |
| `Stats.Dropped` | 进入 ring 但未保留：覆盖最旧 + 槽竞争 |
| `Stats.Rejected` | `Close` 之后到达、未进入 ring 的 emit |
| `Stats.RingLen` | 当前 ring 中可查询的事件数（≤ `Capacity`） |
| `Stats.Closed` | 是否已关闭 |

无消费者、单 writer、容量 `C`、写入 `N > C` 时：`Dropped == N - C`，
`RingLen == C`。`RingLen + Dropped` 在单 writer 场景等于已接受事件数。

`Dir` 为空（仅内存）时，`Close` 不触碰磁盘：不会尝试在空目录下创建段文件，
也不增加 `Written`/`WriteErrors`；ring 内容仍可通过 `Snapshot()` 读取。

`Runtime` 还提供 `Dropped()` / `Rejected()` 便捷读取，方便接入方在 metrics
循环里直接导出，不必理解 `Stats` 全量字段。

## 4. 错误返回处理

| 调用 | 关闭后行为 |
| --- | --- |
| `Emit` / `Info` / `EmitError` | 不 panic、不写 ring，`Rejected++` |
| `Flush` | 返回 `tracekit.ErrClosed`（`tracekitx.ErrClosed` 同一值） |
| `Close` | 幂等，返回首次关闭的错误；可重复调用 |
| `Stats` / `Snapshot` / `Query` / `LastError` | 仍可读，用于关闭前的最后诊断 |

sink 写盘错误不会从 `Emit` 返回（热路径不允许阻塞）：累计到
`Stats.WriteErrors`，并可由 `LastError()` 取出最近一次错误；`Close` 返回同一个
sticky 错误。接入方应在 `Close` 时检查返回值，并在服务 metrics 中导出
`WriteErrors/LastError`。`TestSinkWriteErrorSurfacesInStatsAndLastError` 通过删除
段目录强制轮转失败，验证 emit 仍不阻塞、计数与错误可读。

`EmitError` 不修改调用方传入的 `kv` 切片：调用方字段数 < 8 时使用栈上数组，
否则才分配新切片。因此热路径错误事件仍是 **0 alloc**（见基准）。

## 5. 最小 Go SDK

```go
rt, err := tracekitx.New("myapp", "./out") // 根 span + 默认容量 + NDJSON
if err != nil { return err }
defer rt.Close()

rt.Info("queue.enqueue", tracekitx.Str("queue", "inbound"), tracekitx.Int("len", 42))
rt.Warn("queue.retry", tracekitx.Int("attempt", 1))
```

需要环境变量或细调时继续使用 T-03 的 `InitFromEnv` / `Init`；`New` 只是把
最常见的两参数场景收敛成一行。级别快捷方法都挂在进程根 span 上；请求级事件
仍用 `Start`/`EmitContext`/`End` 携带 context。

## 6. 三个示例

| 示例 | 演示 | 运行 |
| --- | --- | --- |
| [`example/sdk-minimal`](../example/sdk-minimal) | 最小生命周期与业务事件 | `go run ./example/sdk-minimal -dir ./out` |
| [`example/sdk-http`](../example/sdk-http) | HTTP 中间件、context span、错误路径 | `go run ./example/sdk-http -addr :8097 -dir ./out` |
| [`example/sdk-workers`](../example/sdk-workers) | 并发写入、ring 满、关闭后拒绝 | `go run ./example/sdk-workers -capacity 256` |

三个示例都有确定性测试，CI 中随 `go test ./...` 执行。

## 7. 兼容性

- 公共 API 仅新增（`New`、级别快捷方法、`ErrClosed`、`LastError`、
  `Dropped`、`Rejected`、`Stats.Rejected/Closed`、`Closed()`），不删除/改签名。
- NDJSON schema、事件名、查询 CLI 均未变化。
- 行为变化：`Close` 之后的 `Flush` 由返回 `nil` 改为 `ErrClosed`；
  `Runtime.Enabled()` 在 `Close` 后为 `false`（`Stats/Snapshot/Query` 仍可用）。
- `Init(Config)` 对负的 `Capacity`/`SegmentBytes`/`FlushInterval` 返回错误，而不是
  静默使用默认值；零值仍表示默认。
