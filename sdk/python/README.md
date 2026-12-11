# tracekit embed SDK (Python)

零依赖的 Python 写入端，生成与 Go tracer 完全一致的 NDJSON 事件，因此可以

- 用 Go 版 `tracekit query/stats/tail` 直接查询；
- 与 Go 服务共用 `./out` 分段目录；
- 在 Python 服务（certwarden agent、脚本、批处理）里补 span/事件。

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
from tracekit_embed import Config, Level, Str, Dur, Tracer

tracer = Tracer(Config(dir="./out", service="certwarden-agent"))
try:
    with tracer.span("cert.renew") as span:
        tracer.emit(Level.INFO, "cert.renew.start", Str("domain", "edge.example"))
        # ... work ...
        tracer.emit_span(span, Level.INFO, "cert.renew.done", Dur("dur", 0.012))
finally:
    tracer.close()          # drain ring, flush and close the segment
```

事件示例（与 Go 写出格式相同）：

```json
{"v":1,"ts":"2026-12-12T02:00:00.123456789Z","ts_ns":1797014520123456789,"level":"info","trace":"0x8f...","span":"0x1a...","parent":"0x8f...","event":"cert.renew.done","kv":{"dur":12000000}}
```

`Dur` 接收秒数或 `datetime.timedelta`，上线为整数纳秒；回归查询可直接用
`tracekit query --kv 'dur>=1ms'`。

## 环境变量

`Config.from_env(prefix, service=None)` 与 Go 的
`tracekitx.InitFromEnv(prefix, service)` 一一对应：

| 变量 | 含义 |
| --- | --- |
| `<PREFIX>_TRACE=off` | 关闭（0/false/no/disabled 同义） |
| `<PREFIX>_TRACE_DIR` | 分段目录，默认 `./out`；`-` 表示仅内存 |
| `<PREFIX>_TRACE_PATH` | NDJSON 路径，取父目录 |
| `<PREFIX>_TRACE_LEVEL` | `trace/debug/info/warn/error/fatal` |
| `<PREFIX>_TRACE_CAPACITY` | ring 容量，默认 65536 |
| `<PREFIX>_TRACE_SEGMENT_BYTES` | 单段阈值，默认 8 MiB |
| `<PREFIX>_TRACE_FLUSH` | 后台刷盘间隔，`0.1` 或 `100ms` |
| `<PREFIX>_TRACE_SERVICE` | 根 span 名称 |

```python
tracer = Tracer(Config.from_env("CERTWARDEN", service="certwarden-agent"))
```

## 与 Go SDK 的差异

- Python 端是**便利优先**：每次 emit 会做 JSON 编码，不适合每秒百万级热路径；
  热路径服务请继续用 Go SDK（零分配）。
- 写入使用后台线程 + 有界 ring，ring 满时丢最旧事件并在 `stats().dropped` 计数。
- `trace.start` / `span.start` / `span.end` / `trace.stop` 事件命名与 Go 适配层一致。
- 线程/协程传播使用 `contextvars`，`with tracer.span(...)` 对 asyncio 任务安全。

## 测试

```bash
python3 -m unittest discover -s sdk/python/tests -t sdk/python -v
```

互相兼容性由仓库根目录的 Go 测试 `TestPythonSDKInterop` 验证：它调用
`python3` 生成事件，再用 Go `Query` 读回并断言。
