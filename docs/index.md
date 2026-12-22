# tracekit 文档导航

> 当前版本：**v0.5.0**（[`sdk/VERSION`](../sdk/VERSION) 是唯一版本源；
> 发布说明见 [v0.5.0](releases/v0.5.0.md)）。
>
> 本页是 `docs/` 的静态入口，按“先上手、再接入、后排障”的顺序组织。
> 所有链接都使用仓库内相对路径：`go test ./...` 中的
> `TestDocsLinkIntegrity` 会检查链接目标是否存在，
> `TestDocsIndexNavigation` 会检查下面主要入口以及本页对全部文档的覆盖。

**主要入口：**

| 入口 | 从这里开始 | 内容 |
| --- | --- | --- |
| README / 快速开始 | [仓库 README](../README.md) | 安装、三步上手、查询速查、FAQ |
| SDK | [SDK 总览](../sdk/README.md) | Go/Python API、接入模板、错误语义 |
| Python SDK | [Python SDK 文档站](python-sdk/index.md) | mkdocs 站点入口：安装、写入/读取、契约、基准 |
| API 参考 | [API 参考](api-reference.md) | 核心 Go 包、Go/Python SDK、CLI 的符号与参数 |
| 查询语法 | [query CLI 实战指南](query-cli-guide.md) | 过滤、时间窗、输出格式、聚合 |
| 查询示例 | [查询示例索引](query-examples.md) | 按任务组织的可复制命令，含 3 条聚合实战配方 |
| 输出稳定性 | [查询输出稳定性](query-output-stability.md) | 扫描/并列排序、序列化顺序与重复运行验证 |
| 性能基准 | [性能基准](benchmarks.md) | ring 写入、Query QPS、CLI/SDK/桥端到端、固定负载集 ingest/query |
| v0.4 规划 | [v0.4 路线图](v04-roadmap.md) | 兼容 minor 的范围、里程碑、五项目升级顺序与开放问题 |
| 后续路线图 | [v0.4 之后的路线图](ROADMAP.md) | T-27 缓存/导出与 T-39 接入反馈修复、SDK 易用性 |
| v0.5 收口 | [T-40 v0.5 收口](t40-v05-closeout.md) | 缓存健康检查、W-T 巡检加固、文档站预算与退出标准 |
| SDK 稳定性 | [T-41 双 SDK sweep 与错误截断](t41-sdk-sweep.md) | Go/Python 重复测试、race 巡检与 120 字节错误值上限 |
| 并行接入 | [并行接入示例（Go/Python）](sdk-parallel.md) | 一个 tracer + goroutine/线程池、关闭竞态与异常路径回归 |
| 缓存与批量导出 | [SDK 段级索引缓存与流式批量导出](sdk-cache-export.md) | `tracekit index`、Go `QueryFilter.Index`、`Runtime.Export/ExportFile` |
| Python 缓存与导出 | [Python SDK：索引缓存与流式导出](python-sdk/cache-export.md) | `Reader.build_index`、`SegmentIndex.save/load`、`Reader.export/export_file` |
| Python 历史桥 | [Python SDK：SQLite 历史桥](python-sdk/bridge.md) | `tracekit_embed.bridge.Store` 增量 sync、共享 Go SQLite schema 的查询/统计 |

## 快速开始

- [仓库 README](../README.md)：安装 CLI/Go/Python、三步上手与 FAQ。
- [平台支持（Linux/macOS/Windows/Android）](PLATFORMS.md)：三平台原生矩阵与
  Python SDK/CLI CI、安装、路径/信号/权限差异、macOS/Linux/Windows 冒烟脚本、
  Termux 与 emulator 验证及 ring 基准。
- [三步上手与演示数据](t08-onboarding.md)：不写业务代码也能生成一份可查询的数据。
- [示例 demo](../example/demo/README.md)：确定性事件生成器与查询演练。
- [双语言示例 ecosystem](../example/ecosystem/README.md)：Go gateway + Python worker
  共享 schema、生命周期与版本字段。
- [五项目接入指南 v2](integration-guide-v2.md)：platoon、tun-cake 等项目的实测配置。
- [W-T 接入包使用指南 v2](wt-adoption-kit-v2.md)：安装、5 项目落点、事件契约、验证门禁与灰度的一页指南。
- [事件目录与字段预算](event-catalog.md)：五项目验收事件基线、48B/256B 预算、`trunc_kv`/`trunc_name` 观测与下游 CI 校验片段。
- [W-T 五项目验收复核（v0.4 起步）](adoption/wt-acceptance-v04.md)：五项目当前 pin、最新 SDK 兼容结果、接入方反馈与升级清单。
- [深化-11 五项目接入回访](adoption/deepen-11-sweep.md)：当前 `origin/main` 的只读验收、依赖矩阵与问题回收。
- [5 个项目 10 分钟接入](adoption/README.md)：可复制可跑的最小片段。
- [T-12 下游接入演示](t12-adoption.md)：指南与 e2e 校验的交付记录。

