# T-31 · 五项目 wt-tracekit 事件覆盖抽查

> 审计时间：2026-12-13（T-31 初查；T-35 发布前复核见 §7；T-36 回归见 §8；
> T-37 真实链路抽样见 §9）
> tracekit 基线：`origin/main@38e51b8`（T-30 与 T-31 bench 均已合入）；T-35
> 复核基线为 `origin/main@169bea8`；T-36 回归基线为 `origin/main@4032c95`；
> T-37 抽样基线为 `origin/main@7fc0fa3`
> 下游快照：各项目 `wt-tracekit` 分支 HEAD（见 §1）；已合入 main 的项目另列
> `main` 当前状态
> 环境：Linux amd64；Go 1.23.1，certwarden 通过 `GOTOOLCHAIN=auto` 使用
> go1.25.5；Python 3.13.5（platoon `.venv`）
> 方式：用 `git archive` 只读导出各项目分支到 `/tmp/t31-audit`，不修改五项目
> 代码；事件名通过源码字面量、调用点和 tracing 测试交叉核对
> 机器可读矩阵：[`testdata/wt-coverage.json`](../testdata/wt-coverage.json)；
> `TestWTCoverageMatrix` 与 `scripts/verify-wt-coverage.py` 强制 ≥3 类规则

本页回答 T-31 的两个问题：

1. 五个项目的 `wt-tracekit` 接入是否仍然覆盖 **≥3 类** W-T 关键事件；
2. 相对 v0.4 的 `testdata/event-catalog.json` 和当前 `main`，还有哪些缺口。

历史审计见 [WT-A 接入覆盖巡检](integration-audit.md)、
[集成审计跟进](integration-audit-followup.md) 和
[五项目接入回访（2026-12）](adoption/sweep-2026-12.md)。本页不重复它们的
全量测试过程，重点是 **`wt-tracekit` 分支快照** 与 **事件目录差异**。
事件命名词表与错误后缀的一致性复核见
[T-34 使用一致性抽查](wt-consistency-p34.md)；五项目重复运行的稳定性与
覆盖矩阵复跑见 [T-34 接入稳定性复跑](wt-stability-p34.md)。

## 1. 结论摘要

### 1.1 分支快照

| 项目 | `wt-tracekit` | 与 `main` 关系 | 类别（A–E） | 类别数 | ≥3 类 | 目录命中 | tracing 测试 | 结论 |
| --- | --- | --- | --- | ---: | --- | ---: | --- | --- |
| platoon | `e5ca859` | 是 main 祖先 | A/B/E | 3 | ✅ | 7/7 | 6 passed | ✅ 达标（仅 3 类） |
| tun-cake | `9d36a3b` | 是 main 祖先 | A/C/E | 3 | ✅ | 5/7 | 2 包 ok | ✅ 达标（分支滞后） |
| agent-runtime | `cfcde1a` | 不是 main 祖先 | A/B/C/D/E | 5 | ✅ | 5/6 | 5 包 ok（临时 workspace） | ✅ 达标（本地分支未推送） |
| fwdstack | `de62409` | 是 main 祖先 | A/B/D/E | 4 | ✅ | 5/7 | 4 包 ok | ⚠️ 包级达标，生产未接线 |
| certwarden | `7e1e28a` | 是 main 祖先 | A/B/D/E | 4 | ✅ | 4/7 | 6 包 ok | ⚠️ 分支滞后，CLI 多为 stub |

- **≥3 类判定 5/5 通过**：五个分支快照都至少覆盖三类关键事件，没有项目
  因为类别不足而需要开补齐分支。
- **目录命中不齐**：platoon 7/7；tun-cake 5/7；agent-runtime 本地 5/6
  （`origin/wt-tracekit` 4/6）；fwdstack 5/7；certwarden 4/7。
- **当前 main 已补齐大部分目录事件**：五个项目的 `main` 都能找到 v0.4
  目录中的事件（certwarden 的 `renewal.failed` 存在命名漂移，见 §4）。
  分支快照的差距主要说明“分支落后于 main”，不是 main 当前缺少埋点。

### 1.2 main 当前目录覆盖

| 项目 | `main` | 目录命中 | 说明 |
| --- | --- | ---: | --- |
| platoon | `7b586ec` | 7/7 | 仍只有 A/B/E 三类 |
| tun-cake | `082203b` | 7/7 | 已补 `flow.new`、`runtime.export` |
| agent-runtime | `7c10bb8` | 6/6 | 已补 `api.request` 的 trace 事件 |
| fwdstack | `bd450c0` | 7/7 | 已补 `trace.degraded`、`tcp.conn.recover` |
| certwarden | `e5b8971` | 7/7（1 个名称漂移） | `renewal.failed` 实际 trace 名为 `alert.renewal.failed` |

## 2. 判定口径

类别沿用前几轮审计的 A–E 业务语义分类，不要求事件名与模板逐字一致：

| 类别 | 判定 |
| --- | --- |
| A 生命周期/进程 | 启动、关闭、worker/listener 生命周期 |
| B 状态迁移/任务 | 会话、任务、连接、路由等状态变化 |
| C 队列/背压/限流 | enqueue/dequeue/drop、限流、listener full |
| D 外部调用/I/O | 模型、工具、ACME、HTTP、UDP/TCP/ICMP 等 |
| E 错误/拒绝 | error/panic/reject、失败降级路径 |

补充口径：

- **分支快照**以各仓本地 `wt-tracekit` HEAD 为准；`origin/wt-tracekit` 不一致时
  单独标注。
- **目录命中**以 `testdata/event-catalog.json` 的 35 个事件名为基线，但只统计
  真正通过 tracekit 发出的调用点。审计动作、配置键、文件名不算事件。
- **机器核对**：[`testdata/wt-coverage.json`](../testdata/wt-coverage.json) 记录
  每个项目的类别事件、分支 head 和目录缺口；
  `go test -run TestWTCoverageMatrix .` 校验每个项目 ≥3 类且缺口与目录一致；
  `scripts/verify-wt-coverage.py` 在本地五仓存在时逐项复核源码字面量。
- 本页只读五项目代码，不修改、不提 PR、不推送五项目分支。

## 3. 逐项目证据

### 3.1 platoon — ✅ A/B/E（3 类，目录 7/7）

**快照**：本地 `wt-tracekit@e5ca859`，没有 `origin/wt-tracekit`；该提交已是
`main@7b586ec` 的祖先。生产入口在 `api.launch` / `api.replay` 调
`ensure_configured`，CLI 在 `finally` 中 `shutdown`，另有 `atexit` 兜底。

| 类别 | 实际事件 | 代码证据 |
| --- | --- | --- |
| A 生命周期 | `lifecycle.start` / `lifecycle.stop` | `src/platoon/tracing.py:108-145` |
| B 状态迁移 | `pipeline.stage.start/end`、`task.dispatch`、`task.deliver` | `src/platoon/tracing.py:168-184`；`src/platoon/actions.py:103-104`、`138-160`；`src/platoon/org.py:446-448` |
| E 错误/拒绝 | `acceptance.result`（打回时 `level=warn`，带 `reason`） | `src/platoon/actions.py:167-201` |

**测试证据**：

```text
$ cd /tmp/t31-audit/platoon
$ PYTHONPATH=src /home/appen/repos/platoon/.venv/bin/python -m pytest \
    tests/e2e/test_tracing.py -q
6 passed
```

测试断言了 `pipeline.stage.start/end`（stage = submit/dispatch/acceptance/
agent.turn）、`task.dispatch`、`task.deliver`、`acceptance.result`，以及同一次
运行共享一个 trace id。

**缺口**：

- 只有 A/B/E 三类，没有 C 队列/背压和 D 外部调用；`httpapi.py` 没有
  `http.request.*`，HTTP 请求级延迟与 4xx/5xx 不可见。
- e2e 没有显式断言 `lifecycle.start/stop`，回归时可能静默失效。
- 生产仍以 vendored `src/platoon/_vendor/tracekit_embed`（0.2.0）兜底；
  本地 `wt-tracekit` 没有推到 origin，验收只能依赖 main 祖先关系。

### 3.2 tun-cake — ✅ A/C/E（3 类，目录 5/7）

