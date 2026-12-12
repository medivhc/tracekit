# WT-A · 五项目 tracekit 接入覆盖巡检

> 巡检基线：`tracekit@18bc50e`（`origin/main`，v0.2.0）· 分支 `wt-audit`
> 巡检时间：2026-12-12 19:27（16:05 首轮后按新 `main` 复验）
> 环境：Linux amd64，Go 1.22.5（`GOTOOLCHAIN=auto`，实际使用 go1.23.1 / go1.25.0），
> Python 3.13.5（platoon `.venv`）
> 方式：只读各项目 `main`，用 `git archive main` 导出到 `/tmp` 后运行全量测试；
> 本巡检不修改五项目代码。

历史轮次：[T-07 原审计](integration-audit-t07.md)（基线 `2c54526`）与
[整改回访](integration-audit-followup.md)（基线 `v0.2.0`）。

> 19:27 复验：tracekit `main` 从 `8a54ee6` 前进到 `18bc50e`（CLI/文档/示例为主），
> platoon `main` 从 `330e812` 前进到 `971ab21`（HTTP API、预算用量、测试基础设施）；
> 两者均未改动 tracing 事件名或接入类别。其余四个项目 `main` 未变，沿用首轮快照
> 证据并重新跑通全量测试。

## 1. 结论摘要

| 项目 | `main` | 关键事件类别 | ≥3 类 | 生产接线 | 全量测试 | 结论 |
| --- | --- | ---: | --- | --- | --- | --- |
| platoon | `971ab21` | 3 | ✅ | ✅ `api.launch` / CLI | 216 passed / 1 skipped | ✅ 达标 |
| tun-cake | `a24d65b` | 5 | ✅ | ✅ `cmd/tun-cake` | 全包通过 | ✅ 达标 |
| agent-runtime | `92a7a17` | 5 | ✅ | ✅ `cmd/agent-runtime` | 全包通过 | ✅ 达标 |
| fwdstack | `99af061` | 5（包级） | ✅（包级） | ❌ CLI 仍是 stub | 全包通过 | ⚠️ 部分达标 |
| certwarden | `440f762` | 7 | ✅ | ✅ server/agent 入口 | 全包通过 | ✅ 达标 |

- **覆盖判定 5/5 通过**：五个项目在代码路径上都至少覆盖 3 类关键事件；
  没有项目因为“类别不足”需要开补齐分支。
- **生产接线 4/5 通过**：platoon、tun-cake、agent-runtime、certwarden 都有真实
  进程入口初始化 tracer；fwdstack 的包级埋点齐全，但 `cmd/fwdstack` 仍返回
  `ErrNotImplemented`，启动后不会落盘。
- **测试全绿**：五个项目按固定 `main` 快照跑全量测试均通过（platoon
  `216 passed, 1 skipped`；四个 Go 项目 `go test ./...` 全部 ok）。
- **剩余风险集中在依赖形态**：tun-cake 仍 vendored 旧副本、agent-runtime 仍
  `replace ../tracekit`、fwdstack/certwarden 仍 pin `v0.1.0`、platoon 仍有
  vendored Python SDK 兜底。v0.2.0 已发布，但五个下游尚未统一消费版本化依赖。

## 2. 判定标准

“关键事件类别”沿用前两轮审计的业务语义分类，不要求事件名与模板逐字一致：

| 类别 | 判定 |
| --- | --- |
| A 生命周期/进程 | 启动、关闭、worker/listener 生命周期 |
| B 状态迁移/任务 | 会话、任务、连接、路由等状态变化 |
| C 队列/背压/限流 | enqueue/dequeue/drop、限流、listener full |
| D 外部调用/I/O | 模型、工具、ACME、HTTP、UDP/TCP/ICMP 等 |
| E 错误/拒绝 | error/panic/reject、失败降级路径 |

**≥3 类**指至少三类存在真实代码路径；**生产接线**单独评估，避免把“包内已埋点”
误判为“按文档启动即可落盘”。事件测试断言作为强证据，缺失时在缺口中标出。

## 3. 逐项目结果

### 3.1 platoon — ✅ 达标（3/5 类）

