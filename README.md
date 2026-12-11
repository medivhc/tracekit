# tracekit

**舰队统一高性能 trace/日志库（Go）。** 所有项目（platoon/tun-cake/agent-runtime/fwdstack/certwarden）共用的问题定位设施。

## 设计原则

1. **机器可读，不为人读优化**：事件是紧凑结构（单行 JSON/二进制流），检索靠 jq/脚本/查询工具，不排版、不加颜色
2. **热路径零分配、非阻塞**：emit 路径禁 map/interface 装箱；ring buffer + 后台落盘，写满按策略丢最旧并计数，绝不阻塞业务 goroutine
3. **两级缓存**：热路径内存 ring（默认 64k 事件）常驻可查；落盘 NDJSON 分段文件可回放
4. **事件模型**：`{ts, level, span, event, kv}`；span 支持嵌套（跨包父子 span id），kv 紧凑编码
5. **查询**：`tracekit query --file --span --event --kv k=v --since --until`；导出 JSONL
6. **核心零依赖**：库与 SDK 仅 stdlib；可选 SQLite 历史桥使用纯 Go 驱动（无 cgo），见 [docs/p5-bridge.md](docs/p5-bridge.md)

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
```

`query` 支持时间范围（`--since/--until/--last`）、字段操作符
（`--kv k=v / k!=v / k~substr / k>=n`）；`stats` 汇总级别/事件名/时间范围，
`tail` 跟随分段轮转。完整参数见
[docs/p1-query-extras.md](docs/p1-query-extras.md) 与
[docs/p2-query-hardening.md](docs/p2-query-hardening.md)，可运行示例见
[example/demo](example/demo)。

## 历史查询：NDJSON → SQLite 桥

`tail -f` 适合实时观察；需要**跨天/跨机器保留并按索引查询历史**时，用 bridge
把 NDJSON 增量落入 SQLite（重启安全、幂等、WAL 并发读）：

```bash
# 持续跟随目录（可作为 sidecar / systemd 服务）
tracekit bridge sync --db /var/lib/tracekit/trace.db --dir /var/log/tracekit --watch

# 一次性补齐 + 查询/统计（过滤语法与 NDJSON 查询一致）
tracekit bridge sync --db /var/lib/tracekit/trace.db --dir /var/log/tracekit
tracekit bridge query --db /var/lib/tracekit/trace.db --last 2h --event 'fwd.*' --kv 'len>=64'
tracekit bridge stats --db /var/lib/tracekit/trace.db --by event --top 10
tracekit bridge info  --db /var/lib/tracekit/trace.db

# 只看新写入（首次运行从文件末尾开始）
tracekit bridge sync --db /var/lib/tracekit/trace.db --dir /var/log/tracekit --from end --watch
```

- 每个源文件记录字节偏移，偏移与事件在**同一个事务**提交；重复运行不会重复插入。
- 只消费以换行结尾的完整行；轮转出来的新分段是独立源；文件变短视为截断并重放。
- `query` 复用 NDJSON 路径的 `MatchEvent`，时间/级别/span/event/glob/kv 语义完全一致。
- 详细设计、schema 与限制见 [docs/p5-bridge.md](docs/p5-bridge.md)。

设计细节、事件 schema、ring 丢包口径见 [docs/DESIGN.md](docs/DESIGN.md)；
emit/查询/Python SDK/SQLite 桥的实测数据见 [docs/benchmarks.md](docs/benchmarks.md)。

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
