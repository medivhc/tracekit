# Changelog

All notable changes to tracekit are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

The event schema version (`Event.Version`, JSON `v`) is independent of the module
version and remains `1`.

## [Unreleased]

### Added

- `stats` / `bridge stats` 原子输出与 gzip（T-72）：`tracekit stats` 与
  `tracekit bridge stats` 新增与 `query`/`bridge query`/`tail` 共享的
  `--out FILE`、`--gzip`、`--force`；省略时 stdout 文本与 `--json` 输出逐字节
  不变。`--out` 自动创建父目录、写目标目录 `.NAME.tmp-*` 临时文件并在全部
  成功后 `chmod 0644` + 原子 rename，默认拒绝覆盖已有文件（`--force` 替换）；
  `stats` 的文本/`--by`/`--top`/`--json` 与 `bridge stats` 的文本/`--json`
  文件内容与 stdout 模式逐字节一致，`--gzip` 可压缩文件或 stdout 且解压后一致。
  空白路径、`--out=-`、无 `--out` 的 `--force` 与已存在目标（未加 `--force`）
  在扫描/打开数据库前失败（退出码 `1`、stdout 为空）；坏行/缺来源/缺库/写入
  失败清理临时文件并保持已有目标、不创建新目标。顶层 usage 的 Stats flags 与
  `bridge` 帮助同步列出三个标志；`index`、`bridge sync|prune|info` 不接受这些
  参数。新增 `cmd/tracekit/stats_out_test.go` 覆盖文本/JSON/`--by` 与 stdout
  对照、gzip 文件与 stdout、覆盖保护与失败目标保持、早期校验与帮助；未改变
  默认 stats 输出、`query`/`bridge query`/`tail` 行为、NDJSON `v:1`、
  SQLite schema v1、SDK API 或 `baseline.json`。
- `tail` 原子输出与 gzip（T-71）：`tracekit tail` 新增与 `query`/
  `bridge query` 共享的 `--out FILE`、`--gzip`、`--force`；省略时 stdout
  字节不变。`--follow=false` 快照在退出时原子提交，文件内容与 stdout 模式
  （raw/jsonl/csv/text/table/logfmt、`--columns`、`-n`、`--last`）逐字节一致；
  默认 follow 写同目录临时文件并在每个轮询周期 Flush（`--gzip` 执行 sync
  flush），收到 `SIGINT`/`SIGTERM`/context 取消后关闭 gzip 并原子发布，
  stdout 为空、CSV/table 表头仍只写一次。空白路径、`--out=-`、无 `--out`
  的 `--force` 与已存在目标（未加 `--force`）在写表头/校验来源前失败
  （退出码 `1`、stdout 为空）；来源/写入失败清理临时文件并保留已有目标。
  `outputSink.Flush` 供流式命令复用；`tail` 仍不支持 `--agg`/
  `--format json-array`/`--stats`。新增 `cmd/tracekit/tail_out_test.go` 覆盖
  快照逐字节/自定义列、gzip 文件与 stdout、覆盖保护与失败目标保持、早期
  校验、follow 正常停止原子提交与 gzip 跟随、帮助文本；未改变默认 `tail`
  跟随/轮转/截断/回涨语义、`query`/`bridge query` 输出、NDJSON `v:1`、
  SQLite schema v1、SDK API 或 `baseline.json`。
- 导出格式名跨端归一（T-72-par-sdk）：`tracekit.Export`/`ExportFile`/`NewEventEncoder`
  与 Go SDK `Runtime.Export`/`ExportFile` 的 `Format`，以及 Python 旧式
  `Reader.export`/源优先 `export(dir, dest)` 的 `format`，现与 CLI
  `query`/`bridge query`/`tail` 和新式 Python `export`/`export_file`/
  `EventEncoder` 一致：先裁剪首尾空白再按大小写不敏感匹配
  `jsonl`/`json-array`/`csv`/`text`/`table`/`logfmt` 及 `json`/`ndjson`/
  `array`/`json-arr` 别名；未知格式仍保留原始输入回显（Python 旧式路径继续
  抛 `QueryError`，其余抛 `ExportError`，Go 核心/SDK 保持原有前缀与 120 字节
  诊断预算）。同步补齐 `tracekit --help` 顶层用法：Query `--format` 列出
  六格式、别名与大小写说明，Selection `--kv` 补齐 `k<=n`/`k>n`/`k<n`/`!k`。
  新增 `t71_consistency_test.go`、
  `sdk/go/tracekitx/t71_consistency_test.go` 与
  `sdk/python/tests/test_t71_format_normalization.py` 覆盖 core/Go SDK/
  Python 五条导出路径/CLI 逐字节一致与早期错误；本次不改 NDJSON `v:1`、
  SQLite schema v1、CSV 默认八列、gzip/原子写、`tail` 默认 `raw` 与既有
  公开 API，文档追加 `docs/contract-matrix.md` §22、
  `docs/api-reference/{cli,core,python}.md` 顺延节、`docs/ROADMAP.md` §22 与
  `docs/acceptance/t72-par-sdk.md`。
- `tail` 流式 CSV 输出与列选择（T-70）：`tracekit tail --format csv` 接受
  与 `query --format csv` 相同的输出编码，流式写出一次表头后逐事件写行；
  `--columns LIST` 复用 `query`/`bridge query` 的列选择标志与校验（逗号分隔、
  可重复、裁剪空白、保留顺序；合法列 `ts,ts_ns,level,event,trace,span,parent,kv`，
  省略时默认八列）。`-f=false` 快照与 `query --format csv` 对同一过滤/列列表
  逐字节一致，`-n N` 取最近 N 行但表头只写一次；follow 模式启动时写一次表头，
  之后追加/轮转的新事件继续按行输出且不重复表头；`--project` 过滤保持，CSV
  不附加 `project` 列。显式空列表、未知列、重复列、非 `--format csv` 与
  `--json` 冲突在写出任何内容/校验来源前失败（退出码 `1`、stdout 为空）。
  `--format json-array` 仍因持续流无结束边界被拒绝；未改变默认 `raw`、
  `jsonl`/`text`/`table`/`logfmt`、`tail` 的跟随/轮转/截断/`--last` 语义、
  NDJSON `v:1`、SQLite schema v1、SDK API 或 `baseline.json`。新增
  `cmd/tracekit/tail_csv_test.go` 覆盖快照与 query/SDK 逐字节一致、自定义列
  顺序、过滤、`-n`、follow 单表头、早期校验与帮助。
- CLI CSV 列选择（T-69）：`tracekit query --format csv` 与
  `tracekit bridge query --format csv` 新增 `--columns LIST`（逗号分隔、可重复，
  裁剪名字两侧空白并保留列顺序），合法列为
  `ts,ts_ns,level,event,trace,span,parent,kv`，与核心 `EventCSVHeader`/SDK
  `ExportOptions.Columns` 同一集合；省略 `--columns` 时保持默认八列与既有字节，
  显式列表下 `query`、`bridge query` 与 SDK 导出逐字节一致，并可与
  `--out`/`--gzip`/`--stats` 组合。空列表、未知列、重复列、非 `--format csv`、
  与 `--agg` 同用及 `bridge query --raw` 同用均在扫描/开库前失败（退出码 `1`、
  stdout 为空，不创建 `--out` 目标或数据库）；`--agg` 聚合 CSV 仍固定八列，
  `tail`/`stats`/`index`/`bridge sync/stats/prune/info` 不接受该标志。
  `query --help`、顶层 usage、`bridge` 帮助与 `--examples` 同步列出用法；新增
  `cmd/tracekit/columns_test.go` 覆盖列顺序/重复/裁剪、与核心 `Export` 字节
  parity、过滤与 `--gzip`/`--out`、早期校验、bridge parity 与帮助。文档追加
  `docs/api-reference/cli.md` §17、`docs/query-cli-guide.md` §8、
  `docs/api-reference.md` 追加节、`docs/contract-matrix.md` §19 与
  `docs/ROADMAP.md` §19；不改变默认输出、既有格式/聚合/过滤语义、NDJSON
  `v:1`、SQLite schema v1、Go/Python SDK API 或 `baseline.json`。
- CLI 原子输出与 gzip 压缩（T-67）：`tracekit query` 与 `tracekit bridge query`
  （逐行/`--raw` 与 `--agg` 路径）新增 `--out FILE`、`--gzip`、`--force`，与 SDK
  `ExportFile`/`export_file` 的临时文件 + 原子 rename、覆盖保护和标准 gzip 对齐。
  新增 `cmd/tracekit/output.go` 的共享 `outputOptions`/`outputSink`：省略 `--out`
  时 stdout 逐字节不变；`--out` 自动创建父目录，写 `.NAME.tmp-*` 临时文件，
  flush/关闭 gzip/`chmod 0644`/rename 全部成功后才发布，扫描/格式化/写入失败或
  `Abort` 均清理临时文件并保持已有目标原内容；未加 `--force` 时已有目标、
  空路径、`--out=-` 与无 `--out` 的 `--force` 在扫描/打开数据库前报错。
  `--gzip` 可压缩 `--out` 文件或 stdout 流，解压后与未压缩输出逐字节一致；
  `--stats` 计数行与错误诊断仍只写 stderr，`bridge query` 无效输出参数不会建库。
  `query --help`、顶层 usage 与 `bridge` 帮助同步列出新标志与示例；新增
  `cmd/tracekit/output_test.go` 覆盖六格式/聚合 parity、gzip 文件与 stdout、
  覆盖保护与失败清理、早期校验、`--stats` 隔离及 bridge query parity。文档追加
  `docs/api-reference/cli.md` §16、`docs/query-cli-guide.md` §7、
  `docs/contract-matrix.md` §18、`docs/api-reference.md` 追加节与
  `docs/ROADMAP.md` §18；不改变默认 stdout、既有格式/聚合/过滤语义、NDJSON
  `v:1`、SQLite schema v1、SDK API 或 `baseline.json`。
- CLI 原子输出与 gzip 压缩（T-73）：`tracekit query` 与 `tracekit bridge query`
  （逐行/`--raw` 与 `--agg` 路径）新增 `--out FILE`、`--gzip`、`--force`，与 SDK
  `ExportFile`/`export_file` 的临时文件 + 原子 rename、覆盖保护和标准 gzip 对齐。
  新增 `cmd/tracekit/output.go` 的共享 `outputOptions`/`outputSink`：省略 `--out`
  时 stdout 逐字节不变；`--out` 自动创建父目录，写 `.NAME.tmp-*` 临时文件，
  flush/关闭 gzip/`chmod 0644`/rename 全部成功后才发布，扫描/格式化/写入失败或
  `Abort` 均清理临时文件并保持已有目标原内容；未加 `--force` 时已有目标、
  空路径、`--out=-` 与无 `--out` 的 `--force` 在扫描/打开数据库前报错。
  `--gzip` 可压缩 `--out` 文件或 stdout 流，解压后与未压缩输出逐字节一致；
  `--stats` 计数行与错误诊断仍只写 stderr，`bridge query` 无效输出参数不会建库。
  `query --help`、顶层 usage 与 `bridge` 帮助同步列出新标志与示例；新增
  `cmd/tracekit/output_test.go` 覆盖六格式/聚合 parity、gzip 文件与 stdout、
  覆盖保护与失败清理、早期校验、`--stats` 隔离及 bridge query parity。文档追加
  `docs/api-reference/cli.md` §20、`docs/query-cli-guide.md` §11、
  `docs/contract-matrix.md` §22、`docs/api-reference.md` 追加节与
  `docs/ROADMAP.md` §22；不改变默认 stdout、既有格式/聚合/过滤语义、NDJSON
  `v:1`、SQLite schema v1、SDK API 或 `baseline.json`。
- 测试稳定性修复（T-67）：定位 build-machine 上 `go test ./...` 偶发 FAIL 来自
  `TestEmitHotPathBudget` 的绝对 200ns wall-clock 门槛在共享主机受调度/缓存竞争
  影响（空闲约 111–131ns/op、0 allocs；受控 20 忙循环负载下 214ns/op 误报）。
  `hotpath_budget_test.go` 改为同机独立校准循环（`time.Now` + 256B 拷贝 +
  atomic）与 200×5000 短块交错取最优，预算取 `max(200ns, reference×7)`，保留
  原 200ns 下限、0 alloc 断言与 `AllocsPerRun` 确定性采样；新增
  `TestHotPathBudgetRelativeMath` 与 16x 慢循环正控
  `TestHotPathBudgetRejectsRegression`。修复后在 200 忙循环下 5/5 通过，不改生产
  代码、公开 API、NDJSON `v:1`、SQLite schema v1 或 `bench/baseline.json`。
  新增验收记录 `docs/acceptance/t67-par-flake.md` 并在 `docs/index.md` /
  `mkdocs.yml` 加入口。
- 文档索引与示例同步（T-66）：以 `origin/main@a974949` 为基线，只追加文档层
  导航与示例，不改运行时、公开 API、NDJSON `v:1`、SQLite schema v1 或
  `baseline.json`。`docs/ROADMAP.md` 追加 §16 记录本轮范围与验收标准；
  `docs/benchmarks.md` 追加 §52 给出 §1–§51 主题索引与基线/桥聚合/桥保留/分组
  聚合复现命令（不新增测量数字）；`docs/api-reference.md` 追加参考页章节索引
  （T-58–T-65）与按任务找示例入口，四个分页末尾顺延编号追加索引与可复制示例：
  `core.md` §12（段索引 + `ExportFile` table 导出）、`go-sdk.md` §9
  （`AggregateGroups` + 导出）、`python.md` §17（写入 → `Store.sync_dir` →
  `aggregate_groups` → `prune` dry-run）与 `cli.md` §14（T-61–T-65 命令）。
  新增验收记录 `docs/acceptance/t66-par-docs.md` 并在 `docs/index.md` /
  `mkdocs.yml` 加入口，记录本分支实际执行的构建、vet、全量测试与文档检查结果。
- `tail --last` 初始快照窗口（T-66）：`tail` 此前通过共享 `filterOptions` 注册
  `--last` 却在 `runTailContext` 明确拒绝（“use -n for a bounded snapshot”）。
  T-66 实现与 `query`/`stats` 相同时间语法的 `--last D`，但语义明确限定为
  **初始快照**窗口 `[now-D, now]`：`-f=false` 只输出该窗口内命中再按 `-n`
  取最近 N 条；默认 follow 先输出窗口内快照，随后清除 `--last` 生成的
  `Since`/`Until` 再跟随后续事件，避免 `until=now` 把启动后追加的新事件永久
  过滤。显式 `--since`/`--until` 在快照与 follow 中仍生效，且与 `--last`
  互斥；非法/负时长与冲突在输出前失败（退出码 `1`、stdout 为空、stderr
  带 `tracekit tail:` 前缀）。新增 `cmd/tracekit/tail_last_test.go`（窗口
  边界、follow 不饿死、参数校验），更新 `query_test.go::TestTailShorthandNoFollow`
  与 `exit_contract_test.go` 的 `tail-last-conflict` 契约，顶层 `Tail flags`
  帮助补充 `--last` 说明。文档追加 `docs/api-reference/cli.md` §15、
  `docs/query-stats-tail-agg.md` §8、`docs/contract-matrix.md` §17 与
  `docs/ROADMAP.md` §17；不改运行时、Go/Python SDK、SQLite 桥、NDJSON
  `v:1`、schema v1 或 `baseline.json`。
