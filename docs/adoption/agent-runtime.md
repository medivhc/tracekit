# agent-runtime · 10 分钟接入 tracekit

> 项目：`agent-runtime`（Go：会话 / turn / 工具调用 / provider）
> 目标：一次 session 一条 trace，tool 和 provider 子 span 可下钻，错误路径
> 直接带 `error` 字段。
> 状态：tracing 已合入 main（`83a66b6`）；T-45 回访 `origin/main@10b55ef`
> 确认依赖已是 `require medivhc/tracekit v0.5.0` + `replace => github.com/medivhc/tracekit
> v0.5.0`，独立 clone 可以构建；`process.stop` 已在 `cmd/agent-runtime/main.go`
> 接线。

## 1. 先看结论

agent-runtime 的接入点是**一个 nil-safe facade + 三层 span**：

- `internal/tracing`：`Init`/`FromEnv`/`Start`/`End`/`Event`/`EmitError`，
  未初始化或关闭时全部 no-op，调用点不需要判空；
- `cmd/agent-runtime/main.go`：启动 `tracing.Init(tracing.FromEnv())`，
  `defer tracing.Close()`，写 `process.start`；
- session → tool → provider 通过 `context` 共享 trace id；
- 配置前缀是 `AGENT_TRACE*`；没有 `AGENT_RUNTIME_TRACE*` 回退。

## 2. 加依赖

```go
// go.mod
require medivhc/tracekit v0.5.0
replace medivhc/tracekit => github.com/medivhc/tracekit v0.5.0
```

当前 main 已经是 `v0.5.0`（`require` + `replace` 到
`github.com/medivhc/tracekit`），不再指向本地 `../tracekit`，也无需再升版本；
保留 `replace`，因为模块路径 `medivhc/tracekit` 本身不能被 `go` 直接解析。

## 3. 快速接入片段（可复制可跑）

```bash
go run ./example/adoption/agent-runtime -dir ./out
AGENT_TRACE=off go run ./example/adoption/agent-runtime   # 关闭，零文件
```

<!-- e2e: example/adoption/agent-runtime/main.go -->
```go
// Command agent-runtime is the 10-minute adoption snippet for agent-runtime:
// AGENT_TRACE* configuration, one session span that fans out to tool and
// provider spans, and an error path that still shares the session trace id.
//
//	go run ./example/adoption/agent-runtime -dir ./out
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

type config struct {
	session string
	fail    bool
}

func main() {
	var cfg config
	var dir string
	flag.StringVar(&dir, "dir", "", "override AGENT_TRACE_DIR (default ./out)")
	flag.StringVar(&cfg.session, "session", "sess-1", "session id to trace")
	flag.BoolVar(&cfg.fail, "fail", false, "emit the tool/provider error path")
	flag.Parse()
	// The real process only reads the environment; the flag is a demo convenience.
	if dir != "" {
		os.Setenv("AGENT_TRACE_DIR", dir)
	}
	if err := run(cfg); err != nil {
		fmt.Fprintln(os.Stderr, "agent-runtime:", err)
		os.Exit(1)
	}
}

func run(cfg config) error {
	// AGENT_TRACE=off disables tracing.
	rt, err := tracekitx.InitFromEnv("AGENT", "agent-runtime")
	if err != nil {
		return err
	}
	defer rt.Close()

	ctx, session := rt.Start(context.Background(), "session.create")
	rt.EmitSpan(session, tracekitx.LevelInfo, "session.create",
		tracekitx.Str("session", cfg.session),
		tracekitx.Str("agent", "coder"))

	callTool(rt, ctx, cfg.session, cfg.fail)
	callProvider(rt, ctx, cfg.session, cfg.fail)

	rt.EmitSpan(session, tracekitx.LevelInfo, "session.status",
		tracekitx.Str("session", cfg.session),
		tracekitx.Str("from", "active"),
		tracekitx.Str("to", "complete"),
		tracekitx.Bool("ok", !cfg.fail))
	rt.End(session)
	fmt.Printf("agent-runtime: session=%s trace=%s dir=%s\n",
		cfg.session, tracekitx.TraceID(ctx), rt.Dir())
	return rt.Close()
}

func callTool(rt *tracekitx.Runtime, ctx context.Context, session string, fail bool) {
	ctx, span := rt.Start(ctx, "tool.call")
	rt.EmitContext(ctx, tracekitx.LevelInfo, "tool.call",
		tracekitx.Str("session", session),
		tracekitx.Str("tool", "shell"),
		tracekitx.Str("arg", "go test ./..."))
	if fail {
		rt.EmitError(ctx, "tool.error", errors.New("exit status 1"),
			tracekitx.Str("session", session), tracekitx.Str("tool", "shell"))
	} else {
		rt.EmitContext(ctx, tracekitx.LevelInfo, "tool.result",
			tracekitx.Str("session", session),
			tracekitx.Str("tool", "shell"),
			tracekitx.Int("bytes", 2048),
			tracekitx.Dur("dur", 320*time.Millisecond))
	}
	rt.End(span)
}

func callProvider(rt *tracekitx.Runtime, ctx context.Context, session string, fail bool) {
	ctx, span := rt.Start(ctx, "provider.request")
	rt.EmitContext(ctx, tracekitx.LevelInfo, "provider.request",
		tracekitx.Str("session", session),
		tracekitx.Str("provider", "openai"),
		tracekitx.Str("model", "gpt-4o-mini"))
	if fail {
		rt.EmitError(ctx, "provider.error", errors.New("429 rate limited"),
			tracekitx.Str("session", session), tracekitx.Str("provider", "openai"))
	} else {
		rt.EmitContext(ctx, tracekitx.LevelInfo, "provider.response",
			tracekitx.Str("session", session),
			tracekitx.Str("provider", "openai"),
			tracekitx.Int("status", 200),
			tracekitx.Int("tokens", 512),
			tracekitx.Dur("dur", 740*time.Millisecond))
	}
	rt.End(span)
}
```

