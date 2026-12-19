# 查询示例索引

> 本页把常用查询按“想做什么”组织成可复制命令，作为
> [query CLI 实战指南](query-cli-guide.md) 的示例索引。
> 语法细节、字段语义和性能建议以实战指南为准；每类示例都标注了深入阅读的
> 文档或可运行项目。

## 0. 准备一份数据

```bash
# 构建 CLI
go build -o ./bin/tracekit ./cmd/tracekit

# 确定性生成 2000 条事件（http.*、queue.*、db.query、cache.*、ext.call）
go run ./example/demo/seed -dir ./traces -events 2000 -seed 7

# 先确认目录可查、事件名和级别分布
./bin/tracekit stats --dir ./traces --by event --top 10
```

生成器会写入 `traces/tracekit-*.ndjson`，包含慢调用、5xx、队列丢弃和错误路径。
同一份数据可以跑完下面的全部命令；换成自己的目录时替换 `--dir` 即可。

## 1. 按任务查

| 想做什么 | 从这里开始 | 细节 |
| --- | --- | --- |
| 看最近有哪些错误/告警 | `--last 15m --level warn --format text` | [场景 1](query-cli-guide.md#场景-1最近告警错误速览) |
| 跟一条 trace 的全链路 | `--trace 0x... --format text` | [场景 2](query-cli-guide.md#场景-2单条-trace-的全链路) |
| 按业务字段组合过滤 | `--event 'queue.*' --kv 'queue=inbound' --kv 'len>=1000'` | [场景 3](query-cli-guide.md#场景-3按业务字段组合过滤) |
| 接管道/实时过滤 | `tail -f ... \| tracekit query - ...` | [场景 4](query-cli-guide.md#场景-4放进管道实时或压缩历史) |
| 看 p95/avg/sum 而不是逐条 | `--agg p95 --agg-field dur` | [场景 5](query-cli-guide.md#场景-5用聚合看延迟而不是逐条翻日志) |
| 导出 CSV/JSON 数组 | `--format csv` / `--format json-array` | [聚合与导出教程](aggregation-export-tutorial.md) |

## 2. 过滤

### 2.1 事件名与级别

```bash
# 事件名精确匹配
./bin/tracekit query --dir ./traces --event 'db.query' --format table

# glob：queue.* 不匹配 queue 本身
./bin/tracekit query --dir ./traces --event 'queue.*' --format logfmt

# 最低级别（warn 及以上）
./bin/tracekit query --dir ./traces --last 1h --level warn --format table

# 精确级别集合，不含 info/debug/fatal
./bin/tracekit query --dir ./traces --last 1h --levels warn,error --format table
```

### 2.2 业务字段

```bash
# 5xx HTTP 请求（数值比较）
./bin/tracekit query --dir ./traces --event 'http.request.done' \
  --kv 'status>=500' --format logfmt

# 慢 DB 查询：duration 直接写 5ms，不必换算纳秒
./bin/tracekit query --dir ./traces --event 'db.query' \
  --kv 'dur>=5ms' --format text

# 失败且错误信息含 deadlock（两个条件 AND）
./bin/tracekit query --dir ./traces --event 'db.query' \
  --kv 'ok=false' --kv 'err~deadlock' --format table

# 存在/不存在 reason 字段
./bin/tracekit query --dir ./traces --event 'queue.drop' --kv reason --format logfmt
./bin/tracekit query --dir ./traces --event 'queue.*' --kv '!reason' --format logfmt
```

字段语义提醒：`=`/`!=` 是字符串比较；`!=`、`!~`、`!exists` 对缺失字段为真；
大小/时长比较只对数值或 duration 生效；字段名和事件名区分大小写。

### 2.3 时间窗

```bash
# 最近 10 分钟
./bin/tracekit query --dir ./traces --last 10m --format text

# 30 分钟前到 5 分钟前
./bin/tracekit query --dir ./traces --since 30m --until 5m --format text

# 绝对时间（推荐带 Z）
./bin/tracekit query --dir ./traces \
  --since 2026-12-12T02:00:00Z --until 2026-12-12T03:00:00Z --format text
```

### 2.4 trace / span / parent

```bash
# 全链路
./bin/tracekit query --dir ./traces --trace 0x9f0000000000000a --format table

# 某个 span 的直接子事件
./bin/tracekit query --dir ./traces --parent 0x5a00000000000091 --format table

# 已知 span id 时直接定位
./bin/tracekit query --dir ./traces --span 0x5a00000000000093 --format text
```

## 3. 输出与导出

```bash
# 人眼排查
./bin/tracekit query --dir ./traces --last 15m --level warn --format text

# 横向扫读
./bin/tracekit query --dir ./traces --last 15m --level warn --format table

# grep/awk 友好
./bin/tracekit query --dir ./traces --last 15m --level warn --format logfmt

# 只取前 20 条确认字段
./bin/tracekit query --dir ./traces --level error --limit 20 --format text

# 默认 JSONL 接 jq
./bin/tracekit query --dir ./traces --level error \
  | jq -c '{ts, event, trace, kv}'

# 事件 CSV / JSON 数组导出
./bin/tracekit query --dir ./traces --level error --format csv > errors.csv
./bin/tracekit query --dir ./traces --level error --format json-array > errors.json

# 给 CI 留一行扫描计数（stderr）；stdout 仍是纯 JSONL 或任意导出格式
./bin/tracekit query --dir ./traces --event 'queue.*' --stats > matches.jsonl
```

`--stats` 的 stderr 行包含 `files`、`index_skipped`、`lines`、`bad_lines`、
`skipped`、`matched`，与 SDK 的 `ScanStats` 同名同义；stdin 时前两项为 `0`。
严格模式坏行失败时仍输出失败前计数，扫描前校验失败则不输出。详见
[query CLI 实战指南](query-cli-guide.md#14-输出格式)。

`--limit` 取的是扫描顺序的前 N 条，不是最近 N 条；要最近 N 条请先缩小时间窗，
或使用 `tracekit tail -f=false -n N` 的快照模式。

## 4. 聚合查询实战

> 目标：先用聚合回答“慢不慢、错在哪、量多大”，再决定要不要逐条看事件。
> 下面 3 条命令都可直接复制，输出来自第 0 节的 `-seed 7` 数据；换目录时只改
> `--dir`。更多配方（含 `avg`、按服务分组与 Python 对照）见
> [聚合查询实战配方](query-aggregation-examples.md)。

`--agg` 支持 `count|sum|avg|p50|p90|p95|p99`，`--agg-field` 默认 `dur`，
`--group-by` 支持 `level|event|trace|span|parent|kv:KEY`，`--top` 在排序后截断。
下文以 p95 为例；其余百分位同样按 nearest-rank 取排序后第 `ceil(p*n)` 个样本。

### 4.1 延迟尾部：按状态码看 p95

```bash
./bin/tracekit query --dir ./traces --event 'http.request.done' \
  --agg p95 --agg-field dur --group-by 'kv:status' --top 5 --format text
```

```text
p95 dur group=kv:status:404 = 39442169  events=12 samples=12 skipped=0
p95 dur group=kv:status:500 = 35635444  events=11 samples=11 skipped=0
p95 dur group=kv:status:200 = 33261873  events=260 samples=260 skipped=0
```

`dur` 的单位是纳秒；404/500 的 p95 反而高于 200，说明错误路径更慢。下一步用
`--kv 'status>=500' --format text` 抽几条现场，结合 `err` 字段确认根因。

### 4.2 错误分布：谁在刷错

```bash
./bin/tracekit query --dir ./traces --level error \
  --agg count --group-by event --top 10 --format text
```

```text
count group=event:http.request.done = 11  events=11 samples=11 skipped=0
count group=event:db.query = 6  events=6 samples=6 skipped=0
count group=event:ext.call = 4  events=4 samples=4 skipped=0
```

先按事件名定位刷屏者，再把 `--group-by event` 换成 `kv:svc` 或 `kv:status`
做二次分组，就能回答“错误来自哪条链路、集中在哪个下游”。

### 4.3 量级与导出：按状态码汇总响应字节

```bash
./bin/tracekit query --dir ./traces --event 'http.request.done' \
  --agg sum --agg-field bytes --group-by 'kv:status' --format csv
```

```csv
agg,field,group_by,group,value,events,samples,skipped
sum,bytes,kv:status,200,1029640,260,260,0
sum,bytes,kv:status,500,54814,11,11,0
sum,bytes,kv:status,404,39575,12,12,0
```

CSV 表头固定，适合直接导入表格或 BI；需要落盘时在命令末尾加
`> http-bytes-by-status.csv` 即可。

聚合行含义：`events` 是命中数，`samples` 是参与计算的数值数，`skipped` 是缺失
或非数值字段数；`p50`/`p90`/`p95`/`p99` 用 nearest-rank（`ceil(p*n)`，不插值），
没有样本时 `value=0`。完整语义见
[query CLI 实战指南](query-cli-guide.md#15-聚合) 与
[聚合与导出教程](aggregation-export-tutorial.md)。

## 5. 管道与实时

```bash
# 实时跟随，只保留入站队列
tail -f /var/log/tracekit/*.ndjson \
  | ./bin/tracekit query - --event 'queue.*' --kv 'len>=64' --format logfmt \
  | grep 'queue=inbound'

# 解压历史分段后查询
zcat /var/log/tracekit/old.ndjson.gz \
  | ./bin/tracekit query - --since 2026-12-12T00:00:00Z --format text

# 过滤结果再喂给 query：先按级别缩小，再按字段收窄
./bin/tracekit query --dir ./traces --level error \
  | ./bin/tracekit query - --kv 'err~timeout'
```

`-` 必须是唯一输入源；stdin 的 EOF 会解析最后一行，文件输入的半行会被忽略；
不自动解压 gzip，先 `zcat`/`gunzip -c`。

## 6. 统计与跟随

```bash
# 按事件名汇总，先看量和分布
./bin/tracekit stats --dir ./traces --by event --top 10

# 按 trace/span 找热点，JSON 给脚本
./bin/tracekit stats --dir ./traces --by trace --top 5 --json
./bin/tracekit stats --dir ./traces --by level --json

# 跟随单个项目子目录
./bin/tracekit tail --dir /var/log/tracekit --project platoon --level warn

# 最近 5 条告警快照，直接以表格扫读（--format 与 query 对齐）
./bin/tracekit tail --dir ./traces -f=false -n 5 --level warn --format table
```

## 7. SQLite 历史库

```bash
# 一次性补齐（幂等）
./bin/tracekit bridge sync  --db ./trace.db --dir ./traces

# 持续跟随新内容
./bin/tracekit bridge sync  --db ./trace.db --dir ./traces --from end --watch --quiet

# 查询/统计（--format 与 query 对齐，--raw 保留原始 NDJSON 行）
./bin/tracekit bridge query --db ./trace.db --level warn --last 1h
./bin/tracekit bridge query --db ./trace.db --level warn --last 1h --format table
./bin/tracekit bridge stats --db ./trace.db --by event --top 10
./bin/tracekit bridge info  --db ./trace.db --json
```

## 8. 可运行示例与教程

| 资源 | 内容 |
| --- | --- |
| [`example/demo`](../example/demo/README.md) | 确定性事件生成器与查询演练，本页数据来源 |
| [`example/query-agg`](../example/query-agg/README.md) | `count`、`--group-by`、CSV/JSON 导出的可运行 quickstart |
| [聚合与导出教程](aggregation-export-tutorial.md) | 从生成数据到 `sum`/`avg`/`p95` 和导出的分步教程，命令有测试守卫 |
| [stats / tail / agg 命令示例](query-stats-tail-agg.md) | 三类非逐条查询各 ≥2 条可复制命令，含有界快照与 JSON/CSV |
| [聚合查询实战配方](query-aggregation-examples.md) | stats 3 条、tail 3 条、agg 5 条可复制命令，附可核对输出与排障链 |
| [查询输出稳定性](query-output-stability.md) | 扫描/并列排序、CSV/JSON 固定顺序与三次运行逐字节验证 |
| [`example/query-stability`](../example/query-stability/README.md) | 固定时间戳/并列值/缺字段的稳定性数据与端到端测试 |
| [query CLI 实战指南](query-cli-guide.md) | 语法权威说明、5 个典型场景、性能提示与错误表 |
| [CLI API 参考](api-reference/cli.md) | 全部子命令、参数和退出码 |
| [性能基准](benchmarks.md) | 10 MB/100 MB 查询、聚合与导出的实测数据 |

## 9. 相关文档

- 过滤与时间窗：[P1 查询扩展](p1-query-extras.md)、[P2 查询加固](p2-query-hardening.md)
- 输出格式/stdin：[P3 查询 UX](p3-query-ux.md)、[T-07 CLI UX](t07-query-cli-ux.md)
- stats/tail/agg 可复制命令：[stats / tail / agg 命令示例](query-stats-tail-agg.md)
- 聚合与 SDK 错误语义：[T-09 聚合与打磨](t09-query-polish.md)
- 输出排序与重复运行：[查询输出稳定性](query-output-stability.md)
- 历史 SQLite 查询：[SQLite 桥](p5-bridge.md)
- 文档入口：[tracekit 文档导航](index.md)
