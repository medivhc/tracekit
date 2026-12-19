# tracekit 设计（v0.3 / T-01 起）

> 状态：v0.5.0；T-01 核心、P1/P2 查询、T-03 SDK、T-04 健壮性、T-05 生态接入均已合入主线。
> SDK 与基准见 `sdk/README.md`、`docs/benchmarks.md`。
> 目标：舰队五个项目共用的高性能 trace/事件库；热路径零分配、非阻塞，内存 ring 常驻可查，NDJSON 分段落盘可回放。

## 1. 目标与非目标

**目标**

- `Emit`/`EmitSpan` 热路径：不阻塞业务 goroutine、不分配堆内存。
- 两级缓存：内存 ring（默认 65536 事件）+ NDJSON 分段文件。
- 紧凑、机器可读的事件模型；span 支持跨包父子关系。
- 单二进制查询 CLI：按时间、span、事件名、kv 过滤，输出 JSONL。
- 核心库与 SDK 仅 stdlib，单 module `medivhc/tracekit`；可选 `bridge` 包使用
  纯 Go SQLite 驱动（`modernc.org/sqlite`，无 cgo），只影响 `bridge`/CLI 的
  构建，嵌入 tracekit 的服务不引入该依赖。

**非目标**

- 不做 OpenTelemetry 兼容层；仅在接口上预留 exporter（本版本未实现）。
- 不做采样、聚合、远程传输。
- 不为人类阅读排版（无颜色、无表格输出）。
- 不承诺 fsync 级崩溃持久性（见 §6.4）。

## 2. 公开 API

```go
func Init(cfg Config) (*Tracer, error)
func Default() *Tracer

type Config struct {
    Capacity      int           // ring 事件数，向上取 2 的幂；默认 65536
    Dir           string        // 默认 NDJSON 落盘目录；空 = 仅内存（除非设置 Backend）
    Backend       Backend       // 可选存储后端；nil 时按 Dir 选择 NDJSON 或仅内存
    SegmentBytes  int64         // 单段阈值；默认 8 MiB
    FlushInterval time.Duration // 后台 drain/flush 周期；默认 100ms
    MinLevel      Level         // 低于此级别直接丢弃；默认 LevelTrace
}
```

`Init` 同时把 tracer 设为进程默认实例；包级函数在未 `Init` 时为空操作（no-op），不会 panic。

### 2.1 事件写入

```go
func (t *Tracer) Emit(level Level, event string, kv ...Field)
func (t *Tracer) EmitSpan(s Span, level Level, event string, kv ...Field)

// 进程默认实例的等价形式
func Emit(level Level, event string, kv ...Field)
func EmitSpan(s Span, level Level, event string, kv ...Field)
```

`Level`：`LevelTrace < LevelDebug < LevelInfo < LevelWarn < LevelError < LevelFatal`。

`Field` 不使用 `interface{}`，避免装箱：

```go
Str(key, value string) Field
Int(key string, value int64) Field
Uint(key string, value uint64) Field
Bool(key string, value bool) Field
Float(key string, value float64) Field
Dur(key string, value time.Duration) Field // 以纳秒整数编码
```

### 2.2 Span 嵌套

```go
type Span struct {
    TraceID  uint64
    ID       uint64
    ParentID uint64
    StartNS  int64
}

func (t *Tracer) NewSpan(parent Span) Span
func (t *Tracer) StartSpan(parent Span, name string) Span // 附带 span.start 事件
func (t *Tracer) End(s Span)                              // 附带 span.end + dur 事件

func (t *Tracer) StartSpanContext(ctx context.Context, name string) (context.Context, Span)
func SpanFromContext(ctx context.Context) (Span, bool)
func (t *Tracer) EndSpanContext(ctx context.Context)
```

`Span` 是小值类型，跨包直接传值或放 `context` 即可；父子关系通过 `TraceID`/`ParentID` 字段表达，不依赖进程内全局表。

### 2.3 查询与生命周期