## 五项目接入（adoption）

面向“已有服务、想在一个迭代内接上 tracekit”的 10 分钟指南：

- [接入指南总览](adoption/README.md)：选型表、共同 10 分钟路径、span 语义与统一目录。
- [platoon（Python）](adoption/platoon.md)
- [tun-cake（Go）](adoption/tun-cake.md)
- [agent-runtime（Go）](adoption/agent-runtime.md)
- [fwdstack（Go）](adoption/fwdstack.md)
- [certwarden（Go）](adoption/certwarden.md)
- [T-12 接入演示交付说明](t12-adoption.md)
- [W-T 事件覆盖抽查（T-31/T-35）](wt-coverage-audit.md)：五个 `wt-tracekit` 分支快照的类别覆盖、事件目录差异与缺口清单。
- [W-T 使用一致性抽查（T-34）](wt-consistency-p34.md)：事件命名语法/词表、错误后缀、HTTP 边界与 ≥3 类覆盖复核。
- [W-T 接入稳定性复跑（T-34）](wt-stability-p34.md)：五项目多轮 acceptance 的通过率、flake 观察与覆盖矩阵复核。
- [T-36 五项目 W-T 回归与 SDK 稳定性](t36-wt-regression.md)：当前 `main` 的 ≥3 类/关键事件校验、30/30 acceptance、Go/Python SDK 10 轮巡检与 T-34 基准复核。
- [T-37 五项目真实链路抽样与双 SDK 基准](t37-wt-live.md)：五项目真实 CLI/daemon/mux 抽样、关键事件 NDJSON 校验，以及 Go/Python SDK 的 T-37 基准。
- [T-38 五项目 wt-tracekit 接入健康巡检](t38-par-adopt.md)：五个接入分支的本地/远端同步、主线合入、tracekit 依赖新鲜度与 ≥3 类关键事件复核。
- [P18 接入方坑清单与 SDK 错误改进](p18-adoption-iter.md)：五项目走查、28 条 checklist、错误文案改动。
- [可运行示例](../example/adoption/README.md)

## SDK

- [SDK 接入 5 步（Go/Python）](sdk-quickstart.md)：初始化、span、五项目关键事件、关闭与常见错误，附 5 条新用户接入 FAQ。
- [并行接入示例（Go/Python）](sdk-parallel.md)：一个 tracer 供 worker pool/线程池共享，含关闭竞态、计数器与 ≥8 条异常路径回归。
- [SDK 使用指南（Go/Python）](sdk/README.md)：选型、5 分钟路径、共通概念与配置变量。
- [Go `tracekitx` 完整指南](sdk/go.md)：安装、初始化、span/HTTP 埋点、查询与 CSV/JSON 导出、FAQ。
- [Python `tracekit_embed` 完整指南](sdk/python.md)：安装、contextvars、错误 helper、Reader/聚合/CSV 导出、FAQ。
- [Python SDK 文档站](python-sdk/index.md)：mkdocs 站点入口，30 秒写入/读取、配置、生命周期与基准速览。
- [SDK 可运行示例](sdk/examples/README.md)：Go/Python quickstart 与 CLI 读取/导出命令。

### Go

- [Go SDK v0.5 API 契约](sdk-api-v0.5.md)：稳定公开面、生命周期、错误语义与兼容策略。
- [Go SDK 接入示例](sdk-integration.md)：最小服务、HTTP/worker span、关闭与排障。
- [sdk/go/tracekitx README](../sdk/go/tracekitx/README.md)：包级快速参考。
- [SDK 总览](../sdk/README.md)：Go/Python 的共同线格式与接入约定。

### Python

- [Python SDK README](../sdk/python/README.md)：零依赖写入端、`Reader` 读端、代码示例。
- [Python SDK 索引缓存与流式导出](python-sdk/cache-export.md)：`Reader.build_index`/
  `SegmentIndex.save/load` 复用 Go/CLI 的 `.tracekit-index.json`，以及
  `Reader.export/export_file` 的 `jsonl`/`json-array`/`csv`、gzip、取消与原子写。
- [Python SDK 历史桥](python-sdk/bridge.md)：`tracekit_embed.bridge.Store` 的
  增量 sync、共享 Go schema v1 的查询/统计与双向互操作。
