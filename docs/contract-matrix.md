# 跨端契约矩阵（Go 核心 / Go SDK / Python SDK / query CLI）

> 基准：Go SDK v0.5 公开面（含索引/导出加法）
> （[`sdk-api-v0.5.md`](sdk-api-v0.5.md)）是公开语义的权威；
> CLI 与 Python SDK 以其为准。
> 共享 fixture：[`testdata/contract-matrix.json`](../testdata/contract-matrix.json)；
> 同输入同输出用例：[`testdata/sdk-parity.json`](../testdata/sdk-parity.json)

本矩阵把“同一份事件在不同入口下必须得到同一结果”的部分固定为一份 fixture，
并在 Go 核心、Go SDK、CLI、Python SDK 四处分别跑断言。相对时间、错误文本和
流式边界等只有一个入口才有的行为，放在各自的 surface 测试里，并在下表标注
“有意差异”。

任何修改字段算子、级别别名、时间窗或编码的行为，都必须同步更新 fixture 并让
四端测试同时通过，避免某一端“自洽但与其它端不兼容”。

## 1. 覆盖面

| 契约 | Go SDK v0.5 | Python SDK v0.5 | `tracekit query` CLI | 共享用例 / 备注 |
| --- | --- | --- | --- | --- |
| 字段存在 `k` / `!k` | `KVFilter{Op:"exists"/"!exists"}` | `parse_kv_filter("k"/"!k")` + `match_kv` | `--kv k` / `--kv '!k'` | `exists` / `not-exists` |
| 精确匹配 `=` / `==` | `Op:""` / `"="` | `parse_kv_filter` 归一化为 `op=""` | 同一 grammar；`==` 是 `=` 的别名 | `eq-number` / `eq-double` / `eq-double-string` |
| 不等 `!=`（缺键算不等） | `matchKV` 缺键返回 true | `match_kv` 同 | `--kv k!=v` | `ne-number` / `not-equal-bool` / `missing-ne` |
| 子串 `~` / `!~`（缺键算不包含） | `strings.Contains` | `in` | `--kv k~s` / `k!~s` | `substring` / `not-substring` |
| 数值/时长排序 `> >= < <=` | 数字或 Go duration；非数字不匹配 | 数字或 Go-style duration（ns 基准） | 同一 grammar | `duration-*` / `int-gte` / `float-*` / `nonnumeric-order` |
| 布尔/字符串/带空格值 | JSON bool/string 字符串化 | 同 | 同 | `bool-*` / `string-with-space` |
| 多字段 AND | `KV` 切片逐条 AND | `scan(kv=[...])` | 重复 `--kv` | `and-status-path` / `duration-range` |
| 事件精确/glob | `QueryFilter.Event` + `path.Match` | `scan(event=...)` + 统一 glob | `--event` | `event_patterns` |
| 级别别名 | 核心 `ParseLevel` 大小写敏感；SDK 入口归一 | `try_parse_level` 小写归一 | `--level` 小写归一 | `warning/err/critical/crit` 均可用；`WARN` 只在 CLI/Python 可用 |
| 相对时间 | 不收字符串；调用方传 `time.Time` | 不收字符串；调用方传 `since/until` | `--since/--until/--last` 支持 `now/today/yesterday`、`10m`、`1h30m`、纯整数 Unix | 纯整数按 Unix；带单位按“多久以前” |
| 时间边界 | `Since` 含、`Until` 含 | `since`/`until` 含 | 同 | `inclusive_time_window` |
| 配置错误 | `errors.Is(err, ErrInvalidConfig)` | 抛 `ErrInvalidConfig`（`ValueError` 子类） | 退出码 1 + `tracekit <cmd>:` | Python 保持向后兼容 |
| 关闭后 flush | `ErrClosed` | `ErrClosed` | N/A（每次进程） | 两端文案均为 `tracekit: closed` |
| 关闭后 emit | 计数 `Stats.Rejected` | 计数 `stats().rejected` | N/A | 关闭水位后不写 ring |
| 查询错误 | `tracekitx: query:` 前缀 + `%w` | `QueryError` 带 `<path>:<line>` 与底层原因 | `tracekit query:` 前缀 | CLI 参数/路径/数据错误 1；未知或缺少子命令 2 |
| 8 MiB 行上限 | 文件/stdin 均为 8 MiB | `MAX_LINE_BYTES` 同 | 同 | 超限报 `line exceeds` / `line too long` |
| 文件尾部半行 | 忽略 | `scan` 忽略 | 忽略 | 写者可能尚未写完 |
| stdin 尾行无换行 | N/A（Go SDK 读文件） | N/A | 仍解码 | pipe EOF 是最终边界 |
| 坏行 | `SkipBad=false` 返回 `path:line` | `scan` 同；`load_events` 宽松跳过 | 同；`--skip-bad` 跳过 | `skip_bad` 同时跳过超长行 |
| `--limit` 跨文件 | `QueryFilter.Limit` | `scan(limit=)` | `--limit` | 命中计数跨段 |
| 空目录 | 返回空结果 | 返回空迭代 | 返回空结果（合法） | 缺失路径仍是错误 |
| NDJSON 顶层字段 | 固定顺序 `v,ts,ts_ns,level,trace,span,parent,event,kv` | 同顺序；`to_dict()` 同 | 读取时忽略未知字段 | 任一侧改字段/顺序都会让 Go/Python 用例同时失败 |

### 1.1 v0.5 读侧加法：段索引与批量导出

v0.5 的索引/导出只做加法，NDJSON 仍为 `v:1`。下表核对两套 SDK 的实际入口与
语义；CLI 没有对应能力时标 `N/A`，避免把“只有 SDK 有”误写成跨端契约。

| 契约 | Go SDK | Python SDK | CLI | 共享用例 / 备注 |
| --- | --- | --- | --- | --- |
| 索引类型与入口 | `SegmentIndex`/`SegmentInfo`、`Runtime.BuildIndex`/`LoadIndex`、`DefaultSegmentIndexPath` | `SegmentIndex`/`SegmentInfo`、`build_index`/`load_index`、`Reader.build_index`/`load_index`、`default_segment_index_path` | `tracekit index --dir/--out/--force/--json` | 同一份 `.tracekit-index.json`（`version: 1`）；`TestPythonIndexAndExportInterop` 让两端互读 |
| 索引字段 | `Path/Size/ModTimeNS/Bytes/Lines/BadLines/MinTS/MaxTS/Schema/Events/Levels` | 同名字段（snake_case） | `index --json` 输出同形 | 事件名/级别计数用于跳过整段 |
| 索引附加方式 | `QueryFilter.Index` | `QueryFilter.index` | `query --index PATH\|auto`、`stats --index PATH\|auto` | `scan`/`query`/`aggregate`/`export`/`stats` 共用；`stats` 输出保持不变 |
| 索引失效回退 | 条目缺失、`size`/`mtime_ns` 变化、坏行、未知版本 | 同 | 同 | 纯优化；结果与无索引逐字段一致，见 `test_index_export.py` |
| 索引写入 | `SegmentIndex.Save` 临时文件 + 原子 rename | `SegmentIndex.save` 临时文件 + `os.replace` | `tracekit index` 同规则 | 索引名不以 `.ndjson` 结尾，不会被当成业务分段 |
| 批量导出入口 | `Export`/`ExportFile`、`EventEncoder`、`ExportOptions` | `export`/`export_file`、`EventEncoder`、`ExportStats`；`Reader.export`/`export_file` | `query --format jsonl\|json-array\|csv` | 逐事件流式编码，不物化结果集 |
| 导出格式字节 | JSONL / JSON 数组 / CSV 与 CLI 逐字节一致 | JSONL 与 CLI 逐字节一致（数字词法保留）；数组/CSV 同列同形 | 三种格式由同一编码规则写出 | `TestRuntimeExportMatchesCore`、`test_python_export_matches_cli_bytes` |
| gzip | `ExportOptions.Gzip` | `gzip=True` | `N/A` | 标准 gzip 流，两端可互相解压 |
| CSV 列选择 | `ExportOptions.Columns` | `columns=`；默认 `EVENT_CSV_HEADER` | 固定表头，无列裁剪 | 未知/重复列在两端均报错 |
| limit / 覆盖保护 | `Limit`；`ExportFile` 的 `Overwrite` | `limit`；`export_file` 的 `overwrite` | `--limit`；CLI 写 stdout 不覆盖文件 | 成功后原子替换目标 |
| 进度与取消 | `OnProgress`、`Context`（按事件边界检查） | `progress`/`on_progress`、`cancel`（callable/Event/is_set） | `N/A` | 回调拿到的是当次快照，不是活对象 |
| 导出统计 | `ExportStats{Matched,Written,Skipped,Bytes,Errors,Elapsed time.Duration}` | `ExportStats{matched,written,skipped,bytes,errors,elapsed float64}` | `N/A` | `elapsed` 单位是唯一的字段语义差异 |
| 导出错误 | `tracekit: export:` 包装的错误 | `ExportError`（`TracekitError`+`RuntimeError`）；坏行仍是 `QueryError` | `tracekit query:` + 退出码 1 | 空流/未知格式/重复列/取消均属导出错误 |

`bytes` 统计的是实际写到目标的字节数；`gzip=True`/`Gzip` 时为压缩后大小。
`matched` 与 `written` 在无编码错误时相等；`skipped` 只统计 `skip_bad` 忽略的
坏行，不会把过滤掉的事件算进去。

### 1.2 v0.5 读侧加法：扫描计数

`ScanStats` 让调用方知道一次查询实际扫描了多少分段/行以及跳过了哪些坏行；
Go SDK 与 Python SDK 均直接复用同一扫描语义，CLI 通过 `query --stats` 把同一组
计数作为一行 JSON 写到 stderr，stdout 与默认行为保持不变：

| 契约 | Go SDK | Python SDK | CLI (`query --stats`) | 共享用例 / 备注 |
| --- | --- | --- | --- | --- |
| 类型 | `ScanStats`（`tracekit.ScanStats` 别名） | `ScanStats`（dataclass） | stderr 一行 JSON（键为 snake_case） | 字段同名同义；Python snake_case 字段与 `to_dict()` |
| 一次性读取 | `Runtime.QueryWithStats(filter)` → `([]Event, ScanStats, error)` | `query_with_stats(...)` / `Reader.query_with_stats` / `Tracer.query_with_stats` → `(List[Event], ScanStats)` | `query --stats`（逐条输出、`--agg` 均计数） | 与 `Query` 同一趟扫描，事件一致 |
| 流式读取 | `Runtime.ScanWithStats(filter, fn)` → `(ScanStats, error)` | `scan_with_stats(...)` / `Reader.scan_with_stats` / `Tracer.scan_with_stats` → `(Iterator[Event], ScanStats)` | `query --stats`（`--limit`/stdin 提前停止只含已扫描前缀） | Go 回调提前返回错误、Python 提前停止时计数只含已消费前缀 |
| 文件计数 | `Files` 为索引筛选后的分段数；`IndexSkipped` 为索引跳过数 | `files` / `index_skipped` 同 | `files` / `index_skipped` 同；stdin 时均为 `0` | `Files + IndexSkipped` = 发现的分段数；无索引 `IndexSkipped=0` |
| 行与坏行 | `Lines` / `BadLines` / `Skipped` | `lines` / `bad_lines` / `skipped` 同 | `lines` / `bad_lines` / `skipped` 同 | `Lines` 含畸形行、不含空行/尾部半行；`Skipped` 是 `SkipBad` 忽略的 `BadLines` 子集 |
| 命中数 | `Matched` | `matched` | `matched` 同 | 成功交给调用方的事件数；`Limit` 命中后停止 |
| 默认目录与关闭后 | 空 `Dir`/`Files` 默认 runtime 目录；关闭后仍可读；nil/禁用返回零值 | `Reader(dir)` / `Tracer` 绑定目录；`Reader("", require_dir=True)` 按原语义报错 | 每次调用独立进程，无关闭态；输入仍由 `--dir`/`--file`/`-` 选择 | 与 `Query`/`scan` 一致 |
| 错误语义 | `tracekitx: query:` / `tracekitx: scan:` + `%w`；错误时返回已累计计数 | `QueryError`；`query_with_stats` 抛错，`scan_with_stats` 消费时抛错且计数对象保留已累计值 | 严格模式坏行/IO 错误退出码 `1`，仍写出已累计计数；扫描前校验失败不写计数 | 严格模式坏行/IO 错误 |

