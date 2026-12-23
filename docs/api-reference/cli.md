# tracekit CLI API 参考

> 命令：`tracekit` · 适用：v0.5.x（`tracekit version` 输出 `tracekit 0.5.0`）
> 关联：[API 参考总览](../api-reference.md)、
> [query CLI 实战指南](../query-cli-guide.md)、
> [查询示例索引](../query-examples.md)、[SQLite 桥](../p5-bridge.md)

```text
tracekit query   [flags] [segment.ndjson ...]
tracekit index   [flags]
tracekit stats   [flags]
tracekit tail    [flags]
tracekit bridge  sync|query|stats|prune|info [flags]
tracekit version
```

## 0. 退出码与输出流

| 结果 | 退出码 | 输出流 |
| --- | --- | --- |
| 有匹配、无匹配（空结果）、`help`/`-h`/`--help`、`version`、`--examples` | `0` | 正常结果与帮助写 stdout |
| 参数/来源/过滤/时间/格式/聚合错误，路径不存在、不可读、坏行 | `1` | stderr，前缀 `tracekit <cmd>:` |
| 缺少子命令、未知子命令（含直接运行 `tracekit`） | `2` | stderr，usage |

错误只写 stderr、不污染 stdout；`tracekit help`、`-h`、`--help` 与
`tracekit query --help` 写 stdout 并返回 `0`。空目录与无命中是合法结果
（`0` + 空 stdout）；`--skip-bad` 跳过坏行后命令仍成功。数据错误信息带
`文件:行号`，便于定位。二进制级契约由
[`cmd/tracekit/exit_contract_test.go`](../../cmd/tracekit/exit_contract_test.go)
固定，文档表格也由该测试校验。

## 1. 选择参数（query/stats/tail 共用）

| 参数 | 取值 | 说明 |
| --- | --- | --- |
| `--dir DIR` | 目录 | 读取目录下全部 `*.ndjson`，按文件名排序；不递归 |
| `--file FILE` | 文件/目录，可重复 | 也可用逗号分隔；`-` 读 stdin（仅 query，且必须是唯一输入源） |
| `--trace ID` | 十进制或 `0x` | trace id 精确匹配 |
| `--span ID` | 十进制或 `0x` | span id 精确匹配 |
| `--parent ID` | 十进制或 `0x` | parent span id 精确匹配 |
| `--event NAME` | 精确名或 glob | `path.Match` 语法：`queue.*`、`*drop*` |
| `--kv FILTER` | 可重复 | `k=v`、`k!=v`、`k~substr`、`k!~substr`、`k>=n`、`k<=n`、`k>n`、`k<n`、`k`（存在）、`!k`（不存在） |
| `--since TIME` | RFC3339/日期/Unix/相对 | 下界，闭区间 |
| `--until TIME` | 同上 | 上界，闭区间 |
| `--last D` | duration | 等价 `--since now-D --until now`；不能与 `--since`/`--until` 同用 |
| `--level LEVEL` | `trace..fatal` | 最低级别（含） |
| `--levels LIST` | 逗号分隔/可重复 | 精确级别集合；与 `--level` 取交集 |
| `--skip-bad` | 布尔 | 跳过坏行；正常归档数据不建议开 |

位置参数等同于 `--file`。`--kv` 的 `=`/`==` 是字符串比较；大小/时长比较用
`>=`/`<=`/`>`/`<`。缺失字段满足 `!=`、`!~`、`!exists`。`--index` 由
`query` 与 `stats` 接受，见 §2.3；`tail` 不读取索引缓存。

## 2. `query`

| 参数 | 取值 | 说明 |
| --- | --- | --- |
| `--limit N` | 整数 | 命中 N 条后停止扫描（按扫描顺序，不是最近 N 条） |
| `--stats` | 布尔 | 扫描结束后向 stderr 写一行 JSON 扫描计数；stdout 不变 |
| `--format` | `jsonl`（默认）、`json-array`、`csv`、`text`、`table`、`logfmt` | 只改变输出，不改变过滤/顺序；`json`/`ndjson` 是 `jsonl` 别名 |
| `--agg` | `count`、`sum`、`avg`、`p50`、`p90`、`p95`、`p99` | 只输出汇总行 |
| `--agg-field` | 字段名，默认 `dur` | `count` 忽略；`sum`/`avg`/`p50`/`p90`/`p95`/`p99` 要求数值字段 |
| `--group-by` | `level`、`event`、`trace`、`span`、`parent`、`kv:KEY` | 聚合分组；缺失 kv 归入 `(missing)` |
| `--top N` | 整数 | 分组按 value 降序、组名升序后截断；`0` 表示全部 |
| `--index PATH` | 文件或 `auto` | 使用 `tracekit index` 生成的段级缓存；`auto` 读 `<dir>/.tracekit-index.json` |
| `--examples` | 布尔 | 打印可复制示例后退出 |

`--agg-field`/`--group-by`/`--top` 需要 `--agg`；`--top` 还需要 `--group-by`，
否则在扫描前报错。

