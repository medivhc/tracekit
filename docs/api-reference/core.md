# 核心 Go 包 API 参考

> 包：`medivhc/tracekit` · 适用：v0.5.x（`Version = "0.5.0"`）
> 关联：[API 参考总览](../api-reference.md)、[设计文档](../DESIGN.md)、
> [存储后端](../backends.md)、[线格式契约](../sdk-wire-contract.md)

核心包负责 ring buffer、span、NDJSON 落盘和只读查询。服务端通常直接用
[Go embed SDK](go-sdk.md)；需要自定义存储后端、做只读查询或只依赖核心包时
使用本页的公开面。

## 1. 生命周期与包级入口

| 符号 | 签名 | 说明 |
| --- | --- | --- |
| `Version` | `const Version = "0.5.0"` | 模块版本，与事件 schema `v` 无关 |
| `Init` | `func Init(Config) (*Tracer, error)` | 创建 tracer 并安装为进程默认；再次 Init 替换默认指针，旧 tracer 由调用方关闭 |
| `Default` | `func Default() *Tracer` | 返回最后一次 Init 的 tracer；未初始化时为 `nil` |
| `Close` | `func Close() error` | 关闭进程默认 tracer |
| `ErrClosed` | `var ErrClosed = errors.New("tracekit: closed")` | 关闭后 `Flush` 返回的哨兵错误 |

`Config` 的零值可用：64k ring、仅内存。

| 字段 | 类型 | 默认 | 说明 |
| --- | --- | --- | --- |
| `Capacity` | `int` | `65536` | ring 容量，向上取整到 2 的幂；负值报错 |
| `Dir` | `string` | `""` | 非空时启用默认 NDJSON 后端 |
| `Backend` | `Backend` | `nil` | 自定义存储后端；nil 且 `Dir` 为空时仅内存 |
| `SegmentBytes` | `int64` | `8 MiB` | 分段滚动阈值，同时传给后端 |
| `FlushInterval` | `time.Duration` | `100ms` | 后台 drain/flush 周期 |
| `MinLevel` | `Level` | `LevelTrace` | 低于该级别的事件不进入 ring |

包级快捷方式使用进程默认 tracer：`Emit`、`EmitSpan`、`Snapshot`、`Flush`、
`Close`、`Stats`/`DefaultStats`、`Query`、`StartSpanContext`、
`EndSpanContext`。`Init` 之前调用 emit 是 no-op；`DefaultStats` 返回零值
统计，便于调用方在未初始化时也有稳定的结构可读。

## 2. `*Tracer` 方法

| 方法 | 签名 | 说明 |
| --- | --- | --- |
| `Emit` | `(Level, string, ...Field)` | 写普通事件；并发安全、不阻塞 |
| `EmitSpan` | `(Span, Level, string, ...Field)` | 写到显式 span；零 span 写入零 id，不自动建根 |
| `StartSpan` | `(parent Span, name string) Span` | 创建 span 并写 `span.start` |
| `StartSpanContext` | `(ctx context.Context, name string) (context.Context, Span)` | 创建子 span 并把 span 放进 context |
| `End` | `(Span)` | 写 `span.end` 和耗时 |
| `EndSpanContext` | `(ctx context.Context)` | 结束 context 中的 span |
| `NewSpan` | `(parent Span) Span` | 只创建 span，不写事件；零 parent 开新 trace |
| `Snapshot` | `() []Event` | ring 当前内容，最旧在前；不阻塞 |
| `Flush` | `() error` | 同步 drain 并 flush；无落盘时 no-op，关闭后返回 `ErrClosed` |
| `Close` | `() error` | 停止 writer、drain、关闭 sink；幂等 |
| `Stats` | `() Stats` | 计数器快照 |
| `LastError` | `() error` | 最近一次 sink 写/flush 错误 |
| `Query` | `(QueryFilter) ([]Event, error)` | 默认查询本 tracer 的分段目录 |

`StartSpanContext`/`SpanFromContext` 是跨包传递 span 的方式：把返回的 context
传给下游，下游继续 `StartSpanContext` 或用 `SpanFromContext` 读取。`nil` ctx
会按 `context.Background()` 处理。

## 3. 字段与值类型

字段构造器全部返回 `Field`，热路径不分配、不含 `interface{}`：

