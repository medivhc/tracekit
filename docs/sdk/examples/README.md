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
