# tracekitx API 契约（v0.5）

> 模块：`medivhc/tracekit` · 包：`medivhc/tracekit/sdk/go/tracekitx`
> 适用：v0.5.x（当前 `Version = "0.5.0"`）
> 关联：[Go SDK README](../sdk/go/tracekitx/README.md)、[接入指南 v2](integration-guide-v2.md)、
> [v0.4 契约（历史）](sdk-api-v0.4.md)、[v0.3 契约（历史）](sdk-api-v0.3.md)、[v0.2 契约（历史）](sdk-api-v0.2.md)

> **v0.5 加法**：段级索引（`SegmentIndex`/`IndexCheck`）、流式导出
> （`ExportOptions`/`ExportStats`）、缓存健康检查与扫描统计入口
> （`ScanStats`/`QueryWithStats`/`ScanWithStats`）在 v0.5 线新增；
> `QueryFilter` 增加可选 `Index`/`RequireDir`，`EmitError` 截断时追加
> `trunc_error=true`。所有旧符号与默认语义保持不变。
>
> **v0.4 加法**：`Aggregate`、`AggregateGroups`、`AggResult` 与字段预算校验
> （`FieldBudget`/`EventCatalog`）在 v0.4 线新增，见 §2.6。

本文固定 Go embed SDK 的公开面与行为语义。v0.5.x 内的变更只做加法；破坏性
变更必须进入下一个 minor，并至少保留一个 minor 的弃用期。v0.5 相对 v0.4 没有
删除或改签名，新增索引缓存、流式导出与缓存健康检查，其余入口保持 v0.4 语义。

## 1. 稳定公开面

### 入口

| 符号 | 签名 | 语义 |
| --- | --- | --- |
| `New` | `func(service, dir string) (*Runtime, error)` | 最小入口；`dir=""`/`"-"` 仅内存 |
| `Init` | `func(Config) (*Runtime, error)` | 显式配置；负值返回错误 |
| `InitFromEnv` | `func(prefix, service string) (*Runtime, error)` | `<PREFIX>_TRACE*` 配置；`off` 返回禁用 runtime |

### 配置与值类型

| 符号 | 说明 |
| --- | --- |
| `Config{Dir, Backend, Capacity, SegmentBytes, FlushInterval, MinLevel, Service}` | 零值可用（64k ring、仅内存）；`Backend` 为 nil 时按 `Dir` 选择默认 NDJSON |
| `Backend` / `Sink` / `BackendConfig` | 存储后端工厂/落盘目标/打开参数，见 [backends.md](backends.md) |
| `NDJSONBackend` / `SinkStats` / `SinkStatser` | 默认 NDJSON 后端与可选分段计数接口 |
| `Span` / `Level` / `Field` / `Stats` / `Event` | 复用 `tracekit` 的值类型别名 |
| `QueryFilter` / `KVFilter` | 读侧过滤类型别名；`Levels` 支持精确级别集合；`Index` 启用段索引；`RequireDir` 让缺失目录报错 |
| `LevelTrace..LevelFatal` | 与核心级别一致 |
| `Str/Int/Uint/Bool/Float/Dur` | 零分配字段构造器 |
| `Clip` | 按 UTF-8 边界截断诊断字符串 |
| `FieldBudget` / `EventCatalog` / `BudgetIssue` | v0.4 加法：目录 `limits` 预算模板、事件目录与结构化校验结果 |
| `DefaultFieldBudget` / `LoadEventCatalog` / `ParseEventCatalog` | v0.4 加法：默认 v0.4 预算或加载目录；缺 schema/budget 时返回错误 |
| `EventCatalog.Validate` / `EventCatalog.ValidateProject` | v0.4 加法：超限返回 error 级问题，目录基线外事件返回 warning |
| `FieldBudget.Validate` | v0.4 加法：只校验字段预算，不查事件基线 |
| `TraceID` | 从 context 取 `0x` trace id；无 span 返回 `""` |
| `ErrClosed` | `Flush` 在关闭后返回的哨兵错误 |
| `ErrInvalidConfig` | 配置校验失败（`Init`/`InitFromEnv` 包装）的哨兵错误 |
| `SegmentIndex` / `SegmentInfo` / `IndexCheck` / `IndexEntry` / `IndexEntryStatus` | v0.5 加法：段级索引、条目状态与健康检查结果 |
| `ExportOptions` / `ExportStats` | v0.5 加法：流式导出选项与统计 |
| `ScanStats` | v0.5 加法：`tracekit.ScanStats` 别名；`QueryWithStats`/`ScanWithStats` 返回的扫描计数 |
| `BuildSegmentIndex` / `LoadSegmentIndex` / `DefaultSegmentIndexPath` | v0.5 加法：构建、加载与默认索引路径 |
| `Version` | SDK/模块版本，当前 `0.5.0`，与仓库根 `sdk/VERSION` 一致 |