| 构造器 | 签名 | wire 类型 |
| --- | --- | --- |
| `Str` | `func Str(key, value string) Field` | string |
| `Int` | `func Int(key string, value int64) Field` | number(int) |
| `Uint` | `func Uint(key string, value uint64) Field` | number(int) |
| `Bool` | `func Bool(key string, value bool) Field` | bool |
| `Float` | `func Float(key string, value float64) Field` | number(float) |
| `Dur` | `func Dur(key string, value time.Duration) Field` | number(int)，纳秒 |

| 类型 | 关键字段/常量 |
| --- | --- |
| `Level` | `LevelTrace`、`LevelDebug`、`LevelInfo`、`LevelWarn`、`LevelError`、`LevelFatal`；`String()` 返回小写 wire 名 |
| `ParseLevel` | `func ParseLevel(string) (Level, bool)`；接受 wire 名及 `warning`/`err`/`critical`/`crit` 别名 |
| `Span` | `TraceID`、`ID`、`ParentID`、`StartNS`；`IsZero()` |
| `SpanFromContext` | `func SpanFromContext(context.Context) (Span, bool)` |
| `Event` | `Version`、`Time`、`TimeNS`、`Level`、`TraceID`、`SpanID`、`ParentID`、`Name`、`KV`、`Truncated`；`MarshalJSON()` |
| `Stats` | `Capacity`、`Emitted`、`Dropped`、`Truncated`、`Written`、`WriteErrors`、`Rejected`、`RingLen`、`Segments`、`Persist`、`Closed` |
| `FieldKind` | `KindString`、`KindInt`、`KindUint`、`KindBool`、`KindFloat`、`KindDuration` |

## 4. 查询 API

`QueryFilter` 全字段可选；空过滤器返回所有选中事件：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `Files` | `[]string` | 显式文件或目录；目录展开为 `*.ndjson` |
| `Dir` | `string` | 读该目录下所有 `*.ndjson`，按文件名排序 |
| `Trace` / `Span` / `Parent` | `*uint64` | id 精确匹配 |
| `Event` | `string` | 精确事件名或 `path.Match` glob |
| `KV` | `[]KVFilter` | 全部条件 AND |
| `Since` / `Until` | `time.Time` | 闭区间；零值表示不限 |
| `MinLevel` | `*Level` | 最低级别（含） |
| `Levels` | `[]Level` | 精确级别集合；与 `MinLevel` 取交集 |
| `Limit` | `int` | 命中上限，跨文件累计；`0` 表示不限 |
| `SkipBad` | `bool` | 跳过坏行而不是整次查询失败 |
| `RequireDir` | `bool` | `Dir` 非空且不存在时报错；零值保持“缺失目录 = 空结果” |
| `Index` | `*SegmentIndex` | 可选段级缓存；纯优化，缺失/过期/不匹配时回退全量扫描 |

`KVFilter{Key, Value, Op}` 的 `Op` 支持：

| `Op` | 语义 |
| --- | --- |
| `""` / `"="` / `"=="` | 字符串精确相等 |
| `"!="` | 不相等；字段缺失也算满足 |
| `"~"` / `"!~"` | 子串包含/不包含；缺失字段满足 `!~` |
| `">"` / `">="` / `"<"` / `"<="` | 数值或 Go duration 比较；非数值不匹配 |
| `"exists"` | 字段存在 |
| `"!exists"` | 字段不存在 |

| 函数 | 签名 | 说明 |
| --- | --- | --- |
| `Query` | `func Query(QueryFilter) ([]Event, error)` | 返回全部匹配事件，文件顺序 |
| `Scan` | `func Scan(QueryFilter, func(Event) error) error` | 流式读取；回调返回错误即停止 |
| `ScanWithStats` | `func ScanWithStats(QueryFilter, func(Event) error) (ScanStats, error)` | 与 `Scan` 同路径，额外返回扫描计数 |
| `Files` | `func Files(QueryFilter) ([]string, error)` | 选择、去重并排序分段 |
| `MatchEvent` | `func MatchEvent(QueryFilter, Event) bool` | 单事件过滤，语义与 Query 一致 |
| `DecodeLine` | `func DecodeLine([]byte) (Event, error)` | 解码一行 NDJSON |
| `DecodeLineAt` | `func DecodeLineAt([]byte, source string, lineNo int) (Event, error)` | 解码一行并把错误前缀为 `source:lineNo` |
| `ParseID` | `func ParseID(string) (uint64, error)` | 十进制或 `0x` 十六进制 id |
| `ParseTime` | `func ParseTime(string) (time.Time, error)` | RFC3339、日期、Unix 秒/纳秒 |