CLI 的行与文件计数直接来自核心 `ScanWithStats` / stdin 的同规则扫描实现，
`--stats` 在 `cmd/tracekit/scan_stats_test.go` 中覆盖文件、stdin、`--limit`、
`--skip-bad`、严格坏行、`--agg` 与 `--index`，并断言加 `--stats` 前后 stdout
逐字节一致。

SQLite 历史桥复用同一 `ScanStats` 结构，但桥没有分段文件，坏行也在 ingest
阶段被跳过，因此 `files`/`index_skipped`/`skipped` 恒为 `0`；`lines` 统计 SQL
候选行解码数，`matched` 统计交付命中数，`bad_lines` 统计库内无法解码的 raw 行。
`bridge query --format`（T-51）复用 `query` 的六种格式化器与别名，对同一批事件
逐字节一致；`--raw` 与显式 `--format` 互斥，`--stats` 在任意格式下只追加 stderr
计数行。

| 契约 | Go `bridge.Store` | Python `bridge.Store` | CLI `bridge query` | 共享用例 / 备注 |
| --- | --- | --- | --- | --- |
| 一次性读取 | `QueryWithStats(filter, fn)` → `(int, ScanStats, error)` | `query_with_stats(...)` → `(List[Event], ScanStats)` | `bridge query --stats`；stdout 与默认/`--raw` 逐字节一致 | `fn` 回调与 Python 列表交付事件一致 |
| 流式读取 | `QueryWithStats` 回调逐行交付 `Row` | `rows_with_stats` / `scan_with_stats` 惰性更新计数 | 无流式子命令（每次进程写完再退出） | Python 提前停止只含已消费前缀 |
| 过滤与 limit | 精确 event/levels 下推减少候选行；`Limit` 命中后停止 | 同 | `--event`/`--level`/`--limit` 等同规则 | 空结果仍计数已扫描候选行 |
| 错误计数 | 坏 raw 计入 `bad_lines` 并返回错误；回调错误保留已累计计数 | 坏 raw 抛 `QueryError`，`stats` 保留 `lines`/`bad_lines` | 严格错误退出码 `1`，stderr 仍写已累计计数；扫描前校验不写 | 描述见 `bridge/store_test.go` 与 `test_bridge.py` |
| 输出格式（T-51） | N/A（返回 `Event`/`Row`，格式化由调用方或 `Export` 完成） | N/A（返回 `Event`/`Row`，格式化由调用方或 `export` 完成） | `--format jsonl\|json-array\|csv\|text\|table\|logfmt`（默认 `jsonl`）及别名；`--raw` 原样回放入库 NDJSON 行且与显式 `--format` 互斥 | 同一批事件与 `query --format` 逐字节一致；空结果输出表头/`[]`；冲突与非法格式在打开库前失败且 stdout 为空；`--stats` 任意格式只写 stderr |

### 1.3 读侧解析优化：`Scan` 头部过滤延迟解码 `kv`（T-53）

T-53 只改变 Go 核心扫描器的内部解码顺序，NDJSON `v:1`、公开 API、Python 读侧与
CLI 输出/计数均不变：

| 契约 | Go 核心 / Go SDK | Python SDK | CLI | 共享用例 / 备注 |
| --- | --- | --- | --- | --- |
| 头部过滤先于 `kv` 解码 | `Scan`/`Query`/`Export` 用 `decodeWireHeader` 完成整行 JSON 校验与顶层字段解析，先执行 `matchHeader`（时间窗、级别、trace/span/parent、事件名）；未命中不构造 `kv` map，命中后 `attachKV` | 读侧仍整行 `json.loads`（无单独延迟路径），过滤结果与事件字段不变 | `query`/`stats` 文件路径经核心 `Scan`；stdin 与 `tail` 走 `DecodeLine`，stdout 与 `ScanStats` 不变 | [`decode_lazy_test.go`](../decode_lazy_test.go)：`TestScanLazyKVDecodeFillsMatchesAndKeepsKVFilters` |
| `kv` 过滤与组合过滤 | 头部过滤通过后才 `attachKV` 并执行 `matchKV`（全部条件 AND）；交付回调的事件始终带完整 `kv`（保留 `json.Number`） | 原有 `kv` 过滤语义不变 | `--kv` 与 `--level`/`--event` 组合行为不变 | 畸形行仍按整行 JSON 语法在同一 `path:line` 失败并计入 `BadLines`；`SkipBad` 计数与 `DecodeLine` 语义不变（`TestScanLazyKVDecodeStillReportsMalformedLines`） |
| 非对象/缺失 `kv` | `kv` 为非对象或缺失时 `Event.KV` 仍为 `nil`，不报错 | 同既有行为 | 同既有输出 | `TestScanLazyKVDecodeKeepsNonObjectKVBehavior` |

`DecodeLine` / `DecodeLineAt` 仍立即填充 `kv`；延迟路径只影响 `scanFile` 中头部
未命中或需要 `kv` 过滤的扫描顺序，不影响错误诊断、过滤等价性或 wire 字节。

### 1.4 读侧解析优化：`Scan` 保守行级头部预筛选（T-56）

T-56 在 T-53 延迟 `kv` 解码之前增加纯优化预筛选：仅当过滤器含头部条件时轻量
扫描顶层字段，证明不匹配且整行 `json.Valid` 通过后才跳过 `decodeWireHeader`；
任何不确定情况都回退原解码路径。NDJSON `v:1`、公开 API、Python 读侧与 CLI
输出/计数均不变：

