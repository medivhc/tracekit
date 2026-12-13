# certwarden · 10 分钟接入 tracekit

> 项目：`certwarden`（Go 控制面：ACME 签发 / 证书仓库 / 备份 / HTTP 管理接口）
> 目标：一次签发一条 trace；每个 HTTP 请求自动带 `X-Trace-ID`；4xx/5xx 和
> panic 自动分级。
> 状态：`wt-tracekit`（`7e1e28a`）已合入 main；依赖 pin 在 **v0.1.0**，
> 建议升 v0.3.2。

## 1. 先看结论

certwarden 的接入点是**一个 Runtime + 一个 HTTP middleware**：

- `internal/tracing.InitFromEnv()` 读 `CERTWARDEN_TRACE*`，返回 `Runtime`；
- `cmd/warden-server` / `cmd/warden-agent` 启动时初始化，写
  `process.start/stop`；
- `acme`、`certrepo`、`backup`、`api` 通过 `Start/End/Emit/EmitError` 埋点；
- `tracing.Middleware` 包住 admin handler：自动产生
  `http.request.start/end/panic`，响应头带 `X-Trace-ID`。

## 2. 加依赖

```go
// go.mod（当前是 v0.1.0，建议升级）
require medivhc/tracekit v0.3.2
replace medivhc/tracekit => github.com/medivhc/tracekit v0.3.2
```

v0.3.2 的 `tracekitx` 与项目内 `internal/tracing` 语义一致，可以逐包替换。

## 3. 快速接入片段（可复制可跑）

```bash
go run ./example/adoption/certwarden -dir ./out
go run ./example/adoption/certwarden -dir ./out -fail
```

<!-- e2e: example/adoption/certwarden/main.go -->
```go
// Command certwarden is the 10-minute adoption snippet for certwarden:
// CERTWARDEN_TRACE* configuration, ACME/certificate lifecycle spans, and the
// HTTP middleware that correlates every admin request with a trace id.
//
//	go run ./example/adoption/certwarden -dir ./out
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"time"

	"medivhc/tracekit/sdk/go/tracekitx"
)

func main() {
	var dir string
	var fail bool
	flag.StringVar(&dir, "dir", "", "override CERTWARDEN_TRACE_DIR (default ./out)")
	flag.BoolVar(&fail, "fail", false, "emit the ACME failure path")
	flag.Parse()
	if dir != "" {
		os.Setenv("CERTWARDEN_TRACE_DIR", dir)
	}
	if err := run(fail); err != nil {
		fmt.Fprintln(os.Stderr, "certwarden:", err)
		os.Exit(1)
	}
}

func run(fail bool) error {
	// CERTWARDEN_TRACE=off disables tracing without code changes.
	rt, err := tracekitx.InitFromEnv("CERTWARDEN", "certwarden")
	if err != nil {
		return err
	}
	defer rt.Close()

	rt.EmitRoot(tracekitx.LevelInfo, "process.start",
		tracekitx.Str("role", "server"), tracekitx.Int("pid", int64(os.Getpid())))

	issue(rt, "edge.example", false)
	issue(rt, "api.example", fail)

	// Wire the admin handler exactly as cmd/warden-server does.
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, `{"ok":true}`)
	})
	mux.HandleFunc("/cert/issue", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("fail") != "" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		fmt.Fprintln(w, `{"ok":true}`)
	})
	handler := rt.Middleware(mux)
	for _, path := range []string{"/healthz", "/cert/issue?fail=1"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		fmt.Printf("certwarden: GET %s -> %d trace=%s\n",
			path, rec.Code, rec.Header().Get("X-Trace-ID"))
	}

	rt.EmitRoot(tracekitx.LevelInfo, "process.stop")
	fmt.Printf("certwarden: wrote NDJSON to %s\n", rt.Dir())
	return rt.Close()
}

func issue(rt *tracekitx.Runtime, domain string, fail bool) {
	ctx, span := rt.Start(context.Background(), "cert.renew")
	rt.EmitContext(ctx, tracekitx.LevelInfo, "cert.issue.start",
		tracekitx.Str("domain", domain))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "acme.issue.start",
		tracekitx.Str("domain", domain),
		tracekitx.Str("challenge", "dns-01"),
		tracekitx.Str("ca", "pebble"))
	if fail {
		rt.EmitError(ctx, "acme.issue.error", errors.New("dns-01 challenge failed"),
			tracekitx.Str("domain", domain))
		rt.EmitContext(ctx, tracekitx.LevelError, "cert.issue.error",
			tracekitx.Str("domain", domain), tracekitx.Str("reason", "acme"))
		rt.End(span)
		return
	}
	rt.EmitContext(ctx, tracekitx.LevelInfo, "acme.issue.done",
		tracekitx.Str("domain", domain),
		tracekitx.Dur("dur", 120*time.Millisecond))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "cert.save.start",
		tracekitx.Str("domain", domain))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "cert.save.done",
		tracekitx.Str("domain", domain),
		tracekitx.Int("bytes", 4096),
		tracekitx.Dur("dur", 3*time.Millisecond))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "cert.distribute",
		tracekitx.Str("domain", domain), tracekitx.Int("agents", 3))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "cert.reload",
		tracekitx.Str("domain", domain), tracekitx.Bool("graceful", true))
	rt.End(span)
}
```