`ScanWithStats` 与 `Query` 走同一条扫描路径，额外返回 `ScanStats`；`Export`
内部也用它统计跳过的坏行。`ScanStats` 的字段是 `Files`、`IndexSkipped`、
`Lines`、`BadLines`、`Skipped`、`Matched`。SDK 侧对应入口为 Go
`Runtime.QueryWithStats`/`Runtime.ScanWithStats`（`tracekitx.ScanStats` 别名）与
Python `query_with_stats`/`scan_with_stats`（`ScanStats`），计数语义相同。
读取路径先对整行做完整 JSON 语法校验并应用时间窗/级别/ID/事件名等头部过滤，
仅对命中或需要 `kv` 过滤的事件构造 `Event.KV` map；T-56 起文件扫描在存在头部
过滤时还会先尝试保守行级预筛选：只有整行 `json.Valid` 通过且能证明头部不匹配
才跳过完整结构解码，转义/非 ASCII/大小写折叠键、字段类型异常、仅 `ts` 时间
回退与复杂 glob 均回退完整解码，因此输出、错误诊断、统计与 `SkipBad` 计数
不变。`DecodeLine`/`DecodeLineAt` 仍立即解码 `kv`；Python 读侧仍按整行
`json.loads` 解码。

### 4.1 段级索引

索引是**纯优化**：条目缺失、过期或格式损坏时回退全量扫描，查询结果不变。

| 符号 | 签名/字段 | 说明 |
| --- | --- | --- |
| `SegmentIndexVersion` | `const = 1` | 索引 schema 版本；读取未知版本直接报错 |
| `SegmentIndexFilename` | `const = ".tracekit-index.json"` | 默认缓存文件名；刻意不以 `.ndjson` 结尾 |
| `SegmentIndex` | `Version`、`Generated`、`Segments` | 分段路径 → `SegmentInfo` |
| `SegmentInfo` | `Path`、`Size`、`ModTimeNS`、`Bytes`、`Lines`、`BadLines`、`MinTS`、`MaxTS`、`Schema`、`Events`、`Levels` | 单分段元数据；`Size`/`ModTimeNS` 用于失效判断 |
| `DefaultSegmentIndexPath` | `func DefaultSegmentIndexPath(dir string) string` | 返回 `<dir>/.tracekit-index.json` |
| `BuildSegmentIndex` | `func BuildSegmentIndex(QueryFilter) (*SegmentIndex, error)` | 扫描选中分段并生成索引；坏行计入 `BadLines`，不中断 |
| `LoadSegmentIndex` | `func LoadSegmentIndex(path string) (*SegmentIndex, error)` | 读取索引；坏 JSON/未知版本报错 |
| `(*SegmentIndex).Save` | `func (idx *SegmentIndex) Save(path string) error` | 原子写出；拒绝 `.ndjson` 目标 |
| `(*SegmentIndex).Allows` | `func (idx *SegmentIndex) Allows(QueryFilter, name string) bool` | 判断某分段是否可能命中；无法确认时返回 true（回退扫描） |
| `IndexCheck` / `(*SegmentIndex).Check` | `Check(QueryFilter) (IndexCheck, error)`；`OK() bool` | 诊断缓存新鲜度，不修改索引或分段 |
| `IndexEntry` / `IndexEntryStatus` | `Path`、`Status`、`Reason`；`IndexFresh`/`IndexStale`/`IndexMissing`/`IndexUntracked` | 单条健康检查结果 |

`QueryFilter.Index` 可附加到 `Query`、`Scan`、`Aggregate`、`AggregateGroups`
和 `Export`，它们在内部共享同一条扫描路径。索引的构建、失效规则与 CLI
用法见 [SDK 段级索引缓存与流式批量导出](../sdk-cache-export.md)。

### 4.2 流式批量导出

