# Python SDK 契约（stats / tail / agg / 异常）

> 适用：`tracekit_embed` v0.5.x（`VERSION = "0.5.0"`），事件 schema 固定为
> `v=1`。本文固定 Python SDK 与 Go CLI 共用的读侧行为，并把每条承诺映射到
> [`sdk/python/tests/test_py_contract.py`](../sdk/python/tests/test_py_contract.py)
> 的用例。
>
> 关联：[Python API 参考](api-reference/python.md)、
> [Python SDK README](../sdk/python/README.md)、
> [跨端契约矩阵](contract-matrix.md)、
> [跨语言线格式](sdk-wire-contract.md)、
> [stats/tail/agg 命令示例](query-stats-tail-agg.md)。

## 1. 契约范围

Python SDK 的稳定读侧公开面是：

| 能力 | Python 入口 | 对照命令 | 本文约束 |
| --- | --- | --- | --- |
| 运行状态 | `Tracer.stats()` → `Stats` | `tracekit stats --json` | 计数、持久化、关闭语义 |
| 尾部快照 | 无 Python API；用同一批 NDJSON | `tracekit tail --follow=false` | 顺序、`-n`、`--event`、`--level`、字段顺序 |
| 聚合 | `Reader.aggregate` / `aggregate_groups` | `tracekit query --agg ...` | `count/sum/avg/p50/p90/p95/p99`、`skipped`、排序、`top`、CSV |
| 批量导出 | `Reader.export` / `export` → `ExportStats` | `tracekit query --format ...` | `jsonl`/`json-array`/`csv`、gzip、路径/流、原子写、覆盖保护 |
| 异常 | `TracekitError` 层次 | CLI 退出码/错误文本 | 错误类型、内置基类、坏段恢复 |

`tail` 不是 Python SDK 的独立 API：Python 负责写出与 Go 完全一致的 NDJSON，
`tracekit tail` 是这批分段的标准快照/跟随工具。契约测试用 Python 写段、CLI 读
段，确保两端没有“各自实现一套”的漂移。`Reader.export` 与
`tracekit query --format jsonl|json-array|csv` 共用编码规则，逐字节一致性由
`sdk/python/tests/test_cli_contract.py::test_python_export_matches_cli_bytes`
固定；路径/流、gzip、列裁剪和坏行统计由
`sdk/python/tests/test_export.py` 覆盖。

## 2. 复现方式

```bash
go build -o /tmp/tracekit ./cmd/tracekit

PYTHONPATH=sdk/python TRACEKIT_BIN=/tmp/tracekit \
  python3 -m unittest \
    sdk/python/tests/test_py_contract.py -v
```

未设置 `TRACEKIT_BIN` 时，涉及 CLI 的 `TailContractTest` 与
`AggregateContractTest` 会跳过，纯 Python 的 stats/异常用例仍会执行。完整
Python 套件：

```bash
PYTHONPATH=sdk/python TRACEKIT_BIN=/tmp/tracekit \
  python3 -m unittest discover -s sdk/python/tests -t sdk/python -v
```

## 3. 用例矩阵（14 条）

固定数据集：`Tracer(Config(dir=tmp, service="py-contract", capacity=64))` 写
`contract.one`（info，`dur=10ms`，`phase=open`）、`contract.two`
（warn，`dur=30ms`，`n=2`）、`other.one`（info，无字段），再 `close()`。
加上 `span.start`、`trace.start`、`trace.stop` 三个生命周期事件，共 6 条。

