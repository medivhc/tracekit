# T-34 · 五项目 wt-tracekit 使用一致性抽查

> 审计时间：2026-12-13
> tracekit 基线：`origin/main@937046e`（T-33 合入后）
> 分支/报告：`t34-consistency` / `docs/wt-consistency-p34.md`
> 下游快照：五个 `wt-tracekit` 分支 HEAD（见 §2.1），只读导出到 `/tmp/t34-audit`
> 环境：Linux amd64；Go 1.23.1（certwarden 通过 `GOTOOLCHAIN=auto` 使用
> go1.25.5）；Python 3.13.5（platoon `.venv`）
> 方式：`git archive` 只读快照 + tracing 调用点静态提取 + 项目 tracing 测试；
> 不修改、不推送五项目代码

本页回答两个问题：

1. 五个项目的事件命名是否遵循 tracekit 的统一契约：`<category>.<action>`、
   全小写、低基数、事件名 ≤48 字节？
2. 关键事件是否仍覆盖 **≥3 类**（沿用 T-31 的 A–E 业务分类）？

历史覆盖审计见 [T-31 事件覆盖抽查](wt-coverage-audit.md)，目录差异与分支
滞后见 [T-33 复核](wt-coverage-audit.md)，重复运行的稳定性与覆盖矩阵复跑见
[T-34 接入稳定性复跑](wt-stability-p34.md)。本页只做**命名与覆盖一致性**，
不重复目录缺口的修复细节。

## 1. 结论摘要

- **≥3 类：5/5 通过。** platoon、tun-cake 恰好 3 类，agent-runtime 5 类，
  fwdstack、certwarden 各 4 类。
- **命名语法：115/115 通过。** 实际 trace 事件全部匹配
  `^[a-z][a-z0-9_]*(\.[a-z0-9_]+)+$`，最长 26 字节，均未把 id、路径或错误
  文本拼进事件名，也未超过 48 字节上限。
- **语义一致性：不通过。** 统一的是“语法”，没有统一“词表”：
  - 进程生命周期有 `process.*`、`lifecycle.*`、`session.*`、`trace.*` 四种写法；
  - 操作完成有 `.end`、`.done`、`.finish`、`close` 和裸动作五种写法；
  - 错误/失败有 `.error`、`.failed`、`_failed`、`.rejected`、`.conflict`、
    `.invalid`、`_miss` 多种后缀；
  - HTTP 边界有 `http.request.start/end`（certwarden）、`api.request`
    （agent-runtime，且分支上只是 audit Action）和完全缺失（platoon）；
  - fwdstack 的 `trace.start/stop` 与 tracekitx 保留的根生命周期词表重名；
  - certwarden 目录里的 `renewal.failed` 与 main 实际发出的
    `alert.renewal.failed` 不一致。
- **接入包 §5 的三类契约：4/5 完整。** tun-cake、agent-runtime、fwdstack、
  certwarden 都有边界事件、错误事件和状态/外部调用事件；platoon 没有
  `.error` 事件，任务交付失败仍以 `info` 级 `task.deliver` + `result=failed`
  表达，错误路径不符合“`*.error` 带 error 字段”的建议。
- **没有 P0 阻断。** 现有事件名可以继续查询和聚合；但若要把事件名当作五项目
  跨团队稳定契约，建议在 v0.5 接入规范中统一词表，并用别名/双写窗口做兼容。

### 1.1 总览

| 项目 | `wt-tracekit` | 实际 trace 事件 | 关键类（A–E） | 类别数 | ≥3 类 | 命名语法 | 主要命名问题 |
| --- | --- | ---: | --- | ---: | --- | --- | --- |
| platoon | `e5ca859` | 7 | A/B/E | 3 | ✅ | 7/7 | `lifecycle.*`；无 `.error`；交付失败为 info |
| tun-cake | `9d36a3b` | 11 | A/C/E | 3 | ✅ | 11/11 | `session.*` 表进程；`tin.select` 级别漂移 |
| agent-runtime | `cfcde1a` | 39 | A/B/C/D/E | 5 | ✅ | 39/39 | `_failed`；`engine.turn.*` 与 `turn.*` 混用 |
| fwdstack | `de62409` | 26 | A/B/D/E | 4 | ✅ | 26/26 | `trace.start/stop` 重名；`icmp.*` 后缀混用 |
| certwarden | `7e1e28a` | 32 | A/B/D/E | 4 | ✅ | 32/32 | `http.*` 与 `api.*` 不一致；`renewal.failed` 漂移 |

