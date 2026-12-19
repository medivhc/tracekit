# 五项目接入指南 v2

> 适用版本：**tracekit v0.5.0**（2026-12-14 发布候选）
> 覆盖：platoon · tun-cake · agent-runtime · fwdstack · certwarden
> 依据：五个项目的 `wt-tracekit` 分支实际代码与测试（T-11 回归巡检）
> 前置阅读：[README](../README.md)、[DESIGN](DESIGN.md)、[SDK](../sdk/README.md)

v2 在 v1「怎么初始化」的基础上，补齐五项目各自的**真实接入方式、事件集、
查询命令和验收清单**。本文不再描述设计稿：每个项目都注明实现文件、测试
用例与截至巡检时的合并状态。

> 想直接动手：每个项目另有一份 10 分钟、可复制可跑的接入指南，见
> [`docs/adoption/`](adoption/README.md)。指南中的代码片段由
> `example/adoption/` 下的真实程序生成，并由 `example/adoption/guide_test.go`
> 逐字校验、实际运行。

---

## 1. 实测摘要

| 项目 | 接入方式 | 默认输出 | 关键事件类别 | 测试证据 | 巡检状态 |
| --- | --- | --- | --- | --- | --- |
| platoon | Python embed SDK（vendored） | 关闭；`PLATOON_TRACE=on` 时 `<record-dir>/trace/` | pipeline / dispatch / acceptance / lifecycle | `tests/e2e/test_tracing.py` | 已合入 main |
| tun-cake | Go 核心库（vendored `third_party/tracekit`） | `./out` | session / queue / drop / ack / flow | `internal/trace/kit_test.go`、`internal/engine/wt_test.go` | 已合入 main |
| agent-runtime | Go module（`replace` 到 github v0.5.0） | `./out` | session / turn / tool / provider / process | `internal/*/…trace_test.go` | 已合入 main |
| fwdstack | Go module | `./out/trace.ndjson` 的父目录 | route / udp / icmp / lifecycle | `internal/trace/tracekit_test.go` | 已合入 main；daemon 模式已接 tracer |
| certwarden | Go module | `./out` | acme / cert / bundle / backup / http | `internal/tracing/tracing_test.go` 及包内测试 | 已合入 main |

结论：

- **5 个项目都有真实埋点与 NDJSON 断言**，不再是 T-07 时的 0/1 个。
- **4 个项目已完成进程级接线**（tun-cake、agent-runtime、fwdstack、certwarden）。
- **platoon** 是 Python 项目，使用 Python SDK；默认关闭，需 `PLATOON_TRACE_DIR`
  或 `PLATOON_TRACE=on` 开启。
- **fwdstack** 的 route/udp/icmp 包已接线；`cmd/fwdstack` 的 daemon 模式已在
  配置 `trace: true` 时通过 `daemon.go` 的 `runDataplane` 调用 `trace.New`，
  `-check-config`/`-print-config` 仍只做配置校验，转发管线尚未组装。
- **platoon / agent-runtime** 的 `wt-tracekit` 均已合入各自 main，下文查询
  命令对 main 版本成立；T-45 回访确认差距只剩依赖版本（platoon vendored
  0.2.0、tun-cake vendored 0.3.0、fwdstack v0.1.0、certwarden v0.1.0；
  agent-runtime 已升到 v0.5.0），详见 [T-45 采纳回访](t45-adoption-parity.md)。

---

## 2. 通用约定

### 2.1 目录布局

推荐仍然是“一个项目一个子目录”，这样 `tracekit tail --project` 可以直接工作：

```text
/var/log/tracekit/
├── platoon/          # PLATOON_TRACE_DIR
├── tun-cake/         # -trace-dir
├── agent-runtime/    # AGENT_TRACE_DIR
├── fwdstack/         # config TracePath 的父目录
└── certwarden/       # CERTWARDEN_TRACE_DIR
```

注意各项目默认值不同：

