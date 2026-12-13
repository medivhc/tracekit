# W-T 五项目接入验收复核（v0.4 起步）

> 复核时间：2026-12-13（T-18）
> tracekit 基线：`origin/main@5586791`（v0.3.2）
> 下游基线：各项目 `origin/main`，只读检查，不修改五个仓库
> 环境：Linux amd64；Go 1.23.1（certwarden 使用其声明的 toolchain）；
> platoon `.venv` Python 3.13.5
> 机器可读快照：[`testdata/wt-acceptance-v04.json`](../../testdata/wt-acceptance-v04.json)
> v0.4.0 发布前复核：见 §7（2026-12-13，T-22）
> v0.5.0 发布候选复核：见 §8（2026-12-14，T-41）
> 深化-11 只读回访：见 §9（2026-12-14，`git archive origin/main` 复跑）

本文是 v0.4 的**接入验收起点**：先确认五个项目当前接的是什么版本、哪些行为
已经被测试固定，再把升级到 v0.4.0 的真实成本按项目拆开。结论先行：

- **行为兼容 5/5**：用最新 v0.3.2 SDK 覆盖旧 pin 跑 tracing 专项测试，
  platoon / tun-cake / agent-runtime / fwdstack / certwarden 全部通过；
  从 v0.1/v0.2 到 v0.3.2 没有发现需要改业务代码的 API 破坏。
- **版本升级 0/5**：五个项目仍分别 pin 在 v0.1.0–v0.3.0，没有一个在 v0.3.2。
  v0.4 的主要工作是升级 pin、vendored 副本和验收证据，而不是改 tracekit 运行时。
- **遗留缺口集中在接入面**：fwdstack 生产入口仍未接线；agent-runtime 缺
  `process.stop`；platoon 的 lifecycle/HTTP 事件没有显式断言；certwarden 与
  fwdstack 的磁盘降级/KV 截断经验值得上游文档化。

## 1. 复核矩阵

| 项目 | 语言 | `origin/main` | 当前 pin | 接入入口 | 当前验收 | 最新兼容 |
| --- | --- | --- | --- | --- | --- | --- |
| platoon | Python | `497c289` | `0.2.0`（vendored） | `platoon.tracing.configure` / `api.configure_tracing` | 6 passed | 6 passed |
| tun-cake | Go | `3c7c39c` | `0.3.0`（vendored） | `cmd/tun-cake` → `initTrace` → `tracekit.Init` | 契约测试 ok | 行为/文档 ok；版本守卫需随升级更新 |
| agent-runtime | Go | `74b4226` | `v0.2.0` | `internal/tracing.Init/FromEnv` | `TestTracekitIntegrationKeyEvents` ok | 同左 |
| fwdstack | Go | `ee72d1f` | `v0.1.0` | 包级 `internal/trace` 注入 | 3 包 trace 测试 ok | 同左 |
| certwarden | Go | `03cbf43` | `v0.1.0` | `internal/tracing.InitFromEnv` + HTTP middleware | 8 包 trace 测试 ok | 同左 |

“当前验收”是各项目**自己的 pin**；“最新兼容”是把依赖临时指向
`/home/appen/repos/tracekit`（Go 用临时 `go.work`，Python 用 `PYTHONPATH`）
后的同一组测试，不改下游工作区。

## 2. 契约测试证据

### 2.1 当前 pin

```bash
# platoon
cd /home/appen/repos/platoon
PYTHONPATH=src .venv/bin/python -m pytest tests/e2e/test_tracing.py -q
# 6 passed

# tun-cake
cd /home/appen/repos/tun-cake
go test ./tests/contract -run 'Tracekit|TraceDocs|VendorGate' -count=1
# ok

# agent-runtime
cd /home/appen/repos/agent-runtime
go test ./internal/api -run 'Tracekit' -count=1
# ok

# fwdstack
cd /home/appen/repos/fwdstack
go test ./internal/icmp ./internal/udp ./internal/route -run 'Trace|Tracekit' -count=1
# ok

# certwarden
cd /home/appen/repos/certwarden
go test ./internal/tracing ./internal/alerts ./internal/api ./internal/acme \
  ./internal/renewal ./internal/drill ./internal/backup ./cmd/warden-server \
  -run 'Trace|Tracekit' -count=1
# ok
```

