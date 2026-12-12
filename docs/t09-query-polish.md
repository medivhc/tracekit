# T-09 · 查询与 SDK 打磨

> 分支：`t09-query-polish`　基线：`main`（含 T-08，`d594744`）
> 目标：补齐 query 聚合能力、统一 Go SDK 错误语义，并把 CLI 基准写回文档。

## 1. query 聚合与时间窗

`--since` / `--until` 已在 P3/T07 提供（闭区间，支持 RFC3339、日期、Unix、
相对时间与 `--last`）。T-09 新增单字段数值聚合：

```bash
# p95 延迟（默认字段 dur）
tracekit query --dir ./out --event 'http.*' --agg p95

# 指定字段
tracekit query --dir ./out --event 'queue.*' --agg avg --agg-field wait

# 时间窗 + 聚合
tracekit query --dir ./out --since 2026-12-01T00:00:00Z \
  --until 2026-12-01T01:00:00Z --agg sum --agg-field bytes --format text
```

| 参数 | 语义 |
| --- | --- |
| `--agg sum` | 数值字段求和 |
| `--agg avg` | 算术平均；无样本时为 0 |
| `--agg p95` | nearest-rank 分位数：排序后取 `ceil(0.95*n)` |
| `--agg-field KEY` | 参与聚合的 kv 字段，默认 `dur` |

计数语义：

- `events`：过滤条件命中的事件数（含 `--limit` 截断后的数量）；
- `samples`：字段存在且为数值的事件数；
- `skipped`：字段缺失或非数值的事件数，**不会当作 0**；
- `value`：聚合结果。

数值支持 JSON number、字符串数字和 Go duration（如 `"5ms"`；tracekit 的
`Dur` 字段落盘为整数纳秒）。输出只有一行汇总，格式仍由 `--format` 决定：

```text
# 默认 JSONL
{"agg":"p95","field":"dur","events":2,"samples":2,"skipped":0,"value":200}

# text
p95 dur = 200  events=2 samples=2 skipped=0

# logfmt
agg=p95 field=dur value=200 events=2 samples=2 skipped=0
```

错误提示：

- `--agg median` → `--agg: unknown "median" (want "sum", "avg", or "p95")`
- `--agg-field ""` → `--agg-field: field name must not be empty`
- 只给 `--agg-field` 不给 `--agg` → `--agg-field requires --agg`
  （显式写 `--agg-field dur` 也会报错，避免拼写错误被默认值掩盖）

时间边界与 kv 语法细节：

- `--since 0` / `--until 0` 是 Unix epoch，不是“现在”；`--since 0s` 才是
  `now`（零长度窗口）。
- `--kv k==v` 与 `--kv k=v` 等价，`==` 是 `=` 的正式别名。

实现位于 `cmd/tracekit/agg.go`，复用 query 的 `eachEvent` 流式路径；sum/avg
O(1) 内存，p95 仅为样本保留一个 `[]float64`。

## 2. Go SDK 对接示例与错误语义

新增 [`sdk-integration.md`](sdk-integration.md)，覆盖：

- 最小服务、`InitFromEnv`、请求/任务 span、HTTP 中间件、后台 worker；
- 启动/关闭模板、排障命令；
- v0.2 错误语义表与 `errors.Is` 用法；
- 可运行错误示例 [`example/sdk-errors`](../example/sdk-errors/main.go)：
  `go run ./example/sdk-errors -dir ./out` 依次触发配置错误、关闭后 flush、
  缺失查询源，并断言 `ErrInvalidConfig` / `ErrClosed` / `fs.ErrNotExist` 与
  `tracekitx: query:` 前缀。

错误语义统一：

| 错误 | 判定 | 说明 |
| --- | --- | --- |
| 配置非法 | `errors.Is(err, tracekitx.ErrInvalidConfig)` | `Init`/`New`/`InitFromEnv` 包装；文本带变量名和值 |
| 已关闭 | `errors.Is(err, tracekitx.ErrClosed)` | `Flush` 返回；`Snapshot/Query/Stats/LastError` 仍可读 |
| 查询失败 | 前缀 `tracekitx: query:` | 底层 `fs.ErrNotExist` 等仍可 `errors.Is/As` |
| sink 写失败 | `Stats.WriteErrors` + `LastError()` | emit 不返回错误；诊断入口固定 |

实现改动：

- 新增哨兵 `ErrInvalidConfig`；`Init` 在调用核心库前校验负容量/分段/刷新间隔；
- `InitFromEnv` 的非法级别/容量/分段/刷新间隔统一包装该哨兵；
- `Runtime.Query` 统一加 `tracekitx: query:` 前缀，保留 `%w` 错误链；
- `ErrClosed`、nil/禁用 runtime、幂等 `Close` 的既有语义不变。

## 3. CLI 基准

`bench/cli` 新增 `agg-p95-dur` 场景（`http.*` + `--agg p95 --agg-field dur`），
并用 `-count 5` 重跑 10 MB / 100 MB 数据集。完整表格、阈值与结论写入
[`benchmarks.md` §5](benchmarks.md#5-query-cli-端到端t-09)。

关键数字（中位，取两轮中较慢的一轮）：

| 场景 | 10 MB | 100 MB |
| --- | ---: | ---: |
| 全量 `all` | 358 ms | 3,611–3,756 ms |
| `http.*` | 323 ms | 3,101–3,149 ms |
| `level>=warn` | 232 ms | 2,330–2,415 ms |
| `kv status>=500` | 221 ms | 2,207–2,243 ms |
| 时间窗 | 358 ms | 3,470–3,485 ms |
| `--agg p95 dur` | 247–271 ms | 2,810–2,907 ms |
| `--limit 100` | 6–12 ms | 4–7 ms |
| 峰值 RSS | 12 MB | 12 MB（p95 16 MB） |

## 4. 验证

```bash
go test ./... -count=1
go test -race ./sdk/go/tracekitx -count=1
go vet ./...

# 聚合用例
go test ./cmd/tracekit -run 'TestQueryAggregate|TestNumericValue' -v

# SDK 错误语义
go test ./sdk/go/tracekitx -run 'TestErrInvalidConfig|TestInitFromEnvInvalidConfig|TestQueryError' -v
```

覆盖：

- `TestQueryAggregateModes`：sum/avg/p95、events/samples/skipped 计数；
- `TestQueryAggregateNearestRankP95`：1..100 样本 p95=95；
- `TestQueryAggregateTimeWindowAndLimit`：`--since/--until` 与 `--limit` 组合；
- `TestQueryAggregateOutputFormats`：JSON/text/logfmt；
- `TestQueryAggregateEmptyAndValidation`：空结果、非法模式/字段、显式默认字段；
- `TestQueryUnixEpochBound`：`--since 0` / `--until 0` / `--since 0s`；
- `TestQueryKVOperators/double-equals`、`TestParseKVFilter/k==v`：`==` 别名；
- `TestNumericValue`：number/字符串/duration/非数值；
- `TestErrInvalidConfig` / `TestInitFromEnvInvalidConfigIsSentinel`：
  `errors.Is(..., ErrInvalidConfig)`；
- `TestQueryErrorIsWrapped`：`tracekitx: query:` + `fs.ErrNotExist`；
- `TestNilRuntimeQueryAndFlushErrors`：nil runtime 与关闭后 `ErrClosed`；
- `example/sdk-errors` 的 `TestRunDemonstratesErrorContract`：文档错误表可运行。
