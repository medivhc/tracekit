# tracekit API 参考

> 适用：`sdk/VERSION` 当前为 `0.5.0`；事件 schema 固定为 `v=1`。
> 本页是 API 参考的入口，按公开面拆成四页：核心 Go 包、Go embed SDK、
> Python SDK、CLI。各页给出符号、签名与参数；行为契约、兼容承诺和错误语义
> 以对应专项文档为准。

| 公开面 | 导入/命令 | 参考页 | 行为契约 |
| --- | --- | --- | --- |
| 核心 Go 包 | `medivhc/tracekit` | [核心包参考](api-reference/core.md) | [DESIGN](DESIGN.md) |
| Go embed SDK | `medivhc/tracekit/sdk/go/tracekitx` | [Go SDK 参考](api-reference/go-sdk.md) | [sdk-api-v0.5.md](sdk-api-v0.5.md) |
| Python SDK | `import tracekit_embed` | [Python SDK 参考](api-reference/python.md) | [Python README](../sdk/python/README.md) |
| CLI | `tracekit query/stats/tail/bridge` | [CLI 参考](api-reference/cli.md) | [query CLI 指南](query-cli-guide.md) |
| NDJSON 线格式 | Go/Python/CLI 共用 | [线格式契约](sdk-wire-contract.md) | [契约矩阵](contract-matrix.md) |

## 按任务选页

| 想做的事 | 先看 |
| --- | --- |
| 在 Go 服务里初始化、写事件、开 span | [Go SDK 参考](api-reference/go-sdk.md) |
| 自定义存储后端、只读查询分段、看 ring 统计 | [核心包参考](api-reference/core.md) |
| 在 Python 服务/脚本里读写同一批 NDJSON | [Python SDK 参考](api-reference/python.md) |
| 把 NDJSON 增量落入 SQLite，与 Go/CLI 共用历史库 | [Python SQLite 历史桥](python-sdk/bridge.md)、[Go SQLite 桥](p5-bridge.md) |
| 查日志、写管道、做聚合/导出 | [CLI 参考](api-reference/cli.md)、[查询示例索引](query-examples.md) |
| 确认跨语言字段顺序、错误文案和加法兼容 | [线格式契约](sdk-wire-contract.md) |

## 版本与兼容

- 模块版本以 [`sdk/VERSION`](../sdk/VERSION) 为唯一来源，当前为 `0.5.0`；
  Go 的 `tracekit.Version`、`tracekitx.Version`、Python 的
  `tracekit_embed.VERSION` 与 CLI `tracekit version` 都由它派生。
- 事件 schema 版本 `Event.Version`（JSON `v`）独立于模块版本，固定为 `1`。
- v0.5.x 只做加法：导出符号只增不减，NDJSON 顶层字段顺序和类型不变。
  破坏性变更必须进入下一个 minor，并至少保留一个 minor 的弃用期。
  当前契约见 [sdk-api-v0.5.md](sdk-api-v0.5.md)，v0.2 契约保留为
  [历史版本](sdk-api-v0.2.md)。
- 线格式与错误语义由
  [`wire_alignment_test.go`](../wire_alignment_test.go)、
  [`contract_matrix_test.go`](../contract_matrix_test.go) 和
  [`test_wire_alignment.py`](../sdk/python/tests/test_wire_alignment.py) 守卫。

## 验证

```bash
# 各端 API/字段契约
go test ./sdk/go/tracekitx -count=1
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python

# 版本/契约元数据与当前文档页
go test . -run 'TestReleaseMetadata' -v

# 文档链接、索引覆盖与查询示例索引
go test . -run 'TestDocs' -v
```

## T-66 追加：参考页章节索引与示例入口

> 2026-12-21 追加；基线 `origin/main@a974949`（T-65 合入后）。上方入口、
> 版本与兼容承诺不变，四个分页的 §1 起正文与编号也不变；本节只按公开面汇总
> 各页末尾的追加章节和示例入口，不引入新 API。

### 追加章节索引

