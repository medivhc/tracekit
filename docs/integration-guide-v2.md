# 五项目接入指南 v2

> 适用版本：**tracekit v0.2.0**（2026-12-12）
> 覆盖：platoon · tun-cake · agent-runtime · fwdstack · certwarden
> 前置阅读：[README](../README.md)、[DESIGN](DESIGN.md)、[SDK](../sdk/README.md)

v2 在 v1「怎么初始化」的基础上，补齐五项目各自的**推荐事件集、埋点位置、
查询命令和验收清单**，并统一了 **project 目录约定**，使 `tracekit tail --project`
可以直接按项目排障。

---

## 1. v2 变更摘要

| 变更 | 说明 |
| --- | --- |
| project 目录约定 | 每个项目写到 `<trace-root>/<project>/*.ndjson`，例如 `/var/log/tracekit/fwdstack/` |
| `tail --project` | 只跟随指定项目目录，支持逗号分隔/重复参数；默认根目录 `./out` |
| `tail --json` | 输出规范化 JSON，并带 `"project"` 归属；默认仍输出原始 NDJSON 行 |
| `tail --level` | 与 `query/stats` 相同的最小级别过滤，可与 `--project/--json` 组合 |
| 版本入口 | `tracekit version` 输出 `tracekit 0.2.0` |
| 最小 SDK | `tracekitx.New(service, dir)`，两参数即可接入 |

---

## 2. 通用接入（所有项目共用）

### 2.1 目录与配置

```text
/var/log/tracekit/
├── platoon/
│   └── tracekit-<startns>-000000.ndjson
├── tun-cake/
├── agent-runtime/
├── fwdstack/
└── certwarden/
```

- 每个项目一个子目录；目录名就是 `--project` 的取值。
- 单段默认 8 MiB 自动轮转；保留/清理交给外部 logrotate 或定时任务。
- 环境变量前缀：

| 项目 | 目录名 / service | 环境变量前缀 |
| --- | --- | --- |
| platoon | `platoon` | `PLATOON` |
| tun-cake | `tun-cake` | `TUNCAKE` |
| agent-runtime | `agent-runtime` | `AGENT_RUNTIME` |
| fwdstack | `fwdstack` | `FWDSTACK` |
| certwarden | `certwarden` | `CERTWARDEN` |

### 2.2 初始化（Go 服务）

```go
rt, err := tracekitx.InitFromEnv("FWDSTACK", "fwdstack")
if err != nil {
    return fmt.Errorf("tracekit: %w", err)
}
defer rt.Close()
```

```bash
FWDSTACK_TRACE_DIR=/var/log/tracekit/fwdstack \
FWDSTACK_TRACE_LEVEL=info \
FWDSTACK_TRACE_CAPACITY=65536 \
FWDSTACK_TRACE_SERVICE=fwdstack \
./fwdstack
```

- `InitFromEnv` 会自动创建根 span，并发出 `trace.start`（含 `service/dir/persist`）。
- 进程内只初始化一次；库代码通过 `rt` 显式传递，不依赖全局状态。
- 关闭时 `Close()` 会 flush 并写入 `trace.stop`；检查返回值。

### 2.3 埋点规则（与 README 一致）

1. **事件名**：`<category>.<action>`，全小写、稳定、低基数；id/路径/错误文本放 `kv`。
2. **至少三类**：模块边界、错误路径、状态迁移或外部调用耗时。
3. **级别**：热路径逐包/逐项用 `debug`/`trace` 并采样；状态迁移/任务里程碑用 `info`；
   丢弃/降级/重试用 `warn`；失败用 `error`。
4. **kv**：耗时用 `Dur("dur", ...)`；错误用 `EmitError`（自动附加脱敏后的
   `error`，需要稳定类别时另加 `err`）；状态迁移用 `from/to`；
   禁止密钥、token、私钥、完整凭据和用户敏感数据。
5. **span**：请求/任务入口 `Start`，跨包传 `context`；业务事件用 `EmitContext`/`EmitSpan`，
   保证 trace/span 可聚合。

### 2.4 查询与排障（project 感知）

```bash
# 跟随某个项目的 warn/error
tracekit tail --dir /var/log/tracekit --project fwdstack --level warn --json

# 多个项目一起看
tracekit tail --dir /var/log/tracekit --project tun-cake,agent-runtime --level error

# 静态查询仍按项目目录进行
tracekit query --dir /var/log/tracekit/tun-cake --event 'queue.*' --level warn
tracekit stats --dir /var/log/tracekit/fwdstack --by event --top 20
```

`--project` 只跟随 `<dir>/<project>/*.ndjson`，并拒绝 `.`、`..` 和带路径分隔符的名字；
`--json` 会在事件顶层加 `"project"`，方便管道聚合。

