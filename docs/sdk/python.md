# Python SDK `tracekit_embed` 使用指南

> 适用版本：**tracekit v0.5.0**（`tracekit_embed.VERSION` 与 `sdk/VERSION` 一致）。
> 包：`tracekit_embed`，Python 3.8+，零第三方依赖。
> 关联：[SDK 使用指南](README.md)、[Python API 参考](../api-reference/python.md)、
> [Python 读侧契约](../sdk-py-contract.md)、[可运行示例](examples/README.md)。

`tracekit_embed` 同时提供写入端 `Tracer` 和读取端 `Reader`：写入端生成与 Go
完全一致的 NDJSON，读取端直接解析同一批分段，不需要 Go 二进制或子进程。

## 1. 安装

### 1.1 从仓库直接使用

```bash
PYTHONPATH=/path/to/tracekit/sdk/python python3 your_service.py
```

```python
import tracekit_embed
print(tracekit_embed.VERSION)  # 0.5.0
```

### 1.2 可编辑安装

```bash
python3 -m pip install -e /path/to/tracekit/sdk/python
```

### 1.3 固定发布 tag

```bash
python3 -m pip install \
  "git+https://github.com/medivhc/tracekit@v0.5.0#subdirectory=sdk/python"
```

要求 Python 3.8+，只用标准库。验证：

```bash
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python
```

## 2. 初始化

初始化只做一次，放在进程/服务入口；`Tracer` 的 `emit` 可从多线程调用，但不要
每次请求新建 tracer。

### 2.1 显式配置

```python
from tracekit_embed import Config, Level, Tracer

tracer = Tracer(Config(
    dir="./out",
    service="myapp",
    capacity=65536,
    segment_bytes=8 << 20,
    flush_interval=0.1,   # 秒；from_env 也接受 "100ms"
    min_level=Level.INFO,
))
try:
    tracer.info("lifecycle.start", version="1.0.0")
finally:
    tracer.close()
```

`Config()` 的零值目录是 `""`，即**仅内存**；要落盘必须设置 `dir`。

| 字段 | 含义 | 默认 |
| --- | --- | --- |
| `dir` | NDJSON 分段目录；`""`/`"-"` 仅内存 | `""` |
| `capacity` | ring 容量（事件数） | `65536` |
| `segment_bytes` | 单段滚动阈值 | `8 MiB` |
| `flush_interval` | 后台刷盘间隔（秒；`from_env` 也接受 `100ms`） | `0.1` |
| `min_level` | 低于该级别的事件被过滤 | `Level.TRACE` |
| `service` | 根 span 名称 | `service` |
| `disabled` | `True` 时所有方法安全 no-op | `False` |

### 2.2 环境变量

```python
from tracekit_embed import Config, Tracer

cfg = Config.from_env("MYAPP", service="myapp")
tracer = Tracer(cfg)
try:
    tracer.info("lifecycle.start")
finally:
    tracer.close()
```

