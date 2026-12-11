# tracekit

**舰队统一高性能 trace/日志库（Go）。** 所有项目（platoon/tun-cake/agent-runtime/fwdstack/certwarden）共用的问题定位设施。

当前版本：**v0.1.0**　·　Go 1.22+　·　仅 stdlib　·　零第三方依赖

## 设计原则

1. **机器可读，不为人读优化**：事件是紧凑结构（单行 NDJSON），检索靠 jq/脚本/查询工具，不排版、不加颜色
2. **热路径零分配、非阻塞**：emit 路径禁 map/interface 装箱；ring buffer + 后台落盘，写满丢最旧并计数，绝不阻塞业务 goroutine
3. **两级缓存**：热路径内存 ring（默认 64k 事件）常驻可查；落盘 NDJSON 分段文件可回放
4. **事件模型**：`{v, ts, level, trace, span, parent, event, kv}`；span 支持嵌套（跨包父子 span id），kv 紧凑编码
5. **查询**：`tracekit query --dir --span --event --kv k=v --since --until`；另有 `stats`、`tail`，统一输出 JSONL
6. **零依赖**：仅 stdlib；接入方一行 `tracekit.Init` + `tk.Emit(...)`

## 安装

```bash
go get medivhc/tracekit@v0.1.0
```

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

## API 用法

### 初始化与配置

| 字段 | 默认 | 说明 |
|---|---|---|
| `Capacity` | `65536` | ring 槽数；向上取 2 的幂。64k 约 23 MiB |
| `Dir` | 空 | NDJSON 分段目录；空 = 仅内存 |
| `SegmentBytes` | `8 MiB` | 单段轮转阈值 |
| `FlushInterval` | `100ms` | 后台 drain + flush 周期 |
| `MinLevel` | `LevelTrace` | 级别过滤；被过滤事件不占 ring、不计 `Emitted` |

```go
func Init(cfg Config) (*Tracer, error)
func Default() *Tracer
```

### 事件写入

```go
func (t *Tracer) Emit(level Level, event string, kv ...Field)
func (t *Tracer) EmitSpan(s Span, level Level, event string, kv ...Field)

// 默认实例的包级形式（Init 前为 no-op）
func Emit(level Level, event string, kv ...Field)
func EmitSpan(s Span, level Level, event string, kv ...Field)
```

级别：`LevelTrace < LevelDebug < LevelInfo < LevelWarn < LevelError < LevelFatal`。

字段构造器（全部值类型，无 `interface{}` 装箱）：

```go
tracekit.Str("queue", "inbound")
tracekit.Int("len", 42)
tracekit.Uint("ifindex", 7)
tracekit.Bool("sampled", true)
tracekit.Float("ratio", 0.75)
tracekit.Dur("dur", 1500*time.Microsecond) // 纳秒整数
```

约束：事件名最多 48 字节，kv 编码后最多 256 字节；放不下时整对字段回滚并标记 `trunc_kv`，不会输出半截 JSON。

### Span 与跨包传播

```go
type Span struct { TraceID, ID, ParentID uint64; StartNS int64 }

func (t *Tracer) NewSpan(parent Span) Span
func (t *Tracer) StartSpan(parent Span, name string) Span // 产生 span.start
func (t *Tracer) End(s Span)                              // 产生 span.end + dur

func (t *Tracer) StartSpanContext(ctx context.Context, name string) (context.Context, Span)
func SpanFromContext(ctx context.Context) (Span, bool)
func (t *Tracer) EndSpanContext(ctx context.Context)
```

- 根 span：`NewSpan(Span{})`；子 span：`NewSpan(parent)`，自动继承 `TraceID` 并设置 `ParentID`。
- 跨包优先传 `context`；不方便时直接传 `Span` 值（8×4 字节，无全局表）。
- 所有业务事件用 `EmitSpan` 挂到当前 span，才能按 trace/span 聚合。

### Ring、统计与生命周期

```go
evs := tk.Snapshot()  // ring 中现存事件，旧→新；不阻塞 Emit、不消费 ring
st  := tk.Stats()     // Emitted / Dropped / Truncated / Written / RingLen / Segments
err := tk.Flush()     // 同步 drain + flush
err  = tk.Close()     // 停后台、drain、flush、关段（可重复调用）
```

`Dropped` 口径：进入 ring 但未保留的事件（覆盖最旧 + 槽竞争）。无消费者、写入 `N > Capacity` 时 `Dropped = N - Capacity`。

### 查询 API

```go
type QueryFilter struct {
    Files []string      // 显式文件或目录
    Dir   string        // 读取 Dir 下全部 *.ndjson
    Trace, Span, Parent *uint64
    Event string        // 精确名或 path.Match 通配（span.* / *drop*）
    KV    []KVFilter    // Key/Value 字符串相等
    Since, Until time.Time
    MinLevel *Level
    Limit int
}

evs, err := tracekit.Query(q)       // 一次性返回
err = tracekit.Scan(q, func(ev Event) error { ... }) // 流式，适合大文件
ev, err := tracekit.DecodeLine(line) // 解码单行
```

### CLI

