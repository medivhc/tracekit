# 深化-11 五项目接入回访与验收问题回收

> 回访时间：2026-12-14
> tracekit 基线：`origin/main@cda43dd`（T-43 合入后，v0.5.0 候选）
> 下游基线：各项目 `origin/main`（见 §1）
> 环境：Linux amd64；Go 1.23.1（certwarden 用 `GOTOOLCHAIN=auto` 取
> `go1.26.12`）；Python 3.13.5（platoon `.venv`）
> 方式：**只读**。用 `git archive origin/main` 导出到 `/tmp/opencode/deepen11`
> 后运行测试，不修改、不提交、不推送五仓；也没有依赖各仓工作区里未提交的
> 本地改动。

本轮目标是把 T-41 之后五仓又前进的一段 `main` 重新对齐，并把“接入包验收
问题”按 **本轮关闭 / 仍在下游 / 本轮新发现** 三类回收，避免把下游代码事故
误记成 tracekit 兼容问题。

## 1. 结论摘要

| 项目 | `origin/main` | 关键事件类别 | ≥3 类 | 目录命中 | tracing 合同 | 结论 |
| --- | --- | --- | --- | --- | --- | --- |
| platoon | `e59a77f` | A/B/E | ✅ | 7/7 | 6 passed | ✅ 达标 |
| tun-cake | `cd1cf6e` | A/C/E | ✅ | 7/7 | contract ok | ✅ 达标（依赖仍 vendored 0.3.0） |
| agent-runtime | `2ab999f` | A/B/C/D/E | ✅ | 6/6 | `internal/api` ok | ✅ 达标（缺 `process.stop`） |
| fwdstack | `9bdd43e` | A/B/D/E | ✅ | 7/7 | 3 包 ok | ⚠️ 包级达标，CLI 仍未接线（P0） |
| certwarden | `01381a9` | A/B/D/E | ✅ | 7/7 | tracing/alerts/backup ok；api/acme/renewal/drill/cmd 构建失败 | ⚠️ 下游 `main` 构建事故（P0） |

`python3 scripts/verify-wt-regression.py --ref origin/main` 对五项目全部
PASS；刷新 `testdata/wt-coverage.json` 的 `main_head` 后，
`--strict-main` 重新 5/5 通过。事件名漂移只有 agent-runtime 的 3 个已知
旧名（`process.stop`、`provider.first_delta`、`session.end`），与 T-41 相同。

## 2. 只读验收结果

五仓的 `origin/main` 导出后，用临时 `go.work`/`PYTHONPATH` 指向本仓库
`sdk/`，不改变下游文件：

| 项目 | 测试命令 | 结果 |
| --- | --- | --- |
| platoon | `pytest tests/e2e/test_tracing.py -q` | 6 passed |
| tun-cake | `go test ./tests/contract -run 'TestTraceVocabularyDocumented\|TestVendorPinGates'` | ok |
| agent-runtime | `go test ./internal/api -run 'TestTracekitIntegrationKeyEvents'` | ok |
| fwdstack | `go test ./internal/icmp ./internal/udp ./internal/route -run 'Trace\|Tracekit'` | 3 包 ok |
| certwarden | `go test ./internal/tracing ./internal/alerts ./internal/api ./internal/acme ./internal/renewal ./internal/drill ./internal/backup ./cmd/warden-server -run 'Trace\|Tracekit'` | tracing/alerts/backup ok；其余构建失败 |

certwarden 的失败与 tracekit 无关：`origin/main@01381a9` 的
`internal/certutil/certutil.go` 在一次合并后同时存在两份常量块和两个
`ValidateLeaf`：

```text
internal/certutil/certutil.go:49:2: maxDNSNameLength redeclared in this block
	internal/certutil/certutil.go:31:2: other declaration of maxDNSNameLength
internal/certutil/certutil.go:51:2: maxDNSLabelLength redeclared in this block
	internal/certutil/certutil.go:33:2: other declaration of maxDNSLabelLength
internal/certutil/certutil.go:119:18: undefined: MaxNames
internal/certutil/certutil.go:277:17: undefined: maxPEMInputSize
internal/certutil/certutil.go:303:19: undefined: maxChainCertificates
internal/certutil/certutil.go:512:6: ValidateLeaf redeclared in this block
	internal/certutil/certutil.go:435:6: other declaration of ValidateLeaf
```

因此本轮不把 certwarden 记为“v0.5.0 兼容失败”，而是记为下游 `main` 的
**P0 构建事故**；`internal/tracing`、`internal/alerts`、`internal/backup`
仍能构建并通过 tracing 测试。

## 3. 依赖形态与版本