这个程序就是 `example/adoption/certwarden/main.go`，CI 会逐字比对并实际运行。

## 4. 在项目中的落点

| 片段 | certwarden 真实文件 | 说明 |
| --- | --- | --- |
| `tracekitx.InitFromEnv("CERTWARDEN", ...)` | `internal/tracing.InitFromEnv` | 前缀 `CERTWARDEN_TRACE*` |
| `rt.EmitRoot("process.start")` | `cmd/warden-server`、`cmd/warden-agent` | 进程生命周期 |
| `rt.Start(ctx, "cert.renew")` | `internal/acme`、`internal/certrepo` | 签发/保存/续期 |
| `rt.Start(ctx, "backup.create")` | `internal/backup` | 备份与快照 |
| `rt.Middleware(mux)` | `internal/api` | 请求级 trace + `X-Trace-ID` |
| `rt.EmitError(...)` | `internal/tracing.EmitError` | 自动附加截断后的 `error` |
| `rt.Close()` | `cmd/warden-*` | 关闭前写 `process.stop` |

## 5. 配置与默认值

| 变量 | 默认 | 含义 |
| --- | --- | --- |
| `CERTWARDEN_TRACE` | on | `off` 显式关闭（返回 no-op runtime） |
| `CERTWARDEN_TRACE_DIR` | `./out` | 分段目录（优先） |
| `CERTWARDEN_TRACE_PATH` | — | NDJSON 路径，取父目录 |
| `CERTWARDEN_TRACE_LEVEL` | `info` | 最小级别 |
| `CERTWARDEN_TRACE_CAPACITY` | 默认 | ring 容量 |

生产建议 `CERTWARDEN_TRACE_DIR=/var/log/tracekit/certwarden`。

## 6. 事件约定

| 类别 | 事件 | 级别 |
| --- | --- | --- |
| 进程 | `process.start`、`process.stop` | info |
| ACME | `acme.account.ensure.start/done/error`、`acme.issue.*`、`acme.obtain.*`、`acme.revoke.*` | info/error |
| 证书仓库 | `cert.save.*`、`cert.gc.*`、`bundle.build.*` | info/warn/error |
| 备份 | `backup.create.*`、`backup.snapshot.*` | info/error |
| 管理接口 | `http.request.start`、`http.request.end`、`http.request.panic` | info/warn/error |

HTTP middleware 语义：

- `start` 记录 `method`/`path`/`remote`；
- `end` 记录 `status`/`bytes`/`dur`；`4xx` → warn，`5xx` → error；
- `panic` 先记录再重新抛出，进程行为不变；
- 响应头 `X-Trace-ID` 可用于把外部日志和 NDJSON 对齐。

## 7. 运行与查询

```bash
# 最小烟测：成功签发 + 失败签发 + 两个 HTTP 请求
go run ./example/adoption/certwarden -dir ./out -fail

# 真实进程
CERTWARDEN_TRACE_DIR=/var/log/tracekit/certwarden ./warden-server

tracekit query --dir ./out --event 'acme.*' --level error --format text
tracekit query --dir ./out --event 'http.request.end' --kv 'status>=500'
tracekit query --dir ./out --event 'acme.issue.done' --agg p95 --agg-field dur
tracekit stats --dir ./out --by event --top 20
```

## 8. 验收清单

- [ ] `CERTWARDEN_TRACE=off` 返回 no-op runtime，业务不受影响；
- [ ] 一次签发内 `acme.issue.*`、`cert.save.*`、`cert.reload` 共享 trace；
- [ ] 失败签发 `acme.issue.error` 为 error 且带 `error`；
- [ ] 每个 HTTP 请求有 `start`/`end` 且 `X-Trace-ID` 非空；
- [ ] 5xx 映射为 error，4xx 映射为 warn，panic 记录后重抛；
- [ ] `go test ./internal/tracing ./internal/acme ./internal/certrepo ./internal/backup ./internal/api -count=1` 通过。

## 9. 常见坑

1. **每个请求 `context.Background()`**：HTTP 入口应该用
   `req.Context()`；middleware 已经把 span 放进去，业务用 `EmitContext`
   才能共享请求 trace。
2. **记录完整 CSR/私钥/ACME 账号**：只记录 `domain`、`ca`、`status`、
   `dur`、`error`；私钥和 token 永不落盘。
3. **panic 被吞**：middleware 记录后必须 `panic(recovered)`，否则改变服务行为。
4. **目录写成 `trace.ndjson`**：合法，但会取父目录；确认和 `--project`
   的目录布局一致。

## 10. 状态与后续

- `wt-tracekit` 已合入 main；ACME/证书仓库/备份/HTTP 均已接线。
- 依赖仍是 v0.1.0，建议升 v0.3.2 以复用 `tracekitx` 的稳定错误语义。
- 新增事件时同步更新 `internal/tracing`、包内测试与本文事件表。