```go
func (t *Tracer) Snapshot() []Event          // 当前 ring 内容，旧→新
func (t *Tracer) Query(f QueryFilter) ([]Event, error)
func Query(f QueryFilter) ([]Event, error)   // 按文件/Dir 查询

func (t *Tracer) Flush() error               // 同步 drain + flush
func (t *Tracer) Close() error               // 停后台、drain、flush、关段

func (t *Tracer) Stats() Stats
```

`Snapshot` 逐槽 `TryLock`，遇到正在写入的槽直接跳过，不等待、不改变 `readPos`，因此不会消费 ring。

关闭协议（T-04）：

1. `Close` 先置 `closed` 水位，再停后台 goroutine；
2. 等待 `inflight` writer 清零（水位后到达的 emit 不写 ring，只增加 `Stats.Rejected`）；
3. 最后一次同步 drain + flush，关闭当前段；`Dir` 为空时跳过该步（无 sink）；
4. `Close` 幂等；`Flush` 在关闭后返回 `ErrClosed`；`Stats/Snapshot/Query/LastError`
   仍可读，便于进程退出前诊断。

## 3. 事件模型

### 3.1 内存事件

每个事件逻辑字段：

| 字段 | 类型 | 说明 |
|---|---|---|
| `v` | int | schema 版本，当前 `1` |
| `ts` | RFC3339Nano string | UTC 时间 |
| `ts_ns` | int64 | Unix 纳秒，查询排序/过滤使用 |
| `level` | string | `trace/debug/info/warn/error/fatal` |
| `trace` | hex string | 32/64 位 id，`0x` 前缀；无 span 时为 `"0"` |
| `span` | hex string | 当前 span id |
| `parent` | hex string | 父 span id，根 span 为 `"0"` |
| `event` | string | 事件名，建议 `模块.动作`，如 `queue.enqueue` |
| `kv` | object | 结构化字段 |
| `trunc_kv` / `trunc_name` | bool | 载荷截断标记，仅截断时出现 |

NDJSON 行示例：

```json
{"v":1,"ts":"2026-12-12T02:30:00.123456789Z","ts_ns":1765506600123456789,"level":"info","trace":"0x9f2c01aa","span":"0x9f2c01ac","parent":"0x9f2c01ab","event":"queue.enqueue","kv":{"queue":"inbound","len":42,"sampled":false}}
```

### 3.2 定长槽与截断

- 事件名最多 48 字节；kv 渲染后最多 256 字节。
- kv 在 emit 时直接渲染为 JSON object body，写入槽内定长数组，不保留调用方字符串指针（因此调用方可以复用/释放自己的缓冲区）。
- 若下一个字段放不下：整对 `k:v` 回滚，`trunc_kv=true`，`Stats().Truncated++`；不会产生半截 JSON。
- 数字使用 `strconv.Append*` 写入栈上小数组；字符串转义逐字节检查剩余预算，绝不让 `append` 扩容。

## 4. Ring buffer

### 4.1 布局

- `slots []ringSlot`，容量向上取 2 的幂，默认 65536；单槽约 360 B，64k 约 23 MiB。
- `writePos atomic.Uint64`：生产者用 `Add(1)` 领取全局序号，槽下标 `pos & (capacity-1)`。
- `readPos atomic.Uint64`：后台写盘（或显式 `Flush`）消费到的序号。
- 每槽独立 `sync.Mutex`；生产者/读者均只用 `TryLock`，任何一方都不会等待。

### 4.2 非阻塞与丢包计数

`Dropped` 的口径是**已经进入 ring 但最终没能保留的事件数**，由两部分组成：

1. **覆盖丢包**：`Emit` 领到 `pos` 时，若 `pos >= readPos + capacity`，说明该槽中的旧事件尚未被消费者读走，即将被覆盖，`Dropped++`。
2. **竞争丢包**：槽 `TryLock` 失败（消费者正在读取），当前事件无法写入，`Dropped++`。

`Emitted` 等于 `writePos`（通过级别过滤的事件才领取序号）。无消费者、单生产者、容量 `C`、写入 `N > C` 时，稳态满足：

```
Dropped = N - C
Snapshot().Len = C
```

写入超过容量后保留的是**最新**的 `C` 条（丢最旧）。`Snapshot` 按绝对序号遍历，能自动跳过已覆盖的槽，输出保持时间顺序。