| 项目 | 默认目录 | 如何改到 `<trace-root>/<project>` |
| --- | --- | --- |
| platoon | 关闭 | `PLATOON_TRACE_DIR=/var/log/tracekit/platoon` |
| tun-cake | `./out` | `-trace-dir /var/log/tracekit/tun-cake` |
| agent-runtime | `./out` | `AGENT_TRACE_DIR=/var/log/tracekit/agent-runtime` |
| fwdstack | `./out/trace.ndjson` 的父目录 `./out` | 配置 `TracePath`，或直接放 `./out/fwdstack` |
| certwarden | `./out` | `CERTWARDEN_TRACE_DIR=/var/log/tracekit/certwarden` |

### 2.2 初始化方式（按项目实际封装）

不要假设五个项目都直接调用 `tracekitx.InitFromEnv`；它们各自有薄封装：

| 项目 | 入口 |
| --- | --- |
| platoon | `platoon.tracing.configure()` / `api.configure_tracing(dir, service=...)`（默认 no-op） |
| tun-cake | `initTrace(dir, level)` → `tracekit.Init(Config{...})` |
| agent-runtime | `tracing.Init(tracing.FromEnv())` |
| fwdstack | `trace.New(trace.Config{Path: ..., Component: ...})` |
| certwarden | `tracing.InitFromEnv()` / `tracing.Init(cfg)` |

共性：

- 初始化只做一次，返回的 runtime/tracer 显式传递，不依赖业务全局变量。
- `Close()` 负责 drain ring、flush、写 `trace.stop`；进程退出路径必须调用。
- 目录为空/`-` 时通常只保留内存 ring；关闭后 emit 计入 `rejected`，不阻塞业务。

### 2.3 埋点规则

1. **事件名**：`<category>.<action>`，全小写、稳定、低基数；id/路径/错误文本放 `kv`。
2. **至少三类**：模块边界、错误路径、状态迁移或外部调用耗时。
3. **级别**：热路径逐包/逐项用 `debug`/`trace` 并采样；里程碑用 `info`；
   丢弃/降级/重试用 `warn`；失败用 `error`。
4. **kv**：耗时用 `Dur("dur", ...)`（落盘为整数纳秒）；错误用 `EmitError`
   自动附加截断后的 `error`；状态迁移用 `from/to`；禁止密钥、token、私钥、
   完整凭据和用户敏感数据。
5. **span**：请求/任务入口 `Start`，跨包传 `context`；tun-cake 的包路径用
   预构造 `Field` 数组避免热路径分配。

### 2.4 查询与排障

```bash
# 跟随某个项目的 warn/error（要求 <dir>/<project>/*.ndjson）
tracekit tail --dir /var/log/tracekit --project fwdstack --level warn --json

# 多项目
tracekit tail --dir /var/log/tracekit --project tun-cake,agent-runtime --level error

# 静态查询
tracekit query --dir /var/log/tracekit/tun-cake --event 'queue.*' --level warn
tracekit stats --dir /var/log/tracekit/certwarden --by event --top 20

# 聚合延迟（v0.2）
tracekit query --dir /var/log/tracekit/certwarden --event 'acme.issue.done' \
  --agg p95 --agg-field dur
```

`--project` 只跟随 `<dir>/<project>/*.ndjson`，拒绝 `.`、`..` 和路径分隔符；
`--json` 在事件顶层加 `"project"`。

### 2.5 通用验收

- Go 项目：`go build ./... && go vet ./... && go test ./...`；
  Python 项目：`PYTHONPATH=src .venv/bin/python -m pytest -q`。
- 至少一个 smoke test：触发关键路径 → `Close/close()` → 读取 NDJSON，
  断言预期事件名、非零 trace id、trace/span 关联。
- 至少三类关键事件，且生产入口真的初始化 tracer（包级接线不算完成）。
- 敏感字段审查：无 token/私钥/凭据/full payload。
- 生产目录符合 `<trace-root>/<project>`，`tracekit tail --project <name>` 可用。

---

