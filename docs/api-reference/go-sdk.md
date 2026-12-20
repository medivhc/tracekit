# Go embed SDK `tracekitx` API 参考

> 包：`medivhc/tracekit/sdk/go/tracekitx` · 适用：v0.5.x（`Version = "0.5.0"`）
> 关联：[API 参考总览](../api-reference.md)、
> [Go SDK 契约](../sdk-api-v0.5.md)、[接入示例](../sdk-integration.md)、
> [SDK 快速开始](../sdk-quickstart.md)

`tracekitx` 在核心包之上增加进程根 span、nil-safe 方法、环境变量配置和 HTTP
中间件。nil `*Runtime` 是 no-op，服务可以在未配置或已关闭时继续调用。

## 1. 入口

| 符号 | 签名 | 说明 |
| --- | --- | --- |
| `New` | `func New(service, dir string) (*Runtime, error)` | 最小入口；`dir=""`/`"-"` 仅内存 |
| `Init` | `func Init(Config) (*Runtime, error)` | 显式配置；负值返回包装后的 `ErrInvalidConfig` |
| `InitFromEnv` | `func InitFromEnv(prefix, service string) (*Runtime, error)` | 读取 `<PREFIX>_TRACE*`；`off` 返回禁用 runtime |
| `DefaultDir` | `const DefaultDir = "./out"` | 未显式配置目录时的默认分段目录 |
| `Version` | `const Version = tracekit.Version` | 与模块版本一致 |
| `ErrClosed` | `var ErrClosed = tracekit.ErrClosed` | `Flush` 在关闭后返回的哨兵错误 |
| `ErrInvalidConfig` | `var ErrInvalidConfig = errors.New(...)` | 配置校验失败，`errors.Is` 可判定 |

## 2. `Config`

零值仅内存；`Dir` 为空或 `"-"` 时除非设置 `Backend`，否则不落盘。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `Dir` | `string` | NDJSON 分段目录；空或 `"-"` 仅内存 |
| `Backend` | `Backend` | 自定义存储后端；nil 时按 `Dir` 选择默认 NDJSON |
| `Capacity` | `int` | ring 容量；零使用核心包默认 64k |
| `SegmentBytes` | `int64` | 分段滚动阈值 |
| `FlushInterval` | `time.Duration` | 后台 drain 周期 |
| `MinLevel` | `Level` | 低于该级别的事件不进入 ring |
| `Service` | `string` | 进程根 span 名称；空值使用 `"service"` |

## 3. `Runtime` 方法

`Runtime` 可并发使用；包含 mutex/atomic，首次使用后不得复制。所有 emit 方法在
nil 或禁用 runtime 上都是 no-op。

### 3.1 写事件

| 方法 | 签名 | 说明 |
| --- | --- | --- |
| `Trace` / `Debug` / `Info` / `Warn` / `Error` / `Fatal` | `(event string, kv ...Field)` | 写到进程根 span |
| `Emit` | `(span Span, level Level, event string, kv ...Field)` | 写到显式 span；零 span 回落到根 span |
| `EmitSpan` | `(span Span, level Level, event string, kv ...Field)` | 同上；保留给显式 span 语义 |
| `EmitRoot` | `(level Level, event string, kv ...Field)` | 强制写到进程根 span |
| `EmitContext` | `(ctx context.Context, level Level, event string, kv ...Field)` | 写到 context 中的 span；无 span 时回落到根 |
| `EmitError` | `(ctx context.Context, event string, err error, kv ...Field)` | error 级别事件，自动追加 160 UTF-8 字节截断的 `error`；发生截断时再加 `trunc_error=true` |

### 3.2 span 与传播

| 方法 | 签名 | 说明 |
| --- | --- | --- |
| `Root` | `() Span` | 进程根 span |
| `Child` | `(parent Span, name string) Span` | 创建子 span；零 parent 使用根 span |
| `Start` | `(ctx context.Context, name string) (context.Context, Span)` | 创建 context 携带的子 span |
| `End` | `(span Span)` | 结束 span 并写 `span.end` |
| `EndContext` | `(ctx context.Context)` | 结束 context 中的 span |
| `TraceID` | `func TraceID(ctx context.Context) string` | 当前 span 的 trace id，`0x` 十六进制；无 span 返回 `""` |

### 3.3 生命周期与诊断