> 注意：p99 极端情况下（生产者恰好撞上读者持锁）会丢“当前新事件”而非最旧事件，这是保证不阻塞的代价；该情况计入 `Dropped`。

`Close` 之后到达的 emit 不属于 ring 丢包，单独计入 `Stats.Rejected`；`Stats.Closed`
标识关闭状态，便于 metrics 区分“容量不足”和“关闭后误写”。

### 4.3 为什么零分配

- 事件字段全部是定长数组/值类型，ring 在 `Init` 时一次性分配。
- `Field` 是值类型，不含接口；variadic `[]Field` 不逃逸到堆（`testing.AllocsPerRun == 0` 验证）。
- kv 编码只写入槽内已有数组，不 `append` 扩容、不 `fmt`、不 `time.Format`。
- 时间戳只调用一次 `time.Now().UnixNano()`。

## 5. Span 设计

- 根 span：`NewSpan(Span{})` 分配新的 `TraceID` 和 `ID`。
- 子 span：`NewSpan(parent)` 继承 `TraceID`，`ParentID = parent.ID`，分配新 `ID`。
- `ID` 由 `crypto/rand` 生成的基值 + 原子计数器构成，进程内唯一、无需锁表。
- 跨包传播有两种方式：
  1. 值传递：把 `Span` 放进函数参数/结构体；
  2. 上下文传递：`StartSpanContext` 写入 `context`，下游 `SpanFromContext` 读取。
- `StartSpan` / `End` 会自动产生 `span.start`、`span.end`（`span.end` 带 `dur` 纳秒），业务事件用 `EmitSpan` 挂到当前 span。
- 事件里的 `span` 表示事件所属 span，`parent` 表示其父 span；`trace` 标识整条链路。

## 6. 落盘（NDJSON 分段）

默认存储后端是 `NDJSONBackend`，接口与自定义实现见
[存储后端 Backend/Sink](backends.md)。落盘生命周期如下。

### 6.1 写入路径

- `Init(Config{Dir: ...})` 打开默认 `NDJSONBackend`（或 `Config.Backend` 指定的
  自定义 Sink），启动一个后台 goroutine，每 `FlushInterval` 执行：`drain` ring →
  渲染 NDJSON → 交给 `Sink.WriteLine`（默认实现写 `bufio.Writer`，64 KiB）→ flush。
- `drain` 从 `readPos` 顺序读取，遇到 `TryLock` 失败则本轮停止，下个周期重试；若发现 `writePos-readPos > capacity`，直接跳到 `writePos-capacity`，被覆盖事件已由 `Emit` 计入 `Dropped`。
- 单条事件渲染在 `flushMu` 内完成；`Close` 会停止后台 goroutine，再同步 drain 一次，确保容量内的存量事件落盘。
- `WriteErrors` 记录 I/O 错误；失败行不再重试（避免阻塞 ring 消费），并通过 `Stats` 暴露。

### 6.2 分段与命名

- 文件名：`tracekit-<runStartUnixNano>-<seq:06d>.ndjson`。
- 写完一行后若 `segBytes + len(line) > SegmentBytes` 且当前段非空，则 flush、关闭、创建下一段。
- 段文件不可变；查询按文件名排序即可获得写入顺序。

### 6.3 并发

- 生产者只碰 ring 与原子计数；`flushMu` 只保护 Sink 调用，不进入 `Emit`。
- 全部 Sink 状态只在后台 goroutine 或 `Flush`/`Close` 中访问，后者通过
  `flushMu` 串行化；自定义 Sink 因此不需要内部加锁。

### 6.4 持久性边界

- `bufio.Flush` 只把数据交给内核，不调用 `fsync`。进程崩溃最多丢最后一个 flush 周期；机器断电可能丢更多。
- 段文件按行追加；若进程在写一行中途崩溃，最后一行可能不完整。查询会忽略“没有换行符的末行”（看作仍在写入），其余坏行默认返回带文件名/行号的错误；`--skip-bad` 可跳过。单行上限 8 MiB，超过视为损坏。

## 7. 查询