| 契约 | Go 核心 / Go SDK | Python SDK | CLI | 共享用例 / 备注 |
| --- | --- | --- | --- | --- |
| 预筛选触发与语义 | 仅 `Since/Until/MinLevel/Levels/Trace/Span/Parent/Event` 任一存在时启用；规范 ASCII 行可先判不匹配，不构造 `wireEvent` 或 `kv` map；命中仍需完整解码后再 `attachKV`/`matchKV` | 读侧仍整行 `json.loads`（无预筛选路径），过滤结果与事件字段不变 | 文件路径经核心 `Scan` 受益；stdin 与 `tail` 走 `DecodeLine`，立即解码 `kv` | `prefilter_test.go`：`TestPrefilterHeaderLineEquivalence`、`TestPrefilterBaselineParity` |
| 诊断与统计 | 拒绝前必须整行 `json.Valid`；畸形/类型错误行继续由 `decodeWireHeader` 报同一 `path:line` 并计入 `BadLines`/`Skipped`；`Lines`/`Matched` 与 `Limit` 提前停止不变 | `ScanStats` 字段与计数不变 | `--stats`、`--skip-bad` 与严格错误退出码不变 | `TestPrefilterScanKeepsDiagnosticsAndStats`；`TestScanLazyKVDecodeStillReportsMalformedLines` |
| 保守回退边界 | 转义/非 ASCII 已知字段、大小写折叠键、字段类型不符、`ts_ns=0` 且 `ts` 非空、含 `?`/`[`/`\` 的事件 glob 均回退完整解码；ID/级别/星号 glob 辅助实现与核心等价 | 原有行为不变 | 原有输出不变 | `TestPrefilterIsConservativeOnUnusualInput`、`TestPrefilterHelpersMatchCore`、`TestPrefilterTimeFallsBackToTS` |

`rejectHeaderLine` 只返回“可证明不匹配”，从不返回“命中”；`hasHeaderFilter`
为假时扫描热路径完全不变。

## 2. 可执行用例

| Surface | 测试 |
| --- | --- |
| Go 核心 | [`contract_matrix_test.go`](../contract_matrix_test.go)：`TestContractMatrixFieldOperators`、`TestContractMatrixEventPatterns`、`TestContractMatrixCoreLevels` |
| Go SDK | [`sdk/go/tracekitx/contract_matrix_test.go`](../sdk/go/tracekitx/contract_matrix_test.go)：`TestSDKContractFieldOperators`、`TestSDKContractTimeWindowIsInclusive`、`TestSDKContractDefaultsToRuntimeDir`、`TestSDKContractQueryErrorSemantics`、`TestSDKContractCloseSemantics`、`TestSDKContractPythonFieldOperators`；索引/导出见 `cache_export_test.go`：`TestRuntimeExportMatchesCore`、`TestRuntimeExportFileAndIndexErrors`；扫描计数见 `scan_stats_test.go`：`TestRuntimeQueryWithStatsCountsDefaultDirAndClosed`、`TestRuntimeScanWithStatsIndexBadLinesAndErrors`、`TestRuntimeScanWithStatsNilDisabledAndNoop` |
| CLI | [`cmd/tracekit/contract_matrix_test.go`](../cmd/tracekit/contract_matrix_test.go)：`TestCLIContractFieldOperators`、`TestCLIContractEventPatterns`、`TestCLIContractLevelAliases`、`TestCLIContractRelativeTime`、`TestCLIContractErrorSemantics`、`TestCLIContractStreamingBoundaries`；扫描计数见 [`scan_stats_test.go`](../cmd/tracekit/scan_stats_test.go)：`TestQueryStatsFileScanKeepsStdoutUnchanged`、`TestQueryStatsBadLinesSkipBadAndStrictError`、`TestQueryStatsStdinCountsAndLimit`、`TestQueryStatsCoversAggregateAndIndexedScans`、`TestQueryStatsEmptyDirAndPreScanErrors`、`TestQueryStatsHelpAndExamples` |
| Python SDK | [`sdk/python/tests/test_contract_matrix.py`](../sdk/python/tests/test_contract_matrix.py)：`FieldOperatorMatrixTest`、`LevelMatrixTest`、`EncodingMatrixTest`、`StreamingBoundaryTest`、`ErrorSemanticsTest`、`TimeAndIdentityMatrixTest`；[`test_wire_alignment.py`](../sdk/python/tests/test_wire_alignment.py)：顶层字段顺序/类型、Go 行解码、未知字段忽略；[`test_export.py`](../sdk/python/tests/test_export.py) 与 [`test_index_export.py`](../sdk/python/tests/test_index_export.py)：导出格式/gzip/原子写/取消与索引回退；扫描计数见 [`test_scan_stats.py`](../sdk/python/tests/test_scan_stats.py) |
| CLI-only 输出：`tail --format`（T-50） | [`cmd/tracekit/cli_test.go`](../cmd/tracekit/cli_test.go)：`TestTailFormatsMatchQueryOutput`、`TestTailFormatValidationAndJSONCompatibility`、`TestTailFormatProjectAttributionAndAliases`、`TestTailExplicitRawPreservesLine`、`TestTailFollowFormatTableWritesHeaderOnce` | 默认 `raw` 原样回放；`jsonl`/`text`/`table`/`logfmt` 与 `query` 对应格式逐字节一致；`--json` 别名/项目归属、冲突与非法格式在写出前失败、`table` 表头只写一次 |
| CLI-only 查询优化与跟随：`stats --index` / `tail` 轮转（T-52/T-54） | [`cmd/tracekit/index_test.go`](../cmd/tracekit/index_test.go)：`TestStatsUsesSegmentIndexCache`；[`cmd/tracekit/cli_test.go`](../cmd/tracekit/cli_test.go)：`TestTailFollowsRenameRecreateRotation`、`TestTailFollowsCopyTruncateRegrow` | `stats --index auto/PATH` 与无索引输出逐字节一致、缺失缓存/缺 `--dir` 在扫描前报错；`tail` 按文件身份识别 rename+recreate（更大或等大）与截断并从 0 重读；同 inode 原地重写回涨/等长按旧偏移前 64 字节指纹识别并从 0 重读、stderr 告警且不重复输出 |
| 读侧过滤等价：`Scan` 延迟解码 `kv`（T-53） | [`decode_lazy_test.go`](../decode_lazy_test.go)：`TestScanLazyKVDecodeFillsMatchesAndKeepsKVFilters`、`TestScanLazyKVDecodeStillReportsMalformedLines`、`TestScanLazyKVDecodeKeepsNonObjectKVBehavior` | 头部/`kv`/组合过滤命中与完整 `kv`（含 `json.Number`）等价；畸形行严格/`SkipBad` 同诊断与计数；非对象/缺失 `kv` 保持 `nil`；Python/CLI 输出与计数不变 |
| 读侧过滤等价：`Scan` 保守行级头部预筛选（T-56） | [`prefilter_test.go`](../prefilter_test.go)：`TestPrefilterHeaderLineEquivalence`、`TestPrefilterIsConservativeOnUnusualInput`、`TestPrefilterScanKeepsDiagnosticsAndStats`、`TestPrefilterHelpersMatchCore`、`TestPrefilterTimeFallsBackToTS`、`TestPrefilterBaselineParity` | 头部过滤命中序列与参考 `DecodeLine`+`match` 一致；畸形/字段类型错误仍报原 `path:line` 并计入 `BadLines`/`Skipped`；转义/非 ASCII/折叠键/复杂 glob 回退完整解码；输出与计数不变 |
| SQLite 历史桥（T-49） | Go [`bridge/store_test.go`](../bridge/store_test.go)：`TestQueryWithStatsCountsCandidatesMatchesAndLimit`；Python [`sdk/python/tests/test_bridge.py`](../sdk/python/tests/test_bridge.py)：`test_query_stats_helpers`、`test_query_stats_counts_corrupt_raw_rows`；CLI [`cmd/tracekit/bridge_test.go`](../cmd/tracekit/bridge_test.go)：`TestBridgeQueryStatsMatchesQueryStdout`；双端互操作 [`python_bridge_test.go`](../python_bridge_test.go)：`TestPythonBridgeInterop` | 候选行/命中/limit/精确下推/空结果/回调错误/坏 raw 计数，CLI stdout 与默认及 `--raw` 逐字节一致、stderr 单行计数，Go/Python 共用 schema 与统计 |
| SQLite 历史桥输出格式（T-51） | [`cmd/tracekit/bridge_test.go`](../cmd/tracekit/bridge_test.go)：`TestBridgeQueryFormatsMatchQueryOutput` | 六种格式 × 全量/过滤/空结果均与 `query --format` 逐字节一致；默认 `jsonl`、别名与大小写归一；`--raw` 原样回放；`--raw`+`--format` 与非法格式在输出前失败；`--format table --stats` 只追加 stderr 计数 |
| 双端字段对齐 | [`wire_alignment_test.go`](../wire_alignment_test.go)：`TestPythonSDKNDJSONFieldAlignment` 让 Go/Python 各写一个分段，逐行比较顶层 key 顺序并用 `DecodeLine` 读回 |
| 双端索引/导出互操作 | [`python_index_export_test.go`](../python_index_export_test.go)：`TestPythonIndexAndExportInterop` 验证 Python 建索引 Go 读取、Go 建索引 Python 读取，以及 Python/Go 导出的 JSONL 逐字节一致 |
| 双端同输入同输出（parity） | [`sdk/go/tracekitx/parity_test.go`](../sdk/go/tracekitx/parity_test.go)：`TestSDKCrossLanguageParity` 用 [`testdata/sdk-parity.json`](../testdata/sdk-parity.json) 的 query/aggregate/export/emit 四组用例，分别跑 Go SDK 与 [`parity_probe.py`](../sdk/python/tests/parity_probe.py)，比较命中 id 序列、每次查询的 `ScanStats` 计数、聚合行、导出字节与 emit `kv` |

其中 `TestSDKContractPythonFieldOperators` 会让 Python SDK 用同一份 fixture 写出
NDJSON，再由 Go SDK 跑全部字段算子，确保编码端与读取端没有各自“自洽但互不
兼容”的实现；`test_contract_matrix.py` 的 `EncodingMatrixTest` 则验证 Python
自己编码后再用 Python 读端得到同一结果。

`TestSDKCrossLanguageParity` 与上面的“各自对照 fixture”不同：它不再比较两端
各自声明的期望值，而是把 Go SDK 与 Python SDK 在**同一份输入**上的实际输出
直接对比。因此即使 fixture 的 `want` 被一起改错，只要两端行为分叉，测试仍会
失败。用例分为 query（17 组，并逐组比较 `QueryWithStats` 与
`query_with_stats` 的 `ScanStats`）、aggregate（6 组，含分组）、export
（6 种格式/过滤组合，逐字节比较）和 emit（同一组字段类型的 KV 编码）四类。

## 3. 有意差异（不是 bug）

1. **核心 `ParseLevel` 大小写敏感**：Go SDK 文档把归一化放在 CLI/环境变量层；
   Python 与 CLI 都会 `lower()`，所以 `WARN` 在 CLI/Python 可用、在
   `tracekit.ParseLevel` 不可用。fixture 用 `core_valid` 标记。
2. **Python `load_events` 宽松**：为兼容已有脚本，它跳过非法 JSON/超长行并忽略
   缺失目录。需要与 CLI 一致的严格诊断时用 `scan`。
3. **查询错误前缀**：Go SDK 用 `tracekitx: query:`，CLI 用 `tracekit <cmd>:`；
   Python 的 `QueryError` 直接携带 `<path>:<line>` 与底层异常链，便于 Python
   调用方按异常类型处理。
4. **相对时间只在 CLI**：Go/Python SDK 接收绝对时间，避免库层偷偷读时钟；
   CLI 的 `--since 10m` 表示 `now-10m`，纯整数 `0` 表示 Unix epoch。
5. **导出耗时单位**：Go `ExportStats.Elapsed` 是 `time.Duration`（纳秒），
   Python `ExportStats.elapsed` 是秒（`float`）；其余统计字段同名同义。
6. **进度与取消的 API 形态**：Go 用 `ExportOptions.OnProgress` +
   `context.Context`，Python 用 `progress`/`on_progress` 回调与
   `cancel`（callable、`threading.Event` 或带 `is_set()` 的对象）。两端都在
   事件边界检查取消，语义一致。
7. **写侧性能与 HTTP 集成**：Go `Emit*` 是 0 alloc 热路径并自带
   `Middleware`（net/http）；Python 每次 emit 做 JSON 编码，HTTP 集成由调用方
   用 `contextvars`/WSGI 适配，不提供内置 middleware。这是便利优先与热路径
   优先的取舍，不是线格式差异。
8. **tail 只在 CLI**：两套 SDK 都不提供 `tail` API；Python 写出的分段可直接
   用 `tracekit tail --follow=false` 做快照，顺序与 `Reader.scan()` 一致。
   `tail --format raw`（默认）原样回放匹配行，`jsonl`/`text`/`table`/`logfmt`
   与 `query` 对应格式逐字节一致，`--json` 等价于 `--format jsonl` 并附带项目归属；
   `json-array`/`csv` 需要有限结果集，不适用于持续跟随。

## 4. 验证命令

```bash
# Go 核心 + CLI + Go SDK（含 Python 互操作）
go test ./...
go test . -run 'Contract' -v
go test ./cmd/tracekit -run 'Contract' -v
go test ./sdk/go/tracekitx -run 'Contract' -v
go test ./sdk/go/tracekitx -run 'CrossLanguageParity' -v