| 方法 | 签名 | 说明 |
| --- | --- | --- |
| `Close` | `() error` | 刷盘并关闭；幂等；关闭前写 `trace.stop` |
| `Flush` | `() error` | 同步 drain；仅内存时 no-op；关闭后返回 `ErrClosed` |
| `Enabled` | `() bool` | 是否还能接受新事件；关闭后为 false |
| `Closed` | `() bool` | `Close` 是否已开始 |
| `Dir` / `Service` | `() string` | 配置的分段目录 / 根 span 名称 |
| `Stats` | `() Stats` | 计数器快照；关闭后仍可读 |
| `LastError` | `() error` | 最近一次 sink 写/flush 错误 |
| `Dropped` / `Rejected` | `() uint64` | ring 丢弃数 / 关闭后拒绝数 |
| `Snapshot` | `() []Event` | ring 当前内容 |
| `Query` | `(tracekit.QueryFilter) ([]Event, error)` | 读取分段；`Dir` 为空时默认 runtime 目录；`RequireDir` 可把缺失目录变成错误 |
| `QueryWithStats` | `(tracekit.QueryFilter) ([]Event, ScanStats, error)` | 与 `Query` 同一趟扫描，额外返回本次 `ScanStats`；空过滤器默认 runtime 目录；关闭后仍可读 |
| `ScanWithStats` | `(tracekit.QueryFilter, func(Event) error) (ScanStats, error)` | 流式回调扫描并返回计数；`fn == nil` 为 no-op；关闭后仍可读 |
| `Aggregate` | `(tracekit.QueryFilter, mode, field string) (AggResult, error)` | 单组 `count`/`sum`/`avg`/`p50`/`p90`/`p95`/`p99`；空过滤器默认 runtime 目录；流式扫描 |
| `AggregateGroups` | `(tracekit.QueryFilter, mode, field, groupBy string, top int) ([]AggResult, error)` | 按 `level`/`event`/`trace`/`span`/`parent`/`kv:KEY` 分组；`top>0` 截断 |

`ScanStats`（`type ScanStats = tracekit.ScanStats`）拆分一次扫描的计数：
`Files` 是索引筛选后实际扫描的分段数，`IndexSkipped` 是索引跳过的分段数
（`Files + IndexSkipped` 等于发现的分段数）；`Lines` 为完整非空物理行数，
`BadLines` 为畸形/超长行数，`Skipped` 为 `SkipBad` 静默忽略的坏行数，
`Matched` 为命中并交给调用方的事件数。坏行、回调错误或 I/O 错误时返回值中
保留错误前已累计的计数；`QueryWithStats` 错误带 `tracekitx: query:`，并用
`%w` 保留底层 `errors.Is/As` 链，`ScanWithStats` 使用 `tracekitx: scan:`。
非索引扫描的 `IndexSkipped` 为 0。统计字段与 Python `ScanStats` 同名同义
（Python 使用 snake_case）。

`Aggregate` 与 `AggregateGroups` 是 v0.4 引入、v0.5 保持的加法 API，输出字段与 CLI
`tracekit query --agg --format json-array`、Python `AggResult` 一致；`count`
模式忽略 `field` 并把每个命中事件计为 sample，缺失/非数值/非有限值计入
`skipped`。`AggregateGroups` 的结果按 `value` 降序、`group` 升序排列，空的
`group_by` 视为参数错误（单行结果请用 `Aggregate`）。

### 3.4 HTTP 中间件

| 方法 | 签名 | 说明 |
| --- | --- | --- |
| `Middleware` | `(next http.Handler) http.Handler` | 为请求创建 `http.request` span，写 start/end/panic 事件 |
| `Middleware`（包级） | `func Middleware(next http.Handler) http.Handler` | 使用进程默认 tracer 的版本 |

中间件记录 `method`、`path`、`remote`、`status`、`bytes`、`dur` 等字段，并对
panic 记录 `http.request.panic` 后重新抛出。完整字段见
[Go SDK 契约](../sdk-api-v0.5.md)。

### 3.5 段索引与批量导出

