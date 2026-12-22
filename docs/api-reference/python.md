# Python SDK `tracekit_embed` API 参考

> 包：`tracekit_embed` · 适用：v0.5.x（`VERSION = "0.5.0"`）
> 关联：[API 参考总览](../api-reference.md)、
> [Python SDK README](../../sdk/python/README.md)、
> [跨语言线格式](../sdk-wire-contract.md)、[Python 读侧设计](../t12-sdk.md)

`tracekit_embed` 是零依赖 SDK：写入端生成与 Go 完全相同的 NDJSON，读端直接解析
同一批分段，不依赖 Go 二进制或子进程。模块级 `__all__` 就是稳定的公开面。

```python
from tracekit_embed import (
    AGG_CSV_HEADER, EVENT_CSV_HEADER, MAX_LINE_BYTES, VERSION,
    Config, Tracer, Reader, QueryFilter, KVFilter,
    Event, ExportStats, ScanStats, AggResult, AggMode, Stats, Span, Level, Field,
    Str, Int, Uint, Bool, Float, Dur,
    FieldBudget, EventCatalog, BudgetIssue,
    default_budget, load_event_catalog, parse_event_catalog, encoded_kv_bytes,
    export, decode_line, query_with_stats, scan_with_stats, bridge,
    ErrClosed, ErrInvalidConfig, ExportError, BridgeError, QueryError,
    TracekitError,
)
```

## 1. 常量

| 符号 | 值 | 说明 |
| --- | --- | --- |
| `VERSION` | `"0.5.0"` | 与 `sdk/VERSION` 一致 |
| `MAX_LINE_BYTES` | `8388608` | 单行 NDJSON 上限（8 MiB） |
| `AGG_CSV_HEADER` | `["agg","field","group_by","group","value","events","samples","skipped"]` | 聚合 CSV 列顺序，与 CLI `--format csv` 一致 |
| `EVENT_CSV_HEADER` | `["ts","ts_ns","level","event","trace","span","parent","kv"]` | 事件 CSV 列顺序，与 Go `EventCSVHeader` 一致 |
| `AggMode` | `Literal["count","sum","avg","p50","p90","p95","p99"]` | 聚合模式的类型别名；运行时仍接受字符串，非法值抛 `QueryError` |

## 2. 写入端

### 2.1 `Config`

```python
Config(
    dir="", capacity=65536, segment_bytes=8388608,
    flush_interval=0.1, min_level=Level.TRACE,
    service="service", disabled=False,
)
```

| 字段 | 默认 | 说明 |
| --- | --- | --- |
| `dir` | `""` | 分段目录；空串仅内存 |
| `capacity` | `65536` | ring 容量 |
| `segment_bytes` | `8388608` | 分段滚动阈值 |
| `flush_interval` | `0.1` | 后台 drain 秒数 |
| `min_level` | `Level.TRACE` | 最低级别；非法值抛 `ErrInvalidConfig` |
| `service` | `"service"` | 根 span 名称 |
| `disabled` | `False` | 为真时所有写入为 no-op |

`Config.from_env(prefix="TRACEKIT", service=None, **overrides)` 读取
`<PREFIX>_TRACE*`，变量名与 Go SDK 对齐；`overrides` 优先于环境变量。

### 2.2 `Tracer`

| 方法/属性 | 签名 | 说明 |
| --- | --- | --- |
| `Tracer(config=None)` | `Optional[Config]` | 创建写入端；`None` 使用零值配置 |
| `emit` | `(level, event, *fields, **kv)` | 写到当前 context span；无 span 时写根 span |
| `emit_span` | `(span, level, event, *fields, **kv)` | 写到显式 span |
| `emit_root` | `(level, event, *fields, **kv)` | 写到进程根 span |
| `trace` / `debug` / `info` / `warn` / `error` / `fatal` | `(event, *fields, **kv)` | 对应级别的根 span 快捷方式 |
| `emit_error` | `(event, error, *fields, **kv)` | 当前 span 的 error 事件，追加截断后的 `error`；截断时再加 `trunc_error=True` |
| `emit_error_span` | `(span, event, error, *fields, **kv)` | 指定 span 的错误事件 |
| `emit_error_root` | `(event, error, *fields, **kv)` | 根 span 的错误事件 |
| `new_span` | `(parent=None) -> Span` | 只创建 span；无 parent 时新建 trace |
| `child` | `(parent, name) -> Span` | 创建子 span |
| `span` | `(name, parent=None)` | 上下文管理器，退出时写 `span.end` |
| `end` | `(span)` | 结束 span 并写 `span.end` |
| `flush` / `close` | `()` | 刷盘 / 关闭；`close` 幂等 |
| `stats` | `() -> Stats` | 计数器快照 |
| `snapshot` | `() -> List[Dict]` | 内存 ring 内容 |
| `reader` | `() -> Reader` | 绑定同一目录的读端 |
| `query` / `scan` / `count` | `(**kw)` | 读侧快捷方式 |
| `query_with_stats` | `(**kw) -> Tuple[List[Event], ScanStats]` | 与 `query` 同一趟扫描，额外返回计数 |
| `scan_with_stats` | `(**kw) -> Tuple[Iterator[Event], ScanStats]` | 流式读端 + 随迭代更新的计数 |
| `aggregate` | `(mode="avg", field="dur", **kw) -> AggResult` | 单组聚合 |
| `aggregate_groups` | `(mode="count", field="dur", group_by="event", top=0, **kw)` | 分组聚合 |
| `export` | `(dest, **kw) -> ExportStats` | 流式批量导出；等价于 `reader.export(...)` |
| `root` / `dir` / `service` / `enabled` / `closed` / `last_error` | 属性 | 根 span、配置与诊断 |

