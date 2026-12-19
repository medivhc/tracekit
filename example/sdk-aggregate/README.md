# Go SDK 聚合示例：`Aggregate` / `AggregateGroups`

`example/sdk-aggregate` 是可运行的 Go SDK 聚合示例。它用确定性数据写入 8 条
`demo.*` 业务事件（3 条 HTTP、3 条数据库查询、2 条队列事件），随后演示：

- 标量聚合：`count` / `sum` / `avg` / `p95`（SDK/CLI 完整模式为 `count` / `sum` / `avg` / `p50` / `p90` / `p95` / `p99`，百分位统一 nearest-rank `ceil(p*n)` 不插值）
- 分组聚合：按 `event` 统计数量、按 `bytes` 求和、按 `dur` 取 p95
- `top=2` 截断，以及缺失 `dur` 的事件如何计入 `skipped`
- `-json` 输出稳定、可脚本消费的聚合文档
- `-read-only` 复用已有目录，不追加新事件

同一份数据也可以交给 Python SDK
[`sdk/python/examples/aggregate_report.py`](../../sdk/python/examples/aggregate_report.py)
读取；`main_test.go` 会实际比较两端对同一批分段的结果。

## 运行

```bash
go run ./example/sdk-aggregate -dir ./traces-sdk-agg
go run ./example/sdk-aggregate -dir ./traces-sdk-agg -json
go run ./example/sdk-aggregate -dir ./traces-sdk-agg -read-only -json
```

预期文本输出（节选）：

```text
dir=./traces-sdk-agg dataset events=8
count by event:
  demo.db.query: 3 (events=3 samples=3 skipped=0)
  demo.http.request: 3 (events=3 samples=3 skipped=0)
  demo.queue.enqueue: 2 (events=2 samples=2 skipped=0)
sum bytes by event:
  demo.http.request: 600 (events=3 samples=3 skipped=0)
  demo.db.query: 180 (events=3 samples=3 skipped=0)
  demo.queue.enqueue: 30 (events=2 samples=2 skipped=0)
p95 dur by event:
  demo.db.query: 20000000 (events=3 samples=2 skipped=1)
  demo.http.request: 6000000 (events=3 samples=3 skipped=0)
  demo.queue.enqueue: 3000000 (events=2 samples=2 skipped=0)
```

`-json` 的键固定为 `dir`、`dataset_events`、`scalar`（按模式）、`groups`
（`count`/`sum_bytes`/`p95_dur`）与 `top2`；字段与 CLI
`tracekit query --agg --format json-array`、Python `AggResult` 一致。

## 验证

```bash
go test ./example/sdk-aggregate -count=1 -v
```

测试覆盖：示例自身可运行、两次运行数据一致、`-read-only` 不改变结果、`-json`
只输出一个文档，以及 Go/Python 读取同一目录时标量/分组/top-N 完全一致。
