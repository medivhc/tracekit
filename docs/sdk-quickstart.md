# SDK 接入 5 步指南（Go / Python）

> 适用版本：**tracekit v0.5.0**（2026-12-14 发布候选）
> 包：`medivhc/tracekit/sdk/go/tracekitx` · `sdk/python/tracekit_embed`
> 关联：[SDK 总览](../sdk/README.md)、[Go API 契约](sdk-api-v0.5.md)、
> [Go 接入模板与错误语义](sdk-integration.md)、[Python 读写设计](t12-sdk.md)
> 完整使用指南：[Go tracekitx](sdk/go.md) · [Python tracekit_embed](sdk/python.md)
> 可运行对照：[Go 示例](../example/sdk-quickstart/main.go)、
> [Python 示例](../sdk/python/examples/quickstart.py)

本文把两个 SDK 的上手路径压成同样的五步，并给出五个舰队项目在 main 上的
真实事件与接入落点。文末的完整示例由 `example/sdk-quickstart/main_test.go`
逐字校验并实际执行，避免文档和代码再次漂移。

## 0. 先选 SDK

| SDK | 适合 | 写入 | 读取/查询 | 热路径 |
| --- | --- | --- | --- | --- |
| [Go `tracekitx`](../sdk/go/tracekitx/README.md) | Go 服务、数据面 | 是 | `Runtime.Query` / `tracekit query` | 是（0 alloc） |
| [Python `tracekit_embed`](../sdk/python/README.md) | 控制面、脚本、批处理 | 是 | `Reader` / `query` / `aggregate` | 否（便利优先） |

热路径（每包、每请求、每秒百万级）用 Go；控制面、批处理和一次性脚本用
Python。两者写出完全相同的 NDJSON `v:1`，可以共用同一个 `./out` 目录和
同一个 `tracekit query`。

## 1. 五步总览

| 步骤 | 目标 | Go | Python | 完成信号 |
| --- | --- | --- | --- | --- |
| 1 | 加依赖 | 同 module import，或 `require` v0.5.0 | `PYTHONPATH` 或 `pip install -e` | 能 import |
| 2 | 启动时初始化一次 | `InitFromEnv` / `Init` | `Config.from_env` + `Tracer` | 目录/服务名符合预期 |
| 3 | 请求或任务一个 span | `Start` + `defer End` | `with tracer.span(...)` | 子事件共享 trace |
| 4 | 写关键事件 | `EmitContext` / `EmitError` | `emit_span` / `emit_error` | 事件名、级别、typed kv |
| 5 | 关闭并验证 | `Close()` | `close()` | `tracekit query/stats` 有结果 |

## 2. Step 1 — 加依赖

### Go

SDK 与核心库在同一个 module。模块声明路径是 `medivhc/tracekit`，与仓库 URL
`github.com/medivhc/tracekit` 不同，因此不能直接 `go get` 该模块路径（会报
`malformed module path`）；用 `require` + `replace` 固定版本：

```bash
go mod edit -require=medivhc/tracekit@v0.5.0
go mod edit -replace=medivhc/tracekit=github.com/medivhc/tracekit@v0.5.0
go mod tidy
```

```go
import "medivhc/tracekit/sdk/go/tracekitx"
```

仓库内开发时通常用 `replace medivhc/tracekit => ../tracekit`，发布服务请固定
语义化版本。公开面与兼容策略见 [Go API 契约](sdk-api-v0.5.md)。

### Python

零依赖、仅标准库，要求 Python 3.8+：

```bash
# 直接从仓库使用
PYTHONPATH=/path/to/tracekit/sdk/python python3 your_service.py

# 或可编辑安装
pip install -e /path/to/tracekit/sdk/python
```

```python
from tracekit_embed import Config, Dur, Int, Level, Str, Tracer
```

## 3. Step 2 — 进程启动时初始化一次

初始化只做一次，放在进程/服务入口；不要在每次请求里新建 tracer。

### Go

```go
rt, err := tracekitx.InitFromEnv("MYAPP", "myapp")
switch {
case errors.Is(err, tracekitx.ErrInvalidConfig):
    return fmt.Errorf("check MYAPP_TRACE_* variables: %w", err)
case err != nil:
    return fmt.Errorf("tracing init: %w", err)
}
defer rt.Close()

rt.Info("lifecycle.start", tracekitx.Str("version", "1.0.0"))
```

最简入口是 `tracekitx.New("myapp", "./out")`；需要容量、分段、级别等细调时用
`tracekitx.Init(tracekitx.Config{Dir: "./out", Service: "myapp"})`。

### Python