| 符号 | 签名/字段 | 说明 |
| --- | --- | --- |
| `ExportJSONL` / `ExportJSONArray` / `ExportCSV` | `const "jsonl"` / `"json-array"` / `"csv"` | 导出格式；零值等价 `jsonl` |
| `ExportOptions` | `Format`、`Gzip`、`Columns`、`Limit`、`Overwrite`、`Context`、`OnProgress` | `Limit` 覆盖过滤器上限；`Context` 在事件之间取消 |
| `ExportStats` | `Matched`、`Written`、`Skipped`、`Bytes`、`Errors`、`Elapsed` | `Bytes` 为写出的（压缩后）字节数 |
| `Export` | `func Export(io.Writer, QueryFilter, ExportOptions) (ExportStats, error)` | 流式写出，不先物化结果集 |
| `ExportFile` | `func ExportFile(path string, QueryFilter, ExportOptions) (ExportStats, error)` | 同目录临时文件 + rename 原子写；默认拒绝覆盖 |
| `NewEventEncoder` | `func NewEventEncoder(io.Writer, format string, columns []string) (*EventEncoder, error)` | 校验格式/列并立即写表头或开头定界符 |
| `(*EventEncoder).Encode` | `func (e *EventEncoder) Encode(*Event) error` | 写单条事件 |
| `(*EventEncoder).Close` | `func (e *EventEncoder) Close() error` | `json-array` 必须调用以写出结尾 `]` |
| `EventCSVHeader` | `var = []string{"ts", ...}` | 稳定 CSV 默认列；`kv` 以紧凑 JSON 放在最后一列 |

`Export` 与 `ExportFile` 的输出字节与 `tracekit query --format ...` 和
Python `Reader.export` 一致；`Gzip` 不改变目标路径，需要 `.gz` 的调用方
自行拼名。格式与列顺序的跨端契约见
[查询输出稳定性](../query-output-stability.md)。

### 4.3 编码与统计辅助

| 符号 | 签名 | 说明 |
| --- | --- | --- |
| `EncodedKVBytes` | `func EncodedKVBytes([]Field) (int, bool)` | 返回紧凑 JSON kv 字节数；是否放得下当前 256B 上限 |
| `Event.MarshalJSON` | `func (e Event) MarshalJSON() ([]byte, error)` | 单事件 wire 编码；字段顺序由契约测试固定 |

`EncodedKVBytes` 与 `Export`/`EventEncoder` 共用同一套字段编码，用于在
emit 之前做预算检查（见 Go SDK 的 `FieldBudget`）。

## 5. 存储后端

| 符号 | 签名/字段 | 说明 |
| --- | --- | --- |
| `Backend` | `Open(BackendConfig) (Sink, error)` | 后端工厂；每次 Init 调用一次 |
| `BackendConfig` | `Dir`、`SegmentBytes`、`StartNS` | Init 时派生，Open 后不得保留 |
| `Sink` | `WriteLine([]byte) error`、`Flush() error`、`Close() error` | 单 writer 串行调用；`WriteLine` 收到含换行的完整行，切片会被复用 |
| `NDJSONBackend` | `struct{}` | 默认后端，写时间戳分段 |
| `SinkStatser` | `SinkStats() SinkStats` | 可选接口，暴露 `Segments` |
| `SinkStats` | `Segments uint64` | 后端计数器 |

自定义后端的最小实现与测试约束见 [存储后端 Backend/Sink](../backends.md)。

## 6. 生命周期与错误语义

- ring 满时丢最旧并累计 `Stats.Dropped`；emit 永不阻塞、不返回错误。
- `Close` 幂等；关闭后 emit 只增加 `Stats.Rejected`，不 panic。
- `Flush` 在 `Close` 后返回 `ErrClosed`；`Snapshot`/`Query`/`Stats`/`LastError`
  关闭后仍可读。
- `Query` 未提供 `Dir`/`Files` 时返回空结果；空目录同样是合法的“暂无数据”。
  缺失的 `Dir` 默认也按空结果处理；设置 `QueryFilter.RequireDir` 后可改为
  返回 `tracekit: query: dir "...": no such file`。`Dir` 指向文件始终报错，
  并提示改用 `Files`。
- 单行上限 8 MiB；`SkipBad` 只跳过坏行，不掩盖 I/O 错误。
- `Init` 拒绝负的 `Capacity`/`SegmentBytes`/`FlushInterval`；`SegmentBytes` 和
  `FlushInterval` 为零时使用默认值。

## 7. 验证

```bash
go test . -count=1
go test . -run 'TestEmit|TestQuery|TestSpan|TestContract' -v
go vet ./...
```

## 8. T-58 复核补记：Python 读侧头部预筛选

> 2026-12-20 追加；不改动 §4 既有正文。§4 末句“Python 读侧仍按整行
> `json.loads` 解码”是 T-53/T-56 时的历史备注；T-57 起 Python `_scan` 也启用
> 保守行级头部预筛选（规范行可证明不匹配且尾部校验通过才跳过 `json.loads`，
> 不确定/畸形输入回退 `decode_line`，输出/诊断/计数不变），契约见
> [`sdk-py-contract.md`](../sdk-py-contract.md) §9 与
> [`contract-matrix.md`](../contract-matrix.md) §5，端到端及隔离基准见
> [`benchmarks.md`](../benchmarks.md) §40/§42。