### 7.1 库 API

```go
type KVFilter struct {
    Key, Value string
    Op string // "", "=", "!=", "~", "!~", ">", ">=", "<", "<=", "exists", "!exists"
}

type QueryFilter struct {
    Files []string      // 显式文件或目录
    Dir   string        // 读取 Dir 下所有 *.ndjson
    Trace, Span, Parent *uint64
    Event string        // 精确名或 path.Match 通配（* ? [）
    KV    []KVFilter
    Since, Until time.Time // 闭区间
    MinLevel *Level
    Limit int
    SkipBad bool        // 跳过坏行而不是整次查询失败
}

func Query(f QueryFilter) ([]Event, error)
func Scan(f QueryFilter, fn func(Event) error) error
```

- 文件按名字排序，事件按文件内顺序输出。
- 存在头部过滤时，文件扫描先用保守行级预筛选跳过可证明不匹配的规范 ASCII 行；
  只有整行 `json.Valid` 通过才跳过完整解码，其余回退 `decodeWireHeader`，
  诊断、计数与过滤结果不变。
- `KV` 比较使用解码后的字符串表示（`json.Number` 保留原始数字文本）；`~` 为子串，排序操作符按数字/duration 比较，非数值不匹配。
- 缺失字段满足 `!=`、`!~`、`!exists`；其余操作符要求字段存在。
- `Limit` 达到即停止读取；跨文件累计。
- 无换行符的末行视为写入中并忽略；坏行默认报错，`SkipBad` 跳过；单行上限 8 MiB。

### 7.2 CLI

```bash
go build -o /usr/local/bin/tracekit ./cmd/tracekit

tracekit query --dir ./trace-data
tracekit query --dir ./trace-data --event 'queue.*' --level warn
tracekit query --file a.ndjson,b.ndjson --span 0x9f2c01ac
tracekit query --dir ./trace-data --kv queue=inbound --since 2026-12-12T02:00:00Z
tracekit query --dir ./trace-data --until 2026-12-12T03:00:00Z --limit 100
tracekit query --dir ./trace-data --last 10m --format text
tracekit query --dir ./trace-data --last 10m --format logfmt
cat seg.ndjson | tracekit query - --event 'queue.*'
tracekit query --examples
tracekit stats --dir ./trace-data
tracekit tail --dir ./trace-data -f -n 0 --level warn
```

- `--file` 可重复或逗号分隔；也可把文件作为位置参数。
- `--file -`（或位置参数 `-`）从 stdin 读 NDJSON，必须作为唯一输入源；`-` 可以写在过滤参数之前。
- `--span/--trace/--parent` 接受十进制或 `0x` 十六进制。
- `--since/--until` 接受 RFC3339(Nano)、日期、Unix 秒/纳秒、相对时长（`10m`）以及 `now/today/yesterday`；`--last D` 等价于最近 D，不能与 `--since/--until` 同时使用。
- `--kv` 支持 `k=v`、`k!=v`、`k~substr`、`k!~substr`、`k>=n` 及存在性 `k`/`!k`；可重复（AND）。
- `--skip-bad` 跳过损坏行；`tail -f` 跟随轮转，`-n` 控制回溯条数，`-f=false` 打印快照后退出。
- `--format jsonl`（默认）输出一行一事件，可直接接 `jq`/脚本或再次作为 `query -` 的输入；`--format text` 输出人类可读表头与缩进 kv；`--format logfmt` 输出单行 `key=value`（字段顺序固定、kv 按 key 排序、按需加引号），适合 grep/awk。
- `query --help`/`--examples`/`tracekit help query` 提供过滤语法与可复制示例；未知参数会给出 `did you mean --format?` 建议，缺失/错误的 `--dir/--file`、事件 glob、level 在扫描前报错。
- stdin 的 EOF 是确定的：管道最后一行没有换行也会被解析；文件输入仍忽略写入中的半行。

### 7.3 多语言 SDK

