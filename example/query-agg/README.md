# 聚合与导出 quickstart：`count` / `--group-by` / CSV / JSON 数组

`example/query-agg` 是 [`docs/query-cli-guide.md`](../../docs/query-cli-guide.md)
聚合章节的可运行配套示例，也是
[`docs/aggregation-export-tutorial.md`](../../docs/aggregation-export-tutorial.md)
的分步教程数据源。它先写一份确定性 NDJSON 数据，再演示如何用
`tracekit query` 做计数、分组、求和/分位数，以及 CSV / JSON 数组导出，不需要
启动服务或外部依赖。

## 1. 生成数据

```bash
go run ./example/query-agg -dir ./traces-agg
# dir=./traces-agg events=200 bytes=<约 47.6 KB；时间戳小数位数不同会略有差异>
```

默认生成 200 条事件，按固定 5 路混合：

| 事件 | 数量（默认 200 条） | 主要字段 |
| --- | ---: | --- |
| `http.request.end` | 120 | `status`、`dur`、`bytes`、`method`、`path` |
| `queue.enqueue` | 40 | `queue`、`len`、`bytes`、`dur` |
| `db.query` | 40 | `table`、`rows`、`bytes`、`dur`、`ok` |

级别同时混合 `info/warn/debug/error`；`dur` 是整数纳秒，`bytes` 是整数。
事件使用确定性的 trace/span id，因此 `--group-by trace|span` 也可用。文件按
1 MiB 滚动，目录不需要提前创建。

参数：

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `-dir` | `./traces-agg` | 输出目录 |
| `-events` | `200` | 生成的事件数（`>= 1`） |

## 2. 先构建 CLI

```bash
go build -o ./bin/tracekit ./cmd/tracekit
```

下面的命令都在仓库根目录执行，数据目录按需替换。

## 3. 计数与分组

按事件名计数，保留前 3 组：

```bash
./bin/tracekit query --dir ./traces-agg --agg count \
  --group-by event --top 3 --format text
# count group=event:http.request.end = 120  events=120 samples=120 skipped=0
# count group=event:db.query = 40  events=40 samples=40 skipped=0
# count group=event:queue.enqueue = 40  events=40 samples=40 skipped=0
```

按级别计数，直接输出 JSONL 给脚本：

```bash
./bin/tracekit query --dir ./traces-agg --agg count \
  --group-by level --format jsonl
# {"agg":"count","field":"","group_by":"level","group":"info","events":166,"samples":166,"skipped":0,"value":166}
# {"agg":"count","field":"","group_by":"level","group":"warn","events":16,"samples":16,"skipped":0,"value":16}
# {"agg":"count","field":"","group_by":"level","group":"debug","events":14,"samples":14,"skipped":0,"value":14}
# {"agg":"count","field":"","group_by":"level","group":"error","events":4,"samples":4,"skipped":0,"value":4}
```

按任意 kv 字段分组；缺失字段归入 `(missing)`，不会丢事件：

```bash
./bin/tracekit query --dir ./traces-agg --agg count \
  --group-by kv:table --format text
# count group=kv:table:(missing) = 160  events=160 samples=160 skipped=0
# count group=kv:table:items = 20  events=20 samples=20 skipped=0
# count group=kv:table:orders = 20  events=20 samples=20 skipped=0
```

## 4. 数值聚合

按事件名求 `bytes` 总和并导出 CSV：

```bash
./bin/tracekit query --dir ./traces-agg --agg sum --agg-field bytes \
  --group-by event --format csv
# agg,field,group_by,group,value,events,samples,skipped
# sum,bytes,event,db.query,519680,40,40,0
# sum,bytes,event,http.request.end,73260,120,120,0
# sum,bytes,event,queue.enqueue,4020,40,40,0
```

按事件名看 `dur` 的 p95（单位纳秒）：

```bash
./bin/tracekit query --dir ./traces-agg --agg p95 --agg-field dur \
  --group-by event --top 3 --format text
# p95 dur group=event:http.request.end = 22000000  events=120 samples=120 skipped=0
# p95 dur group=event:db.query = 10000000  events=40 samples=40 skipped=0
# p95 dur group=event:queue.enqueue = 6000000  events=40 samples=40 skipped=0
```

`count` 与字段无关；`sum/avg/p95` 遇到缺失或非数值字段会计入 `skipped`，不会
当作 `0`。分组结果按 `value` 降序、组名升序排序；`--top N` 在排序后截断。

## 5. 导出逐条事件

`--format csv` 固定输出
`ts,ts_ns,level,event,trace,span,parent,kv`，其中 `kv` 是紧凑 JSON 列：

```bash
./bin/tracekit query --dir ./traces-agg --format csv --limit 1
# ts,ts_ns,level,event,trace,span,parent,kv
# 2026-...,...,error,http.request.end,0x1000,0x2000,,"{""status"":500,...}"
```

`--format json-array` 输出一个 JSON 数组，适合一次性载入或批量导出：

```bash
./bin/tracekit query --dir ./traces-agg --format json-array --limit 2 | jq 'length'
# 2
```

`json-array` 和 `csv` 只改变输出格式，过滤、顺序与 `--limit` 语义不变；空结果
在 CSV 下仍输出表头，在 JSON 数组下输出 `[]`。

## 6. 验证

示例自带端到端测试：生成数据 → 构建 CLI → 执行计数/分组/CSV/JSON 导出并断言
字段与数值。

```bash
go test ./example/query-agg -v
```

完整过滤语法、时间窗与性能提示见
[`docs/query-cli-guide.md`](../../docs/query-cli-guide.md)；按任务组织的查询命令
索引见 [`docs/query-examples.md`](../../docs/query-examples.md)；聚合基准见
[`docs/benchmarks.md`](../../docs/benchmarks.md)。