### 2.5 通用验收（GT）

- 项目 CI：`go vet ./... && go test ./...`。
- 至少一个 `TraceSmoke` 测试：触发关键路径后断言预期事件出现。
- 至少三类事件：模块边界、错误路径、状态迁移/外部调用。
- 生产配置写入项目子目录，`tracekit tail --project <name>` 可用。
- 敏感字段审查通过（无 token/私钥/凭据）。

---

## 3. platoon

**角色**：任务编排/worker 池。重点是可解释的任务流转与合并结果。

### 接入位置

- 进程入口：`InitFromEnv("PLATOON", "platoon")`。
- worker 循环：每个 worker 一个子 span，任务接受/重试/合并各一条事件。
- 合并与验收：记录输入规模、耗时、冲突/回滚原因。

### 推荐事件集

| 事件 | 级别 | 常用 kv | 触发点 |
| --- | --- | --- | --- |
| `lifecycle.start` / `lifecycle.stop` | info | `version`, `pid` | 进程启动/退出 |
| `worker.start` / `worker.stop` | info | `worker`, `pool` | worker 生命周期 |
| `queue.enqueue` / `queue.dequeue` | debug | `queue`, `len` | 任务入队/出队 |
| `task.accept` | info | `task`, `worker`, `queue` | worker 接受任务 |
| `task.reject` | warn | `task`, `reason` | 校验失败/不可执行 |
| `task.retry` | warn | `task`, `attempt`, `err` | 重试调度 |
| `task.merge` | info | `branch`, `files`, `dur` | 合并完成 |
| `state.transition` | info | `from`, `to`, `task` | 任务状态机 |
| `ext.call` / `ext.error` | info/error | `target`, `op`, `dur`, `err` | 外部依赖（仓库/CI） |

### 示例

```go
ctx, span := rt.Start(ctx, "worker.task")
defer rt.EndContext(ctx)

rt.EmitContext(ctx, tracekitx.LevelInfo, "task.accept",
    tracekitx.Str("task", taskID),
    tracekitx.Int("worker", int64(w.ID)),
)
start := time.Now()
if err := runTask(ctx, task); err != nil {
    rt.EmitError(ctx, "task.retry", err,
        tracekitx.Str("task", taskID),
        tracekitx.Int("attempt", int64(try)),
        tracekitx.Dur("dur", time.Since(start)),
    )
}
```

### 排障

```bash
tracekit tail --dir /var/log/tracekit --project platoon --level warn --json
tracekit query --dir /var/log/tracekit/platoon --event 'task.*' --kv 'attempt>=2'
```

---

## 4. tun-cake

**角色**：数据面队列/ECN/shaper。**热路径零分配是硬要求**。

### 接入位置

- Enqueue/Dequeue、drop、ECN 标记、shaper 限速。
- 每个队列预构造静态 `Field`，循环内不拼字符串、不 `fmt.Sprintf`、不建 map。
- 逐包事件默认 `debug` 并采样；`warn/error` 始终保留。

### 推荐事件集

| 事件 | 级别 | 常用 kv | 触发点 |
| --- | --- | --- | --- |
| `lifecycle.start` / `lifecycle.reload` | info | `version`, `config_hash` | 启动/热加载 |
| `queue.enqueue` / `queue.dequeue` | debug | `queue`, `len` | 队列进出 |
| `queue.drop` | warn | `queue`, `reason`, `len` | 背压/超限丢弃 |
| `queue.full` | warn | `queue`, `cap` | 队列满 |
| `net.ecn` | debug | `ifindex`, `code` | ECN 标记/CE |
| `net.retransmit` | warn | `peer`, `ifindex` | 重传 |
| `shaper.throttle` | debug | `queue`, `rate` | 限速生效 |
| `policy.match` / `policy.reject` | debug/warn | `rule`, `action` | 策略命中/拒绝 |
| `ext.error` | error | `op`, `err` | 外部依赖失败 |

### 示例（零分配）

```go
var (
    fQueueInbound = tracekitx.Str("queue", "inbound")
    fReasonDrop   = tracekitx.Str("reason", "backpressure")
)

func (q *Queue) enqueue(span tracekitx.Span, n int) {
    if q.full() {
        rt.EmitSpan(span, tracekitx.LevelWarn, "queue.drop",
            fQueueInbound, fReasonDrop, tracekitx.Int("len", int64(n)))
        return
    }
    rt.EmitSpan(span, tracekitx.LevelDebug, "queue.enqueue",
        fQueueInbound, tracekitx.Int("len", int64(n)))
}
```

### 硬要求

- `BenchmarkEmit` 级别：`< 200ns`、`0 allocs/op`。
- 逐包路径禁止 `Info`；必须采样，采样率通过配置项暴露并写进 `lifecycle.start`。
- 不在包处理路径解析事件名/拼接 kv。