- 桥保留组合计数修复（T-65）：T-64 的 `Store.Prune`/`Store.prune`/`bridge prune`
  在同一个 pass 同时按时间界或 `--source` 删除事件并带
  `DropEmptySources`/`--drop-empty-sources` 时，`SourcesDeleted` 在事件
  `DELETE` 之前统计，只计入原本就已空的 `ingest_state` 行；本 pass 刚清空的
  source 会被真实删除却不计入 dry-run 预测或结果，导致 `--dry-run` 与真实执行
  计数不一致、`SourcesAfter` 大于实际。T-65 在 Go `bridge/prune.go` 用
  `pruneWhereFor("e", ...)` + correlated `NOT EXISTS` 投影事件删除后仍保留的
  source，在 Python `bridge.py` 用 `_prune_where(..., alias="e")` 生成同一谓词；
  真实执行在事件删除后于同一事务内统计并删除空 `ingest_state` 行并回填计数，
  dry-run 保持只读。已有空 source 与本次新清空的 source 均计入；显式纪元界
  （`HasBefore`/`before_ns=0`）加清空 source 不会误删仍有事件的 source。
  `PruneResult` 八字段、CLI 文本/JSON 形状、严格时间边界、offset 保留与
  `VACUUM` 时机均不变。新增/扩展测试：`bridge/prune_test.go`
  `TestPruneDropEmptySourcesCombinedWithEventDelete`、`cmd/tracekit/bridge_prune_test.go`
  `TestBridgePruneDryRunDropEmptySourcesCountsNewlyEmptied`、Python
  `test_bridge_prune.py` 3 例、`t64_prune_parity_test.go` 9 组 dry-run parity 与
  `t65_prune_parity_test.go::TestT65PruneDropEmptyCombinedGoPythonParity`；
  `bridge/prune_bench_test.go` 新增 `BenchmarkPruneDryRunDropEmpty`（2.07–3.57 ms，
  2000 B/op，61 allocs/op，见 `docs/benchmarks.md` §51）与
  `TestPruneBenchWorkloadDropEmptyProjectsTwoSources`。文档追加
  `docs/contract-matrix.md` §16、`docs/benchmarks.md` §51、
  `docs/api-reference/cli.md` §13、`docs/p5-bridge.md` §14、
  `docs/python-sdk/bridge.md` §12、`docs/api-reference/python.md` §16、
  `docs/ROADMAP.md` §15；不改变 NDJSON `v:1`、SQLite schema v1、既有输出或
  `baseline.json`。
- 桥保留与清理（T-64）：保留策略此前只存在于 `docs/p5-bridge.md` §7 的手写
  `DELETE FROM events ...` + `VACUUM` 与 `DELETE FROM ingest_state ...` 两条
  SQL 里，dry-run 要自己 `SELECT COUNT(*)` 预演，`ingest_state` 删错会让历史
  分段被重新灌回。新增 `bridge/prune.go` 的 `PruneOptions`/`PruneResult`/
  `Store.Prune`：时间界（`ts_ns < BeforeNS`，严格小于，边界那一刻保留）、
  按 `Sources` 限制、`DropEmptySources`、`Vacuum`、`DryRun` 五个维度，谓词由
  `pruneWhere` 统一生成并被 `COUNT`/`DELETE` 共用，所以 dry-run 与真实执行
  不可能对命中行产生分歧；`resolvePruneSources` 把拼错的 source 变成错误而
  不是“删 0 行”。CLI 新增 `bridge prune --db FILE [--before TIME | --keep D]
  [--source SEG] [--drop-empty-sources] [--vacuum] [--dry-run] [--json]`，参数
  全部在 `bridge.Open` 之前校验（缺库、非法时间、未知 source 退出码 `1` 且
  stdout 为空，不会顺手建库），`--keep` 复用 `parseAgo`、`--before` 复用
  `parseCLITime`，与 `query --last`/`--since` 同一套时间解析；顶层 usage 与
  `bridge` 子命令列表补上 `prune`（此前 `tracekit help` 仍写
  `sync|query|stats|info`）。Python
  `tracekit_embed.bridge.Store.prune(before_ns=…, before=…, sources=…,
  drop_empty_sources=…, vacuum=…, dry_run=…)` 返回 `PruneResult`，用
  `BEGIN IMMEDIATE` 走写路径，与 Go 同谓词、同计数、同 `ingest_state` 策略，
  `__all__` 同步导出。默认只删事件、保留 `ingest_state` offset，因此重 sync
  既不重读保留的历史也不会把删掉的行灌回来；只有 `--drop-empty-sources`/
  `drop_empty_sources` 才清 source 行。`PruneOptions.HasBefore`（Python
  `before_ns` 默认改为 `None`）把“未设时间界”与“时间界是 1970-01-01”分开：
  此前 `--before 1970-01-01T00:00:00Z --source SEG` 会因 `BeforeNS == 0` 被当成
  “不设界”而删掉整个分段，现在删 0 行。新增 `bridge/prune_test.go`、
  `cmd/tracekit/bridge_prune_test.go`、`t64_prune_parity_test.go`（Go 与
  Python 对同一库的 6 组 dry-run 计数逐项相同、真实执行保留行逐条相同）、
  `sdk/python/tests/test_bridge_prune.py`（12 例，含纪元界 4 例），以及
  `bridge/prune_bench_test.go`
  的 `BenchmarkPruneDryRun`（0.41–0.75 ms）、`BenchmarkPruneDelete`（删
  10000 行 59–127 ms）、`BenchmarkPruneDeleteVacuum`（71–145 ms），
  并用 `TestPruneBenchWorkloadDeletesHalf` 钉住 20000 行删一半的语料（见
  `docs/benchmarks.md` §49）。文档追加 `docs/api-reference/cli.md` §12、
  `docs/p5-bridge.md` §13（§7 两条手工 SQL 加指向）、
  `docs/python-sdk/bridge.md` §11、`docs/api-reference/python.md` §14、
  `docs/contract-matrix.md` §14、`docs/ROADMAP.md` §13；不改变 NDJSON
  `v:1`、SQLite schema v1、既有查询/导出/聚合语义或 `baseline.json`。
- 桥聚合对齐（T-63）：`bridge query` 原先只能逐行输出事件，算 `sum dur` 或按
  事件分组求 `p95` 必须先导出再交给 `query --agg`。新增 `bridge/agg.go` 的
  `AggModes`/`NormalizeAggMode`/`NormalizeAggGroupBy`/`AggResult`/
  `Store.Aggregate`/`Store.AggregateGroups`：模式集合
  `count|sum|avg|p50|p90|p95|p99` 与 `query --agg` 相同，实现直接复用
  `QueryWithStats` 的行路径（SQL 下推 + `tracekit.MatchEvent`），因此过滤、
  `limit` 与 `ScanStats` 语义不需要第二套实现；分组键复用 `internal/agg` 的
  `GroupKey`/`KVGroupKey`/`NumericValue`/`NearestRank`，与 `stats --by`、
  `query --agg --group-by` 逐字节一致。CLI `bridge query` 接受
  `--agg`/`--agg-field`/`--group-by`/`--top`，依赖校验同 `query`（`--raw` 与
  `--agg` 互斥，非法模式/空字段/空或未知维度/负 `--top` 在打开数据库前失败），
  输出复用 `writeAggResults` 的六个格式化器，与 `query --agg` 逐字节一致。
  Python `tracekit_embed.bridge.Store` 新增
  `aggregate`/`aggregate_groups`/`AGG_MODES`/
  `normalize_aggregate_mode`/`normalize_aggregate_group_by`，复用 `_read` 的
  `AggResult`、`_group_key`、`_parse_kv_number`、`_nearest_rank`，`__all__`
  同步导出。新增 `bridge/agg_test.go`、`cmd/tracekit/bridge_agg_test.go`
  （11 组与 `query --agg` 的 stdout parity）、`t63_agg_parity_test.go`
  （Go 固定期望 + 与 NDJSON 独立聚合逐行 parity）、
  `t63_py_agg_parity_test.go`（Python 子进程逐行 parity，kv 语料含布尔/浮点/
  带空格字符串，已用变异验证）、`sdk/python/tests/test_bridge_aggregate.py`，
  以及 `bridge/agg_bench_test.go` 的 `BenchmarkBridgeAggregate`（20k 事件，
  `count` 130 ms / `sum` 121 ms / `avg` 126 ms / `p95` 126 ms）与
  `BenchmarkBridgeAggregateGroups`（六维度 115–148 ms，见
  `docs/benchmarks.md` §48）。文档追加 `docs/api-reference/cli.md` §11、
  `docs/p5-bridge.md` §12、`docs/python-sdk/bridge.md` §10、
  `docs/api-reference/python.md` §13、`docs/contract-matrix.md` §13、
  `docs/ROADMAP.md` §12；不改变 NDJSON `v:1`、SQLite schema v1、既有查询/
  导出语义或 `baseline.json`。
- SDK 分组聚合读侧基准（T-61 复核）：`Runtime.AggregateGroups` 与
  `aggregate_groups` 的公开语义不变，本轮只补读侧基准与独立 oracle 守卫。
  新增 `sdk/go/tracekitx/agg_groups_bench_test.go`：`TestAggregateGroupsFixedWorkloadOracle`
  直接遍历 `bench/workload.At(i)` 复算 level/event/kv:queue 分布，逐组核对
  `Events/Samples/Skipped/Value`、`count` 的样本口径、行序（值降序、组名
  升序）与 `top` 前缀；三个基准（`CountLevel`/`P95DurLevel`/`KVPath`）每轮
  断言组数（4/4/600），组数不符即 `b.Fatal`。新增
  `sdk/python/bench/bench_agg_groups.py`（自带 `oracle()` 复算，额外核对
  `top` 前缀、整语料事件守恒与 `scan()` 计数；`--quick --json` 的 stdout 单
  JSON 文档、stderr 进度、四用例键与正值范围由
  `sdk/python/tests/test_bench_agg_groups.py` 固定，并含
  `test_wrong_oracle_makes_the_benchmark_fail` 证明校验非硬编码）。实测见
  `docs/benchmarks.md` §50；文档追加 `docs/contract-matrix.md` §15、
  `docs/api-reference/core.md` §11、`docs/api-reference/python.md` §15、
  `docs/sdk-py-contract.md` §14、`docs/ROADMAP.md` §14；不改变 NDJSON `v:1`、
  SQLite schema v1、公开 API 或 `baseline.json`。
- 桥接分组维度对齐（T-62）：`bridge stats --by` 原先只接受
  `level|event|none`，而 NDJSON 侧 `stats --by` 在 T-61 已扩展到
  `level|event|span|trace|parent|kv:KEY|none`。新增 `bridge/group.go` 的
  `GroupDimensions`/`NormalizeGroupDimension`/`Store.GroupCounts`：id/级别/事件
  维度直接对索引列 `GROUP BY`（列内已是 `tkwire.FormatID` 的 `0`/`0x…` 拼写），
  `kv:KEY` 逐行解码 `kv` 列（`json.Decoder` + `UseNumber` 保留数字字面量）后走
  新增的 `agg.KVGroupKey`，缺键归入 `(missing)`；`none`/省略返回 `nil` 不输出
  分组行，非法维度在打开数据库前失败。CLI `bridge stats` 同步接受新维度，
  `--json` 增 `groups`（`none` 时省略），`level`/`event` 保留历史专用行，
  其余维度输出 `<dim>\t键=计数 …`，默认 `--by event` 输出逐字节不变。Python
  `tracekit_embed.bridge.Store.group_counts` 与
  `GROUP_DIMENSIONS`/`normalize_group_dimension` 提供同维度、同键、同错误文案，
  `__all__` 同步导出。新增 `bridge/group_test.go`、
  `cmd/tracekit/bridge_stats_by_test.go`（与 `stats --by` 逐键 parity）、
  `t62_group_parity_test.go`（Go 固定期望 + Python 子进程逐键 parity，kv 语料
  含布尔/浮点/带空格字符串，已用变异验证能发现渲染漂移）、
  `sdk/python/tests/test_bridge_group_counts.py`，以及
  `bridge/group_bench_test.go` 的 `BenchmarkGroupCounts`（20k 事件，六维度
  `level` 8.2 ms / `event` 1.3 ms / `trace` 5.7 ms / `span` 16.4 ms /
  `parent` 20.4 ms / `kv:queue` 50.4 ms，见 `docs/benchmarks.md` §47）。
  文档追加 `docs/api-reference/cli.md` §10、`docs/p5-bridge.md` §11、
  `docs/python-sdk/bridge.md` §9、`docs/contract-matrix.md` §12、
  `docs/ROADMAP.md` §11；不改变 NDJSON `v:1`、SQLite schema v1、既有查询/
  导出语义或 `baseline.json`。
- SDK/文档/基准收尾：Python 读侧保守行级头部预筛选文档/契约矩阵复核与隔离
  微基准（T-58）：承接 T-57 Python 读侧预筛选，核对
  `sdk/python/tracekit_embed/_prefilter.py`、`_read.py` 的 `_scan` 与
  `_export.py`，确认 `docs/contract-matrix.md` §5 五行契约、
  `docs/sdk-py-contract.md` §9、`docs/api-reference/python.md` §8 与
  `sdk/python/tests/test_prefilter.py` 的触发/尾部规范校验/保守回退/诊断统计/
  `limit`/辅助对齐说明一致；早期小节“Python 仍整行 `json.loads`”标注为
  T-57 前历史表述并由 §5/§40 及追加补记指向取代（不改写原编号与正文）；新增
  `sdk/python/bench/bench_prefilter.py` 隔离微基准（规范拒绝/命中/复杂 glob
  与转义/重排/空白/嵌套 `kv` 保守回退共 11 个场景，5 轮中位
  0.12–3.26 µs/行）及 `sdk/python/tests/test_bench_prefilter.py` JSON 契约
  用例；实测与复现命令追加到 `docs/benchmarks.md` §42，并在
  `docs/contract-matrix.md` §7、`docs/ROADMAP.md` §6、
  `docs/api-reference/core.md` §8、`docs/sdk-py-contract.md` §10、
  `docs/api-reference/python.md` §9 与 `bench/README.md` 末尾追加记录；
  不改变运行时、NDJSON `v:1`、公开 API、SQLite schema v1 或
  `baseline.json`。
- SDK/文档/基准收尾：`Scan` 保守行级头部预筛选文档/契约矩阵复核与基准
  （T-57）：承接 T-56，核对 `prefilter.go`/`scan.go` 与
  `docs/contract-matrix.md` §1.4/§2、`docs/api-reference/core.md`、`docs/DESIGN.md`、
  `docs/query-cli-guide.md` 及 T-56 基准描述，确认“可证明不匹配 + 整行
  `json.Valid` + 不确定输入回退完整解码”的边界、诊断/统计/`Limit` 语义和
  Python 读侧未使用预筛选的说明一致；补充独立微基准
  `prefilter_bench_test.go` 的 `BenchmarkRejectHeaderLine`（规范化拒绝/命中/
  转义值/折叠键/复杂 glob 回退六个子场景，均 0 B/op、0 allocs/op），实测与
  复现命令追加到 `docs/benchmarks.md` §41（不改动既有 §39/§40 编号），并在
  `docs/contract-matrix.md` §6、`docs/ROADMAP.md` §5 与 `bench/README.md` 末尾
  追加 T-57 复核记录；不改变运行时、NDJSON `v:1`、公开 API、SQLite schema v1
  或 `baseline.json`。
