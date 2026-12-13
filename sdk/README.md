# tracekit SDKs

多语言接入层。两个 SDK 写出**完全相同**的 NDJSON 事件，可直接混用同一个
`./out` 目录，并用同一个 `tracekit query/stats/tail` 查询。

Go SDK 的公开面与兼容策略固定在 [`docs/sdk-api-v0.5.md`](../docs/sdk-api-v0.5.md)：
v0.5.x 只做加法，`Version` 与模块版本一致（当前 `0.5.0`）。Python SDK 与 Go
的生命周期/关闭语义对齐见 [`docs/t06-python-sdk.md`](../docs/t06-python-sdk.md)；
Python 读写分层与跨语言契约见 [`docs/t12-sdk.md`](../docs/t12-sdk.md)；
逐字段的线格式、错误语义与加法兼容规则见
[`docs/sdk-wire-contract.md`](../docs/sdk-wire-contract.md)。全部导出符号与参数见
[`docs/api-reference.md`](../docs/api-reference.md)，其中
[Go SDK](../docs/api-reference/go-sdk.md) 与
[Python SDK](../docs/api-reference/python.md) 各有一页。

## 版本号

[`sdk/VERSION`](VERSION) 是跨语言的唯一版本源。Go、Python 与 CLI 的版本都由
它派生，并由 Go 的 `TestReleaseMetadata` 和 Python 的
`test_version_sync.py` 在 CI 中校验：

| 位置 | 公开值 |
| --- | --- |
| `sdk/VERSION` | 唯一版本源，例如 `0.5.0` |
| Go | `tracekit.Version` / `tracekitx.Version` |
| Python | `tracekit_embed.VERSION` / `__version__`；`pyproject.toml` |
| CLI | `tracekit version` |
| 事件 | `trace.start.kv.version`（Go/Python 都写）以及 `kv.sdk=go\|python` |

发版时只改 `sdk/VERSION` 和 Go/Python 两个常量，测试会阻止遗漏。

上手路径（5 步接入、五项目事件速查、常见错误）：
[`docs/sdk-quickstart.md`](../docs/sdk-quickstart.md)。

按语言阅读完整使用指南：
[Go `tracekitx`](../docs/sdk/go.md) ·
[Python `tracekit_embed`](../docs/sdk/python.md) ·
[可运行示例](../docs/sdk/examples/README.md)。

| SDK | 路径 | 适用 | 写入 | 读取/查询 | 热路径 |
| --- | --- | --- | --- | --- | --- |
| Go | [`sdk/go/tracekitx`](go/tracekitx) | Go 服务/数据面 | 是 | `tracekit.Query` / `tracekitx.Aggregate` / CLI | 是（0 alloc，约 110–123ns/事件） |
| Python | [`sdk/python`](python) | 控制面、脚本、批处理 | 是 | `Reader` / `query` / `aggregate` / CLI | 否（约 8µs/事件；v0.5 生命周期对齐） |

默认写入 NDJSON 分段；Go 端可通过 `tracekit.Config.Backend` /
`tracekitx.Config.Backend` 替换存储目标，接口契约见
[`docs/backends.md`](../docs/backends.md)。Python 端继续读取同一 NDJSON 线格式。

Python 读侧直接解析同一批 NDJSON，不依赖 Go 二进制或子进程：

```python
from tracekit_embed import Reader

reader = Reader("./out")
for ev in reader.scan(event="queue.*", kv=["len>=64"], min_level="warn"):
    print(ev.ts_ns, ev.name, ev.kv)
# 精确级别集合（不包含 info/debug/fatal）
for ev in reader.scan(levels="warn,error"):
    print(ev.level.wire, ev.name)
print(reader.aggregate(mode="p95", field="dur", event="http.*").to_dict())
```

Python 写侧的错误事件有三个入口，共享 160 UTF-8 字节截断、`None` 不写字段和
显式 `error` 不重复的规则：

```python
tracer.emit_error("tool.call.error", exc, Str("tool", "planner"))       # 当前 span
tracer.emit_error_span(span, "tool.call.error", exc)                    # 指定 span
tracer.emit_error_root("process.error", exc)                           # 进程根 span
```

