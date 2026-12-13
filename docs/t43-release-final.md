# T-43 · v0.5.0 发布前终检（t42 双 SDK 回归复核）

> 日期：2026-12-14
> 基线：`origin/main@1eed64e`（`t42-sdk-iter` 已合入）
> 范围：`t43-release-iter`
> 版本：`0.5.0`；NDJSON 仍为 `v:1`
> 关联：[v0.5.0 发布说明](releases/v0.5.0.md)、
> [T-42 并行接入与双 SDK 回归](sdk-parallel.md)、
> [T-41 双 SDK sweep 与错误截断](t41-sdk-sweep.md)、
> [T-41 v0.5 发布候选](t41-v05-rc.md)、
> [Go SDK v0.5 契约](sdk-api-v0.5.md)

T-43 是 v0.5.0 的**发布前终检**：在 `t42` 合并后的主线上复跑双 SDK 的
import、`stats`/`tail`/`agg` 与异常路径回归，确认 T-41 定稿的发布物仍然
准确，再把 release notes 从“发布候选（RC）”收口到“发布前定稿”。

> 本次终检只做只读验证与文档定稿；**不推送 tag、不改 `main`**。

## 1. t42 双 SDK 回归复跑

### 1.1 覆盖率映射

T-42 的回归测试本身按 import → 核心并发 → 关闭竞态 → 异常路径分组；T-43
额外按本次派单的要求把 `stats`/`tail`/`agg` 三类读侧入口逐项核对到具体用例。

| 检查项 | Go（`./sdk/go/tracekitx`） | Python（`sdk/python/tests`） |
| --- | --- | --- |
| import | `TestT42ParallelImportAndInit` + `go doc` 公开面 | `ParallelImportTest.test_public_surface_imports` |
| 并发写入 | `TestT42ParallelWorkerPool`、`TestT42ParallelContextPropagation` | `ParallelCoreTest.test_thread_pool_shared_tracer` |
| `stats` | `TestT42ParallelImportAndInit`（`Emitted`/`Written`/`WriteErrors`）、`TestT42ParallelCloseRace`（`Rejected`） | `test_thread_pool_shared_tracer`、`test_stats_and_flush_during_writes`、`test_concurrent_close_and_rejected_emits` |
| `tail` | CLI 侧 `cmd/tracekit`：`TestTailInitialLines`、`TestTailFilters`、`TestTailFollowsRotation`、`TestTailJSONWithoutProject`、`TestTailShorthandNoFollow` | CLI 契约：`test_cli_contract.py` 的 tail 快照/跟随用例 |
| `agg` | `TestAggregateScalarModes`、`TestAggregateGroupsSortAndTop`、`TestAggregateValidation`、`TestAggregateMatchesPythonSDK`、`TestAggregateAndQueryWithSegmentIndexMatch` | `test_agg_hardening.py`、`test_py_contract.py`、`test_parallel_regression.py::test_parallel_reader_after_close` |
| 读取 | `TestRuntimeEmitSpanAndQuery`、`TestQueryRequireDirThroughSDK` | `ParallelCoreTest.test_parallel_reader_after_close`、`test_reader.py` |
| 异常路径 | `TestT42ExceptionPaths`（16 子用例）、`TestT42ErrorValuesAreBounded`（4 项） | `ParallelExceptionTest`（22 例） |
| 关闭竞态 | `TestT42ParallelCloseRace`（8 writer × 500 emit） | `test_concurrent_close_and_rejected_emits` |

### 1.2 复跑结果

```bash
export PATH=/usr/local/go/bin:/home/appen/go/bin:$PATH

go test -count=1     ./sdk/go/tracekitx                 # ok
go test -race -count=1 ./sdk/go/tracekitx               # ok
go test -count=1     ./cmd/tracekit -run 'TestTail'     # ok

PYTHONPATH=sdk/python python3 -m unittest \
  sdk/python/tests/test_parallel_regression.py \
  sdk/python/tests/test_py_contract.py \
  sdk/python/tests/test_agg_hardening.py \
  sdk/python/tests/test_reader.py \
  sdk/python/tests/test_errors.py \
  sdk/python/tests/test_emit_helpers.py                 # 103 tests OK (8 skipped)
```

- Go `TestT42ExceptionPaths` 全部 16 个子用例 PASS：负容量/段大小/flush、
  非法环境变量（level/capacity/segment/flush/zero）、`ParseID` 语法与越界、
  `Dir` 指向文件、`Aggregate`/`AggregateGroups` 参数、导出格式与关闭后
  `Flush`。
- Go `TestT42ErrorValuesAreBounded` 4 项 PASS：环境变量级别、`ParseID`、
  聚合模式、导出格式的错误消息都按 T-41 的 120 字节上限截断。
- Python `ParallelExceptionTest` 22 例覆盖同一组异常并额外校验
  `error_budget_matches_go`，与 Go 的错误值上限逐字节一致。