`--stats` 复用 `tracekit.ScanWithStats` 的同一组扫描计数，向 stderr 写一行
JSON：`files`、`index_skipped`、`lines`、`bad_lines`、`skipped`、`matched`。
它不改变 stdout，也不改变 `--format`、`--agg`、`--limit`、`--skip-bad` 或
`--index` 的结果。字段语义见 [契约矩阵 §1.2](../contract-matrix.md#12-v05-读侧加法扫描计数)：
`files` 是索引筛选后实际扫描的分段数，`lines` 是完整非空物理行数，
`bad_lines` 是畸形/超长行数，`skipped` 是其中被 `--skip-bad` 忽略的子集，
`matched` 是命中并交给输出的次数；从 stdin（`query -`）读取时 `files` 与
`index_skipped` 为 `0`。严格模式在坏行或 I/O 错误处失败（退出码 `1`），但仍会
写出失败前已累计的计数；参数、格式或路径校验在扫描开始前失败时不写计数行。

### 2.1 输出格式

| 格式 | 结构 | 适用 |
| --- | --- | --- |
| `jsonl` | 一行一个完整事件 | `jq`、再次喂给 `query` |
| `json-array` | 一个 JSON 数组 | 批量导出/一次性加载 |
| `csv` | 表头 + 一行一事件，`kv` 为紧凑 JSON | 表格/BI |
| `text` | 对齐表头 + 缩进排序 kv | 人眼排查 |
| `table` | 固定列宽表格 | 横向扫读 |
| `logfmt` | 一行一个 `key=value` | `grep`/`awk`/`cut` |

事件 CSV 列固定为 `ts,ts_ns,level,event,trace,span,parent,kv`；聚合 CSV 列固定为
`agg,field,group_by,group,value,events,samples,skipped`。空结果仍输出表头，
`json-array` 输出 `[]`。

### 2.2 聚合语义

- `events`：过滤命中的事件数（含字段缺失）；`samples`：参与计算的数值数；
  `skipped`：字段缺失或非数值的事件数，不会当作 0。
- `p95` 使用 nearest-rank：排序后取 `ceil(0.95*n)`；没有样本时 `value=0`。
- 值的单位跟随字段；`Dur` 落盘为整数纳秒，所以 `33481966` 约为 33.5ms。
- 分组排序为 value 降序、组名升序；`trace`/`span`/`parent` 输出 `0x` id。

### 2.3 段级索引

`tracekit index` 构建或检查可选的段级缓存；`query --index` 与 `stats --index`
用它跳过不可能命中的分段：

```bash
# 构建 <dir>/.tracekit-index.json
tracekit index --dir ./traces

# 查询时自动读取默认缓存；缺失/过期/不匹配时回退全量扫描
tracekit query --dir ./traces --index auto --event 'http.*' --format text

# 只读检查缓存新鲜度；需要重建时退出非零
tracekit index --dir ./traces --check --json
```

| 参数 | 取值 | 说明 |
| --- | --- | --- |
| `--dir DIR` / `--file FILE` | 同 §1 | 选择要索引的分段 |
| `--out PATH` | 文件 | 索引输出路径；默认 `<dir>/.tracekit-index.json` |
| `--index PATH` | 文件或 `auto` | `--check` 时指定要检查的缓存 |
| `--check` | 布尔 | 只报告 fresh/stale/missing/untracked，不重写缓存 |
| `--json` | 布尔 | 输出一个 JSON 对象 |
| `--force` | 布尔 | 允许替换非 tracekit 索引的 `--out` 文件 |

索引是纯优化：删除缓存或让条目过期都不会改变查询结果，只会让扫描回退到
全量读取。缓存格式与 Go/Python SDK 共用，见
[SDK 段级索引缓存与流式批量导出](../sdk-cache-export.md)。

## 3. `stats`

| 参数 | 取值 | 说明 |
| --- | --- | --- |
| 选择参数 | 同 §1 | 先过滤再统计 |
| `--by` | `level`、`event`、`span`、`trace`、`none` | 分组维度；默认只输出总量 |
| `--top N` | 整数，默认 `10` | 截断事件/分组行；`0` 表示全部 |
| `--index PATH` | 文件或 `auto` | 使用段级缓存跳过不可能命中的分段；`auto` 读 `<dir>/.tracekit-index.json` |
| `--json` | 布尔 | 输出一个 JSON 对象 |

`stats` 输出分段数、事件数、字节数、时间范围、级别分布和 Top N 事件/分组，
不逐条打印。适合作为排障第一步，避免用 `query | wc -l` 付出格式化成本。
`--index` 只跳过不可能命中的分段，`segments`/`bytes` 仍统计全部已发现分段，
输出与不带索引时逐字节一致；索引缺失或损坏时与 `query --index` 一样在扫描前
报错，不静默回退。

## 4. `tail`

| 参数 | 取值 | 说明 |
| --- | --- | --- |
| 选择参数 | 同 §1 | `--last` 不支持；用 `-n` 做有界快照 |
| `-f`, `--follow` | 布尔，默认 `true` | `-f=false` 只输出快照 |
| `-n N` | 整数，默认 `10` | 初始匹配行数；`0` 只输出新事件 |
| `--interval D` | duration，默认 `100ms` | 轮询间隔 |
| `--project NAME` | 可重复/逗号分隔 | 读取 `<dir>/<project>/*.ndjson`；默认根 `./out` |
| `--format` | `raw`（默认）、`jsonl`、`text`、`table`、`logfmt` | 逐条输出格式；`jsonl` 与 `query` 规范编码一致，`text`/`table`/`logfmt` 复用查询格式化器，`table` 启动时写一次表头 |
| `--json` | 布尔 | `--format jsonl` 的别名；规范化事件 JSON，并在 `--project` 时附 `project` 归属 |
| `--level LEVEL` | 同 §1 | 最低级别 |

`raw` 原样回放匹配到的 NDJSON 行；`--format json`/`ndjson` 是 `jsonl` 的别名，
与 `--json` 一样重新编码为规范字段顺序。`--json` 不能与其它 `--format` 同时给出。
实时流没有结束边界，因此 `tail` 不接受容器格式 `json-array`/`csv`（`--format`
校验在写出任何内容前失败，退出码 `1`）。

跟随模式按文件身份（而不只是路径和大小）识别轮转：同一路径被 rename+recreate
替换后，即使新文件大到超过旧偏移或与原偏移等大，也从偏移 0 开始读取；同一文件
变短视为截断，同样从 0 重读，两者都会在 stderr 输出告警。同一 inode 被
`copytruncate` 原地重写并增长到旧偏移以上（或等长）时，通过比较旧偏移前 64 字节
指纹发现内容变化，从偏移 0 重读并输出 `rewritten in place, restarting at 0`；
正常追加不触发。新发现的 `*.ndjson` 分段从头读取，文件尾部的半行留到下一次
轮询补齐。

## 5. `bridge`

SQLite 历史库路径：NDJSON 增量落入 SQLite，过滤语法与 NDJSON 查询一致。
完整 WAL、续传与清理说明见 [SQLite 桥](../p5-bridge.md)。

| 子命令 | 关键参数 |
| --- | --- |
| `bridge sync` | `--db FILE`、`--dir DIR`/`--file SEG`、`--from start\|end`、`--watch`、`--interval D`、`--batch N`、`--json`、`--quiet` |
| `bridge query` | `--db FILE`、选择参数（§1）、`--limit N`、`--format FORMAT`、`--raw`、`--stats`；默认 JSONL，支持与 `query` 相同的六种格式，`--raw` 原样输出入库 NDJSON 行 |
| `bridge stats` | `--db FILE`、`--by level\|event\|none`、`--top N`、`--json` |
| `bridge prune` | `--db FILE`、`--before TIME`/`--keep D`、`--source SEG`、`--drop-empty-sources`、`--vacuum`、`--dry-run`、`--json` |
| `bridge info` | `--db FILE`、`--json`（每个源文件的 offset、插入数、截断标记） |

`bridge query --format` 接受与 `query --format` 相同的六种格式和别名
（`jsonl`/`json-array`/`csv`/`text`/`table`/`logfmt`，`json`/`ndjson`/`array`/
`json-arr` 为别名），对同一批事件输出与 `query --format` 逐字节一致；桥查询是
有界结果集，因此允许 `json-array`/`csv`，空结果同样输出 CSV/table 表头或 `[]`。
`--raw` 保留入库时的原始 NDJSON 行，不能与显式 `--format` 同时给出；冲突和非法
格式在打开数据库与扫描前失败（退出码 `1`，stdout 为空），与 `tail` 持续流拒绝
容器格式的规则不同。

`bridge query --stats` 在扫描结束后向 stderr 写一行与 `query --stats` 同 schema 的
JSON 计数：`files`/`index_skipped` 恒为 `0`（桥不扫描分段文件），`lines` 为 SQL
候选行解码数，`bad_lines` 为解码失败数，`skipped` 为 `0`，`matched` 为交付命中
数；任意输出格式下 stdout 输出不变，`--stats` 只追加 stderr 计数行。`sync` 只
读取完整行，并在同一事务里保存每文件 offset，因此可重复执行；轮转分段分别跟踪，
文件缩短时从头重新摄取。

## 6. `version` 与帮助

| 命令 | 行为 |
| --- | --- |
| `tracekit version` | 输出 `tracekit <版本>`，与 `sdk/VERSION` 一致 |
| `tracekit query --help` | 完整过滤语法、输出格式与示例 |
| `tracekit query --examples` | 多步管道示例 |
| `tracekit help` / `--help` | 顶层命令与共用参数摘要 |

## 7. 示例

```bash
# 最近 15 分钟的 warn/error，表格扫读
tracekit query --dir ./traces --last 15m --level warn --format table

# 5xx 请求，logfmt 接 grep
tracekit query --dir ./traces --event 'http.request.done' \
  --kv 'status>=500' --format logfmt

# 单条 trace 的全链路
tracekit query --dir ./traces --trace 0x9f0000000000000a --format text

# HTTP p95，按事件分组导出 CSV
tracekit query --dir ./traces --event 'http.*' --last 30m \
  --agg p95 --agg-field dur --group-by event --format csv > p95.csv

# stdout 保持纯 JSONL，扫描计数另写一行到 stderr
tracekit query --dir ./traces --event 'queue.*' --stats > matches.jsonl

# 先看量和分布
tracekit stats --dir ./traces --by event --top 10

# 最近 5 条告警快照，表格扫读
tracekit tail --dir ./traces --follow=false -n 5 --level warn --format table

# 实时跟随并只保留入站队列
tail -f /var/log/tracekit/*.ndjson \
  | tracekit query - --event 'queue.*' --kv 'len>=64' --format logfmt \
  | grep 'queue=inbound'
```

更多按任务组织的命令见 [查询示例索引](../query-examples.md)；语法权威说明见
[query CLI 实战指南](../query-cli-guide.md)。

## 8. 常见错误

| 现象 | 处理 |
| --- | --- |
| `provide --dir DIR or --file FILE` | 补输入源，或 `query -` 读 stdin |
| `--dir ...: no such file` | 目录拼错或尚未生成数据 |
| `unknown flag --formt (did you mean --format?)` | 按提示修正 |
| `unknown level "nope"` | 只接受 `trace/debug/info/warn/error/fatal` |
| `--event "a[": invalid glob` | 检查 `[`/`]` 是否成对 |
| `--last cannot be combined with --since or --until` | 三种时间写法互斥 |
| `--group-by requires --agg` | 分组只作用于聚合 |
| `stdin ("-") must be the only source` | 不要同时给 `-` 和 `--dir`/其它文件 |
| `stdin:1: ...` / `file:line: ...` | 坏 JSON；修复数据或用 `--skip-bad` |
| 查询结果为空但路径存在 | 用 `stats` 确认事件名/级别，放宽时间窗 |

## 9. `stats --by` 维度对齐（T-61 追加）

> 2026-12-20 追加；§1–§8 的编号、正文与默认输出不变。§3 的 `--by` 取值由
> 本节扩展到与 `query --agg --group-by` 相同的维度集合。

| 维度 | 分组行 | 与 `query --agg --group-by` 的关系 |
| --- | --- | --- |
| `level` | `level` 行，严重度升序 | 同维度；计数与 `--agg count --group-by level` 一致 |
| `event` | `event` 行，按次数降序、同次数按名称升序，受 `--top` 截断 | 同维度；`--top 0` 时键集与计数一致 |
| `trace` / `span` / `parent` | `<dim>` 行，键为 `0x` 规范化 id（`0` 表示零 id） | 新增 `parent`；三者键格式与聚合分组键逐字节相同 |
| `kv:KEY` | `kv:KEY` 行，键为 kv 值的文本渲染，缺键归入 `(missing)` | 新增；渲染规则同 `agg.FormatValue`（标量裸写、歧义加引号、复合值紧凑 JSON） |
| `none` / 省略 | 只输出 `segments`/`events`/`bytes`/`range`/`truncated`/`level`/`event` | 默认行为完全不变 |
| 其它取值 | 扫描前报错 `unknown --by "X" (want level\|event\|span\|trace\|parent\|kv:KEY\|none)`，stdout 为空 | 与 `query` 的 `--group-by` 错误风格一致 |

`stats --by parent` 与 `--by kv:KEY` 复用 `query --agg --group-by` 的
`normalizeGroupBy`/`groupKey`（`internal/agg`），因此同一批事件在两种汇总下
的键与计数一致；`--json` 时 `by` 字段是规范化后的维度拼写（例如 `kv:queue`），
`groups` 是 `键 -> 计数` 对象。`--top` 对分组行与 `event` 行同时生效（默认 10，
`0` 表示全部），`level` 行仍不截断。

验证命令追加：

```bash
go test ./cmd/tracekit -run 'TestStatsBy|TestStatsDefaultDimensionsUnchanged' -count=1 -v
```

## 10. `bridge stats --by` 维度对齐（T-62 追加）

> 2026-12-20 追加；§1–§9 的编号、正文与默认输出不变。§5 的
> `bridge stats --by` 取值由本节扩展到与 `stats --by`（§9）相同的维度集合。

T-61 把 NDJSON `stats --by` 扩到 `level|event|span|trace|parent|kv:KEY|none`，
但 SQLite 桥的 `bridge stats --by` 仍只接受 `level|event|none`。T-62 让桥侧
复用同一维度集合，两侧对同一批事件的键与计数一致。

| 维度 | 输出行 | 数据来源 |
| --- | --- | --- |
| `level` | `level` 行，每个级别一行，严重度顺序 | `events.level_name` 列 |
| `event` | `event` 行，每个事件名一行，按次数降序 | `events.event` 列 |
| `span` / `trace` / `parent` | `<dim>` 行，键为 `0x` 规范化 id（零 id 为 `0`） | 对应索引列已存 wire 拼写 |
| `kv:KEY` | `kv:KEY` 行，键为 kv 值文本渲染，缺键归入 `(missing)` | 逐行解码 `events.kv` 后走 `agg.KVGroupKey` |
| `none` / 省略 | 只有 `db`/`sources`/`events`/`bytes`/`range` | 不产生分组行 |
| 其它取值 | 扫描前报错 `bridge stats: unknown group dimension "X" (want level\|event\|span\|trace\|parent\|kv:KEY\|none)`，stdout 为空 | 打开数据库前失败 |

默认仍是 `--by event`，输出与 T-62 之前逐字节一致。`--json` 时 `by` 为规范化
维度拼写，`groups` 为 `键 -> 计数` 对象（`none` 时省略）；`--top` 对分组行
生效（默认 10，`0` 表示全部）。

`bridge stats --by DIM` 与 `tracekit stats --by DIM` 的键与计数一致：两侧都用
`internal/agg` 的分组键渲染（桥侧 id 直接用列里已存的 `0x` 拼写，kv 值走
`agg.KVGroupKey`）。`level`/`event` 沿用各自的历史专用行，因此按
`Levels`/`EventsByName` 对照。

验证命令追加：

```bash
go test ./cmd/tracekit -run 'TestBridgeStatsBy|TestBridgeStatsRejectsUnknownBy' -count=1 -v
go test ./bridge -run 'TestGroupCounts|TestNormalizeGroupDimension' -count=1 -v
```

## 11. `bridge query --agg` 聚合（T-63 追加）

> 2026-12-20 追加；§1–§10 的编号、正文与默认输出不变。§5 的 `bridge query`
> 参数表由本节补充聚合标志。

T-62 之后，桥侧的分组维度已经与 NDJSON 对齐，但 `bridge query` 仍只能逐行
输出事件：想在同一批历史上算 `sum dur` 或按事件分组求 `p95`，必须先把库导出
再喂给 `query --agg`。T-63 把聚合下推到桥查询，模式和行形状与
`query --agg` 完全相同：

| 参数 | 取值 | 说明 |
| --- | --- | --- |
| `--agg MODE` | `count`、`sum`、`avg`、`p50`、`p90`、`p95`、`p99` | 只输出汇总行；`count` 忽略字段 |
| `--agg-field KEY` | 字段名，默认 `dur` | `sum`/`avg`/`p50`/`p90`/`p95`/`p99` 要求非空数值字段 |
| `--group-by DIM` | `level`、`event`、`trace`、`span`、`parent`、`kv:KEY` | 分组维度，键渲染同 `query --agg --group-by` |
| `--top N` | 整数 | 分组按 value 降序、组名升序后截断；`0` 表示全部 |

依赖规则与 `query` 一致：`--agg-field`/`--group-by`/`--top` 需要 `--agg`，
`--top` 还需要 `--group-by`；`--raw` 与 `--agg` 互斥。以上校验都在打开数据库
之前完成，失败时退出码 `1`、stdout 为空。

```bash
# 历史库上的 p95，按事件分组，导出 CSV
tracekit bridge query --db ./trace.db --event 'http.*' \
  --agg p95 --agg-field dur --group-by event --format csv > p95.csv

# 同一批事件的计数，按队列分组（缺键归入 (missing)）
tracekit bridge query --db ./trace.db --agg count --group-by kv:queue --top 0

# 聚合仍可附带扫描计数：stdout 是汇总行，stderr 一行 JSON
tracekit bridge query --db ./trace.db --agg sum --agg-field dur --stats
```

输出格式复用 `query --agg` 的六个格式化器：`jsonl` 每行一个 `aggResult`，
`json-array` 是一个数组，`csv` 表头固定为
`agg,field,group_by,group,value,events,samples,skipped`，`text`/`table`/`logfmt`
与 `query --agg` 逐字节一致。空结果仍输出表头或 `[]`。

`events`/`samples`/`skipped` 的语义与 §2.2 相同：`events` 是过滤命中数（含字段
缺失），`samples` 是参与计算的数值数，`skipped` 是字段缺失或非数值的事件数，
不会被当作 0。`--stats` 写出的 `files`/`index_skipped` 恒为 `0`，`lines` 是 SQL
候选行解码数，`matched` 是交给聚合的行数，与 `bridge query` 的行路径同一组
计数。

验证命令追加：

```bash
go test ./cmd/tracekit -run 'TestBridgeQueryAggregate' -count=1 -v
go test ./bridge -run 'TestAggregate' -count=1 -v
go test . -run 'TestBridgeAggregate|TestPythonBridgeAggregateParity' -count=1 -v
```

## 12. `bridge prune` 保留与清理（T-64 追加）

> 2026-12-20 追加；§1–§11 的编号、正文与默认输出不变。§5 的子命令表已补
> `bridge prune` 一行，本节给出完整参数与语义。

§5 之前只描述 `sync`/`query`/`stats`/`info` 四个子命令；保留策略写在
[SQLite 桥 §7](../p5-bridge.md) 里，形式是手写 `DELETE` + `VACUUM` SQL。T-64 把它
做成子命令，参数与 Go `bridge.PruneOptions`、Python `Store.prune` 一一对应。

| 参数 | 取值 | 说明 |
| --- | --- | --- |
| `--db FILE` | 路径 | 必填；数据库必须已存在（只有 `sync` 会创建） |
| `--before TIME` | RFC3339、`2006-01-02`、Unix 秒/纳秒、相对时长 | 删除 `ts_ns < TIME` 的事件，边界那一刻保留；显式 `1970-01-01T00:00:00Z` 是真实边界（删 0 行） |
| `--keep D` | 时长（`720h`、`30m`） | `--before now-D` 的简写，读一次时钟 |
| `--source SEG` | 已入库的分段路径，可重复/逗号分隔 | 只删这些 source 的事件；未知路径报错 |
| `--drop-empty-sources` | 布尔 | 顺带删除已无事件的 `ingest_state` 行 |
| `--vacuum` | 布尔 | 删除提交后执行 `VACUUM`，把空闲页还给文件系统 |
| `--dry-run` | 布尔 | 只计数，不改数据 |
| `--json` | 布尔 | 输出一个 JSON 对象 |

`--before` 与 `--keep` 互斥；两者都不给时必须给 `--source` 或
`--drop-empty-sources`，否则报“没有可做的事”。所有参数校验都在打开数据库之前
完成：缺 `--db`、非法时间、未知 `--source` 都以退出码 `1` 失败且 stdout 为空，
不会顺手创建一个空库。

```bash
# 保留最近 30 天并回收磁盘
tracekit bridge prune --db ./trace.db --keep 720h --vacuum

# 先预演：stdout 与真实执行同样的计数，数据库不变
tracekit bridge prune --db ./trace.db --before 2026-11-20 --dry-run

# 只清某个已删除分段的历史，再清掉它的 ingest_state 行
tracekit bridge prune --db ./trace.db --source /var/log/tracekit/old.ndjson --drop-empty-sources
```

文本输出逐行 `键\t值`：

```text
db	./trace.db
before	2026-11-20T00:00:00Z
events	deleted 1 of 3 (remaining 2)
ingest_state	deleted 1 of 2 (remaining 1)
vacuum	done
```

`--dry-run` 把 `deleted` 换成 `would delete` 并追加 `dry_run\ttrue`；`--vacuum`
成功才输出 `vacuum\tdone`；没给 `--drop-empty-sources` 时不输出 `ingest_state`
行。`--json` 输出 `EventsDeleted`/`EventsBefore`/`EventsAfter`/`SourcesDeleted`/
`SourcesBefore`/`SourcesAfter`/`Vacuumed`/`DryRun` 与 `before_ns`，与
`bridge stats --json` 的字段名风格一致。

语义要点（完整说明见 [SQLite 桥 §13](../p5-bridge.md)）：

- **默认不动 `ingest_state`**：offset 保留，下一次 `sync` 既不重读保留的历史，
  也不会把删掉的行重新灌回来。
- **`--drop-empty-sources` 才清 source 行**：只删已经没有事件的 source。
- **`--vacuum` 在事务提交后执行**：`VACUUM` 不能在事务里跑；失败会报错，但删除
  已持久化。
- **`--dry-run` 与真实执行的 `before`/`deleted` 计数相同**，`remaining` 是预测值。
- **显式纪元界不会被当成“没给界”**：`--before 1970-01-01T00:00:00Z` 删 0 行，
  即使同时给了 `--source`；省略 `--before` 且只给 `--source` 才表示“删该分段
  全部事件”。

验证命令追加：

```bash
go test ./cmd/tracekit -run 'TestBridgePrune|TestTopLevelUsageListsPrune' -count=1 -v
go test ./bridge -run 'TestPrune' -count=1 -v
go test . -run 'TestPrune' -count=1 -v
```

## 13. `bridge prune` 组合 `--drop-empty-sources` 计数（T-65 追加）

> 2026-12-21 追加；§1–§12 的编号、正文与默认输出不变。§12 的 dry-run 承诺在
> 同时给出 `--drop-empty-sources` 时由本节补齐。

T-64 的 `--dry-run` 在“同一 pass 删事件 + 清空 source”时与真实执行不一致：
此前 `SourcesDeleted` 在事件 `DELETE` 之前统计，只计入本来就已经没有事件的
`ingest_state` 行，导致本 pass 刚被清空的 source 被真实删除却不在预测或报告里。
T-65 后 Go `bridge.Store.Prune` 与 Python `Store.prune` 都用同一事件谓词投影
删除后仍保留的 source；CLI 自动继承：

- `--before`/`--keep`/`--source` 与 `--drop-empty-sources` 同用时，本 pass 刚
  清空的 source 计入 `SourcesDeleted`/`SourcesAfter`。
- `--dry-run` 的文本输出给出预测计数，数据库不变；与随后真实执行的计数逐项相同：

  ```text
  $ tracekit bridge prune --db ./trace.db --before 2026-11-20 --drop-empty-sources --dry-run
  db	./trace.db
  before	2026-11-20T00:00:00Z
  events	would delete 1 of 3 (remaining 2)
  ingest_state	would delete 1 of 2 (remaining 1)
  dry_run	true
  ```

- 真实执行后 `ingest_state` 实际行数等于 `SourcesAfter`；`--json` 仍输出原有八项
  字段与 `before_ns`，字段名与形状不变。
- 显式纪元界 `--before 1970-01-01T00:00:00Z --drop-empty-sources` 只清理原本就
  空的 source，不会误删仍有事件的 source。

验证命令追加：

```bash
go test ./cmd/tracekit -run 'TestBridgePruneDryRunDropEmptySourcesCountsNewlyEmptied' -count=1 -v
go test ./cmd/tracekit -run 'TestBridgePrune' -count=1 -v
go test ./bridge -run 'TestPruneDropEmptySourcesCombinedWithEventDelete' -count=1 -v
go test . -run 'TestT65PruneDropEmptyCombinedGoPythonParity' -count=1 -v
```

## 14. T-66 追加：追加章节索引与检索/清理示例

> 2026-12-21 追加；基线 `origin/main@a974949`。§1–§13 的参数表、输出形状与
> 默认行为不变，本节只按任务汇总追加章节与可直接复制的命令。

| 章节 | 命令面 | 关键能力 | 关联 |
| --- | --- | --- | --- |
| §9 | `stats --by` | 维度扩到 `level/event/span/trace/parent/kv:KEY/none`，键与 `query --agg --group-by` 一致 | [benchmarks §46](../benchmarks.md)、[contract-matrix §12](../contract-matrix.md) |
| §10 | `bridge stats --by` | 桥侧复用同一维度集合与键渲染 | [benchmarks §47](../benchmarks.md)、[contract-matrix §14](../contract-matrix.md) |
| §11 | `bridge query --agg` | `count/sum/avg/p50/p90/p95/p99`、分组、`top` 与六格式输出 | [benchmarks §48](../benchmarks.md)、[contract-matrix §13](../contract-matrix.md) |
| §12 | `bridge prune` | `--before`/`--keep`、`--source`、`--dry-run`、`--vacuum` | [benchmarks §49](../benchmarks.md)、[contract-matrix §14](../contract-matrix.md) |
| §13 | `bridge prune --drop-empty-sources` | 同一 pass 删事件并清 source 时 dry-run 与实际计数一致 | [benchmarks §51](../benchmarks.md)、[contract-matrix §16](../contract-matrix.md) |
| §14 | 本节索引与示例（T-66） | 按任务串联 T-61–T-65 命令 | [benchmarks §52](../benchmarks.md)、[ROADMAP §16](../ROADMAP.md) |

按任务复制（示例路径按需替换 `./traces`、`./trace.db`）：

```bash
# T-61：NDJSON 分组统计与聚合分组使用同一维度/键
tracekit stats --dir ./traces --by kv:queue --top 5
tracekit query --dir ./traces --agg count --group-by kv:queue --top 5

# T-62：SQLite 桥上的同名维度
tracekit bridge stats --db ./trace.db --by parent --top 10

# T-63：桥侧聚合，行形状/格式与 query --agg 相同
tracekit bridge query --db ./trace.db --event 'http.*' \
  --agg p95 --agg-field dur --group-by event --format csv

# T-64/T-65：先 dry-run 看预测计数，再真实执行；--drop-empty-sources
# 与 --keep 同用时，本次刚清空的 source 也计入 deleted/remaining。
tracekit bridge prune --db ./trace.db --keep 720h \
  --drop-empty-sources --dry-run --json
tracekit bridge prune --db ./trace.db --keep 720h \
  --drop-empty-sources --vacuum
```

`--raw` 与 `--agg` 互斥；非法模式/维度/负 `--top`/未知 source 都在打开数据库或
扫描前失败（退出码 `1`、stdout 为空）。六种输出格式、`--stats` 与
`--dry-run` 的逐字节/逐字段契约见 §9–§13 与
[契约矩阵](../contract-matrix.md)。

验证命令追加：

```bash
go test ./cmd/tracekit -run 'TestStatsBy|TestBridgeStatsBy|TestBridgeQueryAggregate|TestBridgePrune' -count=1 -v
go test . -run 'TestDocsAPIReferenceSurfaces|TestDocsLinkIntegrity' -count=1 -v
```

## 15. `tail --last` 初始快照窗口（T-66 追加）

> 2026-12-21 追加；§1–§14 的编号、正文与既有输出不变。§4 表格中
> “`--last` 不支持”一句由本节取代。

`tail` 现在接受与 `query`/`stats` 相同的 `--last D`（`D` 可为 Go duration
如 `5m`、`1h30m`，或纯数字秒）。它只对**初始快照**施加
`[now-D, now]` 闭区间：

- `-f=false`：等价于用 `--since now-D --until now` 做一次有界快照，再按 `-n`
  取最近 N 条匹配行。
- 默认 follow：先按该窗口输出初始快照（受 `-n` 限制），随后继续跟踪文件；
  follow 阶段不再保留 `--last` 生成的 `Since`/`Until`，因此启动后追加的事件
  不会因为 `until=now` 而被过滤。`-n 0` 时不输出历史，只跟随新事件。
- 若需要让时间界同时约束后续跟随事件，请显式使用 `--since`/`--until`；
  `--last` 与它们互斥，且非法/负时长、时间界冲突在写出任何内容前以退出码
  `1`、stdout 为空失败。

```bash

# 先看最近 1 小时的 warn+，有界快照后退出
tracekit tail --dir ./traces --last 1h --level warn -n 5 --follow=false

# 回看最近 10 分钟的 queue.*，然后继续跟随新事件
tracekit tail --dir ./traces --last 10m -n 20 --event 'queue.*' --format jsonl

# 错误：--last 不能与 --since/--until 同用（退出码 1，stdout 为空）
tracekit tail --dir ./traces --last 5m --since 1h --follow=false
```

验证命令追加：

```bash
go test ./cmd/tracekit -run 'TestTailLast|TestTailShorthandNoFollow|TestCLIExitCodeContract' -count=1 -v
```

## 16. `--out`/`--gzip` 原子输出（T-67 追加）

> 2026-12-21 追加；§1–§15 的编号、正文与默认输出不变。`query` 与
> `bridge query` 新增可选的输出目标参数，默认仍写 stdout。

| 参数 | 取值 | 适用 | 说明 |
| --- | --- | --- | --- |
| `--out FILE` | 文件路径 | `query`、`bridge query`（含 `--agg`、`--raw`） | 把本来写 stdout 的同一份字节写到 `FILE`，stdout 为空；自动创建父目录 |
| `--gzip` | 布尔 | 同上 | 用标准 gzip 流包裹输出；可与 `--out` 组合，也可单独压缩 stdout 供管道消费 |
| `--force` | 布尔 | 同上 | 允许 `--out` 替换已存在的目标文件；必须与 `--out` 一起使用 |

`--out` 使用目标目录内的 `.NAME.tmp-*` 临时文件写入，全部成功后才
`chmod 0644` 并原子 rename 到目标路径。扫描/格式化/写入任一阶段失败都会
删除临时文件，已有目标文件保持原内容；未带 `--force` 时目标已存在会在扫描
（`query`）或打开数据库（`bridge query`）之前报错：
`--out: "FILE" exists (use --force to replace it)`。空路径、`--out=-` 与无
`--out` 的 `--force` 同样在扫描/开库前拒绝（stdout 用省略 `--out` 表示）。

`--stats`（两个查询命令）与错误诊断仍只写 stderr，不会被重定向进 `--out`
文件或 gzip 流。`--gzip` 只改变字节流压缩，不改变文件名、内容或格式；解压后
与不带 `--gzip` 的 stdout 模式逐字节一致。`--format` 的六种格式、`--agg`
聚合、`--limit`、`--index`、`bridge query --raw` 与既有过滤语义全部不变。
`tail`、`stats`、`index` 与 `bridge sync/stats/prune/info` 不接受这三个标志。

示例：

```bash

# 原子落盘 + gzip；解压后与直接输出 stdout 相同
tracekit query --dir ./traces --level error --format jsonl \
  --gzip --out ./errors.ndjson.gz

# 直接压缩 stdout 交给管道
tracekit query --dir ./traces --event 'http.*' --format csv --gzip > http.csv.gz

# 明确覆盖已有导出文件
tracekit query --dir ./traces --agg p95 --agg-field dur --group-by event \
  --format csv --out ./p95.csv --force

# 桥查询复用同一输出目标；--stats 计数仍留在 stderr
tracekit bridge query --db ./trace.db --agg count --group-by level \
  --stats --out ./counts.jsonl
```


## 17. `--columns` CSV 列选择（T-69 追加）

> 2026-12-21 追加；§1–§16 的编号、正文与默认八列 CSV 输出不变。§1/§2 中
> “CSV 列固定”的口径对 `query --format csv` 与 `bridge query --format csv`
> 由本节补充：未传 `--columns` 时仍为固定八列。

`query` 与 `bridge query` 新增 `--columns LIST`，仅用于事件级
`--format csv`（逐行/逐事件输出，不含 `--agg` 与 `bridge query --raw`）：

| 参数 | 取值 | 适用 | 说明 |
| --- | --- | --- | --- |
| `--columns LIST` | 逗号分隔列名，可重复指定 | `tracekit query --format csv`、`tracekit bridge query --format csv` | 按给定顺序输出列；可重复 `--columns` 追加，名字两侧空白会被裁剪 |

- **合法列**：`ts`、`ts_ns`、`level`、`event`、`trace`、`span`、`parent`、`kv`，
  与核心 `EventCSVHeader` / SDK `ExportOptions.Columns` 同一集合；单列输出也有
  表头。
- **默认兼容**：省略 `--columns` 时保持
  `ts,ts_ns,level,event,trace,span,parent,kv`，字节与之前完全一致；显式列出
  这八列与省略等价。
- **字节对齐**：同一序列表头下，`query`、`bridge query` 与 SDK 导出的 CSV
  逐字节一致；与 `--out`/`--gzip`/`--stats` 组合时列顺序不变，统计计数仍只写
  stderr。
- **早期校验**：显式空列表、未知列、重复列、未使用 `--format csv`、与
  `--agg` 同用，以及 `bridge query` 与 `--raw` 同用都会在扫描（`query`）或
  打开数据库（`bridge query`）前失败，退出码 `1`、stdout 为空，不创建
  `--out` 目标或数据库。错误示例：
  `--columns requires --format csv`、`--columns: unknown column "nope"`、
  `--columns: duplicate column "event"`、
  `--columns cannot be combined with --agg`、
  `--columns cannot be combined with --raw`。
- **不适用范围**：`--agg` 聚合 CSV 继续固定
  `agg,field,group_by,group,value,events,samples,skipped`；`table`/`text`/
  `logfmt`/`jsonl`/`json-array` 以及 `tail`、`stats`、`index`、
  `bridge sync/stats/prune/info` 不接受 `--columns`。

示例：

```bash

# 只导出需要的列，并按给定顺序排列
tracekit query --dir ./traces --event 'http.*' --format csv \
  --columns ts,level,event,kv > http.csv

# 重复 --columns 等价于一次写完；空白会被裁剪
tracekit query --dir ./traces --format csv \
  --columns ' ts , ts_ns ' --columns event,trace

# 原子落盘 + gzip 仍使用同一列选择
tracekit query --dir ./traces --level error --format csv \
  --columns ts,level,event,kv --gzip --out ./errors.csv.gz

# 历史桥查询与 NDJSON 查询使用同一列顺序，输出逐字节一致
tracekit bridge query --db ./trace.db --event 'http.*' --format csv \
  --columns event,level,kv
```

验证命令追加：

```bash
go test ./cmd/tracekit -run 'TestQueryCSVColumns|TestBridgeQueryCSVColumns|TestColumnsHelp' -count=1 -v
```


## 18. `tail` 流式 CSV 与列选择（T-70 追加）

> 2026-12-21 追加；§1–§17 的编号、正文与默认输出不变。§4 表格中 `tail`
> 仅支持 `raw|jsonl|text|table|logfmt`、以及“实时流不接受 csv”的口径由本节
> 更新：`csv` 现在是可流式格式（表头只写一次），`json-array` 仍被拒绝。

| 参数 | 取值 | 说明 |
| --- | --- | --- |
| `--format csv` | 格式名（大小写不敏感） | 启动时写一次表头，快照与 follow 的每个命中事件写一行 CSV；列与字节复用核心 `EventEncoder`，与 `query --format csv` 一致 |
| `--columns LIST` | 逗号分隔列名，可重复指定 | 仅配合 `--format csv`；裁剪名字两侧空白并按给定顺序输出，合法列为 `ts,ts_ns,level,event,trace,span,parent,kv`；省略时默认八列 |

- **一次性表头**：表头在初始快照之前写出且只写一次；`-n N` 只截取最近 N 条
  匹配行，仍只有一行表头。follow 模式启动后追加的事件以及轮转/截断重读后的
  新事件继续逐行输出，不会再次写表头。
- **快照字节对齐**：`tail --format csv --follow=false` 与
  `query --format csv` 在相同过滤条件与 `--columns` 下逐字节一致（含空结果
  仅表头）；同一列列表也与 Go/Python SDK `ExportOptions.Columns` 输出一致。
- **过滤与 project**：所有共享选择参数（`--dir`/`--file`、`--level`/`--levels`、
  `--event`、`--kv`、时间窗/`--last`、`--project`）照常过滤后再编码 CSV；
  CSV 不附加 `project` 列，`--json`/`--format jsonl` 的 `project` 归属行为不变。
- **早期校验**：`--columns` 需要 `--format csv`；显式空列表、未知列、重复列、
  与 `--json`/非 CSV 格式组合都会在写出表头、输出任何行或校验来源之前失败
  （退出码 `1`、stdout 为空）。`--format json-array` 仍是未知格式，因为持续流
  没有结束边界；`--raw` 与其它既有格式行为不变。
- **不适用范围**：`tail` 仍不接受 `--out`/`--gzip`/`--force`；`stats`/`index`/
  `bridge sync|stats|prune|info` 不接受 `--columns`。`--agg` 聚合 CSV 仍固定
  八列。

示例：

```bash

# 快照只看所需列并保持顺序
tracekit tail --dir ./traces --follow=false -n 20 --format csv \
  --columns ts,level,event,kv > recent.csv

# 持续跟随，表头只出现一次，直接交给下游 CSV 消费者
tracekit tail --dir ./out --format csv --columns event,level,trace,kv

# 远程/项目目录过滤后流式输出 CSV
tracekit tail --dir ./out --project platoon --level warn \
  --format csv --columns ts_ns,event,kv

# 错误：列选择必须配合 --format csv（退出码 1，stdout 为空）
tracekit tail --dir ./out --columns event
```

验证命令追加：

```bash
go test ./cmd/tracekit -run 'TestTailCSV|TestTailFormatsMatch|TestTailFormatValidation' -count=1 -v
```


## 19. `tail` 原子输出与 gzip（T-71 追加）

> 2026-12-21 追加；§1–§18 的编号、正文与默认输出不变。§16（`query`/
> `bridge query` 的 `--out`/`--gzip`）与 §18（`tail` 仍不支持这三个参数）
> 由本节补充：`tail` 现在接受同一组 `--out`/`--gzip`/`--force`。

| 参数 | 取值 | 说明 |
| --- | --- | --- |
| `--out FILE` | 文件路径 | 把本来写 stdout 的同一份字节写到 `FILE`，stdout 为空；自动创建父目录；快照退出时提交，follow 在 `SIGINT`/`SIGTERM` 正常停止时原子提交 |
| `--gzip` | 布尔 | 用标准 gzip 流包裹输出；可与 `--out` 组合，也可单独压缩 stdout；follow 周期会 sync flush 以暴露进度 |
| `--force` | 布尔 | 允许 `--out` 替换已存在文件；必须与 `--out` 一起使用 |

- **快照**：`--follow=false`（含 `-n N`、`--last D`、`--columns LIST`）在全部
  输出写完后提交临时文件并原子 rename；文件内容与 stdout 模式逐字节相同。
- **follow**：默认跟随模式边运行边写同目录 `.NAME.tmp-*` 临时文件，stdout
  为空；每个轮询周期刷新（`--gzip` 时执行 sync flush），收到 `SIGINT`/
  `SIGTERM` 或 context 取消后关闭 gzip、提交并原子发布。CSV/table 表头仍只写
  一次；轮转/截断/原地重写诊断只写 stderr。
- **覆盖与失败**：未带 `--force` 时目标已存在在写表头或校验来源之前报错
  `--out: "FILE" exists (use --force to replace it)`；空白路径、`--out=-`
  与无 `--out` 的 `--force` 同样早期失败（退出码 `1`、stdout 为空）。来源缺失
  或写入失败会清理临时文件，已有目标保持原内容且不创建新目标；未加 `--out`
  时行为与 T-70 前完全一致。
- **不适用范围**：`tail` 仍不接受 `--agg`、`--format json-array`、`--stats`；
  `stats`/`index`/`bridge sync|stats|prune|info` 不接受 `--out`/`--gzip`/
  `--force`。

示例：

```bash

# 有界 CSV 快照原子落盘 + gzip
tracekit tail --dir ./traces --follow=false -n 100 --level warn   --format csv --columns ts,level,event,kv   --gzip --out ./recent-warnings.csv.gz

# 持续跟随写入 gzip，正常 Ctrl-C 后原子发布
tracekit tail --dir ./out --format csv --columns event,level,kv   --gzip --out ./live.csv.gz

# 明确覆盖已有快照；表头仍只写一次
tracekit tail --dir ./traces --follow=false -n 20 --format table   --out ./tail-table.txt --force
```

验证命令追加：

```bash
go test ./cmd/tracekit -run 'TestTailOut|TestTailCSV|TestTailFormatsMatch' -count=1 -v
```

## 20. `--out`/`--gzip` 原子输出（T-73 追加）

> 2026-12-21 追加；§1–§19 的编号、正文与默认输出不变。`query` 与
> `bridge query` 新增可选的输出目标参数，默认仍写 stdout；`tail` 的同组
> 输出参数见 §19（T-71）。

| 参数 | 取值 | 适用 | 说明 |
| --- | --- | --- | --- |
| `--out FILE` | 文件路径 | `query`、`bridge query`（含 `--agg`、`--raw`） | 把本来写 stdout 的同一份字节写到 `FILE`，stdout 为空；自动创建父目录 |
| `--gzip` | 布尔 | 同上 | 用标准 gzip 流包裹输出；可与 `--out` 组合，也可单独压缩 stdout 供管道消费 |
| `--force` | 布尔 | 同上 | 允许 `--out` 替换已存在的目标文件；必须与 `--out` 一起使用 |

`--out` 使用目标目录内的 `.NAME.tmp-*` 临时文件写入，全部成功后才
`chmod 0644` 并原子 rename 到目标路径。扫描/格式化/写入任一阶段失败都会
删除临时文件，已有目标文件保持原内容；未带 `--force` 时目标已存在会在扫描
（`query`）或打开数据库（`bridge query`）之前报错：
`--out: "FILE" exists (use --force to replace it)`。空路径、`--out=-` 与无
`--out` 的 `--force` 同样在扫描/开库前拒绝（stdout 用省略 `--out` 表示）。

`--stats`（两个查询命令）与错误诊断仍只写 stderr，不会被重定向进 `--out`
文件或 gzip 流。`--gzip` 只改变字节流压缩，不改变文件名、内容或格式；解压后
与不带 `--gzip` 的 stdout 模式逐字节一致。`--format` 的六种格式、`--agg`
聚合、`--limit`、`--index`、`bridge query --raw` 与既有过滤语义全部不变。
`tail` 的输出参数见 §19（T-71）；`stats`、`index` 与
`bridge sync/stats/prune/info` 不接受这三个标志。

## 20. `stats` 原子输出与 gzip（T-72 追加）

> 2026-12-21 追加；§1–§19 的编号、正文与默认输出不变。§18/§19 中
> `stats` 不接受 `--out`/`--gzip`/`--force` 以及 `bridge stats` 不在范围内的
> 描述属于当时能力，现由本节补充：`tracekit stats` 与 `tracekit bridge stats`
> 都接受同一组输出参数。

| 参数 | 取值 | 说明 |
| --- | --- | --- |
| `--out FILE` | 文件路径 | 把本来写 stdout 的同一份 stats 输出（文本或 `--json`）写到 `FILE`，stdout 为空；自动创建父目录；成功后原子提交 |
| `--gzip` | 布尔 | 用标准 gzip 流包裹输出；可与 `--out` 组合，也可单独压缩 stdout 供管道消费 |
| `--force` | 布尔 | 允许 `--out` 替换已存在文件；必须与 `--out` 一起使用 |

- **字节一致**：`stats --out FILE`（含 `--by`、`--top`、`--json` 与全部过滤/
  索引参数）和 `bridge stats --out FILE`（含 `--by`、`--top`、`--json`）写出的
  文件与不带 `--out` 的 stdout 模式逐字节相同；`--gzip` 解压后同样是这份字节。
- **原子与覆盖**：`--out` 写目标目录内 `.NAME.tmp-*` 临时文件，全部成功后才
  `chmod 0644` 并原子 rename；未加 `--force` 时已有目标报
  `--out: "FILE" exists (use --force to replace it)`。空白路径、`--out=-` 与无
  `--out` 的 `--force` 在扫描/打开数据库前失败（退出码 `1`、stdout 为空）。
  来源缺失、坏行、缺库或写入失败会清理临时文件，已有目标保持原内容且不新建目标。
- **范围**：`stats` 仍不提供 CSV/列选择与 `--agg`；`bridge stats` 仍不改变
  默认 `--by event` 文本行与 JSON 形状。`index`、`bridge sync|prune|info`
  不接受这三个参数。

示例：

```bash

# 原子落盘 + gzip；解压后与直接输出 stdout 相同
tracekit query --dir ./traces --level error --format jsonl \
  --gzip --out ./errors.ndjson.gz

# 直接压缩 stdout 交给管道
tracekit query --dir ./traces --event 'http.*' --format csv --gzip > http.csv.gz

# 明确覆盖已有导出文件
tracekit query --dir ./traces --agg p95 --agg-field dur --group-by event \
  --format csv --out ./p95.csv --force

# 桥查询复用同一输出目标；--stats 计数仍留在 stderr
tracekit bridge query --db ./trace.db --agg count --group-by level \
  --stats --out ./counts.jsonl

# 文本汇总原子落盘并压缩
tracekit stats --dir ./traces --by kv:queue --top 0   --gzip --out ./stats.txt.gz

# JSON 汇总原子替换已有文件
tracekit stats --dir ./traces --json --out ./stats.json --force

# 历史库统计同样支持 --out/--gzip/--force
tracekit bridge stats --db ./trace.db --by parent --top 0   --json --gzip --out ./bridge-stats.json.gz
```

验证命令追加：

```bash
go test ./cmd/tracekit -run 'TestT71|TestBridgeQueryFormatsMatchQueryOutput|TestTailFormatsMatchQueryOutput' -count=1 -v
go test . -run 'TestT71ExportFormatNormalizationSharedByCoreAndCLI|TestT71TopLevelUsageListsFullKVAndFormats' -count=1 -v
go test ./cmd/tracekit -run 'TestStatsOut|TestStatsBy|TestBridgeStats' -count=1 -v
```

## 20. 导出格式名大小写与空白归一（T-72-par-sdk 追加）

> 2026-12-21 追加；§1–§19 的编号、正文与默认输出不变。§4 的 `--format`
> 与 §18 的 `tail --format csv` 由本节补充统一归一规则：`--format` 的格式
> 名及别名先裁剪首尾空白再按大小写不敏感匹配，与 Go 核心/SDK 和 Python
> SDK 的全部导出入口一致；未知格式仍在扫描/开库/写表头前失败（退出码 `1`、
> stdout 为空，错误回显原始输入）。

- **统一入口**：`query`、`bridge query`、`tail` 分别复用
  `normalizeQueryFormat`/`normalizeTailFormat`；`--format ' CSV '`、
  `--format JSON`、`--format Json-Arr`、`--format NDJSON` 与规范名输出
  逐字节一致；`tail` 仍额外支持 `raw` 并拒绝 `json-array`。
- **顶层帮助同步**：`tracekit --help` 的 Query flags 现在列出
  `jsonl|json-array|csv|text|table|logfmt`、`json/ndjson` 与
  `array/json-arr` 别名及大小写不敏感说明；Selection flags 的 `--kv`
  同步补齐 `k<=n`、`k>n`、`k<n` 与 `!k`，与 `tracekit query --help` 一致。
- **向后兼容**：默认格式、别名语义、六格式字节、CSV 列选择、`--out`/
  `--gzip`、`--agg` 与 `tail` 流式行为不变。