- 查询读侧保守行级头部预筛选（T-56）：Go 核心 `Scan`/`Query`/`Export` 在存在
  头部过滤（`Since/Until`、`MinLevel/Levels`、`Trace/Span/Parent`、`Event`）时，
  先经新文件 `prefilter.go` 轻量扫描顶层字段，只有可证明头部不匹配且整行
  `json.Valid` 通过时才跳过 `decodeWireHeader`；畸形行仍走完整解码并保留
  `path:line` 诊断、`BadLines`/`Skipped` 统计，转义/非 ASCII/大小写折叠键、
  字段类型不符、仅 `ts` 时间回退与复杂事件 glob 均自动回退，命中/`kv` 过滤、
  `Limit`、`ScanStats`、`DecodeLine` 及 SDK/CLI 输出不变。新增
  `prefilter_test.go` 覆盖过滤器等价、错误与统计、辅助函数对齐和混合语料
  对照；`BenchmarkScanFiltered` 中位 48.3→23.2 ms、分配 16.3 MB/298k→
  7.6 MB/82k allocs，0% 命中 `BenchmarkScanHeaderReject` 42.3→16.0 ms、
  260k→20k allocs，全量 `BenchmarkScan` 分配同档（见 `docs/benchmarks.md`
  §39）；同步契约矩阵 §1.4、API/DESIGN/query 指南、bench/README 与
  ROADMAP；不改变 NDJSON `v:1`、公开 API、SQLite schema 或 `baseline.json`。
- `tail` `copytruncate` 回涨指纹文档/契约矩阵复核与基准（T-55）：复核 T-54
  的 64 字节偏移前指纹检测，修复并行 squash 合并 `fc88e28` 覆盖掉的
  T-54-next `tail` CHANGELOG 条目与 `docs/contract-matrix.md` T-52/T-54 跟随行
  （恢复 `TestTailFollowsCopyTruncateRegrow` 与原地重写回涨/等长/告警/
  不重复输出语义），并修正 `docs/p1-query-extras.md` 仍只写 `size < offset`
  截断的旧描述；`cmd/tracekit/tail_bench_test.go` 新增
  `BenchmarkReadTailFingerprint`（4 KiB/16 MiB 分段末尾 64 字节读取，实测
  与复现命令记入 `docs/benchmarks.md` §38），同步 `bench/README.md`、
  `docs/ROADMAP.md` 与 benchmarks 页；不改变运行时、tail 输出格式、
  NDJSON `v:1` 或 `baseline.json`。
- `tail` 识别同 inode 原地重写/回涨（T-54）：跟随状态为每个分段额外保存偏移前
  64 字节指纹；同一文件在 `copytruncate` 后被重写并增长到旧偏移以上（或重写后
  等长）时，`os.SameFile` 与 `size < offset` 都无法察觉，现通过比较旧偏移前的
  指纹发现内容变化，从偏移 0 重读并在 stderr 输出 `rewritten in place, restarting
  at 0` 告警；正常追加（前缀不变）不会重复读取。新增
  `TestTailFollowsCopyTruncateRegrow` 覆盖原地截断重写回涨、告警、后续追加与
  无重复输出，同步 CLI API 参考、query CLI 指南、stats/tail 示例、
  `docs/p2-query-hardening.md`、契约矩阵、README、ROADMAP 与 CHANGELOG；不改变
  tail 输出格式、NDJSON `v:1` 或公开 API。
- 读侧延迟解码 `kv` 文档/契约矩阵复核与基准（T-54）：承接 T-53，补
  `docs/contract-matrix.md` §1.3 与 §2 的 `Scan` 头部过滤延迟解码语义及
  `decode_lazy_test.go` 用例引用，修正 `docs/query-cli-guide.md` “选择性过滤
  不能省解码”的旧表述并补 `docs/api-reference/core.md` 读侧行为说明；修复
  T-53 并行 squash 合并 `f7bfbf7` 覆盖掉的 T-53-next `CHANGELOG` 条目与
  `docs/benchmarks.md` 延迟解码基准段（`stats --index` 保留 §36，延迟解码整理
  为 §37），并恢复 `docs/ROADMAP.md` 指向；`bench_query_test.go` 新增
  `BenchmarkScanHeaderReject`（0% 头部命中、不构造 `kv` map）与
  `BenchmarkScanFilteredKV`（10% 头部命中后再 `kv` 过滤），实测记入
  `docs/benchmarks.md` §37 并同步 `bench/README.md`；不改变运行时、SQLite
  schema v1、NDJSON `v:1` 或 `baseline.json`。
- 查询读侧延迟解码 `kv`（T-53）：`Scan`/`Query`/`Export` 先解析顶层字段并执行
  `matchHeader`（时间窗、级别、trace/span/parent、事件名），未命中事件不再构造
  `kv` map，命中或需要 `kv` 过滤时再 `attachKV`；整行 `json.Unmarshal` 仍先
  完成完整语法校验，因此畸形行错误、`SkipBad` 计数、`DecodeLine` 与非对象 `kv`
  行为均不变。新增 `decode_lazy_test.go` 覆盖头部/`kv`/组合过滤、畸形行与
  非对象 `kv`；`BenchmarkScanFiltered` 分配由 40.9 MB/640k allocs 降至
  16.3 MB/298k allocs，中位耗时约降 15%（全量 `Scan` 同档），实测与复现命令
  记入 `docs/benchmarks.md` §37，并同步 `docs/ROADMAP.md`；不改变 NDJSON `v:1`、
  公开 API、SQLite schema 或 `bench/baseline.json`。
- SDK/文档/基准收尾：`stats --index` 与 `tail` 轮转跟随基准复核（T-53）：
  `bench/cli` 新增 `-suite stats`（`-suite all` 同时跑 query/bridge/stats），在
  同一份确定性语料上先建立段级索引，再运行 `all`/`event-glob`/`by-event-json`/
  `recent-window` 的 plain 与 `--index auto` 对照（`recent-window` 从时间线 95%
  起，使多段语料可跳过除末段外的全部分段），并新增
  `TestStatsScenariosCoverIndexAndPlaceholders` 锁定配对、占位符与格式参数；
  复核 T-52 文档与契约矩阵覆盖（`stats --index` 复用同一 `SegmentIndex` 跳过规则，
  `tail` 按文件身份 `os.SameFile` 识别 rename+recreate 与截断），修正
  `docs/p2-query-hardening.md` 过时的 `size < offset` 轮转描述并补充 Python 缓存
  文档的 CLI 回落引用；实测记入 `docs/benchmarks.md` §36，同步
  `bench/README.md`、README 与 `docs/ROADMAP.md`；不改变运行时、SQLite schema v1、
  NDJSON `v:1` 或 `baseline.json`。
- 文档契约与 `bridge query --format` 基准收尾（T-52）：契约矩阵 §1.2 的 SQLite
  桥子表新增 T-51 输出格式行，§2 可执行用例表新增
  `TestBridgeQueryFormatsMatchQueryOutput` 引用（六种格式与空结果逐字节对等、
  别名/默认值、`--raw` 原样回放、冲突与非法格式在输出前失败、格式化
  `--stats` 只写 stderr）。`bench/cli -suite bridge` 新增 `format-json-array-1000`、
  `format-csv-1000`、`format-text-1000`、`format-table-1000`、
  `format-logfmt-1000` 与 `format-table-1000 --stats` 六个场景，并扩展
  `TestBridgeScenariosCoverStatsRawAndPlaceholders` 锁定格式/统计覆盖；实测与
  复核记入 `docs/benchmarks.md` §35，同步 `bench/README.md`、`docs/p5-bridge.md`、
  README 与 `docs/ROADMAP.md`；不改变运行时、SQLite schema v1、NDJSON `v:1`
  或 `baseline.json`。
- SQLite 历史桥 `QueryWithStats` 双端基准与文档复核（T-51）：
  `bridge/fixed_bench_test.go` 为过滤、精确事件、精确 `Levels` 集合与
  `limit=100` 路径补齐 plain/`QueryWithStats` 对照基准并断言候选行/命中计数；
  `sdk/python/bench/bench_bridge.py` 新增 `query-all-stats`、
  `query-filtered-stats`、`query-exact-stats`、`query-levels-stats` 与
  `query-limit100-stats` 五个 `query_with_stats` 场景，校验 `lines`/`matched`
  与零值计数，同步扩展 `test_bench_json_contract.py` 锁定 JSON case schema。
  复核 T-49/T-50 文档与契约矩阵，在 `docs/contract-matrix.md` §2 补上 CLI-only
  `tail --format` 可执行测试引用，并把实测记入 `docs/benchmarks.md` §34，
  同步 `bench/README.md`、`docs/p5-bridge.md`、`docs/python-sdk/bridge.md`、
  Python API 参考、`sdk/python/README.md` 与 `docs/ROADMAP.md`；不改变运行时、
  SQLite schema v1、NDJSON `v:1` 或 `baseline.json`。
- CLI `tail` 输出格式对等（T-50）：`tracekit tail` 新增
  `--format raw|jsonl|text|table|logfmt`（默认 `raw` 原样回放），其余四种格式复用
  `query` 对应输出逐字节一致（`text`/`table`/`logfmt` 直接复用查询格式化器）；`table` 在启动时
  只写一次表头。`--json` 保持 `--format jsonl` 的别名并在 `--project` 时附加顶层
  `project` 归属；`json`/`ndjson` 是 `jsonl` 别名。`--json` 与其他 `--format`
  冲突、`json-array`/`csv` 因持续流没有结束边界而不支持，均在写出任何内容前以
  退出码 `1` 失败。新增 `TestTailFormatsMatchQueryOutput`、
  `TestTailFormatValidationAndJSONCompatibility`、
  `TestTailFormatProjectAttributionAndAliases`、`TestTailExplicitRawPreservesLine`
  与 `TestTailFollowFormatTableWritesHeaderOnce`，并同步顶层 usage、CLI API 参考、
  query CLI 指南、`docs/query-stats-tail-agg.md`、`docs/query-examples.md` 与
  `docs/contract-matrix.md`；不改变默认 `raw` 回放、过滤/跟随顺序或 NDJSON `v:1`。

- SQLite 历史桥基准与契约复核（T-50）：`bridge` 新增
  `BenchmarkBridgeQueryWithStatsFixedWorkload`（20k 固定语料，覆盖候选行/命中
  计数与 `Query` 同档时间/分配）；`bench/cli` 新增 `-suite query|bridge|all`，
  默认 `query` 保持既有输出，`bridge` 先在确定性 10 MB/100 MB 语料上建库再测
  `bridge query` 的过滤、`--level`、`--limit`、`--raw` 与对应 `--stats` 变体；
  复核 T-49 `bridge query --stats` 在 CLI/Python API 参考、`docs/p5-bridge.md`、
  `docs/python-sdk/bridge.md` 与 `docs/contract-matrix.md` §1.2 的语义一致，并在
  契约矩阵 §2 补上 Go/Python/CLI/互操作可执行用例引用；实测记入
  `docs/benchmarks.md` §33，同步 `bench/README.md`、README、`docs/ROADMAP.md`；
  不改变运行时行为、NDJSON `v:1` 或 `baseline.json`。
- SQLite 历史桥查询计数（T-49）：Go 新增 `bridge.Store.QueryWithStats`
  （`Query` 复用同一实现），返回 `tracekit.ScanStats`；Python `Store` 新增
  `rows_with_stats` / `scan_with_stats` / `query_with_stats`，计数语义与
  `Reader` 的 `ScanStats` 对齐（`files`/`index_skipped` 恒为 0，`lines` 为 SQL
  候选行解码数，`bad_lines` 为解码失败数，`skipped` 为 0，`matched` 为交付
  命中数；桥无分段文件，坏行在 ingest 阶段已跳过）。CLI `bridge query` 新增
  `--stats`，向 stderr 写一行同 schema JSON 计数，stdout 与既有 `--raw`/
  过滤/limit 输出逐字节不变；扩展 Go/Python 桥单测与 CLI 测试，同步 CLI/
  Python API 参考、`docs/p5-bridge.md`、`docs/python-sdk/bridge.md` 与
  `docs/contract-matrix.md`。
- CLI 扫描计数对等（T-48）：`tracekit query --stats` 在扫描结束后向 stderr 写一行
  JSON 扫描计数（`files`、`index_skipped`、`lines`、`bad_lines`、`skipped`、
  `matched`），复用核心 `ScanWithStats` 与同规则的 stdin 扫描，字段语义与 Go/Python
  SDK 的 `ScanStats` 一致；不改变 stdout，也不改变 `--format`/`--agg`/`--limit`/
  `--skip-bad`/`--index` 的既有结果与默认行为。stdin 的 `files`/`index_skipped`
  为 `0`；严格模式坏行/IO 错误退出 `1` 且仍写出失败前累计计数，扫描前校验失败不写
  计数。新增 `cmd/tracekit/scan_stats_test.go` 覆盖文件、stdin、`--limit`、
  `--skip-bad`、严格错误、`--agg`、`--index`、空目录与帮助/示例，并断言加
  `--stats` 前后 stdout 逐字节一致；同步 `query --help`/`--examples`、
  CLI API 参考、query CLI 指南、查询示例与 `docs/contract-matrix.md` §1.2
  （CLI 不再标 `N/A`）；不改变 NDJSON `v:1`。
- SDK 扫描统计入口（T-47）：Go `tracekitx` 新增 `ScanStats`
  （`tracekit.ScanStats` 别名）与 `Runtime.QueryWithStats` /
  `Runtime.ScanWithStats`；Python `tracekit_embed` 新增模块级与 `Reader`/`Tracer`
  的 `query_with_stats` / `scan_with_stats`，并为 `ScanStats` 增加 `to_dict()`。
  双端复用核心扫描路径并暴露同一组计数：`Files`/`files`（索引筛选后实际扫描
  的分段）、`IndexSkipped`/`index_skipped`、`Lines`/`lines`、`BadLines`/
  `bad_lines`、`Skipped`/`skipped`、`Matched`/`matched`；保持默认 runtime 目录、
  关闭后可读、`limit`/`skip_bad` 语义，Go 错误前缀分别为 `tracekitx: query:` /
  `tracekitx: scan:` 且保留底层错误链与出错前计数，Python 严格模式抛
  `QueryError`、流式计数随迭代更新。新增
  `sdk/go/tracekitx/scan_stats_test.go`、`sdk/python/tests/test_scan_stats.py`，
  扩展 `TestSDKCrossLanguageParity` 对 17 组 query 逐组比较 `ScanStats`；同步
  Go/Python API 参考、`docs/sdk-api-v0.5.md`、`docs/contract-matrix.md`、
  两端 README 与缓存/导出文档；不改变 NDJSON `v:1` 或默认读写语义。
- Python 基准脚本 JSON 契约统一（T-46）：`bench_read.py`、`bench_index.py`、
  `bench_emit.py` 新增 `--json`（stdout 单一 JSON、`allow_nan=False`、进度
  写 stderr）与 `--quick` 小负载模式，并内置命中数/段数/落盘计数不变量；
  `bench_read.py` 的 case 字段与 `bench_smoke.py` 的 `query.cases` 对齐，
  `bench_emit.py` 与 `emit.memory|persist` 对齐，`bench_index.py` 增加
  `corpus.window_since_ns`、`index.build|load` 与 `ratios`。扩展
  `sdk/python/tests/test_bench_json_contract.py` 锁定四个脚本的精确 schema
  与输出通道（13 项），同步 `bench/README.md`、`sdk/python/README.md` 与
  `docs/benchmarks.md` §31；不改变运行时、NDJSON `v:1` 或 `baseline.json`。
