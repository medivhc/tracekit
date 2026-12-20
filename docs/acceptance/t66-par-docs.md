# T-66 文档并行线验收记录（t66-par-docs）

> 验收日期：2026-12-21
> 分支：`t66-par-docs`（基于 `origin/main@a974949d4667a942fccb107071161b0269344aaa`，不修改 `main`）
> 目标：基于最新 main 更新 `docs/ROADMAP.md` / `docs/api-reference` / `docs/benchmarks.md` 的索引与示例，并记录验收证据
> 结论：**通过**（构建、vet、全量测试与文档检查均已在本分支实际执行，结果见 §3）

## 1. 基线与本轮范围

- 基线提交：`a974949d4667a942fccb107071161b0269344aaa`
  （`[t65-next] T-65: docs, contract matrix and benchmark record for prune drop-empty fix`）。
- 本轮为纯文档追加：不改生产代码、测试逻辑、公开 API、NDJSON `v:1`、
  SQLite schema v1、`baseline.json` 或发布元数据。
- 只推 `t66-par-docs` 分支；不推送 `main`。

## 2. 交付物与编号

以 `a974949` 上各文件最大章节号为准顺延，既有正文与编号不改：

| 文件 | 追加内容 | 编号 |
| --- | --- | --- |
| `docs/ROADMAP.md` | T-66 文档索引与示例同步迭代记录：背景、交付物、验收标准、非目标 | §16（main 最大 §15） |
| `docs/benchmarks.md` | §1–§51 主题索引与可复制复现命令；不新增测量数字、不刷新基线 | §52（main 最大 §51） |
| `docs/api-reference.md` | 参考页追加章节索引（T-58–T-65）与按任务找示例入口 | 追加节 |
| `docs/api-reference/core.md` | 追加章节索引与段索引 + `ExportFile` 表格导出示例 | §12（main 最大 §11） |
| `docs/api-reference/go-sdk.md` | 追加章节索引与 `AggregateGroups` + `ExportFile` 示例 | §9（main 最大 §8） |
| `docs/api-reference/python.md` | 追加章节索引与写入 → `Store.sync_dir` → `aggregate_groups` → `prune` dry-run 示例 | §17（main 最大 §16） |
| `docs/api-reference/cli.md` | 追加章节索引与 T-61–T-65 按任务命令示例 | §14（main 最大 §13） |
| `docs/acceptance/t66-par-docs.md` | 本验收记录 | 新文件 |
| `docs/index.md` / `mkdocs.yml` | 验收记录入口与导航，保持文档站可达性检查通过 | 追加条目 |
| `CHANGELOG.md` | `[Unreleased]` 追加 T-66 文档索引条目 | 追加条目 |

## 3. 验收执行

环境和命令均在仓库根目录执行（Go 位于 `/usr/local/go/bin`，已加入 `PATH`）。

| # | 检查项 | 命令 | 实际结果 | 结论 |
| --- | --- | --- | --- | --- |
| 3.1 | 构建 | `go build ./...` | 退出码 `0`，无输出 | 通过 |
| 3.2 | 静态检查 | `go vet ./...` | 退出码 `0`，无输出 | 通过 |
| 3.3 | 全量测试 | `go test ./... -count=1` | 退出码 `0`，全部包 `ok`（`medivhc/tracekit` 16.721s、`bridge` 9.706s、`cmd/tracekit` 2.562s、`sdk/go/tracekitx` 0.855s） | 通过 |
| 3.4 | 文档链接与站点配置 | `./scripts/verify-docs.sh` | 退出码 `0`：`TestDocsLinkIntegrity`/`TestDocsIndexNavigation`/`TestDocsIndexCoversAllDocs`/`TestMkdocsSiteConfig` 等全部 PASS，输出 `docs verified: no broken local links; every docs/ page is reachable from docs/index.md; mkdocs nav is valid` | 通过 |
| 3.5 | 文档索引与 API 参考专项 | `go test . -run 'TestDocs|TestMkdocs' -count=1 -v` | 退出码 `0`，`ok medivhc/tracekit 4.616s`，所有 `TestDocs*`/`TestMkdocs*` 子用例 PASS | 通过 |
| 3.6 | Python 桥相关测试 | `PYTHONPATH=sdk/python python3 -m unittest sdk/python/tests/test_bridge_prune.py sdk/python/tests/test_bridge_aggregate.py -q` | 退出码 `0`，`Ran 20 tests in 5.492s` / `OK` | 通过 |
| 3.7 | Python 示例片段 | 在临时目录执行 `docs/api-reference/python.md` §17 的示例（写入 → sync → `aggregate_groups(event="http.*", ...)` → `prune(before_ns=0, ...)` dry-run） | 退出码 `0`，输出 `([('http.request', 90000000.0)], 2)`；`plan.to_dict()` 为 `events_before=5/events_after=5`、`sources_before=1/sources_after=1`、`events_deleted=0/sources_deleted=0`、`dry_run=True`，数据库未修改 | 通过 |

## 4. 索引与示例核查

- `docs/api-reference.md` 的追加章节索引指向 `core.md`、`go-sdk.md`、`python.md`、
  `cli.md` 的实际文件链接；`benchmarks.md` §52 指向 §1–§51 的主题分组与复现命令，
  不含新的性能数字或门槛。
- 各分页示例只使用现有公开 API/CLI 参数/测试名：
  - CLI 示例中的 `stats --by`、`bridge stats --by`、`bridge query --agg`、
    `bridge prune --drop-empty-sources --dry-run --json` 均来自 T-61–T-65 已登记参数。
  - Python 示例使用 `Tracer.emit`、`Store.sync_dir`/`aggregate_groups`/`prune`
    与 `Dur`（秒）既有签名。
  - core/go-sdk 示例使用 `BuildSegmentIndex`/`DefaultSegmentIndexPath`/
    `ExportFile`、`AggregateGroups` 与六格式导出常量既有签名。
- 验收记录可从 `docs/index.md` 到达，并已加入 `mkdocs.yml` 导航；`docs/benchmarks.md`
  §52 与 `docs/ROADMAP.md` §16 互相链接。

## 5. 结论与边界

- 本轮只做文档索引、示例与验收记录追加；未修改运行时、CLI、Go/Python SDK、
  测试逻辑、SQLite schema、NDJSON 线格式或 `baseline.json`。
- 历史基准数字保持原文；基准索引只做导航，不表示本轮重新测量了 §1–§51。
- 验收通过后只推送 `t66-par-docs` 分支，由协调者执行合入与 `main` 更新。