- Go：`sdk/go/tracekitx`。在 tracekit 之上提供环境变量配置（`<PREFIX>_TRACE*`）、进程根 span、nil-safe 的 `Emit/EmitError/Start/End`、`http.request.start/end` 中间件与 `X-Trace-ID`。热路径仍是 0 alloc。
- Python：`sdk/python/tracekit_embed`。仅 stdlib，后台线程 + 有界 ring + 轮转 NDJSON；schema 与 Go 完全一致，`Dur` 编码为纳秒整数。读侧 `Reader/QueryFilter/KVFilter` 复刻 Go 查询语义，支持 `scan/query/count/aggregate/aggregate_groups`（`count/sum/avg/p50/p90/p95/p99`、`kv:KEY` 分组与 CSV 导出）。
- 跨语言契约：`TestPythonSDKInterop` 调用 `python3` 生成事件后用 Go `Query` 读回，校验字段、span 归属和 `--kv dur>=1ms`；`TestPythonReadSDKInterop` 反向用 Go 写、Python 读；Python/CLI 过滤与聚合结果逐条对比见 `test_cli_contract.py`。
- 真实接入模板：`example/fleet-integration` 复刻 fwdstack（采样/conntrack/NAT/queue drop）与 certwarden（ACME/保存/分发/重载/HTTP 中间件）。

### 7.4 SQLite 历史桥（P5）

NDJSON 分段适合实时 tail，但跨天历史与带索引的即席查询需要数据库。`bridge`
包把分段增量落入 SQLite（`medivhc/tracekit/bridge`），CLI 入口为
`tracekit bridge sync|query|stats|info`。

- **幂等增量**：每个源文件在 `ingest_state` 里记录字节偏移；偏移与事件在同一个
  事务提交，进程崩溃后从最后提交处继续，不重复、不丢失完整行。
- **只消费完整行**：末尾无换行的半行留到下一轮；`UNIQUE(source, line_offset)`
  兜底重复插入；文件变短视为轮转/截断，删除该源旧行后从 0 重放。
- **schema**：`events(ts_ns, level, level_name, trace, span, parent, event, kv,
  raw, source, line_offset, line_no, ingested_ns)`，`raw` 保留原始行；按
  `ts_ns`、`(level, ts_ns)`、`(event, ts_ns)`、`trace`、`span` 建索引。
- **查询语义一致**：SQL 先做时间/级别/id 预过滤，再用 `tracekit.MatchEvent`
  做 event glob 与 kv 过滤，因此与 NDJSON 路径完全一致；结果按 `ts_ns, id` 排序。
- **并发**：WAL + `busy_timeout=5000`，单写者（bridge）与多读者（query）可同时
  工作；`SetMaxOpenConns(1)` 让 ingest 串行化。
- **依赖例外**：SQLite 无 stdlib 实现，使用纯 Go 的 `modernc.org/sqlite`。这是
  D1 的明确例外，仅 `bridge` 与 `cmd/tracekit` 引用；库/SDK 的导入图仍为 stdlib。

使用、schema、运维与限制见 [`docs/p5-bridge.md`](p5-bridge.md)。

## 8. 性能

测量环境：Linux，Intel i7-12700，Go 1.23.1 / Python 3.8.10，详见
[`docs/benchmarks.md`](benchmarks.md)。

```bash
go test -run '^$' -bench 'Benchmark(Emit|EmitSpan)' -benchmem -count=3 .
go test -run '^$' -bench 'BenchmarkSDKEmit' -benchmem ./sdk/go/tracekitx
```

| 基准 | 场景 | 结果 |
|---|---|---|
| `BenchmarkEmit` | 3 个 kv 字段，普通事件 | **108.8–113.6 ns/op，0 B/op，0 allocs/op** |
| `BenchmarkEmitSpan` | 3 个 kv 字段，带 span | **111.4–127.4 ns/op，0 B/op，0 allocs/op** |
| `BenchmarkSDKEmit` | `tracekitx` 包装层 | **110.5–122.5 ns/op，0 B/op，0 allocs/op** |

满足硬指标：`< 200ns`、`testing.AllocsPerRun == 0`。基准中 ring 会自然环绕，覆盖了稳态丢包路径。
查询（20k 事件）约 4.1–4.9µs/条、38–46 MB/s，全量 Query 约 10–12 QPS；
主要成本是 JSON 解码。Python SDK 为便利优先，约 8µs/事件。完整数据与复现命令
见 `docs/benchmarks.md`。