| 方法/符号 | 签名 | 说明 |
| --- | --- | --- |
| `BuildIndex` | `(tracekit.QueryFilter) (*SegmentIndex, error)` | 生成段级索引；只读分段，不写文件 |
| `LoadIndex` | `(path string) (*SegmentIndex, error)` | 读取索引；坏 JSON/未知版本报错 |
| `CheckIndex` | `(*SegmentIndex, tracekit.QueryFilter) (IndexCheck, error)` | 诊断新鲜度；`IndexCheck.OK()` 汇总 |
| `Export` | `(io.Writer, tracekit.QueryFilter, ExportOptions) (ExportStats, error)` | 流式导出到任意 writer |
| `ExportFile` | `(path string, tracekit.QueryFilter, ExportOptions) (ExportStats, error)` | 原子写文件；默认拒绝覆盖 |
| `LoadSegmentIndex` | `func LoadSegmentIndex(path string) (*SegmentIndex, error)` | 包级读取入口 |
| `DefaultSegmentIndexPath` | `func DefaultSegmentIndexPath(dir string) string` | 返回 `<dir>/.tracekit-index.json` |
| `SegmentIndex` / `SegmentInfo` | 类型别名 → `tracekit` | `Segments` 映射与单分段元数据 |
| `IndexCheck` / `IndexEntry` / `IndexEntryStatus` | 类型别名 → `tracekit` | `OK()`、`fresh`/`stale`/`missing`/`untracked` |
| `ExportOptions` / `ExportStats` | 类型别名 → `tracekit` | 格式、gzip、列、覆盖与计数 |

`QueryFilter.Index` 附加索引后，`Runtime.Query`、`Aggregate`、
`AggregateGroups`、`Export` 都会跳过不可能命中的分段；索引缺失或过期时回退
全量扫描，结果不变。示例与失效规则见
[SDK 段级索引缓存与流式批量导出](../sdk-cache-export.md)。

## 4. 环境变量

`InitFromEnv(prefix, service)` 读取 `<PREFIX>_TRACE*`；`prefix` 为空时使用
`TRACEKIT`。以 `CERTWARDEN` 为例：

| 变量 | 示例 | 说明 |
| --- | --- | --- |
| `CERTWARDEN_TRACE` | `off` | 关闭 tracing；也接受 `0`/`false`/`no` |
| `CERTWARDEN_TRACE_DIR` | `./out` | NDJSON 分段目录 |
| `CERTWARDEN_TRACE_PATH` | `./out/x.ndjson` | 文件路径；使用其父目录 |
| `CERTWARDEN_TRACE_LEVEL` | `info` | `trace|debug|info|warn|error|fatal` |
| `CERTWARDEN_TRACE_CAPACITY` | `65536` | ring 容量 |
| `CERTWARDEN_TRACE_SEGMENT_BYTES` | `8388608` | 分段滚动阈值 |
| `CERTWARDEN_TRACE_FLUSH` | `100ms` | drain 周期 |
| `CERTWARDEN_TRACE_SERVICE` | `certwarden` | 根 span 名称 |

`DIR` 与 `PATH` 都未设置时默认 `./out`。非法值返回包装了 `ErrInvalidConfig`
的错误，错误信息包含变量名和期望格式。

## 5. 字段与值类型别名

