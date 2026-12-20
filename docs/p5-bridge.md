# P5 · NDJSON → SQLite 历史桥

> 分支：`p5-bridge`　基线：`main`（T-01..T-04 + P1/P2）

NDJSON 分段适合 `tail -f` 实时观察，但跨天保留、按级别/事件/时间做即席查询
需要索引。本任务新增 `bridge` 包与 `tracekit bridge` 子命令，把分段**增量、
幂等**地落入 SQLite，同时保持查询语义与 NDJSON 路径完全一致。

## 1. 交付物

| 交付 | 位置 | 说明 |
| --- | --- | --- |
| ingest/query 实现 | [`bridge/store.go`](../bridge/store.go) | offset 事务、schema、批量插入、历史查询 |
| CLI | [`cmd/tracekit/bridge.go`](../cmd/tracekit/bridge.go) | `sync / query / stats / info` |
| 测试 | [`bridge/store_test.go`](../bridge/store_test.go)、[`cmd/tracekit/bridge_test.go`](../cmd/tracekit/bridge_test.go)、[Python `test_bridge.py`](../sdk/python/tests/test_bridge.py) | 幂等、半行、坏行、截断、过滤、watch；Go/Python 双向互操作见根目录 `python_bridge_test.go` |
| 基准 | [`bridge/bench_test.go`](../bridge/bench_test.go) | 冷 ingest、全量/过滤查询 |
| 数据 | [`docs/benchmarks.md`](benchmarks.md) §6 | 实测吞吐、磁盘占用 |

## 2. 为什么是 SQLite

- 单文件、零运维、WAL 支持“一写多读”，适合边 ingest 边查询。
- 有 `INTEGER` 时间戳与多列索引，历史查询不需要每次全量扫 NDJSON。
- 纯 Go 驱动 `modernc.org/sqlite`（无 cgo），交叉编译与静态二进制不受影响。

**依赖例外（D1）**：tracekit 的核心库与 SDK 仍只依赖 stdlib；只有 `bridge`
与 `cmd/tracekit` 引用 SQLite 驱动。按 Go 的模块图裁剪，嵌入 tracekit 的服务
不会被拉入该依赖；`go.mod` 中它是唯一直接依赖，理由记录于此。

## 3. 使用

```bash
go build -o tracekit ./cmd/tracekit
```

### 3.1 一次性补齐

```bash
tracekit bridge sync --db ./trace.db --dir /var/log/tracekit
```

输出每个源文件的增量结果：

```text
/var/log/tracekit/tracekit-01797021533474562776-000000.ndjson \
  inserted=74 duplicates=0 skipped=0 oversized=0 offset=17925 new_bytes=17925 truncated=false
```

- `inserted`：本次真正写入的行；`duplicates`：`UNIQUE` 兜底命中的行。
- `skipped`：坏 JSON / 空行；`oversized`：超过 8 MiB 的行。
- `offset`：该源已确认的字节偏移；`truncated`：检测到文件变短并重放。
- `--json` 输出 `bridge.SyncResult`（每文件一行）；`--quiet` 只打印有变化的文件。

### 3.2 持续跟随（sidecar）

```bash
tracekit bridge sync --db /var/lib/tracekit/trace.db \
  --dir /var/log/tracekit --watch --interval 250ms --quiet
```

systemd 示例：

```ini
[Unit]
Description=tracekit NDJSON -> SQLite bridge
After=network.target

[Service]
ExecStart=/usr/local/bin/tracekit bridge sync \
  --db /var/lib/tracekit/trace.db --dir /var/log/tracekit --watch --quiet
Restart=always
RestartSec=2s

[Install]
WantedBy=multi-user.target
```

`--watch` 每轮重新 glob `*.ndjson`：新建分段自动加入，文件增长按 offset 续读，
不依赖 inotify。

### 3.3 只关心新数据

```bash
tracekit bridge sync --db ./trace.db --dir ./out --from end --watch
```

`--from end` 只对**首次出现**的源生效（做一次补历史后切到 `--watch` 时也可用）。
已有 offset 的源继续从上次位置读。

### 3.4 查询与统计