# Python（含共享 fixture）
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python -v
```

## 5. T-57 Python 读侧保守行级头部预筛选（追加）

> 2026-12-20 追加；不改动 §1.4/§2 已有主线编号与正文。§1.4“读侧仍整行
> `json.loads`（无预筛选路径）”的描述对 Python `_scan` 已由本节取代：T-57
> 为 Python 读 SDK 补上保守行级头部预筛选。

| Surface | 语义 | 测试 |
| --- | --- | --- |
| Python 读侧预筛选触发 | `QueryFilter` 任一头部条件（`since`/`until`、`min_level`/`levels`、`trace`/`span`/`parent`、`event`）存在时 `_scan` 构造 `HeaderPrefilter`；仅 `kv` 过滤不启用 | [`sdk/python/tests/test_prefilter.py`](../sdk/python/tests/test_prefilter.py)：`PrefilterConservativeTest.test_make_header_prefilter_only_for_header_constraints` |
| 规范行跳过条件 | 先匹配规范 ASCII 头部并按 `match_event` 规则判定；仅“可证明不匹配”且尾部整段通过合法规范 JSON 校验才跳过 `json.loads`；命中/不确定回退 `decode_line` | `PrefilterEquivalenceTest.test_header_filters_match_reference`、`PrefilterConservativeTest.test_reject_requires_canonical_shape_and_decidable_header` |
| 保守回退边界 | 空白/重排/未知或重复键、转义/非 ASCII、嵌套或非 ASCII `kv`、类型不符、`ts_ns=0` 且 `ts` 非空、未知级别、复杂 glob、非字符串 event、超长数字、畸形行均回退完整解码 | `PrefilterEquivalenceTest.test_noncanonical_lines_fall_back_without_changing_output`、`PrefilterConservativeTest.test_event_matcher_parity_for_exact_star_and_complex_globs` |
| 诊断/统计/limit | 严格模式保留 `<path>:<line>` 原始 `QueryError`；`skip_bad`、`ScanStats` 的 `lines`/`bad_lines`/`skipped`/`matched` 与 `limit` 跨文件语义不变 | `PrefilterStatsDiagnosticsTest.test_strict_skip_bad_and_counts_are_preserved`、`PrefilterStatsDiagnosticsTest.test_limit_skips_rejected_lines_without_changing_counts` |
| 辅助解析对齐 | 折叠级别别名、ID canonical 解析与事件 exact/`*`/复杂 glob 判定分别对齐 `try_parse_level`/`parse_id`/`match_event_name` | `PrefilterConservativeTest.test_helpers_match_core_parsers` |

验证命令追加：

```bash
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python -p 'test_prefilter.py' -v
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_read.py --runs 5
```

## 6. T-57 复核记录：T-56 保守行级头部预筛选

T-57 核对 §1.4/§2 与 `prefilter_test.go` 的测试引用、错误/统计语义及保守回退
边界，确认 `docs/api-reference/core.md`、`docs/DESIGN.md`、
`docs/query-cli-guide.md`、`docs/benchmarks.md` §39 与实现一致，无新增运行时
契约；未知顶层键/`kv` 值由轻量解析器结构跳过，已知头部字段的转义/非 ASCII
或折叠键等不确定输入回退完整解码，拒绝前仍要求整行 `json.Valid` 且可证明头部
不匹配。新增隔离微基准 `prefilter_bench_test.go` 的
`BenchmarkRejectHeaderLine`（拒绝/命中/回退六子场景均 `0 B/op`、`0 allocs/op`），
实测与复现命令见 [`docs/benchmarks.md`](benchmarks.md) §41；不改变 NDJSON
`v:1`、公开 API、SQLite schema v1 或 `baseline.json`。

## 7. T-58 复核记录：T-57 Python 读侧保守行级头部预筛选

T-58 核对 §5（T-57 追加）与 `sdk/python/tracekit_embed/_prefilter.py`、
`_read.py` 的 `_scan`、`_export.py` 及 `sdk/python/tests/test_prefilter.py`：
触发条件仅头部约束（`since`/`until`、`min_level`/`levels`、
`trace`/`span`/`parent`、`event`，仅 `kv` 不启用）；规范 ASCII 行仅在可证明
不匹配且 `_CANONICAL_TAIL` 校验通过时跳过 `json.loads`；空白/重排/重复或未知
键、转义/非 ASCII、嵌套/非 ASCII `kv`、类型不符、`ts_ns=0` 且 `ts` 非空、未知
级别、复杂 glob、非字符串事件、超长数字与畸形行全部回退 `decode_line`；严格
`<path>:<line>` 诊断、`skip_bad`、`limit`、`ScanStats` 与入口
`scan`/`query`/`query_with_stats`/`scan_with_stats`/`export`/聚合/`Reader`/
`Tracer` 行为一致。§5 的五行契约与 `test_prefilter.py` 的 8 个测试方法引用
逐项对应，`docs/sdk-py-contract.md` §9（25 组过滤 × 18 条语料）与
`docs/api-reference/python.md` §8 无缺口；§1.3/§1.4 的 Python 列是 T-53/T-56
历史记录，Python `_scan` 已由 §5 取代（另见 `docs/api-reference/core.md` §8）。
新增隔离微基准 `sdk/python/bench/bench_prefilter.py` 的 11 个拒绝/命中/回退
场景与 JSON 契约用例 `sdk/python/tests/test_bench_prefilter.py`，实测与复现
命令见 [`docs/benchmarks.md`](benchmarks.md) §42；不改变 NDJSON `v:1`、公开
API、SQLite schema v1 或 `baseline.json`。

## 8. T-58 六格式导出契约追加

> 2026-12-20 追加；§1–§7 的编号与既有差异说明不变。§1 表格中“批量导出”
> 与 CLI 输出格式行的“jsonl/json-array/csv”描述由本节扩展为六格式。

| Surface | 语义 | 测试 |
| --- | --- | --- |
| Go 核心/SDK 导出格式 | `EventEncoder`/`Export`/`ExportFile` 与 SDK 常量新增 `ExportText`/`ExportTable`/`ExportLogfmt`；`jsonl` 默认与 `jsonl`/`json-array`/`csv` 行为不变，新增 `text`/`table`/`logfmt` 及错误文案含六项 | `cmd/tracekit/export_display_test.go`、`sdk/go/tracekitx/export_display_test.go` |
| Python 导出格式 | `EventEncoder`/`export`/`export_file`/`Reader.export` 新增 `EXPORT_TEXT`/`EXPORT_TABLE`/`EXPORT_LOGFMT`；`_display.py` 对齐 Go 时间（text 毫秒、logfmt RFC3339Nano）、`%-30s` 事件列、`0x` id、排序 kv、`BareOrQuoted`/`json` 转义与 `strconv.FormatFloat('g',-1)` | `sdk/python/tests/test_export.py`、`sdk/python/tests/test_index_export.py`、`sdk/python/tests/test_cli_contract.py` |
| 空结果与表头 | `table` 在编码器创建时立即写表头（空结果仅表头）；`text`/`logfmt` 空结果为空；`json-array` 空结果为 `[]\n`；`csv` 空结果仅表头 | `cmd/tracekit/export_display_test.go::TestExportDisplayFormatsEmptyMatchQuery`、`sdk/python/tests/test_index_export.py` |
| CLI 共用编码器 | `query` 与 `bridge query` 的六种格式统一走 `tracekit.NewEventEncoder`；`tail` 仍支持 `raw/jsonl/text/table/logfmt`，表头在启动时写出一次 | `cmd/tracekit/export_display_test.go`（全量/过滤/空结果逐字节对照） |
| 跨语言逐字节一致 | Go SDK 与 Python SDK 对 `text-all`、`table-warn`、`logfmt-http` 与既有 `jsonl`/`json-array`/`csv` 用例输出逐字节相同，并与 CLI 输出一致 | `sdk/go/tracekitx/parity_test.go`（`testdata/sdk-parity.json` 追加 3 条 export 用例） |

验证命令追加：

```bash
go test ./cmd/tracekit ./sdk/go/tracekitx -run 'TestExportDisplayFormats|TestRuntimeExportDisplayFormats|TestSDKCrossLanguageParity' -count=1
PYTHONPATH=sdk/python python3 -m unittest sdk/python/tests/test_export.py sdk/python/tests/test_index_export.py -q
```

## 9. T-59 写入端字段预算截断契约（追加）

> 2026-12-20 追加；§1–§8 的编号与既有契约不变。§1 中“字段预算”相关的
> 发前校验与实际写入行为由本节补全为 Go ring 与 Python writer 一致的运行时
> 截断语义；NDJSON 仍为 `v:1`，SQLite schema v1、`baseline.json` 不变。

| 维度 | Go 核心/Go SDK | Python SDK | 测试 |
| --- | --- | --- | --- |
| 事件名预算 48B | `ring.go` 按原始字节截到 48 并置 `trunc_name` | `encode_event` 按 UTF-8 字节截断并置 `trunc_name`；多字节边界回退到最长合法前缀 | `ring_test.go`、`sdk/python/tests/test_truncation.py` |
| kv 预算 256B | 按字段顺序累计紧凑 JSON body；第一个超限字段回滚并停止，后续全丢，置 `trunc_kv` | 同序同预算；保留字段仍为合法对象（可能 `{}`），置 `trunc_kv` | `encode_kv_test.go`、`sdk/python/tests/test_truncation.py` |
| 标记顺序 | `kv` 后固定 `trunc_kv`、`trunc_name` | 同左；普通事件无标记，正常大小字节不变 | `python_truncation_test.go::TestPythonSDKTruncationParity` |
| 计数口径 | `Stats.Truncated` 只统计 kv 截断；读取后 `Event.Truncated` 折叠任一标记 | `Stats.truncated` 同口径（默认 0）；`Event.truncated` 同样折叠 | `encode_kv_test.go`、`sdk/python/tests/test_truncation.py` |
| 读取/CLI 互操作 | Go reader 与 CLI 接受 `trunc_kv`/`trunc_name`/legacy `trunc` | Python reader 接受同一组标记并保留 `truncated` 视图 | `wire_alignment_test.go`、`sdk/python/tests/test_wire_alignment.py`、`sdk/python/tests/test_reader.py` |

验证命令追加：

```bash
PATH=/usr/local/go/bin:$PATH go test . -run 'TestPythonSDKTruncationParity|TestPythonSDKNDJSONFieldAlignment' -count=1
PYTHONPATH=sdk/python python3 -m unittest sdk/python/tests/test_truncation.py sdk/python/tests/test_wire_alignment.py sdk/python/tests/test_budget.py -q
```

## 10. T-60 复核记录：T-58/T-59 契约覆盖与导出隔离基准（追加）

> 2026-12-20 追加；§1–§9 的契约与编号不变。本节只记录对 T-58 六格式导出
> 与 T-59 Python 写入端字段预算截断的复核结果及新增隔离基准，不改变运行时、
> NDJSON `v:1`、SQLite schema v1 或 `baseline.json`。

| 复核面 | 结论 | 守卫用例 / 基准 |
| --- | --- | --- |
| 六格式导出契约（§8） | `EventEncoder`/`Export`/`ExportFile` 与 Python 顶层/`Reader` 入口的六格式常量、别名、错误文案六项、空结果表头/空输出、gzip/原子写/覆盖保护/取消/统计语义与 §8 表格一致 | `cmd/tracekit/export_display_test.go`、`sdk/go/tracekitx/export_display_test.go`、`sdk/python/tests/test_export.py`、`sdk/python/tests/test_index_export.py`、`sdk/python/tests/test_cli_contract.py` |
| 跨端逐字节与 CLI 共用编码器 | Go/Python parity 的 `text-all`/`table-warn`/`logfmt-http` 与既有三格式固定；CLI `query`/`bridge query` 六格式共用 `tracekit.EventEncoder`，`tail` 子集与表头行为未漂移 | `sdk/go/tracekitx/parity_test.go`、`cmd/tracekit/export_display_test.go` |
| 写入端字段预算契约（§9） | 48B 事件名截断与 `trunc_name`、256B 紧凑 kv 顺序保留/整对回滚/后续全丢与 `trunc_kv`、双标记顺序及 `Stats.truncated` 仅计 kv 截断与 Go ring 一致；普通大小事件字节不变 | `python_truncation_test.go::TestPythonSDKTruncationParity`、`sdk/python/tests/test_truncation.py`、`sdk/python/tests/test_wire_alignment.py`、`sdk/python/tests/test_budget.py` |
| 新增 Go 隔离基准 | 六格式单次 `EventEncoder.Encode` 计时前校验确定性与格式不变量；不纳入热路径门槛 | [`export_bench_test.go`](../export_bench_test.go)：`BenchmarkEventEncoderFormats` |
| 新增 Python 隔离基准 | 六格式单次 `EventEncoder.encode` 计时前校验确定性与格式不变量，`--quick --json` 输出契约固定 | [`sdk/python/bench/bench_export.py`](../sdk/python/bench/bench_export.py)、[`sdk/python/tests/test_bench_export.py`](../sdk/python/tests/test_bench_export.py) |

实测与复现命令见 [`docs/benchmarks.md`](benchmarks.md) §45；Python 侧说明
同步追加于 [`sdk-py-contract.md`](sdk-py-contract.md) §13 与
[`api-reference/python.md`](api-reference/python.md) §12，Go 侧见
[`api-reference/core.md`](api-reference/core.md) §10。

## 11. T-61 `stats --by` 维度对齐（追加）

> 2026-12-20 追加；§1–§10 的编号与既有契约不变。§1.2 中 CLI 列的 `stats`
> 分组能力由本节补全为与 `query --agg --group-by` 相同的维度集合。

| 契约 | `tracekit stats --by` | `tracekit query --agg --group-by` | 共享用例 / 备注 |
| --- | --- | --- | --- |
| 内置维度 | `level`、`event`、`span`、`trace`、`parent` | 同五项 | `parent` 为 T-61 新增；两项共用 `internal/agg.GroupKey` |
| 任意 kv 维度 | `kv:KEY`，缺键归入 `(missing)` | 同 | 值渲染走 `agg.FormatValue`（标量裸写、歧义加引号、复合值紧凑 JSON） |
| 仅总量 | `none` 或省略 `--by` | N/A（`--agg` 必有维度或全局行） | `stats` 默认仍输出 `segments`/`events`/`bytes`/`range`/`truncated`/`level`/`event` |
| id 键渲染 | `0x` 规范化，零 id 为 `0` | 同 | `TestStatsByGroupKeysMatchAggGroupBy` 逐键比较两侧计数 |
| 非法维度 | 扫描前报错，stdout 为空，文案列出 `level\|event\|span\|trace\|parent\|kv:KEY\|none` | 扫描前报错，文案列出 `level\|event\|trace\|span\|parent\|kv:KEY` | 两者都在读分段前失败 |
| `--top` 语义 | 分组行与 `event` 行共用，`0` 为全部；`level` 行不截断 | `--top 0` 为全部组 | `stats` 默认 `10`，聚合默认 `0` |
| JSON 形状 | `by` 为规范化维度拼写，`groups` 为 `键 -> 计数` | 每行 `group_by`/`group`/`events` | `TestStatsByJSONGroupShape` 固定键集与计数 |
| 默认输出 | 行标签序列与 T-61 前逐字节一致 | 不变 | `TestStatsDefaultDimensionsUnchanged` |

验证命令追加：

```bash
go test ./cmd/tracekit -run 'TestStatsBy|TestStatsDefaultDimensionsUnchanged' -count=1 -v
go test ./cmd/tracekit -run XXX -bench BenchmarkStatsGroupKey -count=3
```

## 12. T-62 `bridge stats --by` 维度对齐（追加）

> 2026-12-20 追加；§1–§11 的编号与既有契约不变。§1.2 桥子表中 CLI 的
> `bridge stats` 分组能力由本节补全为与 §11 `stats --by` 相同的维度集合。

| 契约 | Go `bridge.Store.GroupCounts` | Python `Store.group_counts` | CLI `bridge stats --by` | 共享用例 / 备注 |
| --- | --- | --- | --- | --- |
| 内置维度 | `level`、`event`、`span`、`trace`、`parent` | 同五项 | 同五项 | 与 `tracekit stats --by`（§11）同一集合；id 键复用列内 `0x` 拼写 |
| 任意 kv 维度 | `kv:KEY`，缺键归入 `(missing)` | 同 | 同 | Go 走 `agg.KVGroupKey`，Python 走 `_format_kv_value`；两侧渲染规则相同 |
| 仅总量 | `""`/`none` 返回 `nil` | 返回 `None` | 不输出分组行 | 与 `stats --by none` 语义一致 |
| 数字字面量 | `json.Decoder` + `UseNumber` | `_RawInt`/`_RawFloat` | 同两端 | `1.50` 等在两侧渲染成同一字符串 |
| 非法维度 | 返回 `unknown group dimension` 错误 | 抛 `BridgeError`，同文案 | 打开数据库前失败，stdout 为空 | 文案列出 `level\|event\|span\|trace\|parent\|kv:KEY\|none` |
| 默认输出 | N/A（显式传维度） | 默认 `event` | 默认 `event`，与 T-62 前逐字节一致 | `--top` 只截断输出行 |
| 与 NDJSON 汇总一致 | `GroupCounts` vs `Scan` 分组 | `group_counts` vs `aggregate_groups` | `bridge stats --by` vs `stats --by` | `TestBridgeStatsByMatchesNDJSONStats`、`TestPythonBridgeGroupCountsParity` |

`level`/`event` 在桥侧沿用 `Stats.Levels`/`Stats.EventsByName` 的专用行，
其余维度输出单行 `<dim>\t键=计数 …`，与 `tracekit stats --by` 的行标签一致。
NDJSON `v:1`、SQLite schema v1、既有查询/导出语义与 `baseline.json` 均不变。

验证命令追加：

```bash
go test ./cmd/tracekit -run 'TestBridgeStatsBy|TestBridgeStatsRejectsUnknownBy' -count=1 -v
go test ./bridge -run 'TestGroupCounts|TestNormalizeGroupDimension' -count=1 -v
go test . -run 'TestBridgeGroupCountsGoMatchesExpected|TestPythonBridgeGroupCountsParity' -count=1 -v
```

## 13. T-63 `bridge query --agg` 聚合契约（追加）

> 2026-12-20 追加；§1–§12 的编号、正文与既有契约不变。§1.2 的桥扫描计数与
> §12 的桥分组维度由本节补充聚合入口。

T-62 把桥侧分组维度对齐到 NDJSON，但桥只能出计数。T-63 让桥具备与
`query --agg` 相同的聚合能力，模式集合、行形状与分组键都在两端共享：

| 契约 | Go `bridge.Store` | Python `bridge.Store` | CLI `bridge query` | 共享用例 / 备注 |
| --- | --- | --- | --- | --- |
| 模式集合 | `AggModes` = `count\|sum\|avg\|p50\|p90\|p95\|p99` | `AGG_MODES` 同字符串 | `--agg MODE` 同集合 | 与 `query --agg`、Go/Python SDK 聚合入口同一集合 |
| 不分组聚合 | `Aggregate(f, mode, field)` → `(AggResult, ScanStats, error)` | `aggregate(f=None, mode="count", field="dur", **filters)` → `(AggResult, ScanStats)` | `bridge query --agg MODE` | 空结果仍输出一行（`count` 为 0），与 `query --agg` 一致 |
| 分组聚合 | `AggregateGroups(f, mode, field, groupBy, top)` → `([]AggResult, ScanStats, error)` | `aggregate_groups(...)` → `(List[AggResult], ScanStats)` | `--group-by DIM --top N` | 排序：value 降序、组名升序；`top` > 0 截断 |
| 分组维度 | `level`/`event`/`trace`/`span`/`parent`/`kv:KEY` | 同六项 | 同六项 | 与 §12、`stats --by`、`query --agg --group-by` 同一渲染器（`internal/agg` / `_group_key`） |
| 行形状 | `AggResult` 八字段，`count` 时 `Field` 为空 | 复用 `_read.AggResult`，`to_dict()` 同形 | 六个格式化器输出同一行 | `jsonl`/`json-array`/`csv`/`text`/`table`/`logfmt` 与 `query --agg` 逐字节一致 |
| 过滤与 limit | 复用 `QueryWithStats`：SQL 下推时间窗/级别/精确事件名/id/`levels`，`kv` 与 glob 走 `MatchEvent` | 复用 `_rows`：同一套下推与 `QueryFilter.match` | 过滤标志同 `query`（§1） | `f.Limit` 达到命中上限即停止，聚合只看已交付行 |
| 计数语义 | `events` 命中数（含字段缺失）、`samples` 参与计算数、`skipped` 缺失/非数值 | 同 | 同 | `skipped` 不计为 0 样本；空样本 `value=0` |
| 扫描计数 | `ScanStats`：`files`/`index_skipped` 为 0，`lines` 候选行解码数，`bad_lines` 解码失败数，`matched` 交付行数 | 同 | `--stats` 写 stderr 一行同 schema JSON | 与 §1.2 桥行路径同一组计数 |
| 参数校验 | 未知模式/空字段/空或未知分组维度/`kv:` 缺键/负 `top` 返回错误 | 抛 `BridgeError`，同文案 | 打开数据库前失败，stdout 为空；`--raw` 与 `--agg` 互斥 | `--agg-field`/`--group-by`/`--top` 需要 `--agg`，`--top` 还需 `--group-by` |
| 与 NDJSON 一致 | `bridge query --agg` 对同一批事件与 `query --agg` 逐字节一致 | `aggregate` vs `aggregate_groups`（NDJSON）同形 | 同 | `TestBridgeQueryAggregateMatchesNDJSONQuery`、`TestBridgeAggregateMatchesNDJSONAggregate`、`TestPythonBridgeAggregateParity` |

`bridge stats --by DIM` 仍是纯计数入口，`bridge query --agg` 是汇总入口；
两者不互相替代，也不改变 `bridge stats` 的默认输出。NDJSON `v:1`、SQLite
schema v1、`bridge query` 的默认 JSONL 输出与 `baseline.json` 均不变。

## 14. T-64 `bridge prune` 保留契约（追加）

> 2026-12-20 追加；§1–§13 的编号与既有契约不变。§1.2 的桥扫描计数、§12 的
> 分组维度与 §13 的聚合入口都不受影响；本节补保留/清理这一条写路径。

T-63 之前，保留策略只存在于 `docs/p5-bridge.md` §7 的手写 SQL 里：时间换算靠
调用方，dry-run 靠手工 `SELECT COUNT(*)`，而 `DELETE FROM ingest_state` 与
`DELETE FROM events` 两条语句的顺序/范围全靠人记。T-64 把两条语句收敛为一份
共享实现，Go 桥、Python 桥与 CLI 用同一谓词、同一计数、同一 `ingest_state`
策略。

| 契约 | Go `bridge.Store.Prune` | Python `Store.prune` | CLI `bridge prune` | 共享用例 / 备注 |
| --- | --- | --- | --- | --- |
| 时间界 | `PruneOptions.BeforeNS` + `HasBefore`，`ts_ns < BeforeNS` 删除 | `before_ns=`（纳秒；`None` 才是未设置）或 `before=`（绝对时间） | `--before TIME` / `--keep D` | 严格小于：边界那一刻保留，与 `--since` 的闭区间互补 |
| 显式纪元界 | `BeforeNS: 0, HasBefore: true` 删 0 行 | `before_ns=0` 删 0 行 | `--before 1970-01-01T00:00:00Z` 删 0 行 | 显式 0 不得退化成“无时间界”，否则配合 source 会删整段 |
| 时间解析 | 调用方给纳秒 | `before` 走 `_read.parse_time`（RFC3339/date/unix/相对时长） | `--before` 走 `parseCLITime`，`--keep` 走 `parseAgo` | 非法时间在打开数据库前失败 |
| source 过滤 | `Sources []string`，空表示全部 | `sources=`，空表示全部 | `--source SEG`（可重复/逗号分隔） | 未知或空 source 报错，避免“删 0 行但以为成功” |
| 清空 source | `DropEmptySources bool` | `drop_empty_sources=` | `--drop-empty-sources` | 只删已无事件的 `ingest_state` 行，等价 §7 第二条 SQL |
| VACUUM | `Vacuum bool`，事务提交后执行 | `vacuum=`，`COMMIT` 后执行 | `--vacuum` | `VACUUM` 不能在事务内；失败报错但删除已持久化 |
| dry-run | `DryRun bool`，只计数 | `dry_run=`，只计数 | `--dry-run` | `before`/`deleted` 与真实执行相同，`after` 是预测值 |
| 计数 | `PruneResult`：`EventsBefore/After/Deleted`、`SourcesBefore/After/Deleted`、`Vacuumed`、`DryRun` | 同八字段，`to_dict()` snake_case | 文本 `键\t值`；`--json` PascalCase + `before_ns` | 跨语言按语义对齐，不按 JSON 键名对齐 |
| 空参数 | 零值 `PruneOptions` 返回错误 | 无 `before_ns`/`sources`/`drop_empty_sources` 抛 `BridgeError` | 无任何删除条件时退出码 `1` | 破坏性操作不接受“什么都不指定” |
| 负时间界 | `BeforeNS < 0` 返回错误 | `before_ns < 0` 抛 `BridgeError` | 由时间解析保证非负 | 避免误用负偏移 |
| `ingest_state` 策略 | 默认保留；`DropEmptySources` 才删 | 同 | 同 | offset 保留 ⇒ 重新 sync 不回灌已删行 |
| 单写者 | 走写路径，与 `sync` 同样串行 | 同（`BEGIN IMMEDIATE`） | 同 | 多 `query` 仍可并行 |
| schema 与输出 | 不改 schema、不加索引 | 同 | `bridge query/stats/info` 输出不变 | NDJSON `v:1`、SQLite schema v1、`baseline.json` 不变 |

`bridge prune` 是**破坏性**子命令，因此与其它子命令的两点差异是有意的：

1. 只有 `sync` 会创建数据库；`prune` 与 `query`/`stats`/`info` 一样要求文件已
   存在，拼错路径不会留下一个空库。
2. 参数校验全部在 `bridge.Open` 之前完成，失败时 stdout 为空、退出码 `1`，
   与 §0 的退出码契约一致。

验证命令追加：

```bash
go test ./bridge -run 'TestPrune' -count=1 -v
go test ./cmd/tracekit -run 'TestBridgePrune|TestTopLevelUsageListsPrune' -count=1 -v
go test . -run 'TestPrune' -count=1 -v
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python -p 'test_bridge_prune.py' -v
```

## 15. T-61 分组聚合读侧契约与基准（追加）

> 2026-12-20 追加；§1–§14 的编号与既有契约不变。本节只固化分组聚合
> （`AggregateGroups`/`aggregate_groups`）在 Go/Python 两端已实现的行为，
> 并记录本轮新增的读侧基准；不修改运行时、公开 API、NDJSON `v:1`、
> SQLite schema v1 或 `baseline.json`。

| 维度 | Go 核心/Go SDK | Python SDK | 守卫用例 / 基准 |
| --- | --- | --- | --- |
| 分组维度 | `level`/`event`/`trace`/`span`/`parent`/`kv:KEY`；空 `groupBy` 报错，`kv:` 缺键报错 | 同左，`_normalize_group_by` 前先 `strip()` | `TestAggregateValidation`、`test_py_contract.py`、`test_agg_hardening.py` |
| 行序与 `top` | 值降序、组名升序；`top>0` 取前缀，`top<0` 报错 | 同左，`results.sort(key=lambda r: (-r.value, r.group))` | `TestAggregateGroupsSortAndTop`、`test_agg_hardening.py` |
| 计数口径 | `Events` 计所有选中事件；`count` 的 `Samples==Events` 且 `Skipped==0`；数值模式缺字段/非数值计 `Skipped` | 同左 | `TestAggAccumulatorScalarModes`、`TestAggregateGroupsReconcileWithScalar`、`test_agg_hardening.py` |
| 分组与标量一致 | 各组 `Events/Samples/Skipped` 之和等于同条件标量聚合；`sum`/`count` 求和相等，`avg` 为按样本加权的均值 | 同一 `_scan` 与同一 `AggResult` 形状 | `TestAggregateGroupsReconcileWithScalar`、`TestSDKCrossLanguageParity` |
| `kv:KEY` 组键格式 | `agg.FormatValue`：裸值/引号转义/数字/布尔/`null`；缺键为 `(missing)` | `_format_kv_value` 与 Go 逐字节一致 | `TestFormatAggValueTable`、`TestAggregateGroupKeysCoverAllDimensions`、`test_py_contract.py` |
| 固定语料 oracle | 直接遍历 `workload.At(i)` 复算分布，逐组核对 `Events/Samples/Skipped/Value`、行序与 `top` 前缀 | `bench_agg_groups.py` 自带 `oracle()` 复算并核对整语料事件守恒、`scan()` 计数 | [`sdk/go/tracekitx/agg_groups_bench_test.go`](../sdk/go/tracekitx/agg_groups_bench_test.go)、[`sdk/python/bench/bench_agg_groups.py`](../sdk/python/bench/bench_agg_groups.py) |
| 基准 `--json` 契约 | 三个 Go 基准每轮断言组数（4/4/600） | stdout 单 JSON 文档、stderr 进度、四用例键与正值范围；错误 oracle 必须非零退出 | `BenchmarkSDKAggregateGroupsCountLevelFixedWorkload` 等、[`sdk/python/tests/test_bench_agg_groups.py`](../sdk/python/tests/test_bench_agg_groups.py) |

验证命令追加：

```bash
PATH=/usr/local/go/bin:$PATH go test ./sdk/go/tracekitx -run \
  'TestAggregateGroupsFixedWorkloadOracle|TestAggregateGroupsReconcileWithScalar|TestAggregateGroupsSortAndTop|TestAggregateValidation' -count=1