## 3. platoon（Python）

**实现**：`wt-tracekit`（`625ae7d`）· 已合入 main
**角色**：任务编排 / worker 池。重点是可解释的派工与验收闭环。

### 接入位置

- `src/platoon/tracing.py`：进程级 tracer 生命周期、stage/emit 封装；默认 no-op。
- `src/platoon/org.py`、`actions.py`、`agent.py`：submit / dispatch / acceptance /
  agent.turn 埋点。
- `src/platoon/api.py`、`cli.py`：`configure_tracing` / `shutdown_tracing`。
- SDK 以 vendored fallback 放在 `src/platoon/_vendor/tracekit_embed/`；若已安装
  `tracekit_embed` 则优先使用安装版。

### 配置

```bash
PLATOON_TRACE_DIR=/var/log/tracekit/platoon \
PLATOON_TRACE_LEVEL=info \
platoon run org.yaml --script turns.yaml --submit "交付登录功能" --to pm
```

| 变量 | 含义 |
| --- | --- |
| `PLATOON_TRACE_DIR` | 分段目录；未设置时默认关闭 |
| `PLATOON_TRACE_PATH` | NDJSON 路径（取父目录），与 `_DIR` 二选一 |
| `PLATOON_TRACE=off` | 显式关闭（`0/false/no/disabled` 同义） |
| `PLATOON_TRACE_LEVEL` | `trace/debug/info/warn/error/fatal` |
| `PLATOON_TRACE_CAPACITY` / `_SEGMENT_BYTES` / `_FLUSH` | ring、分段、刷盘 |
| `PLATOON_TRACE_SERVICE` | service 名，默认 `platoon` |

代码内也可 `api.configure_tracing(directory=..., service=...)`，
退出时 `api.shutdown_tracing()`（幂等）。

### 事件集（实测）

| 类别 | 事件 | 级别 | 常用 kv |
| --- | --- | --- | --- |
| pipeline 阶段 | `pipeline.stage.start` / `.end` | info | `stage`, `task`, `role`, `to`, `dur` |
| 派工 | `task.dispatch` | info | `task`, `parent`, `source`, `target`, `goal_len` |
| 验收 | `acceptance.result` | info/warn | `task`, `result`, `by`, `rejections`, `next_state`, `reason` |
| 生命周期 | `lifecycle.start` / `.stop` | info | `service`, `version`, `pid` |

`stage` 取值：`submit`、`dispatch`、`acceptance`、`agent.turn`。被拒绝的
`acceptance.result` 为 `warn`。

### 测试

```bash
pytest tests/e2e/test_tracing.py -q
```

`test_tracing_emits_stage_dispatch_and_acceptance_events` 跑完整任务闭环，
断言三类事件、stage 集合、dispatch 的 source/target、accept/reject 结果、
所有事件共享同一 trace 且 span 非零。`test_tracing_honours_env_service_and_level`
验证 `PLATOON_TRACE_SERVICE` 与 `PLATOON_TRACE_LEVEL`。

### 排障

```bash
# §3 片段写到 ./out；生产换成 <trace-root>/platoon
tracekit stats --dir ./out --by event --top 20
tracekit query --dir ./out --event 'pipeline.stage.*'
tracekit query --dir ./out --event 'acceptance.result' --kv 'result=rejected'
tracekit tail --dir ./out --project platoon --level warn --json
```

**缺口**：默认关闭；既不给目录也不设 `PLATOON_TRACE=on` 时不会产生任何文件
（只设 `on` 时写到 `<record-dir>/trace/`）。

---

## 4. tun-cake（Go）

**实现**：`wt-tracekit`（`9d36a3b`）· 已合入 main
**角色**：数据面队列 / ECN / shaper。**热路径零分配是硬要求**。

### 接入位置

- `third_party/tracekit/`：vendored 核心库。
- `internal/trace/kit.go`：`KitObserver` 把 engine 事件映射为 tracekit 事件；
  固定大小 `Field` 数组，热路径不建 map、不拼字符串。