### 排障

```bash
tracekit tail --dir /var/log/tracekit --project tun-cake --level warn --json
tracekit stats --dir /var/log/tracekit/tun-cake --by event --top 20
```

---

## 5. agent-runtime

**角色**：会话、工具调用、凭据 lease 审计。重点是与 audit 哈希链衔接。

### 接入位置

- 会话开始/结束、工具调用、lease 获取/续期/撤销/校验。
- 审计事件只记录**引用**（`audit_id`、lease id、哈希前缀），不记录凭据本身。

### 推荐事件集

| 事件 | 级别 | 常用 kv | 触发点 |
| --- | --- | --- | --- |
| `lifecycle.start` / `lifecycle.stop` | info | `version` | 进程生命周期 |
| `session.start` / `session.end` | info | `session`, `agent` | 会话边界 |
| `ext.call` / `ext.error` | info/error | `target`, `tool`, `dur`, `err` | 工具/模型调用 |
| `auth.lease` | info | `subject`, `lease_id`, `ttl` | 获取凭据 lease |
| `auth.renew` / `auth.revoke` | info | `lease_id`, `ttl` | 续期/撤销 |
| `auth.verify` | warn | `subject`, `result` | 校验失败/拒绝 |
| `policy.match` / `policy.reject` | info/warn | `rule`, `action`, `reason` | 工具/模型策略 |
| `audit.link` | info | `audit_id`, `prev_hash`, `subject` | 与 audit 哈希链关联 |
| `state.transition` | info | `from`, `to`, `session` | 会话状态机 |

### 示例

```go
ctx, span := rt.Start(ctx, "tool.call")
defer rt.EndContext(ctx)

start := time.Now()
out, err := tool.Run(ctx, req)
if err != nil {
    rt.EmitError(ctx, "ext.error", err,
        tracekitx.Str("target", "tool"),
        tracekitx.Str("tool", req.Name),
        tracekitx.Dur("dur", time.Since(start)),
    )
} else {
    rt.EmitContext(ctx, tracekitx.LevelInfo, "ext.call",
        tracekitx.Str("target", "tool"),
        tracekitx.Str("tool", req.Name),
        tracekitx.Dur("dur", time.Since(start)),
    )
}
rt.EmitContext(ctx, tracekitx.LevelInfo, "audit.link",
    tracekitx.Str("audit_id", auditID),
    tracekitx.Str("prev_hash", prevHashPrefix),
    tracekitx.Str("subject", subject),
)
```

### 红线

- 禁止 `token`、`api_key`、证书私钥、完整凭据、用户敏感数据。
- 错误消息如必须记录，使用 `err` 稳定类别 + `EmitError` 截断后的 `error`，并脱敏。
- `prev_hash` 只放前缀或摘要，不放完整审计内容。

### 排障

```bash
tracekit tail --dir /var/log/tracekit --project agent-runtime --event 'auth.*' --level warn --json
tracekit query --dir /var/log/tracekit/agent-runtime --event 'audit.*' --kv 'subject=alice'
```

---

## 6. fwdstack

**角色**：转发数据面。包级采样 trace、conntrack 建删、NAT 映射。

### 接入位置

- 启动/重载、连接接受/关闭、conntrack 建删、NAT 映射、坏包/丢包。
- 包级事件必须采样；`net.drop`/`net.timeout` 等异常不受采样影响。

### 推荐事件集

| 事件 | 级别 | 常用 kv | 触发点 |
| --- | --- | --- | --- |
| `lifecycle.start` / `lifecycle.reload` | info | `version`, `config_hash` | 启动/热加载 |
| `net.accept` / `net.close` | debug | `peer`, `proto`, `ifindex` | 连接边界 |
| `net.timeout` / `net.retransmit` | warn | `peer`, `ifindex` | 超时/重传 |
| `net.drop` | warn | `reason`, `ifindex` | 丢包 |
| `state.transition` | info | `from`, `to`, `proto` | conntrack 状态机 |
| `nat.map` / `nat.unmap` | debug | `proto`, `src`, `dst` | NAT 映射增删 |
| `policy.match` / `policy.reject` | debug/warn | `rule`, `action` | 策略命中 |
| `queue.drop` | warn | `queue`, `reason`, `len` | 队列背压 |
| `ext.error` | error | `op`, `err` | 外部依赖失败 |

### 示例（采样）

```go
if rt.Enabled() && q.sample.Load() {
    ctx, span := rt.Start(ctx, "packet")
    rt.EmitContext(ctx, tracekitx.LevelDebug, "net.drop",
        tracekitx.Str("reason", "policy"),
        tracekitx.Uint("ifindex", uint64(ifindex)),
        tracekitx.Str("peer", peer.String()),
    )
    rt.EndContext(ctx)
}
```