```python
from tracekit_embed import Config, Tracer

tracer = Tracer(Config.from_env("MYAPP", service="myapp"))
try:
    tracer.info("lifecycle.start", version="1.0.0")
finally:
    tracer.close()
```

### 配置对照

`InitFromEnv(prefix, service)` 与 `Config.from_env(prefix, service)` 读取同一组
变量（以 `MYAPP` 为例）：

| 变量 | 含义 | 默认 |
| --- | --- | --- |
| `MYAPP_TRACE` | `off`/`0`/`false`/`no`/`disabled` 关闭 | 开启 |
| `MYAPP_TRACE_DIR` | 分段目录 | `./out` |
| `MYAPP_TRACE_PATH` | NDJSON 路径，取父目录；`DIR` 优先 | — |
| `MYAPP_TRACE_LEVEL` | `trace/debug/info/warn/error/fatal` | `info` |
| `MYAPP_TRACE_CAPACITY` | ring 容量 | `65536` |
| `MYAPP_TRACE_SEGMENT_BYTES` | 单段滚动阈值 | `8 MiB` |
| `MYAPP_TRACE_FLUSH` | 后台刷盘间隔（`100ms`） | `100ms` |
| `MYAPP_TRACE_SERVICE` | 根 span 名称；函数参数优先 | 包名/`service` |

关键语义：

- `DIR` 为空或 `-`：仅内存 ring，不创建文件；`TRACE=off`：完全禁用，不创建
  文件也不产生事件。
- 非法级别、容量、分段、刷新间隔是**启动错误**：Go 返回
  `errors.Is(err, ErrInvalidConfig)`，Python 抛 `ErrInvalidConfig`（`ValueError`
  与 `TracekitError` 子类，兼容旧代码），错误文本带变量名和实际值。
- 关闭后 `Stats/Snapshot/Query/LastError` 仍可读；`Flush` 返回
  `ErrClosed`（Python `ErrClosed`，同时是 `RuntimeError` 与 `TracekitError`
  子类）。Python 侧可用 `except TracekitError` 统一兜底。

## 4. Step 3 — 每个请求或任务一个 span

### Go

```go
func handle(ctx context.Context, rt *tracekitx.Runtime) error {
    ctx, span := rt.Start(ctx, "job.handle")
    defer rt.End(span) // 或 defer rt.EndContext(ctx)

    rt.EmitContext(ctx, tracekitx.LevelInfo, "job.start",
        tracekitx.Str("id", id))
    return nil
}
```

后台 worker 用 `rt.Child(rt.Root(), "worker")`，让事件挂在进程根 span 下，而
不是新开一条 trace：

```go
span := rt.Child(rt.Root(), "worker")
defer rt.End(span)
rt.Emit(span, tracekitx.LevelInfo, "queue.dequeue",
    tracekitx.Str("queue", "inbound"), tracekitx.Int("len", 64))
```

### Python

```python
with tracer.span("job.handle") as span:
    tracer.emit_span(span, Level.INFO, "job.start", Str("id", job_id))
```

`with tracer.span(...)` 用 `contextvars` 传播，`tracer.emit(...)` 会自动落到
当前 span；后台线程/任务用显式父子关系：

```python
worker = tracer.child(tracer.root, "worker")
tracer.emit_span(worker, Level.INFO, "queue.dequeue",
                 Str("queue", "inbound"), Int("len", 64))
tracer.end(worker)
```

### 规则

- HTTP 入口用 `req.Context()`（Go）或已有 `span`（Python），不要每层重新
  `context.Background()` / 新开 span，否则一次请求会碎成多条 trace。
- 跨 goroutine/任务传递 `ctx`/`span`；`Span{}/None` 是零值，emit 会回落到进程
  根 span，容易丢关联。
- 空 span、nil context、关闭后的 span 都是安全 no-op，不需要额外判空。

## 5. Step 4 — 写关键事件

### 5.1 命名与字段约定

- 事件名用点分、低基数：`queue.enqueue`、`http.request.end`、
  `acme.issue`；不要把用户 ID、错误正文拼进事件名。
- 级别：正常路径 `info`，可恢复异常 `warn`，失败 `error`，进程不可继续
  `fatal`；`debug/trace` 只用于排障。
- 耗时统一用 `Dur`/`dur`，线上是**整数纳秒**，可直接
  `--agg p95 --agg-field dur`。
- 错误用 `EmitError` / `emit_error`（需要时用 `emit_error_span` /
  `emit_error_root`）自动追加 160 字节截断的 `error`；`reason` 等字段保持
  低基数枚举，错误正文放 `error`。
- 不记录凭据、私钥、完整 CSR、goal 正文、完整模型输出或响应体；只记录稳定
  标识和长度/状态。