- `stats` 计数在两端的断言一致：接受 `emitted`、写盘 `written`、丢弃
  `dropped`、关闭后拒绝 `rejected`、写盘错误 `write_errors`；T-42 的关闭
  竞态用例确认“每条业务 emit 要么 accepted、要么 rejected，合计等于尝试数”。
- `tail` 是 CLI 侧能力（Go/Python SDK 无内建 tail），本轮在 `cmd/tracekit`
  的 5 个 tail 用例与 Python `test_cli_contract` 上复核，语义与 T-41 一致。
- `agg` 在 Go/Python 两端对同一 fixture 输出逐项一致（`TestAggregateMatchesPythonSDK`），
  含 `skipped` 计数与 `group_by`/`top` 排序。

结论：**t42 双 SDK 回归在 `1eed64e` 上全部通过，无新增回归。** 关闭竞态、
错误预算与跨端聚合一致性三项是 T-41 之后最需要盯住的点，本轮均已覆盖。

## 2. 发布前全量门禁

```bash
go build ./...
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...
go test . -run 'TestReleaseMetadata|TestV04ReleaseArtifacts|TestWTAcceptanceSnapshot|TestDocs' -count=1
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python -q
./scripts/verify-docs.sh
./scripts/verify-docsite.sh
./scripts/test-wt-audit.sh
./scripts/verify-release.sh
```

结果全部为绿；版本元数据（`sdk/VERSION`、Go/Python 版本源、
`docs/releases/v0.5.0.md`、`docs/sdk-api-v0.5.md`、README 与 API 参考）、
W-T 巡检种子与六平台打包脚本均与 `0.5.0` 保持一致。

> **环境说明**：本次机器是共享主机。压测进程占满 CPU 时，
> `TestEmitHotPathBudget`（200 ns/0 alloc 的 wall-clock 预算）会因抢占暂时
> 超过阈值；该用例单独在隔离核心复测为 `Emit 136–140 ns`、
> `EmitSpan 148–149 ns`，最终在负载回落后用原命令
> `go test -count=1 ./...` 完整通过。这是计时环境噪声，不是代码回归；
> CI 的空闲 runner 不受影响。

## 3. v0.5.0 release notes 定稿

T-43 对 [`docs/releases/v0.5.0.md`](releases/v0.5.0.md) 的调整：

1. **状态**：由“发布候选（RC）”改为“发布前定稿”。功能面与版本源已冻结，
   终检证据见本文；`v0.5.0` tag 由协调者在合并 `t43-release-iter` 后按
   `docs/releasing.md` 推送。
2. **T-42 条目**：新增“并行接入与双 SDK 回归”，说明一个 tracer 供 worker
   pool/线程池共享、关闭竞态与 ≥8 条异常路径，并链接
   [`docs/sdk-parallel.md`](sdk-parallel.md)。
3. **终检证据**：Highlights 之后补一段 T-43 终检摘要（import / stats / tail /
   agg / 异常路径 + 全量门禁），直接给发布决策留可追溯依据。
4. **Validation**：补 `TestWTAcceptanceSnapshot` 与 t42 回归命令，使 release
   note 自带的验证清单能一条条复现。

其余段落（Install、Upgrade impact、Packaging verification）未改：版本号仍是
`0.5.0`，资产命名 `tracekit_0.5.0_<os>_<arch>[.exe]` 不变。

## 4. 结论

- v0.5.0 的功能、正确性、性能、文档、W-T 巡检、双 SDK 回归与六平台打包
  门槛均已满足并通过终检。
- `t42` 合入后没有引入回归；`Rejected`/`Dropped` 计数与错误预算的跨端
  一致性继续成立。
- 发布物定稿，可直接进入 tag 动作。

## 5. 合并后复跑（tk-next-release）

> 日期：2026-12-14
> 基线：`origin/main@4bfcada`（`t43-release-iter`、`deepen-11`、`p47-bench`
> 均已合入）
> 分支：`tk-next-release`
> 范围：只读复跑与文档定稿；不改 `main`、不推 tag

T-43 的终检基线是 `1eed64e`。此后主线又合入了 `t43-release-iter`、
`deepen-11` 与 `p47-bench`，因此本节在 `4bfcada` 上把双 SDK 回归与五项目
W-T 审计再跑一遍，并把 release notes 从“发布前定稿”收口为“定稿”。

复跑同时发现并修复了两处**合并遗留**（只影响文档与验证脚本，不改运行时代码）：

1. `p47-bench` 重写了 `sdk/python/bench/bench_sampling.py` 的 JSON 契约
   （`disabled`/`filtered`/`enabled`），但 `scripts/verify-python-sdk.sh`
   的冒烟仍断言旧的 `sample-1/1`/`filtered-info` 字段，脚本会直接失败；
   已改为断言 `ok` 与新字段。
2. `p47-bench` 的 benchmarks §29 覆盖了深化-11 的同号章节，导致 CHANGELOG
   与 release notes 的 §29 引用悬空；已把 1/N 采样记录恢复为
   [`benchmarks §30`](benchmarks.md)（见 §5.4）。

