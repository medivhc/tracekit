# 聚合查询实战配方：stats / tail / agg

> 目标：不逐条翻日志，先用 `stats` 看量和分布，用 `tail` 抓最近现场，再用
> `tracekit query --agg` 做分组、分位数和求和。本页给出 **stats 3 条、tail 3 条、
> agg 7 条、事件导出 2 条**可直接复制的命令，每条都说明用途并附可核对输出。
>
> 与 [stats / tail / agg 命令示例](query-stats-tail-agg.md)（按命令列语法）互为
> 补充；过滤语法、参数细节以 [query CLI 实战指南](query-cli-guide.md) 为准。
> 第 4 节把同一批聚合配方映射到 Python SDK 的 `Reader`，方便脚本与批处理直接复用。

## 0. 准备一份确定性数据

```bash
# 构建 CLI
go build -o ./bin/tracekit ./cmd/tracekit

# 生成 2000 条演示事件（固定 seed，输出可重复）
go run ./example/demo/seed -dir ./traces -events 2000 -seed 7

# 确认目录可查
./bin/tracekit stats --dir ./traces --by event --top 3
```

```text
segments	3
events	2000
...
event	cache.get=283 db.query=283 ext.call=283
```

固定 `-seed 7` 下是 2000 条事件、283 条 trace、3 个分段；下文命令都从仓库根
目录执行。数据里包含 5xx、慢 DB、deadlock、外部调用 timeout 等路径，因此同一条
聚合命令能看到有意义的分布。

## 1. stats：先确认量、级别和热点

`stats` 不做逐条格式化，适合作为排障第一步。`--by level|event|trace|span`，
`--top N` 截断（0 = 全部），`--json` 给脚本。

### 1.1 事件量 Top 3：谁在刷屏

```bash
./bin/tracekit stats --dir ./traces --by event --top 3
```

```text
segments	3
events	2000
...
event	cache.get=283 db.query=283 ext.call=283
```

Top 3 都是 283 条；把 `--top` 调到 5 还会看到 `http.request.start`/`done`，也是
各 283，与 283 条 trace 一一对应。如果某个事件远高于其它事件，通常是重试循环
或日志打点重复。

### 1.2 级别分布：错误占比是否异常

```bash
./bin/tracekit stats --dir ./traces --by level --top 4
```

```text
level	info=1347 debug=566 warn=66 error=21
```

`error` 只占约 1%，`warn` 约 3%；排障时可以先用 `--last 15m` 只看最近窗口，
再和这个全天分布对照。

### 1.3 每条 trace 的事件数 Top 5：找长链路

```bash
./bin/tracekit stats --dir ./traces --by trace --top 5
```

```text
trace	0x9f00000000000017=8 0x9f0000000000003b=8 0x9f00000000000049=8
	0x9f0000000000004a=8 0x9f0000000000004c=8
```

（实际输出为一行，上面为排版折行。）Top 5 都是 8 条事件，说明演示数据里最长的
请求包含 8 个 span/事件；拿到 trace id 后可直接用
`query --trace 0x... --format text` 展开全链路。

## 2. tail：抓最近几条现场样本

> `tail` 默认持续跟随（`-f=true`）。本页全部使用 **`-f=false` 有界快照**，
> 命令执行完就退出，适合复制进脚本或文档。`-n` 是初始匹配行数；`--last`
> 不支持，时间窗请用 `--since`/`--until`。

### 2.1 最近 4 条 5xx：先看完整错误字段

```bash
./bin/tracekit tail --dir ./traces -f=false -n 4 \
  --event 'http.request.done' --kv 'status>=500' --json
```

```text
{"v":1,"ts":"...","ts_ns":...,"level":"error","trace":"0x9f00000000000094","span":"0x5a00000000000931","parent":"0","event":"http.request.done","kv":{"bytes":1872,"dur":29195667,"err":"upstream_failed","method":"GET","ok":false,"path":"/api/v1/items/950","peer":"10.5.154.190","status":500,"svc":"gateway"}}
```