- `internal/trace/trace.go`：`Tracer`/`Span`/`Level` 薄封装。
- `cmd/tun-cake/main.go`：`-trace-dir`（默认 `./out`）、`-trace-level`（默认
  `info`）；创建 `tun-cake.session` 根 span，关闭时 `session.stop` + `tr.Close()`。

### 事件集（实测）

| 类别 | 事件 |
| --- | --- |
| 会话 / 生命周期 | `session.start`、`session.stop`、`session.error`、`engine.error`、`runner.error` |
| 队列 / 背压 | `queue.enqueue`、`queue.dequeue`、`queue.drop`、`queue.mark`、`queue.empty` |
| 流 / 选择 | `flow.new`、`flow.close`、`ack.filter`、`tin.select` |

`queue.drop` 为 `warn` 且带 `reason`（congested/blue/overlimit/ack_filter）；
`queue.dequeue` 带 `sojourn`（`Dur`）。所有 engine 事件挂在 session span，
共享 trace id。

### 测试

```bash
go test ./internal/trace ./internal/engine -run 'Trace|Kit' -count=1
```

- `TestKitObserverEmitsCategories`：9 个事件名、共享 trace、drop 级别与字段。
- `TestTracekitEngineSmoke`：真实 Enqueue/Dequeue 产生 NDJSON，校验 trace id。

### 排障

```bash
sudo ./tun-cake -run -tun cake0 -rate 100000000 -trace-dir ./out
tracekit query --dir ./out --event 'queue.*' --level warn
tracekit stats --dir ./out --by event --top 10
```

---

## 5. agent-runtime（Go）

**实现**：`wt-tracekit`（`032d9ec`）· 已合入 main
**角色**：会话、工具调用、provider 调用；当前 main 的依赖已是
`require medivhc/tracekit v0.5.0` + `replace` 到
`github.com/medivhc/tracekit v0.5.0`，独立 clone 可以构建（保留 `replace`）。

### 接入位置

- `internal/tracing/tracing.go`：nil-safe facade；`Init/FromEnv/Event/Start/EmitError`。
- `cmd/agent-runtime/main.go`：启动时 `tracing.Init(tracing.FromEnv())`，
  写 `process.start`；同一个 defer 链先 emit `process.stop` 再 `tracing.Close()`。
- `internal/session`、`internal/tools`、`internal/provider/openai`：生命周期与
  外部调用埋点。

### 配置

| 变量 | 默认 | 含义 |
| --- | --- | --- |
| `AGENT_TRACE` | on | `off`/`false`/`0`/`no` 关闭 |
| `AGENT_TRACE_DIR` | `./out` | NDJSON 分段目录 |
| `AGENT_TRACE_LEVEL` | `info` | 最小级别 |
| `AGENT_TRACE_CAPACITY` | `65536` | ring 容量（向上取 2 的幂） |

注意前缀是 `AGENT_TRACE*`，不是 `AGENT_RUNTIME_*`。

### 事件集（实测）

| 类别 | 事件 |
| --- | --- |
| 进程 | `process.start` |
| 会话 / turn | `session.create`、`session.status`、`session.cancel`、`session.recover`、`turn.enqueue`、`turn.claim`、`turn.finish`（各自带 `.failed` 变体） |
| 工具 | `tool.call`、`tool.result`、`tool.error`、`tool.denied`、`tool.cancelled` |
| Provider | `provider.request`、`provider.retry`、`provider.response`、`provider.error` |

完整字段见项目内 `docs/tracing.md`。session → tool → provider 通过 context
共享 trace id。

### 测试

```bash
go test ./internal/tracing ./internal/session ./internal/tools \
  ./internal/provider/openai -count=1
```

覆盖 sink/span 传播/env/no-op，以及 session、tool 成功/拒绝、provider 流式与
非流式请求。

### 排障