| # | 用例 | 断言 |
| --- | --- | --- |
| 1 | `StatsContractTest.test_persisted_stats_match_cli_stats` | `emitted=written=6`、`segments=1`、`ring_len=0`、`rejected/dropped/write_errors=0`、`last_error=None`；CLI `stats --json` 的 `events`/`segments`/`levels`/`events_by_name` 与 Python 一致 |
| 2 | `StatsContractTest.test_memory_only_stats_never_report_persistence` | `dir=""` 时 `persist=False`、`written=0`、`segments=0`、`ring_len=4`，内存 ring 不冒充落盘 |
| 3 | `StatsContractTest.test_rejected_emit_after_close_only_changes_rejected` | `close()` 后 emit 只增加 `rejected`，不增加 `emitted`/`written` |
| 4 | `TailContractTest.test_tail_preserves_wire_order_and_reader_order` | 6 行顺序与 `Reader.scan()` 一致；每行顶层键顺序固定为 `v,ts,ts_ns,level,trace,span,parent,event,kv`；`dur` 保持整数纳秒 |
| 5 | `TailContractTest.test_tail_event_glob_and_limit_return_last_matches` | `--event 'contract.*'` 只返回两条业务事件；`-n 1` 取最后一条匹配；`--level warn` 只返回 `contract.two` |
| 6 | `AggregateContractTest.test_scalar_aggregates_match_cli_json` | `count/sum/avg/p50/p90/p95/p99` 的 `to_dict()` 与 CLI `--format json-array` 逐字段相等；`events=6`，数值聚合 `samples=2`、`skipped=4` |
| 7 | `AggregateContractTest.test_grouped_counts_sort_and_top_match_cli` | 按 level 分组为 `info=5,warn=1`；排序为 value 降序、组名升序；`top=1` 只留 `info`；与 CLI JSON 相等 |
| 8 | `AggregateContractTest.test_missing_kv_bucket_matches_cli` | 缺 `phase` 的事件归入 `(missing)`（5 条），`open=1`，与 CLI 分组一致 |
| 9 | `AggregateContractTest.test_csv_bytes_match_cli` | Python `agg_results_to_csv` 与 CLI `--format csv` 字节相等；表头固定，`avg` 行为 `avg,dur,,,20000000,6,2,4` |
| 10 | `AggregateContractTest.test_invalid_aggregate_arguments_raise_query_error` | 未知 `mode`、空 `field`、空/未知/缺键 `group_by`、负 `top` 均抛 `QueryError`（同时是 `ValueError`、`TracekitError`） |
| 11 | `ExceptionContractTest.test_invalid_config_is_a_tracekit_value_error` | `capacity=-1`、`min_level="loud"` 抛 `ErrInvalidConfig`，同时可被 `ValueError`/`TracekitError` 捕获，消息带字段名 |
| 12 | `ExceptionContractTest.test_closed_flush_is_a_tracekit_runtime_error` | `close()` 后 `flush()` 抛 `ErrClosed`，同时是 `RuntimeError`、`TracekitError` |
| 13 | `ExceptionContractTest.test_bad_segment_raises_query_error_and_skip_bad_recovers` | 坏 JSON 段抛 `QueryError`，消息含 `bad.ndjson`；`skip_bad=True` 返回空列表而不是崩溃 |
| 14 | `ExceptionContractTest.test_invalid_filter_raises_query_error` | 非法 `since/until`、`since > until`、非法 `min_level`、负 `limit` 均抛 `QueryError` |

## 4. `Stats` 计数语义

`Stats` 是快照，不随之后的写入回溯变化；`close()` 后仍可读取。

| 字段 | 语义 |
| --- | --- |
| `emitted` | 已接受的事件数，含 `span.start`/`trace.start`/`trace.stop` 生命周期事件；关闭后拒绝的 emit 不计入 |
| `written` | 已落盘事件数；持久化模式下 `close()` 返回后应等于 `emitted` |
| `dropped` | ring 满时丢弃的最旧事件数 |
| `rejected` | `close()` 开始后仍调用 emit 的次数 |
| `write_errors` | 后台写盘错误次数；健康时为 `0` |
| `segments` | 当前分段数；内存模式为 `0` |
| `ring_len` | 仍在内存 ring 中、尚未落盘的事件数；正常关闭后为 `0` |
| `persist` | 是否绑定目录；`dir=""`/`"-"` 为 `False` |
| `last_error` | 后台写盘最近一次异常；健康时为 `None` |

内存模式（`dir=""`）保留 ring 供 `snapshot()` 读取，但永远不会报告
`written>0` 或 `segments>0`，避免把“可回放的内存事件”误判为已持久化。

## 5. `tail` 快照语义

- `--follow=false` 打印当前匹配行后退出，适合脚本与回归。
- `-n N` 取**最后 N 条匹配事件**，不是文件前 N 条。
- `--event` 使用与 query 相同的 glob；`--level` 是包含下界。
- 输出就是落盘的 NDJSON 行：顶层字段顺序固定为
  `v,ts,ts_ns,level,trace,span,parent,event,kv`，`kv` 内的 `Dur` 为整数纳秒。
- 事件顺序等于 `Reader.scan()` 的扫描顺序：分段文件名排序，段内保持写入顺序。

生命周期事件也会出现在 `tail` 中；只关心业务事件时用 `--event 'your.*'`。