`level` 接受 `Level`、整数或字符串；非法字符串抛 `ValueError`，不再静默降级。
`*fields` 是 `Str/Int/...` 构造的 `Field`，`**kv` 是便捷的字符串/数字字段。

### 2.3 `Span` 与 `Field`

| 类型 | 构造 | 字段 |
| --- | --- | --- |
| `Span` | `Span(trace_id, id, parent_id=0, start_ns=0)` | `trace_id`、`id`、`parent_id`、`start_ns`；`is_zero()` |
| `Field` | `Str/Int/Uint/Bool/Float/Dur(key, value)` | `key`、`value`；`Dur` 接受秒数或 `timedelta` |
| `Level` | 枚举 | `TRACE`、`DEBUG`、`INFO`、`WARN`、`ERROR`、`FATAL`；`.wire` 返回小写名 |

### 2.4 字段预算校验

| 符号 | 说明 |
| --- | --- |
| `FieldBudget` | 目录 `limits` 模板：`event_name_bytes`、`kv_bytes`、`levels`、`clip_bytes` |
| `EventCatalog` | 目录 JSON 的解析结果；`projects` 用于基线 warning |
| `BudgetIssue` | 单条校验结果：`rule`、`field`、`detail`、`warning` |
| `default_budget()` | 默认字段预算模板（v0.4 引入） |
| `load_event_catalog(path)` / `parse_event_catalog(data)` | 读取/解析目录；缺 schema 或 budget 抛 `ValueError` |
| `encoded_kv_bytes(fields)` | 与 `encode_event` 相同的紧凑 JSON kv 字节数（不含花括号） |
| `EventCatalog.validate(event, level, *fields, project=None)` | 超限为 error，基线外事件为 warning |
| `FieldBudget.validate(event, level, *fields)` | 只按预算模板校验 |

```python
from tracekit_embed import Level, Str, load_event_catalog

catalog = load_event_catalog("testdata/event-catalog.json")
issues = catalog.validate(
    "queue.enqueue", Level.INFO, Str("flow", "f1"), project="tun-cake"
)
assert not [i for i in issues if not i.warning], issues
```

