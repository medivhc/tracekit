# tun-cake · 10 分钟接入 tracekit

> 项目：`tun-cake`（Go 数据面：队列 / ECN / shaper）
> 目标：一次会话一条 trace，热路径不分配，丢弃和错误可直接查询。
> 状态：`wt-tracekit`（`9d36a3b`）已合入 main；使用 vendored
> `third_party/tracekit`。回访确认该副本是 **v0.3.0**（`VERSION` 与
> `version.go` 一致，仅库包，含 `internal/tkwire`；由
> `tests/contract/tracekit_vendored_version_test.go` 固定），落后于 v0.5.0，
> 建议按下文升级，见
> [issue #13](https://github.com/medivhc/tun-cake/issues/13)。

## 1. 先看结论

tun-cake 的接入点是**一个 session span + 一个 observer**：

- `cmd/tun-cake/main.go` 在启动时 `initTrace()` → `tracekit.Init()`，创建
  `tun-cake.session` 根 span；
- `internal/trace.KitObserver` 把 engine 的确定性 observation 映射成
  `queue.*` / `flow.*` / `ack.*` 事件，全部挂在 session span 上；
- 热路径只构造固定大小的 `[]Field`，不建 map、不拼字符串；
- 退出时 `session.stop` → `End(session)` → `Close()`，显式刷盘。

## 2. 加依赖

tun-cake 当前用 vendored 副本，升级时二选一：

```go
// go.mod（推荐，和舰队其它项目一致）
require medivhc/tracekit v0.5.0
replace medivhc/tracekit => github.com/medivhc/tracekit v0.5.0
```

或继续把 `medivhc/tracekit` 放到 `third_party/` 并 `replace` 到本地目录。
两种方式的 import 路径相同：`medivhc/tracekit/sdk/go/tracekitx`。

## 3. 快速接入片段（可复制可跑）

```bash
go run ./example/adoption/tun-cake -dir ./out
```

<!-- e2e: example/adoption/tun-cake/main.go -->
```go
// Command tun-cake is the 10-minute adoption snippet for the tun-cake data
// plane: one session span, fixed-size field arrays on the hot path, a warn-level
// queue drop and the SDK's automatic trace.start/trace.stop.
//
//	go run ./example/adoption/tun-cake -dir ./out
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"medivhc/tracekit/sdk/go/tracekitx"
)

type config struct {
	dir     string
	packets int
	fail    bool
}

func main() {
	var cfg config
	flag.StringVar(&cfg.dir, "dir", "./out", "NDJSON segment directory (empty or - = memory only)")
	flag.IntVar(&cfg.packets, "packets", 16, "packets to enqueue")
	flag.BoolVar(&cfg.fail, "fail", false, "emit an engine.error path")
	flag.Parse()
	if err := run(cfg); err != nil {
		fmt.Fprintln(os.Stderr, "tun-cake:", err)
		os.Exit(1)
	}
}

func run(cfg config) error {
	rt, err := tracekitx.Init(tracekitx.Config{
		Capacity: 32768,
		Dir:      cfg.dir,
		Service:  "tun-cake",
		MinLevel: tracekitx.LevelInfo,
	})
	if err != nil {
		return err
	}
	defer rt.Close()

	// Mirror cmd/tun-cake: all engine events hang off one session span, which
	// is a child of the process root (same trace id as trace.start/trace.stop).
	session := rt.Child(rt.Root(), "tun-cake.session")
	rt.EmitSpan(session, tracekitx.LevelInfo, "session.start",
		tracekitx.Uint("trace_id", session.TraceID),
		tracekitx.Int("packets", int64(cfg.packets)))

	// Hot path: reuse a fixed array; do not allocate a map per packet.
	var f [8]tracekitx.Field
	for i := 0; i < cfg.packets; i++ {
		n := 0
		f[n] = tracekitx.Uint("flow", uint64(i))
		n++
		f[n] = tracekitx.Uint("tin", uint64(i%4))
		n++
		f[n] = tracekitx.Int("len", 64)
		n++
		rt.EmitSpan(session, tracekitx.LevelInfo, "queue.enqueue", f[:n]...)

		if i%4 == 3 {
			n = 0
			f[n] = tracekitx.Uint("flow", uint64(i))
			n++
			f[n] = tracekitx.Int("len", 4096)
			n++
			f[n] = tracekitx.Str("reason", "congested")
			n++
			rt.EmitSpan(session, tracekitx.LevelWarn, "queue.drop", f[:n]...)
			continue
		}
		n = 0
		f[n] = tracekitx.Uint("flow", uint64(i))
		n++
		f[n] = tracekitx.Int("len", 1)
		n++
		f[n] = tracekitx.Dur("sojourn", 250*time.Microsecond)
		n++
		rt.EmitSpan(session, tracekitx.LevelInfo, "queue.dequeue", f[:n]...)
	}

	// One connection lifecycle, matching the flow.new / flow.close vocabulary.
	rt.EmitSpan(session, tracekitx.LevelInfo, "flow.new",
		tracekitx.Uint("flow", 0), tracekitx.Str("proto", "udp"))
	rt.EmitSpan(session, tracekitx.LevelInfo, "flow.close",
		tracekitx.Uint("flow", 0), tracekitx.Str("state", "closed"))

	if cfg.fail {
		// cmd/tun-cake carries the error text in an "err" field.
		rt.EmitSpan(session, tracekitx.LevelError, "engine.error",
			tracekitx.Str("stage", "dequeue"), tracekitx.Str("err", "ring full"))
	}
	rt.EmitSpan(session, tracekitx.LevelInfo, "session.stop",
		tracekitx.Uint("trace_id", session.TraceID),
		tracekitx.Dur("uptime", time.Millisecond))
	rt.End(session)
	// Close flushes the ring, writes trace.stop and rotates the segment.
	if err := rt.Close(); err != nil {
		return err
	}
	fmt.Printf("tun-cake: %d packets, trace=%#x, dir=%s\n", cfg.packets, session.TraceID, cfg.dir)
	return nil
}
```

这个程序就是 `example/adoption/tun-cake/main.go`，CI 会逐字比对并实际运行。

## 4. 在项目中的落点

| 片段 | tun-cake 真实文件 | 说明 |
| --- | --- | --- |
| `tracekitx.Init` | `cmd/tun-cake/main.go` `initTrace()` | `Capacity=32768`、`FlushInterval=100ms` |
| `rt.Child(rt.Root(), "tun-cake.session")` | `tr.StartSpan(tk.Span{}, "tun-cake.session")` | 会话根 span；所有 engine 事件共享 trace |
| 固定 `[8]tracekitx.Field` | `internal/trace/kit.go` `OnEvent` | 热路径不分配 |
| `queue.enqueue/dequeue/drop` | `internal/trace/kit.go` + `internal/engine` | `drop` 为 warn，带 `reason` |
| `flow.new/close`、`ack.filter` | `internal/trace/kit.go` `addConn` | 连接级事件 |
| `rt.Close()` | `cmd/tun-cake/main.go` `session.stop` + `tr.Close()` | `fatalf` 前必须显式关闭 |

## 5. 配置与默认值

| 来源 | 默认 | 含义 |
| --- | --- | --- |
| `-trace-dir` | `./out` | NDJSON 分段目录；空字符串 = 仅内存 |
| `-trace-level` | `info` | `trace/debug/info/warn/error/fatal` |
| `Capacity` | `32768` | ring 容量（向上取 2 的幂） |
| `FlushInterval` | `100ms` | 后台 drain 周期 |

生产建议 `-trace-dir /var/log/tracekit/tun-cake`，这样
`tracekit tail --dir /var/log/tracekit --project tun-cake` 可用。

## 6. 事件约定

| 类别 | 事件 | 级别 | 常用 kv |
| --- | --- | --- | --- |
| 会话 | `session.start` / `session.stop` | info | `trace_id`、`tun`、`mtu`、`rate`、`uptime` |
| 队列 | `queue.enqueue` / `queue.dequeue` | info | `flow`、`tin`、`len`、`sojourn`、`deficit` |
| 丢弃 | `queue.drop` | warn | `flow`、`len`、`reason`（congested/blue/overlimit/ack_filter） |
| 连接 | `flow.new` / `flow.close` / `ack.filter` | info | `proto`、`src`、`dst`、`sport`、`dport`、`packets`、`bytes` |
| 错误 | `session.error` / `engine.error` / `runner.error` | error | `stage`、`err` |

规则：

- `queue.drop` 必须是 `warn`，`reason` 用固定枚举，不要写自由文本；
- 逐包事件用 `debug`/`trace` 并采样；只有里程碑和丢弃用 `info`/`warn`；
- 耗时统一 `Dur("sojourn", ...)` / `Dur("uptime", ...)`，落盘为整数纳秒。

## 7. 运行与查询

```bash
# 最小烟测（不需要 TUN 设备）
go run ./example/adoption/tun-cake -dir ./out -packets 32 -fail

# 真实进程
sudo ./tun-cake -run -tun cake0 -rate 100000000 -trace-dir ./out

# 丢弃与错误
tracekit query --dir ./out --event 'queue.*' --level warn --format text
tracekit query --dir ./out --event 'engine.error' --level error
tracekit stats --dir ./out --by event --top 10
tracekit tail  --dir ./out -f --event 'queue.drop'
```

## 8. 验收清单

- [ ] 进程启动只 `Init` 一次，退出路径显式 `Close()`（包括 `fatalf` 分支）；
- [ ] `session.start` 与 engine 事件共享非零 trace id；
- [ ] `queue.drop` 为 warn 且 `reason` 属于固定枚举；
- [ ] 热路径没有 `map`/字符串拼接/每包 `Field` 分配；
- [ ] `go test ./internal/trace ./internal/engine -run 'Trace|Kit' -count=1` 通过；
- [ ] `tracekit query --dir <dir> --event 'queue.*'` 至少命中一条。

## 9. 常见坑

1. **只 `defer tr.Close()` 不够**：`fatalf` 会 `os.Exit`，defer 不执行。tun-cake
   在 `abortSession` / 正常退出分支都显式 `Close()`。
2. **每个 event 都 `EmitSpan(tk.Span{}, ...)`**：零 span 会落到默认 span，
   容易丢关联；统一传 session span。
3. **把 `reason` 写成错误文本**：`reason` 是低基数枚举，错误文本放 `err`。
4. **目录写成具体 `*.ndjson`**：tracekit 只写不可变分段，目录参数才正确。

## 10. 状态与后续

- `wt-tracekit` 已合入 main；`cmd/tun-cake` 已是进程级接线。
- 仍建议把 vendored 副本升到 v0.5.0，以复用 `tracekitx` 的
  `Middleware`/`EmitError` 与错误语义。
- 后续新增事件时同步更新 `internal/trace/kit.go` 的常量、`kit_test.go` 和
  本文事件表；事件名视为契约。
