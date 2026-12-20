# Python SDK：SQLite 历史桥

> 适用版本：v0.5.x（`tracekit_embed.bridge`，标准库 `sqlite3`）
> 共享 schema：Go `medivhc/tracekit/bridge` 与 `tracekit bridge` CLI
> 关联：[SQLite 历史桥设计与 Go API](../p5-bridge.md) ·
> [Python SDK API 参考](../api-reference/python.md) ·
> [Python 索引缓存与流式导出](cache-export.md) ·
> [Python SDK 使用指南](../sdk/python.md)

`tracekit_embed.bridge` 把 NDJSON 分段**增量、幂等地**落入 SQLite，并提供
与 `Reader` 相同的过滤/聚合前查询语义。数据库 schema、`PRAGMA user_version=1`
和每源字节 offset 与 Go `bridge.Store` 完全共用：Go/CLI 建库后 Python 可以
查询和继续 sync，Python 建库后 Go/CLI 也可以直接读取。实现只使用标准库
`sqlite3`，不增加第三方依赖，不改变 NDJSON `v:1`。

## 1. 快速开始

```python
from tracekit_embed.bridge import Store

with Store("./trace.db") as store:
    results = store.sync_dir("./out")
    print("inserted:", sum(item.inserted for item in results))

    for event in store.query(event="http.*", kv="status>=400", limit=20):
        print(event.ts_ns, event.level.wire, event.name, event.kv)

    stats = store.stats()
    print(stats.events, stats.sources, stats.from_ns, stats.to_ns,
          stats.levels, stats.events_by_name)

    for source in store.sources():
        print(source.source, source.offset, source.size, source.line_no)
```

需要原始 NDJSON 行或来源定位时用 `Store.rows(...)`（流式）或
`Store.scan(...)`（只产出 `Event`）：

```python
with Store("./trace.db") as store:
    for row in store.rows(event="queue.*"):
        print(row.source, row.line_no, row.raw)
        print(row.event.name, row.event.kv)
```

可运行示例写入确定性分段并复跑上述路径：

```bash
PYTHONPATH=sdk/python python3 sdk/python/examples/bridge_demo.py \
  --dir /tmp/tracekit-bridge-demo
```

预期输出：

```text
synced=4 inserted=4 duplicates=0 skipped=0
http.*=2
warn+=2 names=http.request,queue.drop
db=/tmp/tracekit-bridge-demo/bridge.db events=4 sources=1 bytes=...
source_offset=... line_no=4
```

完整脚本：[`sdk/python/examples/bridge_demo.py`](../../sdk/python/examples/bridge_demo.py)。

## 2. API

公开入口是子模块 `tracekit_embed.bridge`；`BridgeError` 也同时从包根导出。

| 符号 | 说明 |
| --- | --- |
| `Store(path)` / `Store.open(path)` | 打开或创建数据库；自动创建父目录与 schema，支持 `:memory:` / `file:` URI；用作上下文管理器 |
| `Store.path` / `Store.close()` | 数据库路径 / 关闭（幂等） |
| `Store.sync(source, *, batch_size=512, seek_end=False) -> SyncResult` | 增量导入一个分段 |
| `Store.sync_dir(dir, *, batch_size=512, seek_end=False) -> List[SyncResult]` | 按文件名排导入目录下所有 `*.ndjson` |
| `Store.rows(f=None, **kw) -> Iterator[Row]` | 流式返回 `Row(event, raw, source, line_no)` |
| `Store.scan(f=None, **kw) -> Iterator[Event]` | 流式返回匹配事件 |
| `Store.query(f=None, **kw) -> List[Event]` | 一次性返回匹配事件 |
| `Store.rows_with_stats(f=None, **kw) -> (Iterator[Row], ScanStats)` | 流式行加计数（读取时惰性更新） |
| `Store.scan_with_stats(f=None, **kw) -> (Iterator[Event], ScanStats)` | 流式事件加计数 |
| `Store.query_with_stats(f=None, **kw) -> (List[Event], ScanStats)` | 一次性事件加该趟计数 |
| `Store.sources() -> List[SourceInfo]` | 每个源文件的 offset/size/line_no/updated_ns |
| `Store.stats() -> BridgeStats` | 行数、源数、总字节、时间范围、level/event 计数 |
| `SCHEMA_VERSION` / `DEFAULT_BATCH_SIZE` | `1` / `512`，与 Go 对齐 |

