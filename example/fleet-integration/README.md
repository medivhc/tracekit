# 真实接入示例：fwdstack / certwarden 模式

这个示例把舰队两个真实接入形态压缩成一个可运行程序，并使用
[`sdk/go/tracekitx`](../../sdk/go/tracekitx) 而不是直接调 tracekit：

- **fwdstack 数据面**：包采样、conntrack 建删、NAT 映射、UDP 投递、队列丢弃、坏包错误。
- **certwarden 控制面**：HTTP 请求中间件 + ACME 签发、证书保存、分发、重载、失败回退。
- **多语言**：同一份事件也能由 [Python SDK](../../sdk/python) 写出，用同一套 CLI 查询。

## 对应真实项目的落点

| 本示例 | fwdstack | certwarden |
| --- | --- | --- |
| `initRuntime` + 根 span | `internal/trace/tracekit.go` `New` | `internal/tracing/tracing.go` `Init` |
| `simulateFwd` | `internal/{icmp,udp,nat,queue}` 的 `EmitRoot` | — |
| `simulateIssue` | — | `internal/acme/lego.go`、`internal/certrepo`、`internal/backup` |
| `rt.Middleware` | — | `internal/api/{admin,agent}.go` 的 `tracing.Middleware` |
| 事件命名 | `icmp.echo`、`udp.deliver`、`*.error` | `acme.issue.start/done/error`、`http.request.start/end`、`cert.save.*` |

真实项目里的 `internal/trace` / `internal/tracing` 是两套几乎相同的薄适配层；
`tracekitx` 就是把这层沉淀为公开 SDK，后续新项目直接 import，不必再复制。

## 运行

一次性跑完两条链路（适合 CI smoke）：

```bash
go run ./example/fleet-integration -once -dir ./out -fail
```

服务模式（默认 `:8099`）：

```bash
go run ./example/fleet-integration -addr :8099 -dir ./out
curl -s 'localhost:8099/healthz'
curl -s 'localhost:8099/cert/issue?domain=edge.example'
curl -s 'localhost:8099/cert/issue?domain=api.example&fail=1'
curl -s 'localhost:8099/fwd/run?packets=32'
```

每个请求返回 `X-Trace-ID`，并产生 `http.request.start/end` 事件；事件落在
`out/tracekit-*.ndjson`。

环境变量模式（与真实部署一致）：

```bash
FLEET_TRACE_DIR=./out \
FLEET_TRACE_LEVEL=info \
FLEET_TRACE_SERVICE=fleet-integration \
go run ./example/fleet-integration -env -once
```

## 查询

```bash
go run ./cmd/tracekit stats --dir ./out --by event --top 10
go run ./cmd/tracekit query --dir ./out --event 'fwd.*' --kv 'len>=64'
go run ./cmd/tracekit query --dir ./out --kv 'reason~backpressure'
go run ./cmd/tracekit query --dir ./out --event 'acme.*' --level error
go run ./cmd/tracekit tail  --dir ./out -f -n 0 --event 'cert.*'
```

## 接入清单

1. 进程启动：`tracekitx.Init` 或 `InitFromEnv("<PROJECT>", "<service>")`，退出 `Close()`。
2. 模块边界：`Start/EndContext` 建 span；热路径只传 `Str/Int/Uint/Bool/Float/Dur`。
3. 错误路径：`EmitError(ctx, "模块.动作.error", err, ...)`，错误文本自动截断。
4. HTTP 服务：`http.Server{Handler: rt.Middleware(mux)}`，自动产生请求事件与 `X-Trace-ID`。
5. CI smoke：`-once` → `Flush/Close` → `query` 断言关键事件 ≥1 条（见 `main_test.go`）。

## 测试

```bash
go test ./example/fleet-integration -v
```

两个测试分别覆盖一次性双链路事件（含 span 归属与错误级别）和服务模式的
HTTP 中间件/状态码映射。