- 跨平台三平台矩阵补齐（T-45，承接 v0.4 起的 W-40 交付线）：CI `native`
  矩阵新增 `macos-latest`，`python-sdk` 作业扩展为
  Linux/macOS/Windows 三平台矩阵；新增 `scripts/macos-smoke.sh`，并让
  `scripts/verify-python-sdk.sh`、`scripts/verify-quickstart.sh` 兼容
  Windows Git Bash（自动处理 `.exe` 与 `cygpath` 原生路径）。`bench/cli`
  将 Darwin `ru_maxrss` 从字节归一化为 KiB，补齐
  `platform_paths_darwin_test.go`、`xplat_matrix_test.go` 与
  `docs/PLATFORMS.md` / README 的 macOS 说明。

- Python `kv:KEY` 分组键与桥 kv 存储对齐（T-72-par-sdk）：`sdk/python/tracekit_embed/_read.py`
  的 `_format_kv_value` 改为复用 `_display.format_kv_value`，使 NDJSON `Reader`
  与 `Reader.aggregate_groups`、`Store.aggregate_groups` 的 `kv:KEY` 组键与 Go
  `internal/agg.FormatValue`/CLI 一致：保留 `1e6`、`1e-7`、`1000000.0`、
  `1e21` 等原始 JSON 数字词法，浮点按 Go `FormatFloat('g', -1, 64)` 渲染，
  字符串按 Go 规则仅在歧义时加引号，对象/数组按 Go `encoding/json` 排序键并
  HTML 转义。`bridge.Store._flush_batch` 写 SQLite `kv` 列改用
  `_compact_json`（键排序、HTML 转义、保留 raw token），`group_counts` 解码
  持久化 kv 时保留 `_RawInt`/`_RawFloat`，因此 Python 建库→Go
  `bridge.Store.GroupCounts` 读库与 Go 建库→Python 读库的组键均逐字节一致。
  新增 `sdk/python/tests/test_agg_hardening.py`、
  `sdk/python/tests/test_bridge_aggregate.py` 与
  `t71_consistency_test.go::TestT71KVGroupKeysMatchPythonAndCLI` 覆盖 CLI、
  `Reader`、`aggregate_groups` 与双向 bridge；不改 NDJSON `v:1`、SQLite
  schema v1 或既有输出格式。文档追加 `docs/contract-matrix.md` §23、
  `docs/api-reference/python.md` §19、`docs/ROADMAP.md` §23 及验收记录
  `docs/acceptance/t72-par-sdk.md` §6。

### Fixed

- 修复 T-44 合入时覆盖 P-48 的 Go/Python SDK README parity 示例导致的输出
  格式回归：恢复十六进制 span ID 与两语言一致的聚合行格式，使
  `TestSDKParityREADMEExamples` 的逐行对比重新通过。

## [0.5.0] - 2026-12-14

v0.5 是 v0.4 之后的兼容 minor：NDJSON schema 仍为 `v:1`，Go/Python SDK
只做加法，新增段级索引缓存、流式批量导出与缓存健康检查。发布说明见
[`docs/releases/v0.5.0.md`](docs/releases/v0.5.0.md)；本小节同时是
v0.5.0 发布候选（RC）、发布前终检、收尾复跑与定稿的验收记录。

### Added

- 发布 tag 对象类型门禁（P51）：新增
  [`scripts/verify-tag.sh`](scripts/verify-tag.sh) 与
  `scripts/verify-release.sh --tag-check`，在推送前拒绝轻量 tag、版本不匹配、
  空注解和不在 `HEAD` 历史内的 tag；`tag_gate_test.go` 覆盖五类场景。
  已发布的 `v0.5.0` 轻量 tag 保持不动，详见
  [`docs/p51-tag-gate.md`](docs/p51-tag-gate.md)。
- v0.5.0 定稿（P48）：在 `origin/main@ba43397` 上复跑双 SDK 回归、五项目
  W-T 审计与 tracing 合同（5/5 完整通过，含 certwarden `internal/api`），
  把 release notes 收口为终稿并记录语义化 tag 准备清单；新增
  [`docs/p48-v05-final.md`](docs/p48-v05-final.md)，刷新
  [`testdata/wt-coverage.json`](testdata/wt-coverage.json) 的 `main_head` 并
  在 [`docs/wt-coverage-audit.md`](docs/wt-coverage-audit.md) 记录 §14。
- 跨语言 parity 契约（T-44）：新增
  [`testdata/sdk-parity.json`](testdata/sdk-parity.json) 与
  `TestSDKCrossLanguageParity`，Go SDK 与 Python SDK 在同一份输入的 query
  （17 组）、aggregate（6 组）、export（6 种）与 emit `kv` 上直接比较输出；
  [`docs/contract-matrix.md`](docs/contract-matrix.md) 与两端 README 补齐
  入口与复现命令。
- 发布前终检与 release notes 定稿（T-43）：在 `t42` 合并后的
  `origin/main@1eed64e` 上复跑双 SDK 的 import、`stats`/`tail`/`agg` 与
  异常路径回归（Go 16 条异常子用例 + `-race`，Python 22 条异常用例），
  并跑 `go build/vet/test`、Python 309 例、docs/docsite、W-T audit 与六平台
  打包；全部通过。`docs/releases/v0.5.0.md` 由 RC 收口为发布前定稿，
  新增 [`docs/t43-release-final.md`](docs/t43-release-final.md) 记录检查矩阵。
- 并行接入示例与双 SDK 回归（T-42）：新增
  [`docs/sdk-parallel.md`](docs/sdk-parallel.md)、Go worker pool 与 Python
  `ThreadPoolExecutor` 示例，以及
  `sdk/go/tracekitx/parallel_regression_test.go`、
  `sdk/python/tests/test_parallel_regression.py`；覆盖一个 tracer 共享写入、
  contextvars/context 传播、关闭竞态、计数器与 ≥8 条异常路径。
- 双 SDK 稳定性 sweep 与错误信息打磨（T-41）：Go/Python 各 10 轮独立进程
  重复测试 + `-race` 巡检 30/30 通过（281 个 Python 用例，22 skipped），
  数字与复现命令入档
  [`docs/t41-sdk-sweep.md`](docs/t41-sdk-sweep.md)。错误信息中回显的非法
  用户输入统一裁剪到 120 UTF-8 字节并追加 `...`：Go 核心
  `quoteDiagnostic`、Go SDK `errValue`、CLI `quoteDiag`、Python
  `_errors.error_value`；覆盖 id/time/duration、级别、导出格式与 CSV 列、
  `agg`/`group_by`、`<PREFIX>_TRACE*` 环境变量、`--event`/`--kv` 等。
  路径和分段内容保持完整。新增 Go `ExampleParseID`、Python
  `error_value` doctest 与 `test_error_truncation.py`（13 例）。
- W-T 覆盖率巡检加固（T-40）：`scripts/wt_coverage_lib.py` 新增
  `validate_matrix()` 与事件名/级别/短哈希校验，两个巡检脚本在扫描前先校验
  `testdata/wt-coverage.json` 与 `testdata/event-catalog.json` 的 schema；
  `verify-wt-coverage.py` 增加 `--validate-only` 与 `--json`，
  `verify-wt-regression.py` 增加 `--strict-main` 并在 JSON 中输出
  `problems`。新增 `scripts/tests/test_wt_coverage_lib.py`（16 个离线单测）
  与 `scripts/test-wt-audit.sh`，CI 新增 `wt-audit` job；加固说明写入
  [`docs/wt-coverage-audit.md`](docs/wt-coverage-audit.md) §10。
- 接入反馈修复与 SDK 易用性（T-39）：Go `QueryFilter.RequireDir` 与 Python
  `QueryFilter(require_dir=True)` / `Reader(..., require_dir=True)` 可按需把
  缺失目录从“空结果”变成 `query: dir "...": no such file`；空目录仍返回空。
  新增 Go `DecodeLineAt` 与 Python `decode_line(source=..., line_no=...)`，
  供自行流式解码的调用方获得 `<path>:<line>` 上下文；Go/Python
  `EmitError` 在 160B 截断时追加 `trunc_error=true`，短错误不新增字段。
  文档同步到 `docs/api-reference/core.md`、`go-sdk.md`、`python.md`、
  `docs/sdk-integration.md` 与 `docs/sdk-quickstart.md`。
- 五项目真实链路抽样与双 SDK 基准（T-37）：新增
  [`scripts/wt-live-smoke.sh`](scripts/wt-live-smoke.sh)，对 platoon
  pytest 闭环、tun-cake `--run` daemon、agent-runtime `serve`/healthz、
  fwdstack UDP mux（`go test -overlay` 一次性探针）和 certwarden
  `migrate` 做真实链路抽样，逐项校验 NDJSON 关键事件与 trace id。
  新增 [`docs/t37-wt-live.md`](docs/t37-wt-live.md)，记录 5/5 抽样结果；
  `docs/benchmarks.md` 新增 §26，入档 T-37 的 Go SDK（3 轮 × 5 样本）
  与 Python SDK（6 轮）基准及 T-34/T-36 对照。
- 五项目 W-T 回归与双 SDK 稳定性巡检（T-36）：新增
  [`scripts/verify-wt-regression.py`](scripts/verify-wt-regression.py)，
  对五仓当前 `main` 校验关键事件与 ≥3 类 A–E 覆盖，支持 `--ref`、
  `--strict-drift` 与 `--json`；公共只读逻辑抽到
  [`scripts/wt_coverage_lib.py`](scripts/wt_coverage_lib.py)。新增
  [`scripts/sdk-stability.sh`](scripts/sdk-stability.sh)，按轮重复
  Go SDK、Go `-race` 与 Python SDK 测试。新增
  [`docs/t36-wt-regression.md`](docs/t36-wt-regression.md)，记录
  acceptance 30/30、SDK 30/30 与 T-34 基准复核；`docs/benchmarks.md`
  新增 §25 对照表，`testdata/wt-coverage.json` 的 `main_head` 刷新到
  T-36 五仓 `main`。
- SDK 独立基准（T-34）：`sdk/go/tracekitx/bench_test.go` 新增
  `BenchmarkSDKQuery{All,Filtered,Limit100,WindowUnindexed,WindowIndexed}FixedWorkload`、
  `BenchmarkSDKAggregateP95FixedWorkload` 与
  `BenchmarkSDKStats{Empty,Full}`，只用公开 `Runtime` API 覆盖
  emit/query/aggregate/export/stats 五条路径；同一轮用 `bench/workload`
  core 查询基准对照包装开销。数字写入
  [`docs/benchmarks.md`](docs/benchmarks.md) §24，结论是热路径
  123 ns/0 alloc、窗口索引 6.65×、导出与 §21 同档。
- 五项目 W-T 接入稳定性复跑（T-34）：新增
  [`scripts/wt-stability.sh`](scripts/wt-stability.sh)，多轮拉起
  `scripts/wt-acceptance.sh` 并汇总 PASS/FAIL/SKIP、耗时与覆盖矩阵；
  `wt-acceptance.sh` 支持 `WT_REPEAT` 在单个进程内重复测试，失败时可用
  `--log-dir` 保留日志。新增
  [`docs/wt-stability-p34.md`](docs/wt-stability-p34.md)，记录干净复跑
  100/100、首轮 1 次未复现的 certwarden flake，以及 `verify-wt-coverage.py`
  / `TestWTCoverageMatrix` 复核结果。
- SDK 段级索引缓存与流式批量导出（T-29，按 T-27 路线图落地 Go-first）：
  核心包新增 `SegmentIndex`/`SegmentInfo`、`BuildSegmentIndex`/`LoadSegmentIndex`
  与 `SegmentIndex.Save`（临时文件 + 原子 rename），`QueryFilter.Index` 让
  `Scan`/`Query`/`Aggregate` 在时间窗、事件名或级别明显不匹配时跳过分段，
  缺失/过期条目自动回退全量扫描；新增 `tracekit index` 子命令与
  `tracekit query --index PATH|auto`。新增流式 `Export`/`ExportFile` 与
  `EventEncoder`，支持 `jsonl`/`json-array`/`csv`、可选 gzip、列选择、取消、
  覆盖保护与 `ExportStats`；CLI `query` 的三种导出格式改用同一编码器，保证
  与 Go SDK 逐字节一致。Go `tracekitx` 增加 `BuildIndex`/`LoadIndex`/
  `Export`/`ExportFile` 包装。新增
  [`docs/sdk-cache-export.md`](docs/sdk-cache-export.md) 并从首页与
  mkdocs 导航可达；`bench --json` 契约测试补充顶层与 `emit` 精确键集合断言。
- Python SDK 对齐 Go 的段级索引缓存与流式批量导出（T-30）：新增
  `SegmentIndex`/`SegmentInfo`、`build_segment_index`/`load_segment_index`、
  `default_segment_index_path` 与 `Reader.build_index`/`load_index`，索引文件
  与 Go/CLI 共用 `.tracekit-index.json`（`version: 1`，原子写、版本校验、
  过期/坏行回退）；`QueryFilter.index` 让 `scan`/`query`/`aggregate` 复用缓存。
  新增 `EventEncoder`、`export`/`export_file`、`ExportStats` 与
  `Reader.export`/`export_file`，支持 `jsonl`/`json-array`/`csv`、gzip、CSV
  列选择、limit、进度回调、取消、`skip_bad` 统计、覆盖保护与临时文件原子写。
  新增 `ExportError` 与 `ScanStats`，并补充 Python 单测及 Go/Python 双向索引/
  导出互操作测试。新增可运行示例
  [`sdk/python/examples/cache_export.py`](sdk/python/examples/cache_export.py)
  与文档页
  [`docs/python-sdk/cache-export.md`](docs/python-sdk/cache-export.md)，从首页、
  Python SDK 文档站与 mkdocs 导航可达。
- Go SDK 批量导出基准与跨端差异核对（T-31）：`sdk/go/tracekitx` 新增
  `BenchmarkSDKExport{JSONL,JSONArray,CSV,JSONLGzip,Filtered,FileJSONL}FixedWorkload`，
  在同一份 20,000 事件固定语料上度量 `Runtime.Export`/`ExportFile` 的包装开销；
  [`docs/benchmarks.md`](docs/benchmarks.md) 新增 §21，与 T-30 §20 的核心导出
  数字做同轮对照（包装层分配与核心路径一致，`ExportFile` 多约 30–40 ms 落盘）。
  [`docs/contract-matrix.md`](docs/contract-matrix.md) 补齐 v0.5 索引/导出能力
  对照与有意差异（`elapsed` 单位、进度/取消 API 形态、tail 只在 CLI 等），并
  更新双端互操作用例入口。
- 发布后回归与 T-27 规划（T-27）：新增
  [`docs/t27-post-release.md`](docs/t27-post-release.md)，记录 v0.4.0 的
  `bench --json` 契约、mkdocs `--strict` 实际构建、跨端测试与打包核验；
  新增 [`docs/ROADMAP.md`](docs/ROADMAP.md)，规划 T-27 迭代的 SDK 段级索引
  缓存与流式批量导出（`jsonl`/`json-array`/`csv`、gzip、跨语言逐字节一致），
  目标 v0.5.0。文档站导航与首页同步加入两个入口。