### 2.2 最新 v0.3.2 兼容

Python 项目把本地 SDK 放到 `PYTHONPATH`，Go 项目用只读临时 `go.work` 把
`medivhc/tracekit` 覆盖为当前仓库：

```bash
# platoon
PYTHONPATH=/home/appen/repos/tracekit/sdk/python \
  .venv/bin/python -m pytest tests/e2e/test_tracing.py -q
# 6 passed

# Go 项目（以 agent-runtime 为例；其余项目同理）
cat > /tmp/wt-go.work <<'EOF'
go 1.25.0
toolchain go1.25.5
use (
	/home/appen/repos/tracekit
	/home/appen/repos/agent-runtime
)
EOF
GOWORK=/tmp/wt-go.work go test ./internal/api -run 'Tracekit' -count=1
# ok
```

结果：

| 项目 | 最新 SDK 结果 | 说明 |
| --- | --- | --- |
| platoon | 6 passed | 官方 Python SDK 直接替换 vendored 0.2.0 可用 |
| tun-cake | 行为/文档契约 ok | `TestVendoredTracekitVersion` 在强制覆盖时会报 `0.3.2 != 0.3.0`，这是 pin 守卫按设计工作；升级时同步 `third_party/tracekit/VERSION`、`UPSTREAM` 与副本即可 |
| agent-runtime | ok | `TestTracekitIntegrationKeyEvents` 通过 |
| fwdstack | ok | `icmp` / `udp` / `route` trace 测试通过 |
| certwarden | ok | tracing、alerts、API、ACME、renewal、drill、backup 全部通过 |

可重复执行：`WT_ROOT=/home/appen/repos ./scripts/wt-acceptance.sh --latest`
（默认只跑存在的项目，缺失目录打印 SKIP）。

## 3. 接入方反馈

反馈来源是**下游仓库的代码、文档与测试现状**（只读），不是新增访谈；
每条都给出可核对的路径，便于 v0.4 升级时逐条关闭。

### 3.1 platoon（Python）

| 优先级 | 反馈 | 证据 |
| --- | --- | --- |
| P1 | vendored Python SDK 仍是 **v0.2.0**，与 v0.3.2 相差一个 minor；升级需要整目录替换并复跑 e2e | `src/platoon/_vendor/tracekit_embed/VENDORED.md` |
| P2 | 上游未发布 PyPI 包，离线 CI 只能 vendored；希望 v0.4 固化“固定 tag 安装 + vendored fallback”步骤和校验和 | 同上；`pyproject.toml` 仅依赖 `pyyaml` |
| P2 | e2e 已断言 stage/dispatch/deliver/acceptance，但未显式断言 `lifecycle.start/stop`；HTTP API 没有 `http.request.*` 事件 | `tests/e2e/test_tracing.py`、`src/platoon/httpapi.py` |

### 3.2 tun-cake（Go）

| 优先级 | 反馈 | 证据 |
| --- | --- | --- |
| P1 | vendored 副本为 **v0.3.0**；升级必须同时更新 `VERSION`、`UPSTREAM` 与逐字节副本，否则发布门禁失败 | `third_party/tracekit/VERSION`、`tests/contract/tracekit_vendored_version_test.go` |
| P2 | 现有 `VERSION`/`UPSTREAM`/CI drift job 解决了 issue #13，但 vendoring 步骤仍偏重；希望在 v0.4 升级指南里提供一页 checklist | `docs/ROADMAP.md` §1.6、`scripts/check-vendored-tracekit.sh` |
| P2 | 版本守卫依赖上游 tag 存在；发布 v0.4.0 后要保证 tag 可检出，否则回退到 `UPSTREAM` commit | `third_party/tracekit/README.tun-cake.md` |

### 3.3 agent-runtime（Go）

