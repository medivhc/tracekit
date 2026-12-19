# 教程：聚合查询与 CSV / JSON 导出

> 目标：用一份确定性数据，从“一共多少条”走到“按维度分组”“数值聚合”，
> 再导出成 CSV 或 JSON 数组。全部命令都在仓库根目录执行，不需要启动服务。
>
> 相关文档：[query CLI 实战指南](query-cli-guide.md)（完整过滤语法）、
> [可运行示例 `example/query-agg`](../example/query-agg/README.md)、
> [性能基准 §11](benchmarks.md)（聚合/导出实测数据）。

## 1. 准备数据与 CLI

```bash
go run ./example/query-agg -dir ./traces-agg
go build -o ./bin/tracekit ./cmd/tracekit
```

生成器会写出 `traces-agg/tracekit-*.ndjson`，默认 200 条事件，三类事件混合：

| 事件 | 数量 | 可用于聚合的字段 |
| --- | ---: | --- |
| `http.request.end` | 120 | `bytes`、`dur`、`status` |
| `queue.enqueue` | 40 | `bytes`、`dur`、`len` |
| `db.query` | 40 | `bytes`、`dur`、`rows` |

第一行的 `bytes=` 是文件总字节数，会随时间戳小数位数略有变化；事件数与
各字段值固定，因此下面所有聚合结果都可以原样复现。

## 2. 先看总数：`--agg count`

```bash
./bin/tracekit query --dir ./traces-agg --agg count --format text
```

```text
count = 200  events=200 samples=200 skipped=0
```

`--agg` 只输出汇总行，不输出逐条事件。`count` 与字段无关，`--agg-field`
会被忽略。三个计数的含义：

- `events`：过滤命中的事件数；
- `samples`：真正参与数值计算的事件数（`count` 与 `events` 相同）；
- `skipped`：字段缺失或非数值、因而没有参与计算的事件数。

## 3. 按维度分组：`--group-by event`

```bash
./bin/tracekit query --dir ./traces-agg --agg count --group-by event --top 3 --format text
```

```text
count group=event:http.request.end = 120  events=120 samples=120 skipped=0
count group=event:db.query = 40  events=40 samples=40 skipped=0
count group=event:queue.enqueue = 40  events=40 samples=40 skipped=0
```

分组结果先按 `value` 降序、再按组名升序排序，最后才用 `--top N` 截断；
`--top 0`（默认）保留全部组。`--group-by` 支持
`level|event|trace|span|parent|kv:KEY`。

按级别计数并输出 JSONL，适合直接交给脚本：

```bash
./bin/tracekit query --dir ./traces-agg --agg count --group-by level --format jsonl
```

```text
{"agg":"count","field":"","group_by":"level","group":"info","events":166,"samples":166,"skipped":0,"value":166}
{"agg":"count","field":"","group_by":"level","group":"warn","events":16,"samples":16,"skipped":0,"value":16}
{"agg":"count","field":"","group_by":"level","group":"debug","events":14,"samples":14,"skipped":0,"value":14}
{"agg":"count","field":"","group_by":"level","group":"error","events":4,"samples":4,"skipped":0,"value":4}
```

任意 kv 字段都可以分组；字段缺失的事件归入 `(missing)`，不会被丢掉：

```bash
./bin/tracekit query --dir ./traces-agg --agg count --group-by kv:table --format text
```

```text
count group=kv:table:(missing) = 160  events=160 samples=160 skipped=0
count group=kv:table:items = 20  events=20 samples=20 skipped=0
count group=kv:table:orders = 20  events=20 samples=20 skipped=0
```

## 4. 数值聚合：`sum` / `avg` / `p50` / `p90` / `p95` / `p99`

`sum`、`avg`、`p50`/`p90`/`p95`/`p99` 都要求 `--agg-field` 指向数值字段，默认是
`dur`。百分位统一用 nearest-rank：排序后取第 `ceil(p*n)` 个样本，不插值，空样本
返回 0。`dur` 的单位是纳秒，所以 `22000000` 表示 22ms。

按事件名汇总 `bytes`，直接导出 CSV：

```bash
./bin/tracekit query --dir ./traces-agg --agg sum --agg-field bytes --group-by event --format csv
```

```text
agg,field,group_by,group,value,events,samples,skipped
sum,bytes,event,db.query,519680,40,40,0
sum,bytes,event,http.request.end,73260,120,120,0
sum,bytes,event,queue.enqueue,4020,40,40,0
```