## 6. 聚合语义

### 6.1 计数与样本

- `events`：匹配过滤器的全部事件数（含没有目标字段的事件）。
- `samples`：参与数值计算的事件数；`count` 模式下等于 `events`。
- `skipped`：字段缺失、非数值或非有限值的事件数；`count` 模式恒为 `0`。
- `value`：`count` 为事件数，`sum` 为样本和，`avg` 为样本均值，`p50`/`p90`/`p95`/`p99` 为
  nearest-rank 95 分位；无样本时数值聚合返回 `0`。

### 6.2 分组与 CSV

- `group_by` 支持 `level|event|trace|span|parent|kv:KEY`。
- 缺少 `kv:KEY` 的事件归入组名 `(missing)`，不会丢弃。
- 分组结果按 `value` 降序、组名升序排序；`top>0` 在此排序后截断。
- CSV 列顺序固定为
  `agg,field,group_by,group,value,events,samples,skipped`，与 CLI
  `--format csv` 字节一致；未分组时 `group_by`/`group` 为空字符串。

## 7. 异常契约

| 异常 | 内置基类 | 触发场景 |
| --- | --- | --- |
| `TracekitError` | `Exception` | 所有 SDK 主动错误的公共基类 |
| `ErrInvalidConfig` | `ValueError` | `Config.capacity/segment_bytes/flush_interval` 为负、非法 `min_level`、`dir` 指向普通文件 |
| `ErrClosed` | `RuntimeError` | `close()` 后调用 `flush()` |
| `QueryError` | `ValueError` | 坏段/坏行、非法过滤、非法聚合参数、`since > until`、索引版本/格式错误 |
| `ExportError` | `RuntimeError` | 未知导出格式/CSV 列、空流、目标已存在、导出取消 |

具体类都同时继承 `TracekitError` 和历史内置基类，因此新代码可以
`except TracekitError` 统一兜底，旧代码的 `except ValueError` /
`except RuntimeError` 不需要修改。坏段错误文本包含 `<path>:<line>`；
需要“尽量读完”时使用 `skip_bad=True`。

## 8. 边界与兼容

- 本文覆盖 v0.5.x 的读侧行为（沿用 v0.3 起的契约）；NDJSON schema 仍为 `v=1`，v0.2 段无需迁移。
- `tail` 由 Go CLI 提供，Python 侧不复制跟随/信号处理逻辑；契约由写段/读段
  的跨端测试保证。
- 契约测试固定业务事件数量与生命周期事件数量；若生命周期事件发生变化，
  必须同时更新本文、`sdk/python/README.md` 与跨端用例。
- 时间戳与 id 每次运行不同，因此测试不断言绝对值，只断言字段存在、类型、
  顺序和聚合结果。

## 9. 读侧保守头部预筛选（T-57 追加）

> 2026-12-20 追加；§1–§8 的读侧行为与用例编号不变。Python `Reader`/`scan`/
> `query`/`export`/聚合共用的 `_scan` 在设置头部过滤时启用保守行级预筛选。

- 触发条件：`QueryFilter` 含至少一个头部条件（`since`/`until`、`min_level`/
  `levels`、`trace`/`span`/`parent`、`event`）；只有 `kv` 过滤或空过滤时不启用。
- 跳过条件：仅当规范 ASCII NDJSON 行头部可证明不匹配，且整行尾部通过规范
  JSON 校验时才跳过 `decode_line` 的 `json.loads`；所有其他行（含空白、重排、
  转义/非 ASCII、嵌套 `kv`、未知级别、`ts_ns=0` 且有 `ts`、复杂 glob、类型
  不符、畸形/超长数字）一律回退原解码。
- 语义不变：返回事件、顺序、`Event` 字段与 `kv`、`limit`、`skip_bad`、严格
  `<path>:<line>` 诊断及 `ScanStats.lines/bad_lines/skipped/matched` 与未启用
  预筛选时逐项一致；`decode_line` 直接调用不受影响。
- 测试与基准：[`sdk/python/tests/test_prefilter.py`](../sdk/python/tests/test_prefilter.py)
  覆盖 25 组过滤 × 18 条正常/异常语料对照、保守回退、助手对齐、统计/诊断/
  `limit`；`bench_read.py` 中位 `query-filtered` 166.94→71.73 ms，详见
  [`docs/benchmarks.md` §40](benchmarks.md)。

## 10. T-58 复核补记：预筛选隔离基准

