# tracekit SDK 使用指南

> 适用版本：**tracekit v0.4.0**（`sdk/VERSION`）。
> 两个 SDK 写出完全相同的 NDJSON `v:1`，可以共用同一个 `./out` 目录，并用同一个
> `tracekit query/stats/tail` 查询。
>
> 本文是 `docs/sdk/` 的入口。按语言阅读完整指南：
> [Go `tracekitx`](go.md) · [Python `tracekit_embed`](python.md)。

## 先选 SDK

| SDK | 适合 | 写入 | 读取/导出 | 热路径 |
| --- | --- | --- | --- | --- |
| [Go `tracekitx`](go.md) | Go 服务、数据面、高 QPS | 是 | `Runtime.Query` + CLI | 是（0 alloc） |
| [Python `tracekit_embed`](python.md) | 控制面、脚本、批处理 | 是 | `Reader`/`query`/`aggregate` + CLI | 否（便利优先） |

两类服务可以混写同一个目录：Go 事件带 `kv.sdk=go`，Python 事件带
`kv.sdk=python`，`trace.start.kv.version` 记录写出端版本。

## 5 分钟路径

1. **安装**：Go 用 `require + replace` 固定 `medivhc/tracekit v0.4.0`；Python 用
   `PYTHONPATH=sdk/python` 或 `pip install -e sdk/python`。
2. **初始化一次**：进程启动时创建 `Runtime`/`Tracer`，退出前关闭。
3. **每个请求/任务一个 span**：把 `ctx`/`span` 传到所有子调用，写关键事件。
4. **关闭并导出**：`Close()`/`close()` 后用 `tracekit query` 输出 text、JSON、
   CSV，或按 `level`/`event` 做聚合。

可运行示例：

```bash
# Go：写入 4 条 demo.* 业务事件并读回
go run ./docs/sdk/examples/go_quickstart -dir /tmp/tracekit-go-demo

# Python：写入同一组事件，打印 Reader 聚合与 CSV
PYTHONPATH=sdk/python \
  python3 docs/sdk/examples/python_quickstart.py --dir /tmp/tracekit-py-demo

# 用 CLI 读任一目录
go run ./cmd/tracekit query --dir /tmp/tracekit-go-demo --event 'demo.*' --format text
```

示例说明与预期输出见 [可运行示例](examples/README.md)。

## 共通概念

- **事件**：`v,ts,ts_ns,level,trace,span,parent,event,kv` 固定顺序；`dur` 等
  数值字段在线上是数字，`Dur` 统一写整数纳秒。
- **生命周期**：初始化写 `trace.start`，请求 span 写 `span.start`/`span.end`，
  关闭写 `trace.stop`；查询时可按 `--event 'demo.*'` 排除生命周期事件。
- **ring + 后台落盘**：写入先进入有界 ring，再批量追加 NDJSON 分段；ring 满时
  丢最旧事件并计入 `dropped`。
- **关闭语义**：`Close()`/`close()` 幂等；关闭后 emit 被拒绝并计入
  `rejected`，查询/统计仍可读；`Flush()` 在关闭后返回/抛出 `ErrClosed`。
- **默认目录**：显式 `Init`/`Config` 的零值目录是内存模式；`InitFromEnv`/
  `Config.from_env` 未配置目录时默认 `./out`。

## 配置变量

`InitFromEnv(prefix, service)` 与 `Config.from_env(prefix, service)` 使用同一组
变量（下面以 `MYAPP` 为例）：

| 变量 | 含义 | 默认 |
| --- | --- | --- |
| `MYAPP_TRACE` | `off`/`0`/`false`/`no`/`disabled` 关闭 | 开启 |
| `MYAPP_TRACE_DIR` | NDJSON 分段目录；`-` 表示仅内存 | `./out` |
| `MYAPP_TRACE_PATH` | NDJSON 文件路径，取父目录；`DIR` 优先 | — |
| `MYAPP_TRACE_LEVEL` | `trace/debug/info/warn/error/fatal` | `info` |
| `MYAPP_TRACE_CAPACITY` | ring 容量 | `65536` |
| `MYAPP_TRACE_SEGMENT_BYTES` | 单段滚动阈值 | `8 MiB` |
| `MYAPP_TRACE_FLUSH` | 后台刷盘间隔 | `100ms` |
| `MYAPP_TRACE_SERVICE` | 根 span 名称；函数参数优先 | `service` |

非法级别、负数容量/分段/间隔属于**启动错误**：Go 返回
`errors.Is(err, tracekitx.ErrInvalidConfig)`，Python 抛 `ErrInvalidConfig`。

## 深入阅读

- [Go tracekitx 完整指南](go.md)：安装、初始化、span、HTTP 中间件、导出、FAQ。
- [Python tracekit_embed 完整指南](python.md)：安装、contextvars、错误 helper、
  Reader/聚合/CSV、FAQ。
- [可运行示例](examples/README.md)：Go/Python 脚本与 CLI 导出命令。
- [SDK 接入 5 步](../sdk-quickstart.md)：五项目事件速查与接入检查表。
- [Go API 契约](../sdk-api-v0.4.md) / [Python 读侧契约](../sdk-py-contract.md)。
- [API 参考](../api-reference.md)：逐符号签名与参数。
- [跨语言线格式](../sdk-wire-contract.md)：字段类型、截断与兼容规则。
