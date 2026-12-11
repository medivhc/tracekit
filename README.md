# tracekit

**舰队统一高性能 trace/日志库（Go）。** 所有项目（platoon/tun-cake/agent-runtime/fwdstack/certwarden）共用的问题定位设施。

> 当前版本：**v0.2.0**（`tracekit version`）。生态接入见
> [`docs/integration-guide-v2.md`](docs/integration-guide-v2.md)，变更见
> [`CHANGELOG.md`](CHANGELOG.md)。

## 设计原则

1. **机器可读，不为人读优化**：事件是紧凑结构（单行 JSON/二进制流），检索靠 jq/脚本/查询工具，不排版、不加颜色
2. **热路径零分配、非阻塞**：emit 路径禁 map/interface 装箱；ring buffer + 后台落盘，写满按策略丢最旧并计数，绝不阻塞业务 goroutine
3. **两级缓存**：热路径内存 ring（默认 64k 事件）常驻可查；落盘 NDJSON 分段文件可回放
4. **事件模型**：`{ts, level, span, event, kv}`；span 支持嵌套（跨包父子 span id），kv 紧凑编码
5. **查询**：`tracekit query --file --span --event --kv k=v --since --until`；导出 JSONL
6. **零依赖**：仅 stdlib；接入方一行 `tracekit.Init` + `tk.Emit(...)`

## 快速开始

```go
tk, err := tracekit.Init(tracekit.Config{
    Capacity: 65536,
    Dir:      "/var/log/tracekit", // 空 = 仅内存
    MinLevel: tracekit.LevelInfo,
})
if err != nil { panic(err) }
defer tk.Close()

ctx := context.Background()
ctx, span := tk.StartSpanContext(ctx, "queue.enqueue")
defer tk.EndSpanContext(ctx)

tk.EmitSpan(span, tracekit.LevelInfo, "queue.enqueue",
    tracekit.Str("queue", "inbound"),
    tracekit.Int("len", 42),
)
```

包级默认实例：`tracekit.Init(...)` 后可直接 `tracekit.Emit(...)` / `tracekit.StartSpanContext(...)`。

## 接入三步（onboarding）

## 接入三步

### 第一步：进程启动时初始化一次

```go
tk, err := tracekit.Init(tracekit.Config{
    Capacity:      65536,                    // ring 事件数，默认 64k
    Dir:           "/var/log/tracekit",      // 空 = 仅内存
    SegmentBytes:  8 << 20,                  // 单段约 8 MiB
    FlushInterval: 100 * time.Millisecond,   // 后台落盘周期
    MinLevel:      tracekit.LevelInfo,       // 低于 info 的不进 ring
})
if err != nil {
    return err
}
defer tk.Close() // 停后台、drain ring、flush、关段
```

- 每个进程只初始化一次；包级函数会使用最近一次 `Init` 的默认实例。
- 测试或库代码可用 `tracekit.Default()` 显式传 tracer，避免依赖全局状态。
- `Dir` 为空时仍可用 `Snapshot()` 查内存 ring，只是不落盘。

### 第二步：在模块边界埋三类以上关键事件

```go
// 普通事件：入队
tk.Emit(tracekit.LevelInfo, "queue.enqueue",
    tracekit.Str("queue", "inbound"),
    tracekit.Int("len", 42),
)

// 请求级 span：跨包传 ctx 或 Span 值
ctx, span := tk.StartSpanContext(ctx, "handle.request")
defer tk.EndSpanContext(ctx)

// 挂到 span 上的外部调用耗时
start := time.Now()
if err := callUpstream(ctx); err != nil {
    tk.EmitSpan(span, tracekit.LevelError, "ext.call",
        tracekit.Str("target", "upstream"),
        tracekit.Dur("dur", time.Since(start)),
        tracekit.Str("err", "upstream_unavailable"),
    )
}
```

最低要求（每个项目至少三类）：**模块边界（入队/出队/丢弃/重试）、错误路径、状态迁移或外部调用耗时**。
`tun-cake` 等包处理热路径必须使用定长 `Field` 构造器，不要拼字符串、不要 `fmt.Sprintf`。

### 第三步：CI 与线上排障闭环

```bash
# 项目 CI
go vet ./...
go test ./...

# 事件覆盖 smoke test：触发一次关键路径，断言 Snapshot 中出现预期事件
go test -run TraceSmoke ./...

# 线上排障
tracekit query --dir /var/log/tracekit --event 'queue.*' --level warn --since 2026-12-12T00:00:00Z
tracekit stats --dir /var/log/tracekit --by event --top 20
tracekit tail  --dir /var/log/tracekit -n 0 --level error
```

## 接入 SDK（多语言）

推荐服务通过 SDK 接入，而不是直接调底层 API：

| SDK | 路径 | 用法 |
| --- | --- | --- |
| Go | [`sdk/go/tracekitx`](sdk/go/tracekitx) | `tracekitx.InitFromEnv("MYAPP", "myapp")`，带根 span、上下文、HTTP 中间件 |
| Python | [`sdk/python`](sdk/python) | `Tracer(Config.from_env("MYAPP"))`，同 schema、同目录、同一 CLI 查询 |