```bash
tracekit bridge query --db ./trace.db --last 2h --event 'fwd.*' --kv 'len>=64'
tracekit bridge query --db ./trace.db --trace 0x9f2c01ac --limit 50
tracekit bridge query --db ./trace.db --level warn --format table  # 与 query 同格式
tracekit bridge query --db ./trace.db --level error --raw      # 原始 NDJSON 行
tracekit bridge stats --db ./trace.db --by event --top 10
tracekit bridge stats --db ./trace.db --json --by level
tracekit bridge info  --db ./trace.db                          # 每个源文件的状态
```

过滤参数与 `tracekit query` 完全一致：`--trace/--span/--parent/--event/--kv/
--since/--until/--last/--level`，见 [p1](p1-query-extras.md) 与
[p2](p2-query-hardening.md)。输出默认是重新编码的 JSONL；`--format` 支持与
`query --format` 相同的 `jsonl`/`json-array`/`csv`/`text`/`table`/`logfmt` 及别名
（`json`/`ndjson`/`array`/`json-arr`），同一批事件与 `query` 逐字节一致，空结果也
输出表头或 `[]`。`--raw` 输出入库时的原始 NDJSON 行，不能与显式 `--format`
同时使用；格式校验在打开数据库前完成，失败时退出码 `1` 且 stdout 为空。

### 3.5 Python SDK 等价入口

T-47 起 Python 也可直接读写同一 SQLite 文件（仅标准库 `sqlite3`）：

```python
from tracekit_embed.bridge import Store

with Store("./trace.db") as store:
    results = store.sync_dir("./out")          # 增量/幂等，或 sync(path, seek_end=True)
    for row in store.rows(event="fwd.*", kv="len>=64", limit=20):
        print(row.source, row.line_no, row.raw)
    print(store.stats().to_dict())
    print(store.sources())
```

`sync`/`sync_dir`、`rows`/`scan`/`query`、`sources`、`stats` 与 Go 的
`Sync`/`SyncDir`、`Query`、`Sources`、`Stats` 同义；`query_with_stats` /
`scan_with_stats` / `rows_with_stats` 对应 Go `QueryWithStats` 并返回同一
`ScanStats` 计数。`QueryFilter` 参数完全相同，`raw`/`source`/`line_no`
可用于定位原始分段。示例
[`sdk/python/examples/bridge_demo.py`](../sdk/python/examples/bridge_demo.py) 可
直接运行：

```bash
PYTHONPATH=sdk/python python3 sdk/python/examples/bridge_demo.py --dir /tmp/tracekit-bridge-demo
go run ./cmd/tracekit bridge stats --db /tmp/tracekit-bridge-demo/bridge.db --by event
```

完整语义、错误（`BridgeError`）与互操作验证见
[Python SDK：SQLite 历史桥](python-sdk/bridge.md)。

## 4. 数据模型

```sql
CREATE TABLE events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ts_ns INTEGER NOT NULL,
  level INTEGER NOT NULL,
  level_name TEXT NOT NULL,
  trace TEXT NOT NULL,          -- 0x.. 或 "0"
  span TEXT NOT NULL,
  parent TEXT NOT NULL,
  event TEXT NOT NULL,
  kv TEXT NOT NULL,             -- JSON 文本
  raw TEXT NOT NULL,            -- 原始 NDJSON 行
  source TEXT NOT NULL,         -- 绝对路径
  line_offset INTEGER NOT NULL, -- 行首字节偏移
  line_no INTEGER NOT NULL,
  ingested_ns INTEGER NOT NULL,
  UNIQUE(source, line_offset)
);
CREATE INDEX events_ts ON events(ts_ns);
CREATE INDEX events_level_ts ON events(level, ts_ns);
CREATE INDEX events_event_ts ON events(event, ts_ns);
CREATE INDEX events_trace ON events(trace);
CREATE INDEX events_span ON events(span);

CREATE TABLE ingest_state (
  source TEXT PRIMARY KEY,
  offset INTEGER NOT NULL,
  size INTEGER NOT NULL,
  line_no INTEGER NOT NULL,
  updated_ns INTEGER NOT NULL
);
```

`PRAGMA user_version = 1`；打开时若发现更高版本会拒绝运行，避免旧二进制写坏新库。
WAL、`busy_timeout=5000`、`synchronous=NORMAL`、`foreign_keys=ON` 在 `Open`
时设置，`SetMaxOpenConns(1)` 让 ingest 串行化。

