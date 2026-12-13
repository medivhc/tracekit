# T-40 · v0.5 收口：SDK 缓存、W-T 巡检与文档站门槛

> 日期：2026-12-14
> 基线：`origin/main@c143334`（T-37/T-38 已合入）
> 目标版本：**v0.5.0**（兼容 minor；NDJSON 仍为 `v:1`，公开 API 只做加法）
> 相关页面：[路线图](ROADMAP.md)、
> [SDK 缓存与批量导出](sdk-cache-export.md)、
> [W-T 事件覆盖审计](wt-coverage-audit.md)、
> [性能基准](benchmarks.md)、[T-37 真实链路抽样](t37-wt-live.md)、
> [T-41 v0.5 发布候选](t41-v05-rc.md)

T-27 规划的 v0.5 功能面（段级索引 + 流式导出）在 T-30/T-32/T-33/T-37 已经
落地。T-40 是**收口迭代**：不新增读侧数据 API，而是把“缓存是否还在生效、巡检
基线是否可信、文档站是否会悄悄变慢”这三件运维与验收问题补齐，并核对 v0.5
退出标准还差什么。

## 1. 交付摘要

| 工作流 | 分支 | 交付 | 验收 |
| --- | --- | --- | --- |
| SDK 缓存收口 | `t40-sdk-cache` | `SegmentIndex.Check`（Go/Python）、`tracekit index --check`、Go `Runtime.CheckIndex`、Python `Reader.check_index`、`ScanStats.IndexSkipped`（Python `index_skipped`） | Go build/vet/test；Python 259 用例；Go↔Python 索引状态互认；`verify-docs.sh` |
| W-T 巡检加固 | `t40-wt-audit` | `validate_matrix()` schema 校验、`--validate-only`、`--json`、`--strict-main`、16 个离线单测、`scripts/test-wt-audit.sh`、CI `wt-audit` job | 单测与基线校验；`--strict-head` 5/5 PASS；`--strict-drift` 仍仅 agent-runtime 历史快照漂移 |
| 文档站性能门槛 | `t40-docsite-perf` | `scripts/docsite_budget.py`（耗时/页数/HTML 总量/最大单页）、Docs workflow 先跑 8 个离线单测、`docs/benchmarks.md` §27 入档 | 85 页 / 6.7 MiB HTML / 408 KB 最大页 / 1.95s，默认预算全绿 |
| 收口规划 | `t40-plan` | 本页、路线图状态与开放问题定稿、首页/导航 | `verify-docs.sh`、`verify-docsite.sh` |

四个分支都从 `origin/main@c143334` 切出，合并前各自 rebase 到最新
`origin/main`，并独立通过 `go build ./...`、`go vet ./...`、
`go test ./...`、Python 测试与文档门禁。

## 2. 三条工作流

### 2.1 SDK 缓存：从“能加速”到“能确认在加速”

段级索引与流式导出已经保证**结果正确性**：缓存缺失、过期或不完整时回退全量
扫描，查询结果与无索引逐字节一致。缺的是可观测性：

- **健康检查**：`SegmentIndex.Check` 返回 `fresh` / `stale` / `missing` /
  `untracked`，并给出 `size`/`mtime_ns` 的具体差异；只检查所选目录，允许一份
  缓存覆盖多个目录。
- **CLI 门禁**：`tracekit index --check [--index PATH] [--json]` 只读，
  需要重建时非 0 退出，可直接放进定时巡检或 CI。
- **双 SDK 对齐**：Go `Runtime.CheckIndex`、Python `Reader.check_index` 与
  核心 `Check` 语义一致；跨语言测试用 Go 写索引、Python 检查，追加事件后
  两边都报告 `stale=1`。
- **命中可量化**：`ScanStats` 新增 `IndexSkipped`，`Files + IndexSkipped`
  等于发现的分段数；Python `ScanStats` 同步 `index_skipped`。

设计边界：检查只读，不自动重建；`--check` 不改变 `tracekit index` 的构建
行为；`ScanStats` 新字段是加法，旧调用方无需修改。

### 2.2 W-T 巡检：把基线本身纳入门禁

`testdata/wt-coverage.json` 和 `testdata/event-catalog.json` 是审计的“源代码”。
此前矩阵写错类别、事件名或短哈希，脚本只会少查一些，不会失败。T-40 增加：

- `validate_matrix()`：A–E 类别、事件名正则与 48B 上限、7–40 位短哈希、
  `catalog.expected` 与目录条数一致、矩阵/目录项目集合一致、级别拼写。
- 两个巡检脚本在扫描前先校验 schema；`verify-wt-coverage.py` 增加
  `--validate-only` 与 `--json`，`verify-wt-regression.py` 增加 `--strict-main`
  并在 JSON 中输出 `problems`。
- 16 个离线单测（含临时 git 仓库验证生产文件事件采集），
  `scripts/test-wt-audit.sh` 与 CI `wt-audit` job 不依赖五个下游 checkout。