| 优先级 | 反馈 | 证据 |
| --- | --- | --- |
| P1 | pin 仍为 **v0.2.0**；升级需同步 `go.mod`、`go.sum` 与独立 clone 的发布门禁 | `go.mod`、`docs/tracing.md` |
| P1 | `process.start` 用 `context.Background()` 且没有 `process.stop`；进程级事件与请求 trace 不共享，生命周期不完整 | `cmd/agent-runtime/main.go` |
| P2 | 模块路径无域名，必须用版本化 `replace`；希望 v0.4 继续固定该写法并给出 checksum 说明 | `docs/tracing.md`、`scripts/release-gate.sh` |

### 3.4 fwdstack（Go）

| 优先级 | 反馈 | 证据 |
| --- | --- | --- |
| P0 | CLI/demo 仍未初始化 tracer，包级事件无法在生产落盘；这是接入验收的阻塞项 | `cmd/fwdstack`（无 `trace.New`）、`docs/PRODUCT-GAPS.md` |
| P1 | 接入方自建了存储探针、`CheckStorage`、`Degraded`、`StorageError` 与 `trace.degraded`；希望上游提供统一降级状态或文档化该模式 | `internal/trace`、`docs/TRACE.md` |
| P2 | pin 仍为 **v0.1.0**；升级到 v0.3.2/v0.4 可复用现有 trace 测试 | `go.mod` |

### 3.5 certwarden（Go）

| 优先级 | 反馈 | 证据 |
| --- | --- | --- |
| P1 | pin 仍为 **v0.1.0**；最新 SDK 下 tracing/alerts/ACME/renewal/drill/backup 测试全过，升级风险低 | `go.mod`、本轮兼容结果 |
| P2 | 单事件 KV 上限 256B、`trunc_kv` 与字段优先级已写入接入方文档；希望上游保持该语义并补正式契约说明 | `docs/alerting.md` §5 |
| P2 | 告警/演练事件已用 `jq` 查询；希望 v0.4 文档提供 `tracekit query` 等价示例，减少两套查询语法 | `docs/alerting.md` §5 |

## 4. 跨项目结论

| 主题 | 结论 | v0.4 动作 |
| --- | --- | --- |
| API 兼容 | v0.1/v0.2 的调用面在 v0.3.2 下全部可编译、行为测试通过 | 保持加法式 minor；不删符号 |
| 版本漂移 | 5/5 落后当前版本，是最大接入风险 | 每个项目一个升级 PR；统一验收表 |
| 分发方式 | Go 用版本化 `replace`，Python 无 PyPI 时 vendored | 固化 tag + checksum + vendoring checklist |
| 运维语义 | 磁盘降级、进程生命周期、KV 截断是重复出现的自建逻辑 | 评估可选 API；至少提供官方文档配方 |
| 事件契约 | tun-cake 有事件词汇契约，certwarden 有告警字段契约，其他项目靠测试 | 评估机器可读事件目录模板 |
| 生产接线 | fwdstack 仍缺 CLI/demo 接线，其余 4 个项目已接线 | 由接入方 P0 issue 关闭后再签收 |

## 5. v0.4 验收清单

升级 PR 合并前逐项打勾：

- [ ] `go.mod`/vendored 副本/Python vendored 版本指向 v0.4.0，`VERSION` 与
      `UPSTREAM` 一致。
- [ ] tracing 专项测试通过；Go 项目另跑 `go build ./...`、`go vet ./...`。
- [ ] 至少 3 类关键事件仍存在（生命周期、状态迁移、错误/拒绝）。
- [ ] 实际业务路径写出 NDJSON，并可用 `tracekit query --dir ...` 读回。
- [ ] 生产入口（CLI/daemon/server）已初始化 tracer，退出前 `Close`/`shutdown`。
- [ ] 事件名与字段预算符合 [W-T 指南 v2](../wt-adoption-kit-v2.md)；
      KV 截断/错误字段有文档说明。
- [ ] 接入方 README/运维文档更新版本号与查询示例。
- [ ] tracekit 侧 `./scripts/bench-gate.sh` 与 `go test ./...` 全绿。

## 6. 复现与更新