“实际 trace 事件”只统计真正通过 tracekit 发出的调用点；span 名、配置键、
audit Action、文件名不计入。agent-runtime 的 `api.request` 在分支上只是
audit Action，因此不计入 39；它在 main 才是真实 trace 事件。

## 2. 判定口径

### 2.1 快照与分支关系

| 项目 | 本地 `wt-tracekit` | 提交日期 | 与 `main` | 说明 |
| --- | --- | --- | --- | --- |
| platoon | `e5ca859` | 2026-12-12 | 是 main 祖先 | 分支落后 main 146 个提交 |
| tun-cake | `9d36a3b` | 2026-12-12 | 是 main 祖先 | 分支落后 main 164 个提交 |
| agent-runtime | `cfcde1a` | 2026-12-12 | 不是 main 祖先 | 本地分支领先 `origin/wt-tracekit` 16 个提交 |
| fwdstack | `de62409` | 2026-12-12 | 是 main 祖先 | 分支落后 main 101 个提交 |
| certwarden | `7e1e28a` | 2026-12-12 | 是 main 祖先 | 分支落后 main 167 个提交 |

本页以 `wt-tracekit` 分支快照为准，因为它是五个项目的接入分支；`main` 只在
说明命名漂移时作旁证。分支普遍滞后于 main，因此本页不会把“分支缺新事件”
直接算成命名错误，但会记录它导致的词表差异。

### 2.2 事件名规则

与 `event_catalog_test.go` / `wt_acceptance_test.go` 使用同一正则：

```text
^[a-z][a-z0-9_]*(\.[a-z0-9_]+)+$
```

补充约束来自 [事件目录与字段预算](event-catalog.md) 和
[W-T 接入包使用指南 v2](wt-adoption-kit-v2.md) §5：

- 全小写、点分低基数；事件名 ≤48 字节；
- id、用户名、路径、错误文本放 kv，不进事件名；
- 名字表达“领域 + 对象/动作”，常见 2–4 段；
- 一条事件只表达一个语义，不用 `foo.bar.error` 同时表示“收到了错误对象”和
  “本操作失败”两种含义。

### 2.3 关键事件 A–E

沿用 T-31 的业务分类，不要求事件名与模板逐字一致：

| 类别 | 判定 |
| --- | --- |
| A 生命周期/进程 | 启动、关闭、worker/listener 生命周期 |
| B 状态迁移/任务 | 会话、任务、连接、路由等状态变化 |
| C 队列/背压/限流 | enqueue/dequeue/drop、限流、listener full |
| D 外部调用/I/O | 模型、工具、ACME、HTTP、UDP/TCP/ICMP 等 |
| E 错误/拒绝 | error/panic/reject、失败降级路径 |

“≥3 类”按项目覆盖的类别数计算，同一事件可以同时属于两类（如
`turn.enqueue` 既在 B 也在 C）；只要不同类别都有真实调用点即可。

### 2.4 命名语义检查项

除正则外，本页重点检查：

1. **生命周期前缀**：进程启动/停止是否统一为 `process.start/stop`；
2. **完成后缀**：成对操作是否使用同一套 `.start` + `.done` / `.end` /
   `.finish`；
3. **错误后缀**：`.error`、`.failed`、`_failed` 是否表达同一语义；
4. **级别一致性**：`.error` 事件是否至少为 `warn`/`error`，目录里的级别是否
   与实现一致；
5. **边界命名**：HTTP/API 入口是否统一为 `http.request.*` 或 `api.request`；
6. **保留词**：是否复用了 tracekit 自己的 `trace.start/stop`、`span.start/end`
   词表；
7. **深度与可读性**：同一项目内 2–4 段是否稳定，是否出现同义多写法。

## 3. 关键事件覆盖