（只展示 1 条，实际输出 4 行。）每条命中都是完整事件；`err=upstream_failed`、
`svc`、`peer`、`path` 能直接指向失败的服务和上游。接 `jq` 可以只保留关键字段：

```bash
./bin/tracekit tail --dir ./traces -f=false -n 4 \
  --event 'http.request.done' --kv 'status>=500' --json \
  | jq -c '{ts, svc: .kv.svc, status: .kv.status, err: .kv.err, path: .kv.path}'
```

### 2.2 最近 4 条慢 DB：定位慢查询

```bash
./bin/tracekit tail --dir ./traces -f=false -n 4 \
  --event 'db.query' --kv 'dur>=5ms' --json
```

```text
{"v":1,"ts":"...","ts_ns":...,"level":"info","trace":"0x9f00000000000118","span":"0x5a00000000001173","parent":"0x5a00000000001171","event":"db.query","kv":{"dur":7403993,"ok":true,"op":"select","rows":10,"svc":"checkout","table":"items"}}
```

（只展示 1 条，实际输出 4 行。）`dur` 单位是纳秒，`7403993` 即约 7.4 ms；
`op`、`table`、`rows` 用来判断是全表扫描还是批量读取。命中不足 4 条时会返回
全部命中，不会报错。

### 2.3 最近 5 条 error：不限定事件名

```bash
./bin/tracekit tail --dir ./traces -f=false -n 5 --level error --json
```

```text
{"v":1,...,"level":"error","event":"db.query","kv":{"err":"deadlock",...}}
{"v":1,...,"level":"error","event":"http.request.done","kv":{"err":"upstream_failed",...}}
{"v":1,...,"level":"error","event":"ext.call","kv":{"err":"timeout",...}}
...
```

不写 `--event` 时会把 DB deadlock、HTTP 5xx、外部调用 timeout 一起带出来，
适合在不知道根因事件名时先扫一遍。

## 3. agg：把问题变成分组数字

`--agg count|sum|avg|p50|p90|p95|p99`，`--agg-field` 默认 `dur`，
`--group-by level|event|trace|span|parent|kv:KEY`，`--top` 在排序后截断。
`sum`/`avg`/`p50`/`p90`/`p95`/`p99` 只统计数值字段；缺失或非数值会计入 `skipped`。

### 3.1 按状态码看 p95 延迟

```bash
./bin/tracekit query --dir ./traces --event 'http.request.done' \
  --agg p95 --agg-field dur --group-by kv:status --top 5 --format text
```

```text
p95 dur group=kv:status:404 = 39442169  events=12 samples=12 skipped=0
p95 dur group=kv:status:500 = 35635444  events=11 samples=11 skipped=0
p95 dur group=kv:status:200 = 33261873  events=260 samples=260 skipped=0
```

404/500 的 p95 比 200 高约 7–19%，说明失败请求往往也是慢请求；先修错误路径
通常能同时改善尾延迟。

### 3.2 错误按事件名计数

```bash
./bin/tracekit query --dir ./traces --level error \
  --agg count --group-by event --top 10 --format text
```

```text
count group=event:http.request.done = 11  events=11 samples=11 skipped=0
count group=event:db.query = 6  events=6 samples=6 skipped=0
count group=event:ext.call = 4  events=4 samples=4 skipped=0
```

`http.request.done` 的 11 条正好对应 5xx 请求；`db.query` 的 6 条包含
deadlock，`ext.call` 的 4 条是 timeout。分组后可以判断是入口错误还是依赖错误。

### 3.3 按状态码汇总响应字节（CSV）

```bash
./bin/tracekit query --dir ./traces --event 'http.request.done' \
  --agg sum --agg-field bytes --group-by kv:status --format csv
```