## 9. 导出展示格式（T-58）

§4 中导出格式常量与说明由本节扩展（旧编号与三格式行为不变）：

| 名称 | 值/说明 |
| --- | --- |
| `ExportText` | `"text"`：固定时间戳 `2006-01-02T15:04:05.000Z`、`%-30s` 事件名与排序 kv 块（缩进 4 空格、100 字节折行） |
| `ExportTable` | `"table"`：固定宽度表头 `TIME LEVEL EVENT TRACE SPAN PARENT KV`，每事件一行；编码器创建时即写表头，空结果也只输出表头 |
| `ExportLogfmt` | `"logfmt"`：单行 `ts=<RFC3339Nano> level=<小写> event=<BareOrQuoted> trace/span/parent=<0x id> [truncated=true] ...`，kv 键排序 |

`NewEventEncoder`/`Export`/`ExportOptions.Format` 接受上述三种格式及
`jsonl`/`json-array`/`csv`（保留 `json`/`ndjson`/`array`/`json-arr` 别名）；
未知格式错误列出六项。`ExportFile` 的原子写、覆盖保护、gzip 与统计计数对
六种格式一致。`text`/`table`/`logfmt` 的渲染与 CLI 共用同一字节契约；
`cmd/tracekit/export_display_test.go` 在空结果/全量/过滤场景逐字节对照
`tracekit query`，Go/Python parity 覆盖 `text-all`、`table-warn`、
`logfmt-http`。CLI `query` 与 `bridge query` 六种格式均复用
`tracekit.EventEncoder`；`tail` 继续支持 `raw/jsonl/text/table/logfmt`。

## 10. T-60 复核补记：六格式导出隔离基准

> 2026-12-20 追加；不改动 §9 的导出契约与常量。T-60 复核确认 §9 所列六
> 格式常量、空结果表头/空输出、`Export`/`ExportFile`/`EventEncoder` 语义与
> CLI `query`/`bridge query` 共用编码器的行为与代码及测试一致。

- 新增 [`export_bench_test.go`](../../export_bench_test.go) 的
  `BenchmarkEventEncoderFormats`，对六种格式逐一执行两次完整编码生命周期并
  校验确定性与格式不变量后，再计时单次 `EventEncoder.Encode`（目标
  `io.Discard`，不含扫描/文件 I/O/表头创建）。
- 复现：

```bash
go test . -run '^$' -bench '^BenchmarkEventEncoderFormats$' -benchmem \
  -benchtime=200ms -count=3
```

- 实测与跨端对照见 [`docs/benchmarks.md`](../benchmarks.md) §45，
  契约覆盖见 [`docs/contract-matrix.md`](../contract-matrix.md) §10。

## 11. T-61 复核补记：分组聚合读侧基准

> 2026-12-20 追加；不改动 §9/§10 的导出契约与常量。本节只记录
> `Runtime.AggregateGroups` 的读侧行为复核与新增基准。

- `AggregateGroups(filter, mode, field, groupBy, top)` 的分组维度
  （`level|event|trace|span|parent|kv:KEY`）、行序（值降序、组名升序）、
  `top` 前缀语义、`AggResult` 的 `Events/Samples/Skipped/Value` 口径与空
  `groupBy`/非法 `group_by`/`top<0` 的错误文案与代码及测试一致，未变更。
- 新增 [`sdk/go/tracekitx/agg_groups_bench_test.go`](../../sdk/go/tracekitx/agg_groups_bench_test.go)：

```bash
go test ./sdk/go/tracekitx -run 'TestAggregateGroupsFixedWorkloadOracle' -count=1
go test ./sdk/go/tracekitx -run '^$' -bench '^BenchmarkSDKAggregateGroups' \
  -benchmem -benchtime=300ms -count=3
```

- `TestAggregateGroupsFixedWorkloadOracle` 直接遍历 `bench/workload.At(i)`
  复算 level/event/kv:queue 分布，与 `AggregateGroups` 逐组比对计数与值，
  并校验 `count`/`p95` 的样本口径、行序与 `top` 前缀；三个基准每轮断言
  组数，组数不符即 `b.Fatal`，避免「少分组所以更快」的假加速。