### 5.2 五个项目的事件速查

| 项目 | 真实接入方式 | 关键事件（级别） | 常用字段 |
| --- | --- | --- | --- |
| [platoon](adoption/platoon.md) | `Config.from_env("PLATOON")`，默认关闭 | `pipeline.stage.start/end`(info)、`task.dispatch`(info)、`acceptance.result`(info/warn)、`lifecycle.start/stop`(info) | `stage`、`task`、`dur`、`goal_len`、`result` |
| [tun-cake](adoption/tun-cake.md) | `tracekitx.Init` + `Child(Root(), "tun-cake.session")` | `queue.enqueue/dequeue`(info)、`queue.drop`(warn)、`flow.new/close`(info)、`session.start/stop`(info) | `flow`、`len`、`reason`、`sojourn`、`tin` |
| [agent-runtime](adoption/agent-runtime.md) | `InitFromEnv("AGENT")` + 每层 `Start(ctx)` | `session.create`、`tool.call`、`provider.request`(info)、`*.error`(error) | `tool`、`provider`、`err`、`dur` |
| [fwdstack](adoption/fwdstack.md) | `tracekitx.New/Init` + `EmitRoot` 探针 | `route.add`、`route.lookup_miss`、`udp.deliver`、`udp.write`、`icmp.echo`、`trace.degraded`(warn) | `proto`、`src`、`dst`、`packets`、`bytes` |
| [certwarden](adoption/certwarden.md) | `InitFromEnv("CERTWARDEN")` + `Middleware` | `acme.issue.*`、`cert.save.*`、`bundle.build.*`、`backup.create.*`、`process.start/stop`、`http.request.*` | `domain`、`ca`、`status`、`dur`、`error` |

### 5.3 事件调用对照

| 场景 | Go | Python |
| --- | --- | --- |
| 队列入队 | `rt.EmitContext(ctx, LevelInfo, "queue.enqueue", Str("queue","inbound"), Int("len",64))` | `tracer.emit_span(span, Level.INFO, "queue.enqueue", Str("queue","inbound"), Int("len",64))` |
| 队列丢弃 | `rt.EmitContext(ctx, LevelWarn, "queue.drop", Str("queue","outbound"), Str("reason","overflow"))` | `tracer.emit_span(span, Level.WARN, "queue.drop", Str("queue","outbound"), Str("reason","overflow"))` |
| 阶段耗时 | `rt.EmitContext(ctx, LevelInfo, "pipeline.stage.end", Str("stage","acceptance"), Dur("dur", elapsed))` | `tracer.emit_span(span, Level.INFO, "pipeline.stage.end", Str("stage","acceptance"), Dur("dur", seconds))` |
| HTTP 完成 | `rt.EmitContext(ctx, LevelInfo, "http.request.end", Str("method","POST"), Int("status",200), Dur("dur", elapsed))` | `tracer.emit_span(span, Level.INFO, "http.request.end", Str("method","POST"), Int("status",200), Dur("dur", seconds))` |
| 上游失败 | `rt.EmitError(ctx, "ext.call.error", err, Str("target","upstream"))` | `tracer.emit_error("ext.call.error", err, Str("target","upstream"))` |
| 后台 worker | `rt.EmitSpan(rt.Child(rt.Root(),"worker"), LevelInfo, "acme.issue", Str("domain","edge.example"))` | `tracer.emit_span(tracer.child(tracer.root,"worker"), Level.INFO, "acme.issue", Str("domain","edge.example"))` |

### 5.4 错误事件

Go：

```go
started := time.Now()
if err := callUpstream(ctx); err != nil {
    rt.EmitError(ctx, "ext.call.error", err,
        tracekitx.Str("target", "upstream"),
        tracekitx.Dur("dur", time.Since(started)))
    return err
}
```

Python：

```python
try:
    call_upstream()
except TimeoutError as err:
    tracer.emit_error("ext.call.error", err,
                      Str("target", "upstream"), Dur("dur", elapsed))
    raise
```

需要写到显式 span 或进程根 span 时用 `tracer.emit_error_span(span, event, err, ...)`
或 `tracer.emit_error_root(event, err, ...)`；三者共享同样的 160 UTF-8 字节截断、
`None` 不写 `error`、显式 `error` 不重复的规则。逐字段契约见
[跨语言 NDJSON 线格式契约](sdk-wire-contract.md)。

`EmitError`/`emit_error` 不改变业务控制流：Go 入口仍返回原 error，Python 仍
`raise`。SDK 本身不 panic、不阻塞，写盘错误通过 `LastError()` /
`stats().write_errors` 暴露。

## 6. Step 5 — 关闭并验证

关闭顺序：先结束业务 span，再关闭 tracer，最后查询。

