# T-07 · 五项目 tracekit 接入审计

> 审计基线：`tracekit@2c54526`（`main`，v0.2 API）· 分支 `t07-integration-audit`
> 审计时间：2026-12-12 · 环境：Linux amd64，Go 1.23.1（certwarden 使用
> `GOTOOLCHAIN=auto` 切到 go1.25.5），Python 3.11（platoon venv）

本审计只读各项目 `main`，不修改五仓库代码。为避免工作区并发切换影响结论，
所有仓库均用 `git archive <main>` 导出到 `/tmp` 后运行测试，测试对象是下表的
固定提交。

## 1. 结论摘要

| 项目 | 关键事件类别 | 生产接线 | NDJSON 实测 | 结论 |
| --- | --- | --- | --- | --- |
| platoon | 0 | 无 | 无 | ❌ 未接入 |
| tun-cake | 4+ | ✅ | ✅ 测试写盘 | ✅ 达标 |
| agent-runtime | 4+ | ✅ | ✅ demo 39 条 | ✅ 达标 |
| fwdstack | 5（包内） | ❌ CLI 仍是 stub | ⚠️ 包内测试用内存 ring | ⚠️ 部分达标 |
| certwarden | 6+ | ✅ | ✅ CLI + 测试 | ✅ 达标 |

- **3 个项目达标**：tun-cake、agent-runtime、certwarden，均 ≥3 类关键事件、
  有生产入口、测试断言真实 NDJSON。
- **1 个项目部分达标**：fwdstack 的包级埋点和单元测试齐全，但进程入口
  `cmd/fwdstack/main.go` 仍返回 `ErrNotImplemented`，没有初始化 tracer，
  因此“按文档启动后落盘”不成立。
- **1 个项目未接入**：platoon 仓库没有任何 tracekit 依赖/import/事件，
  `wt-tracekit` 分支也不存在。`docs/integration-guide-v2.md` 中 platoon 的
  接入描述目前是设计稿，不是实现。

## 2. 审计对象与验证方式

### 2.1 固定提交

| 项目 | `main` 提交 | 说明 |
| --- | --- | --- |
| platoon | `7c6e93f` | Python 3.11，125 passed / 1 skipped |
| tun-cake | `d5e1c7d` | 含 `wt-tracekit` 合并 `e9b2b00` |
| agent-runtime | `8a95b6d` | 含 `wt-tracekit` 合并 `cd0a0f3` |
| fwdstack | `8f9d152` | 含 `wt-tracekit` 合并 `3c21bcd` |
| certwarden | `7d16b7d` | 含 `wt-tracekit` 合并 `41eceda` |

### 2.2 验证命令

```bash
# 四个 Go 项目
go test ./... -count=1
go vet ./...

# platoon
PYTHONPATH=src .venv/bin/python -m pytest -q
```

四个 Go 项目全量测试与 `go vet` 均通过；platoon 125 passed / 1 skipped，
但没有任何测试引用 tracekit。

### 2.3 “关键事件类别”的判定

本审计按**业务语义类别**计数，不要求事件名与接入指南逐字一致：

- 模块/进程生命周期；
- 任务/会话/连接状态迁移；
- 队列/背压/丢弃；
- 外部调用（模型、工具、ACME、HTTP、UDP/TCP/ICMP I/O）；
- 错误与拒绝路径。

每类至少有一个真实代码路径 + 一个测试断言事件名（输出被 `tracekit.Query`
或直接读取 NDJSON 校验）。

## 3. 逐项目结果

### 3.1 platoon — ❌ 未接入（0/3）

**证据**

- `grep -RIn tracekit .` 无结果；`pyproject.toml` 仅依赖 `pyyaml`。
- 远程/本地均无 `wt-tracekit` 分支；`git log --all --grep=tracekit` 无提交。
- 项目自身有 `w15-trace`、`traces`、`replay` 等概念，但它们是**确定性回放
  录制**，不是 tracekit 的 NDJSON 事件流。

**与指南的偏差**

`docs/integration-guide-v2.md` 第 3 节要求：

- `InitFromEnv("PLATOON", "platoon")`；
- worker 子 span，`task.accept/retry/merge`、`queue.*`、`ext.*` 等事件；
- `tracekit tail --project platoon` 可查。

platoon 是 Python 项目，无法直接调用 Go `InitFromEnv`；上述内容目前均未实现。

**修复建议（P0）**

1. 使用 tracekit Python SDK v0.2（`sdk/python/tracekit_embed`）：
   `Tracer(Config.from_env("PLATOON", service="platoon"))`，目录按
   `<trace-root>/platoon` 配置。