> 2026-12-20 追加；§1–§9 的用例编号与读侧契约不变。T-58 复核确认 §9 与
> `sdk/python/tracekit_embed/_prefilter.py`、`_read.py`、`_export.py` 及
> `test_prefilter.py` 一致；新增
> [`sdk/python/bench/bench_prefilter.py`](../sdk/python/bench/bench_prefilter.py)
> 隔离测量 `HeaderPrefilter.reject` 的 11 个规范拒绝/命中/回退场景（5 轮中位
> 0.12–3.26 µs/行），并由
> [`sdk/python/tests/test_bench_prefilter.py`](../sdk/python/tests/test_bench_prefilter.py)
> 固定 `--quick --json` 结构与预期判定，实测与复现命令见
> [`docs/benchmarks.md` §42](benchmarks.md)。

## 11. 六格式流式导出（T-58 追加）

> 2026-12-20 追加；§1–§10 的既有行为与编号不变，§1 批量导出行中的三格式
> 列表由本节扩展。Python SDK 现在与 CLI `query` 一样支持六种导出格式：

- 常量：`EXPORT_JSONL="jsonl"`、`EXPORT_JSON_ARRAY="json-array"`、
  `EXPORT_CSV="csv"`、`EXPORT_TEXT="text"`、`EXPORT_TABLE="table"`、
  `EXPORT_LOGFMT="logfmt"`；`jsonl` 默认不变。
- 入口：顶层 `export`/`export_file`、`EventEncoder` 与 `Reader.export`/
  `export_file` 均接受 `text`/`table`/`logfmt`；`gzip`、路径原子写、覆盖保护、
  `limit`、`skip_bad`、进度与取消语义沿用原有流式实现；`columns` 仅对 `csv`
  生效。
- 输出字节：`text` 为 `2026-12-12T00:00:00.500Z  WARN   <event>` 头加缩进
  排序 kv 块（100 字节折行）；`table` 先写固定表头 `TIME/LEVEL/EVENT/TRACE/
  SPAN/PARENT/KV`（空结果也只写表头）；`logfmt` 为单行 `ts=` RFC3339Nano、
  小写级别、`event=`/kv 键按 `BareOrQuoted`、`0x` id 与 Go
  `FormatFloat('g',-1)`。数值 `kv` 仍保留原始 JSON 词法，未保留词法时按
  Go `FormatFloat` 格式；嵌套值按 Go `encoding/json` 紧凑输出。
- 与 CLI 逐字节一致：`test_cli_contract.py` 增加 `text`/`table`/`logfmt` 的
  CLI 对照（含父 span、截断、特殊键/值、原始数字 token、嵌套 kv 与空结果）；
  Go/Python 跨语言 parity 追加 `text-all`、`table-warn`、`logfmt-http` 三例。
- 错误：未知格式仍抛 `QueryError`，文案扩展为
  `(want "jsonl", "json-array", "csv", "text", "table", or "logfmt")`；
  旧三格式的合法输入与错误类型不变。

## 12. 写入端运行时字段预算（T-59 追加）

> 2026-12-20 追加；§1–§11 的计数项、用例与读侧语义不变。Python 写入端
> 现在在 `encode_event`/`Tracer` 路径执行与 Go ring 相同的运行时字段预算，
> 不再只依赖发前 `FieldBudget.validate`。

- 事件名最多 48 个 UTF-8 原始字节，超限截断到不超过 48 字节的最长合法
  UTF-8 前缀并置 `trunc_name:true`（ASCII 输入与 Go 字节切片逐字节一致）。
- 紧凑 JSON `kv` body 按插入顺序累计，最多 256 个 UTF-8 字节；第一个放不下
  的字段整对回滚，其后字段全部丢弃，并置 `trunc_kv:true`。保留的 `kv` 仍为
  合法对象（可能为 `{}`）；两个标记同时出现时顺序固定为 `trunc_kv`、
  `trunc_name`，均位于 `kv` 之后。
- `Tracer.stats()` 返回的 `Stats` 增补 `truncated`（默认 `0`），口径与 Go
  `Stats.Truncated` 一致：只统计发生 kv 截断的已接受事件，仅事件名截断不递增
  该计数；`emitted`/`written`/`dropped`/`rejected` 等既有计数语义不变。
  `Event.truncated`/`Event.Truncated` 仍折叠任一标记与 legacy `trunc`。