```go
if err := rt.Close(); err != nil { // 幂等；写 trace.stop、drain、flush、关段
    log.Printf("tracing close: %v", err)
}
events, err := rt.Query(tracekitx.QueryFilter{}) // 关闭后仍可读
```

```python
tracer.close()                 # 幂等；写 trace.stop、drain、flush、关段
events = tracer.query()        # 关闭后仍可读
```

验证命令需要 CLI。若还没安装 release 版，先在仓库根目录构建一次（后文统一用
`./bin/tracekit`；已安装时把下面的 `./bin/tracekit` 换成 `tracekit` 即可）：

```bash
go build -o ./bin/tracekit ./cmd/tracekit
./bin/tracekit version        # tracekit 0.5.0
```

```bash
# 本进程写到哪、根 span 叫什么
# Go: rt.Dir() / rt.Service()；Python: tracer.dir / tracer.service

# 事件是否落盘（trace.start / trace.stop 也在内）
./bin/tracekit query --dir ./out --event 'trace.*' --format text
./bin/tracekit stats --dir ./out --by event

# 串起一次请求：示例输出里的 trace=0x... 就是 job.handle 的 trace。
# 也可以从 span.start 事件取；不要误用 trace.start 的进程根 trace。
TRACE=$(./bin/tracekit query --dir ./out --event span.start \
  | sed -n '/"name":"job.handle"/s/.*"trace":"\([^"]*\)".*/\1/p' | head -n1)
./bin/tracekit query --dir ./out --trace "$TRACE" --format text

# 延迟分位数（dur 是纳秒）
./bin/tracekit query --dir ./out --event 'http.request.end' --agg p95 --agg-field dur
```

预期结果（空目录、只跑 Go 示例）：`stats` 显示 `events 16`（9 个业务事件 +
2 个 trace 边界 + 5 个 span 边界）；`--trace "$TRACE"` 能看到 `job.handle` 及其
`queue.*`、`http.request.end`、`ext.call.error`；聚合输出的 `samples` 为 `1`，
`value` 是纳秒整数。如果 Go/Python 两个示例共用 `./out`，事件会累加（第二次
`stats` 为 32），这是共享分段目录的预期行为，不是重复写入。

注意：`--dir` 指向**分段目录**，不是单个 `*.ndjson` 文件；单文件用
`--file`。目录不存在时会像其它坏路径一样在扫描前报错；空目录才返回空结果。

## 7. 常见错误（按症状）

| 症状 | 根因 | 正确处理 |
| --- | --- | --- |
| 没有任何文件 | `dir` 为空/`-`、`*_TRACE=off`，或初始化失败被忽略 | 检查 `rt.Dir()`/`tracer.dir` 与 `Enabled()`；配置错误必须处理 `ErrInvalidConfig`（Go/Python 同名） |
| 文件写到了意外位置 | 把单个 `*.ndjson` 当目录，或 `PATH` 取了父目录 | 传分段目录；单文件路径用 `*_TRACE_PATH` 并确认父目录 |
| 一次请求碎成多条 trace | 每层都 `context.Background()` / 新建 span | 入口 `Start` 一次，把 `ctx`/`span` 传到所有子调用 |
| 子事件丢了 trace 关联 | 传入 `Span{}`/`None` 或零值 | 用 `EmitContext`/`emit_span`；后台用 `Child(rt.Root(), ...)` |
| 退出时最后几条事件丢失 | `os.Exit`/`log.Fatal` 跳过 `defer Close` | 在退出分支显式 `Close()`/`close()`，再 `os.Exit` |
| 关闭后还在 emit | 关闭与业务并发或重复使用 tracer | 关闭后 emit 只计入 `Rejected`/`stats().rejected`，不 panic；据此修正生命周期 |
| 事件被静默丢弃 | ring 满，丢最旧 | 看 `Dropped()`/`stats().dropped`；诊断期调大 `Capacity` |
| `--agg` 的 `samples=0` | `dur` 落成了字符串，或字段名不匹配 | 用 typed `Dur()`；不要把已类型化的 `Field` 再包一层 `Str` |
| Python `ModuleNotFoundError` | 未设置 `PYTHONPATH` 或未安装 | `PYTHONPATH=sdk/python` 或 `pip install -e sdk/python` |
| Python 写入成为瓶颈 | 每次 emit 都做 JSON 编码 | 热路径改用 Go SDK；Python 只用于控制面/批处理 |
| 配置启动即失败 | 非法级别/容量/刷新间隔 | 按错误文本里的变量名修正；Go 用 `errors.Is(err, ErrInvalidConfig)` |
| `Flush` 返回 `ErrClosed` | 在 `Close` 之后调用 | 把 `Flush` 放在 `Close` 前；关闭后读取用 `Query`/`Reader` |
| 查询报 `is a file` 或结果为空 | 把单个 `*.ndjson` 当成 `--dir` / `QueryFilter.Dir` | CLI 用 `--file`；Go 用 `QueryFilter.Files`；Python 用 `Reader(files=[...])` |
| SDK 查询拼错目录却返回空 | 缺失目录默认是“暂无分段” | Go 用 `QueryFilter{Dir: dir, RequireDir: true}`；Python 用 `Reader(dir, require_dir=True)` |
| 错误正文看起来被截断 | `EmitError`/`emit_error` 只保留 160 UTF-8 字节 | 看事件 kv 的 `trunc_error=true`；需要完整正文时写业务日志 |
| 错误里的参数只显示前半段 | 非法输入回显上限 120 字节（T-41） | 用 `...` 前的片段定位；超长参数先落盘再排查 |
| 查询结果为空 | `--dir` 指错、事件名 glob 不匹配、时间窗排除 | 先 `stats --dir` 确认目录；用 `--event '*'` 和 `--last 1h` 缩小问题 |
| 记录敏感信息 | 把 goal 正文、CSR、私钥、token 写进 kv | 只记录稳定标识、长度、状态；正文放日志而非 trace |
| HTTP panic 被吞 | 中间件 recover 后没有重新抛出 | 记录 `http.request.panic` 后继续 `panic`，保持原行为 |

