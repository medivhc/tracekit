# Go SDK `tracekitx` 使用指南

> 适用版本：**tracekit v0.4.0**（`tracekitx.Version` 与 `sdk/VERSION` 一致）。
> 包：`medivhc/tracekit/sdk/go/tracekitx`。
> 关联：[SDK 使用指南](README.md)、[Go API 契约](../sdk-api-v0.4.md)、
> [API 参考](../api-reference/go-sdk.md)、[可运行示例](examples/README.md)。

`tracekitx` 是 `medivhc/tracekit` 的 Go 接入层：负责配置、进程根 span、上下文
传播、HTTP 中间件和错误 helper；事件编码、ring、落盘和查询复用核心包。

## 1. 安装

SDK 与核心库在同一个 module。模块路径是 `medivhc/tracekit`，仓库地址是
`github.com/medivhc/tracekit`，两者不同，因此外部服务不能直接
`go get medivhc/tracekit`；用 `require + replace` 固定版本：

```bash
go mod edit -require=medivhc/tracekit@v0.4.0
go mod edit -replace=medivhc/tracekit=github.com/medivhc/tracekit@v0.4.0
go mod tidy
```

```go
import "medivhc/tracekit/sdk/go/tracekitx"
```

在 tracekit 仓库内开发时通常用本地 `replace`：

```bash
go mod edit -replace=medivhc/tracekit=../tracekit
```

要求 Go 1.22+。验证安装：

```bash
go test ./sdk/go/tracekitx
```

## 2. 初始化

初始化只做一次，放在 `main`/服务启动入口；不要在每次请求里新建 runtime。
三种入口按需要选择：

| 入口 | 用途 |
| --- | --- |
| `tracekitx.New(service, dir)` | 最小入口，显式目录/服务名 |
| `tracekitx.Init(Config{...})` | 需要容量、分段、级别、Backend 等细调 |
| `tracekitx.InitFromEnv(prefix, service)` | 从 `<PREFIX>_TRACE*` 读取配置 |

### 2.1 最小初始化

```go
rt, err := tracekitx.New("myapp", "./out")
if err != nil {
    return err
}
defer rt.Close()
```

`New` 等价于 `Init(Config{Service: service, Dir: dir})`。注意显式 `Init` 的零值
配置是**仅内存**；要落盘必须设置 `Dir`（或 `Backend`）。

### 2.2 显式配置

```go
rt, err := tracekitx.Init(tracekitx.Config{
    Dir:           "./out",
    Service:       "myapp",
    Capacity:      65536,
    SegmentBytes:  8 << 20,
    FlushInterval: 100 * time.Millisecond,
    MinLevel:      tracekitx.LevelInfo,
})
if err != nil {
    return err
}
defer rt.Close()
```

| 字段 | 含义 | 零值行为 |
| --- | --- | --- |
| `Dir` | NDJSON 分段目录；`""`/`"-"` 仅内存 | 内存模式 |
| `Backend` | 自定义 `tracekit.Backend` | 使用 NDJSON |
| `Capacity` | ring 容量（事件数） | 默认 65536 |
| `SegmentBytes` | 单段滚动阈值 | 默认 8 MiB |
| `FlushInterval` | 后台刷盘间隔 | 默认 100ms |
| `MinLevel` | 低于该级别的事件被过滤 | `LevelTrace`（保留全部） |
| `Service` | 根 span 名称 | `service` |

### 2.3 环境变量

```go
rt, err := tracekitx.InitFromEnv("MYAPP", "myapp")
if errors.Is(err, tracekitx.ErrInvalidConfig) {
    return fmt.Errorf("check MYAPP_TRACE_* variables: %w", err)
}
if err != nil {
    return err
}
defer rt.Close()
```