## 5. ingest 语义

1. **只消费完整行**：读取到 EOF 但没有换行时，不推进持久化 offset，等下一轮。
   live writer 写一半的行不会被解码。
2. **偏移与数据同事务**：每批事件 `INSERT` 与 `ingest_state` 更新在同一个
   SQLite 事务提交。崩溃最多丢弃当前批，不会出现“offset 前进但事件没落库”。
3. **幂等**：`UNIQUE(source, line_offset)` + `INSERT OR IGNORE`；重复 sync 为
   0 插入，`duplicates` 可观测。
4. **轮转即新源**：分段文件名不同即不同 source，各自维护 offset；删除旧文件
   不会影响其它源。
5. **截断检测**：若当前文件大小小于已记录 offset，视为文件被替换/截断，删除该
   source 的旧行并从 0 重放（`truncated=true`）。
6. **坏行不阻塞**：非法 JSON 计入 `skipped`，超长行计入 `oversized`，两者都推进
   offset，避免永久卡在同一行；`--skip-bad` 对桥不适用（桥始终跳过）。
7. **原子可见性**：查询只看到已提交批次；WAL 允许查询进程在 ingest 时读取。

## 6. 查询语义

`Store.Query` 分两步：

1. SQL 预过滤：`ts_ns` 范围、`level >= ?`、精确 `Levels` 集合
   （`level IN (...)`）、`trace/span/parent` 精确匹配与不含 glob 元字符
   （`*`/`?`/`[`）的精确事件名（`event = ?`），`ORDER BY ts_ns, id`；
2. 解码 `raw` 后调用 `tracekit.MatchEvent`，应用 event glob、精确集合/级别与
   全部 `--kv` 操作符（`!=`、`~`、数值/时长比较、存在性）。

`event`/`level` 的现有索引因此可直接服务精确过滤；glob 模式仍留在解码后的
`MatchEvent` 路径，保证与 NDJSON 查询结果一致。Go `Store.QueryWithStats`
（T-49）与 Python `rows_with_stats`/`scan_with_stats`/`query_with_stats` 返回同一
套 `ScanStats` 计数；`tracekit bridge query --stats` 把 `files=0`、
`index_skipped=0`、`skipped=0` 与候选行/解码失败/命中数写到 stderr，stdout 不变。

因此与 NDJSON 查询的行为一致：时间边界含端点、`Limit` 在命中后停止、缺失字段
的 `!=`/`!~` 语义相同。差异只有两点：

- 输出顺序固定为 `ts_ns, id`（NDJSON 是文件内顺序，跨文件按文件名）；
- 只包含成功解码并入库的行（坏行在 ingest 阶段已丢弃）。

Python `tracekit_embed.bridge.Store`（T-47）复用同一 schema、offset 与查询
语义；两侧可同时指向同一数据库文件（遵守单写者约束），Go/Python
`stats` 与 `sources` 字段一致。

## 7. 运维

- **备份**：`sqlite3 trace.db ".backup '/backup/trace.db'"` 或在只读时刻执行
  `VACUUM INTO '/backup/trace-YYYYMMDD.db'`；不要在 ingest 时直接 `cp`（WAL）。