**快照**：本地与 `origin/wt-tracekit` 均为 `9d36a3b`，是
`main@082203b` 的祖先。生产入口 `cmd/tun-cake/main.go` 的 `initTrace` 创建
`tun-cake.session` 根 span，退出时 `session.stop` 并 `Close()`。

| 类别 | 实际事件 | 代码证据 |
| --- | --- | --- |
| A 生命周期 | `session.start` / `session.stop` | `cmd/tun-cake/main.go:98-138` |
| C 队列/背压 | `queue.enqueue/dequeue/drop/mark/empty`、`tin.select` | `internal/trace/kit.go:13-18`、`49-95`；引擎观测点 `internal/engine/engine.go:197-308` |
| E 错误 | `engine.error`、`runner.error`、`session.error` | `cmd/tun-cake/main.go:109-135` |

**测试证据**：

```text
$ cd /tmp/t31-audit/tun-cake
$ go test ./internal/trace ./internal/engine \
    -run 'TestKitObserverEmitsCategories|TestTracekitEngineSmoke' -count=1
ok  github.com/medivhc/tun-cake/internal/trace
ok  github.com/medivhc/tun-cake/internal/engine
```

`internal/trace/kit_test.go:62-130` 覆盖全部 6 个 observer 事件，并断言 drop
为 `warn`、`reason=congested`、共享 trace id；`internal/engine/wt_test.go:25-110`
跑真实 enqueue/dequeue，断言 `queue.enqueue`、`queue.dequeue`、`queue.empty`
落盘。

**缺口**：

- 分支目录只命中 5/7：缺 `flow.new`、`runtime.export`。当前 main 已在
  `internal/trace/kit.go:22`、`:36` 和新版 `cmd/tun-cake/main.go` 中补齐。
- `third_party/tracekit` 仍是从 `440a926` 复制来的旧副本
  （`third_party/tracekit/README.tun-cake.md:4`），`go.mod` 用
  `replace medivhc/tracekit => ./third_party/tracekit`，与 v0.4 SDK 不同步。
- 分支事件集明显小于 main；如果验收只看 `wt-tracekit`，会把 main 已有的
  `flow.*`、`ack.*`、`runtime.export` 误判为缺失。

### 3.3 agent-runtime — ✅ A/B/C/D/E（5 类，目录本地 5/6 / origin 4/6）

**快照**：本地 `wt-tracekit@cfcde1a`；`origin/wt-tracekit@032d9ec` 比本地少
16 个提交。该分支不是 `main@7c10bb8` 的祖先，但 main 已有等价 tracing 接线。
生产入口 `cmd/agent-runtime/main.go:48-66` 对 `serve/run/replay/doctor`
初始化 tracer，写 `process.start/stop`。

| 类别 | 实际事件 | 代码证据 |
| --- | --- | --- |
| A 生命周期 | `process.start/stop`、`engine.start/recover`、`engine.worker.start/stop` | `cmd/agent-runtime/main.go:48-66`；`internal/engine/engine.go:120-177`、`365-375` |
| B 状态迁移 | `session.create/status/end`、`turn.enqueue/claim/finish`、`session.cancel`、`engine.turn.start` | `internal/session/manager.go:60-180`、`221-356`；`internal/engine/engine.go:410-419` |
| C 队列/背压 | `engine.backpressure`、`turn.enqueue`、`turn.claim` | `internal/engine/engine.go:354`；`internal/session/manager.go:221-279` |
| D 外部调用 | `tool.call/result/denied/error/cancelled`、`provider.request/response/error/retry/first_delta` | `internal/tools/invoke.go:85-115`；`internal/provider/openai/client.go:165-222`；`internal/provider/openai/stream.go:30-115` |
| E 错误/拒绝 | `session.create.failed`、`session.status.rejected`、`turn.*.failed`、`engine.recover.failed`、`engine.turn.finish_failed`、`tool.error`、`provider.error` | 上述 session/engine/tools/provider 文件 |

**测试证据**：

```text
$ cd /tmp/t31-audit/agent-runtime
$ go test ./internal/tracing ./internal/session ./internal/tools \
    ./internal/provider/openai ./internal/engine \
    -run 'Trace|Tracing|TestInvokeEmits|TestSessionLifecycle' -count=1
# 失败：medivhc/tracekit@v0.0.0: replacement directory ../tracekit does not exist

$ go work init . /home/appen/repos/tracekit
$ go work edit -replace medivhc/tracekit@v0.0.0=/home/appen/repos/tracekit
$ go test ./internal/tracing ./internal/session ./internal/tools \
    ./internal/provider/openai ./internal/engine \
    -run 'Trace|Tracing|TestInvokeEmits|TestSessionLifecycle' -count=1
ok  .../internal/tracing
ok  .../internal/session
ok  .../internal/tools
ok  .../internal/provider/openai
ok  .../internal/engine
```

`internal/session/trace_test.go:64-132` 断言 7 个 session/turn 事件；
`internal/tools/trace_test.go:63-126` 断言 `tool.call/result/denied`；
`internal/provider/openai/trace_test.go:75-171` 断言
`provider.request/response/first_delta`。

**缺口**：

- `origin/wt-tracekit` 落后本地 16 个提交，且本地分支没有推送；远端分支仍缺
  `api.request`（trace 事件）和 `engine.turn.start`，目录只有 4/6。
- 分支 `go.mod` 仍是 `replace medivhc/tracekit => ../tracekit`，干净 clone /
  CI 无法独立构建；main 已改成 `github.com/medivhc/tracekit v0.2.0`。
- `process.start/stop` 都用 `context.Background()`，两条进程事件各自新建 trace，
  不与业务请求共享 trace id。
- 本地分支里的 `api.request` 只出现在 audit `Action`，不是 tracekit 事件；
  目录核对时不能把它算作 trace 覆盖。

### 3.4 fwdstack — ⚠️ A/B/D/E（包级 4 类，目录 5/7）

**快照**：本地与 `origin/wt-tracekit` 均为 `de62409`，是
`main@bd450c0` 的祖先。埋点分布在 `internal/trace`、`internal/route`、
`internal/udp`、`internal/icmp`，由调用方把 `*trace.Tracer` 注入。

| 类别 | 实际事件 | 代码证据 |
| --- | --- | --- |
| A 生命周期 | `trace.start` / `trace.stop` | `internal/trace/tracekit.go:100`、`216` |
| B 状态迁移 | `route.add/remove/replace/lookup_miss`、`udp.endpoint.bind/close` | `internal/route/route.go:100-216`；`internal/udp/udp.go:130-131`、`367` |
| D 数据面 I/O | `udp.mux.open/deliver/write`、`icmp.echo/error` | `internal/udp/udp.go:82`、`235`、`336`；`internal/icmp/icmp.go:274-395` |
| E 错误 | `udp.deliver.error`、`udp.write.error`、`icmp.handle.error`、`icmp.tx_error`、`route.invalid`、`route.add.conflict` | `internal/udp/udp.go:154-327`；`internal/icmp/icmp.go:198-387`；`internal/route/route.go:114-210` |

**测试证据**：

```text
$ cd /tmp/t31-audit/fwdstack
$ go test ./internal/trace ./internal/udp ./internal/icmp ./internal/route \
    -run 'Trace|Tracekit' -count=1
ok  .../internal/trace
ok  .../internal/udp
ok  .../internal/icmp
ok  .../internal/route
```

**缺口**：

- **P0 生产未接线**：`cmd/fwdstack/main.go:18-19` 的 `run()` 直接返回
  `errs.ErrNotImplemented`；非测试代码没有调用 `trace.New`，`Config.TracePath`
  也没有被 CLI 消费。包级埋点无法在真实进程落盘。
- 分支目录 5/7：缺 `trace.degraded` 和 `tcp.conn.recover`。当前 main 已在
  `internal/trace/tracekit.go:145`、`:356` 和
  `internal/tcpterm/native/conn.go:484`、`:709` 补齐。
- 分支没有 C 类（队列/背压/限流），也没有 TCP 连接状态事件。
- 依赖仍 pin `medivhc/tracekit v0.1.0`（`go.mod:5`、`replace` 到同版本）。

### 3.5 certwarden — ⚠️ A/B/D/E（4 类，目录 4/7）

