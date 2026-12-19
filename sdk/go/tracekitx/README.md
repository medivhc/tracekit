# tracekitx — Go embed SDK

`medivhc/tracekit` 的 Go 接入层，沉淀 fwdstack / certwarden 的
`internal/trace`、`internal/tracing` 模式。当前版本 **v0.5.0**。

> API 稳定性契约：见 [`docs/sdk-api-v0.5.md`](../../../docs/sdk-api-v0.5.md)。
> 对接模板与错误语义：见 [`docs/sdk-integration.md`](../../../docs/sdk-integration.md)。
> v0.5.x 只做加法，签名由 `stability_test.go` 编译期固定。

- 环境变量配置 + 进程根 span；
- nil-safe 的 `Emit`/`EmitError`/`Child`/`Start`/`End`；`EmitError`
  截断 160B 时追加 `trunc_error=true`；
- HTTP 中间件（`http.request.start/end/panic` + `X-Trace-ID`）；
- `Clip` 截断工具，便于错误文本/路径字段。

## 5 步接入

完整版（含 Python 对照、五项目事件表和常见错误）：
[`docs/sdk-quickstart.md`](../../../docs/sdk-quickstart.md)。可运行版本：
[`example/sdk-quickstart`](../../../example/sdk-quickstart)。包级 godoc 示例
（`ExampleNew`、`ExampleRuntime_Aggregate`、`ExampleRuntime_Middleware`、
`ExampleClip`）在 `sdk/go/tracekitx/example_test.go`，随
`go test -run Example ./sdk/go/tracekitx` 校验输出。

1. **加依赖**：同一 module 内直接 import；外部服务用
   `require medivhc/tracekit v0.5.0` + `replace medivhc/tracekit =>
   github.com/medivhc/tracekit v0.5.0`（模块路径与仓库 URL 不同，不能直接
   `go get` 该模块路径）。
2. **启动时初始化一次**：`tracekitx.InitFromEnv("MYAPP", "myapp")`，用
   `errors.Is(err, tracekitx.ErrInvalidConfig)` 区分配置错误。
3. **每个请求/任务一个 span**：`ctx, span := rt.Start(ctx, "job.handle")`，
   `defer rt.End(span)`；后台 worker 用 `rt.Child(rt.Root(), "worker")`。
4. **写关键事件**：`rt.EmitContext` / `rt.EmitSpan` / `rt.EmitError`，耗时统一
   `tracekitx.Dur`（线上整数纳秒）。
5. **退出前关闭并验证**：`rt.Close()` 后再
   `tracekit query --dir ./out --event '...' --format text`。

## 最小接入

两参数入口，适合绝大多数服务：

```go
import "medivhc/tracekit/sdk/go/tracekitx"

func main() {
    rt, err := tracekitx.New("myapp", "./out")
    if err != nil { log.Fatal(err) }
    defer rt.Close()

    rt.Info("queue.enqueue", tracekitx.Str("queue", "inbound"), tracekitx.Int("len", 42))
    rt.Warn("queue.retry", tracekitx.Int("attempt", 1))
}
```

需要细调时用 `Init` / `InitFromEnv`：

```go
rt, err := tracekitx.InitFromEnv("MYAPP", "myapp")
if err != nil { log.Fatal(err) }
defer rt.Close()

ctx, span := rt.Start(context.Background(), "queue.enqueue")
defer rt.EndContext(ctx)
rt.EmitContext(ctx, tracekitx.LevelInfo, "queue.enqueue",
    tracekitx.Str("queue", "inbound"),
    tracekitx.Int("len", 42),
    tracekitx.Dur("wait", time.Millisecond))
_ = span
```

## 聚合查询

`Runtime.Query` 读原始事件；需要计数或数值聚合时用 `Aggregate` /
`AggregateGroups`，返回类型化的 `AggResult`，字段与 CLI
`tracekit query --agg --format json-array`、Python `AggResult` 完全一致：

```go
rt, err := tracekitx.New("myapp", "./out")
if err != nil { log.Fatal(err) }
defer rt.Close()

// 空 Dir/Files 默认读 rt 的目录；filter 与 QueryFilter 相同。
p95, err := rt.Aggregate(tracekit.QueryFilter{Event: "http.*"}, tracekitx.AggP95, "dur")
if err != nil { log.Fatal(err) }
fmt.Println(p95.Value, p95.Samples, p95.Skipped)

rows, err := rt.AggregateGroups(
    tracekit.QueryFilter{Event: "http.*"}, tracekitx.AggCount, "", "kv:status", 5)
if err != nil { log.Fatal(err) }
for _, row := range rows {
    fmt.Println(row.Group, row.Value, row.Events)
}
```