`Store.sync*` 的 `batch_size` 是每条 SQLite 事务的事件数，`seek_end=True`
只对**尚无 ingest 状态**的新源生效（跳过已有内容，随后可从新追加内容继续）。
过滤器 `f` 与 `**kw` 接受 `QueryFilter`、目录/文件参数或同名关键字（如
`event=`、`kv=`、`min_level=`、`since=`、`limit=`），但桥查询忽略
`files`/`dir`/`index`/`skip_bad`，因为 SQLite 库本身就是数据源。

结果数据类均带 `to_dict()`：

- `SyncResult`：`source`、`offset`、`bytes`、`lines`、`inserted`、`duplicates`、
  `skipped`、`oversized`、`truncated`
- `SourceInfo`：`source`、`offset`、`size`、`line_no`、`updated_ns`
- `Row`：`event`、`raw`、`source`、`line_no`
- `BridgeStats`：`path`、`sources`、`events`、`bytes`、`from_ns`、`to_ns`、
  `levels`、`events_by_name`

## 3. Ingest 语义（与 Go 相同）

| 规则 | 行为 |
| --- | --- |
| 只消费完整行 | 末尾未换行的半行不推进持久化 offset，下一轮写完后继续 |
| 事务提交 | 每批 `events` 插入与 `ingest_state` 更新在同一事务；崩溃不会 offset 前进但事件丢失 |
| 幂等 | `UNIQUE(source, line_offset)` + `INSERT OR IGNORE`；重复 sync 不重复入库，命中计入 `duplicates` |
| 轮转/截断 | 新文件名是新源；同一源文件变短时删除该源旧行并从 0 重放，`truncated=True` |
| 坏行/空行/超长 | 坏 JSON 与空行/超长行都推进 offset；坏行与超长行计入 `skipped`（超长行另计 `oversized`），空行只推进 offset；单行上限 8 MiB |
| `seek_end` | 只跳过首次出现的源；已有 offset 的源仍从上次 offset 续读 |
| 并发 | WAL + `busy_timeout=5000`；允许多读者，同一库只应有一个写者进程/实例；每个线程/进程使用独立的 `Store` 句柄（`sqlite3` 连接默认不跨线程共享） |

`lines` 是解码尝试的非空、未超长行数（包含随后解码失败并计入 `skipped` 的坏
行）；空行与超长行不计入 `lines`。`bytes` 是本次实际消费的字节数（只含确认
或跳过的完整行）。

## 4. 查询与排序

`Store.rows/scan/query` 先做 SQL 预过滤（时间窗、`min_level`、精确 `levels`
集合、`trace`/`span`/`parent` 精确匹配，以及不含 `*`/`?`/`[` 的精确事件名），
再对 `raw` 解码并调用与 NDJSON `Reader` 完全相同的 `QueryFilter.match`
（事件名 glob、精确 `levels`、全部 `kv` 操作符）。精确事件名与 `levels` 走
现有 `event`/`level` 索引，glob 仍由解码后的 matcher 处理。因此：

- 时间边界含端点；`limit` 在命中数达到后停止；
- `!=`/`!~` 对缺失字段的语义、时长数值比较等与 NDJSON 查询一致；
- 排序固定为 `(ts_ns, id)`，与 NDJSON 的“文件名 + 行顺序”不同；
- `raw` 可直接作为 NDJSON 行输出；`source`/`line_no` 用于定位原始分段。