PYTHONPATH=sdk/python python3 -m unittest \
  sdk/python/tests/test_bench_agg_groups.py sdk/python/tests/test_agg_hardening.py \
  sdk/python/tests/test_py_contract.py -q
```

实测数值、机器与复现命令见 [`docs/benchmarks.md`](benchmarks.md) §50。

## 16. T-65 `bridge prune` 组合清理计数契约（追加）

> 2026-12-21 追加；§1–§15 的编号与既有契约不变。§14 的 dry-run 行“before/
> deleted 与真实执行相同”在 T-64 实现里只对不带 `DropEmptySources` 的组合
> 成立；本节补齐“事件删除 + 清空 source 同一 pass”路径的计数契约。

T-64 把 `SourcesDeleted` 统计放在事件 `DELETE` 之前，只看到已经为空的
`ingest_state` 行；真实执行却先删事件再删 source。因此
`BeforeNS/Sources` 与 `DropEmptySources` 组合时，dry-run 会少报
`SourcesDeleted`、多报 `SourcesAfter`，真实执行也会少报删除数。T-65 让
dry-run 用同一事件谓词投影“删除后仍保留的 source”，真实执行在事务内删事件后
统计并删除空 source，再把实际计数写回结果：

| 契约 | Go `bridge.Store.Prune` | Python `Store.prune` | CLI `bridge prune` | 共享用例 / 备注 |
| --- | --- | --- | --- | --- |
| 同一 pass 事件删除 + 清 source | 事件谓词为 `BeforeNS`/`Sources`；`DropEmptySources` 在本 pass 事件删除之后生效 | 同 | `--before`/`--keep`/`--source` 与 `--drop-empty-sources` 同用 | 不再只统计“之前已经为空”的 source |
| dry-run source 投影 | `pruneWhereFor("e", ...)` + correlated `NOT EXISTS` 只保留删除后仍有事件的 source | `_prune_where(..., alias="e")` + 同一 `NOT EXISTS` | `--dry-run --json` / 文本 `would delete N of M (remaining R)` | dry-run 预测 `SourcesDeleted`/`SourcesAfter` 与真实执行逐项一致，数据库不变 |
| 真实执行计数 | 事务内删事件后 `SELECT COUNT(*)` 空 source 再 `DELETE`，回填 `SourcesDeleted`/`SourcesAfter` | `BEGIN IMMEDIATE` 内同顺序统计、删除与回填 | 输出 JSON 八字段与文本行均反映实际删除 | 真实执行后 `len(ingest_state) == SourcesAfter` |
| 已有空 source + 新清空 source | 两类都在同一投影/事务里计数 | 同 | 同 | `TestPruneDropEmptySourcesCombinedWithEventDelete` 第 4 子用例 |
| 显式纪元界 | `BeforeNS:0, HasBefore:true` + `DropEmptySources` 只清理原本就空的 source | `before_ns=0` + `drop_empty_sources=True` 同 | `--before 1970-01-01T00:00:00Z --drop-empty-sources` 同 | 不把“删 0 个事件”退化成“清掉全部 source” |
| 空事件条件 | 只给 `DropEmptySources` 时投影谓词为 `0`，仍按“无事件”清理 | 同 | `--drop-empty-sources` 单独使用 | 与 T-64 行为一致 |
| schema 与输出 | 不改 schema、不加索引、不改 `PruneResult` 字段 | 同 | `bridge query/stats/info/agg/prune` 输出格式不变 | NDJSON `v:1`、SQLite schema v1、`baseline.json` 不变 |
| 跨语言 parity | 9 组 dry-run 计数 + 组合真实执行计数、source 数量、保留事件逐项一致 | Python 子进程同一 fixture | CLI 复用 Go 实现 | `TestPruneDryRunCountersAreSharedAcrossLanguages`、`TestT65PruneDropEmptyCombinedGoPythonParity` |

`PruneResult` 的字段名、Go/Python 计数语义、`--json` 形状与既有 CLI 文本行
均未改变；本节只修正组合路径的计数口径，使 §14 的 dry-run 承诺成立。

验证命令追加：

```bash
go test ./bridge -run 'TestPruneDropEmptySourcesCombinedWithEventDelete' -count=1 -v
go test ./cmd/tracekit -run 'TestBridgePruneDryRunDropEmptySourcesCountsNewlyEmptied' -count=1 -v
go test . -run 'TestPruneDryRunCountersAreSharedAcrossLanguages|TestPruneRealRunAgreesWithPython|TestT65PruneDropEmptyCombinedGoPythonParity' -count=1 -v
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python -p 'test_bridge_prune.py' -v
```

## 17. T-66 `tail --last` 初始快照窗口契约（追加）

> 2026-12-21 追加；§1–§16 的编号与既有契约不变。§1/§4 的 CLI 参数表口径由
> 本节补充：`tail` 支持 `--last D`，但仅作用于初始快照。

| 契约 | 预期行为 | 用例 / 备注 |
| --- | --- | --- |
| 共享时间语法 | `tail --last D` 与 `query`/`stats` 同一套 `parseAgo` 解析（Go duration、纯数字秒），快照窗口为 `[now-D, now]` 闭区间 | `TestTailLastBoundsOnlyInitialSnapshot`：旧于窗口与未来时间事件均被排除 |
| 快照与 follow 隔离 | `-f=false` 只输出窗口内命中并按 `-n` 截最近 N 条；默认 follow 的快照受窗口约束，后续跟随不保留 `--last` 的 `Until`，新追加事件正常输出 | `TestTailLastDoesNotStarveFollow`：启动后追加的 live 事件被输出，旧事件不泄漏 |
| 显式时间界 | 显式 `--since`/`--until` 在快照与 follow 中都生效；`--last` 与它们互斥 | `TestTailShorthandNoFollow` 覆盖 `--last`+`--since` 冲突 |
| 错误与退出码 | 非法/负时长、`--last` 与 `--since`/`--until` 冲突在输出前失败：退出码 `1`、stdout 为空、stderr 带 `tracekit tail:` 前缀 | `TestTailLastValidation`、`TestCLIExitCodeContract/tail-last-conflict` |
| 兼容性 | `tail` 既有 `-n`/`--follow`/`--format`/`--project`/轮转截断识别与共享过滤不变；`query`/`stats` 的 `--last` 不变；NDJSON `v:1`、SQLite schema v1、`baseline.json` 不变 | `TestTailInitialLines`、`TestTailFilters`、`TestTailFormatsMatchQueryOutput` 等既有回归 |

验证命令追加：

```bash
go test ./cmd/tracekit -run 'TestTailLast|TestTailShorthandNoFollow|TestCLIExitCodeContract' -count=1 -v
go test ./cmd/tracekit -run 'TestTail' -count=1
```

## 18. CLI 原子输出与 gzip（T-67 追加）

> 2026-12-21 追加；不改写 §1.1 的既有表格与正文。§1.1 中 CLI 的 gzip/路径
> 导出行在当时为 `N/A`，现由本节补充 `query` 与 `bridge query` 的等价 CLI
> 入口；Go/Python SDK 的 `ExportFile`/`export_file` 契约不变。

| 契约 | Go SDK | Python SDK | CLI (`query` / `bridge query`) | 共享用例 / 备注 |
| --- | --- | --- | --- | --- |
| 默认 stdout 不变 | `Export(w, ...)` | `export(stream, ...)` | 省略 `--out` 时直接写 stdout，字节与 T-66 前一致 | `cmd/tracekit/output_test.go` 逐格式与 stdout 对照 |
| 路径原子写 | `ExportFile` 写同目录临时文件后原子 rename | `export_file` 用 `mkstemp` + `os.replace` | `--out FILE` 写 `.NAME.tmp-*` 后 `chmod 0644` + rename；自动创建父目录；成功后 stdout 为空 | `TestQueryOutMatchesStdoutForFormatsAndAgg`、`TestQueryOutRefusesOverwriteAndPreservesTargetOnError`、`TestBridgeQueryOutMatchesStdoutAndGzip` |
| 覆盖保护 | `ExportOptions.Overwrite` 默认拒绝已有路径 | `overwrite=False` 默认拒绝；`overwrite=True` 允许替换 | 默认拒绝已有 `--out`；`--force` 允许替换；参数错误在扫描/开库前失败 | `TestQueryOutRefusesOverwriteAndPreservesTargetOnError`、`TestQueryOutValidationFailsBeforeScan`、`TestBridgeQueryOutValidationBeforeOpeningDB` |
| gzip | `ExportOptions.Gzip` 输出标准 gzip 流 | `gzip=True` 输出标准 gzip 流 | `--gzip` 包裹 stdout 或 `--out` 文件；解压后与未压缩输出逐字节一致 | `TestQueryOutGzipFileAndStdout`、`TestBridgeQueryOutMatchesStdoutAndGzip` |
| 失败清理 | 导出错误删除临时文件，已有目标不变 | 导出错误删除临时文件，已有目标不变 | 扫描/写入失败删除当前临时文件，已有 `--out` 目标保持原内容 | `TestQueryOutRefusesOverwriteAndPreservesTargetOnError` |
| 计数流隔离 | 统计由返回值/回调提供 | 统计由返回值/回调提供 | `--out`/`--gzip` 不影响 `--stats`：计数行仍只写 stderr；`query --agg` 与 `bridge query --agg` 文件内容与 stdout 模式一致 | `TestQueryOutKeepsStatsOnStderr`、`TestBridgeQueryOutMatchesStdoutAndGzip` |


## 19. CLI CSV 列选择（T-69 追加）

> 2026-12-21 追加；不改写 §1.1 的既有表格与编号。§1.1 中 CLI 的
> “固定表头，无列裁剪”与“CSV 列选择”在当时为固定行为，现由本节补充：
> 省略 `--columns` 时仍为默认八列，显式传入时 `query`/`bridge query` 与
> Go/Python SDK 对同一有序列表逐字节一致。

| 契约 | Go SDK | Python SDK | CLI (`query` / `bridge query`) | 共享用例 / 备注 |
| --- | --- | --- | --- | --- |
| 默认 CSV 表头 | `EventCSVHeader` 八列 | `EVENT_CSV_HEADER` 同序 | 省略 `--columns` 时固定 `ts,ts_ns,level,event,trace,span,parent,kv`，字节不变 | `TestQueryCSVColumnsMatchSDKAndOrder` 对照显式八列与默认省略 |
| 自定义列与顺序 | `ExportOptions.Columns` 按给定顺序输出，仅 CSV 生效 | `columns=` 同语义 | `--columns LIST` 逗号分隔/可重复，裁剪名字两侧空白并按给定顺序输出；单列也有表头 | `TestQueryCSVColumnsMatchSDKAndOrder`、`TestBridgeQueryCSVColumnsMatchesQueryAndValidationBeforeDB` |
| 字节对齐 | `Export` 写出表头 + 行 | `export` 同 | 同一列列表下 `query` 与 `bridge query` 复用 `NewEventEncoder(w, format, columns)`，与 SDK 逐字节一致；`--out`/`--gzip` 透传同一内容 | `TestQueryCSVColumnsMatchSDKAndOrder` 与 `tracekit.Export` 对照；bridge 与 query 对照 |
| 校验与早期失败 | 未知/重复列由 `NewEventEncoder` 报导出错误 | `normalize_csv_columns` 抛 `ExportError` | 空列表、未知列、重复列、非 `--format csv`、与 `--agg` 同用、`bridge query --raw` 同用，均在扫描/开库前失败，退出码 `1`、stdout 为空且不创建 `--out`/数据库 | `TestQueryCSVColumnsValidationFailsBeforeScan`、`TestBridgeQueryCSVColumnsMatchesQueryAndValidationBeforeDB` |
| 范围与非目标 | `Columns` 仅影响 csv，不影响其它格式或 `ExportStats` | 同 | `--agg` 聚合 CSV 固定 `agg,field,group_by,group,value,events,samples,skipped`；`tail`/`stats`/`index`/`bridge sync/stats/prune/info` 不接受 `--columns` | `TestQueryOutMatchesStdoutForFormatsAndAgg` 等既有聚合回归 |
| 帮助与示例 | SDK 文档说明 `Columns` | Python 文档说明 `columns` | `query --help`、顶层 usage、`bridge` 帮助列出 `--columns LIST`；`--examples` 给出自定义列示例 | `TestColumnsHelpListsFlag` |

验证命令追加：

```bash
go test ./cmd/tracekit -run 'TestQueryCSVColumns|TestBridgeQueryCSVColumns|TestColumnsHelp' -count=1 -v
```


## 20. CLI `tail` 流式 CSV 与列选择（T-70 追加）

> 2026-12-21 追加；不改写 §1–§19 的既有表格与编号。§1.1 中 CLI 的
> “gzip/路径 N/A”与 §19 中“`tail` 不接受 `--columns`”属于当时能力范围，
> 现补充：`tail` 支持流式 CSV 与 `--columns`，仍不提供 `--out`/`--gzip`；
> `json-array` 持续流继续拒绝。

| 契约 | Go SDK | Python SDK | CLI (`query` / `tail --format csv`) | 共享用例 / 备注 |
| --- | --- | --- | --- | --- |
| `tail` CSV 表头一次 | `EventEncoder("csv", columns)` 写表头 + 行 | `EventEncoder("csv", ...)` 同 | `tail --format csv` 启动时写一次表头（即使 `-n 0`），follow 追加/轮转事件只写行不重写表头 | `TestTailCSVFollowWritesHeaderOnce`；`TestTailCSVMatchesQueryAndSDK` 校验 `-n` 快照单表头 |
| 快照字节对齐 | `Export(..., ExportOptions{Format:"csv", Columns:...})` | `export(..., format="csv", columns=...)` | `tail --format csv --follow=false` 与 `query --format csv` 对同一过滤与列列表逐字节一致；空结果仅表头 | `TestTailCSVMatchesQueryAndSDK` 与 `tracekit.Export` 对照 |
| 列选择与顺序 | `ExportOptions.Columns` | `columns=` | `--columns LIST` 逗号分隔/可重复，裁剪空白、保留顺序；合法列 `ts,ts_ns,level,event,trace,span,parent,kv`；省略时默认八列 | `TestTailCSVMatchesQueryAndSDK`（默认、子集、重排、重复指定、过滤） |
| 过滤与 project | 由过滤条件决定导出集合 | 同 | 共享 `--dir`/`--file`/`--level`/`--levels`/`--event`/`--kv`/时间窗/`--last`/`--project` 先过滤再编码；CSV 不附加 `project` 列 | `TestTailCSVMatchesQueryAndSDK/filtered` 与既有 `TestTailFormatProjectAttributionAndAliases` |
| 早期校验 | 未知/重复列由编码器报错 | `normalize_csv_columns` 抛导出错误 | 非 `--format csv`、显式空列表、未知列、重复列、`--format json-array`、`--json` 冲突均在写出表头/任何来源输出前失败，退出码 `1`、stdout 为空 | `TestTailCSVColumnsValidationFailsBeforeOutput`、`TestTailCSVHelpListsFlag` |
| 范围与非目标 | `Columns` 仅影响 CSV | 同 | `tail` 仍无 `--out`/`--gzip`/`--force`/`--agg`；`stats`/`index`/`bridge sync/stats/prune/info` 不接受 `--columns`；聚合 CSV 固定八列 | 既有 `output_test.go`/`columns_test.go` 回归 |

验证命令追加：

```bash
go test ./cmd/tracekit -run 'TestTailCSV|TestTailFormatsMatch|TestTailFormatValidation' -count=1 -v
```


## 21. CLI `tail` 原子输出与 gzip（T-71 追加）

> 2026-12-21 追加；不改写 §1–§20 的既有表格与编号。§18 中 `tail` 不接受
> `--out`/`--gzip`/`--force` 的描述属于 T-67 当时的能力范围，现由本节补充：
> `tail` 复用同一套输出 sink，仍不支持 `--agg`/`--format json-array`/`--stats`。

| 契约 | Go SDK | Python SDK | CLI (`tail`) | 共享用例 / 备注 |
| --- | --- | --- | --- | --- |
| 默认 stdout 不变 | 不提供 tail API | 不提供 tail API | 省略 `--out`/`--gzip`/`--force` 时输出与 T-70 前逐字节一致 | `TestTailFormatsMatchQueryOutput`、`TestTailCSVMatchesQueryAndSDK` 等既有回归 |
| 快照原子写 | `ExportFile` 临时文件 + 原子 rename | `export_file` 用 `mkstemp` + `os.replace` | `tail --follow=false --out FILE` 写 `.NAME.tmp-*` 后 `chmod 0644` + 原子 rename；自动创建父目录；stdout 为空 | `TestTailOutMatchesStdoutForFormatsAndColumns` 对照 raw/jsonl/table/csv/`--columns` 与 stdout 逐字节一致 |
| gzip | `ExportOptions.Gzip` | `gzip=True` | `--gzip` 压缩 stdout 或 `--out` 文件；解压后与未压缩输出逐字节一致 | `TestTailOutGzipFileAndStdout`、`TestTailOutFollowGzipCommitsOnCleanStop` |
| follow 提交 | N/A（SDK 无持续流） | N/A | follow 期间写临时文件并在每周期 Flush（gzip sync flush）；`SIGINT`/`SIGTERM`/context 取消正常停止时 Commit 原子发布，失败 Abort 清理；CSV/table 表头只写一次 | `TestTailOutFollowCommitsOnCleanStop`（目标在停止前不出现、停止后含 header + 追加行、无临时残留） |
| 覆盖保护与早期校验 | `ExportOptions.Overwrite` 默认拒绝 | `overwrite=False` 默认拒绝 | 默认拒绝已有 `--out`，`--force` 允许替换；空白路径、`--out=-`、无 `--out` 的 `--force`、已存在目标在写表头/校验来源前失败，退出码 `1`、stdout 为空 | `TestTailOutRefusesOverwriteAndPreservesTargetOnError`、`TestTailOutValidationFailsBeforeOutput` |
| 失败清理 | 导出错误删除临时文件、已有目标不变 | 同 | 来源缺失/写入失败清理临时文件，已有 `--out` 目标保持原内容且不创建新目标 | `TestTailOutRefusesOverwriteAndPreservesTargetOnError` |
| 帮助与范围 | SDK 文档说明 gzip/原子写 | 同 | 顶层 usage 的 Tail flags 与 `tail --help` 列出 `--out`/`--gzip`/`--force`；`tail` 仍无 `--agg`/`json-array`/`--stats`，`stats`/`index`/`bridge sync|stats|prune|info` 不接受这三个标志 | `TestTailOutHelpListsFlags`、既有输出/格式回归 |

验证命令追加：

```bash
go test ./cmd/tracekit -run 'TestTailOut|TestTailCSV|TestTailFormatsMatch|TestQueryOut' -count=1 -v
```

## 22. CLI 原子输出与 gzip（T-73 追加）

> 2026-12-21 追加；不改写 §1.1 的既有表格与正文。§1.1 中 CLI 的 gzip/路径
> 导出行在当时为 `N/A`，现由本节补充 `query` 与 `bridge query` 的等价 CLI
> 入口；Go/Python SDK 的 `ExportFile`/`export_file` 契约不变。

| 契约 | Go SDK | Python SDK | CLI (`query` / `bridge query`) | 共享用例 / 备注 |
| --- | --- | --- | --- | --- |
| 默认 stdout 不变 | `Export(w, ...)` | `export(stream, ...)` | 省略 `--out` 时直接写 stdout，字节与 T-66 前一致 | `cmd/tracekit/output_test.go` 逐格式与 stdout 对照 |
| 路径原子写 | `ExportFile` 写同目录临时文件后原子 rename | `export_file` 用 `mkstemp` + `os.replace` | `--out FILE` 写 `.NAME.tmp-*` 后 `chmod 0644` + rename；自动创建父目录；成功后 stdout 为空 | `TestQueryOutMatchesStdoutForFormatsAndAgg`、`TestQueryOutRefusesOverwriteAndPreservesTargetOnError`、`TestBridgeQueryOutMatchesStdoutAndGzip` |
| 覆盖保护 | `ExportOptions.Overwrite` 默认拒绝已有路径 | `overwrite=False` 默认拒绝；`overwrite=True` 允许替换 | 默认拒绝已有 `--out`；`--force` 允许替换；参数错误在扫描/开库前失败 | `TestQueryOutRefusesOverwriteAndPreservesTargetOnError`、`TestQueryOutValidationFailsBeforeScan`、`TestBridgeQueryOutValidationBeforeOpeningDB` |
| gzip | `ExportOptions.Gzip` 输出标准 gzip 流 | `gzip=True` 输出标准 gzip 流 | `--gzip` 包裹 stdout 或 `--out` 文件；解压后与未压缩输出逐字节一致 | `TestQueryOutGzipFileAndStdout`、`TestBridgeQueryOutMatchesStdoutAndGzip` |
| 失败清理 | 导出错误删除临时文件，已有目标不变 | 导出错误删除临时文件，已有目标不变 | 扫描/写入失败删除当前临时文件，已有 `--out` 目标保持原内容 | `TestQueryOutRefusesOverwriteAndPreservesTargetOnError` |
| 计数流隔离 | 统计由返回值/回调提供 | 统计由返回值/回调提供 | `--out`/`--gzip` 不影响 `--stats`：计数行仍只写 stderr；`query --agg` 与 `bridge query --agg` 文件内容与 stdout 模式一致 | `TestQueryOutKeepsStatsOnStderr`、`TestBridgeQueryOutMatchesStdoutAndGzip` |

## 22. 导出格式名归一契约（T-72-par-sdk 追加）

> 2026-12-21 追加；不改写 §1–§21 的既有表格与编号。§1.1 / §19 / §20 中
> 关于导出格式名与别名的描述由本节统一：`jsonl`/`json-array`/`csv`/`text`/
> `table`/`logfmt` 及其别名在所有入口都先裁剪首尾空白、再按大小写不敏感
> 匹配；错误消息仍回显调用方传入的原始值（受 120 字节诊断预算约束）。

| 契约 | Go 核心 / Go SDK | Python SDK | CLI (`query` / `bridge query` / `tail`) | 共享用例 / 备注 |
| --- | --- | --- | --- | --- |
| 大小写与空白 | `normalizeExportFormat` 先 `TrimSpace` + `ToLower`；`NewEventEncoder`/`Export`/`ExportFile` 与 Go SDK `Runtime.Export`/`ExportFile` 共用 | `_export.normalize_export_format` 与 `_read._normalize_export_format` 均为 `strip().lower()`；`EventEncoder`/`export`/`export_file`/`Reader.export`/源优先旧式 `export(dir, dest)` 一致 | `normalizeQueryFormat` 与 `normalizeTailFormat` 已为 `TrimSpace` + 小写；`query`/`bridge query`/`tail` 的 `--format` 一致 | `t71_consistency_test.go`、`sdk/go/tracekitx/t71_consistency_test.go`、`sdk/python/tests/test_t71_format_normalization.py` |
| 别名集合 | `json`/`ndjson`→`jsonl`，`array`/`json-arr`→`json-array`；`csv`/`text`/`table`/`logfmt` 原样 | 同左；旧式 `Reader.export` 也接受全部别名与混合大小写/空白 | `query`/`bridge query` 同左；`tail` 额外接受 `raw`，仍拒绝 `json-array` | Go/Python/CLI 对 `" JSON "`、`" Json-Arr "`、`" CSV "`、`"\tText\n"`、`" TABLE "`、`"logFMT"`、`" NDJSON "` 输出逐字节一致 |
| 错误语义 | 未知格式返回 `tracekit: export: unknown format <原始值>`（SDK 包装为 `tracekitx: export:`） | 旧式 `Reader.export` 保持 `QueryError`，新式 `export`/`EventEncoder` 保持 `ExportError`；文案均含 `unknown export format` 与原始值 | 参数校验在扫描/开库/写表头前失败：退出码 `1`、stdout 为空、stderr 带 `tracekit <cmd>:` 前缀 | `t71_consistency_test.go` 对照 core/CLI；Python 用例外同时断言 `QueryError`/`ExportError` 保留 `"  yaml  "` 回显 |
| 顶层帮助 | SDK 文档说明格式常量与别名 | Python 文档说明各导出入口同一归一规则 | `tracekit --help` 的 `--format` 列出六格式与别名并注明大小写不敏感；`--kv` 补齐 `k<=n`/`k>n`/`k<n`/`!k` | `TestT71TopLevelUsageListsFullKVAndFormats` |
| 兼容性 | NDJSON `v:1`、SQLite schema v1、CSV 默认八列、`ExportStats`、gzip/原子写、`tail` 默认 `raw` 与 follow/轮转语义不变 | 同左；公开导出符号与异常类型不变 | 同左；CLI 既有格式输出与退出码不变 | 全量 `go test ./... -count=1` 与 Python 408 用例 |

验证命令追加：

```bash
go test . -run 'TestT71' -count=1 -v
go test ./sdk/go/tracekitx -run 'TestT71' -count=1 -v
PYTHONPATH=sdk/python python3 -m unittest sdk/python/tests/test_t71_format_normalization.py -v
```


## 23. `kv:KEY` 分组键与桥 kv 存储对齐（T-72-par-sdk 追加）

> 2026-12-21 追加；不改写 §1–§22。Go `internal/agg.FormatValue` 是
> `kv:KEY` 组键与文本/logfmt 渲染的权威规则；本节补充 §1.1 与相关聚合/
> 桥章节的 Python 侧口径，修正 Python 旧实现把 `1e6` 与 `1000000.0` 合并为
> `1000000`、展开指数以及桥 `kv` 列键序/转义与 Go 不同的问题。

| 契约 | Go 核心 / Go SDK | Python SDK | CLI (`query` / `bridge query` / `stats --by`) | 共享用例 / 备注 |
| --- | --- | --- | --- | --- |
| 原始数字词法 | `DecodeLine` 使用 `json.Number`，`FormatValue` 原样返回 token | `decode_line` 用 `_RawInt`/`_RawFloat`；`_format_kv_value` 复用 `_display.format_kv_value` 原样返回 token | 与 Go 同一 `FormatValue` | `test_group_by_kv_preserves_raw_numbers_and_composites` 锁定 `1e6`、`1e-7`、`0.000001`、`1000000.0`、`0.5`、`123456.789`、`1e21` 各自独立成组 |
| 浮点/字符串/复合值 | `strconv.FormatFloat('g', -1, 64)`；字符串仅在空白/引号/等号等歧义时加引号；对象/数组 `json.Marshal` 排序键并 HTML 转义（`<`→`\u003c`） | `_go_format_float`/`quote_if_ambiguous`/`_compact_json` 与 Go 对齐；`{"b":2,"a":"<x>"}` 渲染为 `{"a":"\u003cx\u003e","b":2}` | 与 Go 同一编码器/渲染器 | 上述 Python 用例与 `TestT71KVGroupKeysMatchPythonAndCLI` 对照 CLI `--agg count --group-by kv:...` 字节 |
| 桥 kv 存储 | Go `bridge` 以 `json.Marshal(event.KV)` 写 `kv` 列（键排序、HTML 转义、`json.Number` 原样） | `_flush_batch` 改用 `_compact_json(event.kv)`；`group_counts` 读取时以 `_RawInt`/`_RawFloat` 解码 | CLI `bridge sync` 与 `bridge query --agg` 读取同一 `kv` 列 | `TestT71KVGroupKeysMatchPythonAndCLI` 校验 Python 建库→Go `GroupCounts` 与 Go 建库→Python `aggregate_groups`/`group_counts` 双向一致 |
| 聚合与统计入口 | `agg.GroupKey`/`agg.KVGroupKey`/`FormatValue` | `Reader.aggregate_groups`、模块 `aggregate_groups`、`Store.aggregate_groups`、`Store.group_counts` 均走同一 `_format_kv_value` | `query --agg --group-by kv:KEY`、`bridge query --agg --group-by kv:KEY`、`stats --by kv:KEY` | `test_bridge_aggregate.py::BridgeKVGroupKeyTest` 对照 NDJSON 与桥输出 |
| 兼容性 | NDJSON `v:1`、SQLite schema v1、`kv` 列 schema 不变 | 只修正分歧输出；缺键仍为 `(missing)`、bool/null/普通字符串语义不变 | 输出字节不变 | 全量 `go test ./... -count=1` 与 Python 408 用例 |

## 22. CLI `stats` 原子输出与 gzip（T-72 追加）

> 2026-12-21 追加；不改写 §1–§21 的既有表格与编号。§18/§19/§21 中
> `stats` 不接受 `--out`/`--gzip`/`--force` 的描述属于当时能力范围，现由本节
> 补充：`tracekit stats` 与 `tracekit bridge stats` 复用同一套输出 sink。

| 契约 | Go SDK | Python SDK | CLI (`stats` / `bridge stats`) | 共享用例 / 备注 |
| --- | --- | --- | --- | --- |
| 默认 stdout 不变 | 不提供 stats CLI API | 不提供 stats CLI API | 省略 `--out`/`--gzip`/`--force` 时文本与 `--json` 输出逐字节不变 | 既有 `stats_by_test.go`、`bridge_stats_by_test.go`、`cli_test.go` 回归 |
| 路径原子写 | N/A | N/A | `--out FILE` 写 `.NAME.tmp-*` 后 `chmod 0644` + 原子 rename；自动创建父目录；成功后 stdout 为空 | `TestStatsOutMatchesStdout`（文本/JSON/`--by` 与 stdout 逐字节对照） |
| gzip | N/A | N/A | `--gzip` 包裹 stdout 或 `--out` 文件；解压后与未压缩输出逐字节一致 | `TestStatsOutGzipFileAndStdout`（`stats` 与 `bridge stats` 文本/JSON） |
| 覆盖保护与早期校验 | N/A | N/A | 默认拒绝已有 `--out`，`--force` 允许替换；空白路径、`--out=-`、无 `--out` 的 `--force` 在扫描/开库前失败，退出码 `1`、stdout 为空 | `TestStatsOutValidationFailsBeforeScan` |
| 失败清理 | N/A | N/A | 坏行/缺来源/缺库/写入失败清理临时文件，已有目标保持原内容且不创建新目标 | `TestStatsOutRefusesOverwriteAndPreservesTargetOnError` |
| 帮助与范围 | N/A | N/A | 顶层 usage 的 Stats flags 与 `bridge` 帮助列出 `--out`/`--gzip`/`--force`；`index`、`bridge sync|prune|info` 不接受这三个标志 | `TestStatsOutHelpListsFlags` |

验证命令追加：

```bash
go test . -run 'TestT71KVGroupKeysMatchPythonAndCLI' -count=1 -v
PYTHONPATH=sdk/python python3 -m unittest \
  sdk/python/tests/test_agg_hardening.py \
  sdk/python/tests/test_bridge_aggregate.py -v
go test ./cmd/tracekit -run 'TestStatsOut|TestStatsBy|TestBridgeStats' -count=1 -v
```