| 项目 | A 生命周期 | B 状态迁移 | C 队列/背压 | D 外部 I/O | E 错误/拒绝 | 类别数 | ≥3 类 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| platoon | 2 | 4 | — | — | 1 | 3 | ✅ |
| tun-cake | 2 | — | 6 | — | 3 | 3 | ✅ |
| agent-runtime | 6 | 8 | 4 | 10 | 12 | 5 | ✅ |
| fwdstack | 2 | 6 | — | 5 | 6 | 4 | ✅ |
| certwarden | 2 | 6 | — | 12 | 9 | 4 | ✅ |

表内数字是 `testdata/wt-coverage.json` 记录的事件数（含跨类别重叠），不是
实际事件总数。实际调用点比矩阵多出的扩展事件见 §4；它们不改变类别结论。

## 4. 逐项目抽查

### 4.1 platoon — 3 类，命名基本规整但缺错误后缀

**快照与测试**：`wt-tracekit@e5ca859`；`tests/e2e/test_tracing.py` 本次复跑
**6 passed**。

**实际事件（7）**：

```text
lifecycle.start, lifecycle.stop,
pipeline.stage.start, pipeline.stage.end,
task.dispatch, task.deliver, acceptance.result
```

**一致性结论**：

- 7 个事件全部符合正则，2–3 段，最长 20 字节。
- **P1：进程生命周期用 `lifecycle.*`。** agent-runtime、certwarden 用
  `process.*`，tun-cake 用 `session.*`，fwdstack 用 `trace.*`；同一个概念
  四种名字。
- **P1：没有 `.error` 事件。** `task.deliver` 的失败分支仍然以默认 `info`
  发出，只把 `result` 设为 `"failed"`（`src/platoon/actions.py:138-160`）；
  `acceptance.result` 打回时是 `warn`。因此 `--level warn` 看不到任务交付
  失败，且不满足接入包 §5 的 `*.error` 错误路径建议。
- **P2：完成后缀是 `.end`。** `pipeline.stage.start/end` 与 certwarden 的
  `.done`、agent-runtime 的 `.finish` 不一致；建议在统一词表中明确
  “阶段/流用 `.end`，一次性操作/调用用 `.done`”。
- **P2：只有 A/B/E，恰好达到 3 类。** 没有 C（队列/背压）和 D（HTTP/外部
  调用）；`httpapi.py` 没有请求级事件。任何重命名都不能再减少类别。
- 未发现 id/路径拼进事件名；`task.deliver` 同时用于成功/失败属于“一事件
  两语义”，建议拆出 `task.deliver.failed` 或至少提高失败级别。

### 4.2 tun-cake — 3 类，内部一致但前缀与级别有漂移

**快照与测试**：`wt-tracekit@9d36a3b`；`internal/trace`、`internal/engine`
的 tracing 测试本次复跑 **2 包 ok**。

**实际事件（11）**：

```text
session.start, session.stop,
queue.enqueue, queue.dequeue, queue.drop, queue.mark, queue.empty, tin.select,
engine.error, runner.error, session.error
```

**一致性结论**：

- 11 个事件全部符合正则，全部是 2 段，最长 13 字节；项目内部后缀统一，
  错误路径全部用 `.error`。
- **P1：进程生命周期用 `session.*`。** `session.start/stop` 实际是 tunnel
  进程/会话的根生命周期，和 agent-runtime 的 `session.create/status/end`
  语义不同却共用 `session` 前缀；跨项目检索时容易混淆。
- **P2：`tin.select` 级别漂移。** 实现是 `LevelDebug`
  （`internal/trace/kit.go:85-88`），事件目录记录的是 `info`
  （`testdata/event-catalog.json`）。应统一为 `debug` 并更新目录，或改成
  `info`；当前 `--level info` 查询结果与目录不一致。
- **P2：扩展事件未进目录。** `queue.dequeue`、`queue.mark`、`queue.empty`
  不在 v0.4 目录基线中；这是允许的运行时扩展，但应在项目文档中标注，避免
  下游 CI 把 warning 当失败。
- **P2：只有 A/C/E，恰好 3 类。** 没有 B（任务/连接状态迁移）和 D（外部
  I/O）；队列操作虽然也是状态变化，但矩阵按 C 计数，不能重复凑数。
