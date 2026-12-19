# fwdstack · 10 分钟接入 tracekit

> 项目：`fwdstack`（Go 转发数据面：route / UDP / ICMP）
> 目标：数据面照常转发；trace 写盘失败时自动降级为内存 ring，不阻塞、
> 不 panic；一次请求一条 trace。
> 状态：`wt-tracekit`（`de62409`）已合入 main；依赖 pin 在 **v0.1.0**，
> 建议升 v0.5.0。T-45 回访 `origin/main@5b95b7a` 确认 `cmd/fwdstack` 的 daemon
> 模式已通过 `daemon.go` 的 `runDataplane` 接入 `trace.New`（配置
> `trace: true` 时），`-check-config`/`-print-config` 仍只做配置校验；
> 数据面转发本身尚未组装。

## 1. 先看结论

fwdstack 的接入点是**一个带存储探测的 Tracer 包装**：

- `internal/trace.New` 解析 `TracePath` → 分段目录，启动时做一次写探针；
- 探针失败（ENOSPC/EACCES）时降级为仅内存，发 `trace.degraded` warn，
  数据面继续转发；
- `route`/`udp`/`icmp` 包各自 `EmitRoot`/`Emit`，根 span 名为 `fwdstack`；
- `Close()` 先写 `trace.stop` 再关闭 writer。

## 2. 加依赖

fwdstack 当前是：

```go
require medivhc/tracekit v0.1.0
replace medivhc/tracekit => github.com/medivhc/tracekit v0.1.0
```

升到 v0.5.0 即可复用 `tracekitx` 的 `Middleware`、`EmitError`、稳定错误语义：

```go
require medivhc/tracekit v0.5.0
replace medivhc/tracekit => github.com/medivhc/tracekit v0.5.0
```

## 3. 快速接入片段（可复制可跑）

```bash
go run ./example/adoption/fwdstack -path ./out/trace.ndjson
go run ./example/adoption/fwdstack -path ./out/trace.ndjson -fail
```

<!-- e2e: example/adoption/fwdstack/main.go -->
```go
// Command fwdstack is the 10-minute adoption snippet for fwdstack: a process
// root span, a storage probe that degrades to a memory-only ring instead of
// blocking the data plane, and route/UDP/ICMP events carrying one trace id.
//
//	go run ./example/adoption/fwdstack -path ./out/trace.ndjson
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"medivhc/tracekit/sdk/go/tracekitx"
)

// DefaultPath mirrors internal/trace.DefaultPath.
const DefaultPath = "./out/trace.ndjson"

type config struct {
	path      string
	component string
	fail      bool
}

func main() {
	var cfg config
	flag.StringVar(&cfg.path, "path", DefaultPath, "NDJSON path (- = memory only)")
	flag.StringVar(&cfg.component, "component", "fwdstack", "root span name")
	flag.BoolVar(&cfg.fail, "fail", false, "emit a udp.write.error path")
	flag.Parse()
	if err := run(cfg); err != nil {
		fmt.Fprintln(os.Stderr, "fwdstack:", err)
		os.Exit(1)
	}
}

func run(cfg config) error {
	rt, degraded, err := newRuntime(cfg)
	if err != nil {
		return err
	}
	defer rt.Close()

	rt.EmitRoot(tracekitx.LevelInfo, "route.add",
		tracekitx.Str("dst", "10.0.0.0/24"),
		tracekitx.Str("via", "cake0"))

	ctx, span := rt.Start(context.Background(), "udp.deliver")
	rt.EmitContext(ctx, tracekitx.LevelInfo, "udp.deliver",
		tracekitx.Str("src", "10.0.0.1:5000"),
		tracekitx.Str("dst", "192.0.2.9:53"),
		tracekitx.Int("len", 42))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "udp.write",
		tracekitx.Str("dst", "192.0.2.9:53"),
		tracekitx.Int("len", 42),
		tracekitx.Dur("dur", 80*time.Microsecond))
	if cfg.fail {
		rt.EmitError(ctx, "udp.write.error", errors.New("network unreachable"),
			tracekitx.Str("dst", "192.0.2.9:53"))
	}
	rt.End(span)

	rt.EmitRoot(tracekitx.LevelInfo, "icmp.echo",
		tracekitx.Str("dst", "192.0.2.1"),
		tracekitx.Int("id", 7))
	rt.EmitRoot(tracekitx.LevelWarn, "route.lookup_miss",
		tracekitx.Str("dst", "203.0.113.9"))

	fmt.Printf("fwdstack: trace=%s dir=%s degraded=%t\n",
		tracekitx.TraceID(ctx), rt.Dir(), degraded)
	return rt.Close()
}

// newRuntime mirrors internal/trace.New: resolve the path to a segment
// directory, probe it once, then fall back to a memory-only ring if storage is
// unusable. Tracing never blocks the forwarding path.
func newRuntime(cfg config) (*tracekitx.Runtime, bool, error) {
	if cfg.path == "" {
		cfg.path = DefaultPath
	}
	if cfg.component == "" {
		cfg.component = "fwdstack"
	}
	dir := resolveDir(cfg.path)
	degraded := false
	if dir != "" {
		if err := probeStorage(dir); err != nil {
			degraded = true
			dir = ""
		}
	}
	rt, err := tracekitx.Init(tracekitx.Config{
		Dir: dir, Service: cfg.component,
		Capacity: 16384, MinLevel: tracekitx.LevelInfo,
	})
	if err != nil {
		return nil, false, err
	}
	if degraded {
		rt.EmitRoot(tracekitx.LevelWarn, "trace.degraded",
			tracekitx.Str("reason", "storage_unavailable"),
			tracekitx.Str("path", cfg.path))
	}
	return rt, degraded, nil
}

func resolveDir(path string) string {
	if path == "-" {
		return ""
	}
	if filepath.Ext(path) == "" {
		return path
	}
	return filepath.Dir(path)
}

func probeStorage(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".fwdstack-probe-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err := f.WriteString("probe\n"); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
```