- [Python SDK 契约（stats/tail/agg/异常）](sdk-py-contract.md)：14 条跨端用例，
  固定统计计数、tail 快照顺序、聚合排序/`skipped`/CSV 与异常层次。
- [跨语言 SDK 设计与 Python 读写](t12-sdk.md)：为什么以 NDJSON 为唯一契约。
- [Python 生命周期对齐](t06-python-sdk.md)：与 Go v0.2 的关闭/拒绝语义。

### 设计与稳定性

- [跨端契约矩阵](contract-matrix.md)：Go 核心/Go SDK/CLI/Python 共用
  `testdata/contract-matrix.json` 的字段算子、级别、时间窗与错误语义。
- [跨语言 NDJSON 线格式契约](sdk-wire-contract.md)：顶层字段顺序/类型、kv 编码、
  加法兼容、Python 读写错误文案与 `emit_error*` 语义。
- [T-03 SDK 设计](t03-sdk.md)：值类型、span、上下文与 wire schema。
- [T-04 SDK 健壮性](t04-sdk-robust.md)：ring 满、并发 writer、Close 竞态。
- [T-41 双 SDK 稳定性 sweep 与错误截断](t41-sdk-sweep.md)：Go/Python 各 10 轮
  重复测试、race 巡检，以及错误中回显值的 120 字节上限。
- [存储后端 Backend/Sink](backends.md)：可插拔落盘目标、默认 NDJSON 实现与自定义示例。
- [P7 SDK 生态迭代](p7-ecosystem.md)：版本号统一、双语言示例与审计回访。

## API 参考

按公开面拆分的符号与参数索引；行为契约和兼容策略仍以专项文档为准。

- [API 参考总览](api-reference.md)：四类公开面的入口、版本/兼容承诺与验证命令。
- [核心 Go 包 `medivhc/tracekit`](api-reference/core.md)：`Init`/`Config`、
  `*Tracer`、字段构造器、`QueryFilter`/`KVFilter`、存储后端与生命周期语义。
- [Go embed SDK `tracekitx`](api-reference/go-sdk.md)：`New`/`Init`/`InitFromEnv`、
  `Runtime` 方法、HTTP 中间件、环境变量与类型别名。
- [Python SDK `tracekit_embed`](api-reference/python.md)：`Tracer`/`Reader`、
  `QueryFilter`/`KVFilter`、`Event`/`AggResult`、编解码与异常体系。
- [CLI `tracekit`](api-reference/cli.md)：`query`/`stats`/`tail`/`bridge` 的
  参数、输出格式、聚合语义、退出码与常见错误。
- [当前 Go SDK v0.5 API 契约](sdk-api-v0.5.md)：稳定公开面与错误包装的行为细节。
- [历史 Go SDK v0.3 API 契约](sdk-api-v0.3.md)：上一 minor 的稳定公开面，保留供旧版本对照。
- [历史 Go SDK v0.2 API 契约](sdk-api-v0.2.md)：更早的稳定公开面，保留供旧版本对照。
- [跨语言 NDJSON 线格式契约](sdk-wire-contract.md)：字段顺序/类型与加法兼容。

## 查询语法

- [query CLI 实战指南](query-cli-guide.md)：**查询语法的权威说明**，含过滤、时间窗、
  输出格式、聚合和五个典型场景。
- [查询示例索引](query-examples.md)：按“看错误、跟 trace、按字段过滤、导出、聚合、
  管道、SQLite”组织的可复制命令，附 p95/错误分布/字节汇总 3 条聚合实战与
  可核对输出。
- [stats / tail / agg 命令示例](query-stats-tail-agg.md)：三类非逐条查询各
  ≥2 条可复制命令，含有界快照、JSON 输出与 CSV 聚合。
- [聚合查询实战配方](query-aggregation-examples.md)：按“先看量、再抓现场、后做
  聚合”的顺序给出 stats 3 条、tail 3 条、agg 5 条可复制命令，附可核对输出与
  一条完整排障链。
- [聚合与导出教程](aggregation-export-tutorial.md)：从 `count`、`--group-by`
  到 `sum`/`avg`/`p95`，再到 CSV/JSON 数组导出；命令逐条可运行并有 docsite
  测试守卫预期输出。
- [聚合与导出示例](../example/query-agg/README.md)：可运行的 `count`/`--group-by`
  与 CSV/JSON 数组导出 quickstart。
- [Go SDK 聚合示例](../example/sdk-aggregate/README.md)：`Aggregate`/
  `AggregateGroups` 的标量/分组/top-N/`-json` 用法，与 Python 读取同一数据集。