### 7.1 Python 侧常见错误（3 例）

下面三条是接入 Python SDK 时最常见的失败；T17 后错误文本会直接指出字段、
文件行号和可执行的修复方式。T-41 起，错误中回显的非法输入（级别、格式、
id、duration 等）最多保留 120 UTF-8 字节并加 `...`；路径和分段内容不裁剪。

**1. `ModuleNotFoundError: No module named 'tracekit_embed'`**

原因：没有设置 `PYTHONPATH`，或没有安装仓库内的包。

```bash
PYTHONPATH=/path/to/tracekit/sdk/python python3 your_service.py
# 或
pip install -e /path/to/tracekit/sdk/python
```

**2. `ErrInvalidConfig: ... Config.dir '...ndjson' is not a directory`**

原因：把单个分段文件当成目录传给 `Config.dir`/`Reader`。目录只用于
`tracekit-*.ndjson` 分段；单文件读取要显式列出文件。

```python
from tracekit_embed import Config, Reader, Tracer

# 写入：dir 必须是目录
tracer = Tracer(Config(dir="./out", service="myapp"))
tracer.close()

# 读取单文件：用 files，而不是 dir
events = Reader(files=["./out/tracekit-1.ndjson"]).query()
```

**3. `QueryError: <path>:<line>: invalid NDJSON: ...`**

原因：段里混入了坏行（手工编辑、截断写入或非本 SDK 的日志）。默认严格模式
会在错误里带 `<path>:<line>`；确认是尾部半行后重读，或诊断期跳过坏行。

```python
from tracekit_embed import QueryError, Reader

reader = Reader("./out")
try:
    events = reader.query()
except QueryError as exc:         # 文本带 <path>:<line>
    print(f"bad segment line: {exc}")
    events = reader.query(skip_bad=True)
```

文件末尾没有换行的半行会被自动忽略，等写者补全后下次读取即可；如果坏行在
文件中间，应修复或隔离该段，不要用 `skip_bad` 长期掩盖。

## 8. 完整可运行示例

下面两个文件就是本文的执行版本：Go 走 `Init → Start → Emit → Close → Query`，
Python 走 `Tracer → span → emit → close → query`，并发出五个项目的代表事件。

### Go