**快照**：本地与 `origin/wt-tracekit` 均为 `7e1e28a`，是
`main@e5b8971` 的祖先。`cmd/warden-server` / `cmd/warden-agent` 入口初始化
tracer 并写 `process.start/stop`；HTTP 中间件、ACME、证书仓库、备份各自埋点。

| 类别 | 实际事件 | 代码证据 |
| --- | --- | --- |
| A 生命周期 | `process.start/stop` | `cmd/warden-server/main.go:26-37`；`cmd/warden-agent/main.go:23-34` |
| B 状态迁移 | `cert.save.start/done`、`cert.gc.start/done`、`bundle.build.start/done` | `internal/certrepo/certrepo.go:73-379` |
| D 外部 I/O | `http.request.start/end`、`acme.*`、`backup.*` | `internal/tracing/tracing.go:236-270`；`internal/acme/lego.go:70-360`；`internal/backup/backup.go:45-150` |
| E 错误 | `cert.save.error`、`cert.gc.error`、`bundle.build.error`、`acme.*.error`、`backup.*.error`、`http.request.panic` | 上述 certrepo/acme/backup/tracing 文件 |

**测试证据**：

```text
$ cd /tmp/t31-audit/certwarden
$ GOTOOLCHAIN=auto go test ./internal/tracing ./internal/api \
    ./internal/certrepo ./internal/acme ./internal/backup ./cmd/warden-server \
    -run 'Trace|Tracing' -count=1
ok  .../internal/tracing
ok  .../internal/api
ok  .../internal/certrepo
ok  .../internal/acme
ok  .../internal/backup
ok  .../cmd/warden-server
```

测试断言了 `http.request.start/end` + `X-Trace-ID`、`cert.save.start/done`、
`acme.account.ensure.start/error`、`backup.create.start/done` 和
`process.start/stop`。

**缺口**：

- 分支目录 4/7：缺 `alert.certificate.expiring`、`renewal.failed`、
  `drill.result`。当前 main 已在 `internal/alerts/trace.go:17`、
  `internal/drill/drill.go:474` 和 `internal/renewal/trace_test.go` 覆盖。
- **续期调度仍是 stub**：`internal/renewal/renewal.go:28-50` 的
  `Run` / `Tick` / `Schedule` / `RequestFromAgent` / `ARIDecision` 全部返回
  `ErrNotImplemented`，没有 tracing。
- **CLI 业务入口多为 stub**：`cmd/warden-server/main.go:59-65` 的
  `runServe`、`cmd/warden-agent/main.go:60-66` 的 `runWithConfig` 都返回
  `ErrNotImplemented`；入口只发 `process.*`，HTTP/ACME 埋点要靠包级测试或
  嵌入调用才会跑。
- 依赖仍 pin `medivhc/tracekit v0.1.0`（`go.mod:13`、`replace` 到同版本）。

## 4. 缺口清单

以下缺口只记录，不在五项目仓改代码。

| 优先级 | 项目 | 缺口 | 证据 |
| --- | --- | --- | --- |
| P0 | fwdstack | CLI 未初始化 tracer，包级埋点无法在生产落盘 | `cmd/fwdstack/main.go:18-19`；非测试代码无 `trace.New`；`Config.TracePath` 未被消费 |
| P1 | agent-runtime | `origin/wt-tracekit` 落后本地 16 个提交，本地分支未推送 | `git rev-list --left-right --count wt-tracekit...origin/wt-tracekit` → `16 0` |
| P1 | agent-runtime | 分支仍是 `replace ../tracekit`，独立 clone 构建失败 | 分支 `go.mod` 最后一行；`go test` 报 `replacement directory ../tracekit does not exist` |
| P1 | agent-runtime | `process.start/stop` 各自新建 trace，进程事件不共享 trace id | `cmd/agent-runtime/main.go:48-66` 使用 `context.Background()` |
| P1 | tun-cake | 分支事件集落后 main，缺 `flow.new`、`runtime.export` | 分支 `internal/trace/kit.go` 只有 6 个 observer 常量；main 同文件 `:22`、`:36` 已补齐 |
| P1 | tun-cake | vendored 副本仍是 `440a926`，与 v0.4 SDK 不同步 | `third_party/tracekit/README.tun-cake.md:4`；`go.mod` 的 `replace ./third_party/tracekit` |
| P1 | certwarden | 分支缺 `alert.certificate.expiring`、`renewal.failed`、`drill.result` | 分支目录 4/7；main 已在 alerts/drill/renewal 中补齐 |
| P1 | certwarden | 续期调度和 CLI 业务入口仍是 `ErrNotImplemented` | `internal/renewal/renewal.go:28-50`；`cmd/warden-server/main.go:59-65`；`cmd/warden-agent/main.go:60-66` |
| P2 | platoon | 只有 A/B/E 三类，缺 C/D；HTTP API 无 `http.request.*` | `src/platoon/tracing.py`、`actions.py`、`org.py`；`httpapi.py` 无 tracing |
| P2 | platoon | `lifecycle.start/stop` 未被 e2e 显式断言 | `tests/e2e/test_tracing.py` 只断言 stage/task/acceptance |
| P2 | platoon | 本地 `wt-tracekit` 没有 `origin` 对应分支，生产仍靠 vendored 0.2.0 兜底 | `git branch -a` 只有本地分支；`_vendor/tracekit_embed/VENDORED.md` |
| P2 | fwdstack / certwarden | 依赖仍 pin `medivhc/tracekit v0.1.0` | 两仓 `go.mod` |
| P2 | tracekit 目录 | certwarden 的 `renewal.failed` 是 alert 类型，tracekit 实际事件名是 `alert.renewal.failed` | `internal/alerts/trace.go:20`；`event-catalog.json` 与实现命名漂移 |
| P2 | agent-runtime 目录核对 | 分支里的 `api.request` 是 audit `Action`，不是 trace 事件 | `internal/api/api.go:251`；分支没有 `tracing.Event(..., "api.request", ...)` |

### 4.1 跨项目结论

- **类别门槛已满足**：五个分支快照均 ≥3 类，当前 main 也已满足；本轮不需要
  为“类别不足”新开补齐分支。
- **分支卫生是主要风险**：tun-cake / fwdstack / certwarden 的 `wt-tracekit`
  比 main 旧；agent-runtime 的远端分支比本地旧 16 个提交。验收若只看
  `wt-tracekit`，会低估当前 main 的事件覆盖。
- **生产接线只有 fwdstack 是硬缺口**：其余四个项目都有真实入口初始化 tracer；
  certwarden 的入口虽已接线，但业务子命令仍大量 stub。
- **目录本身有一处命名漂移**：certwarden 的 `renewal.failed` 应改为
  `alert.renewal.failed`，或在目录中标注 alert 类型与 trace 事件的区别。

## 5. 复现方式

机器核对（矩阵可离线跑；本地五仓存在时再核对源码）：

```bash
# ≥3 类规则与目录缺口：无需下游仓库
go test -run TestWTCoverageMatrix .

# 逐项目读取 wt-tracekit 记录提交，核对事件字面量与目录缺口
./scripts/verify-wt-coverage.py
WT_ROOT=/path/to/repos ./scripts/verify-wt-coverage.py --strict-head
```

导出五个分支快照（只读）：

```bash
rm -rf /tmp/t31-audit && mkdir -p /tmp/t31-audit
for r in platoon tun-cake agent-runtime fwdstack certwarden; do
  mkdir -p "/tmp/t31-audit/$r"
  git -C "/home/appen/repos/$r" archive wt-tracekit | tar -x -C "/tmp/t31-audit/$r"
done
```

事件名与调用点：

```bash
# platoon
rg -n '"(lifecycle|pipeline|task|acceptance)\.' /tmp/t31-audit/platoon/src/platoon

# Go 项目：优先看 tracing.Emit / EmitSpan 的调用点，而不是只看字符串
rg -n 'tracing\.(Event|Emit|Start)|EmitSpan|EmitRoot' \
  /tmp/t31-audit/{tun-cake,agent-runtime,fwdstack,certwarden} \
  -g '*.go' -g '!*_test.go'
```

测试命令见各项目小节。注意：

