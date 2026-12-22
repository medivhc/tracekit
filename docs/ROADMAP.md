# tracekit 路线图（v0.4.0 之后）

> 制定：2026-12-13（T-27，分支 `t27-post-release`）
> 基线：`origin/main@b6cdf6d`，当前发布版本 **v0.4.0**，事件 schema `v:1`
> 输入：[v0.4 规划与落地](v04-roadmap.md)、
> [v0.4.0 发布说明](releases/v0.4.0.md)、
> [T-27 发布后回归](t27-post-release.md)、
> [性能基准](benchmarks.md)、[SQLite 历史桥](p5-bridge.md)

本页是 v0.4.0 之后的**滚动路线图**。`docs/v04-roadmap.md` 保留 v0.4 的规划与
验收证据，不再追加新迭代；后续迭代在本页登记目标、交付物、验收标准与开放问题。
所有迭代默认遵循同一条兼容约束：**NDJSON 线格式保持 `v:1`，已有 Go/Python API
只做加法，不删签名、不改默认语义**。

## 1. 当前状态

| 维度 | v0.4.0 基线 |
| --- | --- |
| 发布物 | `sdk/VERSION`、Go/Python 版本源、CHANGELOG 与 README 均为 `0.4.0`；发布说明与六平台打包脚本已定稿 |
| 写入端 | Go ring 0 alloc 热路径；Python 有界 ring + 后台 writer；字段预算校验（T-24）可在 Emit 前拦截超限 |
| 读侧 | CLI/Go/Python 共用同一套过滤、聚合与 CSV/JSON 数组导出语义；`json-array` 已是 CLI 的批量导出格式 |
| 查询索引 | 每次查询重新扫描并解码全部匹配文件；Go 侧有 SQLite 桥（`bridge.Store`），T-47 起 Python 侧也有共享同一 schema 的 `tracekit_embed.bridge.Store` |
| 文档站 | mkdocs `--strict` 构建通过，`docs/` 全部页面进导航；首页可到达全部文档 |
| 守门 | `go test ./...`、Python 214 用例、10% 基准门禁、文档链接与站点构建均绿 |

**核心缺口**：读侧没有可复用的段级元数据，也没有跨语言的流式批量导出 API。
重复查询同一批不可变分段时，代价主要花在“重新打开、重新解码、重新过滤”上。