- Go/Python SDK 发布前回归（T-35）：新增
  [`cmd/tracekit/release_regression_test.go`](cmd/tracekit/release_regression_test.go)
  固定 `stats`/`tail`/`export` 的 CLI 正向与异常路径；Python
  [`test_release_regression.py`](sdk/python/tests/test_release_regression.py)
  增加 `Reader.export` 与 CLI 导出的逐字节对齐、覆盖保护、未知格式与坏段
  用例，并扩充 [`scripts/verify-python-sdk.sh`](scripts/verify-python-sdk.sh)
  为 stats/tail/export + 异常路径的一键门禁。新增
  [`docs/t35-release-regression.md`](docs/t35-release-regression.md)，并在
  [W-T 事件覆盖审计](docs/wt-coverage-audit.md) §7 记录五项目
  `wt-tracekit` 快照与 `main` 前沿的发布前一致性复核；`testdata/wt-coverage.json`
  的 `main_head` 同步到本轮五仓 `main`。
- 采样与 tracing 开销基准（深化-11）：核心包新增
  `BenchmarkEmitSampled`（1/1、1/2、1/4、1/16、1/64）、`BenchmarkSamplingGate`、
  `BenchmarkEmitBelowMinLevel` 与 `BenchmarkEmitNilTracer`；`tracekitx` 新增
  `BenchmarkSDKEmitSampled`、`BenchmarkSDKEmitDisabled`、
  `BenchmarkSDKEmitClosed` 与 `BenchmarkFieldBudgetValidate`。Python SDK 的
  [`sdk/python/bench/bench_sampling.py`](sdk/python/bench/bench_sampling.py)
  覆盖 disabled 与 min_level 过滤路径（P47 合并后统一为 trace on/off
  对照）。Go 比例视图的复现命令与数字写入
  [`docs/benchmarks.md`](docs/benchmarks.md) §30；结论是采样门约 2.2 ns/
  逻辑操作，1/2–1/64 让逻辑侧成本近似按比例下降，单事件成本按加法增加
  （1/64 约 278 ns/事件），全程 0 分配；disabled/级别过滤约 7.7 ns、
  关闭后拒绝约 21 ns。
- API 参考补全（深化-11）：核心包参考新增 §4.1 段级索引、§4.2 流式批量导出
  与 §4.3 编码/统计辅助，覆盖 `BuildSegmentIndex`/`LoadSegmentIndex`/
  `SegmentIndex`/`IndexCheck`、`Export`/`ExportFile`/`ExportOptions`/
  `ExportStats`、`NewEventEncoder`/`EventCSVHeader`/`EncodedKVBytes` 与
  `ScanWithStats`；Go SDK 参考新增 §3.5 `BuildIndex`/`LoadIndex`/
  `CheckIndex`/`ExportFile` 与类型别名；Python 参考补齐
  `SEGMENT_INDEX_VERSION`/`SEGMENT_INDEX_FILENAME`、`IndexCheck`/
  `IndexEntry` 与 `Reader.build_index`/`load_index`/`check_index`。
  `TestDocsAPIReferenceSurfaces` 增加对应符号与标题的回归断言。
- 五项目接入回访与验收问题回收（深化-11）：新增
  [`docs/adoption/deepen-11-sweep.md`](docs/adoption/deepen-11-sweep.md)，
  按各仓 `origin/main` 的只读 `git archive` 复跑 tracing 合同，记录
  platoon/tun-cake/agent-runtime/fwdstack 通过、certwarden 的
  `internal/certutil` 下游合并事故（P0），并回收版本漂移、fwdstack CLI
  未接线、agent-runtime `process.stop` 缺失等遗留项；
  `testdata/wt-coverage.json` 的 `main_head` 刷新到本轮五仓 `main`，
  [`docs/wt-coverage-audit.md`](docs/wt-coverage-audit.md) 新增 §12。

### Changed

- Go 双 SDK DX 打磨（T-38）：核心 `tracekit` 与 `sdk/go/tracekitx` 的公开
  注释补全 `# Errors` 契约、级别/字段类型常量、字段构造器与聚合模式说明；
  `Init` 的容量/分段/刷盘错误改为 `tracekit: init:` 并同时给出实际值与默认值，
  `Dir=<文件>` 现在得到 `tracekit: create segment dir "...": ...`（不再只有
  `mkdir ...: not a directory`），`ParseID`/`ParseTime` 错误指出输入与期望格式；
  `tracekitx.AggregateGroups` 的 `top` 错误补充实际值。
- 两个 SDK 各新增可直接 `go test` 的 godoc 示例：核心包
  `ExampleParseLevel`/`ExampleDecodeLine`/`ExampleQuery`，`tracekitx`
  `ExampleClip`/`ExampleNew`/`ExampleRuntime_Aggregate`/
  `ExampleRuntime_Middleware`，同时被 `go test -run Example` 校验输出。

### Fixed

- v0.5.0 收尾复跑（tk-next-release）：在 `origin/main@4bfcada` 上复跑双 SDK
  回归与五项目 W-T 审计（5/5 PASS），刷新 `testdata/wt-coverage.json` 的
  `main_head` 并新增 [`docs/wt-coverage-audit.md`](docs/wt-coverage-audit.md)
  §13；修复 P47 合并后 `scripts/verify-python-sdk.sh` 采样冒烟仍断言旧 JSON
  字段的问题，并把 1/N 采样记录恢复为
  [`docs/benchmarks.md`](docs/benchmarks.md) §30。release notes 状态改为
  定稿，复跑证据见
  [`docs/t43-release-final.md`](docs/t43-release-final.md) §5。
- 查询目录语义统一（T-39）：核心 `tracekit.Query`/`Scan`/`Files` 在 `Dir`
  指向文件时直接返回 `tracekit: query: dir "...": is a file; use Files ...`，
  不再静默 glob 成空结果；其它无法读取的目录错误也会透出。未设置
  `RequireDir` 时缺失目录仍保持空结果，避免破坏既有调用方。
- 修复 t30 两条并行线合并后的 Python 导出回归（T-31）：`_read._write_export`
  用 `ExportStats` 充当扫描计数，触发 `AttributeError: 'ExportStats' object
  has no attribute 'lines'`；现在扫描使用独立的 `ScanStats` 并复制 `skipped`。
  同时把 `_export.ExportStats` 统一为 `_read.ExportStats` 的别名，避免
  `isinstance` 失败；模块级 `export` 兼容 `export(source, dest, ...)` 与
  `export(stream, f, ...)` 两种调用顺序。`go test ./...` 中的
  `TestSDKDocPythonExamples/batch_export` 与 249 条 Python 用例恢复全绿。

## [0.4.0] - 2026-12-13

v0.4 是 v0.3.2 之后的兼容 minor：NDJSON schema 仍为 `v:1`，Go/Python SDK
只做加法，新增类型化聚合、事件目录/字段预算校验与聚合/基准输出守卫。发布说明见
[`docs/releases/v0.4.0.md`](docs/releases/v0.4.0.md)。

### Added

- v0.4.0 发布定稿（T-26）：发布说明补入事件目录、字段预算校验与文档站查询
  聚合配方，并增加产物一致性检查；新增
  [`scripts/verify-release.sh`](scripts/verify-release.sh)，本地复现六平台
  二进制打包、`SHA256SUMS` 生成与 `tracekit version` 校验。
- 文档站查询聚合配方（T-25）：`docs/query-examples.md` §4 扩充为
  “聚合查询实战”，给出 p95、错误计数与字节汇总三条可复制命令及 `-seed 7`
  可核对输出；`docs_query_examples_agg_test.go` 固定命令、输出与导航；
  `mkdocs.yml` 把查询页分为入门 / 聚合与导出 / 实现与历史三组，
  `docs/index.md` 增加聚合配方入口。
- SDK 字段预算校验（T-24）：Go `tracekitx` 新增
  `FieldBudget`/`EventCatalog`/`BudgetIssue`、`DefaultFieldBudget`、
  `LoadEventCatalog`/`ParseEventCatalog` 以及 `Validate`/`ValidateProject`，
  Python `tracekit_embed` 提供同名能力的 `FieldBudget`/`EventCatalog`/
  `BudgetIssue`、`default_budget`、`load_event_catalog`/
  `parse_event_catalog`。校验器读取
  [`testdata/event-catalog.json`](testdata/event-catalog.json) 的 `limits`
  模板，在 Emit 前报告事件名 48B、编码后 kv 256B、级别枚举与
  `error`/HTTP 裁剪字段超限；目录基线外的事件只报 warning。新增
  `tracekit.EncodedKVBytes`/`encoded_kv_bytes` 复用各自 Emit 的 JSON 编码，
  并用 Go/Python 单测固定正常路径、超限路径与预算模板一致性。
- 事件目录与字段预算（T-23）：新增
  [`testdata/event-catalog.json`](testdata/event-catalog.json) 与
  [`docs/event-catalog.md`](docs/event-catalog.md)，把 v0.4 五项目验收断言过的
  35 个事件整理成机器可读基线，并固定事件名 48B、单事件 kv 256B、级别枚举与
  `error`/HTTP 字段裁剪上限；`TestEventCatalog` 校验目录与验收快照、`ring.go`
  预算、mkdocs 导航和首页入口一致。
- v0.4 发布物定稿（T-22）：`sdk/VERSION`、Go/Python 版本源、CHANGELOG、
  README 版本徽章与安装片段统一到 `0.4.0`；新增
  [`docs/releases/v0.4.0.md`](docs/releases/v0.4.0.md) 与
  [`docs/sdk-api-v0.4.md`](docs/sdk-api-v0.4.md)，API 参考、SDK 指南、文档站
  导航与 `bench/baseline.json` 版本字段同步；`TestV04ReleaseArtifacts` 在
  0.4.x 上强制发布说明、v0.4 契约与带日期小节同时存在。新增 Go SDK 聚合
  示例 `example/sdk-aggregate`，并加端到端测试验证示例可运行、Go/Python
  对同一分段的聚合结果一致。
- v0.4 发布物检查（T-21）：新增 `TestV04ReleaseArtifacts`，校验
  `sdk/VERSION` 与 `version.go`、Python `VERSION`/`pyproject.toml` 一致，
  CHANGELOG 的 Unreleased/最新发布顺序与 v0.4 记录，README 的 shields.io
  版本徽章、发布链接、Go `require`/`replace`、Python `pip install` 与
  `go install` 片段全部指向同一版本；进入 0.4.x 后还要求
  `docs/releases/v0.4.0.md`、`docs/sdk-api-v0.4.md` 和带日期的 CHANGELOG
  小节同时存在。README 增加版本徽章，`docs/releasing.md` 补充检查说明。
- 聚合与基准输出加固（T-20）：为 Go SDK `Aggregate` / `AggregateGroups` 新增
  `agg_hardening_test.go`，覆盖 nearest-rank 边界、数值类型/NaN/Inf 拒绝、
  kv 分组键格式化、`Limit` 截断、并列分组排序、模式大小写与 JSON 线格式；
  为 Python `AggMode`/聚合新增 `test_agg_hardening.py`，覆盖模式校验、非数值/
  非有限值跳过、分组并列与 kv 引号、`AggResult` JSON/CSV 形状；新增
  `test_bench_json_contract.py`，固定 `bench_smoke.py --quick --json` 的
  stdout 单文档、stderr 进度与 summary/emit/query/stats 键结构。
- Go SDK 类型化聚合（T-19）：`tracekitx.Runtime` 新增 `Aggregate` /
  `AggregateGroups` 与 `AggResult`、`AggCount`/`AggSum`/`AggAvg`/`AggP95`
  常量，补齐 Python `Reader.aggregate` / `aggregate_groups` 已有的读侧能力。
  输出字段与 CLI `tracekit query --agg --format json-array`、Python
  `AggResult` 对齐；`count` 忽略字段，缺失/非数值/非有限值计入 `skipped`，
  分组按 value 降序、group 升序并支持 `top` 截断。新增跨语言测试
  `TestAggregateMatchesPythonSDK`，用同一批分段对比 Go/Python 的四种模式与
  分组结果。
- Python 聚合类型标注（T-19）：新增公开的 `AggMode`（`Literal["count",
  "sum", "avg", "p95"]`）并用于 `Reader`/`Tracer`/模块级聚合函数的 `mode`
  参数；运行时行为不变，`AggResult` 返回类型继续由类型契约测试固定。
- v0.4 规划（T-18）：新增 [`docs/v04-roadmap.md`](docs/v04-roadmap.md)，把
  v0.3.2 之后的兼容 minor 范围、五项目升级顺序、文档站/门禁工作流、里程碑、
  风险与非目标写清楚；M0 只完成规划与验收起步，不提前发布 v0.4。
- W-T 五项目验收复核（T-18）：新增
  [`docs/adoption/wt-acceptance-v04.md`](docs/adoption/wt-acceptance-v04.md)、
  机器可读快照 [`testdata/wt-acceptance-v04.json`](testdata/wt-acceptance-v04.json)
  与 `TestWTAcceptanceSnapshot`。复核确认五个项目用最新 v0.3.2 SDK 时 tracing
  行为测试全部通过，但当前 pin 仍在 v0.1.0–v0.3.0；反馈按 P0/P1/P2 归档。
- 可重复验收脚本（T-18）：新增
  [`scripts/wt-acceptance.sh`](scripts/wt-acceptance.sh)，支持 `--pinned` 跑
  各项目自己的 pin，或 `--latest` 用临时 `go.work`/`PYTHONPATH` 指向当前
  checkout；不修改五个下游仓库，缺失目录按 SKIP 处理。
- 文档站全量导航（T-18）：`mkdocs.yml` 补齐历史发布、回归、审计、查询专题与
  v0.4 页面，`docs/index.md` 增加 v0.4 与验收复核入口；所有 `docs/**/*.md`
  均可从首页到达。
- SDK README 示例实跑（p45-parallel）：新增根目录
  [`sdk_doc_examples_test.go`](sdk_doc_examples_test.go)，从
  `sdk/go/tracekitx/README.md` 与 `sdk/python/README.md` 直接提取前两个代码块
  并执行——Go 覆盖 `tracekitx.New` 与 `InitFromEnv` + span，Python 覆盖
  `new()` 与 `Config`/`span`；断言落盘 NDJSON 的 `v/ts_ns/level/event/kv`
  形状及业务事件名。README 代码块顺序、标识符或导入变化会让测试失败，避免
  示例再次漂移；提取前统一 CRLF/裸 CR 与 UTF-8 BOM，Windows 检出的 README
  不再被误判为 0 个示例（新增 `TestDocFencesAcceptsPlatformLineEndings`）。
- Python SDK 端到端运维示例（T-17）：新增
  [`config_preflight.py`](sdk/python/examples/config_preflight.py)、
  [`threaded_workers.py`](sdk/python/examples/threaded_workers.py) 与
  [`slo_report.py`](sdk/python/examples/slo_report.py)，分别覆盖环境变量配置/
  非法配置、线程池共用 tracer 的生命周期与关闭后拒绝计数、以及 2xx/4xx/5xx +
  整体/路由 p95 的 SLO 报表；`test_examples.py` 逐行校验输出，SDK README 与
  [`docs/sdk/examples/README.md`](docs/sdk/examples/README.md) 已加入口。