```bash
AGENT_TRACE_DIR=/var/log/agent-runtime ./agent-runtime serve
tracekit query --dir /var/log/agent-runtime --event 'tool.*'
tracekit query --dir /var/log/agent-runtime --event 'provider.response' \
  --agg p95 --agg-field dur
```

**现状**：依赖已是 v0.5.0；`process.start` 与 `process.stop` 均已接线。
`testdata/wt-coverage.json` 分类基线里的 `session.end`、`provider.first_delta`
在当前 main 已被后续重构替换（旧基线记录在 `wt-tracekit` 提交 `cfcde1a` 上），
留待下一次覆盖矩阵刷新。

---

## 6. fwdstack（Go）

**实现**：`wt-tracekit`（`de62409`）· 已合入 main
**角色**：转发数据面。route/udp/icmp 包已接线；`cmd/fwdstack` 的 daemon 模式
在配置 `trace: true` 时初始化 tracer，`-check-config`/`-print-config` 仍只做
配置校验。

### 接入位置

- `internal/trace/tracekit.go`：`Tracer` 封装、进程根 span、nil-safe helpers。
- `internal/trace/trace.go`：事件与 observer 类型。
- `internal/config`：`Trace bool`、`TracePath`（默认 `./out/trace.ndjson`）。
- `cmd/fwdstack/daemon.go`：`runDataplane` 进程级生命周期，emit
  `dataplane.start/stop`、`iface.open/close` 并复用 `route.add`/`route.invalid`。
- `internal/route`、`internal/udp`、`internal/icmp`：包级埋点。

### 事件集（实测）

| 类别 | 事件 |
| --- | --- |
| 生命周期 | `trace.start`、`trace.stop`、`dataplane.start`、`dataplane.stop`、`iface.open/close`、`udp.mux.open/close`、`udp.endpoint.bind/close` |
| 路由 | `route.add`、`route.remove`、`route.replace`、`route.invalid`、`route.lookup_miss` |
| UDP | `udp.deliver`、`udp.write`、`udp.deliver.error`、`udp.write.error`、`udp.unbound` |
| ICMP | `icmp.echo`、`icmp.error`、`icmp.error_suppressed`、`icmp.rate_limited`、`icmp.tx_error` |

路径配置语义：空 → `./out/trace.ndjson`；`-` → 仅内存；目录 → 写入该目录；
`*.ndjson` → 取父目录（tracekit 只写不可变分段，不原地追加）。

### 测试

```bash
go test ./internal/trace ./internal/route ./internal/udp ./internal/icmp -count=1
```

`internal/trace/tracekit_test.go` 覆盖 trace context、memory-only、目录配置、
legacy `Observe` 与 nil tracer。

### 排障

```bash
tracekit query --dir ./out --event 'udp.*' --level warn
tracekit stats --dir ./out --by event --top 20
jq 'select(.event == "udp.deliver")' ./out/*.ndjson
```

**现状**：`cmd/fwdstack` 的 daemon 模式已通过 `daemon.go` 的 `runDataplane`
初始化 tracer 并 emit `dataplane.start/stop`；只有配置 `trace: true` 时才写盘，
`-check-config`/`-print-config` 仍不初始化 tracer，数据面转发管线尚未组装。
依赖仍是 v0.1.0，建议升 v0.5.0。

---

## 7. certwarden（Go）

**实现**：`wt-tracekit`（`7e1e28a`）· 已合入 main
**角色**：证书签发/分发/续期/重载，控制面 + HTTP 管理接口。

### 接入位置

- `internal/tracing/tracing.go`：`InitFromEnv`、`Runtime`、`Start/End/Emit/
  EmitError`、HTTP middleware。
- `cmd/warden-server`、`cmd/warden-agent`：`process.start/stop`。
- `internal/acme`、`internal/certrepo`、`internal/backup`、`internal/api`：业务埋点。

### 配置