```python
from tracekit_embed import QueryFilter
from tracekit_embed.bridge import Store

with Store("./trace.db") as store:
    warn = store.query(QueryFilter(min_level="warn", event="queue.*"))
    dropped = store.query(kv=["len>=64", "queue=inbound"])
```

`sync` 跳过的坏行不在库中；若数据库被外部改坏导致 `raw` 无法解码，查询会抛
带 `source:line` 的 `QueryError`。`*_with_stats` 返回的 `ScanStats` 与 NDJSON
`Reader` 同字段：`files`/`index_skipped`/`skipped` 恒为 0（桥无分段文件且坏行在
ingest 阶段已跳过），`lines` 为 SQL 候选行解码数（精确事件/级别下推会减少），
`bad_lines` 为解码失败数，`matched` 为交付命中数；流式版本在消费时更新，提前
停止或出错时保留已累计计数。

## 5. 与 Go / CLI 互操作

两边读写同一个 SQLite 文件（schema v1）：

```bash
# Python 写入历史库
PYTHONPATH=sdk/python python3 sdk/python/examples/bridge_demo.py \
  --dir /tmp/tracekit-bridge-demo

# Go CLI 直接查询同一数据库
go run ./cmd/tracekit bridge info  --db /tmp/tracekit-bridge-demo/bridge.db
go run ./cmd/tracekit bridge stats --db /tmp/tracekit-bridge-demo/bridge.db --by event
go run ./cmd/tracekit bridge query --db /tmp/tracekit-bridge-demo/bridge.db \
  --event 'http.*' --level warn

# 反过来：Go/CLI 建库并 sync 后，Python Store 直接打开查询
go run ./cmd/tracekit bridge sync --db /tmp/tracekit-go.db --dir /tmp/tracekit-demo/out
```