| 接入点 | 位置 | 内容 |
| --- | --- | --- |
| 初始化/关闭 | `src/platoon/tracing.py`、`api.py` | `configure` / `ensure_configured` / `shutdown`；`PLATOON_TRACE_*` 环境变量；`atexit` + `shutdown_tracing()` |
| 进程生命周期 | `tracing.py` | `lifecycle.start` / `lifecycle.stop`（service/version/pid） |
| pipeline 阶段 | `tracing.py`、`org.py`、`actions.py`、`agent.py` | `pipeline.stage.start/end`；stage=`submit` / `dispatch` / `acceptance` / `agent.turn`，带 `dur` |
| 任务状态 | `org.py`、`actions.py` | `task.dispatch`（人类/worker 派工）、`task.deliver`（success/failed + next_state） |
| 验收/拒绝 | `actions.py` | `acceptance.result`；打回时 `level=warn` 并带 `reason` |
| 测试 | `tests/e2e/test_tracing.py` | 跑完整任务闭环，断言 stage/dispatch/deliver/acceptance 与单一 trace id |

**类别**：A 生命周期、B 任务/阶段状态、E 拒绝路径，共 3 类。

**缺口**

- 只到最低 3 类，尚无模型/工具外部调用（D）与队列/背压（C）事件；按需再扩。
- `lifecycle.start/stop` 有真实代码，但 e2e 没有显式断言，回归时可能静默失效。
- 默认关闭，需要显式 `PLATOON_TRACE_DIR` / `PLATOON_TRACE=on`。
- 新增的 `src/platoon/httpapi.py` 入口本身没有 `http.request.*` 埋点；`submit`
  仍走 `org.submit`，因此任务/阶段事件会继承，但 HTTP 请求级延迟与错误不可见。
- `src/platoon/_vendor/tracekit_embed/` 是上游 SDK 的兜底副本；生产镜像应安装
  版本化 SDK，避免双实现漂移。

### 3.2 tun-cake — ✅ 达标（5/5 类）

| 接入点 | 位置 | 内容 |
| --- | --- | --- |
| 初始化/关闭 | `cmd/tun-cake/main.go` | `initTrace` → `tracekit.Init`；`StartSpan("tun-cake.session")`；关闭时 `session.stop` + `Close()` |
| 会话/错误 | `internal/trace/kit.go`、`cmd/tun-cake/main.go` | `session.start/stop/error`、`engine/control/metrics/runner.error` |
| 队列/背压 | `internal/trace/kit.go` | `queue.enqueue/dequeue/drop/mark/empty`；drop 为 warn 且带 `reason`/`sojourn` |
| 连接/流 | `internal/trace/kit.go` | `flow.new` / `flow.close`；proto/src/dst/packets/bytes/state |
| ACK/调度 | `internal/trace/kit.go` | `ack.filter`、`tin.select` |
| 测试 | `internal/trace/kit_test.go`、`internal/engine/wt_test.go` | 9 个事件名、共享 trace id；真实 Enqueue/Dequeue 写 NDJSON 并校验 |

**类别**：A 会话/生命周期、B 连接状态、C 队列、D 数据面 I/O、E 错误，共 5 类。

**缺口**

- `go.mod` 仍 `replace medivhc/tracekit => ./third_party/tracekit`，副本固定在上游
  `440a926`（T-01 + P1），早于 v0.2；当前只使用基础 API，但后续升级会漂移。
- 完整 CLI 依赖真实 TUN 设备，CI 主要覆盖引擎 + 虚拟时钟；已有 engine smoke
  写 NDJSON，但没有整机 TUN 冒烟。

### 3.3 agent-runtime — ✅ 达标（5/5 类）

| 接入点 | 位置 | 内容 |
| --- | --- | --- |
| 初始化/关闭 | `cmd/agent-runtime/main.go`、`internal/tracing` | `tracing.Init(tracing.FromEnv())`；`AGENT_TRACE*`；`defer tracing.Close()` |
| 进程/引擎 | `main.go`、`internal/engine` | `process.start`、`engine.start/recover/worker.start/worker.stop` |
| 会话/回合 | `internal/session/manager.go` | `session.create/status/cancel/recover`、`turn.enqueue/claim/finish` |
| 工具 | `internal/tools/invoke.go` | `tool.call/result/denied/error/cancelled` |
| 模型 provider | `internal/provider/openai` | `provider.request/response/retry/error`（普通与流式） |
| 背压 | `internal/engine/engine.go` | `engine.backpressure`、`engine.client_backpressure` |
| 测试 | `internal/{tracing,session,tools,provider/openai,engine}/*_test.go` | NDJSON、父子 span、trace id、各业务路径事件 |