| 项目 | 依赖形态 | 当前 pin | 证据 |
| --- | --- | --- | --- |
| platoon | vendored Python SDK | `0.2.0`（上游 `2c54526`） | `src/platoon/_vendor/tracekit_embed/VENDORED.md` |
| tun-cake | vendored Go module | `0.3.0`（`UPSTREAM ca49cef`） | `third_party/tracekit/VERSION`、`go.mod` 的 `replace ./third_party/tracekit` |
| agent-runtime | 版本化 replace | `v0.2.0` | `go.mod`：`replace medivhc/tracekit => github.com/medivhc/tracekit v0.2.0` |
| fwdstack | 版本化 replace | `v0.1.0` | `go.mod`：`replace medivhc/tracekit => github.com/medivhc/tracekit v0.1.0` |
| certwarden | 版本化 replace | `v0.1.0` | `go.mod` 同上；`go 1.26.0` / `toolchain go1.26.12` |

五个项目都还没有升到 v0.5.0；本轮验证的是“用本仓库 v0.5.0 候选覆盖旧 pin
时，tracing 行为是否仍兼容”。兼容结果见 §2，升级动作仍由各下游执行。

## 4. 问题回收

### 4.1 本轮关闭（tracekit 侧）

| 项 | 结果 | 证据 |
| --- | --- | --- |
| v0.5.0 候选对五仓 tracing 面的兼容 | 4/5 完整通过；certwarden tracing 包通过，其余被下游构建阻塞 | §2 |
| 五仓 `main` 的 A–E 类别覆盖 | 5/5 达到 ≥3 类 | §1、`wt-coverage-audit.md` §12 |
| 事件目录命中 | platoon/tun-cake/fwdstack/certwarden 7/7；agent-runtime 6/6 | 同上 |
| 矩阵 `main_head` 漂移 | 刷新后 `--strict-main` 5/5 | `testdata/wt-coverage.json`、`wt-coverage-audit.md` §12 |
| fwdstack UDP/ICMP/route tracing | 3 包继续通过 | §2 |

### 4.2 仍在下游（阻塞项/待办）

| 优先级 | 项目 | 问题 | 证据 |
| --- | --- | --- | --- |
| P0 | fwdstack | CLI/demo 仍未初始化 tracer，包级埋点无法在生产落盘 | `cmd/fwdstack` 非测试代码无 `trace.New`；`internal/config.TracePath` 存在但未被 CLI 消费 |
| P0 | certwarden | `origin/main` 的 `internal/certutil` 重复声明导致多个包无法构建 | §2 构建日志 |
| P1 | platoon | vendored Python SDK 仍是 0.2.0，升级需整目录替换并复跑 e2e | `VENDORED.md` |
| P1 | tun-cake | vendored 副本仍是 0.3.0；`VERSION`/`UPSTREAM`/副本必须同步 | `third_party/tracekit/VERSION` |
| P1 | agent-runtime | pin 仍是 v0.2.0；只有 `process.start`，缺 `process.stop`，进程事件不完整 | `go.mod`；`cmd/agent-runtime/main.go` |
| P1 | certwarden | pin 仍是 v0.1.0 | `go.mod` |
| P2 | platoon | `lifecycle.start/stop` 未显式断言；HTTP API 无 `http.request.*` | `tests/e2e/test_tracing.py`、`src/platoon/httpapi.py` |
| P2 | certwarden | 单事件 KV 上限/截断语义与 `tracekit query` 等价示例仍需上游固化 | `docs/alerting.md` |
| P2 | fwdstack | 自建降级状态（`CheckStorage`/`Degraded`）希望上游提供统一模式 | `internal/trace`、`docs/TRACE.md` |

> P2 三行是上一轮 [`sweep-2026-12.md`](sweep-2026-12.md) 的遗留项：本轮
> 只读复跑覆盖 tracing 合同与构建，没有重新逐条审计这些埋点细节，因此
> 按“仍在下游”原样保留，等下游升级到 v0.5.0 时一起复核。

### 4.3 本轮新发现

- **certwarden `main` 构建事故**：见 §2。建议由 certwarden 维护者先修复
  `internal/certutil/certutil.go`（去重常量块、补回 `MaxNames`/
  `maxPEMInputSize`/`maxChainCertificates`、合并两个 `ValidateLeaf`），
  再重跑全量测试；tracekit 侧不需要改代码。
- **工作区与 `origin/main` 的差异**：本轮发现 tun-cake、agent-runtime、
  certwarden 的本地工作区有未提交改动，fwdstack 的检出点也早于
  `origin/main`。因此 `wt-acceptance.sh` 直接在检出目录运行时，结果可能
  混入本地改动；本报告用 `git archive origin/main` 复跑，结论以上表为准。

## 5. 复现命令