`Reader`/`decode_line` 的坏行错误会带 `<path>:<line>` 和修复提示；完整错误表见
[`docs/sdk-wire-contract.md`](../docs/sdk-wire-contract.md)。

## 事件兼容性

两种语言都写出：

```json
{"v":1,"ts":"...","ts_ns":...,"level":"info","trace":"0x...","span":"0x...","parent":"0x...","event":"module.action","kv":{...}}
```

顶层字段顺序固定为 `v,ts,ts_ns,level,trace,span,parent,event,kv`（可选
`trunc_kv` 在最后）。`Dur` 统一编码为整数纳秒；`trace/span/parent` 统一为
十进制 `0` 或 `0x` 十六进制。

跨语言契约由两组测试钉住：

- `TestPythonSDKInterop` 调用 `python3` 生成事件，再用 Go `Query` 读回并校验
  字段、span 归属和 `--kv dur>=1ms`；
- `TestPythonSDKNDJSONFieldAlignment` 与 Python `test_wire_alignment.py`
  各写真实分段，逐行比较顶层 key 顺序和 JSON 类型，并验证读取端忽略未知加法
  字段。详见 [`docs/sdk-wire-contract.md`](../docs/sdk-wire-contract.md)。

## 配置对齐

Go `tracekitx.InitFromEnv(prefix, service)` 与 Python
`Config.from_env(prefix, service)` 使用同一组变量：

```text
<PREFIX>_TRACE=off
<PREFIX>_TRACE_DIR / <PREFIX>_TRACE_PATH
<PREFIX>_TRACE_LEVEL
<PREFIX>_TRACE_CAPACITY
<PREFIX>_TRACE_SEGMENT_BYTES
<PREFIX>_TRACE_FLUSH
<PREFIX>_TRACE_SERVICE
```

## 真实接入示例

[`example/fleet-integration`](../example/fleet-integration) 复刻 fwdstack 数据面与
certwarden 控制面的接入方式（采样的包事件、conntrack/NAT、ACME 签发/重载、
HTTP 中间件），是复制到新项目的模板。

[`example/ecosystem`](../example/ecosystem) 用一个 Go gateway + Python worker
验证两种 SDK 写出相同的 schema、生命周期事件和 `sdk`/`version` 字段，并用
`tracekit.Query` 从两个项目目录读回。

最小 Go SDK 的三个递进示例：

| 示例 | 演示 |
| --- | --- |
| [`example/sdk-minimal`](../example/sdk-minimal) | `New` + 生命周期/业务事件 |
| [`example/sdk-http`](../example/sdk-http) | HTTP 中间件 + context span + 错误路径 |
| [`example/sdk-workers`](../example/sdk-workers) | 并发写入 + ring 满 + 关闭后拒绝 |
| [`example/sdk-errors`](../example/sdk-errors) | 配置/关闭/查询错误语义可运行示例 |

Python SDK 的三个端到端运维示例同样内置确定性数据，写入后立即读回：

| 示例 | 演示 |
| --- | --- |
| [`sdk/python/examples/config_preflight.py`](../sdk/python/examples/config_preflight.py) | 环境变量配置、`min_level`、禁用/仅内存与非法配置 |
| [`sdk/python/examples/threaded_workers.py`](../sdk/python/examples/threaded_workers.py) | 线程池共用 tracer、每 job 一个 span、关闭后拒绝计数 |
| [`sdk/python/examples/slo_report.py`](../sdk/python/examples/slo_report.py) | 2xx/4xx/5xx、整体/路由 p95 与最慢请求 |

Go、Python 与 CLI 的快速开始示例共用
[`testdata/quickstart-events.json`](../testdata/quickstart-events.json)：
[`example/sdk-quickstart`](../example/sdk-quickstart) 与
[`sdk/python/examples/quickstart.py`](../sdk/python/examples/quickstart.py) 写出
同一组事件，`./scripts/verify-quickstart.sh` 用 CLI 读回并断言三端的事件集合、
级别、字段与数值类型一致。

## 基准

见 [`docs/benchmarks.md`](../docs/benchmarks.md)。
