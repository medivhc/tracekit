# Python SDK：段级索引缓存与流式批量导出

> 适用版本：v0.5.0 起（索引格式 `version: 1`，NDJSON 线格式仍为 `v:1`）
> 对应 Go 能力：[SDK 段级索引缓存与流式批量导出](../sdk-cache-export.md)
> 关联：[Python SDK 使用指南](../sdk/python.md) ·
> [Python 读侧契约](../sdk-py-contract.md) ·
> [SQLite 历史桥](bridge.md)

Python `tracekit_embed` 的读侧现在与 Go `tracekitx` 对齐，提供同名的两组能力：

1. **段级索引缓存**：`Reader.build_index` / `SegmentIndex.save` /
   `Reader.load_index`，索引文件与 `tracekit index` 共用
   `.tracekit-index.json`（`version: 1`）。
2. **流式批量导出**：`Reader.export` / `Reader.export_file` 或模块级
   `export` / `export_file`，直接写 `jsonl`、`json-array`、`csv`，支持 gzip、
   CSV 列选择、limit、进度回调、取消与原子写。

索引是**纯优化**：缺失、过期或损坏的条目自动回退全量扫描，删除索引不会改变
查询结果。导出不会先把结果集收集到内存。

## 1. 构建、保存与复用索引

```python
from tracekit_embed import Reader, default_segment_index_path

reader = Reader("./out")

# 只读取分段并统计元数据；不会写文件。
index = reader.build_index()
path = default_segment_index_path("./out")   # ./out/.tracekit-index.json
index.save(path)                             # 临时文件 + os.replace，原子写

# 也可以加载 CLI 或 Go SDK 写出的同一份索引。
loaded = reader.load_index(path)

print(len(loaded.segments), loaded.version)  # 分段数, 1
for key, info in loaded.segments.items():
    print(key, info.lines, info.bad_lines, info.min_ts, info.max_ts)
```

把索引附加到过滤器后，`scan`、`query`、`aggregate`、`aggregate_groups` 和
`export` 都会走同一条扫描路径：

```python
# Reader 便捷参数
events = reader.query(event="queue.*", min_level="warn", index=loaded)

# 或者显式构造 QueryFilter
from tracekit_embed import QueryFilter, scan

for event in scan(QueryFilter(
    dir="./out",
    event="http.*",
    levels=["warn", "error"],
    index=loaded,
)):
    print(event.ts_ns, event.name, event.kv)
```

`build_index` 与 Go `BuildIndex` 一样，对过滤器中选中的**所有分段**建索引；
`event`/级别/时间条件影响后续查询，而不是索引包含哪些文件。

## 2. 索引何时跳过文件

| 条件 | 行为 |
| --- | --- |
| 条目不存在 | 扫描该文件（回退） |
| `size` 或 `mtime_ns` 变化 | 视为过期，扫描该文件 |
| `lines == 0` | 没有可匹配事件，整段跳过 |
| `since > max_ts` | 整段跳过 |
| `until < min_ts` | 整段跳过 |
| `event` 精确名或 glob 在 `events` 中无匹配 | 整段跳过 |
| `min_level` / `levels` 与 `levels` 无交集 | 整段跳过 |
| 含坏行且未开启 `skip_bad` | **不跳过**，保证错误行为与无索引一致 |

任何无法确认的情况都回退到扫描。追加写、轮转和截断都会改变大小/时间，因此
索引不会隐藏新事件。索引文件的默认名刻意不以 `.ndjson` 结尾，分段发现逻辑
不会把它当成业务数据。CLI `tracekit query --index` 与 `tracekit stats --index`
复用同一份缓存和跳过规则（`stats` 的 `segments`/`bytes` 仍统计全部已发现分段）。

```python
# 删除缓存后结果不变；索引只是加速。
import os
os.remove(default_segment_index_path("./out"))
assert [e.to_dict() for e in reader.query(event="queue.*")] == \
       [e.to_dict() for e in reader.query(event="queue.*", index=loaded)]
```

同一次扫描的计数用 `query_with_stats`/`scan_with_stats`（模块级、`Reader` 与
`Tracer` 均有），返回 `(事件, ScanStats)`：`files` 为索引筛选后实际扫描的
分段数，`index_skipped` 为索引跳过数（两者之和等于发现的分段数），其余
`lines`/`bad_lines`/`skipped`/`matched` 与 Go `tracekitx.ScanStats` 同名同义；
`ScanStats.to_dict()` 输出 snake_case 字典。

