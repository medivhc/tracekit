# T-06 · Python SDK v0.2 最小实现与 Go 行为对齐

> 分支：`t06-python-sdk`（基于 `origin/main` = `45e56f5`）
> 范围：Python SDK 生命周期/关闭语义对齐 Go `tracekitx` v0.2，
> 新增跨语言行为回归测试；不改变 NDJSON schema（仍为 `v:1`）。

## 1. 为什么选 (a)

T-05 已把 Go SDK 的公开面固定为 v0.2。Python SDK 仍停留在 v0.1 的“能写事件”
阶段，生命周期与 Go 有可见差异：

- 没有进程根 `span.start`，`trace.start` 直接挂 root；
- `span.end` 额外写 `name`，Go 只写 `dur`；
- 关闭后 `emit` 静默丢弃，不计入 `rejected`；
- `flush()` 在关闭后静默返回，Go 返回 `ErrClosed`；
- 环境变量中的负数容量/段大小、零刷盘间隔未校验。

T-06 选 (a)：用最小改动补齐这些行为，并用测试固定下来。

## 2. 实现

### 2.1 生命周期

```text
Tracer():
  span.start (进程根 span, name=service)
  trace.start (service/dir/persist/sdk/version)
Close():
  trace.stop
  drain + flush + 关闭段
```

与 Go `tracekitx.Init`/`Close` 一致：根 span 的 `trace`/`span` 与
`trace.start` 相同；业务 span 的 `parent` 指向当前上下文 span 或显式 parent。
无父时 `span()`/`new_span()` 与 Go `StartSpanContext` 一样新开 trace
（`parent` 为 `0`）；`child(tracer.root, name)` 才挂到进程根 span 下。

### 2.2 关闭语义

- `close()` 幂等；关闭开始后 `enabled` 为 false、`Stats.closed` 为 true。
- 关闭后 `emit*` 不写 ring，只累计 `Stats.rejected`。
- `flush()` 在关闭后抛 `ErrClosed`。
- `snapshot()`/`stats()`/`dir`/`service` 关闭后仍可读；仅内存模式的
  `snapshot()` 保留关闭前 ring 内容。
- `Config(dir="-")` 与 Go 一样表示仅内存。

### 2.3 最小 API

- `new(service, dir)` 对应 Go `tracekitx.New(service, dir)`。
- 级别快捷方法：`trace/debug/info/warn/error/fatal`。
- `child(parent, name)` + `end(span)` 对应 Go `Child`/`End`。
- `VERSION`/`__version__` 与 `sdk/VERSION` 及 Go 模块版本一致（T-06 基线为
  `0.2.0`，v0.3.2 起为 `0.3.2`，v0.4.0 起为 `0.4.0`，v0.5.0 起为 `0.5.0`），API 保持向后兼容。
- `ErrClosed` 与 Go `tracekit.ErrClosed` 同名语义。

### 2.4 配置校验

`Tracer(Config(...))` 与 `Config.from_env(prefix)` 都会拒绝：

- `capacity < 0`
- `segment_bytes < 0`
- `flush_interval < 0`（环境变量要求 `> 0`）
- 非法 level

对应 Go 的 `InitFromEnv` 错误路径，避免“配置写错但静默降级”。

## 3. 测试

### 3.1 Python 行为对齐

新增 `sdk/python/tests/test_go_alignment.py`（11 个用例）：

- 版本与 Go 模块一致；
- 根 `span.start` 在 `trace.start` 之前，且 trace/span id 相同；
- `span.start`/`span.end` 字段与 Go 一致（end 只有 `dur`）；
- `child` + `end`；
- 关闭后 `rejected` 计数、`ErrClosed`、幂等 close；
- 仅内存模式关闭后仍可 snapshot；
- 六个级别快捷方法；
- `emit_error(nil)` 不写 error 字段，长错误按 UTF-8 截断 160 字节；
- 非法配置与非法环境变量；
- `dir="-"` 不落盘。

### 3.2 Go 侧跨语言契约

扩展根目录 `python_interop_test.go`：

- Python 生成的 `span.end` 必须与 `span.start` 同 trace/span；
- `span.end.kv` 必须含 `dur` 且不含 `name`；
- Python 根 `span.start` 必须与 `trace.start` 同 trace/span。

这样任何一侧改字段/生命周期，Go 与 Python 测试都会同时失败。

## 4. 验证

```bash
# Python
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python -v

# Go（含 TestPythonSDKInterop）
gofmt -l .
go build ./...
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...
```

## 5. 兼容性

- NDJSON 字段与顺序不变；Go/Python 仍共用 `./out` 与 `tracekit query/stats/tail`。
- Python 包版本从 `0.1.0` 升到 `0.2.0`；仅新增 API，旧调用方式继续可用。
  v0.5.x 继续只做加法（读侧聚合/别名、异常层次、精确级别过滤）。
- 行为变化均向 Go 靠拢：`span.end` 不再写 `name`，关闭后 `flush()` 抛
  `ErrClosed`，关闭后 emit 计入 `rejected`。
- 热路径定位不变：Python 便利优先（约 8µs/事件），Go SDK 仍是零分配热路径。