```text
agg,field,group_by,group,value,events,samples,skipped
sum,bytes,kv:status,200,1029640,260,260,0
sum,bytes,kv:status,500,54814,11,11,0
sum,bytes,kv:status,404,39575,12,12,0
```

`events` 是命中数，`samples` 是真正参与计算的数值数，`skipped` 是字段缺失或
非数值的数量。CSV 带表头，可直接重定向到文件或交给表格工具。

### 3.4 按表看 DB 平均耗时

```bash
./bin/tracekit query --dir ./traces --event 'db.query' \
  --agg avg --agg-field dur --group-by kv:table --format text
```

```text
avg dur group=kv:table:items = 6266658.989399293  events=283 samples=283 skipped=0
```

演示数据只有 `items` 一张表，平均值约 6.27 ms；换成真实数据后，这个分组能快速
指出哪张表拖慢了请求。缺失 `table` 字段的事件会归入 `(missing)`，不会丢失。

### 3.5 按服务统计 HTTP 请求量

```bash
./bin/tracekit query --dir ./traces --event 'http.request.done' \
  --agg count --group-by kv:svc --top 5 --format text
```

```text
count group=kv:svc:search = 75  events=75 samples=75 skipped=0
count group=kv:svc:checkout = 74  events=74 samples=74 skipped=0
count group=kv:svc:gateway = 68  events=68 samples=68 skipped=0
count group=kv:svc:worker = 66  events=66 samples=66 skipped=0
```

四个服务的请求量接近，说明演示流量是均匀分配的；真实环境里如果某个服务占比
突然升高，再结合 `p95` 和 `error` 分组就能判断是流量倾斜还是故障扩散。

### 3.6 单组计数：过滤后有多少条

不带 `--group-by` 时只输出一行总数，适合在分组前确认过滤条件命中了多少：

```bash
./bin/tracekit query --dir ./traces --event 'db.query' --agg count --format text
```

```text
count = 283  events=283 samples=283 skipped=0
```

`events` 是过滤后的命中数；先看这个数，再用 `--group-by` 拆分会更容易判断
分组是否把数据分干净。

### 3.7 按事件名比较平均耗时

把 `--group-by event` 和 `--agg avg` 组合，可以横向比较不同事件的平均耗时：

```bash
./bin/tracekit query --dir ./traces --agg avg --agg-field dur --group-by event --top 4 --format text
```

```text
avg dur group=event:http.request.done = 22924273.017667845  events=283 samples=283 skipped=0
avg dur group=event:ext.call = 9873161.392226148  events=283 samples=283 skipped=0
avg dur group=event:db.query = 6266658.989399293  events=283 samples=283 skipped=0
avg dur group=event:queue.retry = 3284919.5789473685  events=19 samples=19 skipped=0
```

入口 HTTP 的平均耗时最高，外部调用次之；`queue.retry` 只有 19 条，样本少，
结论要结合 `events`/`samples` 一起看。

### 3.8 批量导出：CSV 与 JSON 数组

`query --format csv|json-array` 也是聚合结果的批处理出口；先加 `--limit`
抽样核对列顺序，再去掉限制重定向到文件。事件 CSV 的 `parent` 在无父 span
时留空，`kv` 是紧凑 JSON 列。

```bash
./bin/tracekit query --dir ./traces --event 'http.request.done' --format csv --limit 2
```

```text
ts,ts_ns,level,event,trace,span,parent,kv
2026-...Z,1797158228411601229,info,http.request.done,0x9f00000000000001,0x5a00000000000001,,"{""bytes"":1711,...}"
2026-...Z,1797158231583543891,info,http.request.done,0x9f00000000000002,0x5a00000000000011,,"{""bytes"":3465,...}"
```

`json-array` 的整个输出是一个合法 JSON 文档，适合直接交给
`jq`、BI 或对象存储：

```bash
./bin/tracekit query --dir ./traces --event 'http.request.done' --format json-array --limit 1
```