- agent-runtime 分支直接 `go test` 会因 `replace ../tracekit` 失败；本次用临时
  `go.work` 指向 `/home/appen/repos/tracekit` 验证兼容性，没有改项目 `go.mod`。
- certwarden 的 `go.mod` 要求 go1.25，使用 `GOTOOLCHAIN=auto` 让 Go 自动选择
  go1.25.5。
- 目录核对时要把 audit `Action`、配置键、文件名排除；`api.request` 和
  `renewal.failed` 是本次发现的两个典型误判点。

## 6. T-33 复核：分支快照与 main 前沿

> 复核时间：2026-12-13（T-33 轮次）
> tracekit 基线：`main@d40a0f4`（T-32 合入后）
> 方法：先用 `python3 scripts/verify-wt-coverage.py --strict-head` 复核 §1
> 记录的 `wt-tracekit` 快照；再按同一事件正则读取五仓 `main`，对照
> `testdata/event-catalog.json`。全程只读，不修改五项目代码。

### 6.1 快照与 main 对照

`--strict-head` 通过，五个 `wt-tracekit` 分支 tip 与 §1 完全一致，说明本页
的快照结论仍然可复现。但五仓 `main` 在本轮已明显前进：

| 项目 | `wt-tracekit` | 快照目录 | `main` | main 目录 | 目录缺口 |
| --- | --- | ---: | --- | ---: | --- |
| platoon | `e5ca859` | 7/7 | `4911658` | 7/7 | 无 |
| tun-cake | `9d36a3b` | 5/7 | `5a0628d` | 7/7 | `flow.new`、`runtime.export` |
| agent-runtime | `cfcde1a` | 6/6* | `50442a4` | 6/6 | 分支的 `api.request` 仅 audit Action |
| fwdstack | `de62409` | 5/7 | `1ae427c` | 7/7 | `tcp.conn.recover`、`trace.degraded` |
| certwarden | `7e1e28a` | 4/7 | `20f65ef` | 7/7 | `alert.certificate.expiring`、`drill.result`、`renewal.failed` |

\* agent-runtime 的 `api.request` 在分支里只作为 audit `Action` 出现，按
trace 事件口径不应计入；`main` 已在 `internal/api/api.go:387` 用
`tracing.Event(..., "api.request", ...)` 发出真实事件，因此 main 是 6/6。

### 6.2 复核结论

- **目录缺口主要来自分支滞后，不是 main 缺实现。** 除 agent-runtime 外，
  其余四个项目的 main 都已补齐 §3 记录的目录缺口；tun-cake、fwdstack、
  certwarden 的 `wt-tracekit` 分支只缺 main 已有的事件，不需要新写埋点。
- **agent-runtime 是分支卫生问题。** 本地 `wt-tracekit` 比 `origin` 多 16 个
  提交且未推送，分支不是 main 祖先，`go.mod` 仍 `replace ../tracekit`；
  分支上的 `api.request` 只是 audit Action，真实 trace 事件随 main 才落地。
- **platoon 无目录缺口。** 分支和 main 都是 7/7；分支只是 main 的祖先，
  可随下一次合并自然刷新。
- **§4 的非目录缺口仍在**：fwdstack CLI 未初始化 tracer、certwarden 续期
  调度与业务子命令仍是 stub、platoon 缺 C/D 类事件等，本轮没有改变这些
  结论。

### 6.3 缺口修复清单

| 优先级 | 项目 | 动作 | 完成标准 |
| --- | --- | --- | --- |
| P1 | tun-cake | 把 `main` 合入 `wt-tracekit`（或确认无独有提交后重置到 main）并推送 | 分支目录 7/7；`flow.new`、`runtime.export` 由 `tracing` 调用点产生；项目 trace 测试通过 |
| P1 | fwdstack | 同上，合入 `main` 并推送 | 分支目录 7/7；补上 `tcp.conn.recover`、`trace.degraded`；CLI 接线另按 §4 的 P0 处理 |
| P1 | certwarden | 同上，合入 `main` 并推送 | 分支目录 7/7；补上 3 个 alert/drill/renewal 事件；续期 stub 另按 §4 处理 |
| P1 | agent-runtime | 把 `main` 合入 `wt-tracekit`，推送本地 16 个提交，并把 `go.mod` 的 `replace` 改为固定 tracekit 版本 | 分支出现真实 `tracing.Event(..., "api.request", ...)`；干净 clone 可构建；6/6 按 trace 口径计数 |
| P2 | platoon | 可选：合入 `main` 后刷新或删除过期远端分支 | 分支不再是仅祖先的旧快照；目录保持 7/7 |
| P2 | tracekit | 分支刷新后更新 `testdata/wt-coverage.json` 的 head/main_head/catalog，并重跑矩阵测试 | `TestWTCoverageMatrix` 与 `verify-wt-coverage.py` 均通过，`catalog.missing` 与实算一致 |

> 修复分支时不要只看字符串：agent-runtime 的 audit `Action`、certwarden 的
> `alert.renewal.failed` 与目录里的 `renewal.failed` 都属于命名/口径差异，
> 需要按 trace 事件调用点确认后再更新矩阵。

### 6.4 复核命令

```bash
cd /home/appen/repos/tracekit
python3 scripts/verify-wt-coverage.py --strict-head
go test -run TestWTCoverageMatrix -count=1 .
```

一次性查看五仓 `main` 前沿（不替代正式矩阵快照）：

```bash
cd /home/appen/repos/tracekit
python3 - <<'PY'
import importlib.util
import json
from pathlib import Path

spec = importlib.util.spec_from_file_location(
    "vw", "scripts/verify-wt-coverage.py")
vw = importlib.util.module_from_spec(spec)
spec.loader.exec_module(vw)
matrix = json.load(open("testdata/wt-coverage.json"))
catalog = json.load(open("testdata/event-catalog.json"))
want = {p["name"]: {e["name"] for e in p["events"]}
        for p in catalog["projects"]}
for project in matrix["projects"]:
    repo = Path("/home/appen/repos") / project["name"]
    events = vw.collect_events(
        repo, "main", project.get("source_paths", ["."]))
    missing = sorted(want[project["name"]] - events)
    print(project["name"],
          "%d/%d" % (len(want[project["name"]]) - len(missing),
                     len(want[project["name"]])),
          missing)
PY
```

该脚本按源码字面量统计，不应用矩阵的 `audit_only` 排除；正式快照仍以
`verify-wt-coverage.py` 和 `TestWTCoverageMatrix` 为准。

## 7. T-35 发布前复核：五项目接入一致性

> 复核时间：2026-12-13（T-35）
> tracekit 基线：`origin/main@169bea8`（T-33/T-34 均已合入）
> 下游快照：五个 `wt-tracekit` 分支 HEAD 与 T-31/T-33 一致（见 §7.1）
> 方法：`scripts/verify-wt-coverage.py --strict-head` 只读复核分支快照；
> 用同一事件正则读取五仓 `main`，对照 `testdata/event-catalog.json`；
> 未修改、未提交、未推送五项目代码
> 发布回归证据：[T-35 Go/Python SDK 发布前回归](t35-release-regression.md)

### 7.1 快照与 main 前沿

| 项目 | `wt-tracekit` | 快照目录 | `main` | main 目录 | 目录缺口 | 类别（A–E） |
| --- | --- | ---: | --- | ---: | --- | --- |
| platoon | `e5ca859` | 7/7 | `101775e` | 7/7 | 无 | A/B/E（3） |
| tun-cake | `9d36a3b` | 5/7 | `7368519` | 7/7 | `flow.new`、`runtime.export` | A/C/E（3） |
| agent-runtime | `cfcde1a` | 5/6* | `52aa5b3` | 6/6 | `api.request`（分支仅 audit Action） | A/B/C/D/E（5） |
| fwdstack | `de62409` | 5/7 | `6d856f8` | 7/7 | `tcp.conn.recover`、`trace.degraded` | A/B/D/E（4） |
| certwarden | `7e1e28a` | 4/7 | `a11a397` | 7/7 | `alert.certificate.expiring`、`drill.result`、`renewal.failed` | A/B/D/E（4） |