- `tin` 是项目内缩写；如果外部团队要消费事件，建议文档化 `tin` 含义，或
  改成更自解释的 `flow.tin.select`。

### 4.3 agent-runtime — 5 类，覆盖最好但后缀最不统一

**快照与测试**：`wt-tracekit@cfcde1a`；5 个 tracing 包本次复跑
**全部 ok**（tracing/session/tools/provider/engine）。

**实际事件（39）**（按前缀归并）：

```text
process.start/stop
engine.start/recover/recover.failed/readonly/cancel/backpressure/
  worker.start/worker.stop/turn.start/turn.finish_failed
session.create/create.failed/status/status.rejected/end/cancel/cancel.failed/
  recover/recover.failed
turn.enqueue/enqueue.failed/claim/claim.empty/claim.failed/finish/
  finish.failed/finish.persist_failed
tool.call/result/error/denied/cancelled
provider.request/response/error/retry/first_delta
```

**一致性结论**：

- 39 个事件全部符合正则，2–3 段，最长 26 字节；覆盖 A–E 全部 5 类，是五个
  项目里最完整的。
- **P1：`_failed` 破坏点分后缀。** `engine.turn.finish_failed`
  （`internal/engine/engine.go:795`）和 `turn.finish.persist_failed`
  使用下划线，而同类事件是 `session.create.failed`、`turn.finish.failed`。
  建议改为 `engine.turn.finish.failed` / `turn.finish.persist.failed`，或
  统一采用 `.error`。
- **P1：同一 turn 生命周期有两个前缀。** `engine.turn.start` 属于
  `engine.turn.*`，但 enqueue/claim/finish 属于 `turn.*`；建议统一为
  `turn.*`，`engine.*` 只保留引擎自身的启动/恢复/背压。
- **P2：`.failed` 与 `.error` 混用。** 操作失败用 `.failed`，工具/提供方
  错误用 `.error`；当前没有文档说明区别。建议明确：状态迁移失败用
  `.failed`，外部调用/运行时错误用 `.error`，且不得使用 `_failed`。
- **P2：`api.request` 在分支上不是 trace 事件。** 分支只在 audit
  `Action` 中出现（`internal/api/api.go:251`）；main 才在
  `internal/api/api.go:387` 用 `tracing.Event` 发出。作为 HTTP 边界，
  它也没有 `.start/.end/.error` 配对，和 certwarden 的
  `http.request.start/end` 不一致。
- **P2：矩阵未列 3 个扩展事件。** `engine.cancel`、`engine.readonly`、
  `session.recover` 有真实调用点但不在 `testdata/wt-coverage.json`；它们
  不改变 A–E 结论，但说明矩阵是基线而非全量词表。

### 4.4 fwdstack — 4 类，`trace.*` 与 `icmp.*` 最需要收敛

**快照与测试**：`wt-tracekit@de62409`；`internal/trace`、`internal/udp`、
`internal/icmp`、`internal/route` 的 tracing 测试本次复跑 **4 包 ok**。

**实际事件（26）**：

```text
trace.start/stop
route.add/remove/replace/lookup_miss/invalid/add.conflict/
  remove.miss/replace.miss
udp.mux.open/close/endpoint.bind/endpoint.close/deliver/deliver.error/
  write/write.error/unbound
icmp.echo/error/tx_error/handle.error/error.invalid/error_suppressed/
  rate_limited
```

**一致性结论**：

- 26 个事件全部符合正则，2–3 段，最长 21 字节；覆盖 A/B/D/E 四类。
- **P1：`trace.start/stop` 与 tracekitx 根生命周期重名。** tracekitx / 接入包
  的根 tracer 约定使用 `trace.start` / `trace.stop`（`sdk/go/tracekitx`
  与契约测试），fwdstack 又用它表示自己的进程生命周期
  （`internal/trace/tracekit.go:100`、`:216`）。同一条流里无法区分“tracekit
  根启动”和“fwdstack 进程启动”。建议改为 `process.start/stop`，或至少
  `fwdstack.start/stop`。
- **P1：ICMP 后缀有三种写法。** `icmp.handle.error` 是点分层级，
  `icmp.tx_error`、`icmp.error_suppressed`、`icmp.rate_limited` 用下划线；
  建议统一为 `icmp.tx.error`、`icmp.error.suppressed`、
  `icmp.rate.limited`。