加固后本轮结果与 T-36/T-37 一致：`--strict-head` 5/5 PASS；
`--ref main --strict-drift` 仍只在 agent-runtime 因 3 个历史快照事件失败。
这是预期的命名漂移，不是新回归。

### 2.3 文档站：真实构建加回归护栏

Docs workflow 原本会真实执行 `mkdocs build --strict`，但页面变重或构建变慢
不会失败。T-40 把构建包进 `scripts/docsite_budget.py`：

| 指标 | 实测 | 默认预算 | 变量 |
| --- | ---: | ---: | --- |
| 构建耗时 | 1.95 s | 120 s | `DOCSITE_MAX_SECONDS` |
| 生成页数 | 85 | ≥80 | `DOCSITE_MIN_PAGES` |
| HTML 总量 | 6.7 MiB | 48 MiB | `DOCSITE_MAX_SITE_MB` |
| 最大单页 | 408 KB | 2 MiB | `DOCSITE_MAX_PAGE_MB` |

预算留在实测的 4–25 倍，目的是拦“误拷大图/复制整页/产物失控”，不是追求更小
的站点。8 个离线单测覆盖测量、四类超限、环境变量与错误退出；Docs job 在构建
前运行它们。

## 3. v0.5 退出标准核对

| 标准 | 状态 | 证据 |
| --- | --- | --- |
| 正确性：索引/无索引、Go/Python/CLI 导出、gzip 开/关一致 | ✅ 已有 | `index_export_test.go`、`python_index_export_test.go`、`sdk/python/tests/test_index_export.py`；T-40 追加索引状态互认 |
| 性能：warm 查询相对 cold ≥30% | ✅ 已有 | `docs/benchmarks.md` §22/§23/§26：窗口索引 7.15×–9.7× |
| 内存：导出不随结果集线性增长 | ✅ 已有 | 流式编码器 + 1 GiB 级导出测试 |
| 兼容性：`v:1` 不变，公开 API 只做加法 | ✅ T-40 复核 | 新增 `Check`/`IndexCheck`/`IndexSkipped`/CLI flags 均为加法 |
| 文档：新页面可达，`--strict` 与两个 docs 门禁全绿 | ✅ T-40 复核 | `docs/sdk-cache-export.md` §1.5、`wt-coverage-audit.md` §10、`benchmarks.md` §27 |
| 发布：版本源/CHANGELOG/README/发布说明到 `0.5.0`，六平台打包通过 | ✅ T-41 RC | `sdk/VERSION`/Go/Python/README/API 参考/CHANGELOG 已到 `0.5.0`；`scripts/verify-release.sh` 六平台通过，详见 [T-41 v0.5 发布候选](t41-v05-rc.md) |

结论：**v0.5 的功能、正确性、性能和文档门槛已经齐备；T-40 之后只剩发布动作。**
T-41 已把发布物定稿到 `0.5.0` 并完成 RC 打包，正式 tag 待五项目试用反馈。

## 4. 仍未做（建议下一迭代）

1. **rc 试用**：按路线图开放问题 5，先发 `v0.5.0-rc` 让五项目用真实流量跑
   一轮，确认索引命中率与导出内存，再推正式 `v0.5.0` tag。T-41 已完成
   `0.5.0` 版本源、发布说明与六平台打包候选。
2. **索引默认策略**：当前仍是显式 `--index` / `QueryFilter.Index`；是否
   “存在即用”需要先看 rc 期间的误用与陈旧缓存比例。T-40 的 `--check`
   正好提供这项数据。
3. **缓存位置**：默认仍在分段目录内；XDG/平台缓存目录只保留 `--out` 手工
   指定，未做自动发现。
4. **巡检刷新**：agent-runtime 的 3 个历史快照事件需要在矩阵里注明或随下游
   命名正式迁移；`--strict-drift` 暂不作为发布硬门禁。

## 5. 复现与验证

```bash
# 各分支通用
go build ./... && go vet ./... && go test -count=1 ./...
python3 -m unittest discover -s sdk/python/tests -t sdk/python
./scripts/verify-docs.sh

# SDK 缓存收口
go test -count=1 -run 'TestSegmentIndexCheck|TestScanStatsCountsIndexedFiles' .
go test -count=1 -run 'TestRuntimeCheckIndex' ./sdk/go/tracekitx
python3 -m unittest sdk/python/tests/test_index_check.py -v
go test -count=1 -run 'TestPythonIndexAndExportInterop' .

# W-T 巡检加固
./scripts/test-wt-audit.sh
python3 scripts/verify-wt-coverage.py --strict-head --json
python3 scripts/verify-wt-regression.py --ref main --strict-drift --json

# 文档站性能门槛
python3 -m pip install -r requirements-docs.txt
./scripts/verify-docsite.sh
python3 -m unittest discover -s scripts/tests -p 'test_docsite_budget.py' -t scripts/tests -v
```