\* agent-runtime 的目录基线与其它项目不同，`testdata/event-catalog.json` 对
它只要求 6 个事件；分支里的 `api.request` 仍是 audit `Action`，不计入 trace
事件，因此分支是 5/6。`main` 已在 `internal/api/api.go` 用真实
`tracing.Event(..., "api.request", ...)` 发出该事件，所以 main 是 6/6。矩阵的
`catalog.missing`/`audit_only` 与脚本实算一致。

本轮 `--strict-head` 通过：五个 `wt-tracekit` tip 与矩阵记录完全一致，说明
T-31 的分支快照结论仍可复现。五仓 `main` 已继续前进，但目录覆盖都达到
基线（agent-runtime 按 6/6 计）。

### 7.2 发布前结论

- **≥3 类：5/5 通过。** platoon、tun-cake 恰好 3 类；agent-runtime 5 类；
  fwdstack、certwarden 各 4 类。
- **目录缺口全部来自分支滞后。** tun-cake、fwdstack、certwarden 的
  `wt-tracekit` 只缺 `main` 已实现的事件；agent-runtime 分支缺的
  `api.request` 也只以 audit `Action` 存在，`main` 已是真实 trace 事件；
  platoon 无目录缺口。
- **生产接线仍是 fwdstack 的硬缺口。** `cmd/fwdstack/main.go` 的 `run()` 仍
  直接返回 `errs.ErrNotImplemented`，包级埋点无法在真实进程落盘。
- **certwarden 的续期与业务子命令仍是 stub**，入口只能产生 `process.*`；
  这与分支目录缺口是两件事，不能因为 main 7/7 就认为生产路径已完整。
- **agent-runtime 是分支卫生问题**：本地分支比 `origin/wt-tracekit` 新且未
  推送，`go.mod` 仍 `replace ../tracekit`，干净 clone 无法独立构建。
- **platoon 只有 A/B/E 三类**，没有 C 队列/背压与 D 外部调用，HTTP 请求级
  `http.request.*` 仍缺失。

### 7.3 缺口清单（T-35 复核后）

| 优先级 | 项目 | 缺口 | T-35 状态 |
| --- | --- | --- | --- |
| P0 | fwdstack | CLI 未初始化 tracer，包级事件不会落盘 | 未变；`cmd/fwdstack/main.go` 仍返回 `ErrNotImplemented` |
| P1 | tun-cake | `wt-tracekit` 落后 main，缺 `flow.new`、`runtime.export` | 分支 head 未变；main 已 7/7 |
| P1 | fwdstack | `wt-tracekit` 落后 main，缺 `trace.degraded`、`tcp.conn.recover` | 分支 head 未变；main 已 7/7 |
| P1 | certwarden | `wt-tracekit` 落后 main，缺 alert/drill/renewal 三个事件 | 分支 head 未变；main 已 7/7 |
| P1 | certwarden | 续期调度与 CLI 业务入口仍为 `ErrNotImplemented` | 未变；入口只发 `process.*` |
| P1 | agent-runtime | 本地 `wt-tracekit` 未推送，`replace ../tracekit` 破坏干净 clone；分支 `api.request` 仍仅 audit Action（5/6） | 未变；main 已是真实 trace 事件（6/6） |
| P2 | platoon | 只有 A/B/E，缺 C/D；HTTP API 无 `http.request.*` | 未变 |
| P2 | platoon | `lifecycle.start/stop` 未被 e2e 显式断言 | 未变 |
| P2 | tracekit 目录 | certwarden 实际 trace 名为 `alert.renewal.failed`，目录写 `renewal.failed` | 未变；需要命名决策 |
| P2 | 依赖同步 | tun-cake vendored `440a926`；fwdstack/certwarden pin `v0.1.0`；platoon vendored 0.2.0 | 均未变 |

矩阵同步：`testdata/wt-coverage.json` 的 `main_head` 已刷新到本轮五仓
`main`，`catalog.missing` 保持与实算一致；`TestWTCoverageMatrix` 与
`verify-wt-coverage.py --strict-head` 均已在本分支通过。

### 7.4 复核命令

```bash
cd /home/appen/repos/tracekit-t35-release-regression
python3 scripts/verify-wt-coverage.py --strict-head
go test -run TestWTCoverageMatrix -count=1 .
```

五仓 `main` 前沿的临时对照命令见 §6.4；正式快照仍以矩阵和
`verify-wt-coverage.py` 为准。`main` 继续前进后，只需刷新矩阵的
`main_head`，分支快照的 `head`/`catalog.missing` 不应随手改动。

## 8. T-36 接入验收回归：当前 main 的 ≥3 类与关键事件

> 回归时间：2026-12-13（T-36）
> tracekit 基线：`origin/main@4032c95`（T-34/T-35 均已合入）
> 下游审计对象：五仓 `main` 分支（只读 `git show`），不是工作区 HEAD；
> certwarden 工作区当时在 `p47-contract-snapshot`，主分支仍按 `main` 审计
> 新增脚本：[`scripts/verify-wt-regression.py`](../scripts/verify-wt-regression.py)
> 完整报告：[T-36 W-T 回归与 SDK 稳定性](t36-wt-regression.md)

### 8.1 当前 main 前沿

| 项目 | `main` | 类别（A–E） | 类别数 | 目录命中 | 快照事件漂移 |
| --- | --- | --- | ---: | ---: | --- |
| platoon | `34ef417` | A/B/E | 3 | 7/7 | 无 |
| tun-cake | `09faafc` | A/C/E | 3 | 7/7 | 无 |
| agent-runtime | `c659f62` | A/B/C/D/E | 5 | 6/6 | `process.stop`、`session.end`、`provider.first_delta` |
| fwdstack | `48d1e5a` | A/B/D/E | 4 | 7/7 | 无 |
| certwarden | `ba4fb06` | A/B/D/E | 4 | 7/7 | 无 |

- **≥3 类：5/5 通过。** 与 T-35 §7 相比类别集合没有变化。
- **目录命中：全部达到基线。** tun-cake、fwdstack、certwarden 的 `main`
  仍为 7/7；agent-runtime 按 6/6 计；platoon 7/7。
- **agent-runtime 有 3 个快照事件不在当前 main。** 这 3 个事件属于
  `wt-tracekit` 快照的历史叫法，`main` 已改用 `process.start`、
  `session.*`、`provider.request/response` 等事件；类别覆盖和目录命中
  不受影响，默认只作为 drift 警告，`--strict-drift` 可把它升级为失败。
- **矩阵同步**：`testdata/wt-coverage.json` 的 `main_head` 已刷新到上表
  五仓 `main`；分支快照的 `head` 和 `catalog.missing` 未改。

### 8.2 回归命令

```bash
cd /home/appen/repos/tracekit-t36-wt-regression
python3 scripts/verify-wt-regression.py --ref main
python3 scripts/verify-wt-regression.py --ref main --strict-drift
python3 scripts/verify-wt-coverage.py --strict-head
go test -run TestWTCoverageMatrix -count=1 .
```

默认回归只要求 **≥3 类 + 目录事件齐全**；`--strict-drift` 用于需要
“快照事件一个都不能少”的发布门槛。

## 9. T-37 真实链路抽样：关键事件落盘复核

> 抽样时间：2026-12-14（T-37）
> tracekit 基线：`origin/main@7fc0fa3`（T-36 已合入）
> 方式：五项目只读；真实 CLI/daemon/mux 抽样，NDJSON 逐条解析
> 脚本：[`scripts/wt-live-smoke.sh`](../scripts/wt-live-smoke.sh)
> 完整报告：[T-37 五项目真实链路抽样与双 SDK 基准](t37-wt-live.md)

§8 校验的是源码字面量与 ≥3 类覆盖；本节进一步确认这些事件在真实运行
路径上确实落盘，并带 trace id。

| 项目 | 真实路径 | 事件数 | trace id | 关键事件 | 结果 |
| --- | --- | ---: | ---: | --- | --- |
| platoon | `pytest tests/e2e/test_tracing.py` | 47 | 5 | `pipeline.stage.start`、`task.dispatch`、`task.deliver`、`acceptance.result` | PASS |
| tun-cake | `tun-cake --run` + 临时 TUN | 5 | 1 | `session.start`、`session.stop` | PASS |
| agent-runtime | `agent-runtime serve` + `/v1/healthz` | 12 | 3 | `process.start`、`api.request` | PASS |
| fwdstack | UDP mux + 磁盘 tracer（overlay） | 11 | 1 | `udp.mux.open`、`udp.deliver`、`udp.write`、`udp.mux.close` | PASS |
| certwarden | `warden-server migrate` | 4 | 1 | `process.start`、`process.stop` | PASS |