**类别**：A 进程/引擎、B 会话/回合、C 背压、D 工具/provider、E 错误，共 5 类。

**缺口**

- `go.mod` 仍 `replace medivhc/tracekit => ../tracekit`，单独 clone 无法构建，
  依赖本地兄弟目录布局。
- 没有 `process.stop`；只有 `process.start`。
- `tracing.Event` 在 ctx 无 span 时每次新建一个临时 root span（`t.NewSpan(Span{})`），
  因此 `process.start` 之类无 span 事件会各自成为独立 trace，无法与同一进程后续
  事件关联；需要回退到进程根 span。
- `auth.*` / `audit.link` 未埋点；指南已按实际事件修订，但凭据/审计链路仍是盲区。

### 3.4 fwdstack — ⚠️ 部分达标（包级 5/5，生产未接线）

| 接入点 | 位置 | 内容 |
| --- | --- | --- |
| 封装/生命周期 | `internal/trace/tracekit.go` | `trace.New`、进程 root span、`trace.start/stop`、`Flush/Close` |
| UDP | `internal/udp/udp.go` | `udp.mux.open/close`、`udp.endpoint.bind/close`、`udp.deliver/write`、`udp.*.error` |
| ICMP | `internal/icmp/icmp.go` | `icmp.echo`、`icmp.error*`、`icmp.rate_limited`、`icmp.tx_error` |
| 路由 | `internal/route` | `route.add/remove/replace/lookup_miss/invalid` |
| TCP | `internal/tcpterm/native` | `tcp.listen/listener.close`、`tcp.conn.*`、`tcp.shutdown.*`、限流/listener full |
| 测试 | `internal/{trace,udp,icmp,route,tcpterm/native}/*_test.go` | 生命周期、注册/查找、I/O、错误与限流断言 |

**类别**：A 生命周期、B 状态迁移、C 准入/背压、D 外部 I/O、E 错误，共 5 类
（包级）。

**缺口（本项是本次巡检唯一的生产接线缺口）**

- `cmd/fwdstack/main.go` 只有 `run() { return errs.ErrNotImplemented }`：没有
  `trace.New`、没有根 span、没有读取 `internal/config.Config.Trace/TracePath`。
- `cmd/fwdstack-demo` 也是直接 `native.New(cfg)`，未注入 tracer；因此文档中的
  `FWDSTACK_TRACE_DIR=... ./fwdstack` 仍不可执行。
- UDP/ICMP/route/TCP 的业务测试都用 `Path: "-"` 内存 ring；只有
  `internal/trace/tracekit_test.go` 对合成事件验证落盘，**没有真实业务路径 →
  NDJSON** 的端到端断言。
- `go.mod` 仍是 `github.com/medivhc/tracekit v0.1.0`。

### 3.5 certwarden — ✅ 达标（7/7 类）

| 接入点 | 位置 | 内容 |
| --- | --- | --- |
| 初始化/关闭 | `internal/tracing`、`cmd/warden-server`、`cmd/warden-agent` | `InitFromEnv`、`CERTWARDEN_TRACE*`、`process.start/stop` |
| HTTP | `internal/api` | `tracing.Middleware` → `http.request.start/end/panic` + `X-Trace-ID` |
| 证书仓库 | `internal/certrepo/certrepo.go` | `cert.save.*`、`cert.gc.*`、`bundle.build.*` |
| ACME | `internal/acme/lego.go` | `acme.account.ensure.*`、`acme.issue.*`、`acme.obtain.*`、`acme.revoke.*` |
| 续期 | `internal/renewal/renewal.go` | `renewal.scheduled/tick`、`renewal.execute.start/done/error` |
| 备份/恢复 | `internal/backup`、`internal/recovery` | `backup.create/snapshot.*`、`recovery.extract/restore/verify.*` |
| 错误 | 各路径 | `*.error`、`http.request.panic`、失败降级 |
| 测试 | `internal/{tracing,api,acme,certrepo,backup}`、`cmd/warden-server` | `tracekit.Query` 断言 process/http/acme/cert.save/backup 事件与 trace id |

**类别**：A 进程、B HTTP/证书状态、C 续期调度、D ACME/备份恢复、E 错误，共 7 类。