## 3. 流式导出到内存流或文件

```python
import io

from tracekit_embed import Reader

reader = Reader("./out")
index = reader.load_index("./out/.tracekit-index.json")

# 写任意文本/二进制流；不收集整个结果集。
buf = io.StringIO()
stats = reader.export(
    buf,
    event="queue.*",
    format="jsonl",          # jsonl（默认）/ json-array / csv
    index=index,
)
print(stats.matched, stats.written, stats.bytes, stats.elapsed)

# 写文件：默认拒绝覆盖，成功后才原子替换目标路径。
stats = reader.export_file(
    "/tmp/queue-warn.jsonl",
    event="queue.*",
    min_level="warn",
    index=index,
)
```

模块级函数适合已有 `QueryFilter` 的场景：

```python
from tracekit_embed import QueryFilter, export, export_file

query_filter = QueryFilter(dir="./out", event="http.*", index=index)
with open("/tmp/http.jsonl", "wb") as fh:
    stats = export(fh, query_filter, format="jsonl")

stats = export_file(
    "/tmp/http.csv",
    query_filter,
    format="csv",
    columns=["ts", "level", "event", "kv"],
    overwrite=True,
)
```

`columns` 只能从固定 CSV 表头
`ts,ts_ns,level,event,trace,span,parent,kv` 中选择；未知或重复列会抛
`ExportError`。`kv` 列是紧凑 JSON，因此任意字段都能保留。

### 3.1 选项

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `format` | `jsonl` | `jsonl` / `json-array` / `csv`，也接受 `json`/`ndjson`/`array` 别名 |
| `gzip` | `False` | 包裹 gzip 流；`export_file` 不会自动改扩展名 |
| `columns` | 固定 8 列 | CSV 自定义列；未知或重复列报错 |
| `limit` | 过滤器值 | 正数时覆盖过滤器 `limit` |
| `overwrite` | `False` | 仅 `export_file`：允许覆盖已存在路径 |
| `on_progress` | 无 | 每写出一个事件回调一次，传入当前 `ExportStats` |
| `cancel` | 无 | 可调用对象、`threading.Event` 或带 `is_set()` 的对象 |
| `index` | 无 | 通过过滤器关键字附加 `SegmentIndex` |

`ExportStats` 字段：`matched`、`written`、`skipped`、`bytes`、`errors`、
`elapsed`。`skipped` 与 `skip_bad=True` 下忽略的坏行数一致；`bytes` 是写到
目标的字节数（gzip 时为压缩后字节）；`elapsed` 是墙钟秒数。
`ExportStats.to_dict()` 可直接序列化为 JSON。

### 3.2 gzip、进度与取消

```python
from threading import Event

cancel = Event()


def progress(stats):
    if stats.written >= 10_000:
        cancel.set()


with open("/tmp/queue.jsonl.gz", "wb") as fh:
    stats = reader.export(
        fh,
        event="queue.*",
        gzip=True,
        on_progress=progress,
        cancel=cancel,
        index=index,
    )
```

取消在事件之间检查；已经写出的内容保留，`export_file` 会删除临时文件且不会
创建最终目标。

### 3.3 坏行与 `skip_bad`

```python
# 默认遇到损坏行抛 QueryError，并带上文件与行号。
try:
    reader.export(buf, event="queue.*")
except QueryError as exc:
    print("bad segment:", exc)

# 需要尽量导出时跳过坏行，并在 stats.skipped 中计数。
stats = reader.export(buf, event="queue.*", skip_bad=True)
print("skipped", stats.skipped)
```

## 4. 与 Go SDK / CLI 互操作

Python 读 SDK 写出的索引与 Go/CLI 完全互通：

```bash
# Python 建索引
PYTHONPATH=sdk/python python3 sdk/python/examples/cache_export.py

# Go CLI 直接复用同一份缓存
go run ./cmd/tracekit query --dir ./out --index auto --event 'queue.*'

# Go SDK 也可以 LoadSegmentIndex 后附加到 QueryFilter.Index
```

