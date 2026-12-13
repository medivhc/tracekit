# T-35 · Go/Python SDK 发布前回归

> 分支：`t35-release-regression`（基于 `origin/main@169bea8`）
> 日期：2026-12-13　环境：Linux amd64；Go 1.23.1；Python 3.13.5
> tracekit 版本：`0.4.0`（`sdk/VERSION`）；事件 schema：`v:1`
> 目标：在两个 SDK 的共享读路径上复跑发布门槛，覆盖 `stats`、`tail`、
> `export` 的核心调用与异常路径，并把五项目 `wt-tracekit` 接入一致性复核
> 收口到 [W-T 事件覆盖审计](wt-coverage-audit.md) §7。
> 本轮不提升版本号、不改动 `main`、不推送五项目分支。

## 1. 回归范围

| 面 | 入口 | 覆盖 |
| --- | --- | --- |
| Go SDK / CLI | `cmd/tracekit/release_regression_test.go` | `stats --json` 计数；`tail --follow=false --event` 快照；`query --format jsonl/json-array/csv`；缺目录、坏格式、坏聚合、坏段错误 |
| Python SDK | `sdk/python/tests/test_release_regression.py` | 干净进程 import；Tracer 核心调用；Python `stats` 与 CLI `stats` 对齐；`tail` 快照；`Reader.export` 与 CLI 导出逐字节一致；覆盖保护/未知格式/坏段/关闭后 flush |
| 一键门禁 | [`scripts/verify-python-sdk.sh`](../scripts/verify-python-sdk.sh) | 构建 CLI、干净 import、Tracer 核心调用、CLI `stats`/`tail`、Python/CLI `export` 字节对齐、Python/CLI 异常路径、完整 unittest |
| 五项目接入 | `scripts/verify-wt-coverage.py --strict-head` | 五个 `wt-tracekit` 快照 ≥3 类、事件字面量、目录缺口、main 可达性 |

`export` 在本轮指 Go 核心 `Export`/`ExportFile` 与 Python
`Reader.export`/`export_file` 共用的三种格式：`jsonl`、`json-array`、`csv`。
CLI 侧由 `tracekit query --format ...` 使用同一编码器；本回归用逐字节比较
确认两端没有格式漂移。

## 2. 新增与加强的用例

### 2.1 Go CLI

`cmd/tracekit/release_regression_test.go` 新增两条发布门槛测试：

- `TestT35ReleaseStatsTailExport`
  - `stats --json`：4 个事件、1 个段、`warn=1`、`error=1`，按事件名计数；
  - `tail --follow=false --event 't35.*'`：只输出 3 条匹配事件且顺序稳定；
  - `query --format jsonl/json-array/csv`：过滤事件不泄漏，CSV 表头为
    `ts,ts_ns,level,event,...`。
- `TestT35ReleaseErrorPaths`
  - `stats`/`tail`/`query` 缺 `--dir` 或目录不存在时失败；
  - 未知导出格式、未知聚合模式、未知 `stats --by` 失败；
  - 坏 NDJSON 段失败并带文件名上下文。

这些用例复用现有 `runStats`/`runTailContext`/`runQuery` 帮助函数，不依赖
子进程，也不会写入仓库文件。

### 2.2 Python SDK

`sdk/python/tests/test_release_regression.py` 在原有 import/stats/tail/异常
用例之上新增：

- `ExportParityTest.test_python_export_and_cli_export_agree`
  - 用 Python `Tracer` 写 3 条 `release.*` 事件和 1 条其它事件；
  - `Reader.export` 输出 `jsonl` 与 `csv`；
  - 同一过滤条件下 CLI `query --format jsonl/csv` 的输出与 Python 文件
    **逐字节一致**；事件名顺序为 `release.one`、`release.two`、
    `release.three`。
- `ExportParityTest.test_export_error_paths_are_actionable`
  - 目标文件已存在且未传 `overwrite=True` 时抛 `FileExistsError`；
  - 显式覆盖可重写；
  - 未知格式抛 `QueryError`，错误文案包含 `unknown export format`，且不留下
    半成品文件。
- `CliErrorPathTest.test_cli_stats_tail_and_export_errors`
  - `stats`/`tail`/`query` 对缺失目录返回非零、stdout 为空、stderr 带
    `tracekit <cmd>:` 前缀；
  - 未知导出格式返回非零；
  - 坏段返回非零并指出 `bad.ndjson`。

### 2.3 一键脚本

`scripts/verify-python-sdk.sh` 在原有 stats/tail 冒烟之后增加：

1. Python `Reader.export_file` 生成 `jsonl` 与 `csv`，断言
   `matched == written == 3`、`skipped == 0`；
2. CLI `query --event 'release.*' --format jsonl/csv` 写出同目录文件，
   用 `cmp` 做逐字节比较；
3. Python 异常路径：非法配置、关闭后 `flush`、未知导出格式；
4. CLI 异常路径：`stats`/`tail` 缺失目录、`query` 未知格式；
5. 最后仍带 `TRACEKIT_BIN` 跑完整 Python unittest 套件。

## 3. 回归证据

### 3.1 Python SDK 一键门禁