- [查询输出稳定性](query-output-stability.md)：扫描/并列排序、CSV/JSON 固定
  字段顺序、stdin 等价与三次运行逐字节验证；配套
  [`example/query-stability`](../example/query-stability/README.md)。
- [README 查询 CLI](../README.md#查询-cli)：最小可复制命令速查。
- [P1 查询扩展](p1-query-extras.md)：`--limit`、`--skip-bad`、stdin 等基础能力。
- [P2 查询加固](p2-query-hardening.md)：8 MiB 行上限、坏行定位、边界行为。
- [P3 查询 UX](p3-query-ux.md)：`--format text`、`-` 管道输入、帮助文案。
- [T-07 CLI UX](t07-query-cli-ux.md)：示例、错误提示与退出码。
- [T-09 聚合与打磨](t09-query-polish.md)：`--agg sum|avg|p95` 与 SDK 错误文案。
- [T-15 CLI UX](t15-cli-ux.md)：`--format table` 表格输出与常见一行命令速查。
- [SQLite 历史桥](p5-bridge.md)：`tracekit bridge` 的离线/历史查询路径。
- [SDK 段级索引缓存与流式批量导出](sdk-cache-export.md)：`tracekit index` 构建
  可选缓存、Go `QueryFilter.Index` 复用缓存、`Runtime.Export/ExportFile` 流式
  写出 `jsonl`/`json-array`/`csv`，含 gzip、原子写与 CLI 逐字节一致示例。

## 性能基准

- [性能基准](benchmarks.md)：ring 写入、Query QPS、Python SDK、CLI 10/100 MB、
  SQLite 桥、固定负载集 ingest/query 的实测数据、复现命令与 CLI 回归门槛（T-14）。
- [T-05 SDK/生态基准](t05-sdk-bench.md)：SDK 热路径与查询 QPS 的详细方法。
- [T-11 发布回归](t11-release-regression.md)：v0.2.0 发布前的跨端回归结果。
- [T-19 v0.3 发布回归](release/v03-regression.md)：全量测试与 CLI/query 冒烟证据。
- [P32 v0.3.1 发布回归](release/v031-regression.md)：版本同步、Go/Python 全量测试与 SDK 冒烟证据。
- [T-35 Go/Python SDK 发布前回归](t35-release-regression.md)：`stats`/`tail`/`export`
  双向字节对齐、异常路径与五项目接入一致性复核。
- [T-37 五项目真实链路抽样与双 SDK 基准](t37-wt-live.md)：真实 CLI/daemon/mux
  的 NDJSON 关键事件校验，以及 Go/Python SDK 的 T-37 基准与 §26 对照。
- [T-14 v0.3.2 发布复核](releases/v0.3.2.md)：版本/文档同步、Python 基准复跑与 `--json` 输出修复。
- [T-05 生态产品化](t05-ecosystem.md)：五项目接入前的生态盘点。
- [T-27 发布后回归](t27-post-release.md)：v0.4.0 的 `bench --json`、docsite
  `--strict` 构建与跨端回归证据，附发布物缺口。

## 设计与发布

- [v0.4 规划与落地起步](v04-roadmap.md)：兼容 minor 的目标、工作流、里程碑、风险与非目标。
- [v0.4 之后的路线图](ROADMAP.md)：T-27 SDK 缓存/批量导出迭代的目标、工作流、里程碑、验收与开放问题。
- [T-40 v0.5 收口](t40-v05-closeout.md)：缓存健康检查、W-T 巡检加固与文档站性能门槛的交付与 v0.5 退出标准核对。
- [T-41 v0.5 发布候选](t41-v05-rc.md)：五项目 W-T 巡检复跑、`main_head` 刷新、版本/发布物定稿与六平台打包。
- [T-43 v0.5 发布前终检](t43-release-final.md)：t42 双 SDK 的 import、`stats`/`tail`/`agg` 与异常路径复跑，release notes 定稿；§5 记录合并后在 `4bfcada` 上的二次复跑。
- [P48 v0.5.0 定稿](p48-v05-final.md)：`ba43397` 上的五项目验收复跑、release notes 终稿与 `v0.5.0` annotated tag 准备清单。
- [P50 v0.5.0 发布产物核验](p50-release-verify.md)：以 `v0.5.0` tag 为基线核对版本源/CHANGELOG/README/docsite 首页，并复跑 Go/Python 接入示例与发布门禁。
- [P51 发布 tag 门禁](p51-tag-gate.md)：推送前检查 annotated 类型、版本匹配、非空注解与 HEAD 历史；已发布 `v0.5.0` 保持不动。
- [T-45 五项目采纳回访与 README 契约修复](t45-adoption-parity.md)：下游五个 `origin/main` 的依赖/接线/事件基线复核，修复 T-44 引入的 Go/Python README parity 示例失效并回刷采纳文档状态。
- [T-27 发布后回归](t27-post-release.md)：v0.4.0 发布后的基准 JSON、文档站构建与打包核验记录。
- [设计文档 DESIGN](DESIGN.md)：事件模型、ring buffer、落盘与查询实现。
- [发布流程](releasing.md)：版本号、tag、产物与回归清单。
- [v0.5.0 发布说明](releases/v0.5.0.md)：当前 minor 的新增能力、安装与升级影响。
- [v0.4.0 发布说明（历史）](releases/v0.4.0.md)：上一 minor 的聚合与目录能力。
- [v0.3.1 发布说明](releases/v0.3.1.md)：上一补丁版本的公开面与兼容承诺。
- [v0.3.0 发布说明](releases/v0.3.0.md)：v0.3 系列首个版本的公开面与兼容承诺。
- [v0.2.0 发布说明（历史）](releases/v0.2.0.md)：上一版本的公开面与兼容承诺。
- [产品视角验收（v0.2.0）](product-acceptance.md)：从 README 出发逐条跑通用户路径。
- [T-66 文档并行线验收记录](acceptance/t66-par-docs.md)：基于 `origin/main@a974949` 的 ROADMAP / API 参考 / 基准索引与示例追加、文档检查与实际测试结果。
- [T-67 测试稳定性并行线验收记录](acceptance/t67-par-flake.md)：`TestEmitHotPathBudget` 在共享主机上的绝对墙钟预算假红复现、同机校准相对预算修复与负载/全量验收证据。
- [T-72-par-sdk 并行 SDK/文档线验收记录](acceptance/t72-par-sdk.md)：Go/Python SDK 与 CLI 导出格式名归一漂移、顶层帮助同步、跨端逐字节回归与全量验收结果。
- [CHANGELOG](../CHANGELOG.md)：按版本累积的变更记录。

## 历史工作包

- [T-02 产品化冲刺](t02-productize.md)：v0.2 缺口审计、跨端契约矩阵与接入反馈。
- [WT-A 接入覆盖巡检](integration-audit.md)：五项目关键事件 ≥3 类、生产接线与全量测试复核。
- [P18 接入方坑清单](p18-adoption-iter.md)：从五项目用法反推的常见坑与 SDK 错误文案改进。
- [P20/P21 NDJSON sink 重构与复测](benchmarks.md)：`internal/tkwire` 收敛后
  热路径仍 0 alloc，重构前后基线一致（见基准 §10）。
- [P22 SDK quickstart 修正](sdk-quickstart.md)：命令、预期输出与新用户 FAQ。
- [P23 Python 读侧错误与 wire 契约](sdk-wire-contract.md)：坏行定位、字段顺序/
  类型对齐与 `emit_error*` helper。
- [P29 文档站第三轮迭代](api-reference.md)：新增核心 Go 包、Go SDK、Python SDK、
  CLI 四类 API 参考页与查询示例索引，补齐索引导航与断链检查。
- [P30 查询输出稳定性](query-output-stability.md)：固定数据/并列值/缺字段的
  端到端示例，验证扫描顺序、并列排序与重复运行逐字节一致。
- [W-41 v0.3 文档与发布元数据同步](api-reference.md)：API 参考页对齐
  `sdk/VERSION`，当前契约指向 v0.3，并新增文档版本漂移守卫。
- [T-07 集成审计](integration-audit-t07.md)：原始五项目审计的过程与结论。
- [集成审计整改回访](integration-audit-followup.md)：T-07 整改项在 v0.2.0 后的复核。
- [T-14 v0.2 发布准备](t14-release-v02.md)：版本/发布元数据对齐、CLI 查询基线
  回归门槛与 docs 索引收口。
- [协调者总览](coordinator/00-overview.md)：任务拆分与并行线约定。

## 文档维护

- 新文档请放进 `docs/`，并在本页对应分类中加一条链接；如果属于新的工作包，
  同时放进“历史工作包”。
- 内部链接一律写相对路径（不要写 `/docs/...` 或 GitHub 绝对 URL），并尽量链接
  到具体文件而不是目录。
- 运行 `go test . -run 'TestDocs'` 可在本地检查链接完整性与本页覆盖情况；
  `./scripts/verify-docs.sh` 是同一套检查的一行入口。
