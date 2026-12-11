# T-03 · 多语言 SDK 与真实接入

> 分支：`t03-sdk`　基线：`main`（T-01 + P1 + P2）

T-03 不新增事件类型，补齐“怎么接”的三件事：Go/Python embed SDK、真实项目
模板、可复现性能基准。

## 1. 交付物

| 交付 | 位置 | 说明 |
| --- | --- | --- |
| Go embed SDK | [`sdk/go/tracekitx`](../sdk/go/tracekitx) | 环境变量、根 span、上下文、HTTP 中间件；热路径 0 alloc |
| Python embed SDK | [`sdk/python`](../sdk/python) | 仅 stdlib，同 NDJSON schema，后台 writer + 有界 ring |
| 跨语言契约 | [`python_interop_test.go`](../python_interop_test.go) | Python 写入 → Go `Query`/`--kv dur>=1ms` 读回 |
| 真实接入示例 | [`example/fleet-integration`](../example/fleet-integration) | fwdstack 数据面 + certwarden 控制面 + HTTP 中间件 |
| 性能基准 | [`docs/benchmarks.md`](benchmarks.md) | emit / 查询 / Python SDK，含复现命令 |
| 总览 | [`sdk/README.md`](../sdk/README.md) | 两套 SDK 的兼容性与配置对齐 |

## 2. Go SDK（fwdstack/certwarden 模式沉淀）

fwdstack 的 `internal/trace` 与 certwarden 的 `internal/tracing` 是两套几乎相同的
薄适配层。`tracekitx` 将其公开化：

```go
rt, _ := tracekitx.InitFromEnv("MYAPP", "myapp")
defer rt.Close()
srv := &http.Server{Handler: rt.Middleware(mux)}
ctx, span := rt.Start(ctx, "queue.enqueue")
rt.EmitContext(ctx, tracekitx.LevelInfo, "queue.enqueue", tracekitx.Int("len", 42))
```

- `<PREFIX>_TRACE*`：`off / DIR / PATH / LEVEL / CAPACITY / SEGMENT_BYTES / FLUSH / SERVICE`。
- `Emit/EmitError/EmitContext/EmitRoot/EmitSpan/Child/Start/End` 均 nil-safe；未启用时是 no-op。
- 中间件产生 `http.request.start/end/panic`、`X-Trace-ID`，状态码映射 5xx→error、4xx→warn。
- 仍复用 tracekit 的 ring/编码/落盘，`BenchmarkSDKEmit` 约 113–119ns、0 alloc。

## 3. Python SDK（控制面/脚本）

```python
tracer = Tracer(Config.from_env("CERTWARDEN", service="certwarden-agent"))
with tracer.span("cert.renew"):
    tracer.emit(Level.INFO, "cert.renew.start", Str("domain", "edge.example"))
tracer.close()
```

- 同 schema：`v/ts/ts_ns/level/trace/span/parent/event/kv`；`Dur` 为纳秒整数。
- 有界 ring + 后台线程 + 轮转分段（`tracekit-<start>-<seq>.ndjson`），emit 不等待磁盘。
- `contextvars` 传播 span，`with tracer.span(...)` 对 asyncio 任务安全。
- 便利优先：约 8µs/事件，适合控制面/脚本；数据面热路径用 Go SDK。

## 4. 真实接入示例

`example/fleet-integration` 用 SDK 复刻两条真实链路：

| 链路 | 事件 |
| --- | --- |
| fwdstack | `fwd.pkt.sample`、`fwd.conntrack.create/delete`、`fwd.nat.map`、`udp.deliver`、`fwd.queue.drop`、`fwd.pkt.error` |
| certwarden | `http.request.start/end`、`cert.issue.start/error/done`、`acme.issue.start/error/done`、`cert.save.*`、`cert.distribute`、`cert.reload` |

`-once` 适合 CI smoke；服务模式默认 `:8099`，`-env` 走 `FLEET_TRACE*`。

## 5. 验证

```bash
go build ./... && go vet ./... && go test ./... && go test -race ./...
python3 -m unittest discover -s sdk/python/tests -t sdk/python -v

go run ./example/fleet-integration -once -dir ./out -fail
go run ./cmd/tracekit stats --dir ./out --by event --top 10
go run ./cmd/tracekit query --dir ./out --event 'acme.*' --level error
```

基准见 [`benchmarks.md`](benchmarks.md)。跨语言测试在 `python3` 不存在时自动 skip。

## 6. 非目标

- 不做 OpenTelemetry 兼容层/远程 exporter（沿用 D2 决策）。
- Python SDK 不追求热路径零分配，也不复制完整查询引擎；查询统一走 CLI/Go `Query`。