> **T-40 收口（2026-12-14）**：T-27 的 M1/M2 已落地，索引与流式导出见
> [SDK 缓存与批量导出](sdk-cache-export.md)。T-40 补齐缓存健康检查、W-T
> 巡检基线与文档站性能门槛，并核对 v0.5 退出标准；剩余工作集中在发布动作。
> 详见 [T-40 v0.5 收口](t40-v05-closeout.md)。
>
> **T-41 发布候选（2026-12-14）**：五项目巡检复跑 5/5 PASS，矩阵
> `main_head` 刷新；版本源、CHANGELOG、README、发布说明与
> [Go SDK v0.5 契约](sdk-api-v0.5.md) 统一到 `0.5.0`，六平台打包通过。
> 正式 `v0.5.0` tag 待五项目 RC 试用后再推；详见
> [T-41 v0.5 发布候选](t41-v05-rc.md)。
>
> **深化-11 回访（2026-12-14）**：在 T-43 之后补采样/tracing 开销基准
> （[benchmarks §30](benchmarks.md)）、五项目 `origin/main` 只读回访
> （[deepen-11-sweep](adoption/deepen-11-sweep.md)）与 API 参考补全。
> 五仓事件覆盖仍 5/5 达标；fwdstack CLI 未接线与各仓版本漂移继续由下游
> 推进，certwarden `origin/main` 的 `internal/certutil` 构建事故单独记录。
>
> **P48 定稿（2026-12-14）**：在 `t44-sdk-contract` 之后把 release notes
> 收口为终稿，五仓 `main` 再刷新一轮；事件覆盖与 tracing 合同均为 5/5
> （certwarden 的合并事故已修复）。语义化 `v0.5.0` annotated tag 的
> 前置条件、推送与发布后校验见 [P48 v0.5.0 定稿](p48-v05-final.md)。
>
> **T-47 Python 历史桥（2026-12-19）**：`tracekit_embed.bridge.Store` 补齐
> Python 侧与 Go `bridge.Store` 共用的 SQLite schema v1、增量/幂等 ingest、
> 历史查询与统计，关闭 §2.1 第 4 条“桥接能力不对等”。实现只用标准库
> `sqlite3`，Go/Python 可双向读写同一数据库；见
> [Python SDK：SQLite 历史桥](python-sdk/bridge.md) 与 `TestPythonBridgeInterop`。
>
> **T-48 CLI 扫描计数对等（2026-12-19）**：`tracekit query --stats` 将
> `ScanStats` 同义的 `files`/`index_skipped`/`lines`/`bad_lines`/`skipped`/
> `matched` 作为一行 JSON 写到 stderr，stdout 与既有格式/聚合/limit/索引行为
> 保持不变；关闭 [契约矩阵 §1.2](contract-matrix.md#12-v05-读侧加法扫描计数)
> 中 CLI 的 `N/A` 缺口。见 [CLI API 参考](api-reference/cli.md) 与
> [query CLI 实战指南](query-cli-guide.md)。

> **T-49 历史桥查询计数（2026-12-19）**：Go `bridge.Store.QueryWithStats` 与
> Python `Store.rows_with_stats`/`scan_with_stats`/`query_with_stats` 暴露同一
> `ScanStats`，CLI `bridge query --stats` 将计数写到 stderr、stdout 不变；
> 文档同步 CLI/Python API 参考与历史桥页面。
>
> **T-50 tail 输出格式对等与 SQLite 桥基准（2026-12-19）**：`tracekit tail`
> 新增 `--format raw|jsonl|text|table|logfmt`（默认 `raw`），`jsonl`/`text`/
> `table`/`logfmt` 与 `query` 对应格式逐字节一致，`--json` 保留为
> `--format jsonl` 别名（`--project` 时附 `project` 归属）；持续流没有结束边界，
> `json-array`/`csv` 在写出前拒绝。见 [CLI API 参考](api-reference/cli.md)、
> [query CLI 实战指南](query-cli-guide.md) 与
> [stats/tail/agg 示例](query-stats-tail-agg.md)。另补齐 T-49
> `bridge query --stats` 的契约矩阵可执行用例引用，新增 Go `QueryWithStats`
> 固定负载基准与 `bench/cli -suite bridge`（10/100 MB，含 `--stats`/`--raw`/
> 过滤/limit），实测见 [benchmarks.md](benchmarks.md) §33；不改变运行时行为、
> 默认 `raw` 回放或 NDJSON `v:1`。
>
> **T-51 历史桥查询输出格式对等（2026-12-19）**：`tracekit bridge query` 新增
> `--format jsonl|json-array|csv|text|table|logfmt`（默认 `jsonl`），与
> `query --format` 共用规范化、格式化器与编码器，同一批事件逐字节一致；`--raw`
> 保留原始 NDJSON 行且与显式 `--format` 互斥，`--stats` 只写 stderr。
> `docs/query-cli-guide.md` 此前已给出 `bridge query --format table` 示例但实现
> 缺失，本轮关闭该缺口并同步 CLI API 参考、`docs/p5-bridge.md`、示例与契约矩阵。

> **T-51 SQLite 桥统计基准与文档复核（2026-12-19）**：为 Go 固定负载与 Python
> `bench_bridge.py` 补齐 plain/`*_with_stats` 对照场景并校验候选行/命中计数；
> 契约矩阵 §2 补上 T-50 CLI-only `tail --format` 的可执行测试引用，保留 T-49
> 桥统计语义与 T-50 基准文档一致性，实测见
> [benchmarks.md](benchmarks.md) §34；不改变运行时、schema v1 或 NDJSON `v:1`。
>
> **T-52 SDK/文档/基准收尾（2026-12-19）**：承接 T-51，在契约矩阵 §1.2 桥子表
> 补上 `bridge query --format` 输出格式行、§2 补上 T-51 格式对等可执行用例；
> `bench/cli -suite bridge` 新增 `json-array`/`csv`/`text`/`table`/`logfmt`
> 五种 `--limit 1000` 格式场景与 `table --stats` 对照，实测记入
> [benchmarks.md](benchmarks.md) §35，并同步基准文档与桥设计页；不改变运行时、
> schema v1、NDJSON `v:1` 或 `baseline.json`。

> **T-52 stats 段索引与 tail 轮转跟随（2026-12-19）**：`tracekit stats` 新增
> `--index PATH|auto`，复用 `tracekit index` 生成的段级缓存跳过不可能命中的分段，
> `segments`/`bytes` 仍统计全部已发现分段，输出与不带索引时逐字节一致，索引缺失
> 或损坏在扫描前报错。`tracekit tail` 跟随改为按文件身份（`os.SameFile`）识别
> 同路径 rename+recreate：即使新分段比旧偏移更大或等大也从 0 重读，同文件变短
> 仍按截断从 0 重读，并在 stderr 告警，修复仅比较 `size < offset` 时漏读轮转后
> 开头/等长替换的问题。新增 `TestStatsUsesSegmentIndexCache` 与
> `TestTailFollowsRenameRecreateRotation`，同步 CLI 参考、query CLI 指南、
> stats/tail 示例、SDK 缓存文档、契约矩阵、README 与 CHANGELOG；不改变默认
> 无索引查询、tail 输出格式或 NDJSON `v:1`。
>
> **T-53 stats 索引与 tail 轮转基准/文档复核（2026-12-19）**：复核 T-52 的
> `stats --index` 与 `tail` 文件身份轮转文档，修正 `docs/p2-query-hardening.md`
> 仅按 `size < offset` 描述轮转的旧说法，并在 Python 缓存页补充 CLI `stats`
> 共用同一索引缓存；`bench/cli` 新增 `-suite stats` 对照
> `all`/`event-glob`/`by-event-json`/`recent-window` 的无索引与 `--index auto`
> 耗时/RSS，实测见 [benchmarks.md](benchmarks.md) §36；不改变运行时、schema v1、
> NDJSON `v:1` 或 `baseline.json`。

> **T-53 Scan 延迟解码 kv（2026-12-19）**：`Scan`/`Query`/`Export` 在读侧先以
> `decodeWireHeader` 完成整行 JSON 校验与顶层字段解析，应用时间窗/级别/ID/
> 事件名等头部过滤；未命中事件不再构造 `kv` map，命中后再填充 `kv`（`kv`
> 过滤同样先过头部过滤再解码）。畸形行诊断、`SkipBad` 计数、`DecodeLine`
> 语义与输出逐字段不变；新增 `decode_lazy_test.go` 覆盖等价性与错误路径，
> `BenchmarkScanFiltered` 分配从 40.9 MB/640k 降至 16.3 MB/298k、中位耗时
> 约降 15%，全量 `Scan` 同档；实测见 [benchmarks.md](benchmarks.md) §37。
> 同步 benchmarks 结论、ROADMAP 与 CHANGELOG。
>
> **T-54 读侧延迟解码 kv 文档/契约矩阵复核与基准（2026-12-19）**：承接 T-53，
> 契约矩阵新增 §1.3/§2 的 `Scan` 头部过滤延迟解码语义与 `decode_lazy_test.go`
> 用例引用，修正 `docs/query-cli-guide.md` 旧的选择性过滤/解码说明并补
> `docs/api-reference/core.md` 读侧行为说明；修复 T-53 并行 squash 合并
> `f7bfbf7` 覆盖掉的 T-53-next CHANGELOG 条目与 `docs/benchmarks.md` 延迟解码
> 基准段（`stats --index` 保留 §36，延迟解码整理为 §37）；`bench_query_test.go`
> 新增 `BenchmarkScanHeaderReject` 与 `BenchmarkScanFilteredKV` 覆盖 0% 头部
> 命中与头部+`kv` 过滤路径，实测与趋势说明见
> [benchmarks.md](benchmarks.md) §37，并同步 `bench/README.md`；不改变运行时、
> SQLite schema v1、NDJSON `v:1` 或 `baseline.json`。

> **T-54 tail 原地重写/回涨轮转检测（2026-12-19）**：`tail` 在每个分段状态中保存
> 偏移前 64 字节指纹；当同一 inode 经 `copytruncate` 重写并增长到旧偏移以上
> （或等长）时，`os.SameFile` 与 `size < offset` 均无法发现，现在比较旧偏移前
> 指纹发现变化后从 0 重读并输出 `rewritten in place, restarting at 0` 告警；正常
> 追加前缀不变不重复读取。新增 `TestTailFollowsCopyTruncateRegrow` 覆盖重写回涨、
> 告警、后续追加与无重复输出；同步 CLI 参考、query CLI 指南、
> stats/tail 示例、`docs/p2-query-hardening.md`、契约矩阵、README 与 CHANGELOG；
> 不改变 tail 输出格式或 NDJSON `v:1`。
>
> **T-55 tail 原地重写回涨指纹文档/契约矩阵复核与基准（2026-12-20）**：承接
> T-54，恢复并行 squash 合并 `fc88e28` 覆盖掉的 T-54-next `CHANGELOG` 条目与
> `docs/contract-matrix.md` §2 T-52/T-54 跟随行（`TestTailFollowsCopyTruncateRegrow`
> 与回涨/等长/告警/不重复输出语义），修正 `docs/p1-query-extras.md` 仅写
> `size < offset` 的旧轮转描述；新增 `cmd/tracekit/tail_bench_test.go` 的
> `BenchmarkReadTailFingerprint` 对照 4 KiB/16 MiB 分段末尾 64 字节读取，实测
> 约 2.1 µs、248 B/4 allocs 且与分段大小无关（见 [benchmarks.md](benchmarks.md) §38），
> 同步 `bench/README.md`；不改变运行时、tail 输出、NDJSON `v:1` 或 `baseline.json`。

> **T-55 聚合百分位 p50/p90/p99（2026-12-20）**：CLI `query --agg`、Go SDK
> `Runtime.Aggregate`/`AggregateGroups`（`AggP50`/`AggP90`/`AggP99` 常量）与
> Python SDK `aggregate`/`aggregate_groups`（`AggMode`）在 `p95` 之外新增
> `p50`/`p90`/`p99`，统一由 `internal/agg.Percentile` 提供 nearest-rank 分数，
> 空样本返回 0、不插值，分组排序与 CSV/JSON 输出不变。新增 CLI/Go/Python
> 边界测试与 `testdata/sdk-parity.json` 跨语言用例；同步 API 参考、查询指南、
> 聚合示例、SDK 契约、DESIGN、README、契约矩阵与 CHANGELOG；不改变
> NDJSON `v:1`、SQLite schema 或 `baseline.json`。
>
> **T-56 Scan 保守行级头部预筛选（2026-12-20）**：`Scan`/`Query`/`Export` 在
> 存在头部过滤时先用 `prefilter.go` 轻量扫描顶层字段，仅对可证明不匹配且整行
> `json.Valid` 通过的规范 ASCII 行跳过 `decodeWireHeader`；畸形/类型错误行走
> 原 `path:line` 诊断与 `BadLines`/`Skipped` 计数，转义/非 ASCII/大小写折叠键、
> 仅 `ts` 时间回退与复杂 glob 回退完整解码，命中后仍延迟 `kv`。新增
> `prefilter_test.go` 覆盖等价比对、诊断/统计与辅助函数；`BenchmarkScanFiltered`
> 中位 48.3→23.2 ms、分配 16.3 MB/298k→7.6 MB/82k allocs，0% 命中 42.3→16.0 ms、
> 260k→20k allocs，全量 `BenchmarkScan` 分配同档（见 [benchmarks.md](benchmarks.md)
> §39）；同步契约矩阵 §1.4/§2、API 参考、DESIGN、query CLI 指南与 bench/README；
> 不改变 NDJSON `v:1`、公开 API、SQLite schema 或 `baseline.json`。

## 2. T-27 迭代：SDK 缓存与批量导出

**主题**：让读侧在**不改变 NDJSON 线格式**的前提下，对重复查询更快、对大批量
结果更省内存，并让 Go SDK、Python SDK 与 CLI 的导出结果逐字节一致。

**目标版本**：v0.5.0（兼容 minor，新增 API 只做加法）。

> 落地状态：Go/CLI 见 [SDK 缓存与批量导出](sdk-cache-export.md)，Python 见
> [Python SDK：索引缓存与流式导出](python-sdk/cache-export.md)。

### 2.1 问题陈述

1. **重复扫描**：`tracekitx.Runtime.Query`、Python `Reader.query` 与 CLI
   `query` 每次都遍历目录、打开文件、逐行解码。分段一旦写完即不可变，但
   没有任何元数据可用来跳过与过滤条件无关的文件。
2. **结果物化**：SDK 读侧返回 `[]Event` / `List[Event]`，导出大结果集时必须先
   全部放进内存；CLI 的 `--format json-array|csv` 已经流式写出，但 SDK 没有
   对应入口。
3. **跨语言漂移风险**：CLI、Go SDK、Python SDK 各自实现输出编码；批量导出
   一旦进入 SDK，CSV 表头/列顺序、JSON 字段顺序和错误行处理若不一致，下游
   会拿到不同字节。
4. **桥接能力不对等**：Go `bridge.Store` 提供 SQLite 增量同步与索引查询，
   Python 只能直接扫 NDJSON。**已由 T-47 关闭**：Python 新增
   [`tracekit_embed.bridge.Store`](python-sdk/bridge.md)，与 Go 共用 schema v1
   与 `ingest_state`，支持 sync/query/stats/sources 双向互操作。

### 2.2 交付物

#### WS1 段级索引缓存（只读、显式开启）

| 交付 | 说明 |
| --- | --- |
| `tracekitx.SegmentIndex`（Go） | 以 `(path, size, mtime_ns)` 为键，记录每个分段的 `bytes`、`lines`、`min_ts`、`max_ts`、`events`（事件名→计数）、`levels`（级别→计数）、`schema`、`bad_lines` |
| `tracekit_embed.SegmentIndex` + `build_segment_index` / `Reader.build_index`（Python） | 同名字段与 JSON 形状，复用同一份索引文件；`Reader.load_index` 读取 Go/CLI 缓存 |
| `tracekit index` 子命令 | 构建/刷新索引：`--dir`、`--out`、`--force`、`--json`；默认写到缓存目录，也可 `--out` 指定 |
| 查询快路径 | 时间窗不重叠的分段直接跳过；事件名过滤可用 `events` 集合提前排除；索引缺失/不匹配时**自动回退全量扫描**，不改变结果 |
| 失效规则 | `size` 或 `mtime_ns` 变化即重建该分段；截断/轮转分段按新文件处理；索引写入用临时文件 + 原子 rename |

**约束**：索引是纯优化，不是事实来源；删除索引必须得到与无索引完全相同的
查询结果。索引文件不得匹配 `*.ndjson`，不得被 `select_files` 当作数据分段。

#### WS2 流式批量导出 API

| 交付 | 说明 |
| --- | --- |
| `Runtime.Export(w io.Writer, f QueryFilter, opts ExportOptions)`（Go） | 流式写出，`ExportOptions` 含 `Format`（`jsonl`/`json-array`/`csv`）、`Columns`、`Gzip`、`Limit`、`OnProgress` |
| `Reader.export(stream, ...)` / `Reader.export_file(path, ...)`（Python） | 接受可写文本/二进制流或路径；返回 `ExportStats`，不把结果集整体物化；文件模式原子写 |
| `ExportStats` | `matched`、`written`、`skipped`、`bytes`、`errors`、`elapsed`；与 CLI 的跳过计数对齐 |
| 共享编码器 | CLI `query` 与两个 SDK 复用同一套 JSONL/JSON 数组/CSV 编码规则；CSV 列顺序、时间/ID 格式、`kv` 序列化保持现状 |
| 安全写入 | 路径模式默认写临时文件后原子替换；`overwrite=false` 时拒绝覆盖；支持 `context`/取消并清理半成品 |
| 压缩 | `gzip` 可选，Go 用 `compress/gzip`，Python 用标准库 `gzip`，输出可互相解压 |

**不做**：不引入后台常驻索引服务，不改变 ring 写入路径，不缓存查询结果本身，
不改变 CLI 默认 `jsonl` 输出。

#### WS3 跨语言一致性、文档与基准

- 新增 golden 夹具：同一过滤条件下 Go、Python、CLI 的 `jsonl`/`json-array`/`csv`
  输出逐字节比较；坏行、超长行、空结果、gzip 各一组。
- 新增 `docs/sdk-cache-export.md`：索引位置/失效、导出格式、内存与压缩、
  Python/Go 示例；首页与 mkdocs 导航可达。
- 基准新增 `cache-cold` / `cache-warm` / `export-*` 场景，写入
  `docs/benchmarks.md`。**10% 门禁继续只守 Emit/Query/CLI 既有路径**，缓存与
  导出先作为趋势数据，稳定两轮后再决定是否进门禁。
- 保持 `scripts/verify-docsite.sh` 在 CI 中实际构建站点，不只校验 nav。

### 2.3 里程碑

| 里程碑 | 内容 | 退出标准 |
| --- | --- | --- |
| M0（T-27，本轮） | 发布后回归 + 本路线图 | `bench --json`、docsite `--strict`、`go test ./...` 全绿 |
| M1 | 索引格式 v1 + Go/Python 读取 + `tracekit index` | 索引/无索引查询结果逐字节一致；追加、截断、轮转、mtime 变化测试通过 |
| M2 | 导出 API（Go/Python）+ CLI 共享编码器 | 三种格式跨语言逐字节一致；1 GiB 级结果集内存有界；gzip 互通 |
| M3 | 文档、基准、v0.5.0 发布物 | 新页面可达；冷/热查询与导出趋势入基准；发布说明与打包脚本更新 |

### 2.4 验收标准（v0.5.0 退出）

- **正确性**：有索引与无索引、Go/Python/CLI 导出、gzip 开/关，结果逐字节一致。
- **性能**：多分段 + 时间窗/事件名过滤的查询，warm 路径相对 cold 提升 ≥30%；
  Emit 热路径与既有 Query 路径劣化不超过 10%。
- **内存**：导出 1 GiB 输入时峰值内存不随结果集线性增长（以流式写出为证）。
- **兼容性**：NDJSON `v:1` 不变；`Runtime.Query`、`Reader.query`、CLI 默认输出
  不变；新增符号全部为加法。
- **文档**：`docs/sdk-cache-export.md` 从首页可达；mkdocs `--strict` 构建通过；
  `scripts/verify-docs.sh` 与 `verify-docsite.sh` 全绿。
- **发布**：`scripts/verify-release.sh` 六平台打包通过；版本源、CHANGELOG、
  README 与发布说明同步到 `0.5.0`。

### 2.5 风险与缓解

| 风险 | 影响 | 缓解 |
| --- | --- | --- |
| 索引与分段不同步 | 查询漏数据 | 键含 `size`+`mtime_ns`；不匹配即回退全量扫描；索引永不被当作数据源 |
| 并发追加导致尾部截断 | warm 查询丢最后几行 | 只索引已完整换行的分段；查询仍以实际文件为准，索引仅用于跳过 |
| 索引文件被 glob 命中 | 解码报错或污染结果 | 固定后缀（非 `.ndjson`），`select_files` 显式排除；测试覆盖 |
| 导出内存失控 | OOM | 流式编码 + 固定缓冲；对单行超限沿用 8 MiB 上限并计入 `skipped` |
| 跨语言字节漂移 | 下游解析差异 | 共享 golden 夹具；CLI 与 SDK 复用同一编码规则；CI 逐字节比较 |
| 索引构建成本高 | 首次查询更慢 | 按文件增量构建；`tracekit index` 可离线/定时执行；缺失时静默回退 |

### 2.6 非目标

- 不修改 NDJSON `v:1` 字段、顺序或语义；需要改 schema 时单独提升版本。
- 不删除/重命名 `Query`、`Reader`、`CLI query` 的现有符号与默认行为。
- 不引入新的常驻数据库服务或第三方 Python 依赖；SQLite 历史桥仍是可选能力，
  T-47 起 Python 用标准库 `sqlite3` 复用同一 schema，段级索引保持独立 JSON。
- 不默认启用索引，不默认压缩，不改变 `jsonl` 默认输出。
- 不在本轮决定 PyPI 分发；仍以固定 tag + `subdirectory=sdk/python` 安装。

### 2.7 开放问题（T-40 定稿）

1. **索引位置**：默认分段同目录 `.tracekit-index.json`，`--out`/`Save` 可指定
   任意路径；XDG/平台缓存目录未做自动发现。
2. **存储形态**：独立小型 JSON 文件，不复用 `bridge.Store` 的 SQLite——索引
   是纯元数据；T-47 的 Python 历史桥使用标准库 `sqlite3` 读写共享 schema v1，
   但段索引仍不依赖 SQLite。
3. **导出 API**：流式 `io.Writer` 与“路径 + 原子写”两者都提供，路径入口内部
   走同一流式实现。
4. **默认策略**：显式 `--index` / `QueryFilter.Index`；缺失、过期或不匹配时
   回退全量扫描。“存在即用”留待 `v0.5.0-rc` 的真实命中率数据再定。
5. **版本节奏**：先发 `v0.5.0-rc` 供五项目试用，确认索引命中与导出内存后再发
   `v0.5.0`。

T-40 新增的 `tracekit index --check` 与 `IndexCheck` 为第 4、5 项提供数据：
可以直接统计 fresh/stale/missing/untracked 的比例，而不必靠查询耗时猜测缓存
是否生效。

这些问题在 M1 设计评审时定稿；未定稿前不实现对外 API。

## 3. T-39 迭代：接入反馈修复与 SDK 易用性

**主题**：把五项目 W-T 接入回访中“已知但被兼容性约束推迟”的低风险反馈
一次收口，重点是查询路径拼错时的可诊断性、直接解码的行号上下文，以及
`EmitError` 截断的可见性。全部改动保持 NDJSON `v:1` 与既有默认行为。

**目标版本**：v0.4.x（补丁/加法 API，不改变默认查询与写入语义）。

### 3.1 交付物

- **查询目录快速失败**：Go `QueryFilter.RequireDir` 与 Python
  `QueryFilter(require_dir=True)` / `Reader(..., require_dir=True)`；显式开启后
  缺失目录返回 `query: dir "...": no such file`，空目录仍返回空结果。
- **目录/文件语义统一**：Go 核心 `Query`/`Scan`/`Files` 对 `Dir` 指向文件
  直接报错并提示 `Files`；与 Go SDK、Python Reader、CLI 对齐。
- **解码行号上下文**：Go `DecodeLineAt(line, source, lineNo)`；
  Python `decode_line(line, source=..., line_no=...)`。`Scan`/`Reader` 继续自动
  附带 `<path>:<line>`。
- **错误截断可见**：Go/Python `EmitError` 在 160B 截断时追加
  `trunc_error=true`（调用方已提供则不覆盖），短错误不新增字段。
- 文档：`docs/api-reference/core.md`、`go-sdk.md`、`python.md`、
  `docs/sdk-integration.md`、`docs/sdk-quickstart.md` 与
  `docs/p18-adoption-iter.md` §5.2 状态同步；CHANGELOG 记录。

### 3.2 验收标准

- **兼容性**：NDJSON `v:1` 不变；未设置 `RequireDir`/`require_dir` 时缺失目录
  仍返回空结果；`DecodeLine`、`EmitError` 的现有签名与短错误输出不变。
- **一致性**：Go/Python 对文件当目录、缺失目录（显式开启）、截断标记的行为
  与文案一致；`go test` 与 Python 单测覆盖两端。
- **文档**：mkdocs `--strict`、`verify-docs.sh`、`verify-docsite.sh` 通过。
- **回归**：`go build ./...`、`go vet ./...`、`go test -count=1 ./...` 全绿；
  Python 3.8 全量单测通过。

### 3.3 非目标

- 不把缺失目录默认改成错误（避免破坏既有“空结果”调用方）。
- 不引入新的统计计数；截断可见性只通过事件 kv 的加法字段表达。
- 不修改五项目代码；下游仍按 `docs/adoption/*.md` 的清单自行升级。

### 3.4 开放问题

1. 是否在 v0.5.0 把 `RequireDir` 默认打开并提升为跨语言契约？需要五项目
   先确认没有依赖“缺失目录 = 空结果”的启动探测。
2. `trunc_error` 是否需要进入事件目录的 `limits` 模板？当前按普通布尔 kv
   处理，不占 `clip_bytes`。

## 4. T-57 Python 读侧保守行级头部预筛选（2026-12-20 追加）

**主题**：把 T-56 Go 核心的保守行级头部预筛选补齐到 Python 读 SDK，保持
NDJSON `v:1`、公开 API、输出/统计语义与 `baseline.json` 不变。

### 4.1 交付物

- 新增 `sdk/python/tracekit_embed/_prefilter.py`：`HeaderPrefilter` /
  `make_header_prefilter` 只接受规范 ASCII 头部，按 `match_event` 语义判定，
  仅“可证明不匹配 + 尾部整段规范 JSON 校验通过”时跳过 `json.loads`；不确定
  与异常输入全部回退 `decode_line`。
- `_read.py` 的 `_scan` 接入预筛选，覆盖 `scan`/`query`/`query_with_stats`/
  `scan_with_stats`/`export`/聚合及 `Reader`/`Tracer` 读侧入口。
- 新增 `sdk/python/tests/test_prefilter.py`：过滤器等价、非规范回退、事件
  glob/ID/级别辅助对齐、严格诊断、`skip_bad`、`limit` 与 `ScanStats`。
- 文档与基准：`docs/benchmarks.md` §40、`docs/contract-matrix.md` §5、
  `docs/sdk-py-contract.md` §9、`docs/api-reference/python.md` §8 与
  `CHANGELOG.md` 追加记录；`bench_read.py query-filtered` 中位
  166.94→71.73 ms（约 2.3×），`agg-p95-dur` 187.17→182.13 ms。

### 4.2 验收标准

- 等价性：所有头部/组合/`kv` 过滤在规范与非规范混合语料上与
  `decode_line` + `match_event` 逐条一致；畸形行仍保留严格 `<path>:<line>`
  与 `skip_bad`/统计/`limit` 行为。
- 回归：`go build ./...`、`go vet ./...`、`go test ./...` 全绿；Python 3.8
  全量 `unittest` 通过；`scripts/verify-docs.sh` 通过。
- 兼容性：NDJSON `v:1`、Go 核心/CLI、Python 公开导出、`bench_read.py --json`
  结构与 `baseline.json` 不变；§1.4/§39 中“Python 读侧无预筛选”的旧备注由
  §5/§40 追加节取代。

### 4.3 非目标

- 不改写 T-56 Go 预筛选实现，不改变 Go/Python 写端字段顺序。
- 不预筛仅 `kv` 过滤（需要完整解码 `kv`），不新增公开 API 或统计字段。
- 不更新 `baseline.json`，不把绝对耗时设为 CI 阈值。

## 5. T-57 迭代：T-56 预筛选文档/契约矩阵复核与独立微基准

> **T-57 `Scan` 保守行级头部预筛选文档/契约矩阵复核与基准（2026-12-20）**：
> 承接 T-56，核对 `prefilter.go`/`scan.go` 与 `docs/contract-matrix.md`
> §1.4/§2、`docs/api-reference/core.md`、`docs/DESIGN.md`、
> `docs/query-cli-guide.md` 及 `docs/benchmarks.md` §39 的边界与统计说明，确认
> 无过期“Go 文件扫描行级预筛选未实现”表述，并明确保守回退适用于已知头部字段、
> 未知键/`kv` 仍由结构跳过且拒绝前整行 `json.Valid`；新增
> `prefilter_bench_test.go` 的 `BenchmarkRejectHeaderLine` 覆盖规范拒绝/命中、
> 转义值/折叠键/复杂 glob 回退，实测均 0 B/op、0 allocs/op（见
> [benchmarks.md](benchmarks.md) §41，不改既有 §39 编号）；在
> `docs/contract-matrix.md` §6 与 `bench/README.md` 末尾追加复核记录；不改变
> 运行时、公开 API、NDJSON `v:1`、SQLite schema v1 或 `baseline.json`。

## 6. T-58 迭代：T-57 Python 预筛选文档/契约矩阵复核与隔离微基准

> **T-58 Python 读侧保守行级头部预筛选文档/契约矩阵复核与基准
> （2026-12-20）**：承接 T-57 Python 读侧预筛选，核对
> `sdk/python/tracekit_embed/_prefilter.py`、`_read.py` 的 `_scan` 与
> `_export.py`，确认 `docs/contract-matrix.md` §5 五行契约、Python 契约 §9、
> Python API 参考 §8 与 `test_prefilter.py` 的触发/尾部校验/保守回退/诊断
> 统计/limit/助手对齐说明一致，并记录 §1.3/§1.4、`docs/api-reference/core.md`
> §4 与 benchmarks 早期小节的“Python 仍整行解码”属于 T-57 前的历史表述，现由
> §5/§40 及追加补记指向取代；新增
> `sdk/python/bench/bench_prefilter.py` 隔离微基准（11 个规范拒绝/命中/回退
> 场景，5 轮中位 0.12–3.26 µs/行）与
> `sdk/python/tests/test_bench_prefilter.py` JSON 契约用例，实测与复现命令见
> [benchmarks.md](benchmarks.md) §42；同步 `docs/contract-matrix.md` §7、
> `docs/api-reference/core.md` §8、`docs/sdk-py-contract.md` §10、
> `docs/api-reference/python.md` §9 与 `bench/README.md` 末尾记录；不改变运行时、
> 公开 API、NDJSON `v:1`、SQLite schema v1 或 `baseline.json`。

## 7. T-58 迭代：SDK 六格式流式导出（2026-12-20 追加）

**目标版本**：v0.5.x（加法 API，不改变默认 `jsonl` 与既有三格式字节）。

### 7.1 交付物

- Go 核心 `EventEncoder`/`Export`/`ExportFile` 支持 `text`/`table`/`logfmt`
  并新增 `ExportText`/`ExportTable`/`ExportLogfmt`；Go SDK `tracekitx` 透传
  同名常量；未知格式错误列出六项。
- Python `EventEncoder`/`export`/`export_file`/`Reader.export` 同步支持三种
  展示格式并导出 `EXPORT_TEXT`/`EXPORT_TABLE`/`EXPORT_LOGFMT`；新增
  `_display.py` 对齐 Go 的时间、列宽、排序、引号、ID、嵌套 JSON 与 float
  格式。
- CLI `query`/`bridge query` 六种格式统一走 `tracekit.EventEncoder`；
  `tail` 子集与表头行为不变。
- 测试：`cmd/tracekit/export_display_test.go` 对照 CLI/核心六格式全量、过滤与
  空结果；`sdk/go/tracekitx/export_display_test.go`；Python
  `test_export.py`/`test_index_export.py`/`test_cli_contract.py`；跨语言 parity
  追加 `text-all`/`table-warn`/`logfmt-http`。
- 文档：契约矩阵 §8、Python 契约 §11、核心/Go SDK/Python API 参考追加节、
  SDK 缓存导出与 Python 缓存导出追加节、CLI 指南 §6、CHANGELOG 与
  `sdk/python/README.md` 追加记录。

### 7.2 验收标准

- 兼容性：默认 `jsonl`、既有 `jsonl`/`json-array`/`csv`/gzip/原子写/覆盖
  保护/取消/`ExportStats` 不变；NDJSON `v:1`、公开导出、`baseline.json`
  不变。
- 一致性：Go 核心、Go SDK、Python SDK 与 `tracekit query --format` 对六种
  格式（含空结果表头、特殊字符、原始数字词法、嵌套 kv、父 span/截断）逐
  字节一致。
- 回归：`go build ./...`、`go vet ./...`、`go test ./... -count=1`、
  Python `unittest discover` 与 `./scripts/verify-docs.sh` 全绿。

### 7.3 非目标

- 不新增 CLI 格式、不改变 `tail` 可用格式集合、不更改 `--raw` 语义。
- 不把 SDK 导出改为物化结果集，不改变现有三格式字节与错误类型。
- 不为展示格式重写基准阈值，不更新 `baseline.json`。

## 8. T-59 迭代：Python 写入端字段预算截断对齐（2026-12-20 追加）

**目标版本**：v0.5.x（写入端行为对齐加法，不改变正常事件字节与既有读侧 API）。

### 8.1 交付物

- Python `_schema.py` 实现与 Go ring 一致的运行时预算：事件名超 48 UTF-8
  字节截断并置 `trunc_name`；紧凑 kv body 超 256 字节时按字段顺序保留前缀、
  从第一个放不下的字段起整对丢弃并置 `trunc_kv`；双标记固定顺序
  `trunc_kv`、`trunc_name`，普通事件无标记。
- 导出 `MAX_EVENT_NAME_BYTES=48`、`MAX_KV_BYTES=256`（`_budget.py` 默认模板
  复用同一常量）；Python `Stats` 增补 `truncated`，仅统计 kv 截断事件，与 Go
  `Stats.Truncated` 口径一致；`emitted`/`written`/`dropped`/`rejected` 不变。
- 测试：`sdk/python/tests/test_truncation.py` 覆盖 48/256 精确边界、ASCII 与
  多字节 UTF-8 前缀、顺序丢弃/后续字段全丢、双标记顺序、stats 计数、落盘与
  Reader 往返；Go 根目录 `python_truncation_test.go` 的
  `TestPythonSDKTruncationParity` 对照 Go/Python 线行、标记顺序与计数。
- 文档：追加 `docs/sdk-wire-contract.md` §10、`docs/api-reference/python.md`
  §11、`docs/sdk-py-contract.md` §12、`docs/contract-matrix.md` §9、
  `docs/event-catalog.md` §7、`docs/sdk/python.md` §8、
  `sdk/python/README.md`、本页 §8、`docs/benchmarks.md` §44 与
  `CHANGELOG.md` 追加记录。

### 8.2 验收标准

- 兼容性：正常大小事件的 NDJSON `v:1` 字节、默认 API、SQLite schema v1 与
  `baseline.json` 不变；Python 多字节事件名截断始终产生合法 UTF-8。
- 一致性：Go/Python 对 ASCII 超限名、kv 溢出及双标记输出字段顺序、丢弃结果
  与 kv 截断计数一致；读取端仍接受 `trunc_kv`/`trunc_name`/legacy `trunc`。
- 回归：`go build ./...`、`go vet ./...`、`go test ./... -count=1`、
  Python `unittest discover` 与 `./scripts/verify-docs.sh` 全绿。

### 8.3 非目标

- 不改变 Go ring/CLI 的预算值、截断算法或 stats 语义，不改写 CLI 展示格式。
- 不扩展 `Event` dataclass 的公开字段，不改变 `Event.to_dict()` 对截断标记的
  既有渲染，也不把 `FieldBudget.validate` 改为运行时强校验。
- 不新增独立微基准或更新 `baseline.json`。

## 9. T-60 迭代：T-58/T-59 文档复核与六格式导出隔离基准（2026-12-20 追加）

**目标版本**：v0.5.x（文档复核与隔离基准补齐，不改变运行时语义）。

### 9.1 交付物

- 复核 T-58 六格式流式导出与 T-59 Python 写入端字段预算截断的文档/契约矩阵
  覆盖：确认 `docs/contract-matrix.md` §8/§9、`docs/sdk-py-contract.md`
  §11/§12、`docs/api-reference/core.md` §9、`docs/api-reference/python.md`
  §10/§11、`docs/ROADMAP.md` §7/§8 与 `docs/event-catalog.md` §7 与代码及
  测试一致；无运行时或公开 API 变更。
- Go 新增 [`export_bench_test.go`](../export_bench_test.go)
  `BenchmarkEventEncoderFormats`：6 格式 × 4 条确定性语料，两次完整生命周期
  校验确定性/格式不变量后计时单次 `EventEncoder.Encode`（`io.Discard`，
  不含扫描/文件 I/O/表头创建）。
- Python 新增 [`sdk/python/bench/bench_export.py`](../sdk/python/bench/bench_export.py)
  与 [`sdk/python/tests/test_bench_export.py`](../sdk/python/tests/test_bench_export.py)：
  同语料隔离测量六格式单次 `EventEncoder.encode`，固定 `--quick --json`
  stdout 单 JSON 文档、stderr 进度与六格式正值范围。
- 文档：`docs/benchmarks.md` §45、`docs/contract-matrix.md` §10、
  `docs/sdk-py-contract.md` §13、`docs/api-reference/core.md` §10、
  `docs/api-reference/python.md` §12、本页 §9。

### 9.2 验收标准

- 兼容性：NDJSON `v:1`、SQLite schema v1、公开 API、既有三格式字节与
  `baseline.json` 不变。
- 一致性：基准语料与格式不变量与 Go/Python 导出契约一致；bench JSON 契约
  测试固定格式键与正值范围。
- 回归：`go build ./...`、`go vet ./...`、`go test ./... -count=1`、
  Python `unittest discover` 与 `./scripts/verify-docs.sh` 全绿。

### 9.3 非目标

- 不改变导出/截断运行时语义，不新增 CLI 格式，不更新 `baseline.json`。
- 不把隔离基准纳入热路径门槛，不重写既有基准阈值。

## 10. T-61 迭代：`stats --by` 维度对齐 `query --agg --group-by`（2026-12-20 追加）

**目标版本**：v0.5.x（CLI 加法，不改变运行时与既有输出）。

### 10.1 交付物

- `cmd/tracekit/stats.go` 新增 `normalizeStatsBy`/`statsGroupDimension`：
  `stats --by` 从 `level|event|span|trace|none` 扩展到
  `level|event|span|trace|parent|kv:KEY|none`，分组键复用
  `query --agg --group-by` 的 `normalizeGroupBy`/`groupKey`
  （`internal/agg.GroupKey`），两侧键与计数逐字节一致。
- `cmd/tracekit/main.go` 的 usage 与 `docs/api-reference/cli.md` §3 的
  `--by` 取值同步；非法维度仍在扫描前失败、stdout 为空。
- 新增 `cmd/tracekit/stats_by_test.go`：新维度分组行、`--by` 与
  `--agg --group-by` 的键/计数 parity、非法维度错误、`--json` 形状与
  默认行标签不变。
- 新增 `cmd/tracekit/stats_bench_test.go` 的 `BenchmarkStatsGroupKey`：
  9 个维度单次分组键渲染（`level`/`event`/`kv:命中` 为 0 alloc）。
- 文档：`docs/api-reference/cli.md` §9、`docs/query-stats-tail-agg.md` §7、
  `docs/contract-matrix.md` §11、`docs/benchmarks.md` §46、本页 §10 与
  `CHANGELOG.md` 追加记录；`docs_query_stats_tail_agg_test.go` 新增两条
  可执行示例。

### 10.2 验收标准

- 兼容性：不带 `--by` 时 `stats` 的行标签、顺序与计数逐字节不变；
  NDJSON `v:1`、SQLite schema v1、Go/Python SDK 公开 API 与
  `baseline.json` 不变。
- 一致性：同一批事件在 `stats --by DIM` 与
  `query --agg count --group-by DIM` 下的键集与计数一致（`DIM` 取
  `parent`/`kv:queue`/`kv:reason`）；`--json` 的 `by` 为规范化拼写。
- 回归：`go build ./...`、`go vet ./...`、`go test ./... -count=1`、
  `./scripts/verify-docs.sh` 全绿。

### 10.3 非目标

- 不改变 `query --agg` 的输出、分组排序或 `--top` 默认值。
- 不把 `stats` 的 `--by` 扩展为任意表达式，不新增 CLI 子命令。
- 不改 Python/Go SDK 的聚合入口，不更新 `baseline.json`。

## 11. T-62 迭代：`bridge stats --by` 维度对齐 `stats --by`（2026-12-20 追加）

**目标版本**：v0.5.x（CLI/SDK 加法，不改变运行时与既有输出）。

### 11.1 交付物

- `bridge/group.go` 新增 `GroupDimensions`/`NormalizeGroupDimension`/
  `Store.GroupCounts`：SQLite 桥的 `--by` 从 `level|event|none` 扩展到
  `level|event|span|trace|parent|kv:KEY|none`，与 T-61 的 `stats --by` 同一集合。
  `level`/`event`/`span`/`trace`/`parent` 走索引列 `GROUP BY`（列内已是
  `tkwire.FormatID` 的 `0`/`0x…` 拼写）；`kv:KEY` 逐行解码 `kv` 列（`UseNumber`
  保留数字字面量）后走 `agg.KVGroupKey`。
- `internal/agg/agg.go` 抽出 `KVGroupKey`，让桥侧不必构造一次性 `Event` 就能
  复用与 `query --agg --group-by` 相同的 kv 渲染；`GroupKey` 行为不变。
- `cmd/tracekit/bridge.go` 的 `bridge stats` 接受新维度，非法维度在打开数据库
  前失败；`--json` 增 `groups`（`none` 时省略），文本输出对 `level`/`event`
  保留历史专用行，其余维度输出 `<dim>\t键=计数 …`。
- Python `sdk/python/tracekit_embed/bridge.py` 新增
  `Store.group_counts`/`GROUP_DIMENSIONS`/`normalize_group_dimension`，与 Go
  同维度、同键、同错误文案；`__all__` 同步导出。
- 测试：`bridge/group_test.go`（八个维度计数、`none` 为 `nil`、规范化与错误）、
  `cmd/tracekit/bridge_stats_by_test.go`（与 `stats --by` 逐键 parity、文本行
  形状、非法维度）、`t62_group_parity_test.go`（Go 对固定期望 + Python 子进程
  对同一库的逐键 parity）、`sdk/python/tests/test_bridge_group_counts.py`。
- 基准：`bridge/group_bench_test.go` 的 `BenchmarkGroupCounts` 覆盖六个维度，
  并加 `TestGroupCountsBenchWorkloadMatchesStats` 保证基准语料的分组与
  `Stats` 一致。
- 文档：`docs/api-reference/cli.md` §10、`docs/p5-bridge.md` §11、
  `docs/python-sdk/bridge.md` §9、`docs/contract-matrix.md` §12、
  `docs/benchmarks.md` §47、本页 §11 与 `CHANGELOG.md` 追加记录。

### 11.2 验收标准

- 兼容性：默认 `--by event` 的文本与 JSON 输出、`bridge query`、`stats`、
  `query` 全部不变；NDJSON `v:1`、SQLite schema v1 与 `baseline.json` 不变。
- 一致性：同一库上 `bridge stats --by DIM` 与 `tracekit stats --by DIM`
  （同一批事件入 NDJSON）的键与计数一致；Go 与 Python 的 `GroupCounts`
  /`group_counts` 对同一库逐键一致，含布尔/浮点/带空格字符串的 kv 值。
- 回归：`go build ./...`、`go vet ./...`、`go test ./... -count=1`、
  Python `unittest discover` 与 `./scripts/verify-docs.sh` 全绿。

### 11.3 非目标

- 不把 `kv` 分组下推为 SQLite JSON1 表达式，不改 schema，不加新索引。
- 不改变 `bridge stats` 的 `db`/`sources`/`events`/`bytes`/`range` 行，
  不改 `Stats` 结构或 `bridge query` 输出。
- 不新增 CLI 子命令，不更新 `baseline.json`。

## 12. T-63 迭代：`bridge query --agg` 聚合对齐 `query --agg`（2026-12-20 追加）

**目标版本**：v0.5.x（CLI/SDK 加法，不改变运行时、schema 与既有输出）。

### 12.1 交付物

- `bridge/agg.go` 新增 `AggModes`/`NormalizeAggMode`/`NormalizeAggGroupBy`/
  `AggResult`/`Store.Aggregate`/`Store.AggregateGroups`：SQLite 桥的聚合模式从
  无扩展到 `count|sum|avg|p50|p90|p95|p99`，与 `query --agg` 同一集合。
  实现直接复用 `QueryWithStats` 的行路径（SQL 下推时间窗/级别/精确事件名/id/
  `levels`，`kv` 与 glob 走 `tracekit.MatchEvent`），所以过滤、`limit` 与
  `ScanStats` 语义不需要第二套实现；分组键复用 `internal/agg` 的
  `GroupKey`/`KVGroupKey`/`NumericValue`/`NearestRank`。
- `cmd/tracekit/bridge.go` 的 `bridge query` 接受 `--agg`/`--agg-field`/
  `--group-by`/`--top`，依赖校验与 `query` 一致（`--raw` 与 `--agg` 互斥，
  非法模式/空字段/空或未知维度/负 `--top` 在打开数据库前失败），输出复用
  `writeAggResults` 的六个格式化器，与 `query --agg` 逐字节一致。
- Python `sdk/python/tracekit_embed/bridge.py` 新增
  `Store.aggregate`/`Store.aggregate_groups`/`AGG_MODES`/
  `normalize_aggregate_mode`/`normalize_aggregate_group_by`，复用
  `_read` 的 `AggResult`、`_group_key`、`_parse_kv_number`、`_nearest_rank`，
  `__all__` 同步导出。
- 测试：`bridge/agg_test.go`（七种模式固定期望、过滤/limit、五维度分组与排序、
  参数校验）、`cmd/tracekit/bridge_agg_test.go`（与 `query --agg` 11 组 stdout
  逐字节 parity、六格式、`--stats`、参数错误）、`t63_agg_parity_test.go`
  （Go 固定期望 + 与 NDJSON 独立聚合实现逐行 parity）、
  `t63_py_agg_parity_test.go`（Python 子进程逐行 parity，已用变异验证）、
  `sdk/python/tests/test_bridge_aggregate.py`。
- 基准：`bridge/agg_bench_test.go` 的 `BenchmarkBridgeAggregate`（四种模式）与
  `BenchmarkBridgeAggregateGroups`（六个维度），并加
  `TestBridgeAggregateBenchWorkloadMatchesQuery` 保证基准语料的分组总和与行路径
  交付数一致。
- 文档：`docs/api-reference/cli.md` §11、`docs/p5-bridge.md` §12、
  `docs/python-sdk/bridge.md` §10、`docs/api-reference/python.md` §13、
  `docs/contract-matrix.md` §13、`docs/benchmarks.md` §48、本页 §12 与
  `CHANGELOG.md` 追加记录。

### 12.2 验收标准

- 兼容性：`bridge query` 默认 JSONL、`--raw`、`--format`、`--stats`、
  `bridge stats`、`bridge info`、`stats`、`query` 全部不变；NDJSON `v:1`、
  SQLite schema v1 与 `baseline.json` 不变。
- 一致性：同一批事件下 `bridge query --agg ...` 与 `query --agg ...` 的
  stdout 逐字节一致（含 `--group-by kv:KEY` 与 `--top`）；Go 与 Python 的
  `Aggregate`/`aggregate` 对同一库逐行一致，kv 语料含布尔/浮点/带空格字符串。
- 回归：`go build ./...`、`go vet ./...`、`go test ./... -count=1`、
  Python `unittest discover` 与 `./scripts/verify-docs.sh` 全绿。

### 12.3 非目标

- 不把 `kv` 过滤或分组下推为 SQLite JSON1 表达式，不改 schema，不加新索引。
- 不改变 `bridge stats` 的计数入口与默认 `--by event` 输出，不合并
  `stats`/`query --agg` 两个子命令。
- 不新增 CLI 子命令，不更新 `baseline.json`，不改热路径。

## 13. T-64 迭代：`bridge prune` 保留与清理（2026-12-20 追加）

**目标版本**：v0.5.x（CLI/SDK 加法，不改变运行时、schema 与既有输出）。

### 13.1 交付物

- `bridge/prune.go` 新增 `PruneOptions`/`PruneResult`/`Store.Prune`：时间界
  （`ts_ns < BeforeNS`，严格小于）、按 `Sources` 限制、`DropEmptySources`、
  `Vacuum`、`DryRun` 五个维度；谓词由 `pruneWhere` 统一生成，`COUNT` 与
  `DELETE` 共用，因此 dry-run 与真实执行不可能对“哪些行命中”产生分歧。
  `resolvePruneSources` 把拼错的 source 变成错误而不是“删 0 行”。
  `PruneOptions.HasBefore`（Python `before_ns` 默认 `None`）把“未设时间界”与
  “时间界是 1970-01-01”分开，否则 `--before 1970-01-01T00:00:00Z --source SEG`
  会把“删 0 行”误读成“不设界”并删掉整段。
- `cmd/tracekit/bridge_prune.go` 新增 `bridge prune` 子命令：`--db`、`--before
  TIME`、`--keep D`、`--source SEG`、`--drop-empty-sources`、`--vacuum`、
  `--dry-run`、`--json`；所有参数在 `bridge.Open` 之前校验，缺库/非法时间/
  未知 source 退出码 `1` 且 stdout 为空。`--keep` 复用 `parseAgo`，`--before`
  复用 `parseCLITime`，与 `query --last`/`--since` 同一套时间解析。
- Python `sdk/python/tracekit_embed/bridge.py` 新增 `PruneResult` 与
  `Store.prune`，`_prune_where`/`_prune_sources`/`_prune_before_ns` 与 Go
  同谓词、同计数、同 `ingest_state` 策略；写路径用 `BEGIN IMMEDIATE`，
  `__all__` 同步导出。
- 顶层 usage 与 `bridge` 子命令列表补上 `prune`（此前 `tracekit help` 仍只写
  `sync|query|stats|info`）。
- 测试：`bridge/prune_test.go`（严格边界、显式纪元界删 0 行、dry-run 与真实
  计数一致、source 过滤、offset 保留后重 sync 不回灌、清空 source + VACUUM、
  空/负参数）、
  `cmd/tracekit/bridge_prune_test.go`（CLI 计数、`--dry-run`/`--json`、
  source/清空/VACUUM、开库前校验、未知 source 不改数据、帮助与 usage 文本）、
  `t64_prune_parity_test.go`（Go 与 Python 对同一库的 dry-run 计数与真实保留
  行一致）、`sdk/python/tests/test_bridge_prune.py`（12 例，含纪元界 4 例）。
- 基准：`bridge/prune_bench_test.go` 的 `BenchmarkPruneDryRun`、
  `BenchmarkPruneDelete`、`BenchmarkPruneDeleteVacuum`（4 source × 5000 事件、
  删最旧一半），并用 `TestPruneBenchWorkloadDeletesHalf` 钉住语料。
- 文档：`docs/api-reference/cli.md` §12、`docs/p5-bridge.md` §13（并给 §7 的
  两条手工 SQL 加上指向）、`docs/python-sdk/bridge.md` §11、
  `docs/api-reference/python.md` §14、`docs/contract-matrix.md` §14、
  `docs/benchmarks.md` §49、本页 §13 与 `CHANGELOG.md` 追加记录。

### 13.2 验收标准

- 兼容性：`bridge query/stats/info`、`sync`、`stats`、`query`、`tail` 输出
  全部不变；NDJSON `v:1`、SQLite schema v1 与 `baseline.json` 不变。
- 一致性：同一库同一参数下 Go `Prune` 与 Python `prune` 的 dry-run 计数逐项
  相同，真实执行的保留行逐条相同；`--dry-run` 与真实执行的 `before`/`deleted`
  计数相同。
- 安全性：未知/空白 source、负时间界、无任何删除条件均报错；参数错误不创建
  数据库；默认不删 `ingest_state`，重 sync 不回灌已删事件。
- 回归：`go build ./...`、`go vet ./...`、`go test ./... -count=1`、
  Python `unittest discover` 与 `./scripts/verify-docs.sh` 全绿。

### 13.3 非目标

- 不改变 schema（仍 v1）、不加新索引、不做后台自动保留任务。
- 不提供按事件名/级别/`kv` 删除：保留策略只按时间与 source 表达。
- 不改 NDJSON 分段本身：`prune` 只动 SQLite 历史。
- 不合并 `bridge prune` 与 `bridge sync`，也不让 `sync` 隐式执行保留。

## 14. T-61 迭代：SDK 分组聚合读侧基准与固定语料 oracle（2026-12-20 追加）

**目标版本**：v0.5.x（只补基准与守卫用例，不改运行时与公开 API）。

### 14.1 交付物

- 新增 `sdk/go/tracekitx/agg_groups_bench_test.go`：
  `TestAggregateGroupsFixedWorkloadOracle` 直接遍历 `bench/workload.At(i)`
  复算 level/event/kv:queue 分布（与被测代码无共享逻辑），逐组核对
  `Events/Samples/Skipped/Value`、`count` 的 `Samples==Events`、
  `p95` 不丢样本、行序为「值降序、组名升序」、`top` 是全序前缀；
  `BenchmarkSDKAggregateGroups{CountLevel,P95DurLevel,KVPath}FixedWorkload`
  每轮断言组数（4/4/600），组数不符即 `b.Fatal`。
- 新增 `sdk/python/bench/bench_agg_groups.py`：自带确定性 20k 语料与独立
  `oracle()` 复算，计时前逐组核对计数，另核对 `top` 前缀、整语料事件守恒与
  `scan()` 计数一致；任何不符以非零退出并打印 `FAIL:`。`--quick --json`
  的 stdout 单 JSON 文档、stderr 进度、四个用例键与正值范围由
  `sdk/python/tests/test_bench_agg_groups.py` 固定，其中
  `test_wrong_oracle_makes_the_benchmark_fail` 注入错误 oracle 并要求非零
  退出，防止校验退化为硬编码 `ok`。
- 文档：`docs/benchmarks.md` §50、`docs/contract-matrix.md` §15、
  `docs/api-reference/core.md` §11、`docs/api-reference/python.md` §15、
  `docs/sdk-py-contract.md` §14、本页 §14 与 `CHANGELOG.md` 追加记录。

### 14.2 验收标准

- 兼容性：`Runtime.AggregateGroups` 与 `aggregate_groups` 的公开语义、
  分组维度、行序、`top` 行为与错误文案不变；NDJSON `v:1`、SQLite schema v1
  与 `baseline.json` 不变。
- 一致性：Go 与 Python 在同一固定语料上的 level/event/kv:path 分组计数与
  各自 oracle 完全一致，且整语料事件守恒。
- 回归：`go build ./...`、`go vet ./...`、`go test ./... -count=1`、
  `PYTHONPATH=sdk/python python3 -m unittest sdk/python/tests/test_bench_agg_groups.py`
  与 `./scripts/verify-docs.sh` 全绿。

### 14.3 非目标

- 不新增基准门槛，不把读侧基准纳入性能 gate，不更新 `baseline.json`。
- 不改 `AggregateGroups`/`aggregate_groups` 的实现、排序规则或 `top` 默认值。
- 不新增 CLI 子命令，不改 SQLite schema 或 NDJSON 线格式。

## 15. T-65 迭代：`bridge prune` dry-run 与 `--drop-empty-sources` 计数一致性（2026-12-21 追加）

**主题**：关闭 T-64 组合保留路径的计数缺口；不改变 NDJSON `v:1`、SQLite
schema v1、`baseline.json` 或既有输出格式。

### 15.1 问题陈述

T-64 的 `Store.Prune` / `Store.prune` / `bridge prune` 文档承诺 `--dry-run`
的 `before`/`deleted` 计数与真实执行一致，但 Go 与 Python 都把
`SourcesDeleted` 放在事件 `DELETE` 之前统计：

```sql
SELECT COUNT(*) FROM ingest_state
WHERE source NOT IN (SELECT DISTINCT source FROM events)
```

这条查询只统计本 pass 开始前就已经没有事件的 source。真实执行则是先删事件、
再删空的 `ingest_state` 行，因此当同一个 pass 同时按时间界/`--source` 删除事件
并带上 `--drop-empty-sources` 时，本 pass 刚清空的 source 会被真实删除，却既不
计入 dry-run 预测，也不计入真实执行的 `SourcesDeleted`/`SourcesAfter`。已有
测试只覆盖了“先按时间删、下一次单独 drop-empty”，没有覆盖两个动作组合，所以
该不一致未被 T-64 发现。

### 15.2 交付物

- `bridge/prune.go`：
  - dry-run 用与事件删除相同的时间/source 谓词（`pruneWhereFor("e", ...)`）在
    `events` 子查询里做 correlated `NOT EXISTS` 投影：只有“本 pass 事件删除后
    仍存在事件”的 `ingest_state` 行被视为保留，其余计入 `SourcesDeleted`；
    `SourcesAfter = SourcesBefore - SourcesDeleted`。
  - 真实执行在事件 `DELETE` 之后、同一事务内统计并删除空的 `ingest_state` 行，
    用实际删除数回填 `SourcesDeleted`/`SourcesAfter`；`Vacuum` 仍在提交后执行。
  - 保留 `HasBefore` 的显式纪元界语义：纪元界 + `DropEmptySources` 只清理原本就
    空的 source，不会误删仍有事件的 source。
- `sdk/python/tracekit_embed/bridge.py`：`_prune_where(..., alias="e")` 生成同一
  带别名谓词；dry-run 用同一 correlated `NOT EXISTS` 投影，真实路径在
  `BEGIN IMMEDIATE` 事务里删事件后统计并删除空 source，再回填 `sources_after`。
- 测试：
  - `bridge/prune_test.go::TestPruneDropEmptySourcesCombinedWithEventDelete`：
    时间界清空一个/全部 source、`Sources` 过滤清空命名 source、已有空 source
    与本次新清空 source 的组合；dry-run 与真实执行八项计数逐项一致，dry-run 后
    事件与 `ingest_state` 均不变。
  - `cmd/tracekit/bridge_prune_test.go::TestBridgePruneDryRunDropEmptySourcesCountsNewlyEmptied`：
    CLI `--dry-run --json`、文本 `would delete`/`remaining` 与真实执行计数一致，
    真实执行后实际 `ingest_state` 只剩未清空 source。
  - `sdk/python/tests/test_bridge_prune.py`：新增 3 例（组合时间界、`sources` 过滤、
    显式纪元界不误删 source）。
  - `t64_prune_parity_test.go`：dry-run 跨语言用例扩到 9 组，覆盖
    `DropEmptySources` 与时间界/`sources` 的组合。
  - `t65_prune_parity_test.go::TestT65PruneDropEmptyCombinedGoPythonParity`：
    同一 fixture 上 Go 与 Python 依次执行 dry-run/真实 prune，比较完整计数、
    dry-run 后源数量与最终保留事件/source。
- 基准：`bridge/prune_bench_test.go` 新增 `BenchmarkPruneDryRunDropEmpty`（4 source
  × 5000 事件，补 `ingest_state` 行以覆盖投影路径），并用
  `TestPruneBenchWorkloadDropEmptyProjectsTwoSources` 钉住“删最旧一半恰好清空
  2 个 source”的语料与计数。
- 文档：`docs/contract-matrix.md` §16、`docs/benchmarks.md` §51、
  `docs/api-reference/cli.md` §13、`docs/p5-bridge.md` §14、
  `docs/python-sdk/bridge.md` §12、`docs/api-reference/python.md` §16、
  `CHANGELOG.md` [Unreleased] 与本节。

### 15.3 验收标准

- 同一库同一参数下，dry-run 与真实执行的 `EventsDeleted`/`EventsBefore`/
  `EventsAfter` 与 `SourcesDeleted`/`SourcesBefore`/`SourcesAfter` 逐项相同；
  dry-run 不修改事件与 `ingest_state`；真实执行后实际 source 行数等于
  `SourcesAfter`。
- 已有空 source 与本次新清空的 source 均计入 `SourcesDeleted`；显式纪元界
  （`HasBefore` / `before_ns=0`）配合 `DropEmptySources` 不误删仍有事件的 source。
- Go/Python/CLI 三端计数对齐；`bridge query/stats/info/agg/prune` 既有参数与
  输出格式不变；NDJSON `v:1`、SQLite schema v1、`baseline.json` 不变。
- `go build ./...`、`go vet ./...`、`go test ./... -count=1`、Python
  `unittest discover` 与 `./scripts/verify-docs.sh` 全绿。

### 15.4 非目标

- 不改变 schema、不新增索引、不做后台自动保留任务。
- 不改变 T-64 的严格时间边界、source 校验、offset 保留与 `VACUUM` 时机。
- 不扩展按事件名/级别/`kv` 删除，也不修改 NDJSON 分段本身。

## 16. T-66 迭代：文档索引与示例同步（2026-12-21 追加）

**主题**：以 `origin/main@a974949`（T-65 合入后）为基线，补齐 ROADMAP、
API 参考与性能基准的**导航索引和可复制示例**；纯文档追加，不改运行时、
公开 API、NDJSON `v:1`、SQLite schema v1、`baseline.json` 或既有章节编号。

### 16.1 背景与范围

截至 `a974949`，主线已在 `docs/api-reference/{core,go-sdk,python,cli}.md`
末尾累积了 T-58–T-65 多个追加章节，在 `docs/benchmarks.md` 累积到 §51，
在 `docs/ROADMAP.md` 累积到 §15。各节正文完整，但缺少跨页的追加章节索引、
按任务聚合的示例入口，以及基准节号的导航；读者需要逐页翻找 T-61 `stats --by`、
T-63 桥聚合、T-64/T-65 `bridge prune` 等能力对应的命令与守卫。

T-66 只做文档层收口：

- 在 `docs/api-reference.md` 追加“参考页章节索引与示例入口”，按公开面列出
  各分页的追加章节、覆盖能力和对应基准/契约页。
- 在各分页末尾按 main 最大编号顺延追加索引与示例：
  - `docs/api-reference/core.md` §12
  - `docs/api-reference/go-sdk.md` §9
  - `docs/api-reference/python.md` §17
  - `docs/api-reference/cli.md` §14
  每个分页保留原有 §1 起正文不变，新增内容只做索引、命令/代码示例与验证入口。
- 在 `docs/benchmarks.md` 追加 §52：按主题索引 §1–§51，并给出可直接复制的
  基线、桥聚合/保留与读侧基准复现命令；不新增测量数字、不刷新 `baseline.json`。
- 新增验收记录 `docs/acceptance/t66-par-docs.md`，记录基线提交、文件清单、
  真实执行的构建/测试/文档检查结果；并在 `docs/index.md` 与 `mkdocs.yml` 加入口，
  保持文档站可达性与导航检查通过。
- `CHANGELOG.md` 追加 T-66 文档索引条目。

### 16.2 验收标准

- 编号基于 `origin/main@a974949` 的最大号顺延：ROADMAP 15→16、
  benchmarks 51→52、core 11→12、go-sdk 8→9、python 16→17、cli 13→14；
  未改写既有章节编号或默认行为描述。
- 新增链接全部可解析；`docs/acceptance/t66-par-docs.md` 可从 `docs/index.md`
  到达且进入 `mkdocs.yml` 导航；`go test . -run 'TestDocs|TestMkdocs' -count=1`
  与 `./scripts/verify-docs.sh` 全绿。
- 示例命令/代码只用已有 CLI 参数、Go/Python 公开 API 与已有测试名；不含猜测的
  新 flag、虚构测试或硬编码的测试输出。
- `go build ./... && go vet ./... && go test ./... -count=1` 全绿；验收记录只写
  本次实际执行的结果。
- 文档与代码变更均为加法；生产代码、测试逻辑、`baseline.json` 与发布元数据
  不改动。

### 16.3 非目标

- 不新增运行时功能、不修 bug、不改 CLI/Go/Python 的行为或错误文案。
- 不重跑或改写 §1–§51 的历史基准数字，不新增性能门槛，不更新 `baseline.json`。
- 不合并、不改写或重新编号既有章节；不触碰发布流程与 tag。

## 17. T-66 迭代：`tail --last` 初始快照回看窗口（2026-12-21 追加）

**目标版本**：v0.5.x（CLI 加法，不改变运行时、SDK、NDJSON 与 SQLite schema）。

### 17.1 问题陈述

`tail` 通过共享的 `filterOptions` 注册了 `--last`，却在 `runTailContext` 中
显式拒绝，报错 `--last is not supported by tail; use -n for a bounded snapshot`；
查看最近一段时间再决定是否继续跟随时，只能手写 `--since`/`--until`。但直接把
`query --last` 的 `since now-D / until now` 套到 follow 模式也不成立：`until`
固定在启动时刻，会永久过滤掉启动之后追加的新事件。T-66 为 `tail` 实现明确的
`--last D` 语义：它只约束**初始快照**的回看窗口 `[now-D, now]`，快照输出完毕
后 follow 继续使用其余过滤条件（不再保留 `--last` 生成的上下界），新追加事件
不会被“until now”饿死。

### 17.2 交付物

- `cmd/tracekit/tail.go`：移除 `--last` 拒绝分支；初始快照与 follow 分别构建
  过滤器：快照过滤器经 `o.queryFilter()` 获得含 `--last` 的 `Since`/`Until`；
  当 `o.last != ""` 时以 `last=""` 的副本重建 follow 过滤器，仅在进入 ticker
  前切换 `tailFormatter.filter` 为 follow 过滤器。显式 `--since`/`--until`
  在 follow 模式下的语义保持不变；`--last` 与 `--since`/`--until` 互斥、
  非法/负时长、`--since` 晚于 `--until` 的错误仍由共享过滤器在扫描前给出，
  退出码 `1` 且 stdout 为空。
- `cmd/tracekit/main.go`：顶层 `Tail flags` 说明补充 `--last D` 仅界初始快照
  回看窗口、follow 继续。
- 测试：
  - 新增 `cmd/tracekit/tail_last_test.go`：
    `TestTailLastBoundsOnlyInitialSnapshot`（旧于窗口与未来时间的事件均被
    快照排除，仅窗口内事件输出）、`TestTailLastDoesNotStarveFollow`
    （快照排除旧事件；启动后追加的 live 事件即使时间戳大于快照的 now 也被
    follow 输出且旧事件不泄漏）、`TestTailLastValidation`（非法/负时长、
    与 `--since`/`--until` 冲突的报错且 stdout 为空）。
  - 更新 `cmd/tracekit/query_test.go::TestTailShorthandNoFollow`：改为断言
    `--last 5m` 快照排除 1970 fixture 事件，并覆盖 `--last`+`--since` 冲突。
  - 更新 `cmd/tracekit/exit_contract_test.go`：将 `tail-last-rejected` 改为
    `tail-last-conflict`，固定退出码 `1`、空 stdout 与
    `--last cannot be combined with --since or --until` stderr 前缀。
- 文档：`docs/api-reference/cli.md` §15、`docs/query-stats-tail-agg.md` §8、
  `docs/contract-matrix.md` §17、本页 §17 与 `CHANGELOG.md` 追加记录。

### 17.3 验收标准

- 兼容性：`tail` 默认 follow、`-n` 初始行数、`--follow=false` 快照、
  `--since`/`--until`、`--format`、`--project`、轮转/截断/原地重写识别与
  `--level`/`--event`/`--kv` 等共享过滤全部不变；`query`/`stats` 的 `--last`
  语义不变。
- 语义：`--last D` 仅对初始快照施加 `now-D..now` 闭区间；follow 模式新追加
  事件不被 `until` 固定时刻过滤；显式 `--since`/`--until` 仍同时作用于快照与
  follow。
- 错误：`--last` 非法/负时长、与 `--since`/`--until` 冲突在输出前失败，
  退出码 `1`、stdout 为空、stderr 带 `tracekit tail:` 前缀。
- 回归：`go build ./...`、`go vet ./...`、`go test ./... -count=1`、
  Python `unittest discover` 与 `./scripts/verify-docs.sh` 全绿。

### 17.4 非目标

- 不实现滚动窗口或“只保留最近 D 时间”的 follow 过滤；`--last` 不改变已输出
  事件，也不回溯重读旋转前已跳过的历史。
- 不改变 `--n` 的 ring 语义（`--last` 先按时间过滤，再取最近 N 条匹配行）。
- 不修改 Go/Python SDK、SQLite 桥、NDJSON `v:1`、schema v1 或
  `baseline.json`，不新增子命令或基准门槛。

## 18. T-67 迭代：CLI 原子输出与 gzip 压缩（`query`/`bridge query`）（2026-12-21 追加）

**主题**：以 `origin/main@127474f`（T-66 合入后）为基线，让 `tracekit query`
与 `tracekit bridge query` 具备与 SDK `ExportFile` 对齐的落盘能力：可选的
原子文件输出、覆盖保护与标准 gzip 压缩；默认 stdout 字节、既有格式/聚合/
统计语义、NDJSON `v:1`、SQLite schema v1 与 `baseline.json` 全部不变。

### 18.1 问题陈述

SDK 侧已有 `ExportFile`/`export_file`（临时文件 + 原子 rename、覆盖保护、
`Gzip`/`gzip=True`），但 CLI 只能把结果写 stdout：重定向到磁盘既不是原子的
（中途坏行或格式错误会留下半截文件），也没有内建压缩，想把批量导出压缩保存
只能再串外部 `gzip`。`docs/contract-matrix.md` §1.1 的 CLI 列因此把路径原子写
与 gzip 标为 `N/A`。CLI 的聚合结果同样只能走 stdout，无法直接原子落盘。

### 18.2 交付物

- 新增 [`cmd/tracekit/output.go`](../cmd/tracekit/output.go)：
  `outputOptions` 与 `--out FILE`、`--gzip`、`--force` 三个共享标志。
  `outputOptions.validate()` 拒绝空路径、`--out=-`、无 `--out` 的 `--force`
  以及未加 `--force` 时已存在的目标文件；校验在扫描/打开数据库之前执行。
  `openOutput` 在目标目录创建 `.NAME.tmp-*` 临时文件并按 64 KiB 缓冲写入；
  `Commit` 依次 flush、关闭 gzip、关闭临时文件、`chmod 0644`、原子 rename；
  任何错误或 `Abort` 都删除临时文件且不触碰原有目标。Windows 覆盖替换沿用
  与核心 `ExportFile` 相同的“先移除旧文件再 rename”回退。
- `cmd/tracekit/main.go` 的 `query`（逐事件与 `--agg` 两条路径）和
  `cmd/tracekit/bridge.go` 的 `bridge query`（逐行/`--raw` 与 `--agg` 两条
  路径）接入同一输出 sink。默认省略 `--out` 时仍直接写 stdout，字节不变；
  `--out` 时 stdout 为空，文件内容与 stdout 模式逐字节相同，`--stats` 计数行
  仍只写 stderr。`--gzip` 可单独压缩 stdout 流，也可与 `--out` 组合；文件
  内容解压后与未压缩输出逐字节一致。`bridge query` 的输出参数校验仍在
  `bridge.Open` 之前失败，不会因无效 `--out` 创建数据库。
- `query --help`、顶层 usage 与 `bridge` 帮助同步列出 `--out`/`--gzip`/`--force`
  及原子导出示例；`--examples` 行为与既有输出不变。
- 新增 [`cmd/tracekit/output_test.go`](../cmd/tracekit/output_test.go)：
  `TestQueryOutMatchesStdoutForFormatsAndAgg`（jsonl/json-array/table/csv 与
  聚合、自动创建父目录）、`TestQueryOutGzipFileAndStdout`（文件与 stdout 的
  gzip 魔数与解压字节）、`TestQueryOutRefusesOverwriteAndPreservesTargetOnError`
  （覆盖拒绝、`--force`、扫描失败时已有目标不变且临时文件清理）、
  `TestQueryOutValidationFailsBeforeScan`、`TestQueryOutKeepsStatsOnStderr`、
  `TestQueryOutHelpListsFlags`、`TestBridgeQueryOutMatchesStdoutAndGzip`
  （逐行/table/聚合 CSV 与 gzip）与 `TestBridgeQueryOutValidationBeforeOpeningDB`。
- 文档：`docs/api-reference/cli.md` §16、`docs/query-cli-guide.md` §7、
  `docs/contract-matrix.md` §18、`docs/api-reference.md` 追加节、本页 §18 与
  `CHANGELOG.md` 追加记录；不改写既有章节编号与正文。

### 18.3 验收标准

- 兼容性：省略 `--out`/`--gzip` 时 `query` 与 `bridge query` 的 stdout/stderr
  逐字节不变；六种格式、`--raw`、`--agg`、`--limit`、`--stats`、`--index`
  与既有过滤语义不变；NDJSON `v:1`、SQLite schema v1、SDK API 与
  `baseline.json` 不变。
- 一致性：同一参数下 `--out` 文件内容与 stdout 模式逐字节相同；`--gzip`
  解压后与未压缩输出逐字节相同；`--stats` 始终只写 stderr；`bridge query`
  与 `query` 对同一批事件继续逐字节一致。
- 安全性：未加 `--force` 不覆盖已有文件；空路径、`--out=-`、无 `--out` 的
  `--force` 在扫描/开库前报错；扫描或写入失败时临时文件被清理、已有目标保持
  原内容。
- 回归：`go build ./...`、`go vet ./...`、`go test ./... -count=1`、
  Python `unittest discover` 与 `./scripts/verify-docs.sh` 全绿。

### 18.4 非目标

- 不改 `tail` 的持续流与原子输出行为（见 §21 T-71）、
  `stats`/`index` 或 `bridge sync/prune/stats/info`。
- 不新增 CSV 列裁剪、进度回调或上下文取消等 SDK 专有选项；不改变六格式
  编码、聚合模式或错误文案。
- 不改 Go/Python SDK 的导出实现，不更新 `baseline.json`，不新增性能门槛。

## 19. T-69 迭代：CLI CSV 列选择（`query`/`bridge query`）（2026-12-21 追加）

**目标版本**：v0.5.x（CLI 加法，不改变默认输出、SDK、NDJSON 与 SQLite schema）。

### 19.1 问题陈述

SDK 的流式导出已有 `ExportOptions.Columns`（Go）与 `columns=`（Python），
但 `tracekit query --format csv` 与 `tracekit bridge query --format csv`
始终输出固定八列 `ts,ts_ns,level,event,trace,span,parent,kv`，下游想只要
`ts,level,event,kv` 时只能在管道里再用 `cut`/`awk` 按列号裁剪，既无法对调
列顺序，也容易在表头或引号字段上出错。`docs/contract-matrix.md` §1.1 与
`docs/sdk-cache-export.md` 因此把 CLI 的 CSV 列选择标为固定表头/无列裁剪。

### 19.2 交付物

- `cmd/tracekit/output.go`：新增共享 `csvColumnsFlag` / `addColumnsFlag` /
  `validateCSVColumnArgs`，`--columns LIST` 支持逗号分隔与重复指定，忽略名字
  两侧空白并保留给定顺序；显式传空值、未知列、重复列报错。校验明确
  `--columns` 只能配合 `--format csv`，且不能与 `--agg`（聚合 CSV 仍固定八列）
  或 `bridge query --raw` 组合；所有参数错误都在扫描源文件或打开数据库之前
  返回，退出码 `1`、stdout 为空。
- `cmd/tracekit/main.go` 的 `query` 与 `cmd/tracekit/bridge.go` 的
  `bridge query` 接入同一标志和校验，并把校验后的列顺序传给核心
  `tracekit.NewEventEncoder(w, format, columns)`；省略 `--columns` 时仍传 nil，
  默认八列与既有字节完全不变。CSV 列集合与顺序复用核心 `EventCSVHeader`
  契约，CLI 与 Go/Python SDK 对同一列列表逐字节一致；`--out`/`--gzip` 自动
  沿用同一编码结果。
- `query --help`、顶层 usage 与 `bridge` 帮助同步列出 `--columns LIST` 及示例；
  `--examples` 原有输出保持不变。
- 新增 `cmd/tracekit/columns_test.go`：
  `TestQueryCSVColumnsMatchSDKAndOrder`（子集/重排/单列/重复指定/空白裁剪、
  过滤后行集合、与核心 `Export` 逐字节对照、`--gzip` 与 `--out` 透传）、
  `TestQueryCSVColumnsValidationFailsBeforeScan`（非 CSV、未知列、重复列、
  空值、与 `--agg` 冲突及 `--out` 不被创建）、
  `TestBridgeQueryCSVColumnsMatchesQueryAndValidationBeforeDB`（bridge 与 query
  逐字节一致、`--out`、重复列与非 CSV/未知/重复/`--agg`/`--raw` 错误且不建库）
  与 `TestColumnsHelpListsFlag`。
- 文档：`docs/api-reference/cli.md` §17、`docs/query-cli-guide.md` §8、
  `docs/api-reference.md` 追加节、`docs/contract-matrix.md` §19、本页 §19 与
  `CHANGELOG.md` 追加记录；不改写既有章节编号与正文。

### 19.3 验收标准

- 默认兼容：省略 `--columns` 时 `query`/`bridge query` 的六格式、`--agg`、
  `--raw`、`--stats`、`--limit`、`--index`、`--out`/`--gzip`/`--force` 与过滤
  输出逐字节不变；NDJSON `v:1`、SQLite schema v1、Go/Python SDK 公开 API 与
  `baseline.json` 不变。
- 列语义：`--columns` 只接受 `ts|ts_ns|level|event|trace|span|parent|kv`，
  顺序与重复性按用户给定保留；同一列列表下 `query --format csv --columns`、
  `bridge query --format csv --columns` 与 SDK 导出逐字节一致。
- 错误：非 `--format csv`、空列表、未知列、重复列、与 `--agg`/`--raw` 组合
  在扫描或开库前失败，退出码 `1`、stdout 为空，且不创建 `--out` 目标或数据库。
- 回归：`go build ./...`、`go vet ./...`、`go test ./... -count=1`、
  Python `unittest discover` 与 `./scripts/verify-docs.sh` 全绿。

### 19.4 非目标

- 不新增 CLI 格式，不改 `--agg` 聚合 CSV 的固定列、不改 `--format table`
  的列宽/表头或 `--format text`/`logfmt`/`jsonl`/`json-array` 输出。
- 不支持别名、表达式或派生列；不改变 `tail`（持续流仍只支持其既有格式子集）
  与 `stats`/`index`/`bridge sync/stats/prune/info`。
- 不修改核心 `EventEncoder`/`Export`、Python SDK 导出实现，不更新
  `baseline.json`，不新增性能门槛。

## 20. T-70 迭代：`tail` 流式 CSV 与列选择（2026-12-21 追加）

**目标版本**：v0.5.x（CLI 加法，不改变默认 `raw` 跟随输出、SDK、NDJSON 与
SQLite schema）。

### 20.1 问题陈述

T-69 让 `query` 与 `bridge query` 的 CSV 支持 `--columns` 选择列与顺序，
但 `tracekit tail --format csv` 此前被直接判为未知格式，原因是把 CSV 与
`json-array` 一并当成需要结束边界的容器格式。实际上 CSV 只需要在启动时写
一次表头，随后每个事件一行即可持续输出；下游想实时把匹配事件导入表格/BI
时仍只能回到原始 NDJSON 或写脚本转换。T-70 补齐 `tail` 的流式 CSV 与同一
套列选择，保持表头一次、快照与 `query` 逐字节一致。

### 20.2 交付物

- `cmd/tracekit/tail.go`：`normalizeTailFormat` 接受 `csv`（仍拒绝
  `json-array`）；runTail 注册共享 `csvColumnsFlag` 并复用
  `validateCSVColumnArgs`，在所有输出与来源校验之前校验 `--columns`。
  `tailFormatter` 为 CSV 持有同一核心 `tracekit.EventEncoder`（`"csv"` 与
  校验后的列顺序），启动时缓存表头并只写一次；每个命中事件用同一编码器生成
  一行，快照 ring 仍只保存最近 `-n` 条格式化行，follow 逐行写出且不重复表头。
  默认 `raw`、`jsonl`/`text`/`table`/`logfmt`、`--json`、`--project`、
  `--last` 与轮转/截断/回涨跟随语义不变。
- `cmd/tracekit/main.go`：顶层 usage 的 Tail flags 列出 `csv` 与
  `--columns LIST` 及默认八列说明。
- 测试：新增 `cmd/tracekit/tail_csv_test.go`：
  `TestTailCSVMatchesQueryAndSDK`（默认八列、子集/重排/重复指定空白裁剪、
  过滤、`-n` 最近两行单表头，与 `query --format csv` 及
  `tracekit.Export` 逐字节一致）、`TestTailCSVFollowWritesHeaderOnce`（初始
  快照 + 追加事件单表头逐行正确）、
  `TestTailCSVColumnsValidationFailsBeforeOutput`（非 CSV、未知列、重复列、
  显式空值、`json-array`、`--json` 冲突在表头/来源校验前失败且 stdout 为空）
  与 `TestTailCSVHelpListsFlag`；同步更新 `cmd/tracekit/cli_test.go` 中
  原“csv 是未知格式”的断言为 `json-array`。
- 文档：`docs/api-reference/cli.md` §18、`docs/query-cli-guide.md` §9、
  `docs/query-stats-tail-agg.md` §9、`docs/api-reference.md` 追加节、
  `docs/contract-matrix.md` §20、本页 §20 与 `CHANGELOG.md` 追加记录；
  不改写既有章节编号与正文。

### 20.3 验收标准

- 兼容性：省略 `--format` 时 `tail` 仍为 `raw` 原样回放；`jsonl`/`text`/
  `table`/`logfmt`、`--json`、`-n`、`--last`、`--project`、轮转/截断/回涨
  跟随与 `query`/`stats`/`index`/`bridge` 行为逐字节不变；NDJSON `v:1`、
  SQLite schema v1、Go/Python SDK 公开 API 与 `baseline.json` 不变。
- 一致性：`tail --format csv --follow=false` 与 `query --format csv` 在相同
  过滤和 `--columns` 下逐字节一致，并与 SDK `ExportOptions.Columns` 一致；
  省略 `--columns` 时表头为默认八列；follow 模式表头只写一次，后续事件逐行
  追加且顺序正确。
- 错误：非 `--format csv` 的 `--columns`、显式空列表、未知列、重复列、
  `--format json-array`、`--json` 与显式非 `jsonl` 格式冲突在写出表头/数据或
  校验来源前失败，退出码 `1`、stdout 为空。
- 回归：`go build ./...`、`go vet ./...`、`go test ./... -count=1`、
  Python `unittest discover` 与 `./scripts/verify-docs.sh` 全绿。

### 20.4 非目标

- 不新增 `tail --out`/`--gzip`/`--force`，不改持续流 `raw` 默认、`--json`
  `project` 归属或轮转/截断/回涨检测。
- 不支持 `tail --format json-array` 或 `--agg`；不改 `query`/`bridge query`、
  `stats`/`index`/`bridge sync|stats|prune|info` 的列集与格式。
- 不修改核心 `EventEncoder`/`Export`/SDK 导出实现，不更新 `baseline.json`，
  不新增性能门槛。

## 21. T-71 迭代：`tail` 原子输出与 gzip（2026-12-21 追加）

**目标版本**：v0.5.x（CLI 加法，不改变默认 stdout 行为、SDK、NDJSON 与 SQLite schema）。

### 21.1 问题陈述

T-69/T-70 让 `query`、`bridge query` 与 `tail --format csv` 共享 CSV 列选择，
T-67 已为 `query`/`bridge query` 提供原子 `--out`、覆盖保护与 `--gzip`，但
`tail` 仍只能写 stdout：想把最近 N 条快照或一段持续跟随的流保存成压缩且
失败不留半截的文件，只能依赖 shell 重定向。T-71 把同一套 `outputOptions` /
`outputSink` 接入 `tail`，并保持默认 stdout 字节、格式、过滤与轮转/截断/
原地重写跟随语义不变。

### 21.2 交付物

- `cmd/tracekit/tail.go`：注册共享 `--out FILE`/`--gzip`/`--force`，并在
  解析格式/列选择之后、解析项目与校验来源之前调用 `outOpts.validate()`；
  输出统一走 `openOutput` 的 `outputSink`。
  - `--follow=false` 快照在全部输出写完后 `Commit`，文件内容与 stdout 模式
    逐字节一致（含 `raw`/`jsonl`/`csv`/`text`/`table`/`logfmt`、`--columns`、
    `-n`、`--last` 与全部过滤）；来源/扫描失败时临时文件被清理、已有目标
    保持原内容且不创建新目标。
  - 默认 follow 持续写入同目录临时文件，每个轮询周期 `Flush`（`--gzip` 时
    执行 gzip sync flush）；收到 `SIGINT`/`SIGTERM`（或测试 context 取消）
    正常停止时 `Commit` 原子发布，CSV 表头仍只写一次；中途错误走 `Abort`
    清理临时文件。
  - 省略 `--out` 时仍写 stdout；`--gzip` 可单独压缩 stdout；`--stats` 不适用
    于 `tail`，告警/轮转诊断继续只写 stderr。
- `cmd/tracekit/output.go`：新增 `outputSink.Flush()`，先刷新缓冲 writer，
  再对 gzip writer 执行 sync flush，供 `tail` 快照与 follow 周期复用；
  `query`/`bridge query` 既有 `Commit`/`Abort` 语义不变。
- `cmd/tracekit/main.go`：顶层 usage 的 Tail flags 列出 `--out FILE`、`--gzip`、
  `--force` 及 follow 在正常停止时提交的说明；`tail --help` 由共享 flag
  自动列出三项。
- 测试：新增 [`cmd/tracekit/tail_out_test.go`](../cmd/tracekit/tail_out_test.go)：
  `TestTailOutMatchesStdoutForFormatsAndColumns`（六格式中的 raw/jsonl/table/
  csv 与自定义列、自动创建父目录、临时文件清理）、
  `TestTailOutGzipFileAndStdout`（文件 gzip 魔数/解压字节与 stdout 压缩）、
  `TestTailOutRefusesOverwriteAndPreservesTargetOnError`（覆盖拒绝、`--force`、
  缺来源时目标不变且不建新目标）、`TestTailOutValidationFailsBeforeOutput`
  （`--force` 无 `--out`、空白/`-` 路径、已存在目标优先于来源错误）、
  `TestTailOutFollowCommitsOnCleanStop`（follow 写临时文件、取消后原子发布、
  单表头、无临时残留）、`TestTailOutFollowGzipCommitsOnCleanStop`（gzip follow
  有进度刷新且停止后可完整解压）与 `TestTailOutHelpListsFlags`。
- 文档：`docs/api-reference/cli.md` §19、`docs/query-cli-guide.md` §10、
  `docs/query-stats-tail-agg.md` §10、`docs/api-reference.md` 追加节、
  `docs/contract-matrix.md` §21、本页 §21 与 `CHANGELOG.md` 追加记录；
  不改写既有章节编号与正文。

### 21.3 验收标准

- 兼容性：省略 `--out`/`--gzip`/`--force` 时 `tail` 的 stdout/stderr、默认
  `raw` 跟随、`jsonl`/`csv`/`text`/`table`/`logfmt`、`--json`、`--columns`、
  `-n`、`--last`、`--project` 与轮转/截断/回涨检测逐字节不变；
  `query`/`bridge query` 的 `--out`/`--gzip` 行为不变；NDJSON `v:1`、
  SQLite schema v1、Go/Python SDK 公开 API 与 `baseline.json` 不变。
- 一致性：同一快照参数下 `tail --out FILE` 与 stdout 模式逐字节相同；
  `--gzip` 解压后与未压缩输出逐字节相同；follow 模式下 `--out` 期间 stdout
  为空、正常停止后目标文件包含完整流且无重复 CSV/table 表头。
- 安全性：未加 `--force` 不覆盖已有文件；空/`-` 路径、无 `--out` 的
  `--force` 与已存在目标在写表头/校验来源前失败，退出码 `1`、stdout 为空；
  来源或写入失败时临时文件清理、已有目标不变。
- 回归：`go build ./...`、`go vet ./...`、`go test ./... -count=1`、
  Python `unittest discover` 与 `./scripts/verify-docs.sh` 全绿。

### 21.4 非目标

- 不改变 `tail` 的持续流模型、轮转/截断/原地重写检测或 `--interval` 语义。
- 不新增 `tail --agg`/`--format json-array`，不新增 `--stats`，不改 `query`/
  `bridge query`、`stats`/`index`/`bridge sync|stats|prune|info` 的参数。
- 不修改核心 `EventEncoder`/`Export`/SDK 导出实现，不更新 `baseline.json`，
  不新增性能门槛。

## 22. T-73 迭代：CLI 原子输出与 gzip 压缩（`query`/`bridge query`）（2026-12-21 追加）

**主题**：以 `origin/main@4b4124d`（T-71 合入后）为基线，让 `tracekit query`
与 `tracekit bridge query` 具备与 SDK `ExportFile` 对齐的落盘能力：可选的
原子文件输出、覆盖保护与标准 gzip 压缩；默认 stdout 字节、既有格式/聚合/
统计语义、NDJSON `v:1`、SQLite schema v1 与 `baseline.json` 全部不变。

### 22.1 问题陈述

SDK 侧已有 `ExportFile`/`export_file`（临时文件 + 原子 rename、覆盖保护、
`Gzip`/`gzip=True`），但 CLI 只能把结果写 stdout：重定向到磁盘既不是原子的
（中途坏行或格式错误会留下半截文件），也没有内建压缩，想把批量导出压缩保存
只能再串外部 `gzip`。`docs/contract-matrix.md` §1.1 的 CLI 列因此把路径原子写
与 gzip 标为 `N/A`。CLI 的聚合结果同样只能走 stdout，无法直接原子落盘。

### 22.2 交付物

- 新增 [`cmd/tracekit/output.go`](../cmd/tracekit/output.go)：
  `outputOptions` 与 `--out FILE`、`--gzip`、`--force` 三个共享标志。
  `outputOptions.validate()` 拒绝空路径、`--out=-`、无 `--out` 的 `--force`
  以及未加 `--force` 时已存在的目标文件；校验在扫描/打开数据库之前执行。
  `openOutput` 在目标目录创建 `.NAME.tmp-*` 临时文件并按 64 KiB 缓冲写入；
  `Commit` 依次 flush、关闭 gzip、关闭临时文件、`chmod 0644`、原子 rename；
  任何错误或 `Abort` 都删除临时文件且不触碰原有目标。Windows 覆盖替换沿用
  与核心 `ExportFile` 相同的“先移除旧文件再 rename”回退。
- `cmd/tracekit/main.go` 的 `query`（逐事件与 `--agg` 两条路径）和
  `cmd/tracekit/bridge.go` 的 `bridge query`（逐行/`--raw` 与 `--agg` 两条
  路径）接入同一输出 sink。默认省略 `--out` 时仍直接写 stdout，字节不变；
  `--out` 时 stdout 为空，文件内容与 stdout 模式逐字节相同，`--stats` 计数行
  仍只写 stderr。`--gzip` 可单独压缩 stdout 流，也可与 `--out` 组合；文件
  内容解压后与未压缩输出逐字节一致。`bridge query` 的输出参数校验仍在
  `bridge.Open` 之前失败，不会因无效 `--out` 创建数据库。
- `query --help`、顶层 usage 与 `bridge` 帮助同步列出 `--out`/`--gzip`/`--force`
  及原子导出示例；`--examples` 行为与既有输出不变。
- 新增 [`cmd/tracekit/output_test.go`](../cmd/tracekit/output_test.go)：
  `TestQueryOutMatchesStdoutForFormatsAndAgg`（jsonl/json-array/table/csv 与
  聚合、自动创建父目录）、`TestQueryOutGzipFileAndStdout`（文件与 stdout 的
  gzip 魔数与解压字节）、`TestQueryOutRefusesOverwriteAndPreservesTargetOnError`
  （覆盖拒绝、`--force`、扫描失败时已有目标不变且临时文件清理）、
  `TestQueryOutValidationFailsBeforeScan`、`TestQueryOutKeepsStatsOnStderr`、
  `TestQueryOutHelpListsFlags`、`TestBridgeQueryOutMatchesStdoutAndGzip`
  （逐行/table/聚合 CSV 与 gzip）与 `TestBridgeQueryOutValidationBeforeOpeningDB`。
- 文档：`docs/api-reference/cli.md` §20、`docs/query-cli-guide.md` §11、
  `docs/contract-matrix.md` §22、`docs/api-reference.md` 追加节、本页 §22 与
  `CHANGELOG.md` 追加记录；不改写既有章节编号与正文。

### 22.3 验收标准

- 兼容性：省略 `--out`/`--gzip` 时 `query` 与 `bridge query` 的 stdout/stderr
  逐字节不变；六种格式、`--raw`、`--agg`、`--limit`、`--stats`、`--index`
  与既有过滤语义不变；NDJSON `v:1`、SQLite schema v1、SDK API 与
  `baseline.json` 不变。
- 一致性：同一参数下 `--out` 文件内容与 stdout 模式逐字节相同；`--gzip`
  解压后与未压缩输出逐字节相同；`--stats` 始终只写 stderr；`bridge query`
  与 `query` 对同一批事件继续逐字节一致。
- 安全性：未加 `--force` 不覆盖已有文件；空路径、`--out=-`、无 `--out` 的
  `--force` 在扫描/开库前报错；扫描或写入失败时临时文件被清理、已有目标保持
  原内容。
- 回归：`go build ./...`、`go vet ./...`、`go test ./... -count=1`、
  Python `unittest discover` 与 `./scripts/verify-docs.sh` 全绿。

### 22.4 非目标

- 不改 `tail`（持续流仍逐个输出，不新增 `--out`/`--gzip` 容器参数）、
  `stats`/`index` 或 `bridge sync/prune/stats/info`。
- 不新增 CSV 列裁剪、进度回调或上下文取消等 SDK 专有选项；不改变六格式
  编码、聚合模式或错误文案。
- 不改 Go/Python SDK 的导出实现，不更新 `baseline.json`，不新增性能门槛。

## 22. T-72 迭代：`stats` / `bridge stats` 原子输出与 gzip（2026-12-21 追加）

**目标版本**：v0.5.x（CLI 加法，不改变默认 stdout、SDK、NDJSON 与 SQLite schema）。

### 22.1 问题陈述

T-67/T-71 让 `query`、`bridge query` 与 `tail` 共享原子 `--out`、覆盖保护与
`--gzip`，但 `tracekit stats` 与 `tracekit bridge stats` 仍只能写 stdout：
想把一份统计汇总原子落盘、覆盖前确认或压缩保存，只能依赖 shell 重定向，
中途失败可能留下半截文件，也没有 gzip 能力。T-72 把同一套 `outputOptions` /
`outputSink` 接入两个 stats 子命令，保持默认输出逐字节不变。

### 22.2 交付物

- `cmd/tracekit/stats.go`：注册共享 `--out FILE`/`--gzip`/`--force`，在扫描
  来源之前校验 `--by` 与输出参数；扫描完成后通过 `openOutput` 写出文本或
  `--json`，成功 `Commit` 原子发布，失败 `Abort` 清理临时文件。
- `cmd/tracekit/bridge.go`：`bridge stats` 注册同一组输出标志并在
  `bridge.Open` 之前校验；文本与 `--json`（含 `groups`/`by` 字段）都写入
  sink，默认参数与输出形状不变。
- `cmd/tracekit/main.go`：顶层 usage 的 Stats flags 列出三个输出标志；
  `bridge` 帮助的 stats 用法行与说明同步。
- 测试：新增 [`cmd/tracekit/stats_out_test.go`](../cmd/tracekit/stats_out_test.go)：
  `TestStatsOutMatchesStdout`（文本/`--by`/`--json`/嵌套目录/临时清理）、
  `TestStatsOutGzipFileAndStdout`（两个 stats 命令的文本与 JSON）、
  `TestStatsOutRefusesOverwriteAndPreservesTargetOnError`（覆盖拒绝、`--force`、
  坏行与缺库保留目标、不建新目标）、`TestStatsOutValidationFailsBeforeScan` 与
  `TestStatsOutHelpListsFlags`。
- 文档：`docs/api-reference/cli.md` §20、`docs/query-cli-guide.md` §11、
  `docs/query-stats-tail-agg.md` §11、`docs/api-reference.md` 追加节、
  `docs/contract-matrix.md` §22、本页 §22 与 `CHANGELOG.md` 追加记录；
  不改写既有章节编号与正文。

### 22.3 验收标准

- 兼容性：省略 `--out`/`--gzip`/`--force` 时 `stats` 与 `bridge stats` 的
  文本/`--json`/`--by`/`--top`/`--index` 输出逐字节不变；`query`/`bridge query`/
  `tail` 行为不变；NDJSON `v:1`、SQLite schema v1、Go/Python SDK 公开 API 与
  `baseline.json` 不变。
- 一致性：同一参数下 `stats --out FILE`、`bridge stats --out FILE` 与各自
  stdout 模式逐字节相同；`--gzip` 解压后逐字节相同；`--out` 模式 stdout 为空。
- 安全性：未加 `--force` 不覆盖已有文件；空/`-` 路径、无 `--out` 的 `--force`
  与已存在目标在扫描/打开数据库前失败，退出码 `1`、stdout 为空；坏行、缺来源、
  缺库或写入失败时临时文件清理、已有目标不变且不新建目标。
- 回归：`go build ./...`、`go vet ./...`、`go test ./... -count=1`、
  Python `unittest discover` 与 `./scripts/verify-docs.sh` 全绿。

### 22.4 非目标

- 不新增 `stats` 的 CSV/列选择或 `--agg`，不改变 `stats --by` 维度集与 JSON
  字段，不改变 `bridge stats` 默认 `--by event` 行形状。
- 不修改 `query`/`bridge query`/`tail` 的输出参数与行为，不改 `index`、
  `bridge sync|prune|info` 的参数。
- 不修改核心 `EventEncoder`/`Export`/SDK 导出实现，不更新 `baseline.json`，
  不新增性能门槛。

## 22. T-72-par-sdk 迭代：Go/Python SDK 与 CLI 导出格式名一致性审计（2026-12-21 追加）

> 2026-12-21 追加；§1–§21 的编号与既有交付不变。基线
> `origin/main@4b4124d`。本节记录 T-72-par-sdk 并行 SDK/文档线的审计发现、修复与
> 回归证据。

- **审计发现 1（行为漂移）**：CLI `normalizeQueryFormat`/`normalizeTailFormat`
  与 Python 新式 `_export.normalize_export_format`/`EventEncoder` 已对格式名
  做 `trim` + 小写归一，但 Go 核心 `normalizeExportFormat`（Go SDK
  `ExportOptions.Format` 的底层）与 Python 旧式 `_read._normalize_export_format`
  （`Reader.export` 与源优先 `export(dir, dest)`）只接受精确小写；同一个
  `" CSV "` / `"JSON"` 在 CLI/Python 流式导出可用却在 Go SDK 或
  `Reader.export` 报错。
- **审计发现 2（帮助漂移）**：顶层 `tracekit --help` 的 Query `--format`
  只列 `jsonl/text/table/logfmt`，漏掉 `json-array`/`csv`、别名与大小写
  说明；Selection `--kv` 漏掉 `k<=n`/`k>n`/`k<n`/`!k`，与
  `tracekit query --help` 不一致。
- **修复**：`export.go` 的 `normalizeExportFormat` 与
  `sdk/python/tracekit_embed/_read.py` 的 `_normalize_export_format` 统一为
  `trim` + 小写匹配（错误保留原始值回显，Python 旧式路径保留 `QueryError`
  类型）；`cmd/tracekit/main.go` 顶层 usage 补齐六格式/别名/大小写与完整
  `--kv` 语法。NDJSON `v:1`、SQLite schema v1、CSV 默认八列、gzip/原子写、
  `tail` 默认 `raw` 与 SDK 公开签名均不变。
- **测试**：新增 [`t71_consistency_test.go`](../t71_consistency_test.go)
  （core/CLI 格式归一逐字节一致 + 原始错误回显 + 顶层帮助）、
  [`sdk/go/tracekitx/t71_consistency_test.go`](../sdk/go/tracekitx/t71_consistency_test.go)
  与 [`sdk/python/tests/test_t71_format_normalization.py`](../sdk/python/tests/test_t71_format_normalization.py)
  （旧式/新式 `export`、`Reader.export`、`EventEncoder`、`export_file` 五条
  路径）。
- **验证**：`go build ./... && go vet ./... && go test ./... -count=1` 全绿
  （host load average 8.72/16.11/15.29 下仍全部 `ok`）；
  `PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python -q`
  为 408 tests OK（skipped=23）。文档追加
  [`docs/contract-matrix.md`](contract-matrix.md) §22、
  [`docs/api-reference/cli.md`](api-reference/cli.md) §20、
  [`docs/api-reference/core.md`](api-reference/core.md) §13、
  [`docs/api-reference/python.md`](api-reference/python.md) §18 与验收记录
  [`docs/acceptance/t72-par-sdk.md`](acceptance/t72-par-sdk.md)。

## 23. T-72-par-sdk 补充：`kv:KEY` 分组键与桥 kv 存储对齐（2026-12-21 追加）

> 2026-12-21 追加；§1–§22 的编号与既有交付不变，基线
> `origin/main@4b4124d`。本节记录 T-72-par-sdk 审计中发现的 Python 分组键/桥存储
> 一致性缺陷与修复。

- **审计发现**：`sdk/python/tracekit_embed/_read.py` 的 `_format_kv_value`
  只做 Python `json.loads` 后的值格式化，丢失 `_RawInt`/`_RawFloat` 原始
  数字词法，浮点也与 Go `FormatFloat('g', -1, 64)` 不同；实际表现为 CLI
  `query --agg count --group-by kv:ratio` 保留 `1e6`/`1e-7`/`1000000.0`/
  `1e21` 等 token，而 Python `Reader.aggregate_groups` 把 `1e6` 与
  `1000000.0` 合并为 `1000000`、把 `1e-7` 展开为 `0.0000001`、`1e21` 展开
  为 `1000000000000000000000`。`bridge.Store.aggregate_groups` 同受影响；
  `_flush_batch` 另用 `json.dumps` 写 `kv` 列（键序/HTML 转义与 Go
  `json.Marshal` 不同），`group_counts` 解码时也丢失 raw token。
- **修复**：`_read._format_kv_value` 委托 `_display.format_kv_value`；
  `bridge.Store._flush_batch` 用 `_compact_json` 写 `kv` 列；
  `bridge.Store.group_counts` 用 `_RawInt`/`_RawFloat` 解码持久化 kv。
  NDJSON `v:1`、SQLite schema v1、六格式导出字节与既有 API 不变。
- **测试**：`sdk/python/tests/test_agg_hardening.py` 新增 raw token 与复合值
  组键用例；`sdk/python/tests/test_bridge_aggregate.py` 新增
  `BridgeKVGroupKeyTest` 对照 NDJSON/桥聚合/`group_counts`；
  `t71_consistency_test.go` 新增 `TestT71KVGroupKeysMatchPythonAndCLI` 覆盖
  CLI、Python Reader/桥与 Go 桥双向读写。
- **验证**：`go build ./... && go vet ./... && go test ./... -count=1` 全绿
  （host load average 20.23/16.44/15.39 下，根包 14.327s、`bridge` 13.392s、
  `cmd/tracekit` 2.671s、`sdk/go/tracekitx` 0.903s）；
  `PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python -q`
  为 `Ran 408 tests`、`OK (skipped=23)`。文档追加
  [`docs/contract-matrix.md`](contract-matrix.md) §23、
  [`docs/api-reference/python.md`](api-reference/python.md) §19 与
  [`docs/acceptance/t72-par-sdk.md`](acceptance/t72-par-sdk.md) §6。