<!-- e2e: example/sdk-quickstart/main.go -->
```go
// Command sdk-quickstart is the runnable companion to docs/sdk-quickstart.md.
//
// It follows the five integration steps for sdk/go/tracekitx and emits the
// event names used by the five fleet projects (platoon, tun-cake,
// agent-runtime, fwdstack, certwarden). Run it, then query the segments:
//
//	go run ./example/sdk-quickstart -dir ./out
//	go run ./cmd/tracekit query --dir ./out --event 'queue.*' --format text
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"medivhc/tracekit/sdk/go/tracekitx"
)

// summary is the observable result of one run. The doc test asserts it.
type summary struct {
	Dir      string
	Events   int
	TraceID  string
	Dropped  bool
	Rejected uint64
}

func main() {
	dir := flag.String("dir", "./out", "NDJSON segment directory (- for memory only)")
	flag.Parse()
	s, err := run(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sdk-quickstart: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("dir=%s events=%d trace=%s dropped=%t rejected_after_close=%d\n",
		s.Dir, s.Events, s.TraceID, s.Dropped, s.Rejected)
}

// run performs the five steps from docs/sdk-quickstart.md.
func run(dir string) (summary, error) {
	// Step 2: initialize once at process start. InitFromEnv reads
	// TRACEKIT_TRACE*; Init with an explicit Config keeps the example
	// self-contained and is the form used by tun-cake and sdk-http.
	rt, err := tracekitx.Init(tracekitx.Config{Dir: dir, Service: "sdk-quickstart"})
	if err != nil {
		return summary{}, err
	}
	traceID, err := tracedWork(rt)
	if err != nil {
		_ = rt.Close()
		return summary{}, err
	}

	// Step 5: close before reading. Close is idempotent, writes trace.stop,
	// drains the ring, flushes and closes the segment.
	if err := rt.Close(); err != nil {
		return summary{}, err
	}

	// Query remains available after Close, exactly like the tracekit CLI.
	events, err := rt.Query(tracekitx.QueryFilter{})
	if err != nil {
		return summary{}, err
	}
	out := summary{
		Dir:     rt.Dir(),
		Events:  len(events),
		TraceID: traceID,
		Dropped: rt.Dropped() > 0,
	}
	if len(events) == 0 {
		return out, errors.New("no events persisted; pass a writable --dir")
	}

	// Emits after Close are rejected and counted, never panic.
	rt.Info("late.event")
	out.Rejected = rt.Rejected()
	return out, nil
}

// tracedWork is kept separate so span.end is emitted before rt.Close.
func tracedWork(rt *tracekitx.Runtime) (string, error) {
	// Step 3: one span per request/job. Pass ctx to every layer instead of
	// calling context.Background() again.
	ctx, span := rt.Start(context.Background(), "job.handle")
	defer rt.End(span)

	// Step 4: key events. Dur() is integer nanoseconds on the wire.
	started := time.Now()
	rt.EmitContext(ctx, tracekitx.LevelInfo, "queue.enqueue",
		tracekitx.Str("queue", "inbound"), tracekitx.Int("len", 64))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "queue.dequeue",
		tracekitx.Str("queue", "inbound"),
		tracekitx.Dur("sojourn", 250*time.Microsecond))
	rt.EmitContext(ctx, tracekitx.LevelWarn, "queue.drop",
		tracekitx.Str("queue", "outbound"),
		tracekitx.Str("reason", "overflow"), tracekitx.Int("len", 8))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "pipeline.stage.end",
		tracekitx.Str("stage", "acceptance"), tracekitx.Str("task", "login"),
		tracekitx.Dur("dur", time.Since(started)))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "http.request.end",
		tracekitx.Str("method", "POST"), tracekitx.Str("path", "/api/items"),
		tracekitx.Int("status", 200), tracekitx.Dur("dur", time.Since(started)))

	// EmitError appends a clipped "error" field and does not modify caller kv.
	rt.EmitError(ctx, "ext.call.error", os.ErrDeadlineExceeded,
		tracekitx.Str("target", "upstream"),
		tracekitx.Dur("dur", 5*time.Millisecond))

	// Background work uses Child(rt.Root(), ...): same trace, new span.
	worker := rt.Child(rt.Root(), "worker")
	rt.EmitSpan(worker, tracekitx.LevelInfo, "acme.issue",
		tracekitx.Str("domain", "edge.example"),
		tracekitx.Dur("dur", 12*time.Millisecond))
	rt.EmitSpan(worker, tracekitx.LevelInfo, "udp.deliver",
		tracekitx.Str("proto", "udp"), tracekitx.Int("packets", 3))
	rt.EmitSpan(worker, tracekitx.LevelInfo, "tool.call",
		tracekitx.Str("tool", "search"), tracekitx.Int("calls", 1))
	rt.End(worker)
	return tracekitx.TraceID(ctx), nil
}
```

```bash
go run ./example/sdk-quickstart -dir ./out
./bin/tracekit stats --dir ./out --by event
./bin/tracekit query --dir ./out --event 'queue.*' --format text
```

预期输出（空目录首次运行；`trace` 每次运行都不同，`events` 固定为 16）：

```text
dir=./out events=16 trace=0x... dropped=false rejected_after_close=1
```

`rejected_after_close=1` 不是写失败：示例在 `Close()` 之后故意 emit 了一次
`late.event`，用来演示关闭后的拒绝计数；它不会落盘。`events=16` 包含 9 个业务
事件、`trace.start/stop` 和 `span.start/end`，用 `--event` 过滤后只会看到业务
子集。

### Python