这个程序就是 `example/adoption/agent-runtime/main.go`，CI 会逐字比对并实际运行。

## 4. 在项目中的落点

| 片段 | agent-runtime 真实文件 | 说明 |
| --- | --- | --- |
| `tracekitx.InitFromEnv("AGENT", ...)` | `internal/tracing` `FromEnv()` | 前缀固定为 `AGENT_TRACE*` |
| `rt.Start(ctx, "session.create")` | `internal/session` 生命周期 | session 入口建 span |
| `rt.Start(ctx, "tool.call")` | `internal/tools` | 工具调用成功/拒绝/取消 |
| `rt.Start(ctx, "provider.request")` | `internal/provider/openai` | 请求、重试、流式响应 |
| `rt.EmitError(...)` | `internal/tracing` `EmitError`/`Err` | 自动截断并附加 `error` 字段 |
| `rt.Close()` | `cmd/agent-runtime/main.go` `defer tracing.Close()` | 关闭前 flush；同一个 defer 链先 emit `process.stop` 再 `Close()` |

## 5. 配置与默认值

| 变量 | 默认 | 含义 |
| --- | --- | --- |
| `AGENT_TRACE` | on | `off`/`false`/`0`/`no` 关闭 |
| `AGENT_TRACE_DIR` | `./out` | NDJSON 分段目录 |
| `AGENT_TRACE_LEVEL` | `info` | 最小级别 |
| `AGENT_TRACE_CAPACITY` | `65536` | ring 容量（向上取 2 的幂） |

注意前缀只有 `AGENT_TRACE*`；`AGENT_RUNTIME_TRACE*` 不是已实现的环境变量，
不会被读取。

## 6. 事件约定

| 类别 | 事件 | 级别 |
| --- | --- | --- |
| 进程 | `process.start`、`process.stop`（带 `command`/`version`/`commit`/`dur`） | info |
| 会话 / turn | `session.create`、`session.status`、`session.cancel`、`session.recover`、`turn.enqueue`、`turn.claim`、`turn.finish`（含 `.failed`） | info/error |
| 工具 | `tool.call`、`tool.result`、`tool.error`、`tool.denied`、`tool.cancelled` | info/warn/error |
| Provider | `provider.request`、`provider.retry`、`provider.response`、`provider.error` | info/warn/error |

字段约定：

- session 维度至少带 `session`；tool 带 `tool`；provider 带 `provider`/`model`；
- 成功率、时延用 `status`、`dur`；错误用 `error`（`EmitError` 自动附加）；
- 不要记录完整 prompt、模型输出、API key 或用户敏感内容。

## 7. 运行与查询

```bash
# 最小烟测：成功链路
go run ./example/adoption/agent-runtime -dir ./out

# 错误链路：tool.error + provider.error
go run ./example/adoption/agent-runtime -dir ./out -fail

# 真实进程
AGENT_TRACE_DIR=/var/log/tracekit/agent-runtime ./agent-runtime serve

# 下面查询 §3 的 ./out 烟测输出；真实进程把路径换成 /var/log/tracekit/agent-runtime
tracekit query --dir ./out --event 'tool.*' --format text
tracekit query --dir ./out --event 'provider.response' --agg p95 --agg-field dur
tracekit stats --dir ./out --by event --top 20
tracekit tail  --dir ./out -f --level error
```

## 8. 验收清单

- [ ] `AGENT_TRACE=off` 时零文件、零 goroutine，业务不受影响；
- [ ] session → tool → provider 共享同一个非零 trace id；
- [ ] 成功路径有 `tool.result`、`provider.response`；
- [ ] 失败路径有 `tool.error`/`provider.error`，且 `level=error`、带 `error`；
- [ ] 关闭后 emit 计入 rejected，不阻塞、不 panic；
- [ ] `go test ./internal/tracing ./internal/session ./internal/tools ./internal/provider/openai -count=1` 通过。

## 9. 常见坑

1. **从 `context.Background()` 直接 `Start`**：会开一条新 trace。session 入口
   只 `Start` 一次，把返回的 `ctx` 传给 tool/provider；不要在每层重新
   `context.Background()`。
2. **`AGENT_TRACE=off` 但仍在拼字段**：facade 是 no-op，但调用方如果先做了
   昂贵序列化仍会浪费；热路径先判断 `tracing.Enabled()`。
3. **`error` 字段过长**：facade 截断到 160 字节；不要把完整响应体塞进去。
4. **关闭顺序**：`Close()` 前把最后一个事件写完；当前 main 在同一个 defer
   链里先 emit `process.stop` 再 `tracing.Close()`。不要只依赖跨 `os.Exit`
   的 `defer`，早退路径要显式关闭。

## 10. 状态与后续

- `wt-tracekit` 已合入 main；本文的查询命令对当前 main 生效。
- T-45 回访 `origin/main@10b55ef`：依赖已是 `require medivhc/tracekit v0.5.0`
  + `replace` 到 `github.com/medivhc/tracekit`，保留 `replace`；独立 clone
  可以构建。
- `process.stop` 已接线（`cmd/agent-runtime/main.go` 的 defer 链），事件表已
  同步；`serve`/`run`/`replay`/`doctor`/`token`/`service` 六个子命令共用该
  生命周期。
- 新增事件时同步更新项目内 `docs/tracing.md` 与本文事件表。