| 公开面 | 分页与追加章节 | 覆盖能力 | 关联基准/契约 |
| --- | --- | --- | --- |
| 核心 Go 包 | [core.md §8–§11](api-reference/core.md)、[§12](api-reference/core.md) | Python 预筛选复核、六格式导出、导出隔离基准、T-61 分组聚合基准与本节索引 | [benchmarks §45](benchmarks.md)、[§50](benchmarks.md)、[§52](benchmarks.md) |
| Go embed SDK | [go-sdk.md §8](api-reference/go-sdk.md)、[§9](api-reference/go-sdk.md) | `ExportText/Table/Logfmt` 常量、六格式导出、T-66 索引与示例 | [benchmarks §43](benchmarks.md)、[§52](benchmarks.md) |
| Python SDK | [python.md §8–§15](api-reference/python.md)、[§16](api-reference/python.md)、[§17](api-reference/python.md) | 读侧预筛选、六格式导出、字段截断、桥聚合/保留、T-65 组合计数与 T-66 索引 | [benchmarks §40](benchmarks.md)–[§51](benchmarks.md)、[§52](benchmarks.md) |
| CLI | [cli.md §9–§13](api-reference/cli.md)、[§14](api-reference/cli.md) | `stats --by`、`bridge stats --by`、`bridge query --agg`、`bridge prune` 与 `--drop-empty-sources` 组合计数、T-66 示例索引 | [benchmarks §46](benchmarks.md)–[§52](benchmarks.md) |

### 按任务找示例

| 任务 | 参考页入口 | 可复制示例 |
| --- | --- | --- |
| 对比 NDJSON `stats --by` 与 `query --agg --group-by` | [CLI 参考 §9](api-reference/cli.md)、[§14](api-reference/cli.md) | `tracekit stats --dir ./traces --by kv:queue --top 5` |
| 在 SQLite 历史库上分组统计与求 p95 | [CLI 参考 §10–§11](api-reference/cli.md)、[Python 参考 §13](api-reference/python.md) | `tracekit bridge query --db ./trace.db --agg p95 --agg-field dur --group-by event --format csv` |
| 先 dry-run 再清理历史并回收磁盘 | [CLI 参考 §12–§13](api-reference/cli.md)、[Python 参考 §14/§16](api-reference/python.md) | `tracekit bridge prune --db ./trace.db --keep 720h --drop-empty-sources --dry-run --json` |
| 用 Python 写 NDJSON、落 SQLite 再聚合 | [Python 参考 §17](api-reference/python.md)、[SQLite 历史桥](python-sdk/bridge.md) | `sdk/python/examples/bridge_demo.py`；§17 的 `Store.aggregate_groups`/`Store.prune` 片段 |
| 选择导出格式或段级索引缓存 | [核心包 §4.1–§4.2](api-reference/core.md)、[Go SDK §3.5/§8](api-reference/go-sdk.md)、[Python 参考 §10](api-reference/python.md) | `tracekit query --dir ./traces --event 'http.*' --format table`；见 [缓存与导出](sdk-cache-export.md) |
| 查基准节号与复现命令 | [benchmarks §52](benchmarks.md) | §52.1 全节索引与 §52.2 命令；路线图见 [ROADMAP §16](ROADMAP.md) |

### 验证

```bash
go test . -run 'TestDocsAPIReferenceSurfaces|TestDocsLinkIntegrity|TestDocsIndexCoversAllDocs|TestMkdocsSiteConfig' -count=1 -v
./scripts/verify-docs.sh
```

## T-67 追加：CLI 原子输出与 gzip

`tracekit query` 与 `tracekit bridge query`（含 `--agg`/`--raw`）新增
`--out FILE`、`--gzip`、`--force`：省略 `--out` 时仍写 stdout；`--out` 用同目录
临时文件 + 原子 rename 落盘，默认拒绝覆盖已有文件（`--force` 才替换），任何
扫描/写入错误都清理临时文件并保留原目标；`--gzip` 压缩 stdout 或 `--out`
流，解压后与未压缩输出逐字节一致；`--stats` 仍只写 stderr。参数校验在扫描
（`query`）或打开数据库（`bridge query`）之前失败。完整参数见
[CLI API 参考 §16](api-reference/cli.md)，操作示例与失败语义见
[query CLI 实战指南 §7](query-cli-guide.md)，跨端对照见
[契约矩阵 §18](contract-matrix.md)。


## T-69 追加：CLI CSV 列选择

