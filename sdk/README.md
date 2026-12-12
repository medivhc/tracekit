# tracekit SDKs

多语言接入层。两个 SDK 写出**完全相同**的 NDJSON 事件，可直接混用同一个
`./out` 目录，并用同一个 `tracekit query/stats/tail` 查询。

Go SDK 的公开面与兼容策略固定在 [`docs/sdk-api-v0.2.md`](../docs/sdk-api-v0.2.md)：
v0.2.x 只做加法，`Version` 与模块版本一致（当前 `0.2.0`）。Python SDK 与 Go
的生命周期/关闭语义对齐见 [`docs/t06-python-sdk.md`](../docs/t06-python-sdk.md)；
Python 读写分层与跨语言契约见 [`docs/t12-sdk.md`](../docs/t12-sdk.md)。

| SDK | 路径 | 适用 | 写入 | 读取/查询 | 热路径 |
| --- | --- | --- | --- | --- | --- |
| Go | [`sdk/go/tracekitx`](go/tracekitx) | Go 服务/数据面 | 是 | `tracekit.Query` / CLI | 是（0 alloc，约 110–123ns/事件） |
| Python | [`sdk/python`](python) | 控制面、脚本、批处理 | 是 | `Reader` / `query` / `aggregate` / CLI | 否（约 8µs/事件；v0.2 生命周期对齐） |

Python 读侧直接解析同一批 NDJSON，不依赖 Go 二进制或子进程：

```python
from tracekit_embed import Reader

reader = Reader("./out")
for ev in reader.scan(event="queue.*", kv=["len>=64"], min_level="warn"):
    print(ev.ts_ns, ev.name, ev.kv)
print(reader.aggregate(mode="p95", field="dur", event="http.*").to_dict())
```

## 事件兼容性

两种语言都写出：

```json
{"v":1,"ts":"...","ts_ns":...,"level":"info","trace":"0x...","span":"0x...","parent":"0x...","event":"module.action","kv":{...}}
```

`Dur` 统一编码为整数纳秒；`trace/span/parent` 统一为十进制 `0` 或 `0x` 十六进制。
Go 测试 `TestPythonSDKInterop` 会调用 `python3` 生成事件，再用 Go `Query`
读回并校验字段、span 归属和 `--kv dur>=1ms`，作为跨语言契约测试。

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

最小 Go SDK 的三个递进示例：

| 示例 | 演示 |
| --- | --- |
| [`example/sdk-minimal`](../example/sdk-minimal) | `New` + 生命周期/业务事件 |
| [`example/sdk-http`](../example/sdk-http) | HTTP 中间件 + context span + 错误路径 |
| [`example/sdk-workers`](../example/sdk-workers) | 并发写入 + ring 满 + 关闭后拒绝 |

## 基准

见 [`docs/benchmarks.md`](../docs/benchmarks.md)。