- 采样率变化写 `lifecycle.reload`（`sample_rate`）。
- 不记录包内容、完整 IP 列表或用户 payload；大字段先 `Clip`。

### 排障

```bash
tracekit tail --dir /var/log/tracekit --project fwdstack --level warn --json
tracekit query --dir /var/log/tracekit/fwdstack --event 'net.drop' --kv 'reason~backpressure'
tracekit stats --dir /var/log/tracekit/fwdstack --by event --top 20
```

---

## 7. certwarden

**角色**：证书签发/分发/续期/重载，控制面 + HTTP 管理接口。

### 接入位置

- ACME 签发/续期、证书保存/分发、热重载、失败回退。
- HTTP 管理接口使用 `rt.Middleware`，自动产生 `http.request.start/end/panic`。

### 推荐事件集

| 事件 | 级别 | 常用 kv | 触发点 |
| --- | --- | --- | --- |
| `lifecycle.start` / `lifecycle.reload` / `lifecycle.stop` | info | `version`, `config_hash` | 进程/配置生命周期 |
| `cert.issue` / `cert.renew` | info | `domain`, `serial`, `not_after`, `dur` | 签发/续期完成 |
| `cert.reload` | info | `domain`, `serial` | 证书热加载 |
| `cert.distribute` | info | `domain`, `target`, `result` | 分发到节点 |
| `auth.verify` | warn | `subject`, `result` | 管理接口鉴权失败 |
| `ext.call` / `ext.error` | info/error | `target`（acme/dns）, `op`, `dur`, `err` | 外部依赖 |
| `policy.reject` | warn | `rule`, `reason` | 域名/策略拒绝 |
| `http.request.start` / `http.request.end` | info | `method`, `path`, `status`, `dur` | 管理接口（中间件） |

### 示例

```go
srv := &http.Server{Addr: ":8443", Handler: rt.Middleware(mux)}

ctx, span := rt.Start(ctx, "cert.issue")
defer rt.EndContext(ctx)
start := time.Now()
cert, err := issue(ctx, domain)
if err != nil {
    rt.EmitError(ctx, "ext.error", err,
        tracekitx.Str("target", "acme"),
        tracekitx.Str("domain", domain),
        tracekitx.Dur("dur", time.Since(start)),
    )
    return err
}
rt.EmitContext(ctx, tracekitx.LevelInfo, "cert.issue",
    tracekitx.Str("domain", domain),
    tracekitx.Str("serial", serialPrefix(cert)),
    tracekitx.Str("not_after", cert.NotAfter.UTC().Format(time.RFC3339)),
    tracekitx.Dur("dur", time.Since(start)),
)
```

### 红线

- 禁止私钥、完整证书 PEM、ACME 账号密钥、HTTP Authorization 头。
- `serial` 可用完整序列号；域名按项目脱敏策略处理。

### 排障

```bash
tracekit tail --dir /var/log/tracekit --project certwarden --level warn --json
tracekit query --dir /var/log/tracekit/certwarden --event 'cert.*' --level error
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
    evs, err := rt.Query(tracekitx.QueryFilter{})
    if err != nil {
        t.Fatal(err)
    }
    seen := map[string]bool{}
    for _, ev := range evs {
        seen[ev.Name] = true
    }
    for _, want := range []string{"queue.enqueue", "queue.drop"} {
        if !seen[want] {
            t.Fatalf("missing %s in %v", want, seen)
        }
    }
}
```

要求：

- 每个项目至少一个 smoke test，断言 ≥3 类关键事件。
- CI 使用 `go vet ./... && go test ./...`；涉及并发的包加 `-race`。
- 测试使用 `t.TempDir()`，不写生产目录。

---

## 9. 上线检查表

- [ ] `Dir` 指向 `/var/log/tracekit/<project>`，目录名与 `--project` 一致
- [ ] `Service` 与项目名一致，根 span 可见
- [ ] 至少三类事件已接入，名称稳定、无高基数
- [ ] 热路径（tun-cake/fwdstack）无 `Info` 逐包日志，采样率可配
- [ ] 敏感字段审查通过
- [ ] `tracekit tail --project <name> --level warn --json` 可用
- [ ] 进程退出检查 `Close()` 返回值
- [ ] `Stats.Dropped/Rejected/WriteErrors` 已接入监控
- [ ] CI smoke test 通过

---

## 10. 版本与兼容

- 模块版本见 `tracekit.Version` 与 `CHANGELOG.md`。
- 事件 schema 版本仍是 `v:1`；v0.2.0 只新增 CLI/文档/入口，不改变 NDJSON 格式。
- 回滚：CLI 可继续读旧段；新增事件名对旧查询无影响。