`tracekit query --format csv` 与 `tracekit bridge query --format csv` 新增
`--columns LIST`（逗号分隔、可重复、裁剪空白并保留顺序），可选列与核心
`EventCSVHeader`/SDK 导出相同：`ts,ts_ns,level,event,trace,span,parent,kv`。
省略时保持默认八列且字节不变；显式列表下 CLI 与 SDK 逐字节一致，并可与
`--out`/`--gzip`/`--stats` 组合。空列表、未知列、重复列、非 CSV 格式、与
`--agg` 或 `bridge query --raw` 冲突在扫描/开库前失败。完整参数见
[CLI API 参考 §17](api-reference/cli.md)，操作示例见
[query CLI 实战指南 §8](query-cli-guide.md)，跨端对照见
[契约矩阵 §19](contract-matrix.md)。


## T-70 追加：`tail` 流式 CSV 与列选择

`tracekit tail` 新增 `--format csv` 与 `--columns LIST`：CSV 表头在启动时写
一次（即使 `-n 0`），`--follow=false` 快照与 `query --format csv` 对同一过滤
和列顺序逐字节一致；follow 模式后续追加/轮转的事件继续逐行输出且不重写表头。
`--columns` 与 `query`/`bridge query` 共用同一合法列集合
（`ts,ts_ns,level,event,trace,span,parent,kv`）、重复/空白/顺序规则与早期校验；
省略时默认八列。非 `--format csv`、空列表、未知列、重复列、`--json` 冲突与
`--format json-array` 均在输出前失败且 stdout 为空。完整参数与示例见
[CLI API 参考 §18](api-reference/cli.md)，操作指南见
[query CLI 实战指南 §9](query-cli-guide.md)，跨端契约见
[契约矩阵 §20](contract-matrix.md)，路线图见 [ROADMAP §20](ROADMAP.md)。


## T-71 追加：`tail` 原子输出与 gzip

`tracekit tail` 新增与 `query`/`bridge query` 相同的 `--out FILE`、`--gzip`、
`--force`：`--follow=false` 快照在退出时原子提交，文件内容与 stdout 模式
逐字节一致；默认 follow 写入同目录临时文件并在每个轮询周期刷新（`--gzip`
sync flush），收到 `SIGINT`/`SIGTERM`/context 取消后关闭 gzip 并原子发布，
stdout 为空且 CSV/table 表头仍只写一次。空白路径、`--out=-`、无 `--out` 的
`--force` 与已存在目标（未加 `--force`）在写表头/校验来源前失败，失败时
临时文件清理、已有目标不变。完整参数见 [CLI API 参考 §19](api-reference/cli.md)，
操作示例见 [query CLI 实战指南 §10](query-cli-guide.md)，跨端契约见
[契约矩阵 §21](contract-matrix.md)，路线图见 [ROADMAP §21](ROADMAP.md)。

## T-73 追加：CLI 原子输出与 gzip

`tracekit query` 与 `tracekit bridge query`（含 `--agg`/`--raw`）新增
`--out FILE`、`--gzip`、`--force`：省略 `--out` 时仍写 stdout；`--out` 用同目录
临时文件 + 原子 rename 落盘，默认拒绝覆盖已有文件（`--force` 才替换），任何
扫描/写入错误都清理临时文件并保留原目标；`--gzip` 压缩 stdout 或 `--out`
流，解压后与未压缩输出逐字节一致；`--stats` 仍只写 stderr。参数校验在扫描
（`query`）或打开数据库（`bridge query`）之前失败。完整参数见
[CLI API 参考 §20](api-reference/cli.md)，操作示例与失败语义见
[query CLI 实战指南 §11](query-cli-guide.md)，跨端对照见
[契约矩阵 §22](contract-matrix.md)。

## T-72 追加：`stats` 原子输出与 gzip

`tracekit stats` 与 `tracekit bridge stats` 新增与 `query`/`bridge query`/
`tail` 相同的 `--out FILE`、`--gzip`、`--force`：省略时 stdout 不变；`--out`
写同目录临时文件并在成功后原子发布，自动创建父目录，默认拒绝覆盖（`--force`
替换）；文本与 `--json` 输出落入文件后与 stdout 模式逐字节一致，`--gzip`
可压缩文件或 stdout。参数校验在扫描/打开数据库前失败，失败清理临时文件并
保留已有目标。完整参数与示例见 [CLI API 参考 §20](api-reference/cli.md)，
操作示例见 [query CLI 实战指南 §11](query-cli-guide.md) 与
[stats/tail/agg 示例 §11](query-stats-tail-agg.md)，跨端契约见
[契约矩阵 §22](contract-matrix.md)，路线图见 [ROADMAP §22](ROADMAP.md)。