```bash
# 1) 事件矩阵与 main 前沿（只读 git 对象）
python3 scripts/verify-wt-coverage.py --strict-head
python3 scripts/verify-wt-regression.py --ref origin/main --strict-main

# 2) 导出五仓 origin/main 到临时目录，不碰原工作区
BASE=/tmp/opencode/deepen11
for d in platoon tun-cake agent-runtime fwdstack certwarden; do
  mkdir -p "$BASE/$d"
  git -C /home/appen/repos/$d archive origin/main | tar -x -C "$BASE/$d"
done

# 3) Go 项目：临时 go.work 同时 use 本仓库与导出目录
#    （certwarden 需要 GOTOOLCHAIN=auto）
ROOT=/home/appen/repos/tracekit-deepen-11
for d in tun-cake agent-runtime fwdstack certwarden; do
  gover=$(awk '$1=="go"{print $2;exit}' "$BASE/$d/go.mod")
  toolchain=$(awk '$1=="toolchain"{print $2;exit}' "$BASE/$d/go.mod")
  {
    printf 'go %s\n' "$gover"
    [ -n "${toolchain:-}" ] && printf 'toolchain %s\n' "$toolchain"
    printf 'use (\n\t%s\n\t%s\n)\n' "$ROOT" "$BASE/$d"
  } > "$BASE/$d/go.work"
done
(cd "$BASE/tun-cake" && GOWORK="$BASE/tun-cake/go.work" \
  go test ./tests/contract -run 'TestTraceVocabularyDocumented|TestVendorPinGates' -count=1)
(cd "$BASE/agent-runtime" && GOWORK="$BASE/agent-runtime/go.work" \
  go test ./internal/api -run 'TestTracekitIntegrationKeyEvents' -count=1)
(cd "$BASE/fwdstack" && GOWORK="$BASE/fwdstack/go.work" \
  go test ./internal/icmp ./internal/udp ./internal/route -run 'Trace|Tracekit' -count=1)
(cd "$BASE/certwarden" && GOTOOLCHAIN=auto GOWORK="$BASE/certwarden/go.work" \
  go test ./internal/tracing ./internal/alerts ./internal/backup -run 'Trace|Tracekit' -count=1)

# 4) platoon：用本仓库 sdk/python 覆盖 vendored 副本
PYTHONPATH="$BASE/platoon/src:$ROOT/sdk/python" \
  /home/appen/repos/platoon/.venv/bin/python -m pytest \
  "$BASE/platoon/tests/e2e/test_tracing.py" -q
```

> 只读约束：以上命令只新增 `/tmp/opencode/deepen11` 下的导出目录与
> `go.work`，不会写入五仓的工作树、提交或远端。

## 6. 结论

- 五项目的事件覆盖与 tracing 面在 v0.5.0 候选下 **5/5 达标**；本轮没有
  新的 tracekit 兼容回归。
- 最大接入风险仍是**版本漂移**（五仓都未升到 v0.5.0）与 **fwdstack CLI
  未接线**；这两项只能由下游推进。
- certwarden 的构建失败是下游 `main` 的合并事故，已按 P0 记录并给出修复
  方向，不计入 tracekit 兼容结论。
- 矩阵 `main_head` 已刷新，`--strict-main` 恢复 5/5；agent-runtime 的 3 个
  旧事件名继续保持 warning，等待下游命名迁移完成后再收紧为硬门禁。

## 7. 后续（v0.5.0 收尾轮，2026-12-14）

tk-next-release 在 `origin/main@4bfcada` 上把五仓 `origin/main` 再刷新一轮：

- 五个项目仍分别停在 platoon `0.2.0`、tun-cake `0.3.0`、
  agent-runtime `v0.2.0`、fwdstack `v0.1.0`、certwarden `v0.1.0`；
  fwdstack CLI 仍未接线，agent-runtime 仍缺 `process.stop`。
- certwarden 的 `internal/certutil` 重复声明已在 `e66b418` 前修复，
  `internal/tracing`/`alerts`/`backup` 继续通过；但 `e66b418` 的
  `internal/api/admin.go` 又出现新的未定义变量合并事故（下游 P0，
  详见 [W-T 审计 §13](../wt-coverage-audit.md#13-v050-收尾复核tk-next-release)）。
- 事件覆盖与 tracing 合同结论不变：五仓 5/5 达标，tracekit 侧无需修复。

矩阵与逐项证据以 [`../wt-coverage-audit.md`](../wt-coverage-audit.md) §13 为准。

**P51 更新（2026-12-14）**：五仓 `main` 再前进到 platoon `6aeacbd`、
tun-cake `04b26a1`、agent-runtime `2fa59ce`、fwdstack `e51f607`、
certwarden `ca564da`，事件覆盖与 tracing 合同仍 5/5。详见
[`../wt-coverage-audit.md`](../wt-coverage-audit.md) §15。

**定稿轮更新（p48-v05-final）**：五仓 `main` 继续前进到 platoon `c906eb6`、
tun-cake `d09da8e`、agent-runtime `a1bf0f6`、fwdstack `90c8f61`、
certwarden `712f9c1`；certwarden 的 `internal/api` 合并事故已修复，五个
tracing 合同（含 `internal/api`）本轮全部通过，事件覆盖仍 5/5。详见
[`../wt-coverage-audit.md`](../wt-coverage-audit.md) §14。