```text
[{"v":1,"ts":"...","ts_ns":...,"level":"info","trace":"0x9f00000000000001",
  "span":"0x5a00000000000001","parent":"0","event":"http.request.done","kv":{...}}]
```

（实际输出为一行。）大结果集建议不带 `--limit` 直接重定向，或改用 Python
的流式 `Reader.export`（见 4.3），避免先在内存里拼出整批事件。

## 4. Python SDK 对照：同一份数据，不用起子进程

上面的 CLI 配方都能用 Python SDK 的 `Reader` 直接跑：纯标准库、与 CLI 共享
过滤与聚合语义，不需要安装 `tracekit` 二进制。先让 Python 找到 SDK：

```bash
export PYTHONPATH=sdk/python
```

```python
from tracekit_embed import Reader, agg_results_to_csv

reader = Reader("./traces")   # 与 CLI 的 --dir ./traces 指向同一批分段
```

`Reader.aggregate_groups(mode=..., field=..., group_by=..., top=..., **filter)`
对应 `query --agg ... --agg-field ... --group-by ... --top ...`；返回
`AggResult` 列表，字段与 CLI 的聚合 JSON 行一一对应：
`agg / field / group_by / group / value / events / samples / skipped`。

### 4.1 分组聚合：p95、错误计数、平均耗时

```python
# 3.1 按状态码看 p95 延迟（数值与 CLI 完全一致）
for row in reader.aggregate_groups(
    mode="p95", field="dur",
    event="http.request.done", group_by="kv:status", top=5,
):
    print("p95 dur group=kv:status:%s = %d  events=%d samples=%d skipped=%d" % (
        row.group, row.value, row.events, row.samples, row.skipped))
# p95 dur group=kv:status:404 = 39442169  events=12 samples=12 skipped=0
# p95 dur group=kv:status:500 = 35635444  events=11 samples=11 skipped=0
# p95 dur group=kv:status:200 = 33261873  events=260 samples=260 skipped=0

# 3.2 错误按事件名计数（min_level 对应 CLI 的 --level error）
for row in reader.aggregate_groups(
    mode="count", min_level="error", group_by="event", top=10,
):
    print("count group=event:%s = %d  events=%d" % (
        row.group, row.value, row.events))
# count group=event:http.request.done = 11  events=11
# count group=event:db.query = 6  events=6
# count group=event:ext.call = 4  events=4

# 3.4 按表看 DB 平均耗时
for row in reader.aggregate_groups(
    mode="avg", field="dur", event="db.query", group_by="kv:table",
):
    print("avg dur group=kv:table:%s = %.3f  events=%d" % (
        row.group, row.value, row.events))
# avg dur group=kv:table:items = 6266658.989  events=283
```

单组统计可省略 `group_by`，改用 `reader.aggregate(mode="p95", field="dur")`；
`--top` 的排序（value 降序、并列按 group 升序）与 `skipped` 语义和 CLI 相同。

### 4.2 CSV 导出与 CLI 字节一致

```python
rows = reader.aggregate_groups(
    mode="sum", field="bytes",
    event="http.request.done", group_by="kv:status",
)
print(agg_results_to_csv(rows), end="")
```

```text
agg,field,group_by,group,value,events,samples,skipped
sum,bytes,kv:status,200,1029640,260,260,0
sum,bytes,kv:status,500,54814,11,11,0
sum,bytes,kv:status,404,39575,12,12,0
```

`agg_results_to_csv` 与 `tracekit query --format csv` 使用同一列顺序和数值格式，
可以直接替换输出，而不是自己拼表头。聚合行需要 JSON 时用
`row.to_json()`（或 `[r.to_dict() for r in rows]` 配合 `json.dumps`）。

### 4.3 批量导出与 CLI 字节一致

`Reader.export` 与 `query --format ...` 共用同一套编码器，路径模式默认原子
写入且拒绝覆盖，也可以传可写流：