- 文档站首页版本对齐（T-17）：[`docs/index.md`](docs/index.md) 增加当前版本
  banner 与发布说明链接，`TestReleaseMetadata` 新增 `docsite homepage` 子测试，
  保证版本号、CHANGELOG 与文档站首页在发布时同步。
- Python SDK 文档站（T-16）：新增根目录 [`mkdocs.yml`](mkdocs.yml) 与
  [`requirements-docs.txt`](requirements-docs.txt)，用 mkdocs-material 构建
  文档站；新增 [`docs/python-sdk/index.md`](docs/python-sdk/index.md) 作为
  Python SDK 站点入口（安装、写入/读取、配置、生命周期、基准与导航），
  并在 `.github/workflows/docs.yml` 中校验链接/导航、`mkdocs build --strict`
  并部署 GitHub Pages。
- 基准回归门禁（T-16）：新增 [`bench/baseline.json`](bench/baseline.json)、
  [`scripts/bench-gate.sh`](scripts/bench-gate.sh)、
  `TestBenchRegressionGate` 与 `sdk/python/tests/test_bench_gate.py`。CI 的
  `bench-gate` job 在 Go `Emit`/`EmitSpan`/`EmitRoot` 或 Python emit/scan/
  filter/limit/p95 比基线劣化超过 10% 时阻断合并；普通 `go test ./...` 与
  unittest 默认跳过，保持确定性。数字与刷新流程见
  [`docs/benchmarks.md`](docs/benchmarks.md) §14 与
  [`bench/README.md`](bench/README.md)。
- W-T 接入包使用指南 v2（T-16）：新增
  [`docs/wt-adoption-kit-v2.md`](docs/wt-adoption-kit-v2.md)，把安装、版本
  矩阵、5 个项目落点、事件契约、验证门禁、灰度回滚与常见问题收敛到一页，
  并接入文档索引与 mkdocs 导航。

### Changed

- 基准复测（P44-C）：`p44-bench-iter` rebase 到 `main@d1b8f77`（含 t20 聚合
  加固、t21 文档站页与 v0.4 发布测试）后重跑 Go 热路径、查询、固定负载、CLI
  与 Python SDK；代码范围只有文档/测试改动，热路径与门禁第一轮即通过。共享
  机器出现两个 CPU 频率档（Emit 中位 122.7 / 115.8 ns），已按“两轮中位 +
  范围 + 门禁最优值”记录；另执行 t20 新增的
  `test_bench_json_contract.py`（5 项通过）。数字见
  [`docs/benchmarks.md`](docs/benchmarks.md) §18，基线不变。
- 基准复测并入最新 main（P44-B）：`p44-bench-iter` rebase 到
  `main@3d31110`（含 t16/t18/t19）后重跑 Go 热路径、查询、固定负载、CLI 与
  Python SDK，并按 t16 的新门禁（3 次尝试 × 3 轮 + `TestBenchBaselineContract`）
  复核，第一轮尝试即全绿。关键路径与 §15 同档，无需改运行时或
  `bench/baseline.json`；数字见 [`docs/benchmarks.md`](docs/benchmarks.md) §17。
- 基准门禁抗抖动（T-18）：`TestBenchRegressionGate` 对每个 Go 指标最多做 3 次
  尝试、每次 3 轮并取全局最优，只有重试后仍超过基线 +10% 才失败；失败信息
  明确写出尝试次数，避免共享机器抖动被误报为合并阻断。新增始终运行的
  `TestBenchBaselineContract`，校验 `bench/baseline.json` 的 schema、版本、
  10% 阈值、全部 Go/Python 指标键与 `bench/README.md` 记录，防止门禁丢项。
  复核数字见 [`docs/benchmarks.md`](docs/benchmarks.md) §16；基线未刷新。

### Fixed

- 基准文档断档（P44-B）：T-18 合并 `docs/benchmarks.md` 时整段覆盖了 §15
  （P44 复测），但开头导语仍在引用它。本次从 p44 原始提交恢复 §15，并新增
  §17 记录 rebase 后的复测，保证 §14→§15→§16→§17 连续可查。
- Python 契约测试守卫（T-17）：`test_py_contract.StatsContractTest` 的 CLI 对照
  用例在未设置 `TRACEKIT_BIN` 时按文档跳过，避免本地 `unittest discover` 因空
  二进制路径报 `PermissionError`。
- SDK 文档版本同步（T-16）：`docs/sdk/README.md`、`docs/sdk/go.md`、
  `docs/sdk/python.md` 的当前版本从 `0.3.1` 更新到 `0.3.2`，与
  `sdk/VERSION`、README 和 API 参考保持一致。

## [0.3.2] - 2026-12-13

v0.3.1 之后的补丁发布：把 p42 的 Python SDK 轻量基准纳入发布基线，并由 T-14
完成 v0.3.2 版本/文档同步、基准复核和基准脚本的 `--json` 修复。NDJSON 线格式
仍为 `v:1`，核心库、Go/Python SDK 与 CLI 的运行时行为不变。发布说明见
[`docs/releases/v0.3.2.md`](docs/releases/v0.3.2.md)。

### Added

- Python SDK 轻量基准（p42-sdk-bench）：新增
  [`sdk/python/bench/bench_smoke.py`](sdk/python/bench/bench_smoke.py)，用一份
  轻量脚本覆盖 `emit`（内存 ring + NDJSON 落盘）、`query`
  （scan/filter/limit/aggregate）和 `stats`（空/满 ring）三条关键路径，并校验
  emitted/written/dropped、ring 占用与查询命中等计数不变量；`--quick` 供 CI
  冒烟。数字与口径写入 [`docs/benchmarks.md`](docs/benchmarks.md) §13，并与
  Go 侧已记录的 `BenchmarkEmit`、`Scan`/`Query`、`QueryLimit100` 做数量级
  对照。Python 写路径约 122k–126k events/s（内存）/ 121k–124k（落盘），单事件
  8.0–8.2 µs，比 Go 0-alloc `Emit` 慢约 70×；读路径 182k–191k events/s
  （仅比 Go 慢 1.1–1.3×），`stats()` 满 ring 约 20–22 µs/次（`O(ring_len)`）。
- v0.3.2 发布复核（T-14）：在 `main@15f3047` 上用 `bench_smoke.py --json`
  连续复跑 3 轮，emit 内存 121.5k–123.8k events/s、落盘 119.1k–120.3k，
  `scan-all` 186.8k–189.5k、`query-filtered` 180.8k–185.0k、
  `agg-p95-dur` 147.1k–152.5k events/s，`limit=100` 0.57–0.59 ms，
  `stats()` 空/满 ring 0.88–0.90 / 21.17–22.27 µs；与 P42 同档，详见
  [`docs/benchmarks.md`](docs/benchmarks.md) §13.6。

### Fixed

- 基准脚本 `--json` 输出（T-14）：此前 `bench_smoke.py --json` 把人类可读进度
  和 JSON 摘要都写到 stdout，输出不是合法 JSON。现在进度改走 stderr，stdout
  只保留单一 JSON 文档，并新增
  `test_benchmark_smoke_json_is_machine_readable` 固定该契约。
- `stats()` 口径（T-14）：`bench_smoke.py` 的 stats 行改用观测到的 `ring_len`
  （调用方零写入的“空”ring 实际为 2，含 `trace.start`/`span.start` 内部事件），
  [`docs/benchmarks.md`](docs/benchmarks.md) §13.4/§13.6 同步修正，避免把请求
  占用误写成 ring 长度。
- 文档版本同步：`docs/api-reference.md` 与 `docs/api-reference/*.md` 里的模块
  版本对齐到当时的 `sdk/VERSION`（`0.3.1`），修复 `TestReleaseMetadata` 在
  `main` 上已有的 api-reference 版本漂移失败（P42 轮次顺带修正）。

## [0.3.1] - 2026-12-13

v0.3.0 之后的补丁发布：新增热路径基准与分配采样防回归、查询输出稳定性示例、
查询命令文档页和 Python SDK 发布回归；修复共享机器上的热路径预算抖动。NDJSON
线格式仍为 `v:1`，Go/Python/CLI 现有调用方式不变。发布说明见
[`docs/releases/v0.3.1.md`](docs/releases/v0.3.1.md)。

### Added

- Python SDK 读侧契约（p31-sdk-py-contract）：新增
  [`sdk/python/tests/test_py_contract.py`](sdk/python/tests/test_py_contract.py)
  与 [`docs/sdk-py-contract.md`](docs/sdk-py-contract.md)，用 14 条用例固定
  `Tracer.stats()` 计数/持久化/关闭语义、`tracekit tail --follow=false` 的
  扫描顺序与顶层字段顺序、`count/sum/avg/p95` 的 `events/samples/skipped`、
  分组排序/`top`/缺键 `(missing)`/CSV 字节，以及 `ErrInvalidConfig`/
  `ErrClosed`/`QueryError`/非法过滤的异常层次。CLI 用例需设置
  `TRACEKIT_BIN`；Python SDK README 与 API 参考页已加入契约入口。
- 热路径基准固化（p30-bench-docs-sync）：在 `fix-hotpath-budget` 合入后复跑
  `BenchmarkEmit`/`EmitSpan`/`EmitParallel`/`EmitAfterClose` 与 `BenchmarkSDK*`，
  [`docs/benchmarks.md`](docs/benchmarks.md) §12 记录修复后区间并在 §8 历史对比
  增加 P30 行；新增 `TestEmitHotPathAllocSamplingDeterministic`，连续 10 轮要求
  `0 allocs/op`，并用一次强制堆分配做阳性对照，防止采样断言失效。
- 文档站查询命令页（p31-docsite-iter）：新增
  [`docs/query-stats-tail-agg.md`](docs/query-stats-tail-agg.md)，按
  `stats`/`tail`/`agg` 三类各给出至少 2 条可直接复制的命令，覆盖有界快照
  `tail -f=false`、`--project`、`--json`、p95/avg/sum/count 与 CSV 导出；
  `docs/index.md`、查询示例索引与 CLI 指南同步导航。新增
  `docs_query_stats_tail_agg_test.go` 执行非流式命令并校验输出，站内链接由
  `TestDocsLinkIntegrity`/`TestDocsIndexCoversAllDocs` 与
  `scripts/verify-docs.sh` 校验。
- v0.3 文档与发布元数据同步（W-41）：修正 p29 API 参考页残留的 v0.2 版本
  声明与契约链接，统一指向 `sdk/VERSION` 当前值和 `docs/sdk-api-v0.3.md`；
  `docs/index.md` 同时保留 v0.2 历史契约入口。`TestReleaseMetadata` 新增
  `api reference docs` 子测试，从 `sdk/VERSION` 派生当前 minor 契约路径，
  校验五个 API 参考页的版本/契约一致，并把契约路径改为按 major.minor 推导；
  `docs/releasing.md` 的发版清单加入 API 参考页与当前契约，避免下次 minor
  升级再次漂移。
- 查询输出稳定性（p30-query-stability-iter）：新增
  [`docs/query-output-stability.md`](docs/query-output-stability.md) 与可运行的
  [`example/query-stability`](example/query-stability/README.md)。示例先写
  `segment-02` 再写 `segment-01`，用并列聚合值、缺失字段和反序创建验证扫描按
  文件名排序、聚合按 value 降序/组名升序、`skipped` 语义、CSV/JSON 字段顺序；
  `example/query-stability` 测试要求数据集逐字节可复现、每个文档命令连续运行
  3 次 stdout 相同、stdin 与 `--dir` 等价，`TestDocsQueryStability` 从文档抓取
  命令并比对预期输出。文档同时记录 `fix-hotpath-budget` 的审阅结论：分配采样
  用 `testing.AllocsPerRun`（采样时 `GOMAXPROCS(1)`）并 5 轮取最优，仅影响测试，
  不改变 CLI 输出。
- Python SDK 发布前回归（p31-pysdk-iter）：新增
  [`sdk/python/tests/test_release_regression.py`](sdk/python/tests/test_release_regression.py)，
  覆盖干净进程 import、`Tracer.stats()` 与 CLI `stats`/`tail` 的跨端调用，以及
  `ErrInvalidConfig`/`ErrClosed`/非法 emit 级别/`QueryError` 异常路径；Python SDK
  README 补充版本与兼容性表、固定 tag 安装、`stats()` 字段表和 `tail --follow=false`
  示例。
- 发布准备（p32-release-prep）：版本同步到 `0.3.1`，新增
  [`docs/releases/v0.3.1.md`](docs/releases/v0.3.1.md) 与
  [`docs/release/v031-regression.md`](docs/release/v031-regression.md)，并新增
  `scripts/verify-python-sdk.sh` 覆盖 Python SDK 干净 import、核心 emit/stats
  调用和 CLI `stats`/`tail` 冒烟。

### Fixed

- 热路径预算测试（P-fix-hotpath）：`TestEmitHotPathBudget` 改用
  `testing.AllocsPerRun` 采样分配（内部固定 `GOMAXPROCS(1)`），避免把运行时
  GC/后台 goroutine 的偶发分配误判成 `Emit` 分配；计时改为 5 轮取最优，并在
  计时窗口暂停自动 GC，消除共享机器上的抖动。`Emit`/`EmitSpan` 仍保持
  `< 200ns`、0 alloc。

## [0.3.0] - 2026-12-13

T-01~T-18 已合入能力的发布汇总。NDJSON 线格式仍为 `v:1`，旧段可直接查询；
CLI 与 Go/Python SDK 的现有调用方式保持兼容，新增能力以精确级别过滤、聚合/
导出、Python 读 SDK、跨端契约与发布工程为主。详细条目见下方 Added/Changed/
Fixed，发布说明见 [`docs/releases/v0.3.0.md`](docs/releases/v0.3.0.md)。

### Added

- 文档站第三轮迭代（p29-docsite-iter3）：新增
  [`docs/api-reference.md`](docs/api-reference.md) 作为 API 参考入口，并按公开面
  拆出[核心 Go 包](docs/api-reference/core.md)、
  [Go embed SDK](docs/api-reference/go-sdk.md)、
  [Python SDK](docs/api-reference/python.md) 与
  [CLI](docs/api-reference/cli.md) 四页，覆盖入口/配置/类型/查询/后端/参数/
  错误语义；新增 [`docs/query-examples.md`](docs/query-examples.md)，按“看错误、
  跟 trace、按字段过滤、导出、聚合、管道、SQLite”组织可复制命令并链接权威
  文档。`docs/index.md`、README、`sdk/README.md`、query CLI 指南与
  `example/query-agg` 同步导航，`TestDocsIndexNavigation` 固定新增入口；
  新增 `scripts/verify-docs.sh` 作为本地断链/索引检查的一行入口。
- Python SDK 查询 UX 示例（p28-pysdk-iter）：新增三个自包含、可直接运行的
  示例——`query_recipes.py`（event glob、kv 数值、级别、limit、trace 关联与
  流式 `scan`）、`aggregate_report.py`（`count`/`sum`/`p95` 分组、`top`、
  缺失字段 `skipped` 与 CSV）、`trace_timeline.py`（按 `span`/`parent` 还原
  单条 trace 层级）。三者内置确定性数据，`test_examples.py` 逐个运行并比对
  stdout；README、`docs/t12-sdk.md` 的示例索引同步更新。