**缺口**

- `go.mod` 仍是 `medivhc/tracekit v0.1.0`；项目要求 Go 1.25，需要
  `GOTOOLCHAIN=auto`。
- `renewal.*` 已真实埋点，但 `internal/renewal` 测试仍只断言调度/告警行为，
  **没有初始化 tracing 或断言事件名**；该类别目前靠代码核对。
- `cert.distribute` / `auth.verify` 等指南中的泛化事件名未实现；当前以
  `acme.*` / `renewal.*` 实际命名为准。

## 4. 跨项目缺口与优先级

| 优先级 | 项目 | 事项 | 验收 |
| --- | --- | --- | --- |
| P0 | fwdstack | `cmd/fwdstack` 读取 `Config.Trace/TracePath`，`trace.New` + 根 span，注入 route/udp/icmp/tcp，关闭时 `trace.stop` + `Close()` | 启动后生成 NDJSON，`tracekit stats` 可读 |
| P1 | fwdstack | 补至少 2 条真实业务路径 → NDJSON 的端到端测试（UDP/route 或 TCP/UDP） | 测试用临时目录 + `tracekit.Query` 读回 |
| P1 | 四个 Go 项目 | 统一改为 `require medivhc/tracekit v0.2.0` + 版本化 `replace`；删除 `third_party` / `../tracekit` | 单仓 clone 可构建，全量测试通过 |
| P1 | agent-runtime | 补 `process.stop`；无 span 事件回退进程根 span | `process.*` 与同进程事件共享 trace |
| P1 | platoon | e2e 显式断言 `lifecycle.start/stop`；生产镜像改用安装版 Python SDK | pytest 断言 ≥5 个事件名，无 vendored 兜底 |
| P1 | certwarden | 补 `renewal.execute.*` 的 tracing 断言 | 测试用 `tracekit.Query` 断言 renewal 事件 |
| P2 | 全部 | 部署模板统一 `<trace-root>/<project>/` | `tracekit tail --project` 开箱可用 |
| P2 | certwarden / 全部 | 按实际事件名维护指南；删除未实现的泛化承诺 | 文档命令可复制执行 |

## 5. 复现命令

```bash
# 固定提交并隔离工作区（不改各项目工作区）
for r in platoon tun-cake agent-runtime fwdstack certwarden; do
  mkdir -p /tmp/audit/$r
  git -C /home/appen/repos/$r archive main | tar -x -C /tmp/audit/$r
done

# platoon（使用项目自己的 3.12 venv）
cd /tmp/audit/platoon
PYTHONPATH=src /home/appen/repos/platoon/.venv/bin/python -m pytest -q

# tun-cake
cd /tmp/audit/tun-cake && GOTOOLCHAIN=auto go test ./... -count=1

# agent-runtime：先导出 tracekit main 到兄弟目录，满足 replace ../tracekit
mkdir -p /tmp/audit/tracekit
git -C /home/appen/repos/tracekit archive origin/main | tar -x -C /tmp/audit/tracekit
cd /tmp/audit/agent-runtime && GOTOOLCHAIN=auto go test ./... -count=1

# fwdstack / certwarden
cd /tmp/audit/fwdstack && GOTOOLCHAIN=auto go test ./... -count=1
cd /tmp/audit/certwarden && GOTOOLCHAIN=auto go test ./... -count=1

# 事件分布抽查（以 platoon 为例）
tracekit stats --dir /tmp/audit/platoon-out --by event --top 20
```

## 6. 巡检结论

- **覆盖目标达成**：五个项目均 ≥3 类关键事件；按“类别不足才补分支”的规则，
  本次无需在五项目开补齐分支。
- **唯一生产接线缺口**：fwdstack 的 CLI/daemon 入口仍未初始化 tracer，包级埋点
  无法按文档落盘；这是下一轮 P0。
- **系统性风险**：v0.2.0 已发布，但下游仍分别停留在 vendored 副本、本地路径
  replace 与 v0.1.0；版本漂移会让后续 API 升级持续产生分叉。
- **测试基线良好**：本轮五个项目全量测试均绿；补 fwdstack 端到端、platoon
  lifecycle、certwarden renewal 三处断言后，可把审计升级为“五项目全绿 + 全链路
  NDJSON 可验证”。