```text
$ ./scripts/verify-python-sdk.sh
==> build CLI
tracekit 0.4.0

==> clean-process import
import ok: 0.4.0

==> core Tracer calls
{"emitted": 8, "written": 8, "segments": 1, "closed": true}

==> CLI stats/tail against Python segments
stats ok: 8 events, 1 segment(s)
tail ok: release.import, release.emit, release.tail

==> Python export + CLI parity
export ok: 3 jsonl, 3 csv
export parity ok: Python and CLI bytes match

==> exception paths
exception paths ok: invalid config, closed flush, bad export format
CLI error paths ok: stats/tail missing dir, unknown export format

==> Python unittest suite (TRACEKIT_BIN set)
Ran 253 tests

OK (skipped=1)
```

`skipped=1` 是套件里既有的、与 `TRACEKIT_BIN` 无关的条件跳过；Go/Python/CLI
契约用例在本轮实际执行。

### 3.2 Go CLI 发布回归

```text
$ go test ./cmd/tracekit -run 'TestT35Release' -count=1 -v
=== RUN   TestT35ReleaseStatsTailExport
=== RUN   TestT35ReleaseStatsTailExport/jsonl
=== RUN   TestT35ReleaseStatsTailExport/json-array
=== RUN   TestT35ReleaseStatsTailExport/csv
--- PASS: TestT35ReleaseStatsTailExport (0.00s)
=== RUN   TestT35ReleaseErrorPaths
--- PASS: TestT35ReleaseErrorPaths (0.00s)
PASS
ok  	medivhc/tracekit/cmd/tracekit	0.002s
```

### 3.3 全量 Go 校验

```bash
go build ./...
go vet ./...
go test -count=1 ./...
```

三条命令退出码均为 `0`；根包、`bridge`、`cmd/tracekit`、`internal/*`、
`sdk/go/tracekitx` 与全部示例包通过。文档链接、索引与 mkdocs 导航检查也在
根包内一并通过。发布面另跑了 race：

```bash
go test -race -count=1 ./cmd/tracekit .
# ok  medivhc/tracekit/cmd/tracekit  6.648s
# ok  medivhc/tracekit              6.438s
```

## 4. 五项目接入一致性复核

完整证据与逐项目调用点见 [W-T 事件覆盖审计](wt-coverage-audit.md) §7。本轮
`--strict-head` 复核结论：

| 项目 | `wt-tracekit` | 类别 | 快照目录 | `main` 目录 | 主要缺口 |
| --- | --- | --- | ---: | ---: | --- |
| platoon | `e5ca859` | A/B/E（3） | 7/7 | 7/7 | 缺 C/D；HTTP 无请求事件 |
| tun-cake | `9d36a3b` | A/C/E（3） | 5/7 | 7/7 | 分支缺 `flow.new`、`runtime.export` |
| agent-runtime | `cfcde1a` | A/B/C/D/E（5） | 5/6 | 6/6 | 本地分支未推送；`replace ../tracekit`；`api.request` 仅 audit Action |
| fwdstack | `de62409` | A/B/D/E（4） | 5/7 | 7/7 | CLI 未接线（P0）；分支缺 2 个事件 |
| certwarden | `7e1e28a` | A/B/D/E（4） | 4/7 | 7/7 | 分支缺 3 个事件；续期/CLI stub |

- **≥3 类：5/5 通过**；五个分支快照都没有类别不足问题。
- **目录缺口全部来自分支滞后**：`main` 已补齐 tun-cake、fwdstack、certwarden
  的分支缺口；platoon 分支与 main 均 7/7；agent-runtime 分支 5/6（`api.request`
  仅 audit Action），main 已补成真实 trace 事件并达到 6/6。
- **生产路径仍有独立风险**：fwdstack CLI 仍返回 `ErrNotImplemented`；
  certwarden 续期调度与业务子命令仍是 stub；platoon 仍只有 A/B/E 三类。
- `testdata/wt-coverage.json` 的 `main_head` 已刷新到本轮五仓 `main`，
  `catalog.missing` 保持不变。

## 5. 复现命令

```bash
# Go SDK / CLI
go build ./...
go vet ./...
go test -count=1 ./...
go test ./cmd/tracekit -run 'TestT35Release' -count=1 -v

# Python SDK（含 export 与异常路径）
./scripts/verify-python-sdk.sh

# 五项目接入一致性
python3 scripts/verify-wt-coverage.py --strict-head
go test -run TestWTCoverageMatrix -count=1 .

# 文档站
./scripts/verify-docs.sh
./scripts/verify-docsite.sh
```

## 6. 结论

- Go/Python SDK 的 `stats`、`tail`、`export` 正向路径与异常路径都有可复跑的
  发布门槛；Python 与 CLI 的 `jsonl`/`csv` 输出逐字节一致。
- 本轮没有发现需要阻塞 `0.4.x` 发布的 SDK 回归；唯一新增失败点是新增文档
  未创建时由 `TestDocsLinkIntegrity` 报出的死链，补齐本页后消失。
- 五项目分支快照仍满足 ≥3 类；需要跟进的是分支刷新与三个生产接线/stub
  缺口，不需要为“类别不足”新开补齐分支。
- 本分支只包含回归用例、脚本、矩阵与文档；`main` 与已发布 tag 未移动。