2. 最小埋点集（≥3 类）：
   - `lifecycle.start/stop`：`src/platoon/cli.py` 的 `run` 入口；
   - `task.accept/reject/retry/merge`：`src/platoon/org.py` + `task.py` 状态迁移；
   - `worker.start/stop`、`queue.enqueue/dequeue`：`scheduler.py`；
   - `model.call/error`、`tool.call/error`：`llm.py` / `agent.py` / `tools.py`。
3. 把 `tracekit_embed` 作为可选依赖（vendored 或 `pip install tracekit-embed`），
   默认 `dir=""` 仅内存，生产用 `PLATOON_TRACE_DIR` 开启落盘。
4. 新增 `tests/test_tracing.py`：跑一个最小 org 流程，`tracer.close()` 后用
   `load_events(dir)` 断言 ≥3 类事件和 trace/span 关联。
5. 更新接入指南：platoon 使用 Python SDK，不使用 `InitFromEnv` / `tracekitx`。

**验收标准**

`PLATOON_TRACE_DIR=/tmp/x pytest tests/test_tracing.py` 生成
`/tmp/x/tracekit-*.ndjson`，`tracekit stats --dir /tmp/x --by event` 至少列出
`lifecycle.*`、`task.*`、`queue.*` 三类。

### 3.2 tun-cake — ✅ 达标（4/4）

**生产接线**

- `cmd/tun-cake/main.go`：`initTrace` → `tk.Init` → `StartSpan("tun-cake.session")`
  → `trace.NewKitObserver(tr, session)` → `engine.New`。
- 参数：`-trace-dir`（默认 `./out`）、`-trace-level`（默认 `info`）。
- 关闭路径显式 `session.stop` + `tr.Close()`。

**真实事件类别**

| 类别 | 事件 |
| --- | --- |
| 会话/生命周期 | `session.start`、`session.stop`、`session.error`、`engine.error` |
| 队列/背压 | `queue.enqueue`、`queue.dequeue`、`queue.drop`、`queue.mark`、`queue.empty` |
| 连接/流 | `flow.new`、`flow.close` |
| ACK/TIN | `ack.filter`、`tin.select` |

**测试证据**

- `internal/trace/kit_test.go::TestKitObserverEmitsCategories`
  覆盖 9 个事件名，断言共享 trace id、`queue.drop` 为 `warn` 且带 `reason`、
  `ack.filter` 带 `src/dport/state/len`。
- `internal/engine/wt_test.go::TestTracekitEngineSmoke`
  用真实 `engine.Enqueue/Dequeue` 产生 `queue.enqueue/dequeue/empty`，
  读取 NDJSON 并校验 trace id。

**缺口**

- `third_party/tracekit` 是 `440a926` 的源码拷贝（T-01 + P1），**早于 v0.2**；
  缺少 `Version`、nil context、Close 后 `Rejected` 等语义。tun-cake 当前只用
  基础 Emit/Span API，所以测试通过，但后续升级会出现版本漂移。
- 接入指南的 `lifecycle.*` / `net.ecn` / `shaper.*` / `policy.*` 事件名与实际
  `session.*` / `queue.*` / `flow.*` / `ack.*` 不一致。
- 生产路径依赖真实 TUN 设备，CI 只覆盖引擎+虚拟时钟；没有整机 CLI 冒烟。

**修复建议**

- P1：发布 tracekit `v0.2.0` tag 后，删除 `third_party/tracekit`，改用
  `replace medivhc/tracekit => github.com/medivhc/tracekit v0.2.0`，跑全量测试。
- P2：把接入指南的 tun-cake 事件表改为实际事件名，或提供常量别名层。
- P2：补一个不依赖 TUN 的 `tun-cake -trace-dir` 冒烟（可在现有 engine smoke 上
  扩展为 CLI flag 解析 + NDJSON 校验）。

### 3.3 agent-runtime — ✅ 达标（4/4）

**生产接线**

- `cmd/agent-runtime/main.go`：`tracing.Init(tracing.FromEnv())` +
  `process.start`，`defer tracing.Close()`。
- `internal/tracing` 是 nil-safe facade：`Start/End/Event/TraceID`。
- 配置：`AGENT_TRACE_DIR`、`AGENT_TRACE_LEVEL`、`AGENT_TRACE_CAPACITY`。

**真实事件类别**

| 类别 | 事件 |
| --- | --- |
| 进程/引擎 | `process.start`、`engine.start/recover/worker.*/backpressure` |
| 会话/回合 | `session.create/status/cancel/recover`、`turn.enqueue/claim/finish` |
| 工具 | `tool.call/result/error/denied/cancelled` |
| 模型 provider | `provider.request/response/retry/error` |