- **5/5 通过**：每个项目至少命中 2 个目录关键事件，事件均带 trace id。
- **抽样 HEAD**：platoon `main@34ef417`、tun-cake `main@5cf0e9b`、
  agent-runtime `main@12527af`、fwdstack `main@1238151`、certwarden
  `main-dev@8dfe7c9`（高于 `main@ba4fb06`，脚本记录实际分支/HEAD）。
- **没有修改下游仓**：fwdstack 用 `go test -overlay` 注入一次性探针，
  其余项目只构建或运行现有入口。
- **环境依赖**：tun-cake daemon 样本需要 root/CAP_NET_ADMIN；agent-runtime
  空数据目录会额外产生恢复/只读事件；tun-cake 关闭时的 `runner.error`
  是 TUN 关闭噪声，不影响 session 生命周期事件。

## 10. T-40 巡检加固：schema 校验、离线单测与 JSON 输出

> 加固时间：2026-12-14（T-40）
> tracekit 基线：`origin/main@c143334`（T-37/T-38 已合入）
> 脚本：[`scripts/test-wt-audit.sh`](../scripts/test-wt-audit.sh)、
> [`scripts/wt_coverage_lib.py`](../scripts/wt_coverage_lib.py)

§8/§9 的巡检依赖两份 JSON 基线：`testdata/wt-coverage.json` 与
`testdata/event-catalog.json`。此前矩阵写错类别、事件名或 `head` 时，脚本
只会“少查一些”，不会直接失败。T-40 把基线本身也纳入门禁：

- `validate_matrix()` 校验矩阵/目录的公共 schema：A–E 类别、事件名正则与
  48B 上限、`head`/`main_head` 短哈希、`catalog.expected` 与实际目录条数、
  项目集合一致、级别拼写；纯内存实现，可离线运行。
- `verify-wt-coverage.py` 支持 `--validate-only`（只校验基线）与 `--json`
  （机器可读，含 `problems`、`missing_events`、`head_moved`）。
- `verify-wt-regression.py` 增加 `--strict-main`：发布门槛可要求 `main_head`
  与审计 revision 完全一致；JSON 结果也带 `problems`。
- `scripts/test-wt-audit.sh` 跑 16 个共享库单测 + 基线 schema 校验，CI 的
  `wt-audit` job 直接调用，不需要五个下游 checkout。

```bash
./scripts/test-wt-audit.sh
python3 scripts/verify-wt-coverage.py --validate-only
python3 scripts/verify-wt-coverage.py --strict-head --json
python3 scripts/verify-wt-regression.py --ref main --strict-main --json
```

加固后本轮结果：基线 schema 通过；`--strict-head` 仍为 5/5 PASS；
`--ref main --strict-drift` 仍只在 agent-runtime 因 3 个快照历史事件失败，
与 §8.1 的记录一致。

## 11. T-41 发布候选复核：五项目巡检复跑

> 复核时间：2026-12-14（T-41）
> tracekit 基线：`origin/main@6a5612a`（T-39/T-40 已合入）
> 下游：五仓只读；矩阵 `generated_at` 与 `main_head` 刷新到本轮
> 完整报告：[T-41 v0.5 发布候选与退出标准复核](t41-v05-rc.md)

### 11.1 分支快照

`verify-wt-coverage.py --strict-head` 仍为 5/5 PASS，五个 `wt-tracekit`
分支 tip 与矩阵记录一致：

| 项目 | `wt-tracekit` | 类别（A–E） | 类别数 | 目录命中 |
| --- | --- | --- | ---: | ---: |
| platoon | `e5ca859` | A/B/E | 3 | 7/7 |
| tun-cake | `9d36a3b` | A/C/E | 3 | 5/7 |
| agent-runtime | `cfcde1a` | A/B/C/D/E | 5 | 5/6 |
| fwdstack | `de62409` | A/B/D/E | 4 | 5/7 |
| certwarden | `7e1e28a` | A/B/D/E | 4 | 4/7 |

分支目录缺口与 §7.1 一致，属于快照滞后而非新回归。

### 11.2 当前 `main` 前沿

矩阵 `main_head` 已刷新到本轮五仓 `main`；`verify-wt-regression.py
--ref main --strict-main` 首次在五项目上全部 PASS：

| 项目 | `main` | 类别（A–E） | 类别数 | 目录命中 | 快照事件漂移 |
| --- | --- | --- | ---: | ---: | --- |
| platoon | `c22f7d9` | A/B/E | 3 | 7/7 | 无 |
| tun-cake | `6b02bff` | A/C/E | 3 | 7/7 | 无 |
| agent-runtime | `11f7c5c` | A/B/C/D/E | 5 | 6/6 | `process.stop`、`provider.first_delta`、`session.end` |
| fwdstack | `e3e4d79` | A/B/D/E | 4 | 7/7 | 无 |
| certwarden | `5095c61` | A/B/D/E | 4 | 7/7 | 无 |

agent-runtime 的 3 个快照旧名仍由 `--strict-drift` 升级为失败；默认回归
与 `--strict-main` 只记录 warning。下游正式完成命名迁移后再把
`--strict-drift` 纳入发布硬门禁。

### 11.3 矩阵变更

- `generated_at`：`2026-12-13` → `2026-12-14`。
- `main_head`：platoon `c22f7d9`、tun-cake `6b02bff`、
  agent-runtime `11f7c5c`、fwdstack `e3e4d79`、certwarden `5095c61`。
- 分支快照 `head`、`catalog.missing` 与 `reachable_from_main` 未改。

### 11.4 复核命令

```bash
python3 scripts/verify-wt-coverage.py --strict-head
python3 scripts/verify-wt-regression.py --ref main --strict-main
python3 scripts/verify-wt-regression.py --ref main --strict-drift --json
```

## 12. 深化-11 巡检：当前 `main` 刷新与验收问题回收

> 复核时间：2026-12-14（深化-11）
> tracekit 基线：`origin/main@cda43dd`（T-43 合入后）
> 下游：五仓只读；`main_head` 刷新到本轮 `origin/main`，事件口径与矩阵不变

### 12.1 当前 `main` 前沿

`verify-wt-regression.py --ref origin/main` 五项目全部 PASS，类别数与目录命中
与 T-41 一致；`--strict-main` 在刷新 `main_head` 后重新 5/5 通过：

| 项目 | `main` | 类别（A–E） | 类别数 | 目录命中 | 快照事件漂移 |
| --- | --- | --- | ---: | ---: | --- |
| platoon | `e59a77f` | A/B/E | 3 | 7/7 | 无 |
| tun-cake | `cd1cf6e` | A/C/E | 3 | 7/7 | 无 |
| agent-runtime | `2ab999f` | A/B/C/D/E | 5 | 6/6 | `process.stop`、`provider.first_delta`、`session.end` |
| fwdstack | `9bdd43e` | A/B/D/E | 4 | 7/7 | 无 |
| certwarden | `01381a9` | A/B/D/E | 4 | 7/7 | 无 |

agent-runtime 的 3 个漂移名与 §11.2 相同，属于已知命名迁移，不是本轮新增；
默认回归与 `--strict-main` 仍记录为 warning，`--strict-drift` 继续只作为
下游完成迁移后的候选硬门禁。

### 12.2 矩阵变更

- `generated_at`：保持 `2026-12-14`。
- `main_head`：platoon `c22f7d9` → `e59a77f`；tun-cake `6b02bff` →
  `cd1cf6e`；agent-runtime `11f7c5c` → `2ab999f`；fwdstack `e3e4d79` →
  `9bdd43e`；certwarden `5095c61` → `01381a9`。
- `head`、`origin_head`、`catalog.missing` 与 `reachable_from_main` 未改。

### 12.3 与验收问题的关系

