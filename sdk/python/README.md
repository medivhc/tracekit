# tracekit embed SDK (Python)

零依赖的 Python 写入端，生成与 Go tracer 完全一致的 NDJSON 事件，因此可以

- 用 Go 版 `tracekit query/stats/tail` 直接查询；
- 与 Go 服务共用 `./out` 分段目录；
- 在 Python 服务（certwarden agent、脚本、批处理）里补 span/事件。

当前版本 **v0.2.0**，与 Go `tracekitx` v0.2 的生命周期/关闭语义对齐。

> 跨语言约束：`sdk/python/tests/test_go_alignment.py` +
> 仓库根目录 `TestPythonSDKInterop`。

## 安装

```bash
# 方式一：直接从仓库使用
PYTHONPATH=/path/to/tracekit/sdk/python python3 your_service.py

# 方式二：可编辑安装
pip install -e /path/to/tracekit/sdk/python
```

要求 Python 3.8+，仅标准库。

## 最小接入

```python
from tracekit_embed import new, Int

tracer = new("certwarden-agent", "./out")
try:
    tracer.info("cert.renew.start", Int("attempt", 1))
    tracer.warn("cert.renew.retry", Int("attempt", 2))
finally:
    tracer.close()          # drain ring, flush and close the segment
```

需要显式配置时用 `Tracer(Config(...))`：

```python
from tracekit_embed import Config, Dur, Level, Str, Tracer

tracer = Tracer(Config(dir="./out", service="certwarden-agent"))
try:
    with tracer.span("cert.renew") as span:
        tracer.emit(Level.INFO, "cert.renew.start", Str("domain", "edge.example"))
        tracer.emit_span(span, Level.INFO, "cert.renew.done", Dur("dur", 0.012))
finally:
    tracer.close()
```

与 Go SDK 对应的级别快捷方法：`trace/debug/info/warn/error/fatal`。
`child(parent, name)` + `end(span)` 对应 Go 的 `Child`/`End`；`span(name)`
是带 `contextvars` 传播的上下文管理器。无父 span 时 `span()` 与 Go
`StartSpanContext` 一样新开一条 trace（`parent` 为 `0`）；要挂到进程根 span
下用 `child(tracer.root, name)` 或显式传 `parent=`。

事件示例（与 Go 写出格式相同）：

```json
{"v":1,"ts":"2026-12-12T02:00:00.123456789Z","ts_ns":1797014520123456789,"level":"info","trace":"0x8f...","span":"0x1a...","parent":"0","event":"cert.renew.done","kv":{"dur":12000000}}
```

`Dur` 接收秒数或 `datetime.timedelta`，上线为整数纳秒；回归查询可直接用
`tracekit query --kv 'dur>=1ms'`。

## 生命周期（与 Go v0.2 对齐）

```text
Tracer():
  span.start (进程根 span, name=service)
  trace.start (service/dir/persist)
Close():
  trace.stop
  drain + flush + 关闭段
```

- `close()` 幂等；关闭后 `enabled`/`Stats.closed` 为 false/true。
- 关闭后 `emit*` 不写 ring，只累计 `Stats.rejected`；`flush()` 抛
  `ErrClosed`。
- `snapshot()` / `stats()` / `dir` / `service` 在关闭后仍可读。
- 根 span 与业务 span 的 `trace`/`span`/`parent` 关系与 Go 一致：根 span 与
  `trace.start` 同 trace/span，子 span 继承父 trace；`span.end` 只写 `dur`，
  不写 `name`。
- `disabled=True` / `TRACE=off` 时所有写入为 no-op，不创建文件。
- `Config(dir="-")` 等价于仅内存，不触碰磁盘。

```python
from tracekit_embed import ErrClosed

tracer.close()
try:
    tracer.flush()
except ErrClosed:
    pass
st = tracer.stats()
print(st.emitted, st.rejected, st.closed)
```

## 环境变量

`Config.from_env(prefix, service=None)` 与 Go 的
`tracekitx.InitFromEnv(prefix, service)` 一一对应：

| 变量 | 含义 |
| --- | --- |
| `<PREFIX>_TRACE=off` | 关闭（0/false/no/disabled 同义） |
| `<PREFIX>_TRACE_DIR` | 分段目录，默认 `./out`；`-` 表示仅内存 |
| `<PREFIX>_TRACE_PATH` | NDJSON 路径，取父目录 |
| `<PREFIX>_TRACE_LEVEL` | `trace/debug/info/warn/error/fatal` |
| `<PREFIX>_TRACE_CAPACITY` | ring 容量，0 = 默认 65536，负数报错 |
| `<PREFIX>_TRACE_SEGMENT_BYTES` | 单段阈值，0 = 默认 8 MiB，负数报错 |
| `<PREFIX>_TRACE_FLUSH` | 后台刷盘间隔，`0.1` 或 `100ms`；必须 > 0 |
| `<PREFIX>_TRACE_SERVICE` | 根 span 名称 |

```python
tracer = Tracer(Config.from_env("CERTWARDEN", service="certwarden-agent"))
```

非法级别/数值/时长在构造 `Config` 时抛 `ValueError`，与 Go 返回错误一致。

## 与 Go SDK 的差异

- Python 端是**便利优先**：每次 emit 会做 JSON 编码，不适合每秒百万级热路径；
  热路径服务请继续用 Go SDK（零分配）。
- 写入使用后台线程 + 有界 ring，ring 满时丢最旧事件并在 `stats().dropped` 计数。
- `trace.start` / `span.start` / `span.end` / `trace.stop` 事件命名与 Go 适配层一致。
- 线程/协程传播使用 `contextvars`，`with tracer.span(...)` 对 asyncio 任务安全。
- `VERSION`/`__version__` 为 `0.2.0`；`Stats` 新增 `rejected`/`closed`。

## 测试

```bash
python3 -m unittest discover -s sdk/python/tests -t sdk/python -v
```

- `test_tracekit_embed.py`：schema、持久化、轮转、并发、环境变量。
- `test_go_alignment.py`：根 span 顺序、span 关联、关闭后拒绝计数、
  `ErrClosed`、级别快捷方法、非法配置、`dir="-"`。

互相兼容性由仓库根目录的 Go 测试 `TestPythonSDKInterop` 验证：它调用
`python3` 生成事件，再用 Go `Query` 读回并断言。