**测试证据**

- `internal/tracing/tracing_test.go`：NDJSON 写入、父子 span、trace id、环境变量。
- `internal/session/trace_test.go::TestSessionLifecycleEmitsTrace`。
- `internal/tools/trace_test.go::TestInvokeEmitsTraceEvents`。
- `internal/provider/openai/trace_test.go`：普通与流式请求。
- `internal/engine/recovery_test.go`：恢复与 worker 调度。

**真实运行证据**

`examples/demo/run.sh`（mock OpenAI + 真实 SQLite/engine/tool/SSE）在
`AGENT_TRACE_DIR` 下生成 39 条事件，包含：

```text
process.start=1 session.create=1 turn.enqueue=1 turn.claim=1
tool.call=1 tool.result=1 provider.request=2 provider.response=2
engine.start/recover/worker.*=4 span.start/end=22 turn.finish=1
```

**缺口**

- `go.mod` 使用 `replace medivhc/tracekit => ../tracekit`，**单独 clone
  agent-runtime 无法构建**，也没有 CI workflow 克隆兄弟仓库；依赖本地目录布局。
- 没有 `process.stop` 事件；`tracing.Event` 在没有 span 时每次新建一个 trace，
  与 `tracekitx.EmitContext` 回退到进程根 span 的 v0.2 语义不同，`process.*`
  等独立事件不会归到同一 trace。
- 指南推荐的 `auth.lease/renew/revoke/verify`、`audit.link` 事件未实现；
  `internal/cred`、`internal/audit` 没有 tracing 调用。

**修复建议**

- P1：发布 `v0.2.0` 后改为 `require medivhc/tracekit v0.2.0` +
  `replace ... => github.com/medivhc/tracekit v0.2.0`，去掉 `../tracekit`。
- P1：`tracing.Event` 无 span 时回退到进程根 span（或改用 `tracekitx`），
  让 `process.start` 与后续事件共享 trace；补 `process.stop`。
- P2：补 `auth.*` / `audit.link` 埋点，或在指南中删除未实现项。

### 3.4 fwdstack — ⚠️ 部分达标（5/5 包内，生产未接线）

**已实现的事件类别**

| 类别 | 事件 |
| --- | --- |
| 生命周期 | `trace.start/stop`、`udp.mux.open/close`、`tcp.listen/listener.close`、`tcp.conn.open/close`、`tcp.shutdown.*` |
| 错误 | `udp.deliver.error`、`udp.write.error`、`icmp.handle.error`、`icmp.tx_error`、`route.invalid` |
| 状态迁移 | `route.add/remove/replace/lookup_miss`、`tcp.conn.idle_timeout/recover/retransmit/reset_sent` |
| 准入/背压 | `tcp.conn.rate_limited/listener_full/limit_reached` |
| 外部 I/O | `udp.deliver`、`udp.write`、`icmp.echo` |

**测试证据**

- `internal/trace/tracekit_test.go`：NDJSON 生命周期/子 span/trace 关系。
- `internal/udp/trace_test.go`、`internal/icmp/trace_test.go`、
  `internal/route/trace_test.go`、`internal/tcpterm/native/mgmt_test.go`：
  真实 UDP/ICMP/route/TCP 路径，断言事件名与 trace id。**这些用
  `Path: "-"` 内存 ring，不落盘。**
- 审计临时 harness（未提交）给 route 注入文件型 tracer，`tracekit.Query`
  验证 `route.add/replace/remove/lookup_miss` 能写入 NDJSON，证明包级路径
  到落盘是通的。

**关键缺口**

1. **进程入口未接线**：`cmd/fwdstack/main.go` 只有 20 行，`run()` 返回
   `errs.ErrNotImplemented`；没有 `trace.New`、没有根 span、没有读取
   `Config.Trace/TracePath`。`docs/TRACE.md` 中的
   `FWDSTACK_TRACE_DIR=... ./fwdstack` 当前不可执行。
2. **包内测试不落盘**：除 `internal/trace` 的合成事件外，UDP/ICMP/TCP/route
   测试都用 `Path: "-"`，没有验证真实业务路径 → NDJSON。
3. **指南与实现不一致**：指南列出的 `net.accept/net.close/net.drop/
   nat.map/nat.unmap/state.transition` 均不存在；`internal/conntrack`、
   `internal/nat`、`internal/forward` 没有 tracing 调用。实际命名是
   `udp.*/tcp.*/icmp.*/route.*`。
4. **SDK 版本旧**：`go.mod` 依赖 `github.com/medivhc/tracekit v0.1.0`。

**修复建议**