<!-- e2e: sdk/python/examples/quickstart.py -->
```python
#!/usr/bin/env python3
"""Runnable companion to docs/sdk-quickstart.md (Python side).

It follows the same five steps as example/sdk-quickstart/main.go and emits the
same event names, so the Go CLI can query both SDKs identically.

    PYTHONPATH=sdk/python python3 sdk/python/examples/quickstart.py --dir ./out
"""

from __future__ import annotations

import argparse
import sys
import time

from tracekit_embed import Config, Dur, Int, Level, Str, Tracer


def traced_work(tracer: Tracer) -> None:
    # Step 3: one span per request/job; contextvars propagate it to emit().
    with tracer.span("job.handle") as span:
        started = time.perf_counter()
        # Step 4: key events. Dur() is integer nanoseconds on the wire.
        tracer.emit_span(span, Level.INFO, "queue.enqueue",
                         Str("queue", "inbound"), Int("len", 64))
        tracer.emit_span(span, Level.INFO, "queue.dequeue",
                         Str("queue", "inbound"), Dur("sojourn", 0.00025))
        tracer.emit_span(span, Level.WARN, "queue.drop",
                         Str("queue", "outbound"), Str("reason", "overflow"),
                         Int("len", 8))
        tracer.emit_span(span, Level.INFO, "pipeline.stage.end",
                         Str("stage", "acceptance"), Str("task", "login"),
                         Dur("dur", time.perf_counter() - started))
        tracer.emit_span(span, Level.INFO, "http.request.end",
                         Str("method", "POST"), Str("path", "/api/items"),
                         Int("status", 200),
                         Dur("dur", time.perf_counter() - started))
        tracer.emit_error("ext.call.error", TimeoutError("upstream timeout"),
                          Str("target", "upstream"), Dur("dur", 0.005))

    # Background work hangs off the process root: same trace, new span.
    worker = tracer.child(tracer.root, "worker")
    tracer.emit_span(worker, Level.INFO, "acme.issue",
                     Str("domain", "edge.example"), Dur("dur", 0.012))
    tracer.emit_span(worker, Level.INFO, "udp.deliver",
                     Str("proto", "udp"), Int("packets", 3))
    tracer.emit_span(worker, Level.INFO, "tool.call",
                     Str("tool", "search"), Int("calls", 1))
    tracer.end(worker)


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dir", default="./out",
                        help="NDJSON segment directory")
    args = parser.parse_args(argv)

    # Step 2: initialize once. from_env reads TRACEKIT_TRACE*; --dir wins.
    cfg = Config.from_env("TRACEKIT", service="sdk-quickstart", dir=args.dir)
    tracer = Tracer(cfg)
    try:
        traced_work(tracer)
    finally:
        # Step 5: close before reading; close() is idempotent.
        tracer.close()

    events = tracer.query()  # reads remain available after close()
    tracer.info("late.event")  # rejected and counted, never raises
    rejected = tracer.stats().rejected
    if not events:
        print("sdk-quickstart: no events persisted; pass a writable --dir",
              file=sys.stderr)
        return 1
    print("dir=%s events=%d rejected_after_close=%d" %
          (cfg.dir or "<memory>", len(events), rejected))
    return 0


if __name__ == "__main__":
    sys.exit(main())
```

```bash
PYTHONPATH=sdk/python python3 sdk/python/examples/quickstart.py --dir ./out/py
./bin/tracekit query --dir ./out/py --event 'queue.*' --format text
```

Python 示例的预期输出少两个 Go 专有字段（`trace`、`dropped`），但落盘事件相同：

```text
dir=./out/py events=16 rejected_after_close=1
```

如果想验证两个 SDK 共用一个目录，把 `./out/py` 换成 `./out` 即可；此时第二次
运行会把前一次的事件一起读进来（`events` 累加为 32），这是共享目录的正常结果。
`./out/` 已在 `.gitignore` 中，不会误提交。

两个示例写出同样的 `queue.*`、`pipeline.stage.end`、`http.request.end`、
`ext.call.error`、`acme.issue`、`udp.deliver`、`tool.call` 事件，可用同一个
CLI 查询。

这 9 个业务事件的名称、级别、字段和数值类型固定在
[`testdata/quickstart-events.json`](../testdata/quickstart-events.json)，由 Go
测试、Python 测试和 `./scripts/verify-quickstart.sh` 三端共用。CLI 作为第三个
消费端读取两个示例的落盘结果，并逐条比对事件集合，避免文档、Go SDK、Python
SDK 各自漂移。

## 9. 验证清单

一条命令校验 README 3 步快速上手与 SDK quickstart（Go/Python 示例、CLI
查询、共享事件清单）：

```bash
./scripts/verify-quickstart.sh
```