`InitFromEnv` 未配置目录时默认 `./out`，默认级别 `info`。完整变量表见
[SDK 使用指南](README.md#配置变量)。`off`/`0`/`false` 会返回禁用 runtime：
所有方法安全 no-op，不创建文件。

## 3. 关键事件埋点

### 3.1 进程根事件

```go
rt.Info("lifecycle.start", tracekitx.Str("version", "1.0.0"))
rt.Warn("config.deprecated", tracekitx.Str("key", "old_timeout"))
rt.Error("queue.unavailable", tracekitx.Str("queue", "outbound"))
```

`Info/Warn/Error/Fatal` 都挂在进程根 span 上，适合生命周期、后台任务和没有
请求上下文的探针。`Fatal` 只写 `fatal` 级别，不会退出进程。

### 3.2 每个请求/任务一个 span

```go
func handle(ctx context.Context, rt *tracekitx.Runtime) error {
    ctx, span := rt.Start(ctx, "job.handle")
    defer rt.End(span) // 或 defer rt.EndContext(ctx)

    rt.EmitContext(ctx, tracekitx.LevelInfo, "job.start",
        tracekitx.Str("id", jobID))
    rt.EmitContext(ctx, tracekitx.LevelInfo, "job.end",
        tracekitx.Dur("dur", time.Since(started)))
    return nil
}
```

- HTTP 入口从 `req.Context()` 开始；跨 goroutine 传递 `ctx`，不要重新
  `context.Background()`。
- 后台 worker 用 `rt.Child(rt.Root(), "worker")`，让事件共享进程 trace，而不是
  新开一条 trace。
- `Start(nil, ...)` 返回非 nil context；禁用/关闭后是安全 no-op。

### 3.3 字段类型

| 构造器 | 线上类型 | 示例 |
| --- | --- | --- |
| `Str` | string | `Str("queue", "inbound")` |
| `Int` | number（整数） | `Int("status", 200)` |
| `Uint` | number（无符号） | `Uint("bytes", n)` |
| `Bool` | bool | `Bool("ok", true)` |
| `Float` | number | `Float("ratio", 0.95)` |
| `Dur` | number（整数纳秒） | `Dur("dur", 12*time.Millisecond)` |

事件名用点分、低基数：`queue.enqueue`、`http.request.end`、`cert.renew`。耗时
统一用 `Dur`/`dur`，这样才能被 `tracekit query --agg p95 --agg-field dur`
聚合。不要把用户 ID、错误正文或请求体拼进事件名；错误正文放 `error`。

### 3.4 错误事件

```go
if err := callUpstream(ctx); err != nil {
    rt.EmitError(ctx, "ext.call.error", err,
        tracekitx.Str("target", "upstream"),
        tracekitx.Dur("dur", time.Since(started)))
    return err
}
```

`EmitError` 固定写 `error` 级别，并自动追加经过 160 UTF-8 字节截断的 `error`
字段；`nil` error 仍写事件，但不追加字段。需要显式指定 span 时，可以把 span
放进 context 再调用 `EmitError`，或直接
`rt.EmitSpan(span, tracekitx.LevelError, "ext.call.error", tracekitx.Str("error", tracekitx.Clip(err.Error(), 160)))`。

### 3.5 HTTP 中间件

```go
mux := http.NewServeMux()
mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
    w.Write([]byte("ok"))
})

srv := &http.Server{
    Addr:    ":8080",
    Handler: rt.Middleware(mux),
}
```

中间件自动写 `http.request.start/end/panic`，响应头带 `X-Trace-ID`；状态码
`5xx` 记为 error，`4xx` 记为 warn，其余 info。需要自定义路由时仍可在 handler
里 `rt.Start(req.Context(), "service.operation")`。

## 4. 导出与查询

默认落盘是 NDJSON 分段。`Close()` 会写 `trace.stop`、排空 ring、刷新并关闭
当前段；之后的 `Stats/Snapshot/Query/LastError` 仍可读。

### 4.1 Go 进程内查询

```go
events, err := rt.Query(tracekitx.QueryFilter{
    Event: "demo.*",
    Limit: 20,
})
if err != nil {
    return err
}
for _, ev := range events {
    fmt.Println(ev.Time.Format(time.RFC3339Nano), ev.Level, ev.Name, ev.KV)
}
```

`QueryFilter` 支持 `Event`（精确名或 glob）、`KV`、`Trace/Span/Parent`、
`Since/Until`、`MinLevel`、`Levels`、`Limit`、`SkipBad` 和显式 `Files`。
`rt.Query` 未指定 `Dir`/`Files` 时读取 runtime 自己的目录。

内存模式用 `rt.Snapshot()` 读取 ring；它不会创建文件。

### 4.2 CLI 导出

```bash
# 逐条查看（也可以用 table/logfmt）
go run ./cmd/tracekit query --dir ./out --event 'demo.*' --format text

# JSON 数组 / CSV 文件
go run ./cmd/tracekit query --dir ./out --event 'demo.*' \
  --format json-array > demo.json
go run ./cmd/tracekit query --dir ./out --event 'demo.*' \
  --format csv > demo.csv

# 按 event 聚合耗时，导出 CSV
go run ./cmd/tracekit query --dir ./out --event 'demo.*' \
  --agg p95 --agg-field dur --group-by event --format csv

# 统计概览
go run ./cmd/tracekit stats --dir ./out --json
```

注意：`--agg` 和 CSV/JSON 数组导出由 CLI 提供；Go SDK 的 `Runtime.Query`
返回结构化 `[]tracekit.Event`，聚合与格式化推荐交给同一个 CLI，保证和
Python/其他服务看到的结果一致。

## 5. 可运行示例

[`docs/sdk/examples/go_quickstart`](examples/go_quickstart/main.go) 写入 4 条
`demo.*` 业务事件（请求开始/结束、队列丢弃、上游错误），关闭后读回：

```bash
go run ./docs/sdk/examples/go_quickstart -dir /tmp/tracekit-go-demo
```

预期输出：

```text
dir=/tmp/tracekit-go-demo events=9 demo_events=4 trace=0x...
```

`events=9` 包含 `trace.start`/`trace.stop`、进程根 span 与请求 span 的
`span.start`、请求 span 的 `span.end`，以及 4 条业务事件。随后导出：

```bash
go run ./cmd/tracekit query --dir /tmp/tracekit-go-demo \
  --event 'demo.*' --format text
go run ./cmd/tracekit query --dir /tmp/tracekit-go-demo \
  --event 'demo.*' --agg p95 --agg-field dur --format csv
```

示例的 `main_test.go` 会随 `go test ./...` 执行，校验事件数量、级别、`dur`
类型和 `error` 字段。

## 6. 常见问题

| 症状 | 原因 | 处理 |
| --- | --- | --- |
| 没有生成文件 | `Dir` 为空/`-`，或 `*_TRACE=off` | 检查 `rt.Dir()`/`rt.Enabled()`；显式 `Init` 要设置 `Dir` |
| `go get medivhc/tracekit` 报 malformed module path | 模块路径与仓库 URL 不同 | 用 `require` + `replace`，见第 1 节 |
| 一次请求出现多条 trace | 每层重新 `context.Background()` | 入口 `Start` 一次，把 `ctx` 传下去 |
| 子事件没有 span/trace 关联 | 传了零值 `Span{}` 或丢了 ctx | 用 `EmitContext`；后台用 `Child(rt.Root(), ...)` |
| `log.Fatal`/`os.Exit` 后最后几条事件丢失 | 没有执行 `defer Close` | 退出分支显式 `rt.Close()` 后再退出 |
| ring 满导致事件缺失 | 写入速度超过落盘/容量 | 看 `rt.Dropped()`；诊断期调大 `Capacity` |
| 关闭后 emit 没效果 | `Close` 已开始 | 属预期：只增加 `rt.Rejected()`，修正生命周期 |
| `Flush` 返回 `ErrClosed` | 在 `Close` 之后调用 | 把 `Flush` 放在 `Close` 前 |
| `--agg` 的 `samples=0` | `dur` 不是数值或字段名不匹配 | 用 `tracekitx.Dur("dur", ...)`，查询用 `--agg-field dur` |
| `Query` 报 dir 是文件 | 把单个 `.ndjson` 传给了 `Dir` | 用 `QueryFilter.Files` 指定文件 |

## 7. 验证与延伸阅读

```bash
go build ./...
go vet ./...
go test ./sdk/go/tracekitx -count=1
go test ./docs/sdk/examples/go_quickstart -count=1
```

- [SDK 使用指南](README.md)
- [Go API 契约](../sdk-api-v0.4.md)
- [Go SDK API 参考](../api-reference/go-sdk.md)
- [跨语言线格式](../sdk-wire-contract.md)
- [存储后端](../backends.md)
- [SDK 接入 5 步](../sdk-quickstart.md)
