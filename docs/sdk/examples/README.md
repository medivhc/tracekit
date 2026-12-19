# SDK 可运行示例

> 配套指南：[Go tracekitx](../go.md) · [Python tracekit_embed](../python.md)。
> 两个示例写入同一组 `demo.*` 业务事件，方便对照事件名、级别和 `dur` 类型。

## Go

```bash
go run ./docs/sdk/examples/go_quickstart -dir /tmp/tracekit-go-demo
```

预期输出：

```text
dir=/tmp/tracekit-go-demo events=9 demo_events=4 trace=0x...
```

`events=9` = 4 条业务事件 + `trace.start`/`trace.stop` + 进程根与请求 span 的
两个 `span.start` + 请求 span 的 `span.end`。

## Go 聚合

`example/sdk-aggregate` 用 Go SDK 写一组确定性 `demo.*` 事件，再演示
`Aggregate`/`AggregateGroups` 的标量、分组、p95、`top` 与 `-json` 输出：

```bash
go run ./example/sdk-aggregate -dir /tmp/tracekit-go-agg
go run ./example/sdk-aggregate -dir /tmp/tracekit-go-agg -read-only -json
```

完整输出与字段说明见
[`example/sdk-aggregate/README.md`](../../../example/sdk-aggregate/README.md)；
`go test ./example/sdk-aggregate` 会同时用 Python SDK 读取同一目录并对比结果。

## Python

```bash
PYTHONPATH=sdk/python \
  python3 docs/sdk/examples/python_quickstart.py --dir /tmp/tracekit-py-demo
```

预期输出：

```text
dir=/tmp/tracekit-py-demo events=9 demo_events=4
p95 events=4 samples=2 skipped=2 value=12000000
agg,field,group_by,group,value,events,samples,skipped
p95,dur,,,12000000,4,2,2
```

Python 也是 9 条：业务事件、级别、字段和 `dur` 单位与 Go 示例完全一致。

## Python 端到端运维示例

以下脚本位于 [`sdk/python/examples/`](../../../sdk/python/examples/)，每个都自己
写入确定性数据、`close()` 后用 `Reader`/`stats()` 读回：

| 示例 | 演示 |
| --- | --- |
| [`config_preflight.py`](../../../sdk/python/examples/config_preflight.py) | 环境变量配置、`min_level`、禁用/仅内存与非法配置 |
| [`threaded_workers.py`](../../../sdk/python/examples/threaded_workers.py) | 线程池共用 tracer、每 job 一个 span、关闭后拒绝计数 |
| [`slo_report.py`](../../../sdk/python/examples/slo_report.py) | 2xx/4xx/5xx、整体/路由 p95 与最慢请求 |
| [`cache_export.py`](../../../sdk/python/examples/cache_export.py) | 构建/加载段级索引，流式导出 jsonl/csv/gzip |
| [`bridge_demo.py`](../../../sdk/python/examples/bridge_demo.py) | `tracekit_embed.bridge.Store` 增量入库、过滤查询与 stats/sources（共享 Go SQLite schema） |

```bash
PYTHONPATH=sdk/python python3 sdk/python/examples/config_preflight.py
PYTHONPATH=sdk/python python3 sdk/python/examples/threaded_workers.py
PYTHONPATH=sdk/python python3 sdk/python/examples/slo_report.py
PYTHONPATH=sdk/python python3 sdk/python/examples/cache_export.py
PYTHONPATH=sdk/python python3 sdk/python/examples/bridge_demo.py
```

SQLite 历史桥的设计、Go/Python 互操作与 CLI 命令见
[Python SDK：SQLite 历史桥](../../python-sdk/bridge.md) 与
[SQLite 历史桥设计与 Go API](../../p5-bridge.md)。

## 用 CLI 读取与导出

```bash
# 逐条查看
go run ./cmd/tracekit query --dir /tmp/tracekit-go-demo \
  --event 'demo.*' --format text

# JSON 数组 / CSV
go run ./cmd/tracekit query --dir /tmp/tracekit-py-demo \
  --event 'demo.*' --format json-array > demo.json
go run ./cmd/tracekit query --dir /tmp/tracekit-py-demo \
  --event 'demo.*' --format csv > demo.csv

# 按 event 聚合 p95 耗时
go run ./cmd/tracekit query --dir /tmp/tracekit-py-demo \
  --event 'demo.*' --agg p95 --agg-field dur \
  --group-by event --format csv
```

## 验证

```bash
# Go 示例自带 main_test.go，随根模块测试执行
go test ./docs/sdk/examples/go_quickstart -count=1

# Python 示例做语法检查，并实际运行一次
PYTHONPATH=sdk/python python3 -m py_compile \
  docs/sdk/examples/python_quickstart.py
PYTHONPATH=sdk/python python3 \
  docs/sdk/examples/python_quickstart.py --dir "$(mktemp -d)"
```
