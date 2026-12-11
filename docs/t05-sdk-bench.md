# T-05 · SDK 生态完善（API 稳定化 + 示例 + 基准）

> 分支：`t05-sdk-bench`（基于 `origin/main` = `4112a26`）· 版本：v0.2.0
> 范围：Go SDK 公开面稳定、`example/sdk-workers` 打磨、ring/查询基准更新。

## 1. Go SDK API 稳定化

- 新增 [`sdk-api-v0.2.md`](sdk-api-v0.2.md)：固定 `New/Init/InitFromEnv`、
  `Config`、`Runtime` 方法、值类型/构造器、`ErrClosed` 与 `Version` 的语义。
- 新增 `tracekitx.Version`，与 `tracekit.Version` 一致（当前 `0.2.0`）。
- 统一 nil context 语义：`Start` 始终返回非 nil context，`EmitContext` /
  `EndContext` / `TraceID` 对 nil 安全。
- `stability_test.go` 用函数类型断言在编译期固定签名；删除/改签名会直接失败。
- 兼容策略：v0.2.x 只做加法；破坏性变更进入下一个 minor，弃用至少一个 minor；
  NDJSON schema 仍为 `v:1`。

## 2. example/sdk-workers

- 参数在创建 tracer 前校验：容量/worker 必须 > 0，事件数不能为负，拒绝多余
  位置参数。
- 新增 `-json`，输出 `emitted/dropped/ring/rejected/closed/elapsed_ms/
  events_per_sec`，便于脚本和 CI 消费。
- 结果增加 `Closed` 与吞吐摘要；仍保持内存 only，使单 writer 丢弃计数确定。
- 新增 README，记录默认输出、参数、计数口径与测试命令。
- 测试覆盖参数校验、非法配置、JSON 字段、单/多 writer 计数与关闭后拒绝。

## 3. 性能基准

`docs/benchmarks.md` 重新测量并加入查询 QPS：

| 指标 | 结果 |
| --- | --- |
| `BenchmarkEmit` | 108.8–113.6 ns/op，0 alloc |
| `BenchmarkEmitParallel` | 72.8–76.3 ns/op（墙钟/事件），0 alloc |
| `BenchmarkSDKEmit` | 110.5–122.5 ns/op，0 alloc |
| 全量 `BenchmarkQuery` | 81.9–97.9 ms/次，10.2–12.2 QPS |
| `BenchmarkQueryLimit100` | 0.46–0.81 ms/次，1,233–2,174 QPS |

基准代码新增 `queries/s` / `events/s` 自定义指标；`QueryLimit100` 不设置
`SetBytes`，避免“只读前 100 条却报告整段 MB/s”的误导。

## 4. 验证

```bash
gofmt -l .
go build ./...
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...
go test -run '^$' -bench 'Benchmark(Emit|EmitSpan|EmitParallel|EmitAfterClose)$' -benchmem .
go test -run '^$' -bench 'Benchmark(Scan|ScanFiltered|Query|QueryLimit100)$' -benchmem .
```