- P0：实现真实 CLI bootstrap：读取 `Config.Trace`/`TracePath`，`trace.New`，
  创建根 span，把 tracer 注入 route/udp/icmp/tcp；启动写 `trace.start`，
  关闭 `trace.stop` 并检查 `Close()` 错误。
- P0：新增至少 2 个端到端 NDJSON 测试（UDP + route，或 TCP + UDP），
  使用临时目录 + `tracekit.Query`，不要只用 `Path: "-"`。
- P1：补 conntrack/NAT 埋点（`state.transition`、`nat.map/unmap`），或从
  接入指南删除这些承诺；同步修正事件名表。
- P1：升级到 tracekit `v0.2.0`（tag 发布后）。

### 3.5 certwarden — ✅ 达标（6/6）

**生产接线**

- `cmd/warden-server`、`cmd/warden-agent`：`tracing.InitFromEnv()` +
  `process.start/stop`。
- `internal/api`：`tracing.Middleware` 包住 admin/agent 路由，产生
  `http.request.start/end/panic` 与 `X-Trace-ID`。
- 配置：`CERTWARDEN_TRACE*`（PATH/DIR/LEVEL/CAPACITY/OFF）。

**真实事件类别**

| 类别 | 事件 |
| --- | --- |
| 进程 | `process.start/stop`、`span.start/end` |
| HTTP | `http.request.start/end/panic` |
| 证书仓库 | `cert.save.start/done/error`、`cert.gc.*`、`bundle.build.*` |
| ACME | `acme.account.ensure.*`、`acme.issue.*`、`acme.obtain.*`、`acme.revoke.*` |
| 续期 | `renewal.scheduled`、`renewal.tick`、`renewal.execute.*` |
| 备份/恢复 | `backup.create.*`、`backup.snapshot.*`、`recovery.extract/restore/verify.*` |

**测试证据**

- `cmd/warden-server/main_test.go`：真实 `runWithTracing` 写出
  `process.start/stop` 并可查询。
- `internal/api/api_test.go`：`http.request.*` + `X-Trace-ID`。
- `internal/certrepo/certrepo_test.go`、`internal/acme/lego_test.go`、
  `internal/backup/backup_test.go`：用 `tracekit.Query` 断言事件与 trace id。
- `internal/tracing/tracing_test.go`：span/error/panic/环境变量。

**真实运行证据**

`CERTWARDEN_TRACE_DIR=/tmp/... go run ./cmd/warden-server migrate ...` 生成
4 条 NDJSON：`process.start/stop` + `span.start/end`；`tracekit stats` 可直接读取。

**缺口**

- `go.mod` 依赖 `github.com/medivhc/tracekit v0.1.0`，未使用 v0.2。
- 指南列出的 `cert.issue/cert.renew/cert.reload/cert.distribute/auth.verify`
  等事件名未实现；实际是 `acme.issue.*`、`renewal.*`。
- `renewal.*` 已埋点，但 `internal/renewal` 测试只断言调度/告警行为，
  **没有初始化 tracing、也没有断言事件名**；该类别目前只靠人工代码核对。

**修复建议**

- P1：升级到 tracekit `v0.2.0`。
- P2：补 `renewal.execute.*` 的显式事件断言；按实际事件名修订指南。
- P2：若要 `cert.distribute`/`auth.verify`，在对应路径补埋点，否则从指南删除。

## 4. 跨项目缺口

### 4.1 SDK 版本与发布

| 项目 | 当前依赖 | 问题 |
| --- | --- | --- |
| tun-cake | vendored `440a926` | 早于 v0.2，需手工同步 |
| agent-runtime | `replace => ../tracekit` | 单仓 clone 不可构建，依赖本地目录 |
| fwdstack | `github.com/medivhc/tracekit v0.1.0` | 旧版本 |
| certwarden | `github.com/medivhc/tracekit v0.1.0` | 旧版本 |
| platoon | 无 | 需接入 Python SDK v0.2 |

**根因**：tracekit 只有 `v0.1.0` tag，`v0.2.0` 尚未发布。下游无法用版本号
消费 T-05/T-06 的 API 稳定化成果。

**建议（P0，release owner）**：

1. 在 `tracekit@2c54526`（或后续 main）打 `v0.2.0` tag 并推送。
2. 四个 Go 项目统一改为：
   ```go
   require medivhc/tracekit v0.2.0
   replace medivhc/tracekit => github.com/medivhc/tracekit v0.2.0
   ```
   删除 `third_party/tracekit` 与 `../tracekit`。
3. 逐仓跑 `go test ./...` + 一次 NDJSON 冒烟。

