# tracekitx — Go embed SDK

`medivhc/tracekit` 的 Go 接入层，沉淀 fwdstack / certwarden 的
`internal/trace`、`internal/tracing` 模式：

- 环境变量配置 + 进程根 span；
- nil-safe 的 `Emit`/`EmitError`/`Child`/`Start`/`End`；
- HTTP 中间件（`http.request.start/end/panic` + `X-Trace-ID`）；
- `Clip` 截断工具，便于错误文本/路径字段。

## 最小接入

```go
import "medivhc/tracekit/sdk/go/tracekitx"

func main() {
    rt, err := tracekitx.InitFromEnv("MYAPP", "myapp")
    if err != nil { log.Fatal(err) }
    defer rt.Close()

    ctx, span := rt.Start(context.Background(), "queue.enqueue")
    defer rt.EndContext(ctx)
    rt.EmitContext(ctx, tracekitx.LevelInfo, "queue.enqueue",
        tracekitx.Str("queue", "inbound"),
        tracekitx.Int("len", 42),
        tracekitx.Dur("wait", time.Millisecond))
    _ = span
}
```

环境变量：

```text
MYAPP_TRACE=off                 # 关闭
MYAPP_TRACE_DIR=./out           # 分段目录（默认 ./out；- 表示仅内存）
MYAPP_TRACE_PATH=./out/x.ndjson # 取父目录，DIR 优先
MYAPP_TRACE_LEVEL=info
MYAPP_TRACE_CAPACITY=65536
MYAPP_TRACE_SEGMENT_BYTES=8388608
MYAPP_TRACE_FLUSH=100ms
MYAPP_TRACE_SERVICE=myapp
```

也可以直接 `tracekitx.Init(tracekitx.Config{Dir: "./out", Service: "myapp"})`。

## HTTP 中间件

```go
srv := &http.Server{
    Addr:    ":8080",
    Handler: rt.Middleware(mux), // 自动记录请求事件与 X-Trace-ID
}
```

状态码映射：`5xx` → error，`4xx` → warn，其余 info；panic 会记录
`http.request.panic` 后继续抛出。

## 与 tracekit 的关系

`tracekitx` 只做配置、根 span、上下文与中间件封装；事件编码、ring、落盘和查询
全部复用 `medivhc/tracekit`。热路径 `EmitRoot` 约 113–119ns、0 alloc
（见 [`docs/benchmarks.md`](../../../docs/benchmarks.md)）。

## 测试

```bash
go test ./sdk/go/tracekitx -v
```

覆盖：事件落盘与查询、根/子 span 归属、错误字段、环境变量（含 off/非法值）、
HTTP 中间件状态码与 `X-Trace-ID`、nil/禁用 runtime、UTF-8 截断。