也可以分开跑：

```bash
# 文档与示例逐字一致，并实际执行两个示例
go test ./example/sdk-quickstart -v

# SDK 契约与跨语言测试
go test ./sdk/go/tracekitx -count=1
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python

# 文档站链接完整性
go test . -run 'TestDocs' -v
```

通过标准：

- `go test ./example/sdk-quickstart` 中文档片段与源码逐字一致；
- `./scripts/verify-quickstart.sh` 用 `testdata/quickstart-events.json` 校验
  Go、Python、CLI 三端的事件集合、级别、字段与数值类型一致；
- Go/Python 示例都能被 CLI 查询到同一组事件；
- `dur` 在两条链路上都是 JSON 数字（纳秒），`--agg p95` 有样本；
- 关闭后 emit 只增加 `rejected`，不 panic、不写事件。

## 10. 新用户接入 FAQ（5 条）

以下问题按“第一次跑 quickstart 最容易卡住”的顺序排列。更多按症状排查见本文
第 7 节，以及 [README 的常见问题 FAQ](../README.md) 和
[Go 接入模板与错误语义](sdk-integration.md)。

**Q1. 执行 `tracekit query ...` 提示 `command not found`？**

SDK 示例只需要 Go/Python SDK，`tracekit` CLI 是独立二进制，不会随示例自动安装。
在仓库根目录构建一次，然后用 `./bin/tracekit`：

```bash
go build -o ./bin/tracekit ./cmd/tracekit
./bin/tracekit version        # tracekit 0.5.0
```

也可以把命令里的 `./bin/tracekit` 换成 `go run ./cmd/tracekit`；从 Release
安装过 CLI 的环境可直接用 `tracekit`。

**Q2. 对模块声明路径执行 `go get` 报 `malformed module path`？**

这是预期行为。模块声明路径是 `medivhc/tracekit`，仓库 URL 是
`github.com/medivhc/tracekit`，两者不同，不能对声明路径直接 `go get`。外部
服务按 Step 1 用 `require` + 版本化 `replace` 引入：

```bash
go mod edit -require=medivhc/tracekit@v0.5.0
go mod edit -replace=medivhc/tracekit=github.com/medivhc/tracekit@v0.5.0
go mod tidy
```

仓库内开发用本地路径 `replace medivhc/tracekit => ../tracekit` 即可。

**Q3. 示例输出 `events=16`、`rejected_after_close=1`，和文档说的 9 个业务事件矛盾吗？**

不矛盾。空目录首次运行时，16 个事件由 9 个业务事件、2 个 trace 边界
（`trace.start`/`trace.stop`）和 5 个 span 边界（3 个 `span.start`、2 个
`span.end`）组成；用 `--event 'queue.*'` 等过滤后只剩业务子集。若 Go/Python
共用 `./out`，第二次运行会读到前一次的事件（32 个），这是共享分段目录的预期
行为。
`rejected_after_close=1` 是示例在 `Close()` 后故意 emit `late.event` 的结果，
只增加拒绝计数，不会落盘，也不是写失败。真实写盘错误看
`rt.LastError()`/`Stats().WriteErrors`（Python：`tracer.last_error`/
`stats().write_errors`）。

**Q4. `query --trace 0x...` 明明刚跑过却查不到？**

文档里的 `0x9f2c01ac` 是占位示例，trace ID 每次运行都会变。用示例输出里的
`trace=0x...`，或按 Step 5 从 `span.start` 取 `job.handle` 的 trace。`--trace`
只匹配 trace ID，匹配 span 要用 `--span`。

另外，示例有意产生两条 trace：`job.handle` 请求从 `Start(context.Background())`
起一条新 trace，后台 `worker` 挂在进程根 `trace.start` 下。因此拿
`trace.start` 的 ID 查不到 `queue.*`/`http.request.end`；要让一次请求的所有
事件共用一个 trace，入口收到上游 `ctx` 时直接 `Start(ctx, ...)`，后台任务用
`Child(rt.Root(), ...)`。

**Q5. Python 报 `ModuleNotFoundError`，或 `query` 结果为空？**

- Python import 失败：在仓库根目录运行并设置
  `PYTHONPATH=sdk/python`，或执行 `pip install -e sdk/python`。
- 查询为空：先 `./bin/tracekit stats --dir ./out` 确认目录有事件；`--dir` 只收
  分段目录，单个 `*.ndjson` 用 `--file`；检查 `*_TRACE=off`、`DIR` 为空（仅内存）
  或进程尚未 flush（等待 `FlushInterval`，或正常 `Close()`）；再用
  `--event '*'`、`--last 1h` 排除事件名和时间窗问题。