- Python SDK 体验迭代（p27-pysdk-iter）：`Reader` 新增 `events()` 别名与
  `__iter__`（迭代等价 `scan`），`Tracer` 新增 `aggregate_groups()` 快捷方式；
  `Tracer.last_error` 与 `Stats.last_error` 暴露后台写盘异常。级别拼错不再
  静默降级：`Config.min_level` 非法时抛带字段名的 `ErrInvalidConfig`，
  `emit`/`emit_span` 非法级别直接抛 `ValueError`。`parse_id`/`parse_time`/
  `parse_duration`/`parse_go_duration` 的错误消息补充期望格式；新增
  `_read.py`/`_tracer.py` doctest 与 `test_doctests.py`、`test_sdk_ergonomics.py`，
  并校对 README quickstart 与 `docs/t12-sdk.md`。
- Python SDK 异常体系（T18）：新增 `TracekitError` 公共基类；
  `ErrInvalidConfig`/`QueryError` 仍继承 `ValueError`、`ErrClosed` 仍继承
  `RuntimeError`，现有 `except` 代码无需修改，同时可用一个
  `except TracekitError` 兜底。异常集中到 `tracekit_embed/_errors.py`，子模块
  原有导入路径保持同一对象；新增 `test_errors.py`。
- Python 类型标注（T18）：随包发布 PEP 561 `py.typed` 并在
  `pyproject.toml` 声明 package-data；补齐 `Tracer.reader/query/scan/aggregate`
  与 `Reader.__call__` 的具体返回类型，新增 `test_typing.py` 校验全部函数标注、
  `__all__` 与标记文件。
- README quickstart 校验（T18）：新增 `test_readme_snippets.py`，编译
  `sdk/python/README.md` 的全部 Python 代码块，并真实运行“最小接入”和
  “显式配置”两个自包含片段，断言落盘事件与整数纳秒 `dur`，同时检查 bash
  示例引用的脚本路径仍然存在。
- 查询聚合与导出（t17-query-agg）：`query --agg` 新增 `count`，支持
  `--group-by level|event|trace|span|parent|kv:KEY` 与 `--top N`（按 value
  降序、组名升序）；新增 `--format csv`（事件与聚合）和 `--format json-array`
  批量导出，`jsonl` 仍是默认且 `json`/`ndjson` 别名保持兼容。Python Reader
  同步新增 `aggregate(mode="count")`、`aggregate_groups(...)`、
  `agg_results_to_csv(...)` 与 `AggResult.to_csv_row()`，跨语言字段/排序/CSV
  由 `test_cli_contract.py` 守卫。文档更新 `docs/query-cli-guide.md`、
  `docs/t12-sdk.md` 与 README。
- 聚合/导出可运行示例（p25-query-examples）：新增 `example/query-agg`，用
  确定性数据演示 `count`、`--group-by`、`sum`/`p95`、CSV 与 JSON 数组导出，
  并附带构建 CLI 的端到端测试；`docs/benchmarks.md` §11 追加 10 MB/100 MB
  真实聚合与导出基准（`bench/cli` 新增对应场景），README、docs 索引与
  query CLI 指南同步入口。
- 聚合/导出文档站教程（p26-docsite-agg）：新增
  [`docs/aggregation-export-tutorial.md`](docs/aggregation-export-tutorial.md)，
  从生成确定性数据、`count`、`--group-by`、`sum`/`avg`/`p95` 一路走到事件
  CSV / JSON 数组导出与空结果约定；新增 `docs_agg_tutorial_test.go`，逐条执行
  教程命令并断言文档中的预期输出，同时检查所有 `tracekit query` 示例都被测试
  覆盖。README、docs 索引与 `example/query-agg` 增加教程入口，并修正示例中
  随运行时刻变化的文件字节数展示、把 `./traces-agg` 加入 `.gitignore`、同步
  `tracekit --help` 的 `--agg`/`--group-by`/`--top` 摘要；`docs/benchmarks.md`
  §11 追加 P26 复测。
- 文档站第二轮迭代（p23-docsite-iter2）：新增
  [`docs/sdk-wire-contract.md`](docs/sdk-wire-contract.md)，固化跨语言 NDJSON
  顶层字段顺序/类型、kv 编码、8 MiB 行上限与加法兼容规则，并汇总 Python
  读写侧错误文案、`emit_error*` helper 以及 p20 重构、p21 复测、p22
  quickstart、p23 wire 契约的入口；`docs/index.md`、`sdk/README.md`、
  README 与 query CLI 指南同步导航。
- Windows/Android 跨平台交付（W-40）：落盘路径改用 `filepath.Join`，信号注册
  抽到 `internal/platform`（Unix/Android 支持 `SIGTERM`，Windows 使用
  `os.Interrupt`）；CI 增加 Linux/Windows 原生矩阵、Android arm64 交叉编译与
  emulator 核心用例；新增 `docs/PLATFORMS.md`、Windows 冒烟脚本和 Termux
  冒烟脚本。
- ring 热路径平台门槛 `TestEmitHotPathBudget`：Linux/Windows CI 断言
  `Emit/EmitSpan < 200ns` 且 0 alloc；`bench/cli` 支持 Windows（峰值 RSS 显示
  `n/a`），Windows 冒烟覆盖 CLI + SDK + fleet 示例。
- 错误语义可运行示例 `example/sdk-errors`：依次触发 `ErrInvalidConfig`、
  关闭后 `ErrClosed`、缺失查询源的 `tracekitx: query:` + `fs.ErrNotExist`，
  并在测试中断言，`docs/sdk-integration.md` §5.1 引用。
- Python 读写 SDK：新增 `Reader`/`QueryFilter`/`KVFilter`/`Event`、
  `scan/query/count/aggregate` 与 `sum/avg/p95` 聚合；过滤语义与
  `tracekit query` 对齐（event glob、kv 全语法、level、trace/span/parent、
  时间窗、limit、skip_bad），不依赖 Go 二进制。
- 跨语言读契约：Go 写 → Python 读（`TestPythonReadSDKInterop`），以及 Python
  Reader 与 CLI 的过滤/聚合逐条对比（`test_cli_contract.py`）。
- 读 SDK 示例：`sdk/python/examples/read_events.py`（查询目录、jsonl/logfmt/
  agg）与 `query_demo.py`（写后读闭环）；设计说明 `docs/t12-sdk.md`。
- bridge 长时间稳定性回归：并发 Open 的 WAL 重试、持续追加+定期重开+并发读者、
  SIGKILL 中断后续传的恰好一次验证（`bridge/stability_test.go`）。
- Go/Python/CLI 契约回归：共享线格式字段、版本三处一致、CLI 读取两种 SDK
  的事件并校验过滤/聚合/统计（`contract_test.go`、
  `sdk/python/tests/test_cli_contract.py`）。
- 下游接入演示：`docs/adoption/` 为 platoon/tun-cake/agent-runtime/fwdstack/
  certwarden 各提供一份 10 分钟接入指南，每份嵌入可复制可跑的完整程序
  （4 Go + 1 Python）。`example/adoption/guide_test.go` 逐字校验文档与源码
  一致、执行文档中的 `go run`/Python 命令，并用 `tracekit.Query` 断言事件落盘。
- 接入模板：`example/adoption/` 覆盖 tun-cake 会话/队列丢弃、agent-runtime
  会话/tool/provider、fwdstack route/UDP/ICMP 与存储降级、certwarden
  ACME/HTTP middleware；platoon 用 Python SDK 做跨语言验证。
- 版本号统一：新增 `sdk/VERSION` 作为唯一版本源；`TestReleaseMetadata` 与
  `test_version_sync.py` 校验 Go、Python、CLI、文档一致。
- 双语言示例工程 `example/ecosystem/`：Go gateway + Python worker 写同一
  trace 根目录的两个项目子目录，用 `tracekit.Query` 验证 schema、生命周期、
  trace/span 与 `sdk`/`version` 字段。
- `trace.start` 新增 `sdk=go|python` 与 `version=<sdk/VERSION>` 字段，便于
  混合语言目录按 SDK 版本审计（NDJSON schema 仍为 `v:1`）。
- 审计整改回访：`docs/integration-audit-followup.md` 复核 T-07 的 P0/P1 项，
  记录五项目当前状态、测试证据和剩余缺口；P7 交付见 `docs/p7-ecosystem.md`。
- CLI 查询性能回归门槛：`TestQueryCLIPerformanceRegression` 对 20,000 条
  确定性分段断言 `--limit` 提前退出、每事件墙钟上界与分配上界，只做相对/
  数量级判断，避免易抖动的绝对耗时断言；`docs/benchmarks.md` 固化基线并
  说明门槛与复现方式（T-14）。
- quickstart 三端统一校验：新增 `testdata/quickstart-events.json` 作为 Go SDK、
  Python SDK、CLI 共用的 9 个业务事件契约，Go/Python 示例测试与
  `scripts/verify-quickstart.sh` 都从该文件断言事件名、级别、字段和数值类型；
  脚本一条命令跑完 build → Go/Python 示例 → CLI 查询（T-15 docsite）。
- SDK quickstart 上手体验（P22 docsite）：统一 `./bin/tracekit` 调用方式并补充
  构建步骤，给出 Go/Python 示例的预期输出与 `rejected_after_close` 解释，修正
  trace ID 占位示例，新增 5 条新用户接入 FAQ；Go 示例测试固定文档中的 16 事件
  输出，避免命令与输出再次漂移。
- 存储后端抽象：新增公开的 `Backend`/`Sink`/`BackendConfig`/`SinkStatser`，
  默认 NDJSON 分段实现改为 `NDJSONBackend`；`Config.Backend` 可替换落盘目标，
  `Stats.Persist`/`Segments` 对自定义后端同样生效。契约与自定义示例见
  `docs/backends.md`，回归见 `backend_test.go`（T-10 backend）。
- 跨端契约矩阵：新增 `testdata/contract-matrix.json` 与
  `docs/contract-matrix.md`，由 Go 核心、Go SDK、CLI、Python SDK 四端共享同一
  份 fixture，覆盖字段算子、级别别名、事件 glob、时间窗、编码、流式边界与
  错误语义（T-02）。
- Python SDK：新增 `ErrInvalidConfig` 哨兵（`ValueError` 子类），把配置校验和
  `Config.from_env` 的启动错误统一为与 Go `tracekitx.ErrInvalidConfig` 对齐的
  类型；`parse_duration` 支持 `1h30m`、`1m30s` 等复合 Go-style 时长（T-02）。
- Python SDK emit 便捷 API（t16）：新增 `Tracer.emit_error_span` /
  `emit_error_root`，可把错误事件写到显式 span 或进程根 span；`emit_error*`
  统一追加 160 UTF-8 字节截断的 `error` 字段，`None` 错误不写字段，调用方显式
  传入的 `error` 不重复。
- Python examples 回归（t16）：`sdk/python/tests/test_examples.py` 编译仓库内
  全部 Python 文件，并真实运行 `sdk/python/examples/`、`example/ecosystem`、
  `example/adoption/platoon` 与 bench，断言落盘事件，示例过期即测试失败。
- 精确级别过滤（w06）：`QueryFilter.Levels` 新增精确级别集合，与
  `MinLevel` 可组合取交集；CLI/`stats`/`tail` 新增 `--levels warn,error`
  （可重复或逗号分隔），Python `QueryFilter(levels=...)` 接受名称、CSV 或
  序列。`--level` 仍保持“最低级别”语义，跨 Go/Python/CLI 用例与契约测试
  一致。
- NDJSON 字段对齐契约（T17）：新增
  `sdk/python/tests/test_wire_alignment.py` 与根目录
  `wire_alignment_test.go`，让 Go/Python 各写一个真实分段，逐行断言顶层字段
  顺序为 `v,ts,ts_ns,level,trace,span,parent,event,kv`、JSON 类型一致，并验证
  Python 可读 Go 行且忽略未知加法字段。`docs/contract-matrix.md` 增加对应
  覆盖项与可执行入口。
- Python 读侧错误提示（T17）：新增 `test_error_messages.py`，坏行/非对象
  行、空 kv 过滤、非法 `min_level`/`since`、超长行、`dir` 指向文件与空聚合
  字段现在都带字段名、`<path>:<line>` 和修复建议。
- Python SDK 读侧基准（P24）：新增 `sdk/python/bench/bench_read.py`，用固定
  20k 语料复测 `scan`/`query`/过滤/`limit`/`agg p95`，写入
  `docs/benchmarks.md` §3.2；写入侧同时复测，数值与 T-03 基线一致。
- Python NDJSON 契约测试迭代（P24）：`test_wire_alignment.py` 增加
  `trunc_kv`/`trunc_name`/legacy `trunc`、缺省可选字段、空 `kv` 与零 id、
  Unicode/控制字符往返、uint64 id 渲染覆盖；不改变写入字节格式。

### Changed

- Python SDK 文档（T18）：`sdk/python/README.md` 增加“异常层次”一节，说明
  `TracekitError` 与 `ErrInvalidConfig`/`ErrClosed`/`QueryError` 的关系和兼容
  基类；`docs/t12-sdk.md`、`docs/sdk-quickstart.md`、`docs/sdk-wire-contract.md`
  同步异常基类说明。
- Python SDK 错误文案（t16）：非法 `*_TRACE_LEVEL` 列出允许值；容量/分段/刷新
  间隔提示 `0` 表示默认值；`Config.dir` 指向文件时提示改用 `Reader(files=[...])`；
  emit 的空事件名、非 `Field` 位置参数、空 key 与重复 key 都给出修复建议；
  `flush()` 在 `close()` 后的 `ErrClosed` 明确提示顺序。
- Python SDK 测试入口（t16）：文档与 CI 统一推荐
  `PYTHONPATH=sdk/python python3 -m pytest sdk/python/tests -q`，
  stdlib `unittest` 仍可直接运行同一套用例。
- Python 接入文档（T17）：`docs/sdk-quickstart.md` §7.1 增加 3 个 Python 侧
  常见错误（模块找不到、`Config.dir` 指向文件、坏行/`QueryError`），同步更新
  `sdk/python/README.md` 的排障表与测试清单。
- 落盘从 `Tracer` 内联的文件/缓冲区字段迁移到 `Sink` 接口；默认
  `NDJSONBackend` 的文件名、轮转阈值与错误统计语义保持不变，`Config` 仅新增
  可选 `Backend` 字段（零值行为与 v0.2.0 一致）。
- CI 新增 Python SDK/CLI 契约 job；Release workflow 增加 race、发布元数据与
  Python 契约校验，发布前重跑 `TestReleaseMetadata`。
- `docs/integration-guide-v2.md` 按五个项目 `wt-tracekit` 分支的实际接入结果
  重写：真实事件集、配置、测试、合并状态与 fwdstack CLI stub 等缺口。
- Go/Python 的 `trace.start` 现在同时写入 `sdk`/`version`；读取方按“忽略未知
  kv 字段”的既有契约兼容。
- `docs/index.md` 补齐 T-12、P7、审计回访与双语言示例入口，修复主分支上
  `docs/t12-adoption.md` 不可达导致的文档索引测试失败。
- README 新增架构图与分层表（采集/缓冲/落盘/查询），并链接
  `testdata/quickstart-events.json` 与 `scripts/verify-quickstart.sh`；
  `docs/sdk-quickstart.md` §8/§9、`sdk/README.md`、`sdk/python/README.md`
  同步三端统一示例说明，CI 增加 quickstart 校验步骤（T-15 docsite）。
- CLI 错误处理更可诊断：`stats` 对缺失的 `--dir`/`--file` 报错而不是“无分段”，
  `tail --follow=false` 在快照模式校验源路径，`bridge query/stats/info` 拒绝
  不存在的数据库（只允许 `bridge sync` 创建），避免拼写错误被静默当成空结果。