事件覆盖与 tracing 测试在本轮仍是 5/5 达标；`main_head` 刷新只改变“current
main 前沿”的记录，不改变 `wt-tracekit` 分支快照。certwarden 当前
`origin/main` 的 `internal/certutil` 构建失败属于下游合并事故（详见
[深化-11 五项目回访](adoption/deepen-11-sweep.md)），不影响本轮事件矩阵的
类别与目录命中判定，也不能由 tracekit 侧修复。

### 12.4 复核命令

```bash
python3 scripts/verify-wt-coverage.py --strict-head
python3 scripts/verify-wt-regression.py --ref origin/main --strict-main
python3 scripts/verify-wt-regression.py --ref origin/main --json
```

## 13. v0.5.0 收尾复核（tk-next-release）

> 复核时间：2026-12-14（tk-next-release）
> tracekit 基线：`origin/main@4bfcada`（T-43 发布终检、深化-11、P47 已合入）
> 下游：五仓只读；`main_head` 刷新到本轮 `origin/main`，事件口径与矩阵不变

### 13.1 当前 `main` 前沿

`verify-wt-regression.py --ref origin/main` 五项目全部 PASS；刷新
`main_head` 后 `--strict-main` 恢复 5/5：

| 项目 | `main` | 类别（A–E） | 类别数 | 目录命中 | 快照事件漂移 |
| --- | --- | --- | ---: | ---: | --- |
| platoon | `0ad1bf8` | A/B/E | 3 | 7/7 | 无 |
| tun-cake | `d3abb86` | A/C/E | 3 | 7/7 | 无 |
| agent-runtime | `fe1c635` | A/B/C/D/E | 5 | 6/6 | `process.stop`、`provider.first_delta`、`session.end` |
| fwdstack | `ec3fb85` | A/B/D/E | 4 | 7/7 | 无 |
| certwarden | `e66b418` | A/B/D/E | 4 | 7/7 | 无 |

`--strict-head` 仍为 5/5 PASS，五个 `wt-tracekit` 分支 tip（`e5ca859`、
`9d36a3b`、`cfcde1a`、`de62409`、`7e1e28a`）未变；类别与目录命中与 §12
一致，说明本轮 `main` 前进没有改变事件覆盖，只是指针刷新。

### 13.2 矩阵变更

- `generated_at`：保持 `2026-12-14`。
- `main_head`：platoon `e59a77f` → `0ad1bf8`；tun-cake `cd1cf6e` →
  `d3abb86`；agent-runtime `2ab999f` → `fe1c635`；fwdstack `9bdd43e` →
  `ec3fb85`；certwarden `01381a9` → `e66b418`。
- `head`、`origin_head`、`catalog.missing` 与 `reachable_from_main` 未改。

### 13.3 验收面复跑

用 `git archive origin/main` 导出五仓后，以临时 `go.work`/`PYTHONPATH`
指向本仓库 `sdk/`，不修改下游工作区：

| 项目 | 检查 | 结果 |
| --- | --- | --- |
| platoon | `pytest tests/e2e/test_tracing.py -q` | 6 passed |
| tun-cake | `go test ./tests/contract -run 'TestTraceVocabularyDocumented\|TestVendorPinGates'` | ok |
| agent-runtime | `go test ./internal/api -run 'TestTracekitIntegrationKeyEvents'` | ok |
| fwdstack | `go test ./internal/icmp ./internal/udp ./internal/route -run 'Trace\|Tracekit'` | 3 包 ok |
| certwarden | `go test ./internal/tracing ./internal/alerts ./internal/backup -run 'Trace\|Tracekit'` | ok |
| certwarden | `go test ./internal/api -run 'Trace\|Tracekit'` | 构建失败（下游 `internal/api/admin.go`） |

certwarden 的 `internal/certutil` 重复声明已在 `e66b418` 前的合并中修复
（现在只剩一个 `ValidateLeaf`），但 `e66b418` 的 `internal/api/admin.go`
又出现新的合并事故：

```text
internal/api/admin.go:489:19: undefined: accountID
internal/api/admin.go:492:19: undefined: provider
internal/api/admin.go:494:19: undefined: idempotencyKey
```

这仍是下游 `main` 的构建问题，不是 tracekit 兼容回归；`internal/tracing`、
`internal/alerts`、`internal/backup` 三个包在本仓库 SDK 覆盖下继续通过。
**结论：v0.5.0 收尾轮五项目事件覆盖 5/5 达标，tracing 合同 4/5 完整通过、
certwarden 的 tracing 包通过。**

### 13.4 复核命令

```bash
python3 scripts/verify-wt-coverage.py --strict-head
python3 scripts/verify-wt-regression.py --ref origin/main --strict-main
python3 scripts/verify-wt-regression.py --ref origin/main --json
```

## 14. v0.5.0 定稿复核（p48-v05-final）

> 复核时间：2026-12-14（p48-v05-final）
> tracekit 基线：`origin/main@ba43397`（`t44-sdk-contract` 已合入）
> 下游：五仓只读；`main_head` 再次刷新，事件口径与矩阵类别不变

### 14.1 当前 `main` 前沿

`verify-wt-regression.py --ref origin/main` 五项目全部 PASS；刷新
`main_head` 后 `--strict-main` 恢复 5/5：

| 项目 | `main` | 类别（A–E） | 类别数 | 目录命中 | 快照事件漂移 |
| --- | --- | --- | ---: | ---: | --- |
| platoon | `c906eb6` | A/B/E | 3 | 7/7 | 无 |
| tun-cake | `d09da8e` | A/C/E | 3 | 7/7 | 无 |
| agent-runtime | `a1bf0f6` | A/B/C/D/E | 5 | 6/6 | `process.stop`、`provider.first_delta`、`session.end` |
| fwdstack | `90c8f61` | A/B/D/E | 4 | 7/7 | 无 |
| certwarden | `712f9c1` | A/B/D/E | 4 | 7/7 | 无 |

`--strict-head` 仍为 5/5 PASS，五个 `wt-tracekit` 分支 tip（`e5ca859`、
`9d36a3b`、`cfcde1a`、`de62409`、`7e1e28a`）未变；说明本轮下游 `main`
前进没有改变事件覆盖。

### 14.2 矩阵变更

- `generated_at`：保持 `2026-12-14`。
- `main_head`：platoon `0ad1bf8` → `c906eb6`；tun-cake `d3abb86` →
  `d09da8e`；agent-runtime `fe1c635` → `a1bf0f6`；fwdstack `ec3fb85` →
  `90c8f61`；certwarden `e66b418` → `712f9c1`。
- `head`、`origin_head`、`catalog.missing` 与 `reachable_from_main` 未改。

### 14.3 验收面复跑

用 `git archive origin/main` 导出五仓后，以临时 `go.work`/`PYTHONPATH`
指向本仓库 `sdk/`，不修改下游工作区：

| 项目 | 检查 | 结果 |
| --- | --- | --- |
| platoon | `pytest tests/e2e/test_tracing.py -q` | 6 passed |
| tun-cake | `go test ./tests/contract -run 'TestTraceVocabularyDocumented\|TestVendorPinGates'` | ok |
| agent-runtime | `go test ./internal/api -run 'TestTracekitIntegrationKeyEvents'` | ok |
| fwdstack | `go test ./internal/icmp ./internal/udp ./internal/route -run 'Trace\|Tracekit'` | 3 包 ok |
| certwarden | `go test ./internal/tracing ./internal/alerts ./internal/backup -run 'Trace\|Tracekit'` | ok |
| certwarden | `go test ./internal/api -run 'Trace\|Tracekit'` | ok |

certwarden 在 §13 记录的 `internal/api/admin.go` 未定义变量已在
`712f9c1` 修复，本轮 `internal/api` 重新通过；`internal/certutil` 也保持
单一 `ValidateLeaf`。**结论：五项目事件覆盖与 tracing 合同本轮均为 5/5
完整通过。**

依赖形态未变：platoon vendored Python SDK `0.2.0`、tun-cake vendored
`third_party/tracekit` `0.3.0`、agent-runtime `v0.2.0`、fwdstack/certwarden
`v0.1.0`；fwdstack CLI 仍未接数据面，agent-runtime 仍缺 `process.stop`
（3 个旧事件名继续是 warning，不影响类别判定）。