### Runtime 方法

| 方法 | 稳定保证 |
| --- | --- |
| `Enabled()` | 初始化且未 Close/未禁用时为 true |
| `Closed()` | Close 开始后为 true |
| `Root()` / `Dir()` / `Service()` | 只读；nil runtime 返回零值 |
| `Child(parent, name)` | 零 parent 落到进程根 span；禁用/关闭后返回零 span |
| `Start(ctx, name)` | 总是返回非 nil context；禁用/关闭后 span 为零 |
| `End(span)` / `EndContext(ctx)` | 零 span/无 span/nil ctx 都是 no-op |
| `Emit/EmitRoot/EmitSpan/EmitContext` | 多 goroutine 安全；零 span 回落根 span；关闭后只计 `Rejected` |
| `EmitError(ctx, event, err, kv...)` | 追加 `error`（截断 160B）；发生截断时追加 `trunc_error=true`；`err=nil` 不追加；不改调用方 kv |
| `Middleware(next)` | `http.request.start/end/panic` + `X-Trace-ID`；nil handler → 404 |
| `Flush()` | 无落盘时 no-op；关闭后返回 `ErrClosed` |
| `Snapshot()` | 返回 ring 当前内容；关闭后仍可读 |
| `Query(filter)` | 未给 Dir/Files 时默认本 runtime 的目录；关闭后仍可读 |
| `QueryWithStats(filter)` | v0.5 加法；与 `Query` 同一趟扫描并返回 `([]Event, ScanStats, error)`；空过滤器默认 runtime 目录；关闭后仍可读 |
| `ScanWithStats(filter, fn)` | v0.5 加法；流式回调扫描并返回 `(ScanStats, error)`；`fn == nil` 为 no-op；关闭后仍可读 |
| `Aggregate(filter, mode, field)` | v0.4 加法；单组 `count`/`sum`/`avg`/`p50`/`p90`/`p95`/`p99`，返回 `AggResult`；关闭后仍可读 |
| `AggregateGroups(filter, mode, field, groupBy, top)` | v0.4 加法；分组聚合，空的 `groupBy` 返回参数错误；关闭后仍可读 |
| `BuildIndex(filter)` | v0.5 加法；构建 `SegmentIndex`，默认 runtime 目录 |
| `LoadIndex(path)` | v0.5 加法；加载 Go/CLI/Python 共用的索引文件 |
| `CheckIndex(idx, filter)` | v0.5 加法；返回 fresh/stale/missing/untracked 与差异 |
| `Export(w, filter, opts)` | v0.5 加法；流式导出 `jsonl`/`json-array`/`csv`，可选 gzip |
| `ExportFile(path, filter, opts)` | v0.5 加法；路径模式原子写，支持覆盖保护 |
| `Stats()` | 含 `Dropped/Rejected/WriteErrors/Closed`；关闭后仍可读 |
| `LastError()` / `Dropped()` / `Rejected()` | 诊断与 metrics 快捷方式 |
| `Close()` | 幂等；先写 `trace.stop`，再关闭核心 tracer |

## 2. 行为契约

### 2.1 nil 与禁用

- `var rt *Runtime` 的所有方法安全：emit/span 是 no-op，`Close()` 返回 nil，
  `Enabled()` 为 false。
- `InitFromEnv` 读到 `<PREFIX>_TRACE=off` 时返回 `disabled` runtime：
  `Enabled()=false`，不创建文件，不产生事件；其余方法同样安全。
- `Start(nil, name)`、`EmitContext(nil, ...)`、`EndContext(nil)`、`TraceID(nil)`
  均有定义，不 panic。

### 2.2 并发与分配

- 任意数量 goroutine 可同时调用 emit/span/统计方法；实现不持全局锁。
- `EmitRoot`/`Emit`/`EmitSpan`/`EmitContext`、`EmitError`（<8 个调用方字段）
  在热路径 0 alloc；`EmitError` 不向调用方切片 append。
- ring 满时丢最旧并累计 `Stats.Dropped`；emit 不阻塞、不返回错误。
- `Start`/`Child`/`End` 会分配 span/事件所需的最小内存；不承诺 0 alloc。

