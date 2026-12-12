# T-15 · query CLI 体验打磨

> 分支：`t15-cli-ux`　基线：`main`（含 T-13，`8a54ee6`）
> 目标：补上表格输出，把常见查询收成可复制的一行命令，并保持错误提示与
> `--help` 示例随能力同步。

T-07/P3 已经提供可行动的错误提示、`--help`/`--examples` 与 `text`/`logfmt`
输出；T-15 的增量是 `--format table` 和文档中的一行命令速查。

## 1. 表格输出

```bash
tracekit query --dir ./traces --last 10m --level warn --format table
```

列固定为 `TIME LEVEL EVENT TRACE SPAN PARENT KV`，第一行是表头：

```text
TIME                      LEVEL  EVENT                           TRACE               SPAN                PARENT              KV
2026-12-12T01:52:07.983Z  ERROR  db.query                        0x9f0000000000000a  0x5a00000000000093  0x5a00000000000091  dur=9246249 err=deadlock ok=false op=select rows=0 svc=checkout table=items
```

设计取舍：

- **固定列而不是动态列。** NDJSON 的 kv 字段因事件而异；先扫描收集列名会破坏
  流式、增大内存。`KV` 列用排序后的紧凑 `k=v` 列表展示全部字段。
- **逐行输出，内存恒定。** 不使用需要缓冲全部结果的 `tabwriter`；列宽按常见
  长度固定。超长事件名会推后右侧列，与 `text` 格式一致，不截断数据。
- **空结果也打印表头。** 便于区分“没有命中”和“查询失败”。
- **`PARENT` 为空表示没有父 span；`KV` 为空表示事件没有 kv 字段。**

`--agg` 与 `--format table` 组合时输出一行汇总表：

```text
AGG  FIELD  VALUE  EVENTS  SAMPLES  SKIPPED
sum  dur    600    5       3        2
```

## 2. 常见一行命令

完整速查见
[query CLI 实战指南 §1.6](query-cli-guide.md#16-常见一行命令速查)。高频命令：

```bash
# 最近告警，表格扫读
tracekit query --dir ./traces --last 15m --level warn --format table

# 单条 trace 全链路
tracekit query --dir ./traces --trace 0x9f0000000000000a --format table

# 5xx 请求
tracekit query --dir ./traces --event 'http.request.done' --kv 'status>=500' --format logfmt

# 慢 DB 查询（dur 直接写 5ms）
tracekit query --dir ./traces --event 'db.query' --kv 'dur>=5ms' --format text

# p95 延迟
tracekit query --dir ./traces --event 'http.request.done' \
  --last 30m --agg p95 --agg-field dur --format text
```

## 3. 错误提示与帮助

已有约定保持不变，并在新增格式时同步：

- `--format yaml` → 列出 `jsonl`、`text`、`table`、`logfmt` 四个合法值；
- 未知参数 → `unknown flag --formt (did you mean --format?)`，并提示
  `tracekit query --help`；
- `--dir`/`--file` 不存在、glob/level 非法、stdin 混用多输入源 → 扫描前报错；
- `--help` 与 `--examples` 都包含 `table` 示例。

## 4. 验证

```bash
go build ./... && go vet ./...
go test ./cmd/tracekit -run 'TestQuery' -count=1
go test ./... -count=1
```

关键测试：

- `TestQueryTableFormat`：表头、列对齐、`PARENT`/`KV` 空值、无尾随空格；
- `TestQueryTableEmptyPrintsHeader`：空结果仍输出表头；
- `TestQueryAggregateOutputFormats`：agg 的 `text`/`logfmt`/`table` 三种输出；
- `TestQueryHelpAndExamples`：帮助与示例包含 `table`；
- `TestQueryFormatValidation`：非法格式错误列出全部合法值。

实现位于 `cmd/tracekit/format.go`（`writeEventTableHeader`/`writeEventTable`）、
`cmd/tracekit/agg.go`（聚合表格）和 `cmd/tracekit/main.go`（格式分派）。