### 14.4 复核命令

```bash
python3 scripts/verify-wt-coverage.py --strict-head
python3 scripts/verify-wt-regression.py --ref origin/main --strict-main
python3 scripts/verify-wt-regression.py --ref origin/main --json
```

## 15. 发布 tag 门禁轮复核（p51-tag-gate）

> 复核时间：2026-12-14（p51-tag-gate）
> tracekit 基线：`origin/main@0098f79`（P50 发布产物核验已合入）
> 下游：五仓只读；`main_head` 刷新到本轮 `origin/main`

### 15.1 当前 `main` 前沿

| 项目 | `main` | 类别（A–E） | 类别数 | 目录命中 | 快照事件漂移 |
| --- | --- | --- | ---: | ---: | --- |
| platoon | `6aeacbd` | A/B/E | 3 | 7/7 | 无 |
| tun-cake | `04b26a1` | A/C/E | 3 | 7/7 | 无 |
| agent-runtime | `2fa59ce` | A/B/C/D/E | 5 | 6/6 | `process.stop`、`provider.first_delta`、`session.end` |
| fwdstack | `e51f607` | A/B/D/E | 4 | 7/7 | 无 |
| certwarden | `ca564da` | A/B/D/E | 4 | 7/7 | 无 |

`verify-wt-regression.py --ref origin/main --strict-main` 5/5 PASS；
`--strict-head` 仍为 5/5（五个 `wt-tracekit` tip 未变）。

### 15.2 验收面复跑

用 `git archive origin/main` 导出五仓，以临时 `go.work`/`PYTHONPATH`
指向本仓库 `sdk/`：

| 项目 | 检查 | 结果 |
| --- | --- | --- |
| platoon | `pytest tests/e2e/test_tracing.py -q` | 6 passed |
| tun-cake | `go test ./tests/contract -run 'TestTraceVocabularyDocumented\|TestVendorPinGates'` | ok |
| agent-runtime | `go test ./internal/api -run 'TestTracekitIntegrationKeyEvents'` | ok |
| fwdstack | `go test ./internal/icmp ./internal/udp ./internal/route -run 'Trace\|Tracekit'` | 3 包 ok |
| certwarden | `go test ./internal/tracing ./internal/alerts ./internal/backup -run 'Trace\|Tracekit'` | ok |
| certwarden | `go test ./internal/api -run 'Trace\|Tracekit'` | ok |

事件覆盖与 tracing 合同仍为 5/5；依赖 pin 与上一轮一致（platoon `0.2.0`、
tun-cake `0.3.0`、agent-runtime `v0.2.0`、fwdstack/certwarden `v0.1.0`）。

### 15.3 矩阵变更

- `generated_at`：保持 `2026-12-14`。
- `main_head`：platoon `c906eb6` → `6aeacbd`；tun-cake `d09da8e` →
  `04b26a1`；agent-runtime `a1bf0f6` → `2fa59ce`；fwdstack `90c8f61` →
  `e51f607`；certwarden `712f9c1` → `ca564da`。
- `head`、`origin_head`、`catalog.missing` 与 `reachable_from_main` 未改。

## 16. T-46 下游 `origin/main` 矩阵刷新

> 复核时间：2026-12-19（T-46，分支 `t46-wt-coverage-refresh`）
> tracekit 基线：`origin/main@ae319c7`（T-45 采纳回访已合入）
> 下游：五个项目当前 `origin/main` 快照（只读，不修改、不 checkout）
> 机器可读矩阵：[`testdata/wt-coverage.json`](../testdata/wt-coverage.json)

### 16.1 结论

T-45 发现矩阵里的 `wt-tracekit` 分支快照已落后于各仓当前 `origin/main`：
agent-runtime 的 `session.end`/`provider.first_delta` 已在主线重构消失，
tun-cake 与 fwdstack 的目录缺口也已在主线补齐。T-46 把矩阵基线统一切换为
当前 `origin/main`：每个项目的 `branch` 为 `origin/main`，`head`、
`origin_head`、`main_head` 均为同一个主线提交，`reachable_from_main=true`。
`TestWTCoverageMatrix` 现在固定校验这四个矩阵不变量，避免旧分支快照再次
混入当前覆盖结论。

| 项目 | `origin/main` | 类别（A–E） | 类别数 | 目录命中 | 本轮变化 |
| --- | --- | --- | ---: | ---: | --- |
| platoon | `b8d38b6` | A/B/E | 3 | 7/7 | 快照切换到主线；仍为 A/B/E，依赖仍 vendored `0.2.0` |
| tun-cake | `e144388` | A/B/C/D/E | 5 | 7/7 | 新增 B `flow.new`/`flow.close`、D `runtime.export`；目录缺口关闭 |
| agent-runtime | `14d5dfd` | A/B/C/D/E | 5 | 6/6 | `session.end`→`session.complete`、`provider.first_delta`→`provider.chat_stream`；`api.request` 已是真实 trace 事件；依赖已为 `v0.5.0` |
| fwdstack | `a22e600` | A/B/C/D/E | 5 | 7/7 | 新增 A `dataplane.*`/`iface.*`、B `tcp.conn.recover`、C 限流/队列满事件、E `trace.degraded`；目录缺口关闭 |
| certwarden | `5048c2d` | A/B/D/E | 4 | 6/7 | 新增 B `drill.result`、E `alert.certificate.expiring`；`renewal.failed` 仍为 alert 类型命名缺口（字面量 7/7） |

全部五个项目仍满足 ≥3 类；当前主线目录命中为 5/5（其中 certwarden 的
`renewal.failed` 按 `audit_only` 记 6/7：该字面量是
`internal/alerts/alerts.go` 中的 alert payload 类型，真实 trace 事件名是
`alert.renewal.failed`，目录命名决定仍待定）。

### 16.2 矩阵字段变更

- `generated_at`：`2026-12-14` → `2026-12-19`；`method` 改为说明只读
  `origin/main` 快照。
- 五个项目：`branch` → `origin/main`；`head`/`origin_head`/`main_head`：
  platoon `b8d38b6`、tun-cake `e144388`、agent-runtime `14d5dfd`、
  fwdstack `a22e600`、certwarden `5048c2d`；`reachable_from_main` 全部为
  `true`。
- `pin`：刷新为 T-45 回访结论（platoon `0.2.0`、tun-cake vendored `0.3.0`、
  agent-runtime `v0.5.0` + replace github、fwdstack/certwarden `v0.1.0`）。
- `categories`：保留仍存在的事件；agent-runtime 用 `session.complete`、
  `session.recover`、`provider.chat_stream`、`api.request` 替换旧名；tun-cake
 补 `flow.new`/`flow.close`/`runtime.export`；fwdstack 补进程/接口生命周期、
  限流和 `trace.degraded`/`tcp.conn.recover`；certwarden 补
  `drill.result`/`alert.certificate.expiring`。
- `catalog`：tun-cake、agent-runtime、fwdstack 的 `missing` 清空为 `[]`；
  certwarden 保留 `missing: ["renewal.failed"]` 与 `audit_only:
  ["renewal.failed"]`，`note` 说明真实 trace 名为 `alert.renewal.failed`。
- `gaps`/`test`：移除旧 `wt-tracekit` 分支已过时的描述，改为记录当前主线
  仍待下游推进的依赖升级、fwdstack 转发管线组装与 certwarden 命名决定。

### 16.3 严格门禁复核命令

```bash
python3 scripts/verify-wt-coverage.py --root /home/appen/repos --strict-head
python3 scripts/verify-wt-regression.py --root /home/appen/repos \
  --ref origin/main --strict-main --strict-drift
./scripts/test-wt-audit.sh
```

结果（2026-12-19）：

- `verify-wt-coverage.py --strict-head`：`checked=5 skipped=0 failed=0`，
  5/5 PASS；`head` 与 `origin/main` tip 一致。
- `verify-wt-regression.py --ref origin/main --strict-main --strict-drift`：
  `checked=5 skipped=0 failed=0`，5/5 PASS；无快照事件漂移，`main_head` 与
  审计提交逐项一致。
- `./scripts/test-wt-audit.sh`：离线库单测与矩阵 schema 校验通过。