- **P2：`icmp.error` 语义重载。** 收到 ICMP 错误报文时以 `info` 发
  `icmp.error`（`internal/icmp/icmp.go:395`），发送失败时又以 `error` 发
  `icmp.tx_error`。`icmp.error` 同时像“错误对象”和“错误级别”；建议拆成
  `icmp.error.received` 与 `icmp.tx.error`。
- **P2：路由失败后缀混用。** `route.lookup_miss`、`route.remove.miss`、
  `route.replace.miss` 用 `_miss`，`route.add.conflict`、`route.invalid`
  用点分或裸状态；建议统一为 `route.*.miss` / `route.*.conflict`，并让
  “未命中”保持 `debug`。
- **P2：错误级别不统一。** `icmp.handle.error`、`udp.deliver.error` 是
  `warn`，`icmp.tx_error` 是 `error`，`udp.write.error` 同时有 `warn` 和
  `error`。可恢复路径用 `warn` 是合理的，但需要在文档中固定“哪些错误是
  warn、哪些是 error”。
- `route.*`、`udp.*` 的成对操作没有 `.start/.done`，而是
  `add/remove/replace`、`bind/close`、`open/close`；这在网络数据面是合理
  的，但与上层项目的 `.start/.done` 词表不同，统一时应按“控制面操作”与
  “数据面点事件”分开定义。

### 4.5 certwarden — 4 类，内部最规整但目录有命名漂移

**快照与测试**：`wt-tracekit@7e1e28a`；tracing/api/certrepo/acme/backup/
warden-server 的 tracing 测试本次复跑 **6 包 ok**（`GOTOOLCHAIN=auto`）。

**实际事件（32）**：

```text
process.start/stop
http.request.start/end/panic
acme.account.ensure.start/done/error
acme.issue.start/done/error
acme.obtain.start/done/error
acme.revoke.start/done/error
backup.create.start/done/error
backup.snapshot.start/done/error
cert.save.start/done/error
cert.gc.start/done/error
bundle.build.start/done/error
```

**一致性结论**：

- 32 个事件全部符合正则，2–4 段，最长 25 字节；项目内部 `.start/.done/
  .error` 非常规整，覆盖 A/B/D/E 四类。
- **P1：目录里的 `renewal.failed` 与实现不一致。** `testdata/event-catalog.json`
  记录 certwarden 事件 `renewal.failed`，但 main 实际发出的是
  `alert.renewal.failed`（`internal/alerts/trace.go:20`），分支两个名字都
  还没有。接入方按目录查询 `renewal.failed` 会查不到；应把目录改成
  `alert.renewal.failed`，或让实现发别名并标注兼容窗口。
- **P1：`http.*` 与 agent-runtime 的 `api.*` 不一致。** certwarden 用
  `http.request.start/end/panic`，agent-runtime 用单个 `api.request`；
  建议 HTTP 服务端统一 `http.request.start/end/error`，API 网关再加
  `api.request` 作为补充，而不是二选一。
- **P2：`.done` 与 `.end` 并存。** certwarden 的 `http.request.end` 用
  `.end`，ACME/备份/证书操作用 `.done`；项目内部可以解释为“HTTP 请求结束”
  与“操作完成”，但跨项目应固定这套区分。
- **P2：`http.request.end` 在 4xx/5xx 时是 `warn`/`error` 级别。**
  （`internal/tracing/tracing.go:260-273`）名字仍是 `.end`，不是 `.error`；
  如果按“错误路径必须 `.error`”检查会误判。建议在文档中明确 HTTP 状态码到
  级别的映射，或为 5xx 另发 `http.request.error`。
- **P2：矩阵未列 `acme.revoke.*`。** 实际有 start/done/error 三条，矩阵
  只覆盖到 obtain 为止；说明矩阵需要随扩展事件刷新。
- **P2：分支缺 `alert.certificate.expiring`、`drill.result`、续期事件。**
  这些在 main 已有；本页不把它们算作命名错误，但分支刷新后要重新核对
  `alert.*` 的 3 段命名。

## 5. 跨项目一致性对照