`from_env` 读取 `<PREFIX>_TRACE*`，未设置目录时默认 `./out`，未设置级别时默认
`info`。完整变量表见 [SDK 使用指南](README.md#配置变量)。

```python
# 命令行参数覆盖环境变量
cfg = Config.from_env("MYAPP", service="myapp", dir="/var/log/myapp")
```

非法级别、负数容量/分段/间隔会抛 `ErrInvalidConfig`（同时是 `ValueError` 与
`TracekitError`），错误消息带变量名和实际值。

## 3. 关键事件埋点

### 3.1 进程根事件

```python
tracer.info("lifecycle.start", version="1.0.0")
tracer.warn("config.deprecated", key="old_timeout")
tracer.error("queue.unavailable", queue="outbound")
```

`info/warn/error` 等快捷方法挂在当前上下文 span（没有则进程根 span）上。没有
请求上下文的后台探针可以直接用这些方法。

### 3.2 每个请求/任务一个 span

```python
from tracekit_embed import Dur, Int, Level, Str

with tracer.span("job.handle") as span:
    tracer.emit_span(span, Level.INFO, "job.start", Str("id", job_id))
    tracer.emit_span(span, Level.INFO, "job.end",
                     Dur("dur", 0.012), Int("items", 3))
```

`with tracer.span(...)` 用 `contextvars` 传播当前 span，`tracer.emit(...)` 会
自动落到当前 span。跨线程/后台任务没有上下文时，用显式父子关系：

```python
worker = tracer.child(tracer.root, "worker")
tracer.emit_span(worker, Level.INFO, "queue.dequeue",
                 Str("queue", "inbound"), Int("len", 64))
tracer.end(worker)
```

- HTTP 入口创建一个 span，把 `span`/上下文传给所有子调用。
- 不要每层重新创建根 span，否则一次请求会碎成多条 trace。
- `span=None` 不能直接传给 `emit_span`；没有显式 span 时用当前上下文
  `tracer.emit(...)`，或使用零值 `Span`（会回落到进程根 span）。禁用/关闭后
  是安全 no-op。

### 3.3 字段类型

| 构造器 | 线上类型 | 示例 |
| --- | --- | --- |
| `Str` | string | `Str("queue", "inbound")` |
| `Int` | number（整数） | `Int("status", 200)` |
| `Uint` | number（无符号） | `Uint("bytes", n)` |
| `Bool` | bool | `Bool("ok", True)` |
| `Float` | number | `Float("ratio", 0.95)` |
| `Dur` | number（整数纳秒） | `Dur("dur", 0.012)` 或 `Dur("dur", timedelta(...))` |

位置参数必须是 `Field`；关键字参数会自动转成字符串/整数/浮点/布尔，但**耗时
请显式用 `Dur`**，否则会被当成普通浮点数，`--agg` 无法按纳秒聚合。

```python
tracer.info("queue.enqueue", Str("queue", "inbound"), Int("len", 64))
tracer.info("queue.retry", attempt=2, ok=True)  # kwargs 自动类型
```

事件名用点分、低基数；耗时字段统一叫 `dur`；不要把用户 ID、错误正文或请求体
拼进事件名。错误正文放 `error`，`reason` 等字段用固定枚举。

### 3.4 错误事件

```python
try:
    call_upstream()
except TimeoutError as err:
    tracer.emit_error("ext.call.error", err,
                      Str("target", "upstream"), Dur("dur", 0.005))
```

三个入口共享同一套规则：自动写 `error` 级别，追加经过 160 UTF-8 字节截断的
`error` 字段；发生截断时再加 `trunc_error=True`；`None` 仍写事件但不追加字段；
显式传了 `error` 字段则不重复。

```python
tracer.emit_error("tool.call.error", err, Str("tool", "planner"))       # 当前 span
tracer.emit_error_span(span, "tool.call.error", err)                    # 指定 span
tracer.emit_error_root("process.error", err)                           # 进程根 span
```

## 4. 导出与查询

### 4.1 Python 读取端

```python
from tracekit_embed import Reader

reader = Reader("./out")

# 流式扫描；limit 在跨文件时也生效
for ev in reader.scan(event="demo.*", kv=["len>=64"], min_level="warn"):
    print(ev.ts_ns, ev.level.wire, ev.name, ev.kv)

# 精确级别集合（只取 warn/error）
for ev in reader.scan(levels="warn,error"):
    print(ev.name)

# 计数、单次聚合、分组聚合
print(reader.count(event="demo.*"))
print(reader.aggregate(mode="p95", field="dur", event="demo.*").to_dict())
for row in reader.aggregate_groups(mode="count", group_by="event", top=5):
    print(row.group, row.value)
```

`Reader.query/events/__call__` 返回列表，`scan`/迭代返回流；读取在 `close()`
之后仍可用。坏行默认抛 `QueryError`，需要尽量读完时传 `skip_bad=True`。

目录拼错时默认仍返回空结果；启动/测试里建议显式开启快速失败：

```python
reader = Reader("./out", require_dir=True)  # 缺失目录抛 QueryError
reader.query()                              # 空目录仍返回 []
```

自行按行解码时，把文件与行号传给 `decode_line` 就能得到与 `Reader` 相同的
`<path>:<line>` 前缀：

```python
from tracekit_embed import decode_line

decode_line(raw, source="tracekit-1.ndjson", line_no=7)
```

### 4.2 CSV 与 JSON 导出

```python
from tracekit_embed import Reader, agg_results_to_csv

reader = Reader("./out")
p95 = reader.aggregate(mode="p95", field="dur", event="demo.*")
print(p95.to_json())                    # 单个 JSON 对象
print(agg_results_to_csv([p95]))        # 与 CLI --format csv 相同表头

rows = reader.aggregate_groups(mode="count", group_by="level")
print(agg_results_to_csv(rows))
```

CSV 列顺序固定为
`agg,field,group_by,group,value,events,samples,skipped`。逐条事件需要 JSON 时用
`Event.to_json()` 或 `Event.to_dict()`。

需要复用段级索引或流式导出逐条事件时，用 `Reader.build_index()`/
`Reader.load_index()` 与 `Reader.export()`/`Reader.export_file()`；索引文件与
Go/CLI 共用 `.tracekit-index.json`，导出支持 `jsonl`/`json-array`/`csv`、gzip、
取消和原子写。完整示例见
[Python SDK：段级索引缓存与流式批量导出](../python-sdk/cache-export.md)。

需要跨天保留与即席 SQLite 查询时，用标准库驱动的
`tracekit_embed.bridge.Store` 把分段增量、幂等地同步到与 Go `bridge.Store`
共用的 SQLite schema v1，再调用与 `Reader` 同语义的 `query`/`scan`/`rows`：

```python
from tracekit_embed.bridge import Store

with Store("./trace.db") as store:
    store.sync_dir("./out")
    warn = store.query(event="demo.*", min_level="warn", limit=20)
    info = store.stats()
    print(len(warn), info.events, info.sources)
```

完整的 ingest 规则、与 Go/CLI 双向互操作和限制见
[Python SDK：SQLite 历史桥](../python-sdk/bridge.md)。

### 4.3 CLI 导出

Python 写出的分段与 Go 完全一致，可以直接用 CLI：

```bash
# 逐条查看 / JSON 数组 / CSV
go run ./cmd/tracekit query --dir ./out --event 'demo.*' --format text
go run ./cmd/tracekit query --dir ./out --event 'demo.*' \
  --format json-array > demo.json
go run ./cmd/tracekit query --dir ./out --event 'demo.*' \
  --format csv > demo.csv

# 分组聚合耗时
go run ./cmd/tracekit query --dir ./out --event 'demo.*' \
  --agg p95 --agg-field dur --group-by event --format csv

# 运行状态
go run ./cmd/tracekit stats --dir ./out --json
```

## 5. 可运行示例

[`docs/sdk/examples/python_quickstart.py`](examples/python_quickstart.py) 写入与
Go 示例相同的 4 条 `demo.*` 业务事件，关闭后用 `Reader` 聚合并打印 CSV：

```bash
PYTHONPATH=sdk/python \
  python3 docs/sdk/examples/python_quickstart.py --dir /tmp/tracekit-py-demo
```

预期输出（时间戳和 id 除外）：

```text
dir=/tmp/tracekit-py-demo events=9 demo_events=4
p95 events=4 samples=2 skipped=2 value=12000000
agg,field,group_by,group,value,events,samples,skipped
p95,dur,,,12000000,4,2,2
```

`events=9` 包含 `trace.start`/`trace.stop`、进程根 span 与请求 span 的
`span.start`、请求 span 的 `span.end`，以及 4 条业务事件。随后可用上文 CLI
命令读取同一目录。

## 6. 常见问题

| 症状 | 原因 | 处理 |
| --- | --- | --- |
| `ModuleNotFoundError: tracekit_embed` | 没有设置包路径 | `PYTHONPATH=sdk/python` 或 `pip install -e sdk/python` |
| 没有生成文件 | 用了 `Config()` 零值目录，或 `TRACE=off` | 显式 `Config(dir="./out")`；`from_env` 默认才是 `./out` |
| 一次请求出现多条 trace | 每层重新开 span/起线程后没有传 span | 入口一个 `with tracer.span(...)`，把 span 传下去 |
| 子事件没有 span/trace 关联 | 在线程里丢了上下文 | 用 `tracer.emit_span(span, ...)` 或 `tracer.child(...)` |
| `--agg` 的 `samples=0` | `dur` 用了普通 float/字符串 | 用 `Dur("dur", seconds)`，CLI 查询 `--agg-field dur` |
| `dur` 显示为整数而不是小数秒 | 线上单位是纳秒 | 读写都用 `Dur`/`ev.kv["dur"]` 后再换算展示 |
| 关闭后 `flush()` 抛 `ErrClosed` | 在 `close()` 之后调用 | 把 `flush()` 放在 `close()` 前；`query/stats` 关闭后仍可读 |
| 坏行导致整个查询失败 | 段正在写入或有坏数据 | `Reader(...).query(skip_bad=True)`；错误文本含 `<path>:<line>` |
| 目录拼错却返回空结果 | 默认把缺失目录当作“暂无分段” | `Reader(..., require_dir=True)` 或 `QueryFilter(require_dir=True)` |
| ring 满导致旧事件缺失 | 写入速度超过落盘/容量 | 看 `stats().dropped`；诊断期调大 `capacity` |
| 事件被拒绝 | `close()` 已开始 | 属预期：`stats().rejected` 递增，修正生命周期 |

## 7. 验证与延伸阅读

```bash
PYTHONPATH=sdk/python python3 -m unittest \
  sdk/python/tests/test_py_contract.py -v
PYTHONPATH=sdk/python python3 -m unittest discover \
  -s sdk/python/tests -t sdk/python
```

- [SDK 使用指南](README.md)
- [Python API 参考](../api-reference/python.md)
- [Python 读侧契约](../sdk-py-contract.md)
- [Python SDK：SQLite 历史桥](../python-sdk/bridge.md)
- [Python SDK README](../../sdk/python/README.md)
- [跨语言线格式](../sdk-wire-contract.md)
- [SDK 接入 5 步](../sdk-quickstart.md)

## T-58 追加：六格式导出

`Reader.export`/`export_file` 与模块级 `export`/`export_file` 现支持
`jsonl`（默认）、`json-array`、`csv`、`text`、`table`、`logfmt`，并导出
`EXPORT_TEXT`/`EXPORT_TABLE`/`EXPORT_LOGFMT` 常量；`gzip`、原子写、覆盖
保护、`limit`、`skip_bad`、进度/取消与 `ExportStats` 语义不变，输出与
`tracekit query --format` 及 Go SDK 逐字节一致（含空结果 table 表头）。
详见 [Python 缓存与导出](../python-sdk/cache-export.md) §7 与
[Python API 参考](../api-reference/python.md) §10。

## 8. T-59 追加：写入端字段预算截断

`encode_event`/`Tracer` 现与 Go ring 一样在运行时执行字段预算：事件名按
UTF-8 原始字节最多 48，超限截断并置 `trunc_name:true`；紧凑 `kv` body 按
字段顺序最多 256 字节，第一个放不下的字段整对回滚、后续字段全丢弃并置
`trunc_kv:true`（双标记顺序 `trunc_kv`、`trunc_name`）。Python 对多字节
字符回退到合法 UTF-8 前缀，不产生半截 rune；ASCII 输入与 Go 逐字节一致。
`Tracer.stats()` 增补 `truncated`，与 Go `Stats.Truncated` 一样只统计 kv 截断
事件（仅事件名截断体现在事件标记上）；普通大小事件的 NDJSON `v:1` 字节不变。
详见 [跨语言线格式](../sdk-wire-contract.md) §10、[Python 契约](../sdk-py-contract.md)
§12 与 [API 参考](../api-reference/python.md) §11；测试见
`sdk/python/tests/test_truncation.py` 与 `TestPythonSDKTruncationParity`。