```bash
# 只读复核五个项目；--latest 会把 Go 依赖临时指向当前 tracekit 仓库
WT_ROOT=/home/appen/repos ./scripts/wt-acceptance.sh --latest

# 只跑各项目自己的 pin
WT_ROOT=/home/appen/repos ./scripts/wt-acceptance.sh --pinned
```

更新本页时：

1. 先跑上面的脚本，记录每个项目的 `HEAD`、pin 和测试结果；
2. 同步修改 `testdata/wt-acceptance-v04.json`（`TestWTAcceptanceSnapshot`
   会校验五个项目、字段、事件名和文档引用）；
3. 在 `docs/v04-roadmap.md` 的里程碑/风险表里更新关闭状态；
4. 若升级了 tracekit 版本，保留本页作为历史快照，另建新版本验收页。

## 7. v0.4.0 发布前复核（T-22）

2026-12-13 在 `t22-v04-finalize`（基于 `d1b8f77`）上把版本源切到 **0.4.0**
后，重新执行：

```bash
WT_ROOT=/home/appen/repos ./scripts/wt-acceptance.sh --latest
# wt-acceptance: tracekit 0.4.0 at d1b8f77
# PASS platoon / tun-cake / agent-runtime / fwdstack / certwarden
# pass=5 fail=0 skip=0
```

五个项目仍保持各自 pin，`--latest` 只用临时 `go.work`/`PYTHONPATH` 指向本仓库，
未修改下游工作区。复核同时修掉了脚本里写死的 `go.work` 版本：现在从各项目
`go.mod` 读取 `go`/`toolchain` 指令，certwarden 已升级到 `go 1.26.0`，只写
`1.25.0` 会直接报 “module requires go >= 1.26.0”。

快照 `tracekit.version` 随之更新为 `0.4.0`；五个项目的 `pin`、`HEAD` 与
`latest_compat_result` 未变，v0.4.0 的兼容结论仍是 **5/5 通过**。

## 8. v0.5.0 发布候选复核（T-41）

2026-12-14 在 `t41`（基于 `6a5612a`）上把版本源切到 **0.5.0** 后，重新执行：

```bash
WT_ROOT=/home/appen/repos ./scripts/wt-acceptance.sh --latest
# wt-acceptance: tracekit 0.5.0 at 6a5612a
# PASS platoon / tun-cake / agent-runtime / fwdstack / certwarden
# pass=5 fail=0 skip=0
```

五个项目继续使用各自 pin（platoon `0.2.0`、tun-cake `0.3.0`、
agent-runtime `v0.2.0`、fwdstack `v0.1.0`、certwarden `v0.1.0`），`--latest`
只通过临时 `go.work`/`PYTHONPATH` 指向本仓库，未修改下游工作区。v0.5.0 的
索引/导出/查询加法与 `v:1` 线格式没有改变既有接入契约，兼容结论仍是
**5/5 通过**。快照 `tracekit.version`/`commit` 同步为 `0.5.0`/`6a5612a`，
五个项目的 `HEAD`、`pin` 与 `latest_compat_result` 未变。

## 9. 深化-11 只读回访（当前 `origin/main`）

T-41 之后五仓 `main` 又各自前进；本轮改用 `git archive origin/main` 导出到
`/tmp/opencode/deepen11` 复跑，避免混入下游工作区的未提交改动。结论：

- platoon / tun-cake / agent-runtime / fwdstack 的 tracing 合同继续通过；
- certwarden 的 `internal/tracing`、`internal/alerts`、`internal/backup`
  通过，但同一 `origin/main` 上的 `internal/certutil` 合并事故导致
  `api`/`acme`/`renewal`/`drill`/`cmd` 构建失败（下游 P0，与 tracekit 无关）；
- 五个项目仍未升级到 v0.5.0；fwdstack CLI 仍未接线，agent-runtime 仍缺
  `process.stop`。

完整证据、依赖矩阵与“本轮关闭 / 仍在下游 / 本轮新发现”的分类见
[`deepen-11-sweep.md`](deepen-11-sweep.md)。