| 语义 | platoon | tun-cake | agent-runtime | fwdstack | certwarden | 建议 |
| --- | --- | --- | --- | --- | --- | --- |
| 进程启动/停止 | `lifecycle.start/stop` | `session.start/stop` | `process.start/stop` | `trace.start/stop` | `process.start/stop` | 统一 `process.start/stop`；网络会话另用 `session.*` |
| 阶段/操作完成 | `pipeline.stage.end` | 队列点事件 | `turn.finish` | `route.add` 等裸动作 | `acme.*.done`、`http.request.end` | 一次性操作 `.start/.done`；阶段/请求 `.start/.end`；点事件不强行配对 |
| HTTP/API 边界 | — | — | `api.request`（分支 audit-only） | — | `http.request.start/end` | 服务端统一 `http.request.start/end/error`；网关再加 `api.request` |
| 队列/背压 | — | `queue.*` | `engine.backpressure`、`turn.claim.empty` | — | — | 队列语义用 `queue.*`；引擎背压用 `*.backpressure`，不要都叫 `queue` |
| 错误/失败 | `acceptance.result(warn)`、`task.deliver(result=failed, info)` | `*.error` | `*.failed` + `tool.error`/`provider.error` | `*.error` + `_error` | `*.error` | 外部/运行时错误 `.error`；状态迁移失败 `.failed`；禁止 `_failed` |
| 未命中/冲突 | — | — | — | `*_miss`、`*.conflict`、`invalid` | — | 未命中 `*.miss`，冲突 `*.conflict`，参数非法 `*.invalid` |

这张表说明：**五项目已经共享同一套语法和 SDK，但还没有共享同一套词表。**
如果只看 `tracekit query --event 'queue.*'` 或 `--level error`，跨项目结果会
因为前缀/后缀不同而漏查。

## 6. 修复清单

| 优先级 | 项目 | 问题 | 动作 | 完成标准 |
| --- | --- | --- | --- | --- |
| P0 | — | 无阻断项 | 保持现有事件可查询 | 五个分支 tracing 测试继续通过 |
| P1 | tracekit | 缺少跨项目事件词表 | 在 `wt-adoption-kit-v2` 或新 v0.5 规范中补：生命周期、完成后缀、错误后缀、级别映射、保留词、HTTP 边界 | 文档评审通过；新事件按规范提交 |
| P1 | platoon | 无 `.error`，交付失败为 info | 为失败交付发 `task.deliver.failed`（`warn`/`error`，带 `error`/`reason`）；保留旧事件做兼容 | `--level warn` 能查到失败；类别仍 ≥3 |
| P1 | agent-runtime | `_failed` 与 `engine.turn.*`/`turn.*` 混用 | 新事件改 `.failed` 或 `.error`；turn 生命周期统一到 `turn.*`；旧名双写一个 minor | 同族事件前缀/后缀一致；查询无遗漏 |
| P1 | fwdstack | `trace.start/stop` 重名；ICMP 后缀混用 | 改 `process.start/stop`；`icmp.tx_error` → `icmp.tx.error`，`*_suppressed`/`*_limited` 改点分；旧名保留别名 | 与 tracekit 根词表不冲突；ICMP 同族一致 |
| P1 | certwarden | `renewal.failed` 与 `alert.renewal.failed` 漂移；分支缺 alert 事件 | 目录改为 `alert.renewal.failed`（或实现发别名）；分支合入 main 的 alert/drill/renewal 事件 | 目录查询与实现一致；分支目录 7/7 |
| P2 | tun-cake | `tin.select` 级别与目录不一致 | 选 `debug` 并更新目录，或实现改 `info` | 目录级别 = 实现级别 |
| P2 | platoon | `lifecycle.*` 与 `process.*` 不一致 | 新增 `process.start/stop` 别名，旧名保留一个 minor | 跨项目查询 `process.*` 能命中 |
| P2 | certwarden | `.done`/`.end`、HTTP 错误级别未文档化 | 在接入文档固定“HTTP 请求用 `.end`，操作完成用 `.done`”；补状态码→级别表 | 文档与实现一致 |
| P2 | tracekit | 矩阵只覆盖基线事件 | 分支刷新时同步 `testdata/wt-coverage.json` 的 head/类别/扩展事件 | `TestWTCoverageMatrix` 与 `verify-wt-coverage.py` 通过 |
| P2 | 五项目 | 重命名会破坏历史查询 | 统一采用“双写一个 minor + 文档标注 deprecated”的迁移方式 | 旧查询仍可用；新查询用新词表 |