导出格式的字段集合、CSV 表头、时间/ID 渲染与 Go 保持一致。Go 与 CLI 之间
的 `jsonl` 输出是逐字节一致的；Python 导出按 Go `Event.MarshalJSON` 的规则
渲染（空 `kv` 省略、截断写 `trunc`、时间用 RFC3339Nano、map 键排序），因此
在相同过滤条件下可直接与 Go/CLI 输出对照。Python 自身的 `Event.to_json()`
仍保留读端的 canonical 线格式（空 `kv` 为 `{}`、截断为 `trunc_kv`），两种
形状都能被 Go/Python 读取端解码。

## 5. 可运行示例

仓库内示例自己写入确定性事件、构建索引并导出三种格式：

```bash
PYTHONPATH=sdk/python python3 sdk/python/examples/cache_export.py
```

预期输出（路径随临时目录变化）：

```text
indexed=1 path=/tmp/.../.tracekit-index.json
plain=2 indexed=2
jsonl written=2 bytes=... path=/tmp/.../queue.jsonl
csv written=2 bytes=... path=/tmp/.../events.csv
gzip written=2 bytes=... path=/tmp/.../queue.jsonl.gz
```

保留数据到指定目录：

```bash
PYTHONPATH=sdk/python python3 sdk/python/examples/cache_export.py \
  --dir /tmp/tracekit-cache-demo --out /tmp/tracekit-exports
```

完整脚本：[`sdk/python/examples/cache_export.py`](../../sdk/python/examples/cache_export.py)。

## 6. 验证

```bash
python3 -m unittest discover -s sdk/python/tests -t sdk/python
go test -count=1 ./...
./scripts/verify-docs.sh
```

回归覆盖：索引与无索引查询/聚合/导出结果一致、过期条目回退、坏行与
`skip_bad`、空分段跳过、索引版本校验、Python 与 Go 双向加载索引、三种导出
格式、gzip、limit、进度/取消、原子写与覆盖保护。

## 7. T-58 追加：展示格式流式导出

§3 中 `format` 的 `jsonl`/`json-array`/`csv` 列表由本节扩展为六种：
`jsonl`（默认）、`json-array`、`csv`、`text`、`table`、`logfmt`。对应模块
常量已从 `tracekit_embed` 导出：`EXPORT_JSONL`、`EXPORT_JSON_ARRAY`、
`EXPORT_CSV`、`EXPORT_TEXT`、`EXPORT_TABLE`、`EXPORT_LOGFMT`；别名
`json`/`ndjson`/`array`/`json-arr` 保留。`export`、`export_file`、
`Reader.export`/`export_file` 与 `EventEncoder` 均接受这些格式。

```python
import io
from tracekit_embed import Reader, EXPORT_LOGFMT, EXPORT_TABLE, EXPORT_TEXT

reader = Reader("./out")
buf = io.StringIO()
reader.export(buf, format=EXPORT_TABLE, event="queue.*")   # 先写表头，再逐行
reader.export(buf, format=EXPORT_TEXT, min_level="warn")   # 文本块
reader.export(buf, format=EXPORT_LOGFMT, limit=5)          # logfmt 单行
```

- `table` 在创建编码器时写表头，空结果也只输出表头；`text`/`logfmt` 空结果
  无输出。`gzip=True`、路径原子写、覆盖保护、`limit`、`skip_bad`、进度/取消
  与 `ExportStats` 计数对六种格式一致；`columns` 仅用于 CSV。
- 输出与 `tracekit query --format` 逐字节一致：text 毫秒时间戳、table 固定
  列宽与 `0x` id、logfmt RFC3339Nano 与小写级别；kv 键按 Unicode 码点（等
  价 UTF-8 字节序）排序，字符串按 `BareOrQuoted`，嵌套值/浮点按 Go
  `encoding/json` 与 `FormatFloat('g',-1)` 规则。未知格式抛 `QueryError`，
  提示六项格式。
- 覆盖测试：`sdk/python/tests/test_export.py`（含空表头与 Go 风格引号/float）、
  `test_index_export.py`、`test_cli_contract.py`（真实 CLI 逐字节）以及
  `sdk/go/tracekitx/parity_test.go`（Python/Go 跨语言逐字节）。