最小 Go 接入（服务名 + 输出目录两参数）：

```go
rt, err := tracekitx.New("myapp", "./out")
if err != nil { return err }
defer rt.Close()

rt.Info("queue.enqueue", tracekitx.Str("queue", "inbound"), tracekitx.Int("len", 42))
rt.Warn("queue.retry", tracekitx.Int("attempt", 1))
```

需要环境变量或细调时用 `InitFromEnv` / `Init`：

```go
rt, err := tracekitx.InitFromEnv("MYAPP", "myapp")
if err != nil { log.Fatal(err) }
defer rt.Close()
srv := &http.Server{Addr: ":8080", Handler: rt.Middleware(mux)}
```

```python
tracer = Tracer(Config.from_env("MYAPP", service="myapp"))
with tracer.span("job.run"):
    tracer.emit(Level.INFO, "job.done", Dur("dur", 0.012))
tracer.close()
```

两个 SDK 写出完全相同的 NDJSON；跨语言契约由 `TestPythonSDKInterop` 验证。

可直接运行的示例：

| 示例 | 演示 |
| --- | --- |
| [`example/sdk-minimal`](example/sdk-minimal) | 最小生命周期与业务事件 |
| [`example/sdk-http`](example/sdk-http) | HTTP 中间件 + context span + 错误路径 |
| [`example/sdk-workers`](example/sdk-workers) | 多 goroutine 写入 + ring 满 + 关闭后拒绝 |
| [`example/fleet-integration`](example/fleet-integration) | fwdstack 数据面 + certwarden 控制面真实模板 |

SDK 设计见 [`sdk/README.md`](sdk/README.md)、[`docs/t03-sdk.md`](docs/t03-sdk.md)
与 [`docs/t04-sdk-robust.md`](docs/t04-sdk-robust.md)。

查询：

```bash
go build -o tracekit ./cmd/tracekit
tracekit query --dir /var/log/tracekit --event 'queue.*' --level warn
tracekit query --dir /var/log/tracekit --span 0x9f2c01ac --kv queue=inbound
tracekit query --dir /var/log/tracekit --last 10m --kv 'status>=500'
tracekit stats --dir /var/log/tracekit --by event --top 10
tracekit tail  --dir /var/log/tracekit -f -n 0 --level warn
tracekit tail  --dir /var/log/tracekit --project fwdstack --level warn --json
tracekit version
```

推荐的落盘布局是 `<trace-root>/<project>/*.ndjson`（例如
`/var/log/tracekit/fwdstack/`），这样 `tail --project` 可以直接按项目排障。

`query` 支持时间范围（`--since/--until/--last`）、字段操作符
（`--kv k=v / k!=v / k~substr / k>=n`）；`stats` 汇总级别/事件名/时间范围，
`tail` 跟随分段轮转；`--project` 按项目目录过滤，`--json` 输出带
`"project"` 归属的规范化 JSON。完整参数见
[docs/p1-query-extras.md](docs/p1-query-extras.md) 与
[docs/p2-query-hardening.md](docs/p2-query-hardening.md)，可运行示例见
[example/demo](example/demo)。

设计细节、事件 schema、ring 丢包口径见 [docs/DESIGN.md](docs/DESIGN.md)；
五项目接入（推荐事件集/埋点/验收）见
[docs/integration-guide-v2.md](docs/integration-guide-v2.md)；
emit/查询/Python SDK 的实测数据见 [docs/benchmarks.md](docs/benchmarks.md)。

## 健壮性与关闭语义

- **多写入端**：`Emit` 对任意数量 goroutine 并发安全；序号原子领取 + 槽锁，
  不持有全局锁，不阻塞业务。
- **ring 写满**：丢最旧、不阻塞，`Stats.Dropped` 精确计数；无消费者时
  `Dropped == Emitted - Capacity`（单 writer、无槽竞争）。
- **关闭竞态**：`Close` 设置关闭水位并等待 in-flight writer，之后到达的 emit
  只增加 `Stats.Rejected`，不写 ring、不 panic；`Close` 幂等。
- **错误返回**：`Flush` 在关闭后返回 `ErrClosed`；sink 写盘错误累计到
  `Stats.WriteErrors`，可用 `LastError()` / `Flush()` 取出。
- **关闭后只读**：`Stats` / `Snapshot` / `Query` / `LastError` 仍可调用，用于
  进程退出前的最后诊断。

```go
st := rt.Stats()
slog.Info("tracekit", "emitted", st.Emitted, "dropped", st.Dropped,
    "rejected", st.Rejected, "ring", st.RingLen, "write_errors", st.WriteErrors)
if err := rt.Close(); err != nil { slog.Error("tracekit close", "err", err) }
```

## 接入约定（舰队统一）

- 每个项目 `internal/` 直接 `go get medivhc/tracekit`
- 关键事件点：模块边界（入队/出队/丢弃/重试）、错误路径、状态迁移、外部调用耗时
- 项目 CI 必须 `go vet` + tracekit 事件覆盖 smoke test

## 工作包

见 docs/coordinator/00-overview.md 与 issues。