推荐顺序：先补 tracekit 词表文档（P1），再改各项目的**新事件**；历史事件
通过别名/双写过渡。不要在没有兼容窗口的情况下直接改已发布事件名。

## 7. 复现与证据

### 7.1 快照

```bash
rm -rf /tmp/t34-audit && mkdir -p /tmp/t34-audit
for r in platoon tun-cake agent-runtime fwdstack certwarden; do
  mkdir -p "/tmp/t34-audit/$r"
  git -C "/home/appen/repos/$r" archive wt-tracekit | tar -x -C "/tmp/t34-audit/$r"
done
```

### 7.2 覆盖与目录

```bash
cd /home/appen/repos/tracekit-t34-consistency
python3 scripts/verify-wt-coverage.py --strict-head
go test -run 'TestWTCoverageMatrix|TestEventCatalog' -count=1 .
```

本次输出（摘要）：

```text
PASS platoon: categories=A,B,E (3) head=e5ca859 catalog=7/7
PASS tun-cake: categories=A,C,E (3) head=9d36a3b catalog=5/7
PASS agent-runtime: categories=A,B,C,D,E (5) head=cfcde1a catalog=5/6
PASS fwdstack: categories=A,B,D,E (4) head=de62409 catalog=5/7
PASS certwarden: categories=A,B,D,E (4) head=7e1e28a catalog=4/7
verify-wt-coverage: checked=5 skipped=0 failed=0 (matrix 2026-12-13)
```

### 7.3 项目 tracing 测试

```bash
# platoon
cd /tmp/t34-audit/platoon
PYTHONPATH=src /home/appen/repos/platoon/.venv/bin/python \
  -m pytest tests/e2e/test_tracing.py -q
# 6 passed

# tun-cake
cd /tmp/t34-audit/tun-cake
GOWORK=off go test ./internal/trace ./internal/engine \
  -run 'TestKitObserverEmitsCategories|TestTracekitEngineSmoke' -count=1

# fwdstack
cd /tmp/t34-audit/fwdstack
GOWORK=off go test ./internal/trace ./internal/udp ./internal/icmp ./internal/route \
  -run 'Trace|Tracekit' -count=1

# agent-runtime（go.mod 仍 replace ../tracekit，快照旁放 symlink）
ln -sfn /home/appen/repos/tracekit-t34-consistency /tmp/t34-audit/tracekit
cd /tmp/t34-audit/agent-runtime
GOWORK=off go test ./internal/tracing ./internal/session ./internal/tools \
  ./internal/provider/openai ./internal/engine -run 'Trace|Tracing' -count=1

# certwarden
cd /tmp/t34-audit/certwarden
GOWORK=off GOTOOLCHAIN=auto go test ./internal/tracing ./internal/api \
  ./internal/certrepo ./internal/acme ./internal/backup ./cmd/warden-server \
  -run 'Trace|Tracing' -count=1
```

### 7.4 事件名提取

```bash
# Go：优先看 tracing 调用点，而不是所有字符串
for r in tun-cake agent-runtime fwdstack certwarden; do
  git -C "/home/appen/repos/$r" grep -n \
    -E 'tracing\.(Event|Emit|EmitError)|EmitRoot|EmitSpan' \
    wt-tracekit -- '*.go' ':!*_test.go'
done

# Python：看 tracing.emit / _emit 的调用点
git -C /home/appen/repos/platoon grep -n \
  -E 'trace_emit|_emit\(|tracer\.emit' wt-tracekit -- 'src/platoon/*.py'
```

注意：源码里的事件名字面量还包括 span 名、配置键、audit Action 和文件名
（例如 agent-runtime 的 `api.request` 分支上只是 Action），统计时必须按调用
上下文过滤；`scripts/verify-wt-coverage.py` 的字面量扫描只适合做覆盖复核，
不能直接当作完整事件词表。
