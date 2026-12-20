# tracekit embed SDK (Python)

零依赖的 Python 读写 SDK，生成与 Go tracer 完全一致的 NDJSON 事件，因此可以

- 用 Go 版 `tracekit query/stats/tail` 直接查询；
- 用 Python `Reader`/`query`/`aggregate` 在自己的进程里过滤和聚合；
- 与 Go 服务共用 `./out` 分段目录；
- 用 `tracekit_embed.bridge.Store`（标准库 `sqlite3`）把分段增量落入与 Go/CLI
  共用的 SQLite 历史库，并在库上做过滤查询/统计；
- 在 Python 服务（certwarden agent、脚本、批处理）里补 span/事件。

当前版本 **v0.5.0**，与 Go `tracekitx` v0.5 的生命周期/关闭语义对齐；读侧是
v0.5.x 的加法 API，不改变 NDJSON schema。

> 跨语言约束：`sdk/python/tests/test_go_alignment.py`、
> `sdk/python/tests/test_reader.py`、`test_cli_contract.py` +
> 仓库根目录 `TestPythonSDKInterop` / `TestPythonReadSDKInterop`。
> 设计说明见 [`docs/t12-sdk.md`](../../docs/t12-sdk.md)；
> stats/tail/agg/异常路径的 14 条跨端契约见
> [`docs/sdk-py-contract.md`](../../docs/sdk-py-contract.md)。

## 5 步接入

完整版（含 Go 对照、五项目事件表和常见错误）：
[`docs/sdk-quickstart.md`](../../docs/sdk-quickstart.md)。可运行版本：
[`sdk/python/examples/quickstart.py`](examples/quickstart.py)。它与 Go 示例共用
[`testdata/quickstart-events.json`](../../testdata/quickstart-events.json)；
`./scripts/verify-quickstart.sh` 用 CLI 校验 Python/Go/CLI 三端一致。

1. **安装**：`PYTHONPATH=sdk/python` 或 `pip install -e sdk/python`（仅标准库）。
2. **启动时初始化一次**：`Tracer(Config.from_env("MYAPP", service="myapp"))`。
3. **请求/任务一个 span**：`with tracer.span("job.handle") as span:`，把 `span`
   传给 `emit_span`；后台用 `tracer.child(tracer.root, "worker")`。
4. **写关键事件**：`emit_span` / `emit_error`，耗时用 `Dur`（线上整数纳秒）。
5. **关闭并验证**：`tracer.close()` 后 `tracer.query()` 或
   `tracekit query --dir ./out ...`。

## 安装

```bash
# 方式一：直接从仓库使用
PYTHONPATH=/path/to/tracekit/sdk/python python3 your_service.py

# 方式二：可编辑安装
pip install -e /path/to/tracekit/sdk/python
```

要求 Python 3.8+，仅标准库。

## 版本与兼容性

当前发布：**tracekit v0.5.0**。Python 包 `tracekit_embed` 与 Go `tracekitx`
共用一个版本源 `sdk/VERSION`，发布前由测试校验：

| 项 | 当前值 | 校验方式 |
| --- | --- | --- |
| Python 包版本 | `0.5.0` | `tracekit_embed.VERSION` / `__version__` |
| Go SDK 版本 | `0.5.0` | `tracekitx.Version` |
| CLI 版本 | `tracekit 0.5.0` | `tracekit version` |
| NDJSON schema | `v:1` | 事件 `v` 字段，与 v0.2 段兼容 |
| Python 运行时 | 3.8+ | 仅标准库，无第三方依赖 |

固定发布 tag 安装：

```bash
pip install "git+https://github.com/medivhc/tracekit@v0.5.0#subdirectory=sdk/python"
```

v0.5.x 对 Python 读侧只做加法：`Reader`/`QueryFilter`/`Event`、`stats()`、
`last_error`、精确 `levels` 过滤与扫描统计（`ScanStats`、
`query_with_stats`/`scan_with_stats`）等；已有 `Tracer` 写入 API 与 NDJSON `v:1`
保持不变。升级时不需要迁移旧段；混合语言目录可以同时包含 Go 与 Python 写入的
段，`kv.sdk`/`kv.version` 会记录来源。

发布前回归命令：

```bash
go build -o /tmp/tracekit ./cmd/tracekit
PYTHONPATH=sdk/python TRACEKIT_BIN=/tmp/tracekit \
  python3 -m unittest sdk/python/tests/test_release_regression.py -v
```

该用例覆盖干净进程 import、Python `stats()` 与 CLI `stats`/`tail` 的跨端调用，
以及 `ErrInvalidConfig`/`ErrClosed`/非法级别/`QueryError` 异常路径。

## 最小接入

```python
from tracekit_embed import new, Int

tracer = new("certwarden-agent", "./out")
try:
    tracer.info("acme.issue.start", Int("attempt", 1))
    tracer.warn("acme.issue.retry", Int("attempt", 2))
finally:
    tracer.close()          # drain ring, flush and close the segment
```

需要显式配置时用 `Tracer(Config(...))`：

```python
from tracekit_embed import Config, Dur, Level, Str, Tracer

tracer = Tracer(Config(dir="./out", service="certwarden-agent"))
try:
    with tracer.span("acme.issue") as span:
        tracer.emit(Level.INFO, "acme.issue.start", Str("domain", "edge.example"))
        tracer.emit_span(span, Level.INFO, "acme.issue.done", Dur("dur", 0.012))
finally:
    tracer.close()
```

