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