T-02 补充了 ring 查询、NDJSON 查询与 flush 基准；完整机器环境、三轮原始数据和解读见 [benchmarks.md](benchmarks.md)。

## 9. 测试矩阵

- `TestEmitZeroAlloc`：无字段/三字段/span 三种调用 `AllocsPerRun == 0`。
- `TestRingOverflowDropsOldestAndCountsExactly`：容量 1024、写 3000，`Dropped == 1976`，快照 1024 条且为最新。
- `TestDropCountWithConcurrentProducers`：4 生产者无消费者，校验丢包数下界 `total-capacity` 且不超过总事件数；同槽竞争可能额外丢新事件。
- `TestConcurrentEmitStress`：8×4000 并发写入，事件归属逐 goroutine 校验。
- `TestConcurrentSnapshotWithWriters`：读写并发，快照不越界；配合 `go test -race` 验证无数据竞争。
- `TestNDJSONPersistRotateAndQuery`：500 事件、多段轮转、Close 后回放，校验 span/事件/kv/级别/时间窗/limit。
- `TestNDJSONNoDropsWhenSinkKeepsUp`：消费者跟得上时 `Dropped == 0`。
- `TestSpanNestingAndContextPropagation`：根/子/孙 span 的 trace、parent、start/end 事件。
- `TestEventJSONRoundTrip` / `TestParseIDAndTime`：wire 编解码与 CLI 参数解析。
- `sdk/go/tracekitx`：环境变量、根/子 span、错误字段、HTTP 中间件、nil/禁用 runtime。
- `TestEmitAfterCloseIsRejectedAndCounted` / `TestRuntimeCloseSemantics`：关闭后 emit 计入 `Rejected`，`Flush` 返回 `ErrClosed`，二次 `Close` 幂等。
- `TestSinkWriteErrorSurfacesInStatsAndLastError`：删除段目录强制轮转失败，`WriteErrors/LastError/Close` 返回可观测错误，emit 不阻塞。
- `TestCloseConcurrentWithWritersKeepsAccounting`：Close 与 8 writer 并发，校验 `Emitted + Rejected == 总尝试数`。
- `TestRuntimeConcurrentWriters`：SDK 16×1000 并发写入，逐 worker 校验条数。
- `TestRuntimeRingFullDropCount` / `TestEmitErrorDoesNotMutateCallerKV`：ring 满计数与错误字段合并不改调用方切片。
- `example/sdk-{minimal,http,workers}`：三个最小 SDK 示例的确定性测试。
- `TestPythonSDKInterop`：Python SDK 产出 → Go `Query` 的跨语言契约。
- `TestPythonReadSDKInterop`：Go SDK 产出 → Python `Reader` 的事件/kv/trace 过滤与聚合契约。
- `test_reader.py` / `test_cli_contract.py`：Python 读侧单测与 CLI 过滤/聚合一致性。
- `example/fleet-integration`：fwdstack + certwarden 双链路事件与 HTTP 中间件 smoke。
- `bridge`：幂等/增量/半行等待/坏行与超长行/截断重放/`--from end`/过滤语义/统计。
- `cmd/tracekit` bridge：sync→query/stats/info、`--watch` 跟随追加、参数校验。

验收命令：

```bash
GOPROXY=https://goproxy.cn,direct go build ./...
GOPROXY=https://goproxy.cn,direct go vet ./...
GOPROXY=https://goproxy.cn,direct go test ./...
GOPROXY=https://goproxy.cn,direct go test -race ./...
```

## 10. 版本与演进

- schema 版本写入每行的 `v` 字段；新增字段保持向后兼容，删除/改义需升 `v`。
- 预留 exporter 接口位置：落盘消费端目前是内置 NDJSON writer，后续可在 `drain` 后接 fan-out exporter，不影响 ring/emit 契约。
- `Dropped` 语义固定为“进入 ring 但未保留”；若未来引入采样，采样丢弃不计入 `Dropped`，应单列 `SampledOut`。