按事件名看 `dur` 的 p95（nearest-rank，取排序后第 `ceil(0.95*n)` 个样本）：

```bash
./bin/tracekit query --dir ./traces-agg --agg p95 --agg-field dur --group-by event --top 3 --format text
```

```text
p95 dur group=event:http.request.end = 22000000  events=120 samples=120 skipped=0
p95 dur group=event:db.query = 10000000  events=40 samples=40 skipped=0
p95 dur group=event:queue.enqueue = 6000000  events=40 samples=40 skipped=0
```

`avg` 同样可以输出 JSON 数组；浮点值保留完整精度：

```bash
./bin/tracekit query --dir ./traces-agg --agg avg --agg-field dur --group-by event --format json-array
```

```text
[{"agg":"avg","field":"dur","group_by":"event","group":"http.request.end","events":120,"samples":120,"skipped":0,"value":11716666.666666666},{"agg":"avg","field":"dur","group_by":"event","group":"db.query","events":40,"samples":40,"skipped":0,"value":4975000},{"agg":"avg","field":"dur","group_by":"event","group":"queue.enqueue","events":40,"samples":40,"skipped":0,"value":3025000}]
```

缺失或非数值字段会计入 `skipped`，不会当作 `0` 参与计算。因此看到
`skipped > 0` 时，先检查字段名和该事件的 kv 类型。

## 5. 导出逐条事件

`--format csv` 固定输出
`ts,ts_ns,level,event,trace,span,parent,kv`，`kv` 是紧凑 JSON 列，任意字段
都不会丢：

```bash
./bin/tracekit query --dir ./traces-agg --format csv --limit 1
```

```text
ts,ts_ns,level,event,trace,span,parent,kv
<ts>,<ts_ns>,error,http.request.end,0x1000,0x2000,,"{""bytes"":512,""dur"":1000000,""method"":""POST"",""path"":""/api/v1/items/0"",""status"":500}"
```

`<ts>` / `<ts_ns>` 是本次运行的真实时间戳；其余字段与上面一致。

`--format json-array` 输出一个 JSON 数组，适合一次性加载或批量导出：

```bash
./bin/tracekit query --dir ./traces-agg --format json-array --limit 2
```

```text
[{"v":1,"ts":"...","ts_ns":...,"level":"error","trace":"0x1000","span":"0x2000","parent":"0","event":"http.request.end","kv":{...}},{"v":1,...,"event":"http.request.end","kv":{...}}]
```

空结果也会保留格式约定。CSV 仍输出表头：

```bash
./bin/tracekit query --dir ./traces-agg --event does.not.exist --format csv
```

```text
ts,ts_ns,level,event,trace,span,parent,kv
```

JSON 数组输出 `[]`：

```bash
./bin/tracekit query --dir ./traces-agg --event does.not.exist --format json-array
```

```text
[]
```

`csv`、`json-array` 与默认的 `jsonl` 只改变输出格式，不改变过滤、顺序或
`--limit` 语义；事件输出和聚合输出都适用。

## 6. 在脚本里保存结果

命令的标准输出就是数据本身（没有额外提示行），因此可以直接重定向或接管道：

```bash
./bin/tracekit query --dir ./traces-agg --agg sum --agg-field bytes \
  --group-by event --format csv > bytes-by-event.csv

./bin/tracekit query --dir ./traces-agg --format json-array --limit 100 > events.json
```

聚合 CSV 的列是
`agg,field,group_by,group,value,events,samples,skipped`；事件 CSV 的列是
`ts,ts_ns,level,event,trace,span,parent,kv`。两者都带表头，便于表格工具
或 BI 直接读取。

## 7. 验证与继续阅读

生成器、CLI 行为和本教程中的命令都有测试覆盖：

```bash
go test ./example/query-agg -v
go test . -run 'TestDocsAggregationTutorial' -v
```

- 完整过滤、时间窗、输出格式：[query CLI 实战指南](query-cli-guide.md)。
- 可运行示例与预期输出：[`example/query-agg`](../example/query-agg/README.md)。
- 10 MB / 100 MB 聚合与导出耗时：[性能基准](benchmarks.md)。
- Python 读写端的 `aggregate`/`aggregate_groups`：[Python SDK](../sdk/python/README.md)。