| 变量 | 默认 | 含义 |
| --- | --- | --- |
| `CERTWARDEN_TRACE` | on | `off` 显式关闭（返回 no-op runtime） |
| `CERTWARDEN_TRACE_DIR` | `./out` | 分段目录（优先） |
| `CERTWARDEN_TRACE_PATH` | — | NDJSON 路径，取父目录 |
| `CERTWARDEN_TRACE_LEVEL` | `info` | 最小级别 |
| `CERTWARDEN_TRACE_CAPACITY` | 默认 | ring 容量 |

### 事件集（实测）

| 类别 | 事件 |
| --- | --- |
| 进程 | `process.start`、`process.stop` |
| ACME | `acme.account.ensure.start/done/error`、`acme.issue.*`、`acme.obtain.*`、`acme.revoke.*` |
| 证书仓库 | `cert.save.*`、`cert.gc.*`、`bundle.build.*` |
| 备份 | `backup.create.*`、`backup.snapshot.*` |
| 管理接口 | `http.request.start/end/panic` |

中间件自动记录 method/path/remote、status/bytes/dur；4xx 为 warn，5xx 为
error，panic 先记录再重新抛出。响应头带 `X-Trace-ID`。

### 测试

```bash
go test ./internal/tracing ./internal/acme ./internal/certrepo \
  ./internal/backup ./internal/api ./cmd/warden-server -count=1
```

覆盖 span→NDJSON trace id、`EmitError` 字段、middleware 生命周期/panic、env
目录、禁用 no-op，以及 acme/certrepo/backup/api 的实际事件断言。

### 排障

```bash
tracekit tail --dir /var/log/tracekit --project certwarden --level warn --json
tracekit query --dir /var/log/tracekit/certwarden --event 'acme.*' --level error
tracekit stats --dir /var/log/tracekit/certwarden --by event --top 20
```

---

## 8. CI smoke test 模板

```go
func TestTraceSmoke(t *testing.T) {
    dir := t.TempDir()
    rt, err := tracekitx.Init(tracekitx.Config{
        Dir: dir, Service: "tun-cake", Capacity: 4096,
    })
    if err != nil {
        t.Fatal(err)
    }
    defer rt.Close()

    // 触发一条关键路径：入队后立即触发一次丢弃。
    q := newTestQueue(1)
    q.Enqueue(1)
    q.Enqueue(2) // 满，产生 queue.drop

    if err := rt.Flush(); err != nil {
        t.Fatal(err)
    }
    evs, err := tracekit.Query(tracekit.QueryFilter{
        Dir: dir, Event: "queue.drop", MinLevel: &[]tracekit.Level{tracekit.LevelWarn}[0],
    })
    if err != nil {
        t.Fatal(err)
    }
    if len(evs) != 1 || evs[0].TraceID == 0 {
        t.Fatalf("queue.drop = %+v", evs)
    }
}
```

Python 项目同理：`Tracer(Config(dir=tmp))` → 跑最小流程 → `tracer.close()` →
读取 `*.ndjson` 并断言事件名与 trace id。

---

## 9. 已知差异与后续

| 项 | 现状 | 建议 |
| --- | --- | --- |
| platoon 默认目录 | `PLATOON_TRACE=on` 且未给目录时写 `<record-dir>/trace/`，不是 `./out` | 生产显式设 `PLATOON_TRACE_DIR` 并链到 `docs/TRACING.md` |
| agent-runtime 依赖 | 已合入 main；依赖已是 v0.5.0，`process.stop` 已接线 | 保持 `replace`；下一次覆盖矩阵刷新时同步分类基线 |
| fwdstack CLI | `cmd/fwdstack` daemon 模式已接 `trace.New`（`trace: true`）；依赖仍 v0.1.0 | 升 `require medivhc/tracekit v0.5.0`；转发管线仍待组装 |
| 默认目录不一致 | platoon 默认关闭；其余默认 `./out` | 生产统一指向 `<trace-root>/<project>` 后使用 `--project` |
| 事件名与本文 | 本文按代码实测；后续新增事件需同步更新 | 改事件名视为契约变更，更新项目 test + 本表 |