这个程序就是 `example/adoption/fwdstack/main.go`，CI 会逐字比对并实际运行。

## 4. 在项目中的落点

| 片段 | fwdstack 真实文件 | 说明 |
| --- | --- | --- |
| `newRuntime` / `probeStorage` | `internal/trace/tracekit.go` `New`/`ProbeStorage` | 启动探针 + 降级 |
| `trace.New(trace.Config{...})` | `cmd/fwdstack/daemon.go` `runDataplane` | 进程级生命周期（`trace: true` 时）：`dataplane.start/stop`、`iface.open/close`，并复用 `route.add`/`route.invalid` |
| `rt.EmitRoot("trace.start")` | `internal/trace.New` | 根 span `fwdstack` |
| `route.add` / `route.lookup_miss` | `internal/route` | 路由表变更与未命中 |
| `udp.deliver` / `udp.write` | `internal/udp` | 投递与写出 |
| `icmp.echo` | `internal/icmp` | ICMP 回显 |
| `trace.degraded` | `internal/trace.Tracer` | 存储不可用时 warn |
| `Close()` | `internal/trace.Tracer.Close` | 先 `trace.stop` 再 flush |

## 5. 配置与默认值

| 配置 | 默认 | 含义 |
| --- | --- | --- |
| `Trace` | `false` | 是否启用 tracing（config） |
| `TracePath` | `./out/trace.ndjson` | NDJSON 路径 |
| `Component` | `fwdstack` | 根 span 名 |
| `Capacity` | 默认 | ring 容量 |
| `MinLevel` | `info` | 最小级别 |

路径语义：

- 空 → `./out/trace.ndjson`；
- `-` → 仅内存；
- 目录 → 写入该目录；
- `*.ndjson` → 取父目录（tracekit 只写不可变分段，不原地追加）。

## 6. 事件约定

| 类别 | 事件 | 级别 |
| --- | --- | --- |
| 生命周期 | `trace.start`、`trace.stop`、`trace.degraded` | info/warn |
| 路由 | `route.add`、`route.remove`、`route.replace`、`route.invalid`、`route.lookup_miss` | info/warn |
| UDP | `udp.deliver`、`udp.write`、`udp.deliver.error`、`udp.write.error`、`udp.unbound` | info/error |
| ICMP | `icmp.echo`、`icmp.error`、`icmp.error_suppressed`、`icmp.rate_limited`、`icmp.tx_error` | info/warn/error |
| 端点 | `udp.mux.open/close`、`udp.endpoint.bind/close` | info |

规则：

- 数据面热路径用采样；逐包只 `debug`/`trace`；
- 丢弃、限速、未命中用 `warn`；写出失败用 `error` + `error` 字段；
- 不记录完整包内容；`len`、五元组、`ifindex` 足够排障。

## 7. 运行与查询

```bash
# 最小烟测（成功 + 失败路径）
go run ./example/adoption/fwdstack -path ./out/trace.ndjson -fail

# 真实项目当前没有数据面 CLI；包内/嵌入方使用 trace.New
# internal/chaos/drills.go 是一个非 CLI 的接入示例。

tracekit query --dir ./out --event 'udp.*' --level warn --format text
tracekit query --dir ./out --event 'route.lookup_miss'
tracekit stats --dir ./out --by event --top 20
jq 'select(.event == "udp.deliver")' ./out/*.ndjson
```

## 8. 验收清单

- [ ] 存储探针失败时仍有 `trace.degraded` warn，且业务不报错；
- [ ] `trace.start`/`trace.stop` 各一条，`trace.start` 带 `persist`；
- [ ] `udp.deliver`/`udp.write` 共享同一 trace/span；
- [ ] 错误路径 `udp.write.error` 为 error 且带 `error`；
- [ ] 路径语义符合“目录 / `-` / `*.ndjson`”三种写法；
- [ ] `go test ./internal/trace ./internal/route ./internal/udp ./internal/icmp -count=1` 通过。

## 9. 常见坑

1. **把 `TracePath` 当文件原地追加**：tracekit 写不可变分段；传目录或
   `*.ndjson` 的父目录。
2. **探针失败就 panic**：数据面必须继续转发；降级到内存 ring 并发
   `trace.degraded`。
3. **CLI 启动后以为有 trace**：只有不带 `-check-config`/`-print-config` 的
   daemon 模式才会进入 `runDataplane`，且需配置 `trace: true`；配置校验模式
   不初始化 tracer。
4. **`-` 当目录**：`-` 是仅内存，不创建文件。

## 10. 状态与后续

- `wt-tracekit` 已合入 main；依赖仍是 v0.1.0，建议升 v0.5.0。
- T-45 回访 `origin/main@5b95b7a`：`cmd/fwdstack` 已补进程级 `runDataplane`
  生命周期（`daemon.go`），在 `trace: true` 时调用 `trace.New` 并 emit
  `dataplane.start/stop`、`iface.open/close`；`-check-config`/`-print-config`
  仍只做配置校验，数据面转发管线仍未组装。
- 新增 route/udp/icmp 事件时同步更新项目测试与本文事件表。