命令行版本与 Go 建库字段见 [SQLite 历史桥](../p5-bridge.md) 与
[CLI API 参考](../api-reference/cli.md#5-bridge)。仓库根目录的
`TestPythonBridgeInterop` 在两个方向都执行“建库 → 另一端查询 → 另一端继续
sync → 第一端复核”，确保 schema 与 ingest 状态没有分叉。

## 6. 错误与生命周期

| 异常 | 场景 |
| --- | --- |
| `BridgeError` | 空路径、打开/建目录失败、schema 版本高于 `SCHEMA_VERSION`、源文件不存在、SQLite 读写失败、对已关闭 `Store` 操作 |
| `QueryError` | 查询过滤器非法、库中 `raw` 无法解码 |

`BridgeError` 是 `TracekitError` 与 `RuntimeError` 的子类；`QueryError` 仍是
`TracekitError` 与 `ValueError` 子类。`Store.close()` 幂等，关闭后任何
sync/query/stats/sources 都抛 `BridgeError`。打开时会拒绝 `user_version > 1`
的库且不修改它，避免旧版 SDK 写坏新 schema。

## 7. 基准

可复现脚本同时测冷 ingest 与预热后的查询：

```bash
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_bridge.py --runs 5
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_bridge.py --quick --json
```

默认 20k 事件 / 5 轮，`--quick` 为 2k 事件 / 1 轮；场景包括 `ingest-sync`、
`query-all`、`query-filtered`（glob + `min_level`）、`query-exact`（精确事件
下推）、`query-levels`（精确级别集合下推）、`query-limit100`、`stats`，以及
上述五种查询各自的 `-stats` 变体（调用 `query_with_stats` 并校验候选行
`lines` 与命中 `matched`）。`--json` 输出单一 JSON 文档（进度写 stderr），
精确 schema 由 `test_bench_json_contract.py` 锁定；实测数字、Go 对照与 T-49
`QueryWithStats`/`query_with_stats` 的同档结论见
[`docs/benchmarks.md`](../benchmarks.md) §32、§34。绝对耗时只作趋势数据，
不进入 10% 门禁或 `baseline.json`。

## 8. 验证

```bash
PYTHONPATH=sdk/python python3 -m unittest sdk/python/tests/test_bridge.py -v
PYTHONPATH=sdk/python python3 -m unittest \
  sdk/python/tests/test_bench_json_contract.py -v
go test . -run TestPythonBridgeInterop -count=1
./scripts/verify-python-sdk.sh
```

Python 单测覆盖幂等/增量/重开、半行等待、坏行/空行/超长行、截断重放、
`sync_dir` 排序与 `seek_end`、重复行计数、过滤器（含精确事件/级别下推）与
NDJSON 一致性、`(ts_ns,id)` 排序、`raw/source/line_no`、stats/sources、
共享 schema/WAL、新版本拒绝、关闭错误、可运行示例与桥基准 JSON 契约。

## 9. 分组计数（T-62 追加）

> 2026-12-20 追加；§1–§8 的编号与正文不变。§2 的 API 表由本节补上
> `Store.group_counts`。

`Store.group_counts(by="event")` 与 Go `bridge.Store.GroupCounts`、CLI
`tracekit bridge stats --by` 共用同一维度集合：

| 维度 | 行为 |
| --- | --- |
| `level` / `event` | 返回与 `Store.stats()` 的 `levels`/`events_by_name` 相同的映射 |
| `span` / `trace` / `parent` | 键是 `0x` 规范化 id（零 id 为 `0`），直接取自入库列 |
| `kv:KEY` | 逐行解码 `kv` 后用与 `query --agg --group-by` 相同的渲染规则，缺键归入 `(missing)` |
| `none` / `""` | 返回 `None`，表示“不输出分组行” |
| 其它取值 | 抛 `BridgeError`，文案列出完整维度集合 |

```python
from tracekit_embed.bridge import Store

with Store("./trace.db") as store:
    print(store.group_counts("kv:queue"))   # {'inbound': 2, '(missing)': 1}
    print(store.group_counts("parent"))     # {'0': 1, '0x2': 3}
    assert store.group_counts("none") is None
```

数字字面量在两侧都保留：Python 的 `_RawInt`/`_RawFloat` 与 Go 的
`json.Number` 让 `1.50` 这类值渲染成同一字符串，因此跨语言分组键逐字节一致。
`normalize_group_dimension` 与 `GROUP_DIMENSIONS` 也在模块顶层导出，便于调用方
在本地校验参数而不必触发一次查询。

验证命令：

```bash
PYTHONPATH=sdk/python python3 -m unittest tests.test_bridge_group_counts -v
go test . -run 'TestPythonBridgeGroupCountsParity|TestBridgeGroupCountsGoMatchesExpected' -count=1 -v
```

## 10. 聚合（T-63 追加）

> 2026-12-20 追加；§1–§9 的编号与正文不变。§4 的查询入口与 §9 的分组计数
> 由本节补充聚合方法。

T-62 让 Python 桥的 `group_counts` 与 Go/CLI 对齐，但桥侧只能出计数。T-63 补
两条聚合入口，模式和字段语义与 `tracekit_embed.aggregate`/
`aggregate_groups`、`query --agg` 以及 Go `bridge.Store` 一致：

```python
from tracekit_embed.bridge import Store

with Store("./trace.db") as store:
    # 不分组：sum/avg/p50/p90/p95/p99/count
    total, stats = store.aggregate(event="http.*", mode="sum", field="dur")
    print(total.value, total.events, total.samples, total.skipped)
    print(stats.lines, stats.matched)     # files/index_skipped 恒为 0

    # 分组：level/event/trace/span/parent/kv:KEY
    rows, stats = store.aggregate_groups(mode="p95", field="dur",
                                         group_by="kv:queue", top=5)
    for row in rows:
        print(row.group, row.value, row.events)
```

| 入口 | 返回 | 说明 |
| --- | --- | --- |
| `Store.aggregate(f=None, mode="count", field="dur", **filters)` | `(AggResult, ScanStats)` | 不分组的单行汇总 |
| `Store.aggregate_groups(f=None, mode="count", field="dur", group_by="event", top=0, **filters)` | `(List[AggResult], ScanStats)` | 分组汇总，value 降序、组名升序 |
| `AGG_MODES` | `"count|sum|avg|p50|p90|p95|p99"` | 与 Go `bridge.AggModes` 同一集合 |
| `normalize_aggregate_mode(mode)` / `normalize_aggregate_group_by(dim)` | 规范化拼写 | 非法值抛 `BridgeError` |

过滤参数与 `Store.rows`/`query` 相同（`event`、`level`、`since`/`until`、
`trace`/`span`/`parent`、`kv`、`limit`），因此桥侧聚合与 NDJSON
`aggregate` 对同一批事件给出同一行。`AggResult` 直接复用
`tracekit_embed._read.AggResult`，`to_dict()`/`to_json()` 与 CLI 的
`query --agg` 行同形；`count` 模式把 `field` 留空。

分组键与 §9 的 `group_counts` 使用同一个 `_group_key` 渲染器：id 走
`_wire_id`，`kv:KEY` 走 `_format_kv_value`（缺键 `(missing)`，数字字面量保留），
所以 `aggregate_groups(..., group_by="kv:queue")` 的键与
`group_counts("kv:queue")`、`query --agg --group-by kv:queue` 逐字节一致。

验证命令：

```bash
PYTHONPATH=sdk/python python3 -m unittest tests.test_bridge_aggregate -v
go test . -run 'TestPythonBridgeAggregateParity|TestBridgeAggregateGoMatchesExpected' -count=1 -v
```

## 11. 保留与清理（T-64 追加）

> 2026-12-20 追加；§1–§10 的编号与正文不变。§3 的写入入口与 §10 的聚合由
> 本节补一条写路径：保留策略。

T-63 之前 Python 侧要执行保留策略只能 `store.conn.execute("DELETE ...")`
再 `VACUUM`，或者绕到 `sqlite3` 命令行。T-64 增加 `Store.prune`，谓词、计数与
`ingest_state` 策略与 Go `bridge.Store.Prune`、CLI `tracekit bridge prune`
完全一致：

```python
from tracekit_embed.bridge import Store

with Store("./trace.db") as store:
    # 先预演：计数与真实执行一致，数据库不变
    plan = store.prune(before="2026-11-20", dry_run=True)
    print(plan.events_deleted, plan.events_before, plan.events_after)

    # 保留最近 30 天并回收磁盘
    result = store.prune(before_ns=now_ns - 30 * 86400 * 10**9, vacuum=True)
    print(result.to_dict())

    # 只清某个已删除分段的历史，并清掉它的 ingest_state 行
    store.prune(sources=["/var/log/tracekit/old.ndjson"],
                drop_empty_sources=True)
```

| 参数 | 类型 | 说明 |
| --- | --- | --- |
| `before_ns` | `Optional[int]`，默认 `None` | 删除 `ts_ns < before_ns` 的事件（纳秒，严格小于）；`None` 表示未设置，`0` 是真实的纪元边界 |
| `before` | 任意 `parse_time` 接受的值 | `before_ns` 的便捷形式：RFC3339/date/unix/`datetime`/相对时长 |
| `sources` | `Sequence[str]` | 只删这些 source 的事件；未知或空串抛 `BridgeError` |
| `drop_empty_sources` | `bool` | 顺带删除已无事件的 `ingest_state` 行 |
| `vacuum` | `bool` | 删除提交后执行 `VACUUM` |
| `dry_run` | `bool` | 只计数，不改数据 |

返回 `PruneResult`，字段为 `events_deleted`/`events_before`/`events_after`/
`sources_deleted`/`sources_before`/`sources_after`/`vacuumed`/`dry_run`，
`to_dict()` 用同名 snake_case 键。

语义与 Go 侧逐条对应：

- **时间界严格小于**：`ts_ns == before_ns` 的事件保留。
- **默认保留 `ingest_state`**：offset 不变，所以下一次 `sync` 不会重读保留的
  历史，也不会把删掉的行重新灌回来。
- **`drop_empty_sources` 才清 source 行**：只删已经没有事件的 source。
- **`vacuum` 在 `COMMIT` 之后执行**：`VACUUM` 不能在事务里跑；失败会抛
  `BridgeError`，但删除已经提交。
- **`before_ns` 与 `before` 互斥**：同时给抛 `BridgeError`。
- **`before_ns=None` 才是“无时间界”**：`before_ns=0` 会删掉纪元之前的事件（即
  0 行），不会退化成“不设界”。旧写法若用 `0` 当默认值，
  `prune(before_ns=0, sources=[...])` 会删掉整个分段。
- **三者全空抛 `BridgeError`**：破坏性操作不接受“什么都不指定”。
- **走写路径**：内部用 `BEGIN IMMEDIATE`，仍受“同一数据库只跑一个写者”约束。

验证命令追加：

```bash
PYTHONPATH=sdk/python python3 -m unittest tests.test_bridge_prune -v
go test . -run 'TestPrune' -count=1 -v
```

细节、CLI 与基准见 [SQLite 桥 §13](../p5-bridge.md) 与
[CLI 参考 §12](../api-reference/cli.md)。

## 12. 组合保留计数修正（T-65 追加）

> 2026-12-21 追加；§1–§11 的编号与正文不变。§11 的 `drop_empty_sources` 与
> `dry_run` 组合计数由本节补齐。

T-65 修复 Python `Store.prune` 与 Go `bridge.Store.Prune` 共有的计数顺序问题：
当同一个 pass 同时删除事件（`before_ns`/`before`/`sources`）并设置
`drop_empty_sources=True` 时，dry-run 现在会把本 pass 刚清空的 source 计入
`sources_deleted` 与 `sources_after`，与随后真实执行的计数逐项一致，且 dry-run
仍不修改数据库。真实执行在事件 `DELETE` 之后、同一事务内统计并删除空
`ingest_state` 行，再回填 `sources_after`。

```python
with Store("./trace.db") as store:
    dry = store.prune(before_ns=3000, drop_empty_sources=True, dry_run=True)
    print(dry.events_deleted, dry.sources_deleted, dry.sources_after)
    # 两个 source、较早的那个被清空时: 2 1 1；数据库仍保留 2 个 source

    real = store.prune(before_ns=3000, drop_empty_sources=True)
    # real 的 events/source 计数与 dry 逐项相同，实际只剩仍有事件的 source
    print(real.to_dict())
```

边界语义不变：

- 已有空 source 与本 pass 新清空的 source 都计入 `sources_deleted`。
- 显式纪元界 `before_ns=0` 加 `drop_empty_sources=True` 只清理原本就空的 source，
  不会删除仍有事件的 source。
- 只给 `drop_empty_sources=True` 时仍只清理已无事件的 source。
- `PruneResult` 八字段与 `to_dict()` 键名、`BridgeError` 文案、单写者
  `BEGIN IMMEDIATE` 与 `vacuum` 提交后执行均不变。

验证命令追加：

```bash
PYTHONPATH=sdk/python python3 -m unittest tests.test_bridge_prune -v
go test . -run 'TestPruneDryRunCountersAreSharedAcrossLanguages|TestT65PruneDropEmptyCombinedGoPythonParity' -count=1 -v
```

细节与契约见 [SQLite 桥 §14](../p5-bridge.md) 与
[契约矩阵 §16](../contract-matrix.md)。