```python
from tracekit_embed import Reader

stats = Reader("./traces").export(
    "./http-done.csv", format="csv",
    event="http.request.done", columns=["ts", "level", "event", "kv"],
    limit=2, overwrite=True)
print(stats.matched, stats.written, stats.bytes)
# 2 2 1804
```

`format` 支持 `jsonl`、`json-array`、`csv`，`gzip=True` 直接压出 `.gz`；
过滤参数与 `aggregate_groups` 相同。`ExportStats` 的 `elapsed` 单位为秒，
其余字段与 Go SDK 同名同义。

### 4.4 CLI → Python SDK 对照表

| CLI | Python SDK |
| --- | --- |
| `--event 'http.*'` | `event="http.*"` |
| `--level error` | `min_level="error"`（精确集合用 `levels="warn,error"`） |
| `--agg p95 --agg-field dur` | `mode="p95", field="dur"` |
| `--group-by kv:status` | `group_by="kv:status"` |
| `--top 5` | `top=5` |
| `--format text` | 迭代 `AggResult`，按 `group/value/events` 自行格式化 |
| `--format csv` | `agg_results_to_csv(rows)` |
| `--format jsonl`（聚合行） | `row.to_json()` |
| `--since 10m --until now` | `since="10m", until="now"` |
| `--format csv` / `json-array`（事件） | `reader.export(path, format=...)` |

完整可运行示例（自带确定性数据，不依赖本页的 `./traces`）：

```bash
PYTHONPATH=sdk/python python3 sdk/python/examples/aggregate_report.py
```

> Python 侧参数名是 `min_level`（CLI 为 `--level`）、`field`（`--agg-field`）、
> `group_by`（`--group-by`）；读侧默认在坏行上抛 `QueryError`，设
> `skip_bad=True` 可跳过。契约细节见 [Python 读侧契约](sdk-py-contract.md)。

## 5. 一条排障链

1. `stats --by event --top 3`：确认哪个事件量最大、是否刷屏；
2. `stats --by level`：看 error/warn 占比是否异常；
3. `query --level error --agg count --group-by event`：把错误归到事件名；
4. `query --event ... --agg p95 --group-by kv:status`：确认错误路径是否更慢；
5. `tail -f=false -n 4 --event ... --kv ... --json`：抓几条完整事件核对字段；
6. 需要持续观察时再改成 `tail ... -n 0`（`Ctrl-C` 退出）。

## 6. 校验

```bash
go build ./... && go vet ./...
go test . -run 'TestDocsQueryAggregationExamples' -v
scripts/verify-docs.sh

# Python 对照段：同一份 ./traces 可直接读回
PYTHONPATH=sdk/python python3 -c 'from tracekit_embed import Reader; print(Reader("./traces").count(event="http.request.done"))'
```

`TestDocsQueryAggregationExamples` 会生成同一份数据、构建真实 CLI，并逐条执行
本页 stats/tail/agg 示例；`TestDocsLinkIntegrity`、`TestDocsIndexCoversAllDocs`
与 `TestMkdocsSiteConfig` 保证站内链接、索引入口和 mkdocs 导航没有死链。

## 7. 相关文档

- [stats / tail / agg 命令示例](query-stats-tail-agg.md)：按命令列语法的速查页。
- [聚合与导出教程](aggregation-export-tutorial.md)：从 `count` 到 `sum`/`avg`/`p50`/`p90`/`p95`/`p99` 百分位
  再到 CSV/JSON 数组的分步教程。
- [查询示例索引](query-examples.md)：按过滤、导出、管道、SQLite 组织。
- [query CLI 实战指南](query-cli-guide.md)：权威语法、五个场景与错误表。
- [CLI API 参考](api-reference/cli.md)：`stats`/`tail`/`query` 全部参数。
- [查询输出稳定性](query-output-stability.md)：排序、并列与重复运行验证。