- **保留策略**：按时间删除后 `VACUUM`，`ingest_state` 不动，因此历史文件不会
  被重新灌回：

  ```sql
  DELETE FROM events WHERE ts_ns < (unixepoch('now') - 30*86400) * 1000000000;
  VACUUM;
  ```

  只增不删时，磁盘约 **557 B/事件**（含 raw、kv 副本与 5 个索引）。
  T-64 起同样的策略有内建入口，不必再手写 SQL：
  `tracekit bridge prune --db ./trace.db --keep 720h --vacuum`，或 SDK 的
  `Store.Prune`/`Store.prune`。见 [§13 保留与清理](#13-保留与清理t-64-追加)。
- **清理已删除分段**：`info` 会保留历史 source 行；可手工清理：

  ```sql
  DELETE FROM ingest_state WHERE source NOT IN (SELECT DISTINCT source FROM events);
  ```

  T-64 起用 `tracekit bridge prune --db ./trace.db --drop-empty-sources` 完成
  同一件事（只删已无事件的 source 行，仍有事件的分段 offset 保留）。

- **并发**：同一数据库只跑一个 `sync` 进程；多个 `query/stats` 可并行。
  SQLite 不适合 NFS/网络盘，桥目录应放本地盘。
- **权限**：数据库目录需对 bridge 用户可写；分段目录只需读。

## 8. 性能

20k 条（5.9 MiB）冷 ingest 约 0.56–0.57 s（≈35k events/s）；读回全部约 4.3 µs/条；
带 `level>=warn` 索引预过滤时 2k 命中约 12 ms。T-48 将精确事件名与精确
`Levels` 也下推到同一 SQL 路径（Go/Python 一致），Python 桥基准见
`bench_bridge.py`；T-50 的 Go 固定负载与 CLI `bridge query --stats` 端到端
基准见 [`docs/benchmarks.md`](benchmarks.md) §33；T-51 补齐 Go 固定负载与
Python `bench_bridge.py` 的 plain/`*_with_stats` 对照，见 §34；T-52 补齐
`bridge query --format` 六种格式的 CLI 端到端对照，见 §35。完整表格、
batch 调优与磁盘占用见 [`docs/benchmarks.md`](benchmarks.md) §6 与 §32。

## 9. 测试

| 测试 | 覆盖 |
| --- | --- |
| `TestSyncIdempotentAndIncremental` | 重复 sync、追加、关闭重开后的 offset |
| `TestSyncWaitsForCompleteLine` | 半行等待换行后再入库 |
| `TestSyncSkipsBadAndOversizedLines` | 坏 JSON、超长行、不重试 |
| `TestSyncTruncationResetsSource` | 文件变短重放 |
| `TestSyncDirAndSeekEnd` | 目录 glob、忽略非 ndjson、`--from end` |
| `TestQueryFiltersMatchNDJSONSemantics` | level/event/glob/kv/since/limit/顺序/raw |
| `TestQueryWithStatsCountsCandidatesMatchesAndLimit` | 候选行/命中/下推/limit/空结果/回调错误/坏 raw 计数 |
| `TestStats` / `TestOpenCreatesParentDir` | 聚合与自动建目录 |
| `TestBridgeSyncQueryStatsInfo` | CLI 全链路 |
| `TestBridgeQueryStatsMatchesQueryStdout` | CLI `bridge query --stats` stdout 不变与各过滤模式计数 |
| `TestBridgeQueryFormatsMatchQueryOutput` | CLI `bridge query --format` 六种格式/空结果与 `query` 逐字节一致、别名与默认值、`--raw` 保留原始行、冲突校验与格式化 `--stats` |
| `TestBridgeWatchFollowsAppends` | `--watch` 跟随追加并可取消 |
| `TestBridgeRequiresFlags` | 缺参数/未知子命令报错 |
| `TestPruneBeforeBoundIsStrict` / `TestPruneDryRunChangesNothing` | 严格时间边界、dry-run 与真实执行计数一致且不改数据 |
| `TestPruneSourceFilterAndUnknownSource` | 按 source 限制删除；未知/空 source 报错 |
| `TestPruneKeepsOffsetsSoResyncDoesNotResurrect` | 保留 `ingest_state`，重新 sync 不回灌已删行 |
| `TestPruneDropEmptySourcesAndVacuum` / `TestPruneRejectsEmptyAndNegativeOptions` | 清理空 source、VACUUM、拒绝空/负参数 |
| `TestBridgePruneDeletesOldEvents` / `TestBridgePruneDryRunAndJSON` | CLI `bridge prune` 计数、`--dry-run`、`--json` |
| `TestBridgePruneSourceDropEmptyAndVacuum` / `TestBridgePruneValidationFailsBeforeOpening` / `TestBridgePruneHelpListsSubcommand` | CLI source/清空/VACUUM、参数在开库前失败、帮助文本 |
| `TestPruneDryRunCountersAreSharedAcrossLanguages` / `TestPruneRealRunAgreesWithPython` | Go 与 Python 对同一库的 dry-run 计数与真实保留行一致 |
| `test_bridge_prune.py`（Python 8 例） | `Store.prune` 边界、dry-run、绝对时间、source、offset、清空+VACUUM、参数校验、JSON 字段名 |
| `TestPythonBridgeInterop`（根目录 `python_bridge_test.go`） | Go/Python 双向建库、查询、续 sync 与 stats/sources 一致性 |

## 10. 限制与后续

- 不压缩 `raw`；如磁盘敏感，可只保留 `raw` 而不存 `kv` 文本（需要改 schema v2）。
- `kv` 过滤在 Go 侧执行，未下推为 SQLite JSON1 表达式；索引只覆盖时间/级别/
  事件名/span/trace。
- 单写者模型，不支持多 bridge 进程写同一库；跨机汇总留给后续 exporter/远端库。
- 不做去重合并：同一条事件若出现在两个分段（例如手工复制文件），会按 source
  各存一份。
- schema 升级目前只有 v1，未来变更需写迁移并提升 `user_version`；Go 与 Python
  两侧都拒绝 `user_version > 1` 的库。Python 桥同样不压缩 `raw`、不把 `kv`
  下推为 SQLite JSON1 表达式，`kv` 过滤在解码后应用同一套 `QueryFilter.match`。

## 11. 分组维度（T-62 追加）

> 2026-12-20 追加；§1–§10 的编号与正文不变。§6 的查询语义与 §9 的测试清单
> 由本节补充分组维度说明。

`bridge stats --by` 原先只接受 `level|event|none`。T-61 已把 NDJSON
`tracekit stats --by` 对齐到 `query --agg --group-by` 的维度集合，T-62 让桥侧
跟上，因此同一批事件的两种汇总可以逐键对照：

| 维度 | Go `Store.GroupCounts` | Python `Store.group_counts` | CLI |
| --- | --- | --- | --- |
| `level` | `level_name` 列 `GROUP BY` | 同 | `level` 行 |
| `event` | `event` 列 `GROUP BY` | 同 | `event` 行 |
| `span`/`trace`/`parent` | 索引列 `GROUP BY`（列内已是 `0x` wire 拼写） | 同 | `<dim>` 行 |
| `kv:KEY` | 解码 `kv` 列后 `agg.KVGroupKey`，缺键 `(missing)` | `_format_kv_value`（同一套渲染规则） | `kv:KEY` 行 |
| `none`/省略 | 返回 `nil` | 返回 `None` | 不输出分组行 |

id 列存的是 `tkwire.FormatID` 的结果（`0` 或 `0x…`），所以 `span`/`trace`/
`parent` 不需要重新格式化；`kv` 列存的是紧凑 JSON，Go 侧用
`json.Decoder` + `UseNumber` 保留数字字面量，Python 侧用 `_RawInt`/`_RawFloat`
同等保留，两侧渲染因此逐字节一致。

非法维度在打开数据库之前失败：Go 返回 `unknown group dimension`，Python 抛
`BridgeError`，两者都列出完整维度集合。`--top` 仍只影响输出行数，不影响
计数。

验证命令：

```bash
go test ./cmd/tracekit -run 'TestBridgeStatsBy|TestBridgeStatsRejectsUnknownBy' -count=1 -v
go test ./bridge -run 'TestGroupCounts|TestNormalizeGroupDimension' -count=1 -v
go test . -run 'TestBridgeGroupCountsGoMatchesExpected|TestPythonBridgeGroupCountsParity' -count=1 -v
(cd sdk/python && python3 -m unittest tests.test_bridge_group_counts -v)
```

## 12. 聚合（T-63 追加）

> 2026-12-20 追加；§1–§11 的编号与正文不变。§6 的查询语义与 §11 的分组维度
> 由本节补充聚合入口。

T-62 让 `bridge stats --by` 与 NDJSON `stats --by` 对齐，但桥侧只能出计数。
要算 `sum dur`、`avg` 或 `p95`，调用方原先必须先导出再交给
`tracekit query --agg`。T-63 在 Go/Python 桥和 CLI 上补同一套聚合：

| 入口 | 形态 | 说明 |
| --- | --- | --- |
| Go `Store.Aggregate(f, mode, field)` | `(AggResult, ScanStats, error)` | 不分组的单行汇总 |
| Go `Store.AggregateGroups(f, mode, field, groupBy, top)` | `([]AggResult, ScanStats, error)` | 分组汇总，value 降序、组名升序 |
| Python `Store.aggregate(f=None, mode="count", field="dur", **filters)` | `(AggResult, ScanStats)` | 与 Go 同模式、同字段语义 |
| Python `Store.aggregate_groups(...)` | `(List[AggResult], ScanStats)` | 与 Go 同分组维度与排序 |
| CLI `bridge query --agg ...` | stdout 汇总行 | 复用 `query --agg` 的六个格式化器 |

模式集合固定为 `count|sum|avg|p50|p90|p95|p99`（`bridge.AggModes`、
Python `AGG_MODES`），与 `query --agg`、Go/Python SDK 的聚合入口一致。
`AggResult` 的 JSON 形状与 `query --agg` 的行相同：
`agg`/`field`/`group_by`/`group`/`events`/`samples`/`skipped`/`value`；
`count` 模式把 `field` 留空。

聚合走与 `bridge query` 完全相同的行路径：SQL 侧仍只下推时间窗、级别、
精确事件名与 id/`levels`，`kv` 过滤与 glob 在解码后由 `tracekit.MatchEvent`
判定，`f.Limit` 在命中数达到上限时停止。因此同一批事件的
`bridge query --agg` 与 `query --agg` 的汇总行逐字节一致，桥侧不需要另一套
匹配实现。

分组键复用 `internal/agg`：`level`/`event`/`trace`/`span`/`parent` 由事件字段
渲染（id 走 `tkwire.FormatID`），`kv:KEY` 走 `agg.KVGroupKey`（缺键
`(missing)`，数字保留字面量）。这与 `stats --by`、`query --agg --group-by`
是同一个渲染器，所以三方键逐字节一致。Python 侧对应 `_group_key`，同一套规则。

非法参数在打开数据库之前失败：未知模式、空字段、空/未知分组维度、
`kv:` 缺键、负 `--top` 均报错且 stdout 为空；Python 抛 `BridgeError`。

聚合的 `ScanStats` 与行路径同义：`files`/`index_skipped` 恒为 `0`（桥不扫描
分段），`lines` 是 SQL 候选行解码数，`bad_lines` 是库内无法解码的 raw 行，
`matched` 是交给聚合的行数。

验证命令：

```bash
go test ./bridge -run 'TestAggregate' -count=1 -v
go test ./cmd/tracekit -run 'TestBridgeQueryAggregate' -count=1 -v
go test . -run 'TestBridgeAggregate|TestPythonBridgeAggregateParity' -count=1 -v
(cd sdk/python && python3 -m unittest tests.test_bridge_aggregate -v)
```

## 13. 保留与清理（T-64 追加）

> 2026-12-20 追加；§1–§12 的编号与正文不变。§7 的“保留策略/清理已删除分段”
> 两条手工 SQL 由本节补上等价的内建入口。

§7 一直把保留策略写成手写 SQL（`DELETE FROM events WHERE ts_ns < …` + `VACUUM`）
和 `DELETE FROM ingest_state WHERE source NOT IN (…)`。这在运维里有两个问题：
时间换算要自己算，且 dry-run 只能靠 `SELECT COUNT(*)` 手工预演，容易把
`ingest_state` 一起删掉导致历史分段被重新灌回。T-64 把两条语句收敛为一份共享
实现，Go 桥、Python 桥与 CLI 用同一谓词与同一计数。

| 入口 | 形态 | 说明 |
| --- | --- | --- |
| Go `Store.Prune(PruneOptions)` | `(PruneResult, error)` | 时间界（`BeforeNS` + `HasBefore`）+ source 过滤 + 清空 source + VACUUM + dry-run |
| Python `Store.prune(before_ns=None, before=None, sources=…, drop_empty_sources=…, vacuum=…, dry_run=…)` | `PruneResult` | 与 Go 同谓词、同计数、同 `ingest_state` 策略；`before_ns=None` 才是“无时间界” |
| CLI `tracekit bridge prune` | stdout 计数行 / `--json` | `--before TIME`、`--keep D`、`--source SEG`、`--drop-empty-sources`、`--vacuum`、`--dry-run` |

### 13.1 语义

- **时间界是严格小于**：`ts_ns < before_ns` 被删除，`ts_ns == before_ns` 保留。
  这与 `--since`/`--until` 的闭区间语义互补：用 `--keep 720h` 保留“最近 720
  小时”，边界那一刻的事件仍在库里。
- **显式 0 是真实边界**：`PruneOptions.HasBefore`（Python：`before_ns=None`
  表示未设置，`before_ns=0` 表示纪元）把“没给时间界”和“时间界就是 1970-01-01”
  分开。否则 `--before 1970-01-01T00:00:00Z --source SEG` 会把“删 0 行”误读成
  “不设时间界”，进而删掉整个分段。`HasBefore` 忘记设置只会删得更少，不会删得
  更多。
- **默认只删事件，不动 `ingest_state`**：offset 保留，所以下一次 `sync` 既不会
  重读保留的历史，也不会把删掉的行重新灌回来。这与“文件被删了”是两件事。
- **`--drop-empty-sources` 才清理 source 行**：只删已经没有事件的 source，
  仍有事件的分段 offset 原样保留。这正是 §7 第二条手工 SQL 的等价操作。
- **`--vacuum` 在删除事务提交后单独执行**：`VACUUM` 不能在事务里跑；删除已经
  持久化，VACUUM 失败会报错但不会回滚删除。
- **`--dry-run` 只计数**：`events_before`/`sources_before` 与真实执行相同，
  `events_after` 是“假如执行后”的预测值，数据库不变。
- **source 必须是已入库的**：拼错或从未 sync 过的路径直接报错，避免“删了 0 行
  但以为成功”。`bridge info` 可列出合法 source。
- **参数在打开数据库前校验**：缺 `--db`、无任何删除条件、`--before` 与
  `--keep` 同用、非法时间、未知 source 都在建库前失败，退出码 `1`、stdout 为空。
  与 `bridge query/stats` 的“先校验后开库”一致，所以 typo 不会顺手创建一个空库。

### 13.2 用法

```bash
# 保留最近 30 天，并回收磁盘
tracekit bridge prune --db ./trace.db --keep 720h --vacuum

# 先看会删多少
tracekit bridge prune --db ./trace.db --before 2026-11-20 --dry-run --json

# 只清某个已删除分段的历史，然后清掉它的 ingest_state 行
tracekit bridge prune --db ./trace.db --source /var/log/tracekit/old.ndjson --drop-empty-sources
```

`--json` 输出一个对象，字段为 `EventsDeleted`/`EventsBefore`/`EventsAfter`/
`SourcesDeleted`/`SourcesBefore`/`SourcesAfter`/`Vacuumed`/`DryRun`，外加
`before_ns`。前八个沿用 `bridge stats --json`/`bridge info --json` 的 Go 字段名
风格（PascalCase），只有 `before_ns` 用小写下划线，与 `--since` 等时间参数的
单位约定一致；Python `PruneResult.to_dict()` 则全部是 snake_case。两种拼写
描述同一组计数，跨语言比较时按语义而非键名对齐（见
`TestPruneDryRunCountersAreSharedAcrossLanguages`）。

### 13.3 性能

`bridge/prune_bench_test.go` 用 4 个 source × 5000 条（共 20000 行、删除最旧
一半）固定语料，`TestPruneBenchWorkloadDeletesHalf` 先钉住语料，基准不会退化成
空操作：

| 场景 | 区间 | 分配 |
| --- | --- | --- |
| `BenchmarkPruneDryRun`（只计数） | 约 0.41–0.75 ms | 1.35 KB / 43 allocs |
| `BenchmarkPruneDelete`（删 10000 行） | 约 59–127 ms | 1.9–2.1 KB / 57 allocs |
| `BenchmarkPruneDeleteVacuum`（同上 + VACUUM） | 约 71–145 ms | 2.0–2.2 KB / 61 allocs |

删除本身是 O(删除行数) 的索引维护，`VACUUM` 是整库重写（20k 行约 6.6 MiB），
所以同样删一半行时 `VACUUM` 仍会明显抬高耗时。长期保留策略建议先 `--dry-run`
评估，再按批（例如每 30 天一次）执行 `--vacuum`，不要每次小删都 VACUUM。该
基准对磁盘余量敏感：磁盘写满时同一份代码会测出高得多的数字，甚至让建库报
`disk I/O error`，所以复现前先确认 `/tmp` 有足够空间。完整表格与读法见
[`docs/benchmarks.md`](benchmarks.md) §49。

### 13.4 验证命令

```bash
go test ./bridge -run 'TestPrune' -count=1 -v
go test ./cmd/tracekit -run 'TestBridgePrune' -count=1 -v
go test . -run 'TestPrune' -count=1 -v
(cd sdk/python && python3 -m unittest tests.test_bridge_prune -v)
go test ./bridge -run '^$' -bench 'BenchmarkPrune' -benchtime=10x
```

### 13.5 非目标

- 不改变 schema（仍 v1）、不加新索引、不改 `bridge query/stats/agg` 输出。
- 不做后台自动保留任务：何时删、删多少仍由调用方的 cron/systemd timer 决定。
- 不提供“按事件名/级别删除”：保留策略按时间与 source 表达，其余条件请先
  查询确认再自行处理。
- 不改 NDJSON 分段本身：`prune` 只动 SQLite 历史，原始分段仍在磁盘上。

## 14. 组合保留计数修正（T-65 追加）

> 2026-12-21 追加；§1–§13 的编号与正文不变。§13 的 `--drop-empty-sources` 与
> `--dry-run` 组合计数口径由本节补齐。

T-64 的实现把 `SourcesDeleted` 统计放在事件 `DELETE` 之前，只看到已经为空的
`ingest_state` 行；真实执行却先删事件再删空 source。因此在同一 pass 同时按时间
（`--before`/`--keep`）、`--source` 删除事件并带 `--drop-empty-sources` 时：

- T-65 之前：dry-run 报告 `sources_deleted=0`、`sources_after` 未减少；真实执行
  实际删掉了刚清空的 source 行，报告里的 `SourcesDeleted`/`SourcesAfter` 仍按
  旧值计算。Go `Store.Prune` 与 Python `Store.prune` 有相同顺序问题。
- T-65 之后：Go 用 `pruneWhereFor("e", ...)`、Python 用
  `_prune_where(..., alias="e")` 生成同一事件谓词，dry-run 通过 correlated
  `NOT EXISTS` 投影“事件删除后仍有事件的 source”，其余 `ingest_state` 行计入
  `SourcesDeleted`；真实执行在删事件后、同一事务内统计并删除空 source，再回填
  `SourcesDeleted`/`SourcesAfter`。

```python
store = Store("./trace.db")
dry = store.prune(before_ns=3000, drop_empty_sources=True, dry_run=True)
# 例如两个 source：dry.events_deleted == 2、dry.sources_deleted == 1、
# dry.sources_before == 2、dry.sources_after == 1，且数据库不变
real = store.prune(before_ns=3000, drop_empty_sources=True)
# real 的 events/source 计数与 dry 逐项相同；实际只剩仍有事件的 source
```

不变项：`PruneResult` 八字段、`--json` 形状与文本行格式、严格时间边界、
`HasBefore`/`before_ns=None` 的显式纪元语义、默认保留 offset 与 `VACUUM`
提交后执行。已有空 source 与本 pass 新清空的 source 都计入 `SourcesDeleted`；
显式纪元界加 `--drop-empty-sources` 只清原本就空的 source。跨语言 dry-run 与
真实执行 parity 见 `t64_prune_parity_test.go` 与
`t65_prune_parity_test.go`。

验证命令追加：

```bash
go test ./bridge -run 'TestPruneDropEmptySourcesCombinedWithEventDelete' -count=1 -v
go test ./cmd/tracekit -run 'TestBridgePruneDryRunDropEmptySourcesCountsNewlyEmptied' -count=1 -v
go test . -run 'TestPruneDryRunCountersAreSharedAcrossLanguages|TestPruneRealRunAgreesWithPython|TestT65PruneDropEmptyCombinedGoPythonParity' -count=1 -v
(cd sdk/python && python3 -m unittest tests.test_bridge_prune -v)
```

细节与契约见 [契约矩阵 §16](contract-matrix.md) 与本轮
[`docs/ROADMAP.md`](ROADMAP.md) §15。
