# Go SDK 对接示例与错误语义

> 包：`medivhc/tracekit/sdk/go/tracekitx`　版本：v0.5.x
> 关联：[SDK 接入 5 步（Go/Python）](sdk-quickstart.md)、
> [API 契约](sdk-api-v0.5.md)、[SDK README](../sdk/go/tracekitx/README.md)、
> [接入指南 v2](integration-guide-v2.md)

本文给出可直接抄进服务的接入模板，并固定 v0.5 的错误语义（沿用 v0.3 起的统一契约）。示例都可运行：

```bash
go run ./example/sdk-minimal -dir ./out
go run ./example/sdk-http -addr :8097 -dir ./out
go run ./example/sdk-workers
go run ./example/sdk-errors -dir ./out   # 错误语义可运行示例
```

## 1. 最小服务（3 行接入）

```go
import "medivhc/tracekit/sdk/go/tracekitx"

func main() {
    rt, err := tracekitx.New("myapp", "./out")
    if err != nil {
        log.Fatal(err)
    }
    defer rt.Close()

    rt.Info("lifecycle.start", tracekitx.Str("version", "1.0.0"))
    rt.Info("queue.enqueue",
        tracekitx.Str("queue", "inbound"),
        tracekitx.Int("len", 42))
}
```

`New(service, dir)` 等价于 `Init(Config{Service: service, Dir: dir})`：

- `dir == ""` 或 `"-"`：仅内存 ring，不落盘；
- `dir` 非空：后台 goroutine 写 `<dir>/tracekit-<startns>-<seq>.ndjson`；
- 自动创建进程根 span，`trace.start` / `trace.stop` 由 SDK 写入；
- `Close()` 幂等，负责 drain ring、flush、关闭分段。

需要细调时用 `InitFromEnv`：

```go
rt, err := tracekitx.InitFromEnv("MYAPP", "myapp")
if err != nil {
    if errors.Is(err, tracekitx.ErrInvalidConfig) {
        return fmt.Errorf("check MYAPP_TRACE_* variables: %w", err)
    }
    return err
}
defer rt.Close()
```

```text
MYAPP_TRACE=off                    # 关闭；返回禁用 runtime，不创建文件
MYAPP_TRACE_DIR=./out              # 分段目录（默认 ./out；- 仅内存）
MYAPP_TRACE_PATH=./out/x.ndjson    # 取父目录；DIR 优先
MYAPP_TRACE_LEVEL=info             # trace|debug|info|warn|error|fatal
MYAPP_TRACE_CAPACITY=65536
MYAPP_TRACE_SEGMENT_BYTES=8388608
MYAPP_TRACE_FLUSH=100ms
MYAPP_TRACE_SERVICE=myapp
```

## 2. 请求 / 任务级 span

```go
func handle(ctx context.Context, rt *tracekitx.Runtime) error {
    ctx, span := rt.Start(ctx, "job.handle")
    defer rt.EndContext(ctx)

    rt.EmitContext(ctx, tracekitx.LevelInfo, "job.start",
        tracekitx.Str("id", id))

    start := time.Now()
    if err := callUpstream(ctx); err != nil {
        rt.EmitError(ctx, "ext.call.error", err,
            tracekitx.Str("target", "upstream"),
            tracekitx.Dur("dur", time.Since(start)))
        return err
    }
    rt.EmitContext(ctx, tracekitx.LevelInfo, "ext.call",
        tracekitx.Str("target", "upstream"),
        tracekitx.Dur("dur", time.Since(start)))
    return nil
}
```

规则：

- `Start` 总是返回非 nil context；禁用/关闭后 span 为零，`defer EndContext` 安全。
- `Emit`/`EmitRoot`/`EmitSpan` 在零 span 时回落到进程根 span。
- 跨 goroutine 传 `ctx`，不要只传 `Span`；`Child(rt.Root(), name)` 适合后台 worker。
- `EmitError(ctx, event, err, kv...)` 自动追加 `error`（截断 160B）；发生截断时
  再加 `trunc_error=true`。`err == nil` 仍写事件，但不追加字段，也不修改
  调用方 kv 切片。

## 3. HTTP 服务

```go
rt, err := tracekitx.InitFromEnv("MYAPP", "myapp")
if err != nil {
    return err
}
defer rt.Close()

srv := &http.Server{
    Addr:    ":8080",
    Handler: rt.Middleware(mux),
}
```

中间件自动产生：

| 事件 | 级别 | 关键字段 |
| --- | --- | --- |
| `http.request.start` | info | `method`、`path`、`remote` |
| `http.request.end` | info/warn/error | `status`、`bytes`、`dur` |
| `http.request.panic` | error | `panic`，随后重新抛出 |

响应头带 `X-Trace-ID`，可直接和客户端日志关联。4xx 记为 warn，5xx 记为 error。
`next == nil` 时使用 404 handler；未启用 tracing 时中间件是纯 passthrough。

## 4. 后台 worker

```go
span := rt.Child(rt.Root(), "worker")
defer rt.End(span)

for job := range jobs {
    rt.Emit(span, tracekitx.LevelInfo, "queue.dequeue",
        tracekitx.Str("queue", "inbound"),
        tracekitx.Int("len", int64(len(job))))
}
```