`count` 模式忽略 `field`；`sum`/`avg`/`p50`/`p90`/`p95`/`p99` 缺少字段、非数值或非有限值会计入
`Skipped`。分组结果按 `value` 降序、`group` 升序，`top > 0` 只保留前几行。
聚合流式扫描分段，不会先把全部事件读进内存，且 `QueryFilter.Limit` /
`SkipBad` 与 `Query` 语义一致。

## 写后查询与关闭语义

下面两段与最小接入一样可直接运行；仓库根目录的
[`sdk_doc_examples_test.go`](../../../sdk_doc_examples_test.go) 会提取 README
中的 Go 代码块并真实执行，断言事件落盘、查询命中与关闭计数。

先写入两条 `http.request.end`，按级别筛选后再对 `dur` 做 p95：

```go
rt, err := tracekitx.New("myapp", "./out")
if err != nil { log.Fatal(err) }
defer rt.Close()

rt.Info("http.request.end", tracekitx.Str("route", "/health"), tracekitx.Dur("dur", 3*time.Millisecond))
rt.Warn("http.request.end", tracekitx.Str("route", "/slow"), tracekitx.Dur("dur", 40*time.Millisecond))
if err := rt.Flush(); err != nil { log.Fatal(err) }

warns, err := rt.Query(tracekit.QueryFilter{
    Event:  "http.*",
    Levels: []tracekit.Level{tracekit.LevelWarn},
})
if err != nil { log.Fatal(err) }
if len(warns) != 1 { log.Fatalf("warn events = %d, want 1", len(warns)) }

p95, err := rt.Aggregate(tracekit.QueryFilter{Event: "http.*"}, tracekitx.AggP95, "dur")
if err != nil { log.Fatal(err) }
if p95.Samples != 2 { log.Fatalf("p95 samples = %d, want 2", p95.Samples) }
```

关闭后写入只累计 `Rejected`，`Flush` 返回 `ErrClosed`，`Stats` 仍可读：

```go
rt, err := tracekitx.New("myapp", "./out")
if err != nil { log.Fatal(err) }
rt.Info("shutdown.begin")
rt.Info("shutdown.drain")
if err := rt.Close(); err != nil { log.Fatal(err) }

rt.Info("shutdown.late") // 只增加 Rejected，不落盘
if err := rt.Flush(); !errors.Is(err, tracekitx.ErrClosed) {
    log.Fatalf("flush after close = %v, want ErrClosed", err)
}
st := rt.Stats()
if st.Rejected < 1 || !st.Closed {
    log.Fatalf("stats = rejected:%d closed:%v", st.Rejected, st.Closed)
}
```

## 扫描统计

`QueryWithStats` / `ScanWithStats` 复用 `Query`/`Scan` 的扫描路径并返回
`ScanStats`（`type ScanStats = tracekit.ScanStats`）。`Files` 是索引筛选后实际
扫描的分段数，`IndexSkipped` 是索引跳过的分段数；`Lines`、`BadLines`、
`Skipped`、`Matched` 分别统计完整非空行、坏行、`SkipBad` 忽略行与命中事件。
空 `Dir`/`Files` 默认 runtime 目录，关闭后仍可读：

```go
rt, err := tracekitx.New("myapp", "./out")
if err != nil { log.Fatal(err) }
defer rt.Close()

rt.Info("queue.enqueue", tracekitx.Int("len", 32))
if err := rt.Flush(); err != nil { log.Fatal(err) }

events, scan, err := rt.QueryWithStats(tracekit.QueryFilter{Event: "queue.*"})
if err != nil { log.Fatal(err) }
fmt.Printf("events=%d files=%d lines=%d matched=%d\n",
    len(events), scan.Files, scan.Lines, scan.Matched)

streamed, err := rt.ScanWithStats(tracekit.QueryFilter{Event: "queue.*"}, func(ev tracekitx.Event) error {
    fmt.Println(ev.Name)
    return nil
})
if err != nil { log.Fatal(err) }
fmt.Printf("streamed=%d matched=%d\n", streamed.Lines, streamed.Matched)
```

`ScanWithStats(filter, nil)` 是 no-op；错误分别带 `tracekitx: query:` /
`tracekitx: scan:` 前缀并保留 `errors.Is/As`，返回值保留出错前已累计的计数。
字段与 Python `ScanStats`（snake_case）同名同义，`TestSDKCrossLanguageParity`
逐组比较两端计数。

## 跨语言一致性（与 Python SDK 对照）