```bash
go build -o tracekit ./cmd/tracekit

tracekit query --dir ./traces --event 'queue.*' --level warn
tracekit query --dir ./traces --span 0x9f2c01ac --kv queue=inbound
tracekit query --dir ./traces --since 2026-12-12T00:00:00Z --limit 100
tracekit stats --dir ./traces --by event --top 20 --json
tracekit tail  --dir ./traces -n 0 --level error
```

完整参数见 [docs/p1-query-extras.md](docs/p1-query-extras.md)；可运行示例见 [example/demo](example/demo)。

## 事件类别约定

### 命名规则

- 格式：`<category>.<action>`，全小写、点分隔，例如 `queue.enqueue`、`net.conn_close`、`state.transition`。
- **事件名必须稳定、低基数**：禁止把 id、路径、错误消息拼进事件名；这些放 kv。
- 每个项目事件名建议 ≤ 100 个；新增名字优先复用现有 category。
- 保留事件：`span.start`、`span.end`（由库产生，业务不要手写）。

### 推荐类别

| 类别 | 典型事件 | 必填/常用 kv |
|---|---|---|
| `lifecycle.*` | `lifecycle.start`、`lifecycle.reload`、`lifecycle.stop` | `version`、`pid`、`config_hash` |
| `queue.*` | `queue.enqueue`、`queue.dequeue`、`queue.drop`、`queue.retry`、`queue.full` | `queue`、`len`、`cap`、`reason` |
| `net.*` | `net.accept`、`net.connect`、`net.close`、`net.timeout`、`net.retransmit`、`net.ecn` | `peer`、`ifindex`、`proto`、`dur` |
| `state.*` | `state.transition` | `from`、`to`、`reason` |
| `ext.*` | `ext.call`、`ext.error` | `target`、`op`、`dur`、`err` |
| `auth.*` | `auth.lease`、`auth.revoke`、`auth.verify` | `subject`、`lease_id`、`result` |
| `cert.*` | `cert.issue`、`cert.renew`、`cert.reload`、`cert.distribute` | `serial`、`domain`、`not_after` |
| `policy.*` | `policy.match`、`policy.reject` | `rule`、`action`、`reason` |

### 级别使用

| 级别 | 用途 |
|---|---|
| `Trace` | 逐包/逐项极详细轨迹，默认关闭 |
| `Debug` | 内部状态、重试细节、开发排障 |
| `Info` | 状态迁移、任务开始/结束、业务里程碑 |
| `Warn` | 可恢复异常、丢弃、降级、重试成功 |
| `Error` | 操作失败、外部调用失败、数据损坏 |
| `Fatal` | 进程无法继续的启动/配置错误（库不退出进程） |

禁止在包处理热路径按包打 `Info`；热路径用 `Debug`/`Trace` 并配合采样。

### kv 规范

- 耗时统一用 `Dur`，键名 `dur`（纳秒），不要自行拼 `_ms` 字符串。
- 错误统一 `err`（稳定错误类别，如 `timeout`/`refused`），详细消息可放 `err_msg` 但需截断且脱敏。
- 计数/长度用 `Int`/`Uint`：`len`、`cap`、`count`、`bytes`。
- 状态迁移统一 `from`/`to`；关联 id 统一 `id`/`key`/`queue`。
- **禁止记录密钥、token、证书私钥、完整凭据、用户敏感数据**；路径/域名按项目脱敏策略处理。
- 同一事件名尽量保持 kv 键集合稳定，便于 `stats`/jq 聚合。

### 最低覆盖（验收）

- **platoon**：worker 循环、任务验收、合并事件
- **tun-cake**：Enqueue/Dequeue/drop/ECN/shaper，热路径零分配是硬要求
- **agent-runtime**：会话、工具调用、凭据 lease 审计（与 audit 哈希链衔接）
- **fwdstack**：包级采样 trace（采样率可配）、conntrack 建删、NAT 映射
- **certwarden**：签发、分发、续期、重载

## 性能

| 路径 | 结果 |
|---|---|
| ring 写入（3 kv 字段） | **约 109 ns/op，0 B/op，0 allocs/op** |
| ring 写入（带 span） | **约 117 ns/op，0 B/op，0 allocs/op** |
| ring 全量查询 64k | 约 71 ms（查询路径，允许分配） |
| NDJSON flush | 约 5.1M events/s（页缓存） |

完整机器环境、三轮原始数据与解读见 [docs/benchmarks.md](docs/benchmarks.md)；事件 schema、ring 丢包口径与持久性边界见 [docs/DESIGN.md](docs/DESIGN.md)。

## 接入约定（舰队统一）

- 每个项目 `internal/` 直接 `go get medivhc/tracekit@v0.1.0`
- 关键事件点：模块边界（入队/出队/丢弃/重试）、错误路径、状态迁移、外部调用耗时
- 项目 CI 必须 `go vet` + `go test` + tracekit 事件覆盖 smoke test
- 只使用 `tracekit` 公共 API；不要解析/依赖内部 ring 槽布局

## 工作包

见 [docs/coordinator/00-overview.md](docs/coordinator/00-overview.md) 与 issues。