以上两段，以及「读取与查询」「生命周期」两节新增的写后读、批量导出与子
span 示例，都由仓库根目录的
[`sdk_doc_examples_test.go`](../../sdk_doc_examples_test.go) 直接提取并实跑
（`go test . -run TestSDKDocPythonExamples`）：会检查 `acme.issue.start`、
`acme.issue.done`、`job.start`、`job.done`、`job.dequeue` 与 span 事件确实
写入 `./out`，并验证聚合样本与 trace/parent 关联。README 代码块顺序或导入名
变化会让测试失败，避免示例漂移。

与 Go SDK 对应的级别快捷方法：`trace/debug/info/warn/error/fatal`。
`child(parent, name)` + `end(span)` 对应 Go 的 `Child`/`End`；`span(name)`
是带 `contextvars` 传播的上下文管理器。无父 span 时 `span()` 与 Go
`StartSpanContext` 一样新开一条 trace（`parent` 为 `0`）；要挂到进程根 span
下用 `child(tracer.root, name)` 或显式传 `parent=`。

错误事件有三种写法，均落在 `error` 级别：

```python
from tracekit_embed import Str

tracer.emit_error("acme.issue.error", exc)                 # 当前 context span
tracer.emit_error_span(span, "acme.issue.error", exc)      # 指定 span
tracer.emit_error_root("process.error", exc)               # 进程根 span
```

`emit_error*` 会自动追加截断到 160 UTF-8 字节的 `error` 字段（与 Go
`tracekitx.EmitError` 一致）；发生截断时再加 `trunc_error=True`；`error=None`
时只发事件不加字段，调用方已显式传 `Str("error", ...)` 时不会重复。

事件示例（与 Go 写出格式相同）：

```json
{"v":1,"ts":"2026-12-12T02:00:00.123456789Z","ts_ns":1797014520123456789,"level":"info","trace":"0x8f...","span":"0x1a...","parent":"0","event":"acme.issue.done","kv":{"dur":12000000}}
```

`Dur` 接收秒数或 `datetime.timedelta`，上线为整数纳秒；回归查询可直接用
`tracekit query --kv 'dur>=1ms'`。

## 关键事件示例

