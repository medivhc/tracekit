# sdk-workers

多写入端 + ring 满 + 关闭语义的最小可运行示例。使用内存 ring（不落盘），
因此丢弃/保留计数是确定性的，适合作为接入回归测试或手工压测。

## 运行

```bash
go run ./example/sdk-workers
go run ./example/sdk-workers -capacity 1024 -workers 8 -events 5000
go run ./example/sdk-workers -json
```

```text
emitted=4018 dropped=3762 ring=256 rejected=3 closed=true events_per_sec=...
```

```json
{"emitted":4018,"dropped":3762,"ring":256,"rejected":3,"closed":true,"elapsed_ms":1.2,"events_per_sec":3348333}
```

## 参数

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `-capacity` | 256 | ring 容量，向上取 2 的幂 |
| `-workers` | 8 | 并发写入 goroutine 数 |
| `-events` | 500 | 每个 worker 的业务事件数 |
| `-json` | false | 输出单个 JSON 对象，便于脚本消费 |

非法值（容量/worker 为 0，事件为负，多余位置参数）在创建 tracer 前直接报错。

## 观察点

- `emitted`：`trace.start` + 根 span + 每个 worker 的 span.start/end + 业务事件。
- `dropped`：ring 满后丢最旧；容量 256、单 worker 500 条时为 `504-256=248`。
- `ring`：关闭前 ring 中保留的事件数，等于容量。
- `rejected`：`Close` 后 3 次 emit，只增加 `Stats.Rejected`，不 panic。
- `closed`：`Stats.Closed` 为 true；`Flush` 已返回 `tracekitx.ErrClosed`。
- `events_per_sec`：本次运行总 emit / 墙钟时间，仅作趋势参考。

事件计数约定见 [`docs/t04-sdk-robust.md`](../../docs/t04-sdk-robust.md)，SDK
API 契约见 [`docs/sdk-api-v0.3.md`](../../docs/sdk-api-v0.3.md)。

## 测试

```bash
go test ./example/sdk-workers
go test -race -count=50 ./example/sdk-workers
```

覆盖单/多 writer 的确定性计数、关闭后拒绝、非法配置和 JSON 字段。