- 普通大小事件输出与既有 NDJSON `v:1` 字节不变；读取端、SQLite schema v1 与
  `baseline.json` 不受影响。测试见
  [`test_truncation.py`](../sdk/python/tests/test_truncation.py)（边界、UTF-8、
  顺序丢弃、双标记、stats、落盘/Reader 往返）、
  [`test_wire_alignment.py`](../sdk/python/tests/test_wire_alignment.py) 及 Go
  [`TestPythonSDKTruncationParity`](../python_truncation_test.go)；完整线格式
  说明见 [`sdk-wire-contract.md`](sdk-wire-contract.md) §10。

## 13. T-60 复核补记：六格式导出与写入端预算隔离基准

> 2026-12-20 追加；§1–§12 的用例编号、语义与既有正文不变。T-60 复核确认
> §11 的六格式常量/入口/空结果/错误文案与 §12 的 48B/256B 预算、标记顺序、
> `Stats.truncated` 口径与代码及测试一致，没有新增或变更公开语义。

- 新增 [`sdk/python/bench/bench_export.py`](../sdk/python/bench/bench_export.py)
  隔离测量 Python 六种格式的单次 `EventEncoder.encode`（与 Go
  `BenchmarkEventEncoderFormats` 同 4 条确定性语料）；计时前对每种格式执行
  两次完整生命周期并校验逐字节确定性与格式不变量，随后输出到丢弃 sink，
  不计表头、`close()`、扫描或文件 I/O。`--quick --json` 的 stdout 单 JSON
  文档与六格式正值范围由
  [`test_bench_export.py`](../sdk/python/tests/test_bench_export.py) 固定。
- 六格式与字段预算的既有契约守卫不变：`test_export.py`、
  `test_index_export.py`、`test_cli_contract.py`、
  `test_truncation.py`、`test_wire_alignment.py`、`test_budget.py` 与 Go
  `python_truncation_test.go`；实测数值、机器、复现命令及 T-58/T-59 文档
  覆盖复核见 [`docs/benchmarks.md` §45](benchmarks.md) 与
  [`docs/contract-matrix.md` §10](contract-matrix.md)。
- 速查：

```bash
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_export.py \
  --iterations 10000 --runs 3
PYTHONPATH=sdk/python python3 -m unittest \
  sdk/python/tests/test_bench_export.py sdk/python/tests/test_export.py \
  sdk/python/tests/test_truncation.py -q
```

## 14. T-61 复核补记：分组聚合读侧基准

> 2026-12-20 追加；§11–§13 的导出与字段预算契约不变。本节只记录
> `aggregate_groups` 的分组读侧行为与新增基准，不改变公开语义。

- 分组维度、行序、`top`、`Events/Samples/Skipped` 口径与 `kv:KEY` 组键
  格式与 Go `Runtime.AggregateGroups` 一致：值降序、组名升序，`top` 是全序
  前缀，`count` 的 `samples == events` 且 `skipped == 0`，数值模式缺字段或
  非数值计 `skipped`。既有守卫为
  [`test_agg_hardening.py`](../sdk/python/tests/test_agg_hardening.py)、
  [`test_py_contract.py`](../sdk/python/tests/test_py_contract.py) 与 Go
  `TestAggregateGroupsReconcileWithScalar`。
- 新增 [`sdk/python/bench/bench_agg_groups.py`](../sdk/python/bench/bench_agg_groups.py)
  测量四种分组形状（level/event 计数、level 的 `p95`、`kv:path` 高基数）。
  它自带确定性 20k 语料与 `oracle()`：计时前逐组比对 `events`，并核对
  `top` 前缀、整语料事件守恒与 `scan()` 计数，任一不符即以非零退出并打印
  `FAIL:`。
- `--quick --json` 的 stdout 单 JSON 文档、stderr 进度、四个用例键与正值
  范围由
  [`test_bench_agg_groups.py`](../sdk/python/tests/test_bench_agg_groups.py)
  固定；同一测试注入错误 oracle，要求脚本非零退出，防止校验退化成硬编码
  `ok`。
- 速查：

```bash
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_agg_groups.py \
  --events 20000 --runs 3
PYTHONPATH=sdk/python python3 -m unittest \
  sdk/python/tests/test_bench_agg_groups.py sdk/python/tests/test_agg_hardening.py -q
```

- 实测数值见 [`docs/benchmarks.md` §50](benchmarks.md)，契约覆盖见
  [`docs/contract-matrix.md` §15](contract-matrix.md)。