多 goroutine 可同时 emit，无全局锁。ring 满时丢最旧并累加 `Stats().Dropped`；
`rt.Dropped()` / `rt.Rejected()` 可直接导出 metrics。

## 5. 错误语义（v0.5 统一契约）

SDK 不 panic、不阻塞业务；错误只从显式返回 error 的入口出来。

| 入口 | 返回 | 判定方式 |
| --- | --- | --- |
| `New` / `Init` | 配置非法、目录创建/初始化失败 | 配置错误 `errors.Is(err, ErrInvalidConfig)`；I/O 错误保留 `%w` |
| `InitFromEnv` | `*_TRACE_LEVEL/CAPACITY/SEGMENT_BYTES/FLUSH` 非法 | `errors.Is(err, ErrInvalidConfig)` |
| `Flush` | 关闭后返回 `ErrClosed`；其它写盘错误来自 sink | `errors.Is(err, ErrClosed)`；持续错误看 `LastError()` |
| `Query` | 文件/目录/解码错误；`Dir` 指向文件时提示改用 `Files`；`RequireDir` 开启时缺失目录也报错 | 前缀 `tracekitx: query:`，底层错误可 `errors.Is/As` |
| `Close` | 同一个错误返回多次 | 幂等；第二次 `Close` 不重复写 `trace.stop` |
| `LastError` | 最近一次 sink 写/flush 错误 | 诊断用途；不改变 `Stats.WriteErrors` |
| emit / span | 无返回值 | 关闭后只增加 `Stats.Rejected`，不 panic |

约定：

- **配置错误**统一包 `ErrInvalidConfig`，错误文本带具体变量名与实际值，例如
  `tracekitx: invalid config: MYAPP_TRACE_LEVEL="loud" (want ...)`。
- **关闭**统一用 `ErrClosed`；`Flush` 返回它，`Query/Snapshot/Stats/LastError`
  关闭后仍可读。
- **查询错误**统一加 `tracekitx: query:` 前缀，但不吞底层错误，`os.IsNotExist`
  与 `errors.Is(err, fs.ErrNotExist)` 仍然有效。
- **nil runtime** 所有方法安全：emit/span no-op，`Close/Flush/Query` 返回零值。
- **禁用 runtime**（`*_TRACE=off`）与 nil 类似，但不创建文件；`Enabled()==false`。

### 5.1 可运行错误示例

[`example/sdk-errors`](../example/sdk-errors/main.go) 把上表跑成一段可执行代码，
并在测试中断言每种错误仍可按文档判定：

```bash
go run ./example/sdk-errors -dir ./out
# config: tracekitx: invalid config: capacity must be >= 0, got -1
# closed: tracekit: closed
# query: tracekitx: query: ...missing.ndjson: no such file or directory
# read-back: 4 events, errors.demo.start=1
```

它覆盖：

- `Init(Config{Capacity:-1})` → `errors.Is(err, ErrInvalidConfig)`；
- `Close()` 后 `Flush()` → `errors.Is(err, ErrClosed)`，重复 `Close` 无副作用；
- 查询缺失文件 → 前缀 `tracekitx: query:` 且 `errors.Is(err, fs.ErrNotExist)`；
- 关闭后 `Query` 仍能读回已落盘事件。

推荐启动模板：

```go
rt, err := tracekitx.InitFromEnv("MYAPP", "myapp")
switch {
case errors.Is(err, tracekitx.ErrInvalidConfig):
    return fmt.Errorf("tracing config: %w", err)
case err != nil:
    return fmt.Errorf("tracing init: %w", err)
}
defer func() {
    if err := rt.Close(); err != nil {
        log.Printf("tracing close: %v", err)
    }
}()
```

## 6. 排障

```bash
# 本进程写到哪、根 span 叫什么
# rt.Dir() / rt.Service()

# 事件是否真的落盘
tracekit query --dir ./out --event 'trace.*' --format text

# 按 trace 串起一次请求
tracekit query --dir ./out --trace 0x9f2c01ac --format text

# 延迟分布（数值字段聚合）
tracekit query --dir ./out --event 'http.request.end' --agg p95 --agg-field dur
```

常见问题：

- **没有文件**：`dir` 为空/`-` 时只写内存 ring；`*_TRACE=off` 时完全禁用。
- **查询为空**：确认 `--dir` 指向分段目录，而不是单个文件；单文件用 `--file`。
  缺失目录默认返回空结果；启动/测试里可加 `QueryFilter{Dir: dir, RequireDir: true}`
  或确认目录存在后再查询。
- **把文件当目录**：`QueryFilter.Dir` 只接受分段目录；单文件用
  `QueryFilter.Files`，否则会得到
  `tracekitx: query: dir "..." is a file; use Files for a single segment`。
- **初始化时 Dir 指向文件**：`tracekit: create segment dir "...": mkdir ...:
  not a directory`。错误现在直接给出目录参数；把 `Dir` 改成父目录即可。
- **事件被丢弃**：看 `rt.Dropped()` 与 ring `Capacity`；诊断期可临时调大容量。
- **写盘失败**：看 `rt.LastError()` 与 `Stats().WriteErrors`；emit 本身不会返回错误。