仓库把“同一输入必须得到同一输出”的读侧契约定成两份共享 fixture：
[`testdata/contract-matrix.json`](../../../testdata/contract-matrix.json) 提供事件，
[`testdata/sdk-parity.json`](../../../testdata/sdk-parity.json) 提供查询、聚合、
导出与 emit 用例。`parity_test.go` 会让 Go SDK 和 Python SDK
（[`parity_probe.py`](../../python/tests/parity_probe.py)）各跑一遍，并逐项
比较四类结果：query 命中的 span 序列与同趟 `ScanStats` 计数、
`Aggregate`/`AggregateGroups` 行、导出字节、emit 后的 `kv`。修改过滤/聚合/编码语义时，两端必须同时通过。

下面这段 Go 代码与 Python README 的同名示例会打印同一批 span 与同一组聚合
计数：

```go
rt, err := tracekitx.New("parity", "./out")
if err != nil { log.Fatal(err) }
defer rt.Close()

events, err := rt.Query(tracekit.QueryFilter{
    Event: "http.*",
    KV:    []tracekit.KVFilter{{Key: "dur", Op: ">=", Value: "1ms"}},
})
if err != nil { log.Fatal(err) }
for _, ev := range events {
    fmt.Printf("0x%x %v\n", ev.SpanID, ev.KV["status"])
}

row, err := rt.Aggregate(tracekit.QueryFilter{Event: "http.*"}, tracekitx.AggP95, "dur")
if err != nil { log.Fatal(err) }
fmt.Printf("%d %d %d %g\n", row.Events, row.Samples, row.Skipped, row.Value)
```

## 字段预算校验

`testdata/event-catalog.json` 的 `limits` 是字段预算模板。Emit 之前可以加载
目录并校验事件名、级别、编码后 kv 与裁剪字段；超限返回 error 级
`BudgetIssue`，目录基线外的事件返回 warning：

```go
catalog, err := tracekitx.LoadEventCatalog("testdata/event-catalog.json")
if err != nil { log.Fatal(err) }

issues := catalog.ValidateProject("tun-cake", "queue.enqueue",
    tracekitx.LevelInfo,
    tracekitx.Str("flow", "f1"),
    tracekitx.Int("len", 64),
)
for _, issue := range issues {
    if !issue.Warning {
        log.Printf("%s", issue)
    }
}
```