与 Go 侧共用同一套事件名（完整表见
[`docs/sdk-quickstart.md`](../../docs/sdk-quickstart.md#52-五个项目的事件速查)）：

| 项目 | 关键事件 | Python 写法 |
| --- | --- | --- |
| platoon | `pipeline.stage.start/end`、`task.dispatch`、`acceptance.result` | `tracer.emit_span(span, Level.INFO, "pipeline.stage.end", Str("stage","acceptance"), Dur("dur", seconds))` |
| tun-cake | `queue.enqueue/dequeue`、`queue.drop`（warn） | `tracer.emit_span(span, Level.WARN, "queue.drop", Str("queue","outbound"), Str("reason","overflow"))` |
| agent-runtime | `session.create`、`tool.call`、`provider.request` | `with tracer.span("tool.call") as span:` + `tracer.emit_span` |
| fwdstack | `udp.deliver`、`route.lookup_miss`、`trace.degraded` | `tracer.emit_span(span, Level.INFO, "udp.deliver", Str("proto","udp"), Int("packets",3))` |
| certwarden | `acme.issue.*`、`cert.save.*`、`bundle.build.*`、`backup.create.*`、`http.request.*` | `tracer.emit_span(span, Level.INFO, "acme.issue.start", Str("domain","edge.example"))` |

注意：`emit(**kv)` 便利写法会把普通值自动包成 `Str/Int/Float`，但**已经类型化**
的 `Field`（例如 `Dur(...)`）必须直接透传，否则会落盘成 `Field(...)` 字符串，
导致 `--agg` 没有样本。示例见
[`sdk/python/examples/quickstart.py`](examples/quickstart.py)。

## 读取与查询

先写入确定性事件，关闭后立即用 `Reader` 读回并聚合：

```python
from tracekit_embed import Config, Dur, Reader, Str, Tracer

tracer = Tracer(Config(dir="./out", service="query-demo"))
try:
    tracer.info("job.start", Str("queue", "inbound"))
    tracer.info("job.done", Str("queue", "inbound"), Dur("dur", 0.25))
finally:
    tracer.close()

reader = Reader("./out")
done = reader.query(event="job.done")
assert len(done) == 1, done
assert isinstance(done[0].kv["dur"], int)

p95 = reader.aggregate(mode="p95", field="dur", event="job.*")
assert p95.samples == 1 and p95.value > 0, p95.to_dict()
print("job.done p95:", p95.value)
```

`Reader` 流式读取同一批分段，过滤语义与 Go `QueryFilter`/`tracekit query`
一致，不需要 Go 二进制或子进程：

```python
from tracekit_embed import Reader

reader = Reader("./out")

# event glob + 多个 kv 条件（AND）+ 最小级别
for ev in reader.scan(event="queue.*", kv=["queue=inbound", "len>=64"],
                      min_level="warn"):
    print(ev.ts_ns, ev.name, ev.kv)

# trace/span 关联、limit 跨文件累计
events = reader.query(trace="0x9f2c01ac", limit=100)

# reader.events(...) 是 query 的别名；直接迭代 Reader 等价于 reader.scan()
for ev in reader.events(event="cert.*"):
    assert ev.name.startswith("cert.")
for ev in reader:                      # 流式，不一次性载入整个目录
    if ev.kv.get("queue") == "inbound":
        print(ev.name)

# 时间窗支持 RFC3339、datetime、Unix 秒/纳秒、相对时长（10m）
recent = reader.query(since="10m", until="now")

# count/sum/avg/p50/p90/p95/p99 与 CLI --agg 输出字段一致
result = reader.aggregate(mode="avg", field="dur", event="http.*")
print(result.to_dict())  # {"agg":"avg","field":"dur",...}

# 分组：level/event/trace/span/parent/kv:KEY；top 按 value 截断
for row in reader.aggregate_groups(mode="count", group_by="level", top=3):
    print(row.group, row.value)

# 聚合 CSV 与 CLI --format csv 一致
from tracekit_embed import agg_results_to_csv
print(agg_results_to_csv(reader.aggregate_groups(mode="count", group_by="event")))
```

### 单次扫描计数

`Reader`/`Tracer`/模块级都提供 `query_with_stats` 与 `scan_with_stats`，返回
`(事件, ScanStats)`；统计字段与 Go `tracekitx.ScanStats` 同名同义（Python 为
snake_case），`ScanStats.to_dict()` 输出可直接 `json.dumps` 的字典：

```python
from tracekit_embed import Reader

reader = Reader("./out")
events, stats = reader.query_with_stats(event="queue.*")
print(len(events), stats.files, stats.lines, stats.bad_lines, stats.matched)
assert stats.to_dict()["matched"] == len(events)

# 流式版本：stats 随迭代推进更新；提前停止时只反映已消费部分
stream, live = reader.scan_with_stats(event="queue.*")
for event in stream:
    print(event.name, live.lines, live.matched)
```

`files` 是索引筛选后实际扫描的分段数，`index_skipped` 是索引跳过的分段数；
`lines` 统计完整非空物理行（含畸形行），`bad_lines` 统计畸形/超长行，
`skipped` 是 `skip_bad=True` 静默忽略的子集，`matched` 是命中事件数。
`query_with_stats` 一次读完后返回完整计数；`scan_with_stats` 在消费到坏行时
按原语义抛 `QueryError`，同时计数对象保留已累计值。

### 批量导出

`Reader.export(dest, format=..., ...)` 直接流式写出查询结果，不先把整批事件
放进 `list`。路径模式默认拒绝覆盖，成功后原子替换；也可以传
`io.StringIO`/`io.BytesIO` 等可写流，或用 `gzip=True` 压缩：

```python
from tracekit_embed import Config, Dur, Reader, Str, Tracer

tracer = Tracer(Config(dir="./out", service="export-demo"))
try:
    tracer.info("job.done", Str("queue", "inbound"), Dur("dur", 0.25))
finally:
    tracer.close()

stats = Reader("./out").export(
    "./out/jobs.csv", format="csv", event="job.*", overwrite=True)
assert stats.written == 1, stats.to_dict()
print("written:", stats.written, "bytes:", stats.bytes)
```

`format` 支持 `jsonl`（默认）、`json-array`、`csv`；CSV 的列顺序与 CLI 相同，
可用 `columns=["event", "kv"]` 裁剪。过滤参数与 `scan`/`query` 一致，另有
`limit`、`skip_bad`、`progress`、`gzip`、`overwrite`。返回的 `ExportStats`
包含 `matched/written/skipped/bytes/errors/elapsed`，其中 `elapsed` 单位为秒。
`kv` 数字保留原始 JSON 词法，因此同一批分段经 Python 导出后与
`tracekit query --format ...` 逐字节一致。

```python
import io

memory = io.BytesIO()
stats = Reader("./out").export(
    memory, format="json-array", min_level="warn", gzip=False)
print(stats.matched, stats.written, len(memory.getvalue()))
```

也可以直接用顶层函数或绑定到 tracer：

```python
from tracekit_embed import query, scan

events = query("./out", event="queue.*", kv="dur>=1ms")
tracer.query(event="trace.*")       # 读取 tracer.dir，close() 后仍可读
tracer.aggregate_groups(mode="count", group_by="level", top=3)
tracer.export("./out/jobs.jsonl", event="job.*", overwrite=True)
```

`reader.events()`、`reader()`、`for ev in reader` 都复用同一套过滤语义：前两者
等价于 `query`，迭代等价于 `scan`。`tracer.aggregate_groups(...)` 是
`reader.aggregate_groups(...)` 的快捷方式，绑定到 `tracer.dir`。

| 过滤 | 写法 |
| --- | --- |
| 事件 | `event="queue.*"`、`"*drop*"`；`*`/`?` 不跨 `/` |
| 字段 | `kv="len>=64"`、`kv=["queue=inbound", "!error"]` |
| 级别 | `min_level="warn"` / `Level.WARN`；`levels="warn,error"` 为精确集合 |
| 关联 | `trace=0x...`、`span=...`、`parent=...` |
| 时间 | `since`/`until`，支持 `1ms`/`1h30m` 形式的数值比较 |
| 其他 | `limit`、`skip_bad`、`files=[...]`、`dir=...` |

`Event` 提供 `name/kv/level/trace_id/span_id/parent_id/ts_ns` 和线上字符串
`trace/span/parent`；`to_json()` 输出规范 NDJSON。坏行默认抛 `QueryError`
（带 `<path>:<line>`），`skip_bad=True` 跳过；文件末尾未换行的半行会被忽略，
适合读取仍在写入的段。

可运行示例：

```bash
PYTHONPATH=sdk/python python3 sdk/python/examples/query_demo.py
PYTHONPATH=sdk/python python3 sdk/python/examples/read_events.py \
  --dir ./out --event 'queue.*' --kv 'len>=64' --format logfmt
PYTHONPATH=sdk/python python3 sdk/python/examples/read_events.py \
  --dir ./out --event 'http.*' --agg p95 --agg-field dur
```

查询 UX 三个自包含示例（都内置确定性数据，无需先跑写侧）：

| 示例 | 演示 |
| --- | --- |
| [`examples/query_recipes.py`](examples/query_recipes.py) | 最常用过滤组合：event glob、kv 数值、级别、limit、trace 关联与流式 `scan` |
| [`examples/aggregate_report.py`](examples/aggregate_report.py) | `count`/`sum`/`p95` 分组报表、`top` 截断、缺失字段计入 `skipped`、CSV 输出 |
| [`examples/trace_timeline.py`](examples/trace_timeline.py) | 从单个 span 反查整条 trace，并按 `span`/`parent` 还原层级 |
| [`examples/cache_export.py`](examples/cache_export.py) | `Reader.build_index`/`load_index`、`SegmentIndex.save`，以及 `export_file` 的 jsonl/csv/gzip 流式导出 |
| [`examples/bridge_demo.py`](examples/bridge_demo.py) | `tracekit_embed.bridge.Store.sync` 增量入库、`query` 过滤与 `stats`/`sources` 统计，共用 Go SQLite schema |

```bash
PYTHONPATH=sdk/python python3 sdk/python/examples/query_recipes.py
PYTHONPATH=sdk/python python3 sdk/python/examples/aggregate_report.py
PYTHONPATH=sdk/python python3 sdk/python/examples/trace_timeline.py
PYTHONPATH=sdk/python python3 sdk/python/examples/cache_export.py
PYTHONPATH=sdk/python python3 sdk/python/examples/bridge_demo.py
```

索引与批量导出的完整语义（失效回退、gzip、取消、原子写、与 Go/CLI 共享
`.tracekit-index.json`）见
[`docs/python-sdk/cache-export.md`](../../docs/python-sdk/cache-export.md)。

### SQLite 历史桥

`tracekit_embed.bridge` 提供与 Go `bridge.Store` 相同的 SQLite schema v1
（`PRAGMA user_version=1`）与 `ingest_state` 偏移续传，Python 只用标准库
`sqlite3`，无需 Go 二进制或第三方依赖。Go/CLI 建库后 Python 可直接查询和续
sync，反之亦然：

```python
from tracekit_embed.bridge import Store

with Store("./trace.db") as store:       # 自动创建父目录与 schema v1
    results = store.sync_dir("./out")    # 只消费完整换行行；重复 sync 幂等
    inserted = sum(item.inserted for item in results)

    # 过滤语义与 Reader/QueryFilter 相同；raw/source/line_no 可定位原始分段
    for row in store.rows(event="http.*", kv="status>=400", limit=20):
        print(row.source, row.line_no, row.event.name, row.event.kv)

    stats = store.stats()
    print(inserted, stats.events, stats.sources, stats.from_ns, stats.to_ns)
    print(store.sources()[0].offset, store.sources()[0].line_no)
```

`Store.sync(source, batch_size=512, seek_end=False)` 支持单文件；目录入口是
`sync_dir`。坏 JSON/空行/超过 8 MiB 的超长行推进 offset 且不会卡住后续行；
同源文件变短视为截断，删除旧行并从 0 重放（`truncated=True`）；`seek_end`
只跳过尚无 ingest 状态的新源。`Store.query/scan/rows` 固定按 `(ts_ns, id)`
排序，`Store.stats()` 返回 `BridgeStats`，`Store.sources()` 返回
`SourceInfo`，失败抛 `BridgeError`。完整说明与 Go/CLI 互操作命令见
[`docs/python-sdk/bridge.md`](../../docs/python-sdk/bridge.md)。

端到端运维示例（T-17）覆盖配置自检、并发写入与 SLO 报表。每个脚本都会自己
写入确定性数据、调用 `close()`，再用 `Reader`/`stats()` 读回：

| 示例 | 演示 |
| --- | --- |
| [`examples/config_preflight.py`](examples/config_preflight.py) | `Config.from_env`、`min_level`、`TRACE=off`、`dir="-"`、非法级别/目录与写后读回 |
| [`examples/threaded_workers.py`](examples/threaded_workers.py) | 线程池共用 `Tracer`、每 job 一个 span、`stats()` 与关闭后 `rejected` 计数 |
| [`examples/slo_report.py`](examples/slo_report.py) | 2xx/4xx/5xx、整体/路由 p95 延迟与最慢请求 |

```bash
PYTHONPATH=sdk/python python3 sdk/python/examples/config_preflight.py
PYTHONPATH=sdk/python python3 sdk/python/examples/threaded_workers.py
PYTHONPATH=sdk/python python3 sdk/python/examples/slo_report.py
```

## 字段预算校验

`testdata/event-catalog.json` 的 `limits` 是字段预算模板。Emit 之前可以加载
目录并校验事件名、级别、编码后 kv 与裁剪字段；超限返回 error 级
`BudgetIssue`，目录基线外的事件返回 warning：

```python
from tracekit_embed import Level, Str, load_event_catalog

catalog = load_event_catalog("testdata/event-catalog.json")
issues = catalog.validate(
    "queue.enqueue", Level.INFO, Str("flow", "f1"), project="tun-cake"
)
for issue in issues:
    if not issue.warning:
        print(issue)
```

不加载目录时用 `default_budget()`；只校验预算不查基线用
`budget.validate(...)`。`encoded_kv_bytes(fields)` 返回与 `encode_event`
相同的紧凑 JSON kv 字节数。规则与 Go SDK 对齐，详见
[事件目录](../../docs/event-catalog.md#4-sdk-字段预算校验工具t-24)。

## 生命周期（与 Go v0.5 对齐）

```text
Tracer():
  span.start (进程根 span, name=service)
  trace.start (service/dir/persist/sdk/version)
Close():
  trace.stop
  drain + flush + 关闭段
```

- `close()` 幂等；关闭后 `enabled`/`Stats.closed` 为 false/true。
- 关闭后 `emit*` 不写 ring，只累计 `Stats.rejected`；`flush()` 抛
  `ErrClosed`。
- `snapshot()` / `stats()` / `dir` / `service` 在关闭后仍可读。
- 后台写盘出错时 `tracer.last_error` 与 `stats().last_error` 保存最近的异常；
  写入健康时两者均为 `None`，排查时可与 `stats().write_errors` 一起看。
- 根 span 与业务 span 的 `trace`/`span`/`parent` 关系与 Go 一致：根 span 与
  `trace.start` 同 trace/span，子 span 继承父 trace；`span.end` 只写 `dur`，
  不写 `name`。
- `disabled=True` / `TRACE=off` 时所有写入为 no-op，不创建文件。
- `Config(dir="-")` 等价于仅内存，不触碰磁盘。

用 `child` 建子 span，关闭后仍可从 `Reader` 验证 trace/parent 关联：

```python
from tracekit_embed import Config, Reader, Str, Tracer

tracer = Tracer(Config(dir="./out", service="span-demo"))
try:
    worker = tracer.child(tracer.root, "worker")
    tracer.emit_span(worker, "info", "job.dequeue", Str("queue", "inbound"))
    tracer.end(worker)
finally:
    tracer.close()

reader = Reader("./out")
child = reader.query(event="job.dequeue")[0]
assert child.trace_id == tracer.root.trace_id
assert child.parent_id == tracer.root.id
```

```python
from tracekit_embed import ErrClosed

tracer.close()
try:
    tracer.flush()
except ErrClosed:
    pass
st = tracer.stats()
print(st.emitted, st.rejected, st.closed)
```

## 运行状态：stats 与 tail

`Tracer.stats()` 返回当前进程的 ring/落盘计数，关闭后仍可读：

```python
from tracekit_embed import Config, Tracer

tracer = Tracer(Config(
    dir="./out",
    service="p31-release",
))
tracer.info("release.one")
tracer.warn("release.two")
tracer.close()

st = tracer.stats()
print(st.emitted, st.written, st.dropped, st.rejected, st.segments, st.closed)
assert st.closed and st.last_error is None
```

| 字段 | 含义 |
| --- | --- |
| `emitted` | 已接受的事件数（含 `trace.*`/`span.*` 生命周期事件） |
| `written` | 已落盘的事件数 |
| `dropped` | ring 满时丢弃的最旧事件数 |
| `rejected` | `close()` 开始后仍调用 emit 的次数 |
| `segments` | 当前写入的分段数 |
| `ring_len` | 仍在内存 ring 中、尚未落盘的事件数 |
| `last_error` | 后台写盘最近一次异常；健康时为 `None` |

段目录也可以用 Go CLI 直接看统计或 tail。`tail` 默认持续跟随，脚本/回归里加
`--follow=false` 只打印初始匹配行后退出：

```bash
tracekit stats --dir ./out --json
tracekit tail --dir ./out --follow=false --event 'release.*' -n 20
```

`tail` 输出与 Python SDK 写入的 NDJSON 完全一致，`trace.start`/`span.start`/
`trace.stop` 等生命周期事件也会出现；按业务事件过滤时用 `--event 'your.*'`。

## 异常层次

SDK 主动抛出的错误都继承自 `TracekitError`，可以按具体类型处理，也可以一次
捕获整族错误；具体类保留历史内置基类，旧的 `except ValueError` /
`except RuntimeError` 代码无需修改：

| 异常 | 基类 | 何时抛出 |
| --- | --- | --- |
| `TracekitError` | `Exception` | 所有 SDK 主动错误的公共基类 |
| `ErrInvalidConfig` | `TracekitError`、`ValueError` | `Tracer` / `Config.from_env` 的配置或环境变量非法 |
| `ErrClosed` | `TracekitError`、`RuntimeError` | `close()` 之后调用 `flush()` |
| `QueryError` | `TracekitError`、`ValueError` | 坏段/坏行、非法过滤、`since > until` |
| `ExportError` | `TracekitError`、`RuntimeError` | 导出格式/列非法、目标已存在或写入失败 |
| `BridgeError` | `TracekitError`、`RuntimeError` | SQLite 历史桥打开/schema 版本/同步/查询失败或操作已关闭 `Store` |

```python
from tracekit_embed import QueryError, TracekitError

try:
    events = tracer.query()
except QueryError:
    ...   # 数据或过滤条件需要修正
except TracekitError:
    ...   # 其他 SDK 错误
```

`TracekitError` 只覆盖 SDK 主动抛出的错误；底层 I/O 保持 Python 标准异常，
例如显式文件不存在仍是 `FileNotFoundError`。读侧遇到坏行仍抛 `QueryError`
（带 `<path>:<line>`），诊断期可用 `skip_bad=True` 先跳过。

## 环境变量

`Config.from_env(prefix, service=None)` 与 Go 的
`tracekitx.InitFromEnv(prefix, service)` 一一对应：

| 变量 | 含义 |
| --- | --- |
| `<PREFIX>_TRACE=off` | 关闭（0/false/no/disabled 同义） |
| `<PREFIX>_TRACE_DIR` | 分段目录，默认 `./out`；`-` 表示仅内存 |
| `<PREFIX>_TRACE_PATH` | NDJSON 路径，取父目录 |
| `<PREFIX>_TRACE_LEVEL` | `trace/debug/info/warn/error/fatal` |
| `<PREFIX>_TRACE_CAPACITY` | ring 容量，0 = 默认 65536，负数报错 |
| `<PREFIX>_TRACE_SEGMENT_BYTES` | 单段阈值，0 = 默认 8 MiB，负数报错 |
| `<PREFIX>_TRACE_FLUSH` | 后台刷盘间隔，`0.1` 或 `100ms`；必须 > 0 |
| `<PREFIX>_TRACE_SERVICE` | 根 span 名称 |

```python
tracer = Tracer(Config.from_env("CERTWARDEN", service="certwarden-agent"))
```

非法级别/数值/时长在构造 `Config` 时抛 `ErrInvalidConfig`（`ValueError` 子类），
与 Go 返回错误一致；构造器错误带 `tracekit_embed: invalid config:` 前缀和字段名
（例如 `Config.min_level`），环境变量错误带完整变量名（例如
`<PREFIX>_TRACE_FLUSH`）。`emit`/`emit_span` 的级别拼错也直接抛 `ValueError`，
不再静默降级为 `info`。

## 跨语言一致性（与 Go SDK 对照）

`testdata/contract-matrix.json` 与 `testdata/sdk-parity.json` 是 Go/Python 共用
的输入 fixture。Go 的
[`parity_test.go`](../../sdk/go/tracekitx/parity_test.go) 驱动
[`tests/parity_probe.py`](tests/parity_probe.py) 分别跑两端，
逐项比较四类输出：query 命中的 span 序列与同趟 `ScanStats`、聚合行、导出字节、
emit 的 `kv`。
同一份目录在两端应得到同一结果：

```python
from tracekit_embed import Reader

reader = Reader("./out")
events = reader.query(event="http.*", kv=["dur>=1ms"])
for ev in events:
    print(ev.span, ev.kv.get("status"))

row = reader.aggregate(mode="p95", field="dur", event="http.*")
print("%d %d %d %g" % (row.events, row.samples, row.skipped, row.value))
```

## 与 Go SDK 的差异

- Python 端是**便利优先**：每次 emit 会做 JSON 编码，不适合每秒百万级热路径；
  热路径服务请继续用 Go SDK（零分配）。
- 写入使用后台线程 + 有界 ring，ring 满时丢最旧事件并在 `stats().dropped` 计数。
- `trace.start` / `span.start` / `span.end` / `trace.stop` 事件命名与 Go 适配层一致。
- 线程/协程传播使用 `contextvars`，`with tracer.span(...)` 对 asyncio 任务安全。
- `VERSION`/`__version__` 为 `0.5.0`，与 `sdk/VERSION`、Go 模块版本一致；
  `Stats` 新增 `rejected`/`closed`/`last_error`，`Tracer` 也暴露 `last_error`。
- `trace.start` 写入 `sdk=python` 与 `version=VERSION`，与 Go 的
  `sdk=go`/`version=Version` 对齐，便于按 SDK 版本审计混合语言目录。
- 包内自带 PEP 561 `py.typed` 与内联类型标注，`mypy`/`pyright`/IDE 可直接
  推断 `Tracer`、`Reader`、`Event`、`QueryFilter` 和异常类型的签名。
- 读侧已与 Go 对齐段级索引缓存和流式批量导出：`Reader.build_index`/
  `load_index`、`SegmentIndex.save`、`QueryFilter(index=...)`，以及
  `Reader.export`/`export_file`（`jsonl`/`json-array`/`csv`、gzip、取消、
  原子写）。索引文件与 Go/CLI 共用 `.tracekit-index.json`；Python 导出的
  `jsonl` 按 Go `Event.MarshalJSON` 字段规则渲染，可直接与 Go/CLI 对照。
  详见 [`docs/python-sdk/cache-export.md`](../../docs/python-sdk/cache-export.md)。
- 历史桥也已与 Go 对齐：`tracekit_embed.bridge.Store` 共用 Go
  `bridge.Store` 的 SQLite schema v1 与 `ingest_state`，支持增量/幂等
  `sync`/`sync_dir`、截断重放、`seek_end`、`rows`/`scan`/`query`、`stats`
  与 `sources`；仅用标准库 `sqlite3`。详见
  [`docs/python-sdk/bridge.md`](../../docs/python-sdk/bridge.md)。

## 常见错误

| 症状 | 原因 | 处理 |
| --- | --- | --- |
| `ModuleNotFoundError: tracekit_embed` | 未设置 `PYTHONPATH` 或未安装 | `PYTHONPATH=sdk/python` 或 `pip install -e sdk/python` |
| 没有生成文件 | `dir=""`/`dir="-"` 或 `TRACE=off` | 检查 `Config.dir`、`Config.disabled`；`-` 是仅内存 |
| 一次请求多条 trace | 每层新建 span/未传 `parent` | 入口一个 `with tracer.span(...)`，子调用传 `span` 或依赖 `contextvars` |
| 子事件丢关联 | 传了零值 `Span`/`None` | 用 `emit_span`；后台用 `tracer.child(tracer.root, ...)` |
| `--agg` 的 `samples=0` | `Dur` 被再次包成 `Str` | 已类型化 `Field` 直接透传，不要再包一层 |
| 关闭后 emit 无效果 | `close()` 已开始 | 属预期：只累计 `stats().rejected`，不抛异常 |
| `flush()` 抛 `ErrClosed` | 在 `close()` 之后调用 | 把 `flush()` 放在 `close()` 前 |
| 写入成为热路径瓶颈 | Python 每次 emit 都做 JSON 编码 | 热路径改用 Go SDK；Python 只用于控制面/批处理 |
| `ValueError: ... invalid level 'loud'` | `emit`/`emit_span` 级别拼错 | 用 `Level` 枚举或 `trace/debug/info/warn/error/fatal` |
| `ErrInvalidConfig: Config.min_level ... is not a valid level` | 构造 `Config` 时级别拼错 | 检查 `Config.min_level` / `Config.from_env` 的 `*_TRACE_LEVEL` |
| 配置启动即失败 | 非法级别/容量/刷新间隔 | 按 `ValueError` 文本里的变量名/字段名修正；前缀为 `tracekit_embed: invalid config:` |
| `event name must be a non-empty string` | 事件名为空或不是字符串 | 用 `module.action` 形式，例如 `queue.enqueue` |
| `emit fields must be Field values` | 位置参数传了裸值 | 用 `Str/Int/Uint/Bool/Float/Dur`，或改 `**kwargs` |
| `duplicate field key` | 位置字段与 `**kwargs` 重复 | 每个 key 只传一次；`Dur` 等已类型化字段直接透传 |
| `Config.dir ... is not a directory` | 把单个 `.ndjson` 传给 `Config.dir` | 目录才传 `dir`；单文件读写用 `Reader(files=[...])` |
| `QueryError: dir ... is a file` | 把单个 `.ndjson` 传给 `dir` | 目录才传 `dir`；单文件用 `Reader(files=[...])` |
| 目录拼错却返回空结果 | 缺失目录默认是“暂无分段” | `Reader(dir, require_dir=True)` 或 `QueryFilter(require_dir=True)`；空目录仍返回空 |
| `QueryError: <path>:<line>: invalid NDJSON` | 段中混入坏行/截断行 | 默认严格模式会带路径行号；确认后可 `skip_bad=True` 诊断 |
| `QueryError: since: invalid time ...` | 时间过滤写法不受支持 | 用 RFC3339、Unix 秒/纳秒或相对时长（`10m`/`1h30m`） |
| `QueryError: min_level ... is not a valid level` | 级别名拼错 | 只用 `trace/debug/info/warn/error/fatal` 或其别名 |
| `QueryError: levels ... is not a valid level` | `levels=` 集合里有非法项 | 用名称、CSV 或序列，例如 `levels="warn,error"` |

完整排障表见 [`docs/sdk-quickstart.md`](../../docs/sdk-quickstart.md#7-常见错误按症状)，
Python 侧 3 个具体例子见
[§7.1](../../docs/sdk-quickstart.md#71-python-侧常见错误3-例)。

## 基准

写入与读取都有可复现脚本，数字写入
[`docs/benchmarks.md` §3](../../docs/benchmarks.md#3-python-embed-sdk) 与
[§13](../../docs/benchmarks.md#13-p42-python-sdk-轻量基准emit-query-stats)：

```bash
# 写入：内存 ring 与 NDJSON 落盘
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_emit.py \
  --count 100000 --persist-count 50000

# 读取：固定 20k 语料的 scan/query/filter/limit/aggregate
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_read.py --runs 5

# 段索引缓存开/关：窗口扫描与窗口导出
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_index.py --runs 5

# SQLite 历史桥：冷 ingest、全量/过滤查询、统计与 *_with_stats 对照
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_bridge.py --runs 5

# 轻量三路径（emit/query/stats）与 CI 冒烟
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_smoke.py --json
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_smoke.py --quick

# 其余基准脚本同样支持单一 JSON 文档 + 快速冒烟
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_read.py --quick --json
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_index.py --quick --json
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_emit.py --quick --json
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_sampling.py --quick --json
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_bridge.py --quick --json
```

`bench_smoke.py` 会校验 emitted/written/dropped、ring 占用与查询命中数；
`bench_read.py`/`bench_index.py`/`bench_emit.py`/`bench_bridge.py` 同样在 `--json` 中输出
`ok` 与精确 schema（`test_bench_json_contract.py` 固定键名与计数不变量；
`bench_bridge.py` 另覆盖 `query_with_stats` 的候选行/命中计数）。
`--quick` 是小负载版本，适合放进发布前检查。绝对耗时是趋势数据，不是 CI
门槛；热路径请继续用 Go SDK。

## 测试

```bash
PYTHONPATH=sdk/python python3 -m pytest sdk/python/tests -q
# 或仅用标准库：
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python -v
```

测试同时覆盖全部 `sdk/python/examples/` 与 `example/` 下的 Python 示例：
语法编译、真实落盘以及 CLI 读回，改示例后无需手工冒烟。

- `test_tracekit_embed.py`：schema、持久化、轮转、并发、环境变量。
- `test_go_alignment.py`：根 span 顺序、span 关联、关闭后拒绝计数、
  `ErrClosed`、级别快捷方法、非法配置、`dir="-"`。
- `test_reader.py`：解码、event glob、kv 全语法、时间窗、limit、坏行/
  半行、写后读回、`count/sum/avg/p50/p90/p95/p99`、分组与 CSV 导出。
- `test_contract_matrix.py`：与 Go 核心/Go SDK/CLI 共享
  `testdata/contract-matrix.json` 的字段算子、级别别名、编码、流式边界与
  错误语义。
- `test_cli_contract.py`：设置 `TRACEKIT_BIN` 后对比 Python Reader 与
  `tracekit query` 的过滤结果和聚合输出。
- `test_py_contract.py`：stats/tail/agg/异常路径的 14 条跨端契约用例，
  固定生命周期计数、tail 顶层字段顺序、聚合排序/`skipped`/CSV 字节与
  `TracekitError` 层次；说明见
  [`docs/sdk-py-contract.md`](../../docs/sdk-py-contract.md)。
- `test_wire_alignment.py`：NDJSON 顶层字段顺序/类型、Go 行解码、未知
  加法字段忽略、`trunc_kv`/`trunc_name`/legacy `trunc`、缺省字段、空 `kv`
  与零 id、Unicode/控制字符往返、uint64 id。
- `test_error_messages.py`：读侧错误文本带字段名、`<path>:<line>` 与修复
  建议（空过滤、坏行、超长行、非法级别/时间）。
- `test_errors.py`：`TracekitError` 公共基类、`ValueError`/`RuntimeError`
  兼容基类与子模块重导出同一对象。
- `test_typing.py`：`py.typed` 随包发布、所有函数完整标注、`__all__` 可解析、
  读侧 helper 返回具体类型而非 `Any`。
- `test_bridge.py`：SQLite 历史桥的幂等/增量/重开、半行、坏行/空行/超长行、
  截断重放、`sync_dir`/`seek_end`、过滤器与 NDJSON 一致性、`(ts_ns, id)`
  排序与 `raw/source/line_no`、`stats`/`sources`、schema 版本拒绝与示例。
- `test_readme_snippets.py`：编译 README 全部 Python 代码块，并真实运行两个
  自包含 quickstart 片段，断言落盘事件与数值类型。
- `test_doctests.py`：运行 `_read.py`/`_tracer.py` 的模块 doctest，保证文档
  示例（id、时长、时间、kv 过滤）不随实现漂移。
- `test_sdk_ergonomics.py`：`reader.events`/迭代别名、`tracer.aggregate_groups`、
  `last_error`（`Tracer` 与 `Stats`）以及级别拼错的友好报错。

互相兼容性由仓库根目录的 Go 测试双向验证：`TestPythonSDKInterop` 用
Python 写、Go 读；`TestPythonReadSDKInterop` 用 Go 写、Python 读；
`TestPythonSDKNDJSONFieldAlignment` 逐行比较两种写入端的顶层字段顺序；
`TestPythonBridgeInterop` 双向验证 Go `bridge.Open` 与 Python
`tracekit_embed.bridge.Store` 对同一 SQLite 库的 sync/query/stats/sources。

## T-58 追加：六格式流式导出

`format` 在上述三格式之外新增 `text`/`table`/`logfmt`，对应导出常量
`EXPORT_TEXT`、`EXPORT_TABLE`、`EXPORT_LOGFMT`；顶层 `export`/`export_file`、
`EventEncoder` 与 `Reader.export`/`export_file` 均支持，`jsonl` 仍为默认，
`json`/`ndjson`/`array`/`json-arr` 别名保留。`table` 在编码器创建时写固定
表头（空结果也只输出表头），`text`/`logfmt` 空结果无输出；`gzip`、路径
原子写、`overwrite`、`limit`、`skip_bad`、`progress`/`on_progress` 与
`cancel` 语义不变，`columns` 仅影响 CSV。输出字节与
`tracekit query --format text|table|logfmt` 及 Go `EventEncoder` 逐字节一致，
测试见 `sdk/python/tests/test_export.py`、`test_index_export.py`、
`test_cli_contract.py` 与 `sdk/go/tracekitx/parity_test.go`。

## T-59 追加：写入端字段预算截断

`encode_event`/`Tracer.emit*` 现在与 Go ring 一样执行运行时字段预算：事件名
最多 48 个 UTF-8 字节（超限截断并追加 `trunc_name:true`）；紧凑 `kv` body
按字段顺序最多 256 字节（第一个放不下的字段整对回滚、其后字段全部丢弃并追加
`trunc_kv:true`，保留的 `kv` 仍为合法对象，可能为 `{}`）。双标记位于 `kv`
之后、顺序固定 `trunc_kv`、`trunc_name`；普通大小事件的字节不变。Python 对
多字节字符回退到不超过 48 字节的最长合法 UTF-8 前缀，不产生半截 rune。

导出常量 `MAX_EVENT_NAME_BYTES=48`、`MAX_KV_BYTES=256`；`Stats` 增补
`truncated`（默认 `0`），与 Go `Stats.Truncated` 一致只统计发生 kv 截断的
已接受事件，`emitted`/`written`/`dropped`/`rejected` 等语义不变；读取端
`Event.truncated` 仍折叠 `trunc_kv`/`trunc_name`/legacy `trunc`。规则与复现见
[跨语言线格式](../../docs/sdk-wire-contract.md) §10、[Python 读侧契约](../../docs/sdk-py-contract.md) §12 与 [API 参考](../../docs/api-reference/python.md)
§11；测试见 `sdk/python/tests/test_truncation.py` 与 Go 根目录
`TestPythonSDKTruncationParity`。