- 文档同步：`docs/sdk-quickstart.md`、`sdk/python/README.md` 更新
  `ErrInvalidConfig` 与跨端契约入口。

### Fixed

- Python `emit(**kv)` 把已类型化的 `Dur`/`Int` 等 `Field` 再次包装成字符串，
  导致 `--agg` 的 `samples=0`；现在同名/改名 kwarg 都保留类型化值，并有
  `test_emit_kwargs.py` 回归。
- CLI `--since 0` / `--until 0` 按 Unix epoch 解析（之前 `time.ParseDuration("0")`
  会把 `--since 0` 当成“现在”），`--kv k==v` 成为 `=` 的正式别名，显式写
  `--agg-field dur` 而不给 `--agg` 会报错而不是被默认值掩盖。
- `docs/benchmarks.md` §5 与 `docs/query-cli-guide.md` 的性能表按主线重跑数据
  更新（两轮各 5 次中位取较慢值），并保留 T-14 的回归门槛说明。
- `docs/releasing.md` 的发布后资产检查从 5 个平台修正为 6 个
  （Linux/macOS/Windows × amd64/arm64）。

## [0.2.0] - 2026-12-12

生态产品化版本。NDJSON 格式不变，旧段仍可直接查询；新增内容均为向后兼容。

### Added

- `tracekit tail --project NAME`：只跟随 `<dir>/<project>/*.ndjson`，支持重复
  参数与逗号分隔；未显式指定 `--dir`/`--file` 时默认根目录 `./out`。项目名
  会校验，拒绝 `.`、`..`、路径分隔符和隐藏目录。
- `tracekit tail --json`：输出规范化 JSON，并在顶层带 `"project"` 归属；
  不指定 `--project` 时不注入该字段。默认输出仍为原始 NDJSON 行。
- `tracekit tail --level`：与 `query/stats` 相同的最小级别过滤，可与
  `--project`/`--json` 组合。
- `tracekit version`（及 `--version`）：输出模块版本，当前 `0.2.0`。
- `tracekit.Version` 常量，便于服务在启动事件中记录库版本。
- Go SDK API 契约 `docs/sdk-api-v0.2.md`：固定 v0.2.x 公开面、nil/禁用/context/
  关闭语义与兼容策略；`tracekitx.Version` 与模块版本一致。
- `sdk/go/tracekitx/stability_test.go`：编译期签名断言 + nil context/非法配置/
  版本回归测试。
- 查询基准新增 `queries/s` 与 `events/s` 指标，并增加 `BenchmarkQueryLimit100`
  与 QPS 文档（`docs/benchmarks.md`）。
- 《五项目接入指南 v2》`docs/integration-guide-v2.md`：platoon / tun-cake /
  agent-runtime / fwdstack / certwarden 的推荐事件集、埋点位置、排障命令与
  验收清单。
- `tail` 的项目过滤/JSON/级别测试，以及新段跟随回归测试。
- Python SDK v0.2：`new(service, dir)`、`VERSION`/`__version__=0.2.0`、
  `ErrClosed`、级别快捷方法，以及关闭后 `rejected` 计数。
- Python 行为对齐测试 `sdk/python/tests/test_go_alignment.py`；Go 侧
  `TestPythonSDKInterop` 增加根 span、`span.end` 关联与字段断言。
- `tracekit query --format logfmt`：单行 `key=value`，字段与 kv 顺序稳定，
  仅在需要时加引号，便于 `grep`/`awk`。
- `tracekit query --examples` 与 `tracekit help query`：内置过滤语法、管道与
  排障示例；`--help` 对拼写错误、缺值、坏 glob/level、缺失目录等给出可执行
  提示，`--last` 与 `--since/--until` 冲突时直接报错。
- `tracekit query --agg sum|avg|p95` + `--agg-field`（默认 `dur`）：流式聚合
  数值字段，输出 `events/samples/skipped/value`，支持 jsonl/text/logfmt；
  p95 使用 nearest-rank。
- Go SDK `ErrInvalidConfig`：`Init`/`InitFromEnv` 的配置错误统一可
  `errors.Is` 判断；`Runtime.Query` 错误带 `tracekitx: query:` 前缀并保留
  底层错误链。
- 《Go SDK 对接示例与错误语义》`docs/sdk-integration.md`：最小服务、span、
  HTTP、worker、错误语义与排障模板。
- `example/demo/seed` 演示数据生成器：确定性生成带真实感的 NDJSON，覆盖
  HTTP/cache/DB/外部调用/队列、慢调用、4xx/5xx 与 `queue.drop`，默认最近
  15 分钟并按 256 KiB 滚动分段。
- README 5 分钟上手：build → capture → query 三步，以及空结果、落盘时机、
  分段、`dur`、多项目、管道、容量、时间边界等 FAQ。
- 发布产品化：`docs/releases/v0.2.0.md` 发布说明、`docs/releasing.md` 发版
  流程、tag 触发的 `Release` workflow（六平台二进制 + `SHA256SUMS` +
  GitHub Release），以及 `TestReleaseMetadata` 版本一致性守卫。

### Changed

- 推荐的落盘布局统一为 `<trace-root>/<project>/*.ndjson`，与 SDK 的
  `DefaultDir`（`./out`）和 `--project` 约定一致。
- README 与设计文档补充 project 目录约定与 v0.2.0 入口。
- `docs/DESIGN.md` 状态更新到 v0.2.0（SDK 已合入主线，不再指向临时分支）。
- `example/sdk-workers` 打磨：参数校验、`-json` 输出、关闭状态与吞吐摘要、
  独立 README；保持单/多 writer 计数确定性。
- Go SDK `Start`/`EndContext`/`EmitContext` 统一 nil context 语义，`Start` 始终
  返回非 nil context。
- Python SDK 生命周期与 Go v0.2 对齐：构造时先发根 `span.start` 再发
  `trace.start`；`span.end` 只写 `dur`；关闭后 `emit` 计入 `rejected`，
  `flush()` 抛 `ErrClosed`；非法容量/段大小/刷盘间隔在构造时抛 `ValueError`。
- README 增加安装章节，明确 Release 二进制、Go module `replace` 与 Python
  `pip install git+...` 的消费方式；发布说明记录 v0.1.0 升级影响。
- `docs/benchmarks.md` 增加聚合场景（`agg-p95-dur`）并刷新本轮 CLI 实测数据。

### Fixed

- `tail --project` 在跟随模式下每轮重新发现项目目录，新建项目/新分段会被
  自动拾取；显式 `--file` 输入按父目录判定项目归属。
- `bridge` 首次打开 SQLite 时对 `PRAGMA journal_mode=WAL` 的 `SQLITE_BUSY`
  做 5 秒有界重试，避免与另一个 opener 竞争时 `--watch` 直接退出。

### Compatibility

- 模块 `go 1.22`；核心库与 Go/Python SDK 仅依赖标准库，可选 `bridge` 使用纯
  Go SQLite 驱动（无 cgo）。
- `query`/`stats` 行为与参数不变；新增参数均可选。
- Go/Python SDK 写出的 NDJSON 字段与顺序不变，跨语言互操作测试继续通过。
- 已发布 tag 不复用；修复通过下一个 patch 版本发布（见 `docs/releasing.md`）。

## [0.1.0] - 2026-12-10

首个可用版本：ring buffer、span、NDJSON 分段落盘、`query`/`stats` CLI、
Go/Python SDK、关闭与并发语义加固、基准与 CI。

[Unreleased]: https://github.com/medivhc/tracekit/compare/v0.5.0...HEAD
[0.5.0]: https://github.com/medivhc/tracekit/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/medivhc/tracekit/compare/v0.3.2...v0.4.0
[0.3.2]: https://github.com/medivhc/tracekit/compare/v0.3.1...v0.3.2
[0.3.1]: https://github.com/medivhc/tracekit/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/medivhc/tracekit/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/medivhc/tracekit/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/medivhc/tracekit/releases/tag/v0.1.0

## T-57 Python 读侧保守行级头部预筛选（追加记录）

### Added

- Python 读侧保守行级头部预筛选（T-57）：新增
  `sdk/python/tracekit_embed/_prefilter.py`，`_read.py` 的 `_scan` 在存在头部
  过滤（`since`/`until`、`min_level`/`levels`、`trace`/`span`/`parent`、
  `event`）时先匹配规范 ASCII 头部并判定；仅“可证明不匹配”且尾部整段通过
  规范 JSON 校验时才跳过整行 `json.loads`，命中/仅 `kv`/空白/重排/转义/非
  ASCII/嵌套 `kv`/未知级别/仅 `ts`/复杂 glob/类型不符/畸形与超长数字全部
  回退 `decode_line`，保留 `<path>:<line>` 诊断、`skip_bad`、`limit` 与
  `ScanStats` 计数。新增 `sdk/python/tests/test_prefilter.py` 覆盖 25 组过滤
  × 18 条混合语料等价、保守回退、助手对齐与统计/诊断/limit；
  `bench_read.py query-filtered` 中位 166.94→71.73 ms（约 2.3×），
  `agg-p95-dur` 187.17→182.13 ms（见 `docs/benchmarks.md` §40）；追加同步
  契约矩阵 §5、Python 契约 §9、API 参考、ROADMAP 与 bench/README；不改变
  Go 核心/CLI、NDJSON `v:1`、公开 API、SQLite schema v1 或 `baseline.json`。

## T-58 六格式流式导出（追加记录）

### Added

- Go 核心 `EventEncoder`/`Export`/`ExportFile` 与 Go SDK `tracekitx` 新增
  `ExportText`/`ExportTable`/`ExportLogfmt`，流式导出支持 `text`/`table`/
  `logfmt`；`table` 在编码器创建时写表头（空结果仅表头），`text`/`logfmt`
  空结果为空；gzip、原子写、覆盖保护、取消/进度与 `ExportStats` 沿用原
  语义；未知格式错误列出六项。新增 `cmd/tracekit/export_display_test.go`
  对照 CLI 全量/过滤/空结果逐字节，及 `sdk/go/tracekitx/export_display_test.go`。
- Python SDK 新增 `EXPORT_TEXT`/`EXPORT_TABLE`/`EXPORT_LOGFMT` 并在
  `EventEncoder`/`export`/`export_file`/`Reader.export` 支持对应格式；新增
  `_display.py` 对齐 Go 的时间/列宽/排序/引号/ID/嵌套 JSON/float 渲染，
  测试覆盖 Go 风格引号与 float、空表头、CLI 逐字节及 Go/Python parity
  新增的 `text-all`/`table-warn`/`logfmt-http` 用例。

### Changed

- `tracekit query` 与 `tracekit bridge query` 的六种格式统一复用
  `tracekit.NewEventEncoder`，确保 CLI 与两端 SDK 输出逐字节一致；`tail`
  仍支持 `raw/jsonl/text/table/logfmt` 且既有输出不变。
- 文档追加：`docs/contract-matrix.md` §8、`docs/sdk-py-contract.md` §11、
  `docs/api-reference/core.md` §9、`go-sdk.md` §8、`python.md` §10、
  `docs/sdk-cache-export.md` §5、`docs/python-sdk/cache-export.md` §7、
  `docs/query-cli-guide.md` §6、`docs/ROADMAP.md` §7、`docs/benchmarks.md`
  §43 与 `sdk/python/README.md` 追加记录；不改既有编号。

### Compatibility

- NDJSON `v:1`、SQLite schema v1、`baseline.json`、默认导出格式 `jsonl` 与
  既有 `jsonl`/`json-array`/`csv` 字节不变；仅加法格式与常量。

## T-61 `stats --by` 维度对齐（追加记录）

### Added

- CLI `stats --by` 新增 `parent` 与 `kv:KEY` 两个维度，取值集合从
  `level|event|span|trace|none` 扩展为
  `level|event|span|trace|parent|kv:KEY|none`，与
  `query --agg --group-by` 完全对齐。两侧共用 `internal/agg.GroupKey` 的
  键渲染（`0x` 规范化 id、`agg.FormatValue` 的 kv 文本、缺键 `(missing)`），
  因此同一批事件在两种汇总下的分组键与计数一致；`--json` 的 `by` 字段是
  规范化后的维度拼写。
- 新增 `cmd/tracekit/stats_by_test.go`：新维度分组行、`stats --by` 与
  `query --agg --group-by` 的逐键计数 parity、非法维度扫描前失败、
  `--json` 分组形状与默认行标签不变。
- 新增 `cmd/tracekit/stats_bench_test.go` 的 `BenchmarkStatsGroupKey`：
  9 个维度的单次分组键渲染（`level`/`event`/字符串 `kv` 命中与缺键均
  `0 B/op`、`0 allocs/op`）。

### Changed

- `cmd/tracekit/main.go` 的 usage 与 `docs/api-reference/cli.md` §3 的
  `--by` 取值同步；非法维度仍在扫描前失败且 stdout 为空。
- 文档追加：`docs/api-reference/cli.md` §9、
  `docs/query-stats-tail-agg.md` §7（含两条由
  `TestDocsQueryCommandExamples` 实际执行的示例）、
  `docs/contract-matrix.md` §11、`docs/ROADMAP.md` §10、
  `docs/benchmarks.md` §46；不改既有编号与正文。

### Compatibility

- 不带 `--by` 时 `stats` 的行标签、顺序与计数逐字节不变；NDJSON `v:1`、
  SQLite schema v1、Go/Python SDK 公开 API、`query --agg` 输出与
  `baseline.json` 均不变。

## T-59 Python 写入端字段预算截断（追加记录）

### Added

- Python `encode_event`/`Tracer` 写入端执行与 Go ring 一致的运行时预算：
  事件名按 UTF-8 原始字节截到最多 48 并追加 `trunc_name:true`；紧凑 JSON
  `kv` body 按字段顺序累计到最多 256 字节，第一个放不下的字段整对回滚并丢弃
  其后字段，追加 `trunc_kv:true`；双标记顺序固定 `trunc_kv`、`trunc_name`。
  Python 多字节边界回退到最长合法 UTF-8 前缀；正常大小事件字节不变。
- 导出常量 `MAX_EVENT_NAME_BYTES=48`、`MAX_KV_BYTES=256`，`_budget.py`
  默认模板复用同一常量；`Stats` 增补 `truncated`（默认 `0`），与 Go
  `Stats.Truncated` 一致只统计 kv 截断的已接受事件。
- 新增 `sdk/python/tests/test_truncation.py`（精确边界、UTF-8、顺序丢弃、
  双标记、stats、落盘/Reader 往返）与 Go 根目录
  `python_truncation_test.go::TestPythonSDKTruncationParity`（Go/Python
  线行、标记顺序与计数对照）。

### Changed

- 文档追加：`docs/sdk-wire-contract.md` §10、`docs/api-reference/python.md`
  §11、`docs/sdk-py-contract.md` §12、`docs/contract-matrix.md` §9、
  `docs/event-catalog.md` §7、`docs/sdk/python.md` §8、
  `sdk/python/README.md`、`docs/ROADMAP.md` §8、`docs/benchmarks.md` §44；
  不改既有编号与正文。

### Compatibility

- NDJSON `v:1`、SQLite schema v1、`baseline.json`、`emitted`/`written`/
  `dropped`/`rejected` 语义、读取端截断标记兼容与普通事件输出均不变。