### 4.2 事件命名与接入指南漂移

`docs/integration-guide-v2.md` 的推荐事件名是通用模板，但实际项目使用领域
命名（`session.*`、`queue.*`、`udp.*`、`acme.*` 等）；指南中的
`net.*`、`nat.*`、`auth.*`、`audit.link`、`cert.distribute` 多数未实现。

**建议（P1）**：

- 方案 A（推荐）：以实际事件名为准更新指南，保留“类别”抽象；
- 方案 B：在各项目增加稳定别名常量层，但会增加双写/迁移成本。
- 无论哪种，`tracekit tail --project` 的示例必须与真实事件匹配。

### 4.3 项目目录约定未落到默认配置

指南推荐 `<trace-root>/<project>/*.ndjson`，但四个 Go 项目默认仍是
`./out`/`./out/trace.ndjson`。`tracekit tail --project` 需要显式设置
`*_TRACE_DIR` 才可用。

**建议（P2）**：在部署模板/README 中给出每个项目的 env 示例；不改变代码默认值，
避免影响现有用户。

### 4.4 端到端覆盖不均

- 有真实 NDJSON + 业务路径：tun-cake、agent-runtime、certwarden。
- 只有内存 ring：fwdstack 的 UDP/ICMP/TCP/route 测试。
- 完全没有：platoon。

**建议（P1）**：把“至少一个真实业务路径写 NDJSON 并由 `tracekit.Query` 读回”
加入五项目 CI 验收模板。

## 5. 修复优先级

| 优先级 | 项目 | 事项 | 验收 |
| --- | --- | --- | --- |
| P0 | tracekit | 发布 `v0.2.0` tag | 远端 tag 存在，`go get`/`replace` 可用 |
| P0 | platoon | 接入 Python SDK，≥3 类事件 + 测试 | `pytest` + NDJSON 查询通过 |
| P0 | fwdstack | 真实 CLI 初始化 tracer | 启动后生成 NDJSON，`tracekit stats` 可读 |
| P1 | fwdstack | UDP/TCP/route 端到端落盘测试；conntrack/NAT 埋点或删文档 | 新增测试通过 |
| P1 | agent-runtime | 去掉 `../tracekit`，无 span 事件回退根 span，补 `process.stop` | 单仓 clone 可构建；同 trace |
| P1 | tun-cake | 删除 vendored 拷贝，升级 v0.2 | 全量测试 + NDJSON 冒烟 |
| P1 | certwarden | 升级 v0.2，补 renewal 断言 | 全量测试通过 |
| P1 | 全部 | 按实际事件名修订接入指南 | 文档示例可复制执行 |
| P2 | 全部 | 部署模板写入 `<trace-root>/<project>` | `tail --project` 开箱可用 |

## 6. 复现命令

```bash
# 固定提交并隔离工作区
for r in platoon tun-cake agent-runtime fwdstack certwarden; do
  git -C /path/to/$r archive main | tar -x -C /tmp/audit/$r
done

# Go 项目
cd /tmp/audit/tun-cake       && go test ./... -count=1
cd /tmp/audit/agent-runtime  && go test ./... -count=1
cd /tmp/audit/fwdstack       && go test ./... -count=1
cd /tmp/audit/certwarden     && GOTOOLCHAIN=auto go test ./... -count=1

# platoon
cd /tmp/audit/platoon && PYTHONPATH=src /path/to/platoon/.venv/bin/python -m pytest -q

# agent-runtime 端到端
cd /tmp/audit/agent-runtime && DEMO_KEEP=1 bash examples/demo/run.sh
go run ./cmd/tracekit stats --dir <demo>/traces --by event

# certwarden 真实进程
CERTWARDEN_TRACE_DIR=/tmp/cert-trace \
  go run ./cmd/warden-server migrate --data-dir /tmp/cert-data \
  --db /tmp/cert-data/certwarden.db
go run ./cmd/tracekit stats --dir /tmp/cert-trace --by event
```

## 7. 审计结论

- **产品主链路可控**：tun-cake、agent-runtime、certwarden 的 tracekit 事件已
  真实写入 NDJSON，且被测试和真实运行验证，满足“≥3 类关键事件”。
- **两个必须补齐的缺口**：platoon 完全未接入；fwdstack 有埋点但进程入口未接线，
  当前无法按文档落盘。
- **一个系统性风险**：`v0.2.0` 未发布，导致四个 Go 项目分别停留在 vendored
  旧拷贝、本地路径替换和 v0.1.0 上，后续升级会持续漂移。
- 建议按第 5 节 P0 → P1 → P2 推进；完成后本审计可升级为“五项目全绿”。