规则与 Go `tracekitx` 对齐，详见
[事件目录 §4](../event-catalog.md#4-sdk-字段预算校验工具t-24)。

## 3. 读取端

### 3.1 `Reader`

| 方法 | 签名 | 说明 |
| --- | --- | --- |
| `Reader` | `(dir="", files=(), *, require_dir=False)` | 读端；`files` 显式列出文件/目录；`require_dir` 让缺失目录报错 |
| `files()` / `segments()` | `() -> List[str]` | 选中的分段 |
| `filter` | `(**kw) -> QueryFilter` | 构造过滤器，参数同 `QueryFilter` |
| `scan` | `(**kw) -> Iterator[Event]` | 流式读取 |
| `scan_with_stats` | `(**kw) -> Tuple[Iterator[Event], ScanStats]` | 流式读取并返回同一次扫描的计数对象；计数随迭代推进更新 |
| `query` / `events` | `(**kw) -> List[Event]` | 一次性读取 |
| `query_with_stats` | `(**kw) -> Tuple[List[Event], ScanStats]` | 一次性读取并返回同一趟扫描的计数 |
| `count` | `(**kw) -> int` | 命中数 |
| `aggregate` | `(mode="avg", field="dur", **kw) -> AggResult` | 单组聚合 |
| `aggregate_groups` | `(mode="count", field="dur", group_by="event", top=0, **kw)` | 分组聚合 |
| `export` | `(dest, format="jsonl", gzip=False, columns=None, limit=0, overwrite=False, progress=None, **kw) -> ExportStats` | 流式导出到路径或可写流 |

`Reader` 也可直接迭代（等价 `scan()`）。模块级 `query`、`scan`、
`query_with_stats`、`scan_with_stats`、`aggregate`、`aggregate_groups`、`export`
接受 `QueryFilter`、目录路径、文件序列或 `None`。

`Tracer.aggregate`/`Reader.aggregate` 与对应的 `*_groups` 的 `mode` 参数类型为
`AggMode`（`Literal["count","sum","avg","p50","p90","p95","p99"]`），返回类型固定为
`AggResult` / `List[AggResult]`，便于 IDE 与 mypy 推断。

### 3.2 `QueryFilter` 与 `KVFilter`

```python
QueryFilter(
    files=(), dir="", trace=None, span=None, parent=None,
    event="", kv=(), since=None, until=None,
    min_level=None, levels=None, limit=0, skip_bad=False,
    require_dir=False,  # 缺失目录时报错；默认仍为空结果
    index=None,          # 可选 SegmentIndex；纯优化，缺失/过期时回退扫描
)
KVFilter(key, value="", op="")
KVFilter.parse("status>=500")
```

- `trace/span/parent` 接受整数或十进制/`0x` 字符串。
- `kv` 接受字符串列表（`["len>=64", "queue=inbound"]`）、`KVFilter` 或映射。
- `since/until` 接受 RFC3339、日期、Unix 秒/纳秒、相对时间（`10m`）和 `"now"`。
- `min_level`/`levels` 接受级别名、`Level` 或整数集合；二者取交集。
- `op` 支持 `""`/`"="`/`"=="`、`"!="`、`"~"`、`"!~"`、`">"`、`">="`、`"<"`、
  `"<="`、`"exists"`、`"!exists"`；语义与 CLI 一致。

### 3.3 `Event` 与 `AggResult`

| 类型 | 字段/方法 |
| --- | --- |
| `Event` | `version`、`ts`、`ts_ns`、`level`、`trace_id`、`span_id`、`parent_id`、`name`、`kv`、`truncated`；`trace`/`span`/`parent` 十六进制别名、`event` 别名、`get()`、`is_zero()`、`to_dict()`、`to_json()` |
| `AggResult` | `agg`、`field`、`group_by`、`group`、`events`、`samples`、`skipped`、`value`；`to_dict()`、`to_json()`、`to_csv_row()` |
| `Stats` | `capacity`、`emitted`、`dropped`、`written`、`write_errors`、`segments`、`ring_len`、`persist`、`rejected`、`closed`、`last_error` |
| `ExportStats` | `matched`、`written`、`skipped`、`bytes`、`errors`、`elapsed`；`to_dict()` |

`Reader.export` 的 `format` 支持 `jsonl`、`json-array`、`csv`，路径模式默认
原子写且拒绝覆盖；`gzip=True` 时输出标准 gzip 流。`elapsed` 单位为秒，其余
字段与 Go `ExportStats` 同名同义。

`agg_results_to_csv(results)` 生成与 CLI 相同列顺序的 CSV 文本。

### 3.4 段级索引与流式导出

| 符号 | 说明 |
| --- | --- |
| `SEGMENT_INDEX_VERSION` / `SEGMENT_INDEX_FILENAME` | 索引 schema 版本 `1` / 默认文件名 `.tracekit-index.json` |
| `SegmentInfo` | 单分段元数据：`path`、`size`、`mtime_ns`、`bytes`、`lines`、`bad_lines`、`min_ts`、`max_ts`、`schema`、`events`、`levels` |
| `SegmentIndex` | `version`、`generated`、`segments`；`load/save`、`allows(filter, path)`、`filter_files(filter, files)`、`check(f)` |
| `IndexCheck` / `IndexEntry` | `fresh`/`stale`/`missing`/`untracked` 与 `ok` 属性；`IndexEntry(path, status, reason)` |
| `build_segment_index(f=None, **kw)` / `build_index` | 构建索引（不写文件） |
| `load_segment_index(path)` / `load_index` | 加载索引；未知版本/坏 JSON 抛 `QueryError` |
| `default_segment_index_path(dir)` | 返回 `<dir>/.tracekit-index.json` |
| `Reader.build_index` / `Reader.load_index` | 绑定读端的构建/加载快捷方式 |
| `Reader.check_index` | 诊断缓存新鲜度，返回 `IndexCheck` |
| `ScanStats` | 单次扫描计数：`files`、`index_skipped`、`lines`、`bad_lines`、`skipped`、`matched`；`to_dict()` 输出 snake_case 字典 |
| `EventEncoder(stream, format="jsonl", columns=None)` | 流式编码器；`encode(event)`、`close()` |
| `ExportStats` | `matched`、`written`、`skipped`、`bytes`、`errors`、`elapsed`；`to_dict()` |
| `export(stream, f=None, **opts)` / `export(source, dest, **opts)` | 流式导出到任意文本/二进制流或路径；两种调用顺序都兼容 |
| `export_file(path, f=None, **opts)` | 原子写文件；默认拒绝覆盖 |
| `normalize_export_format` / `normalize_csv_columns` | 校验格式/CSV 列；非法值抛 `ExportError` |
| `event_csv_value(column, event)` | 渲染单个 CSV 单元格，与 Go 规则一致 |

```python
from tracekit_embed import Reader, default_segment_index_path

reader = Reader("./out")
index = reader.build_index()
index.save(default_segment_index_path("./out"))
loaded = reader.load_index(default_segment_index_path("./out"))

stats = reader.export_file(
    "/tmp/queue.jsonl.gz", event="queue.*", gzip=True,
    overwrite=True, index=loaded,
)
print(stats.written, stats.bytes, stats.skipped)
```

索引与导出语义、失效规则和跨语言互操作见
[Python SDK：段级索引缓存与流式批量导出](../python-sdk/cache-export.md)。

`ScanStats` 由 `query_with_stats` / `scan_with_stats`（模块级、`Reader` 与
`Tracer` 均有）返回，字段与 Go `tracekitx.ScanStats` 同名同义：`files` 为
索引筛选后实际扫描的分段数，`index_skipped` 为索引跳过的分段数，`lines` 为
完整非空物理行数，`bad_lines` 为畸形/超长行数，`skipped` 为 `skip_bad=True`
静默忽略的子集，`matched` 为命中事件数。`scan_with_stats` 返回的迭代器是惰性的，
`stats` 在消费过程中更新，提前停止时只反映已消费部分；严格模式下坏行/IO 错误
在消费时抛 `QueryError`。`query_with_stats` 一次读取完成后返回完整计数。

### 3.5 SQLite 历史桥

子模块 `tracekit_embed.bridge` 复用 Go `medivhc/tracekit/bridge` 的 SQLite
schema v1（`PRAGMA user_version=1`）与 `ingest_state` 偏移语义；仅依赖标准库
`sqlite3`。`Store` 打开时自动创建父目录和 schema，支持 `:memory:` 与 `file:`
URI，也是上下文管理器（`close()` 幂等）。

| 符号 | 说明 |
| --- | --- |
| `Store(path)` / `Store.open(path)` | 打开/创建数据库并确保 schema v1；更高 `user_version` 抛 `BridgeError` |
| `Store.path` / `Store.close()` | 数据库路径（原样）/ 幂等关闭 |
| `Store.sync(source, *, batch_size=512, seek_end=False)` | 单分段增量导入，返回 `SyncResult`；只消费完整换行行，坏行/空行/超长行推进 offset |
| `Store.sync_dir(directory, *, batch_size=512, seek_end=False)` | 按文件名顺序导入目录下 `*.ndjson`，返回 `List[SyncResult]` |
| `Store.rows(f=None, **kw)` | 流式产出 `Row(event, raw, source, line_no)`；过滤参数同 `QueryFilter`，忽略 `files/dir/index`，按 `(ts_ns, id)` 排序；精确事件/`levels` 下推 SQL 索引 |
| `Store.scan(f=None, **kw)` / `Store.query(f=None, **kw)` | 只产出 `Event` 的流 / 列表快捷方式 |
| `Store.rows_with_stats` / `Store.scan_with_stats` / `Store.query_with_stats` | 与 `rows`/`scan`/`query` 同参数，额外返回 `(..., ScanStats)`；桥的 `files`/`index_skipped`/`skipped` 为 0，`lines`/`bad_lines`/`matched` 统计 SQL 候选行 |
| `Store.sources()` | 每个已知源的 `SourceInfo(source, offset, size, line_no, updated_ns)` |
| `Store.stats()` | `BridgeStats(path, sources, events, bytes, from_ns, to_ns, levels, events_by_name)`，带 `to_dict()` |
| `SCHEMA_VERSION` / `DEFAULT_BATCH_SIZE` | `1` / `512` |
| `SyncResult` | `source`、`offset`、`bytes`、`lines`、`inserted`、`duplicates`、`skipped`、`oversized`、`truncated`；`to_dict()` |

```python
from tracekit_embed.bridge import Store

with Store("./trace.db") as store:
    result = store.sync_dir("./out")
    rows = list(store.rows(event="queue.*", kv="len>=64", limit=20))
    print(result, rows[0].source, rows[0].line_no, store.stats().to_dict())
```

ingest 规则、与 CLI 的互操作及限制见
[Python SDK：SQLite 历史桥](../python-sdk/bridge.md)；Go 侧 schema 与 CLI 见
[SQLite 历史桥设计与 Go API](../p5-bridge.md)。基准脚本
`bench_bridge.py`（含 `*_with_stats` 对照）与实测见该页 §7 与
[性能基准](../benchmarks.md) §32、§34。

## 4. 编解码与解析函数

| 函数 | 签名 | 说明 |
| --- | --- | --- |
| `encode_event` | `(span, level, event, fields) -> str` | 编码一行 NDJSON（含换行） |
| `decode_line` | `(line, *, source=None, line_no=None) -> Event` | 解码一行；坏行抛 `QueryError`，带可选 `source:line` 前缀 |
| `decode_events` | `(Iterable[str]) -> List[Dict]` | 批量解码 |
| `load_events` | `(directory) -> List[Dict]` | 读取目录下全部分段 |
| `parse_id` | `(Any) -> int` | 十进制/`0x` id |
| `parse_time` | `(Any, now=None) -> Optional[int]` | 时间转 Unix 纳秒 |
| `parse_duration` / `parse_go_duration` | `(Any) -> float` | 秒数 / Go duration 文本 |
| `parse_level` / `try_parse_level` | `(value, default=Level.TRACE)` | 级别解析；后者非法时返回 `None` |
| `match_event_name` / `match_event` / `match_kv` | 见签名 | 单事件/字段过滤 |
| `select_files` | `(QueryFilter) -> List[str]` | 选择、去重并排序分段 |
| `query_with_stats` | `(f=None, **kw) -> Tuple[List[Event], ScanStats]` | 一次性读取并返回同一趟扫描的计数 |
| `scan_with_stats` | `(f=None, **kw) -> Tuple[Iterator[Event], ScanStats]` | 流式读取 + 随消费更新的计数 |
| `export` | `(source, dest, **kw) -> ExportStats` | 顶层流式导出入口，参数同 `Reader.export` |
| `new` | `(service="service", directory="./out") -> Tracer` | 最小写入入口 |
| `rfc3339_ns` / `wire_id` | `(int) -> str` | 时间戳 / `0x` id 编码 |

## 5. 异常

| 异常 | 基类 | 场景 |
| --- | --- | --- |
| `TracekitError` | `Exception` | 公共基类，可用一个 `except` 兜底 |
| `ErrInvalidConfig` | `TracekitError`, `ValueError` | 配置校验失败 |
| `QueryError` | `TracekitError`, `ValueError` | 坏行、坏文件、查询参数错误 |
| `ExportError` | `TracekitError`, `RuntimeError` | 未知格式/CSV 列、空流、目标已存在、导出取消 |
| `BridgeError` | `TracekitError`, `RuntimeError` | SQLite 历史桥的打开/建目录/schema 版本、同步、查询或对已关闭 `Store` 的操作 |
| `ErrClosed` | `TracekitError`, `RuntimeError` | 关闭后 `flush`/写入 |

坏行错误带 `<path>:<line>` 与修复提示；完整错误表见
[跨语言线格式](../sdk-wire-contract.md)。

## 6. 最小示例

```python
from tracekit_embed import Config, Tracer, Reader, Str, Dur, Level

tracer = Tracer(Config(dir="./out", service="myapp"))
try:
    tracer.emit(Level.INFO, "queue.enqueue", Str("queue", "inbound"))
finally:
    tracer.close()

for ev in Reader("./out").scan(event="queue.*", kv=["len>=64"]):
    print(ev.ts_ns, ev.name, ev.kv)
```

## 7. 验证

stats/tail/agg/异常路径的跨端契约与 14 条用例见
[Python SDK 契约](../sdk-py-contract.md)。

```bash
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python
PYTHONPATH=sdk/python python3 -m unittest sdk/python/tests/test_bridge.py -v
go test . -run TestPythonBridgeInterop -count=1
PYTHONPATH=sdk/python python3 -m doctest sdk/python/tracekit_embed/_read.py
```

## 8. 读侧头部预筛选（T-57）

`scan`/`query`/`query_with_stats`/`scan_with_stats`/`export`/聚合以及
`Reader`/`Tracer` 的读侧入口在 `QueryFilter` 含头部条件（`since`/`until`、
`min_level`/`levels`、`trace`/`span`/`parent`、`event`）时，会先对规范 ASCII
NDJSON 行做保守头部预筛选：只有可证明头部不匹配且尾部整段通过规范 JSON 校验
时才跳过整行 `json.loads`；命中、仅 `kv` 过滤、非规范/畸形行与不确定输入均
回退 `decode_line`。结果事件、`limit`、`skip_bad`、`<path>:<line>` 诊断与
`ScanStats` 计数不变；`decode_line` 直接调用不变。契约见
[`sdk-py-contract.md`](../sdk-py-contract.md) §9，测试见
[`sdk/python/tests/test_prefilter.py`](../../sdk/python/tests/test_prefilter.py)，
基准见 [`benchmarks.md`](../benchmarks.md) §40。

## 9. 预筛选隔离基准（T-58 复核补记）

> 2026-12-20 追加；§1–§8 的编号与 API 说明不变。T-58 复核确认本节顶层入口
> 与 `_prefilter.py`/`_read.py`/`_export.py` 一致；新增
> [`sdk/python/bench/bench_prefilter.py`](../../sdk/python/bench/bench_prefilter.py)
> 隔离测量 `HeaderPrefilter.reject` 的 11 个规范拒绝/命中/回退场景（5 轮中位
> 0.12–3.26 µs/行），并用
> [`sdk/python/tests/test_bench_prefilter.py`](../../sdk/python/tests/test_bench_prefilter.py)
> 固定 `--quick --json` 输出和预期判定；实测与复现命令见
> [`benchmarks.md`](../benchmarks.md) §42。

## 10. 六格式流式导出（T-58）

§1/§3 中 `export`/`export_file`/`Reader.export` 的格式列表由本节扩展为
`jsonl`（默认）、`json-array`、`csv`、`text`、`table`、`logfmt`，并导出对应
常量 `EXPORT_JSONL`、`EXPORT_JSON_ARRAY`、`EXPORT_CSV`、`EXPORT_TEXT`、
`EXPORT_TABLE`、`EXPORT_LOGFMT`（`json`/`ndjson`/`array`/`json-arr` 别名保留）。

- `EventEncoder(stream, format="table")` 创建时立即写表头；空结果关闭后仅含
  表头。`text`/`logfmt` 空结果不写字节；`json-array` 空结果关闭为 `[]\n`。
- 路径模式 `export_file`/`Reader.export` 仍写临时文件后原子替换，支持
  `gzip=True`、`overwrite`、`limit`、`skip_bad`、`progress`/`on_progress` 与
  `cancel`；`columns` 仅影响 CSV。
- 渲染遵循 Go 核心：text 时间毫秒、table/logfmt id 为 `0x`、级别大写
  （text/table）或小写（logfmt）、kv 键排序、`BareOrQuoted` 与 Go
  `encoding/json` 转义、未保留词法的 float 使用 Go `FormatFloat('g',-1)`。
  未知格式抛 `QueryError`，文案含六项格式。
- 逐字节对照见 `sdk/python/tests/test_cli_contract.py`、
  `sdk/python/tests/test_export.py`、`sdk/python/tests/test_index_export.py`
  及 Go/Python parity 的 `text-all`/`table-warn`/`logfmt-http` 用例。

## 11. 写入端字段预算与截断（T-59）

> 2026-12-20 追加；§1–§10 的既有正文与用例编号不变。§1 常量表由本节增补
> `MAX_EVENT_NAME_BYTES`/`MAX_KV_BYTES`，§3.3 的 `Stats` 字段列表增补
> `truncated`，写入端在编码时执行与 Go ring 相同的字段预算截断。

| 符号/字段 | 值/默认 | 说明 |
| --- | --- | --- |
| `MAX_EVENT_NAME_BYTES` | `48` | 事件名 UTF-8 原始字节预算；`encode_event` 对超限事件名截断并追加 `trunc_name:true` |
| `MAX_KV_BYTES` | `256` | 紧凑 JSON `kv` 对象 body（含逗号、不含花括号）预算；超限时从第一个放不下的字段起整对丢弃并追加 `trunc_kv:true` |
| `Stats.truncated` | `0` | 发生 kv 截断（`trunc_kv`）的已接受事件数；口径同 Go `Stats.Truncated`，仅事件名截断不递增该计数 |

- `encode_event(span, level, event, fields) -> str` 签名与普通大小事件的输出
  字节不变；事件名和 kv 同时超限时标记紧跟 `kv`，顺序固定为 `trunc_kv`、
  `trunc_name`。UTF-8 多字节字符不会被切成非法半截 rune；Python 在 48 字节
  边界回退到最长合法前缀（ASCII 输入与 Go 字节切片逐字节一致）。
- `Stats.truncated` 与 `emitted`/`dropped`/`written`/`rejected` 一样是
  `Tracer.stats()` 快照，关闭后仍可读；默认内存/关闭后的空快照为 `0`。
  `event.truncated` 仍折叠 `trunc_kv`/`trunc_name`/legacy `trunc` 三种标记。
- 测试与契约见 [`test_truncation.py`](../../sdk/python/tests/test_truncation.py)、
  [`test_wire_alignment.py`](../../sdk/python/tests/test_wire_alignment.py) 与
  [跨语言线格式](../sdk-wire-contract.md) §10；Go/Python 线行与计数由
  [`TestPythonSDKTruncationParity`](../../python_truncation_test.go) 对照。

## 12. 六格式导出隔离基准（T-60 复核补记）

> 2026-12-20 追加；不改动 §10/§11 的导出与截断契约。T-60 复核确认 §10 的
> 六格式常量/入口/空结果/错误文案与 §11 的 48B/256B 预算及 `Stats.truncated`
> 口径与代码及测试一致。

- 新增 [`sdk/python/bench/bench_export.py`](../../sdk/python/bench/bench_export.py)
  隔离测量六种格式的单次 `EventEncoder.encode`（与 Go
  `BenchmarkEventEncoderFormats` 同 4 条确定性语料）；计时前做两次完整生命
  周期并校验逐字节确定性与格式不变量，输出到丢弃 sink，不计表头/`close()`/
  扫描/文件 I/O。
- `--quick --json` 的 stdout 单 JSON 文档、stderr 进度与六格式正值范围由
  [`sdk/python/tests/test_bench_export.py`](../../sdk/python/tests/test_bench_export.py)
  固定。

```bash
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_export.py \
  --iterations 10000 --runs 3
PYTHONPATH=sdk/python python3 -m unittest \
  sdk/python/tests/test_bench_export.py -q
```

- 实测与跨端对照见 [`docs/benchmarks.md`](../benchmarks.md) §45，
  契约覆盖见 [`docs/contract-matrix.md`](../contract-matrix.md) §10。

## 13. 桥聚合（T-63 追加）

> 2026-12-20 追加；§1–§12 的编号与正文不变。§3 的桥入口表由本节补充
> `aggregate`/`aggregate_groups`。

`tracekit_embed.bridge.Store` 在 T-63 增加两条聚合入口，模式与行形状同
`tracekit_embed.aggregate`/`aggregate_groups` 与 CLI `query --agg`：

| 符号 | 签名 | 说明 |
| --- | --- | --- |
| `Store.aggregate` | `(f=None, mode="count", field="dur", **kw) -> (AggResult, ScanStats)` | 不分组汇总；`count` 忽略 `field` |
| `Store.aggregate_groups` | `(f=None, mode="count", field="dur", group_by="event", top=0, **kw) -> (List[AggResult], ScanStats)` | 分组汇总；value 降序、组名升序 |
| `AGG_MODES` | `"count\|sum\|avg\|p50\|p90\|p95\|p99"` | 与 Go `bridge.AggModes` 同集合 |
| `normalize_aggregate_mode` / `normalize_aggregate_group_by` | `(str) -> str` | 规范化拼写；非法值抛 `BridgeError` |

过滤关键字与 `Store.rows` 相同（`event`、`level`、`since`/`until`、
`trace`/`span`/`parent`、`kv`、`limit`），所以同一批事件在桥与 NDJSON 两条
路径上的汇总行一致。分组键复用 §9 的 `_group_key`，与 `group_counts`、
`query --agg --group-by` 逐字节一致。

```python
with Store("./trace.db") as store:
    total, stats = store.aggregate(event="http.*", mode="sum", field="dur")
    rows, stats = store.aggregate_groups(mode="p95", field="dur",
                                         group_by="kv:queue", top=5)
```

细节与验收见 [Python SDK：SQLite 历史桥](../python-sdk/bridge.md) §10 与
[契约矩阵 §13](../contract-matrix.md)。

## 14. 桥保留与清理（T-64 追加）

> 2026-12-20 追加；§1–§13 的编号与正文不变。§3 的桥入口表与 §13 的聚合入口
> 由本节补充 `prune`。

`tracekit_embed.bridge.Store` 在 T-64 增加一条写入口，把 `docs/p5-bridge.md` §7
原先的手写 `DELETE` + `VACUUM` 收进 SDK：

| 符号 | 签名 | 说明 |
| --- | --- | --- |
| `Store.prune` | `(*, before_ns=None, before=None, sources=(), drop_empty_sources=False, vacuum=False, dry_run=False) -> PruneResult` | 删除 `ts_ns < before_ns` 的事件，可选按 source 限制、清空 source、VACUUM、dry-run |
| `PruneResult` | dataclass | `events_deleted`/`events_before`/`events_after`/`sources_deleted`/`sources_before`/`sources_after`/`vacuumed`/`dry_run`，`to_dict()` 同形 |

`before` 接受 `parse_time` 的所有形式（RFC3339、`2006-01-02`、Unix 秒/纳秒、
`datetime`、`10m` 这类相对时长），与 `before_ns` 互斥；两者都不给时必须给
`sources` 或 `drop_empty_sources`，否则抛 `BridgeError`。`before_ns` 的默认值是
`None`（未设置），所以显式 `before_ns=0` 表示“删除纪元之前的事件”（即 0 行），
不会被误读成“不设时间界”。未知或空白 source 同样抛 `BridgeError`，避免拼错
路径后“删了 0 行但以为成功”。

```python
with Store("./trace.db") as store:
    plan = store.prune(before="2026-11-20", dry_run=True)
    print(plan.events_deleted, plan.events_before)

    result = store.prune(before="2026-11-20", vacuum=True)
    print(result.to_dict()["events_deleted"], result.vacuumed)
```

`ingest_state` 默认保留，因此 `sync` 不会把已删事件重新灌回；只有
`drop_empty_sources=True` 才删除已经没有事件的 source 行。谓词、计数与
`ingest_state` 策略与 Go `bridge.Store.Prune`、CLI `tracekit bridge prune`
逐条一致，跨语言 parity 由 `TestPruneDryRunCountersAreSharedAcrossLanguages`
与 `TestPruneRealRunAgreesWithPython` 固定。

细节见 [Python SDK：SQLite 历史桥](../python-sdk/bridge.md) §11、
[SQLite 桥](../p5-bridge.md) §13 与 [契约矩阵 §14](../contract-matrix.md)。

## 15. T-61 复核补记：分组聚合读侧基准

> 2026-12-20 追加；不改动 §10/§11/§12/§13/§14 的导出、截断、桥聚合与保留清理契约。

- `aggregate_groups` 与 `Reader.aggregate_groups` 的分组维度、行序、`top`
  前缀、`samples`/`skipped` 口径及 `kv:KEY` 组键格式与 Go
  `Runtime.AggregateGroups` 一致，未变更。
- 新增 [`sdk/python/bench/bench_agg_groups.py`](../../sdk/python/bench/bench_agg_groups.py)
  测量 level/event 计数、level 的 `p95` 与 `kv:path` 高基数四种分组形状；
  自带 20k 确定性语料与独立 `oracle()`，计时前逐组比对并核对 `top` 前缀、
  事件守恒与 `scan()` 计数。
- `--quick --json` 契约由
  [`sdk/python/tests/test_bench_agg_groups.py`](../../sdk/python/tests/test_bench_agg_groups.py)
  固定，并包含「错误 oracle 必须非零退出」的负向用例。

```bash
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_agg_groups.py \
  --events 20000 --runs 3
PYTHONPATH=sdk/python python3 -m unittest \
  sdk/python/tests/test_bench_agg_groups.py -q
```

- 实测见 [`docs/benchmarks.md`](../benchmarks.md) §50，契约见
  [`docs/contract-matrix.md`](../contract-matrix.md) §15。

## 16. 桥保留组合计数修正（T-65 追加）

> 2026-12-21 追加；§1–§15 的编号与正文不变。§14 的 `prune` 条目由本节补充
> `drop_empty_sources` 与事件删除同 pass 时的计数语义。

`Store.prune` 在 T-65 修复了组合路径计数：`before_ns`/`before`/`sources` 与
`drop_empty_sources=True` 同一 pass 使用时，dry-run 通过
`_prune_where(..., alias="e")` 的同一事件谓词做 correlated `NOT EXISTS` 投影，
把本 pass 刚清空的 source 计入 `sources_deleted`/`sources_after`；真实执行在
`BEGIN IMMEDIATE` 事务里删事件后统计并删除空 `ingest_state` 行，再回填
`sources_after`。

| 契约 | 语义 | 守卫用例 |
| --- | --- | --- |
| `sources_deleted`/`sources_after` | 包含已有空 source 与本 pass 新清空的 source；真实执行后 `len(sources())` 等于 `sources_after` | `sdk/python/tests/test_bridge_prune.py` 3 例新增；`t65_prune_parity_test.go::TestT65PruneDropEmptyCombinedGoPythonParity` |
| dry-run | 计数与真实执行逐项一致，数据库事件与 `ingest_state` 不变 | `test_drop_empty_sources_dry_run_counts_newly_emptied_sources`、CLI `TestBridgePruneDryRunDropEmptySourcesCountsNewlyEmptied` |
| 显式纪元界 | `before_ns=0` + `drop_empty_sources=True` 只清原本就空的 source | `test_drop_empty_sources_dry_run_with_epoch_bound_keeps_sources` |
| 兼容性 | `PruneResult` 字段、`to_dict()` 键、`BridgeError` 文案、单写者事务与 `vacuum` 时机不变 | Python `test_bridge_prune.py` 全量、Go `TestPrune*` |

细节见 [Python SDK：SQLite 历史桥](../python-sdk/bridge.md) §12 与
[契约矩阵 §16](../contract-matrix.md)。

验证命令追加：

```bash
PYTHONPATH=sdk/python python3 -m unittest sdk/python/tests/test_bridge_prune.py -q
go test . -run 'TestPruneDryRunCountersAreSharedAcrossLanguages|TestT65PruneDropEmptyCombinedGoPythonParity' -count=1 -v
```

## 17. T-66 追加：追加章节索引与端到端示例

> 2026-12-21 追加；基线 `origin/main@a974949`。§1–§16 的 API 说明与契约不变，
> 本节只汇总本页追加章节，并给出写入 → 桥聚合 → 组合 dry-run 的复制入口。

| 章节 | 主题 | 关联 |
| --- | --- | --- |
| §8 | 读侧保守头部预筛选（T-57） | [sdk-py-contract §9](../sdk-py-contract.md)、[benchmarks §40](../benchmarks.md) |
| §9 | 预筛选隔离基准复核（T-58） | [benchmarks §42](../benchmarks.md) |
| §10 | 六格式流式导出（T-58） | [benchmarks §43](../benchmarks.md)、[核心包 §9](core.md) |
| §11 | 写入端字段预算与截断（T-59） | [sdk-wire-contract §10](../sdk-wire-contract.md)、[benchmarks §44](../benchmarks.md) |
| §12 | 六格式导出隔离基准复核（T-60） | [benchmarks §45](../benchmarks.md) |
| §13 | 桥聚合 `Store.aggregate`/`aggregate_groups`（T-63） | [benchmarks §48](../benchmarks.md)、[contract-matrix §13](../contract-matrix.md) |
| §14 | 桥保留与清理 `Store.prune`（T-64） | [benchmarks §49](../benchmarks.md)、[contract-matrix §14](../contract-matrix.md) |
| §15 | 分组聚合读侧基准复核（T-61） | [benchmarks §50](../benchmarks.md)、[contract-matrix §15](../contract-matrix.md) |
| §16 | 桥保留组合计数修正（T-65） | [benchmarks §51](../benchmarks.md)、[contract-matrix §16](../contract-matrix.md) |
| §17 | 本节索引与端到端示例（T-66） | [benchmarks §52](../benchmarks.md)、[ROADMAP §16](../ROADMAP.md) |

端到端示例：写两个 `http.request` 事件并落盘，增量 sync 到 SQLite 后按事件
求 `p95`，再用 `before_ns=0` + `drop_empty_sources=True` 做只读 dry-run
（显式纪元界不会误删仍有事件的 source）：

```python
from tracekit_embed import Config, Tracer, Str, Dur, Level
from tracekit_embed.bridge import Store

tracer = Tracer(Config(dir="./out", service="demo"))
try:
    tracer.emit(Level.INFO, "http.request",
                Str("path", "/a"), Dur("dur", 0.012))
    tracer.emit(Level.WARN, "http.request",
                Str("path", "/b"), Dur("dur", 0.090))
finally:
    tracer.close()

with Store("./trace.db") as store:
    store.sync_dir("./out")
    rows, stats = store.aggregate_groups(
        event="http.*", mode="p95", field="dur", group_by="event", top=5)
    print([(row.group, row.value) for row in rows], stats.matched)

    plan = store.prune(before_ns=0, drop_empty_sources=True, dry_run=True)
    print(plan.to_dict())
    # dry_run=True 不修改数据库；去掉 dry_run 才真正执行并回填计数。
```

固定语料与命令行对照见 [CLI §14](cli.md)、[Python 桥 §12](../python-sdk/bridge.md)
与 `sdk/python/examples/bridge_demo.py`。

验证命令追加：

```bash
PYTHONPATH=sdk/python python3 -m unittest \
  sdk/python/tests/test_bridge_prune.py sdk/python/tests/test_bridge_aggregate.py \
  sdk/python/tests/test_py_contract.py -q
go test . -run 'TestDocsAPIReferenceSurfaces|TestDocsLinkIntegrity' -count=1 -v
```

## 18. T-72-par-sdk 追加：导出格式名归一

> 2026-12-21 追加；§1–§17 的编号、API 表与异常类型不变。§7/§11 中
> `Reader.export` 与新式 `export`/`export_file` 的格式名归一规则由本节
> 统一说明。

- `_read._normalize_export_format`（旧式源优先 `export(source, dest)` 与
  `Reader.export`/`Reader.export_file` 的底层路径）现在与
  `_export.normalize_export_format`、`EventEncoder` 和 CLI 一致：先
  `strip()` 再 `lower()`，接受 `json`/`ndjson`、`array`/`json-arr` 别名；
  `" CSV "`、`" Json-Arr "`、`"\tText\n"` 等写法在全部 Python 导出入口
  产生与规范名逐字节相同的结果。
- 异常类型保持向后兼容：旧式 `Reader.export`/源优先 `export` 的未知格式
  仍抛 `QueryError`，新式流优先 `export`/`EventEncoder`/`export_file` 仍抛
  `ExportError`；两者文案均含 `unknown export format` 并保留原始输入
  回显（受诊断值预算约束）。
- 不改变 NDJSON 输出、六格式字节、CSV 列默认值、gzip/原子写或
  `ExportStats`；回归用例新增
  [`sdk/python/tests/test_t71_format_normalization.py`](../../sdk/python/tests/test_t71_format_normalization.py)，
  跨端契约见 [`docs/contract-matrix.md`](../contract-matrix.md) §22。

验证命令追加：

```bash
PYTHONPATH=sdk/python python3 -m unittest \
  sdk/python/tests/test_t71_format_normalization.py \
  sdk/python/tests/test_export.py -v
```

## 19. T-72-par-sdk 追加：`kv:KEY` 分组键与桥 kv 序列化

> 2026-12-21 追加；§1–§18 的编号、API 表与输出格式不变。本节补充 §9/§10
> 的 `kv:KEY` 组键与 `Store` 持久化 `kv` 列口径。

- `Reader.aggregate_groups`、模块 `aggregate_groups` 与
  `Store.aggregate_groups` 的 `kv:KEY` 组键统一复用
  `_display.format_kv_value`（`_read._format_kv_value` 委托），与 Go
  `internal/agg.FormatValue` 和 CLI 一致：
  - 保留 JSON 原始数字词法：`1e6`、`1e-7`、`0.000001`、`1000000.0`、`1e21`
    分别成组，不再合并成 `1000000` 或展开指数。
  - 浮点按 Go `strconv.FormatFloat(v, 'g', -1, 64)`；字符串仅在歧义时加引号；
    对象/数组按键排序并做 Go `encoding/json` 风格 HTML 转义；缺键仍为
    `(missing)`，bool/null/普通整数/字符串不变。
- `bridge.Store` 写入 SQLite `kv` 列改用 `_compact_json(event.kv)`（键排序、
  HTML 转义、raw token 原样），`Store.group_counts("kv:KEY")` 读取时用
  `_RawInt`/`_RawFloat` 解码，因此 Python 建库与 Go `bridge` 建库可双向互读，
  组键与 `query --agg`/`stats --by` 一致。
- 不改变 `Event` 公开字段、导出六格式字节、SQLite schema v1 或异常类型。
  回归用例见 `sdk/python/tests/test_agg_hardening.py`、
  `sdk/python/tests/test_bridge_aggregate.py` 与
  `t71_consistency_test.go::TestT71KVGroupKeysMatchPythonAndCLI`；跨端契约见
  [`docs/contract-matrix.md`](../contract-matrix.md) §23。

验证命令追加：

```bash
PYTHONPATH=sdk/python python3 -m unittest \
  sdk/python/tests/test_agg_hardening.py \
  sdk/python/tests/test_bridge_aggregate.py -v
go test . -run 'TestT71KVGroupKeysMatchPythonAndCLI' -count=1 -v
```