- 实测与跨端对照见 [`docs/benchmarks.md`](../benchmarks.md) §50，
  契约覆盖见 [`docs/contract-matrix.md`](../contract-matrix.md) §15。

## 12. T-66 追加：追加章节索引与导出/索引示例

> 2026-12-21 追加；基线 `origin/main@a974949`。§1–§11 的 API 表与正文不变，
> 本节只汇总本页追加章节，并给出 §4.1/§4.2 与 §9 的复制入口。

| 章节 | 主题 | 关联 |
| --- | --- | --- |
| §8 | Python 读侧头部预筛选复核（T-57/T-58） | [sdk-py-contract §9](../sdk-py-contract.md)、[benchmarks §42](../benchmarks.md) |
| §9 | 导出展示格式 `ExportText`/`ExportTable`/`ExportLogfmt`（T-58） | [benchmarks §43](../benchmarks.md)、[contract-matrix §10](../contract-matrix.md) |
| §10 | 六格式导出隔离基准复核（T-60） | [benchmarks §45](../benchmarks.md) |
| §11 | `AggregateGroups` 读侧基准与固定语料 oracle（T-61） | [benchmarks §50](../benchmarks.md)、[contract-matrix §15](../contract-matrix.md) |
| §12 | 本节索引与示例（T-66） | [benchmarks §52](../benchmarks.md)、[ROADMAP §16](../ROADMAP.md) |

示例：给 `QueryFilter` 附加段级索引并以 `table` 格式原子导出，输出与
`tracekit query --dir ./traces --event 'http.*' --format table` 逐字节一致：

```go
f := tracekit.QueryFilter{Dir: "./traces", Event: "http.*"}
idx, err := tracekit.BuildSegmentIndex(f)
if err != nil {
	return err
}
if err := idx.Save(tracekit.DefaultSegmentIndexPath("./traces")); err != nil {
	return err
}
f.Index = idx

stats, err := tracekit.ExportFile("./http.table", f, tracekit.ExportOptions{
	Format:    tracekit.ExportTable,
	Overwrite: true,
})
if err != nil {
	return err
}
log.Printf("matched=%d written=%d bytes=%d", stats.Matched, stats.Written, stats.Bytes)
```

索引缺失/过期时删除缓存或重建即可，查询结果不依赖缓存；健康检查用
`idx.Check(f)`（见 §4.1）。更完整的 Go SDK 示例见
[go-sdk §9](go-sdk.md)，CLI 等价命令见 [cli §14](cli.md)。

验证命令追加：

```bash
go test . -run 'TestDocsAPIReferenceSurfaces|TestDocsLinkIntegrity' -count=1 -v
go test . -run '^$' -bench '^BenchmarkEventEncoderFormats$' -benchmem -benchtime=200ms -count=3
```

## 13. T-72-par-sdk 追加：导出格式名归一

> 2026-12-21 追加；§1–§12 的 API 表与正文不变。§3/§4 中导出格式常量与
> 别名说明由本节补充：`EventEncoder`/`Export`/`ExportFile` 的 `Format`
> 先裁剪首尾空白再按大小写不敏感匹配，未知值仍按原始输入报告。

- `normalizeExportFormat` 现在使用 `TrimSpace` + 小写匹配：
  `""`/`jsonl`/`json`/`ndjson` → `jsonl`，
  `json-array`/`array`/`json-arr` → `json-array`，其余 `csv`/`text`/`table`/
  `logfmt` 原样归一；因此 `ExportOptions{Format: " CSV "}` 与
  `ExportOptions{Format: ExportCSV}` 字节一致，Go SDK `Runtime.Export`/
  `ExportFile` 直接继承同一规则。
- 错误文案保留调用方原始拼写并沿用 120 字节诊断预算，例如
  `tracekit: export: unknown format "  yaml  "`；SDK 外层仍包装为
  `tracekitx: export:`。
- 不改变六种格式的编码字节、CSV 列顺序、gzip/原子写、`ExportStats` 或
  `ExportTable`/`ExportText`/`ExportLogfmt` 的流式行为；跨端用例见
  [`docs/contract-matrix.md`](../contract-matrix.md) §22 与
  `t71_consistency_test.go`。

验证命令追加：

```bash
go test . -run 'TestT71ExportFormatNormalizationSharedByCoreAndCLI|TestExport' -count=1 -v
go test ./sdk/go/tracekitx -run 'TestT71RuntimeExportFormatNormalization|TestRuntimeExport' -count=1 -v
```