不加载目录时用 `tracekitx.DefaultFieldBudget()`；只校验预算不查基线用
`budget.Validate(...)`。`tracekit.EncodedKVBytes` 返回与 Emit 相同的编码后
kv 字节数。规则与 Python SDK 对齐，详见
[事件目录](../../../docs/event-catalog.md#4-sdk-字段预算校验工具t-24)。

## v0.5 语义

- `Version` 与 `tracekit.Version` 一致（当前 `0.5.0`）；`New`/`Init`/
  `InitFromEnv` 是稳定入口。
- 任意 `*Runtime` 方法对 nil 指针安全；`InitFromEnv` 的 `off` 返回禁用 runtime。
- `Start(nil, ...)`、`EmitContext(nil, ...)`、`EndContext(nil)`、`TraceID(nil)`
  有定义且不 panic；`Start` 始终返回非 nil context。
- `Close` 幂等；关闭后 emit 只计入 `Rejected`，`Flush` 返回 `ErrClosed`，
  `Stats/Snapshot/Query/LastError` 仍可读；`QueryWithStats`/`ScanWithStats`
  与 `Query` 一样在关闭后仍可读。
- `EmitError` 对 nil error 仍写事件但不追加 `error` 字段。
- 配置错误统一满足 `errors.Is(err, ErrInvalidConfig)`；`Query` 错误带
  `tracekitx: query:` 前缀并保留底层错误链。

## 关键事件示例

五个舰队项目在 main 上的真实事件（完整表见
[`docs/sdk-quickstart.md`](../../../docs/sdk-quickstart.md#52-五个项目的事件速查)）：

| 项目 | 关键事件 | 写法 |
| --- | --- | --- |
| tun-cake | `queue.enqueue/dequeue/drop`、`flow.new/close` | `rt.EmitContext(ctx, tracekitx.LevelWarn, "queue.drop", tracekitx.Str("queue","outbound"), tracekitx.Str("reason","overflow"))` |
| agent-runtime | `session.create`、`tool.call`、`provider.request` | `ctx, span := rt.Start(ctx, "tool.call")` + `rt.EmitContext` |
| fwdstack | `route.add`、`udp.deliver`、`udp.write`、`trace.degraded` | `rt.EmitSpan`/`rt.EmitRoot` + `tracekitx.Dur("dur", ...)` |
| certwarden | `acme.issue.*`、`cert.save.*`、`bundle.build.*`、`backup.create.*`、`http.request.*` | `rt.Middleware(mux)` + `rt.EmitContext` |
| platoon（Python 侧） | `pipeline.stage.start/end`、`acceptance.result` | Python `tracer.emit_span` + `Dur`，见 Python README |

事件规则：事件名低基数、`queue.drop` 用 `warn`、`reason` 用固定枚举、错误正文
放 `error`、耗时用 `Dur`；不要记录凭据、私钥、完整 CSR 或请求正文。

## 健壮性

- 多 goroutine 可同时调用 `Emit`/`Info`/`Error`；无全局锁。
- ring 写满丢最旧，`Stats.Dropped` 计数；`Runtime.Dropped()` 便于导出 metrics。
- `Close` 后 emit 被拒绝并计入 `Stats.Rejected`；`Flush` 返回 `ErrClosed`；
  `Stats/Snapshot/Query/LastError` 仍可读。
- `EmitError` 不修改调用方 kv 切片，错误路径 0 alloc。
- sink 写盘错误在 `Stats.WriteErrors` 与 `LastError()` 中暴露。

示例：[`example/sdk-minimal`](../../../example/sdk-minimal)、
[`example/sdk-http`](../../../example/sdk-http)、
[`example/sdk-workers`](../../../example/sdk-workers)。


环境变量：

```text
MYAPP_TRACE=off                 # 关闭
MYAPP_TRACE_DIR=./out           # 分段目录（默认 ./out；- 表示仅内存）
MYAPP_TRACE_PATH=./out/x.ndjson # 取父目录，DIR 优先
MYAPP_TRACE_LEVEL=info
MYAPP_TRACE_CAPACITY=65536
MYAPP_TRACE_SEGMENT_BYTES=8388608
MYAPP_TRACE_FLUSH=100ms
MYAPP_TRACE_SERVICE=myapp
```

也可以直接 `tracekitx.Init(tracekitx.Config{Dir: "./out", Service: "myapp"})`。

默认落盘是 NDJSON 分段。需要替换存储目标时设置
`tracekitx.Config{Backend: ...}`；`Backend`/`Sink`/`BackendConfig` 等类型已从
`tracekit` 别名导出，契约与自定义示例见
[`docs/backends.md`](../../../docs/backends.md)。

## HTTP 中间件

```go
srv := &http.Server{
    Addr:    ":8080",
    Handler: rt.Middleware(mux), // 自动记录请求事件与 X-Trace-ID
}
```

状态码映射：`5xx` → error，`4xx` → warn，其余 info；panic 会记录
`http.request.panic` 后继续抛出。

## 与 tracekit 的关系

`tracekitx` 只做配置、根 span、上下文与中间件封装；事件编码、ring、落盘和查询
全部复用 `medivhc/tracekit`。v0.5 热路径 `EmitRoot` 约 110–123ns、
`EmitError` 约 147–159ns，均 0 alloc（见
[`docs/benchmarks.md`](../../../docs/benchmarks.md)）。

## 常见错误

| 症状 | 原因 | 处理 |
| --- | --- | --- |
| 没有文件 | `Dir` 为空/`-` 或 `*_TRACE=off` | 检查 `rt.Dir()` / `rt.Enabled()`；配置错误先处理 `ErrInvalidConfig` |
| 一次请求多条 trace | 每层重新 `context.Background()` | 入口 `Start` 一次，把 `ctx` 传给所有子调用 |
| 子事件丢关联 | 传了 `Span{}` 或零值 | 用 `EmitContext`；后台用 `Child(rt.Root(), ...)` |
| `os.Exit` 后最后几条丢失 | `log.Fatal`/`os.Exit` 不执行 defer | 退出分支显式 `rt.Close()` 后再退出 |
| 事件被丢弃 | ring 满 | 看 `rt.Dropped()`；诊断期调大 `Capacity` |
| 关闭后 emit 无效果 | `Close` 已开始 | 属预期：只增加 `rt.Rejected()`，据此修正生命周期 |
| `--agg` 的 `samples=0` | 字段不是数值或名字不匹配 | 用 `Dur` 写耗时，确认 `--agg-field dur` |
| `Flush` 返回 `ErrClosed` | 在 `Close` 之后调用 | 把 `Flush` 放在 `Close` 前 |

完整排障表见 [`docs/sdk-quickstart.md`](../../../docs/sdk-quickstart.md#7-常见错误按症状)。

## 测试

```bash
go test ./sdk/go/tracekitx -v
go test -race ./sdk/go/tracekitx
```

覆盖：事件落盘与查询、根/子 span 归属、错误字段、环境变量（含 off/非法值）、
HTTP 中间件状态码与 `X-Trace-ID`、nil/禁用 runtime、nil context、非法配置、
UTF-8 截断、16 路并发写入、ring 满丢弃计数、Close 竞态与关闭后拒绝。