### 5.1 双 SDK 回归复跑

按 §1.2 的同一组命令执行：

```bash
go test -count=1     ./sdk/go/tracekitx                 # ok
go test -race -count=1 ./sdk/go/tracekitx               # ok
go test -count=1     ./cmd/tracekit -run 'TestTail'     # ok

PYTHONPATH=sdk/python python3 -m unittest \
  sdk/python/tests/test_parallel_regression.py \
  sdk/python/tests/test_py_contract.py \
  sdk/python/tests/test_agg_hardening.py \
  sdk/python/tests/test_reader.py \
  sdk/python/tests/test_errors.py \
  sdk/python/tests/test_emit_helpers.py                 # 103 tests OK (8 skipped)
```

结果与 T-43 在 `1eed64e` 上的记录一致：`TestT42ExceptionPaths`（16 子用例）、
`TestT42ErrorValuesAreBounded`（4 项）、Python `ParallelExceptionTest`（22 例）
与关闭竞态、聚合跨端一致性全部通过；没有新增回归。

### 5.2 五项目 W-T 覆盖审计

`main_head` 已刷新到本轮五仓 `origin/main`，`--strict-head` 与
`--strict-main` 均 5/5 PASS：

| 项目 | `main` | 类别（A–E） | 目录命中 | tracing 合同 |
| --- | --- | --- | ---: | --- |
| platoon | `0ad1bf8` | A/B/E | 7/7 | 6 passed |
| tun-cake | `d3abb86` | A/C/E | 7/7 | contract ok |
| agent-runtime | `fe1c635` | A/B/C/D/E | 6/6 | `internal/api` ok |
| fwdstack | `ec3fb85` | A/B/D/E | 7/7 | 3 包 ok |
| certwarden | `e66b418` | A/B/D/E | 7/7 | tracing/alerts/backup ok；`internal/api` 构建失败 |

- certwarden 的 `internal/certutil` 重复声明已修复，但 `e66b418` 的
  `internal/api/admin.go` 又出现未定义变量（`accountID`/`provider`/
  `idempotencyKey`），属于下游 `main` 的合并事故，与 tracekit 无关。
- agent-runtime 的 3 个旧事件名继续保持 warning；五个项目仍分别停在
  platoon `0.2.0`、tun-cake `0.3.0`、agent-runtime `v0.2.0`、
  fwdstack `v0.1.0`、certwarden `v0.1.0`。
- 详细矩阵见 [`wt-coverage-audit.md` §13](wt-coverage-audit.md)，只读验收
  方法见 [`adoption/deepen-11-sweep.md`](adoption/deepen-11-sweep.md) §7。

### 5.3 发布前全量门禁

```bash
go build ./... && go vet ./...
go test -count=1 ./...                                  # pass
go test -race -count=1 ./...                            # pass
./scripts/verify-python-sdk.sh                          # 315 tests OK（含采样冒烟）
./scripts/verify-docs.sh                                # 链接/sitemap/mkdocs nav
./scripts/test-wt-audit.sh                              # 24 tests + matrix schema
python3 scripts/verify-wt-coverage.py --strict-head      # 5/5 PASS
python3 scripts/verify-wt-regression.py --ref origin/main --strict-main  # 5/5 PASS
./scripts/verify-release.sh                             # 6 targets OK
```

`verify-docsite.sh` 在本机因未安装 `mkdocs` 跳过站点构建，但 nav/页面数与
站点配置校验通过；CI 的文档任务会安装 `requirements-docs.txt` 后实际构建。

### 5.4 release notes 定稿与基准归档

[`docs/releases/v0.5.0.md`](releases/v0.5.0.md) 本轮改动：

1. 状态由“发布前定稿”改为“定稿”，基线更新到 `4bfcada`，tag 动作明确留给
   协调者，本文件作为 GitHub Release body。
2. 采样基准条目改指 [`benchmarks §30`](benchmarks.md)（1/N 采样）并保留
   P47 的 [`§29`](benchmarks.md)（on/off 对照），修正合并后的悬空引用。
3. Validation 清单补 `./scripts/verify-python-sdk.sh`，W-T 回归命令改为
   `--ref origin/main`，与本节证据一一对应。

`docs/benchmarks.md` §30 记录本轮 3 轮 × 5 样本的复跑：核心 1/1 中位
144.9 ns（最好 128.2 ns）、1/64 4.72 ns；SDK 1/1 132.4 ns、1/64 4.17 ns；
门 2.2 ns，disabled/过滤约 7.6–7.9 ns，全部 0 分配，与深化-11 轮次同档，
`bench/baseline.json` 不刷新。

### 5.5 结论

- T-43 终检结论在 `4bfcada` 上复跑仍然成立：双 SDK 回归、W-T 审计、
  文档门禁与六平台打包全部通过。
- 合并遗留的两处文档/脚本不一致已修复，release notes 与 benchmarks
  引用自洽，可以进入 tag 动作。