### 2.3 关闭

```text
Close:
  1. 写 trace.stop（一次）
  2. 置关闭水位
  3. 等待 in-flight emit
  4. drain + flush + 关闭段
```

- `Close` 可重复调用，返回同一个错误；可与 emit 并发。
- 关闭后 emit 不写 ring，只增加 `Stats.Rejected`。
- `Flush` 在关闭后返回 `ErrClosed`；`Snapshot/Query/Stats/LastError` 仍可用。
- `Stats.Closed` 在关闭后为 true。

### 2.4 错误语义

| 入口 | 契约 |
| --- | --- |
| `Init` / `New` | 负 `Capacity`/`SegmentBytes`/`FlushInterval` 包装 `ErrInvalidConfig`；目录创建等 I/O 错误保留底层 `%w` |
| `InitFromEnv` | 非法级别/容量/分段/刷新间隔包装 `ErrInvalidConfig`，错误文本带变量名和值 |
| `Flush` | 关闭后返回 `ErrClosed`；写盘错误来自 sink，可用 `errors.Is` 判断 |
| `Query` | 统一加 `tracekitx: query:` 前缀，底层错误保留可 `errors.Is/As` |
| `QueryWithStats` | 与 `Query` 同前缀；失败时 events 为 nil、stats 保留错误前已观测计数 |
| `ScanWithStats` | 统一加 `tracekitx: scan:` 前缀；失败时返回已累计 `ScanStats`，回调错误保留 `errors.Is/As` |
| `Close` | 幂等，重复调用返回同一错误；不重复写 `trace.stop` |
| `LastError` | 返回最近一次 sink 写/flush 错误；只用于诊断，不参与 emit 返回值 |

所有配置错误都满足 `errors.Is(err, ErrInvalidConfig)`；关闭错误都满足
`errors.Is(err, ErrClosed)`。SDK 的 emit/span 入口不返回 error、不 panic。

### 2.5 环境变量

`InitFromEnv(prefix, service)` 读取：

```text
<PREFIX>_TRACE=off
<PREFIX>_TRACE_DIR / <PREFIX>_TRACE_PATH
<PREFIX>_TRACE_LEVEL
<PREFIX>_TRACE_CAPACITY
<PREFIX>_TRACE_SEGMENT_BYTES
<PREFIX>_TRACE_FLUSH
<PREFIX>_TRACE_SERVICE
```

- `service` 参数非空时优先于 `_TRACE_SERVICE`。
- `DIR` 优先于 `PATH`；`PATH` 取父目录。
- 非法数值/级别/时长返回错误，不静默降级。
- 未配置 `DIR`/`PATH` 时默认 `./out`。

### 2.6 聚合语义

`Aggregate(filter, mode, field)` 与 `AggregateGroups(filter, mode, field, groupBy, top)`
复用 `QueryFilter`（含 `Dir`/`Files`、级别、事件 glob、kv、时间窗、`Limit`、
`SkipBad`），流式扫描分段，不先把全部事件读进内存。

| 项 | 契约 |
| --- | --- |
| 模式 | 只接受 `count`/`sum`/`avg`/`p50`/`p90`/`p95`/`p99`，大小写敏感；其他值返回参数错误 |
| 字段 | `count` 忽略 `field` 并把它归零；其他模式要求非空 `field` |
| 样本 | `Events` 统计入选事件；`Samples` 统计可用数值；缺失、非数值、bool、NaN/Inf 计入 `Skipped` |
| 数值 | JSON number、整数/浮点、数字字符串与 Go duration 字符串；duration 以纳秒计入 |
| 分组 | `level`/`event`/`trace`/`span`/`parent`/`kv:KEY`；空 `groupBy` 是参数错误 |
| 排序 | `value` 降序，再按 `group` 升序；`top > 0` 截断，`top == 0` 保留全部 |
| 百分位 | `p50`/`p90`/`p95`/`p99` 用 nearest-rank：`ceil(p*n)`，不做线性插值 |
| 关闭后 | 与 `Query` 一样仍可读；无匹配事件返回零值行（分组返回空切片） |
| 线格式 | `AggResult` JSON 与 CLI `--agg --format json-array`、Python `AggResult` 一致 |

### 2.7 索引与流式导出

- 索引是纯优化：`Query`/`Aggregate`/`Export` 在索引缺失、过期、版本不符或
  分段集合不匹配时自动回退全量扫描，结果与无索引逐字节一致。