| 别名 | 来源 |
| --- | --- |
| `Level`、`Span`、`Field`、`Stats`、`Event` | `tracekit` |
| `QueryFilter`、`KVFilter` | `tracekit` 读侧过滤类型 |
| `ScanStats` | `tracekit.ScanStats` 别名；`QueryWithStats`/`ScanWithStats` 返回，字段 `Files`/`IndexSkipped`/`Lines`/`BadLines`/`Skipped`/`Matched` |
| `AggResult` | 聚合结果行：`Agg`、`Field`、`GroupBy`、`Group`、`Events`、`Samples`、`Skipped`、`Value`；JSON 与 CLI/Python 对齐 |
| `AggCount` / `AggSum` / `AggAvg` / `AggP50` / `AggP90` / `AggP95` / `AggP99` | 聚合模式常量，值分别为 `count`/`sum`/`avg`/`p50`/`p90`/`p95`/`p99`；百分位均用 nearest-rank |
| `Backend`、`BackendConfig`、`Sink`、`NDJSONBackend`、`SinkStats`、`SinkStatser` | `tracekit` 存储后端 |
| `Str` / `Int` / `Uint` / `Bool` / `Float` / `Dur` | 零分配字段构造器 |
| `Clip` | `func Clip(s string, n int) string`，按 UTF-8 边界截断 |
| `FieldBudget` / `EventCatalog` / `BudgetIssue` | 字段预算模板、事件目录与校验结果；见 [事件目录](../event-catalog.md#4-sdk-字段预算校验工具t-24) |
| `DefaultFieldBudget` / `LoadEventCatalog` / `ParseEventCatalog` | 默认字段预算模板（v0.4 引入）、加载/解析目录 JSON |
| `EventCatalog.Validate` / `EventCatalog.ValidateProject` | 校验事件名/kv/级别/裁剪字段；基线外事件为 warning |
| `FieldBudget.Validate` | 只按预算模板校验，不查事件基线 |

## 6. 最小示例

```go
rt, err := tracekitx.InitFromEnv("MYAPP", "myapp")
if err != nil {
	log.Fatal(err)
}
defer rt.Close()

ctx, span := rt.Start(context.Background(), "queue.consume")
defer rt.EndContext(ctx)
rt.EmitContext(ctx, tracekitx.LevelInfo, "queue.dequeue",
	tracekitx.Str("queue", "inbound"), tracekitx.Int("len", 64))
_ = span
```

更多可复制模板见 [SDK 接入示例](../sdk-integration.md) 与
[`example/sdk-minimal`](../../example/sdk-minimal)。

## 7. 验证

```bash
go test ./sdk/go/tracekitx -count=1
go test ./sdk/go/tracekitx -run 'TestInit|TestRuntime|TestMiddleware' -v
```

## 8. 六格式导出（T-58）

`tracekitx` 追加三个与核心常量同值的导出格式常量：

| 常量 | 值 | 说明 |
| --- | --- | --- |
| `ExportText` | `"text"` | 人类可读对齐事件块 |
| `ExportTable` | `"table"` | 固定宽度表格，空结果也写表头 |
| `ExportLogfmt` | `"logfmt"` | 单行 logfmt |

原有 `ExportJSONL`、`ExportJSONArray`、`ExportCSV` 与 `ExportOptions` 签名
不变。`Runtime.Export`/`Runtime.ExportFile` 与核心 `Export`/`ExportFile`
对六种格式均支持 `Gzip`、`Columns`（仅 CSV）、`Limit`、`Overwrite`、
`Context`、`OnProgress` 与相同的 `ExportStats` 计数；`text`/`table`/`logfmt`
输出与 `tracekit query --format` 及 Python `export` 逐字节一致
（`sdk/go/tracekitx/export_display_test.go`、跨语言 parity 的 `text-all`/
`table-warn`/`logfmt-http` 用例）。

## 9. T-66 追加：追加章节索引与聚合/导出示例

> 2026-12-21 追加；基线 `origin/main@a974949`。§1–§8 的签名与说明不变。

| 章节 | 主题 | 关联 |
| --- | --- | --- |
| §8 | 六格式导出常量与 `Runtime.Export`/`ExportFile` 行为（T-58） | [核心包 §9](core.md)、[Python 参考 §10](python.md) |
| §9 | 本节索引与示例（T-66） | [benchmarks §52](../benchmarks.md)、[ROADMAP §16](../ROADMAP.md) |

示例：服务关闭前按事件分组求 `p95`，并把命中事件以 `table` 格式原子导出；
两者都复用 `Runtime` 的分段目录与 `QueryFilter`：

```go
rows, err := rt.AggregateGroups(
	tracekit.QueryFilter{Event: "http.*"},
	tracekitx.AggCount, "", "event", 5,
)
if err != nil {
	return err
}
for _, row := range rows {
	log.Printf("event=%s events=%d value=%v", row.Group, row.Events, row.Value)
}

stats, err := rt.ExportFile("./http.table", tracekit.QueryFilter{Event: "http.*"},
	tracekitx.ExportOptions{Format: tracekitx.ExportTable, Overwrite: true})
if err != nil {
	return err
}
log.Printf("matched=%d written=%d bytes=%d", stats.Matched, stats.Written, stats.Bytes)
```

`AggregateGroups` 的行序为 `value` 降序、组名升序，`top=0` 表示全部；空
`groupBy` 是参数错误，单行结果用 `Aggregate`。导出格式与 Python/CLI 的逐字节
对照见 §8 与 [核心包 §9](core.md)。

验证命令追加：

```bash
go test ./sdk/go/tracekitx -run 'TestRuntimeExportDisplayFormats|TestAggregateGroups' -count=1 -v
go test ./sdk/go/tracekitx -run 'TestAggregateGroupsFixedWorkloadOracle' -count=1 -v
```