- 索引键为 `(path, size, mtime_ns)`；截断/轮转按新分段处理。索引文件固定为
  `.tracekit-index.json`，不会匹配 `*.ndjson`。
- `CheckIndex` 只读，不自动重建；`fresh`/`stale`/`missing`/`untracked`
  可直接用于定时巡检与 CI 门禁。
- `Export` 不物化结果集；`ExportStats.Matched/Written/Skipped/Bytes/Errors/`
  `Elapsed` 与 CLI 对齐。`ExportFile` 默认写临时文件后原子替换，
  `Overwrite=false` 时拒绝覆盖。
- 三种格式与 Python/CLI 共用编码规则：CSV 列顺序、时间/ID 格式与 `kv`
  序列化保持一致；gzip 输出可互相解压。

### 2.8 扫描计数

`QueryWithStats(filter)` 与 `ScanWithStats(filter, fn)` 复用 `Query`/`Scan` 的
同一扫描路径，只额外暴露 `ScanStats`：

| 字段 | 语义 |
| --- | --- |
| `Files` | 可选 `Index` 筛选后实际扫描的分段数 |
| `IndexSkipped` | 索引跳过的分段数；`Files + IndexSkipped` 等于发现的分段数；无索引时为 0 |
| `Lines` | 完整非空物理行数（含畸形行；不含被忽略的尾部半行与空行） |
| `BadLines` | 畸形 JSON 或超长行数 |
| `Skipped` | `SkipBad=true` 时静默跳过的坏行数（`BadLines` 的子集） |
| `Matched` | 命中过滤并成功交给调用方的事件数 |

- 空 `Dir`/`Files` 默认 runtime 目录，`RequireDir`、`Limit`、`SkipBad`、
  `Index` 与 `Query` 完全一致；`Limit` 在命中数达到后停止。
- `ScanWithStats` 的 nil 回调是 no-op，返回零计数且不读文件系统。
- 严格模式遇到坏行、I/O 或回调错误即停止；`ScanWithStats` 返回错误前累计的
  计数并包装为 `tracekitx: scan:`，`QueryWithStats` 返回 nil events、累计计数
  与 `tracekitx: query:`。
- nil/禁用 runtime 返回零计数与 nil error；关闭后仍可读。
- Python `query_with_stats`/`scan_with_stats`（模块级、`Reader`、`Tracer`）与
  `ScanStats` 字段同名同义（snake_case），由 `TestSDKCrossLanguageParity`
  与双端单测固定。

### 2.9 事件兼容

- SDK 不改变核心编码：NDJSON schema 仍为 `v:1`。
- 新增事件名/字段属于加法；读取方必须忽略未知 kv 字段。
- `trace.start` 固化 `service`/`dir`/`persist`/`sdk`/`version`；`sdk` 为
  `go` 或 `python`，`version` 等于 `sdk/VERSION`。
- Go/Python SDK 写同一 schema，跨语言契约由 `TestPythonSDKInterop` 覆盖；
  版本一致性由 `TestReleaseMetadata` 与 `test_version_sync.py` 覆盖。

## 3. 兼容策略

| 变更 | 版本 |
| --- | --- |
| 新增方法/字段/常量、内部优化、错误文本修正 | patch/minor（0.5.x） |
| 新增构造入口、可选配置、索引/导出 API | minor（0.5.0） |
| 修改签名/删除符号/改变默认语义 | 下一个 minor，先弃用 ≥1 个 minor |
| NDJSON 字段/语义变更 | 必须提升事件 schema `v`，不能静默改 |

弃用方式：在 Go doc 中标注 `Deprecated:`，保留至少一个 minor；测试继续覆盖
旧入口，直到正式移除。

## 4. 验证

```bash
go test ./sdk/go/tracekitx
go test -race ./sdk/go/tracekitx
go test -run 'TestVersionMatchesModule|TestInitRejectsNegativeConfig|TestContextContract' ./sdk/go/tracekitx -v
go test -run 'TestErrInvalidConfig|TestInitFromEnvInvalidConfig|TestQueryError' ./sdk/go/tracekitx -v
go test -run 'Index|Export|CheckIndex' ./sdk/go/tracekitx -v
go test -run 'QueryWithStats|ScanWithStats' ./sdk/go/tracekitx -v
go test -run 'TestSDKCrossLanguageParity' ./sdk/go/tracekitx -v
```

`stability_test.go` 用编译期函数类型断言固定上述签名；删除或改签名会直接
编译失败。`docs/benchmarks.md` 记录该版本的 0-alloc 与 ns/op 基线。
