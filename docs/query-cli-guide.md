# tracekit query CLI 实战指南

> 适用：tracekit v0.5.0+（`query` 已支持 `--format jsonl|json-array|csv|text|table|logfmt`、
> `--agg count|sum|avg|p50|p90|p95|p99`、`--group-by`、时间窗与 stdin）
> 目标：把 NDJSON 分段查成可行动的结论。本文给出 **5 个典型查询场景**，以及
> 基于实测数据的性能提示。
>
> 相关实现：[`cmd/tracekit`](../cmd/tracekit)、[`query.go`](../query.go)、
> [`scan.go`](../scan.go)；基准数据见 [`benchmarks.md`](benchmarks.md#5-query-cli-端到端t-09)。

## 0. 五分钟准备

```bash
# 构建 CLI
go build -o ./bin/tracekit ./cmd/tracekit

# 用确定性生成器造一份演示数据（不需要启动服务）
go run ./example/demo/seed -dir ./traces -events 2000 -seed 7

# 先确认目录可查
./bin/tracekit stats --dir ./traces
```

生成器会写出 `traces/tracekit-*.ndjson`，包含 `http.*`、`queue.*`、`db.query`、
`cache.*`、`ext.call` 等事件，以及慢调用、5xx、队列丢弃和错误路径。下面的命令
都可以直接在这份数据上运行；示例输出只保留关键字段。

命令模型：

```text
tracekit query [flags] [segment.ndjson ...]
```

所有过滤条件都是 **AND**。没有过滤条件时输出全部事件；`--limit N` 命中 N 条后
立即停止扫描。

## 1. 快速参考

### 1.1 输入源

| 写法 | 含义 |
| --- | --- |
| `--dir ./traces` | 读取目录下所有 `*.ndjson`，按文件名字典序扫描 |
| `--file a.ndjson` | 指定单个分段；可重复或用逗号分隔（`--file a.ndjson,b.ndjson`） |
| `--file ./traces` | `--file` 也接受目录，等价于把该目录加入扫描 |
| `query -` / `--file -` | 从 stdin 读取 NDJSON；**必须是唯一输入源** |

位置参数等同于 `--file`。`--dir`/`--file` 指向不存在的路径会在扫描前报错，而
不是静默返回空结果；空目录是合法的“暂无数据”。

### 1.2 过滤语法

| 写法 | 含义 |
| --- | --- |
| `--trace ID` / `--span ID` / `--parent ID` | 按 trace/span/parent id 匹配；十进制或 `0x` 十六进制 |
| `--event NAME` | 事件名精确匹配，或 `path.Match` glob：`queue.*`、`*drop*` |
| `--kv k=v` | kv 字段按字符串精确相等 |
| `--kv k!=v` | 不相等；字段缺失也算满足 |
| `--kv k~substr` / `k!~substr` | 子串包含/不包含；缺失字段满足 `!~` |
| `--kv k>=n` / `k<=n` / `k>n` / `k<n` | 数值或 Go duration 比较；非数值字段不匹配 |
| `--kv k` / `--kv '!k'` | 字段存在/不存在 |
| `--level warn` | 最低级别：`trace < debug < info < warn < error < fatal` |
| `--levels warn,error` | 精确级别集合；可重复或逗号分隔，与 `--level` 同时使用时取交集 |
| `--since` / `--until` | 时间窗，含上界；支持 RFC3339、日期、Unix、相对时间 |
| `--last 10m` | 等价于 `--since now-10m --until now` |
| `--skip-bad` | 跳过坏行，适合正在写入/轮转的分段 |

`--kv` 可以重复，重复条件继续按 AND 组合。字段是事件顶层的 `kv` key，不支持
嵌套路径。数值比较会同时尝试普通数字和 duration（`5ms`、`1.5s`）；tracekit
的 `Dur` 字段落盘为整数纳秒，因此 `dur>=5ms` 可以直接和它比较。

`--kv k=v` 是字符串比较：`dur=5000000` 可以匹配，`dur=5ms` 不会自动换算。
比较时长请用 `dur>=5ms` / `dur<1s`，或者写落盘的原始纳秒值。

### 1.3 时间窗

```bash
# 绝对时间（推荐带 Z，避免本地时区歧义）
tracekit query --dir ./traces \
  --since 2026-12-12T02:00:00Z --until 2026-12-12T03:00:00Z

# 相对时间：30 分钟前到 5 分钟前
tracekit query --dir ./traces --since 30m --until 5m

# 最近 10 分钟
tracekit query --dir ./traces --last 10m
```

支持的形式：

- RFC3339 / RFC3339Nano、`2006-01-02T15:04:05`、`2006-01-02`；
- Unix 秒，或大于 `1e15` 的 Unix 纳秒；
- 相对 duration（`10m`、`1h30m`）与 `now`、`today`、`yesterday`。

相对 duration 表示“从现在往回推”，所以 `--since 30m` 是 30 分钟前，`--until
5m` 是 5 分钟前。纯整数按 Unix 时间解释：`--since 0` 从 epoch 开始（保留全部
事件），`--until 0` 则只匹配 epoch 及更早的事件；要表达“从现在起的零长度
窗口”请用 `--last 0s`。`--last` 不能和 `--since`/`--until` 同时使用。日期/无
时区的绝对时间按本地时区解释，输出统一为 UTC；跨机器排障建议显式写 `Z`。

`--kv` 的 `=` 与 `==` 等价（`--kv status==500` 与 `--kv status=500` 相同）。
显式给 `--agg-field`/`--group-by`/`--top` 但不给 `--agg` 会报错，避免拼写错误
被静默忽略。

### 1.4 输出格式

| 格式 | 用途 |
| --- | --- |
| `--format jsonl`（默认） | 一行一个 JSON 事件，适合 `jq`、再次喂给 `query` |
| `--format json-array` | 一个 JSON 数组，适合批量导出/一次性加载 |
| `--format csv` | 表头 + 一行一事件，`kv` 列是紧凑 JSON，适合表格/BI |
| `--format text` | 对齐表头 + 缩进排序 kv，适合人眼排查 |
| `--format table` | 固定列宽表格 + 表头，一行一事件，适合横向扫读 |
| `--format logfmt` | 一行一个 `key=value`，适合 `grep`/`awk`/`cut` |

六种格式只改变展示，不改变过滤、顺序或 `--limit` 语义。`json`/`ndjson` 仍是
`jsonl` 的别名，保持旧脚本兼容。扫描顺序、并列排序、KV key 顺序与重复运行的
逐字节稳定性见[查询输出稳定性](query-output-stability.md)。

`tail` 默认 `--format raw`（原样回放匹配的 NDJSON 行），另支持 `jsonl`、`text`、
`table`、`logfmt`，输出与 `query` 对应格式逐字节一致（`text`/`table`/`logfmt`
直接复用查询格式化器）；`--json` 等价于 `--format jsonl`，并在 `--project` 时附带顶层
`project` 字段。`tail` 不提供 `json-array`/`csv`：持续流没有结束边界，无法写
数组闭合符或一次性表头之后的完整 CSV 容器；`table` 只在启动时写一次表头。

`bridge query` 是有界结果集，同样支持上述六种 `--format` 与别名，对同一批事件
输出与 `query --format` 逐字节一致（含 `json-array`/`csv` 空结果）；`--raw` 保留
入库原始行，不能与显式 `--format` 同用，`--stats` 在任意格式下仍只追加 stderr
计数行。

`csv` 的列固定为 `ts,ts_ns,level,event,trace,span,parent,kv`。任意 kv 字段
无法安全地摊平成固定列，因此整张 kv 表作为紧凑 JSON 放在最后一列，保证导出
不丢字段、列顺序稳定。空结果仍输出表头。

`table` 的列固定为 `TIME LEVEL EVENT TRACE SPAN PARENT KV`；`KV` 列是排序后的
紧凑 `k=v` 列表，因此任意字段都能显示，不需要预先把字段名变成列。即使没有命中，
也会输出一行表头（方便区分“没有数据”和“查询失败”）。该格式逐行输出，内存占用
不随结果集增长。

```text
# text
2026-12-12T01:52:07.983Z  ERROR  db.query                        trace=0x9f0000000000000a span=0x5a00000000000093 parent=0x5a00000000000091
    dur=9246249 err=deadlock ok=false op=select rows=0 svc=checkout table=items

# table
TIME                      LEVEL  EVENT                           TRACE               SPAN                PARENT              KV
2026-12-12T01:52:07.983Z  ERROR  db.query                        0x9f0000000000000a  0x5a00000000000093  0x5a00000000000091  dur=9246249 err=deadlock ok=false op=select rows=0 svc=checkout table=items

# logfmt
ts=2026-12-12T01:52:07.983475693Z level=error event=db.query trace=0x9f0000000000000a span=0x5a00000000000093 parent=0x5a00000000000091 dur=9246249 err=deadlock ok=false op=select rows=0 svc=checkout table=items
```

表头与事件名较长时可能把右侧列推后；这与 `text` 格式的行为一致，不会截断事件名
或字段值。

JSONL 的字段与落盘 schema 一致：`v`、`ts`、`ts_ns`、`level`、`trace`、`span`、
`parent`、`event`、`kv`，事件被截断时还有 `trunc`。输出经过重新编码，字段顺序
稳定；需要原始字节时请直接读分段文件。

**扫描计数 `--stats`**：在任意 `--format` 或 `--agg` 之外，扫描结束后向 **stderr**
写一行 JSON 计数，stdout 保持逐字节不变，因此可以直接接管道或重定向：

```bash
# stdout 仍是纯 JSONL；stderr 追加一行计数
tracekit query --dir ./traces --event 'queue.*' --skip-bad --stats > matches.jsonl
# stderr:
# {"files":4,"index_skipped":0,"lines":1280,"bad_lines":2,"skipped":2,"matched":37}
```

字段与 SDK 的 `ScanStats` 同名同义（snake_case）：`files` 是索引筛选后实际扫描
的分段数，`index_skipped` 是被 `--index` 跳过的分段数；`lines` 是完整非空物理行
数，`bad_lines` 是畸形/超长行数，`skipped` 是其中被 `--skip-bad` 忽略的子集；
`matched` 是命中并交给输出/聚合的事件数。stdin（`query -`）的 `files` 与
`index_skipped` 恒为 `0`。严格模式遇到坏行或 I/O 错误仍以退出码 `1` 失败，但会
先写出失败前已累计的计数；参数/格式/路径等扫描前校验失败不写计数。顶层
`tracekit stats` 仍是分布汇总（事件/级别 Top N），`query --stats` 则是本次扫描
计数，两者不冲突；`stats` 同样接受 `--index PATH|auto`，用段级缓存跳过不可能
命中的分段（输出保持不变）。

### 1.5 聚合

`--agg count|sum|avg|p50|p90|p95|p99` 只输出汇总行，不输出逐条事件：

```bash
tracekit query --dir ./traces --event 'http.request.done' \
  --last 30m --agg p95 --agg-field dur --format text
# p95 dur = 33481966  events=283 samples=283 skipped=0

tracekit query --dir ./traces --last 30m --agg count --format text
# count = 1280  events=1280 samples=1280 skipped=0
```

- `count` 统计命中事件数，与字段无关，`--agg-field` 会被忽略，输出里也不再显示字段名。
- `--agg-field` 默认 `dur`，`sum|avg|p50|p90|p95|p99` 要求它必须是数值字段；只写
  `--agg-field` 不带 `--agg` 会报错。
- `events`：过滤命中的事件数（包括字段缺失的）；`samples`：真正参与计算的数值数；
  `skipped`：字段缺失或非数值的事件数，不会当作 0。
- `p50`/`p90`/`p95`/`p99` 使用 nearest-rank：排序后取 `ceil(p*n)`（如 p95 为 `ceil(0.95*n)`）；没有样本时 `value=0`。
- 值的单位跟随字段。tracekit 的 `Dur` 是纳秒，所以 `33481966` 表示约 33.5ms。

#### 按维度分组

`--group-by level|event|trace|span|parent|kv:KEY` 把同一次聚合拆成多行。
排序规则是 `value` 降序、组名升序；`--top N` 只保留前 N 组（`0` 表示全部）。

```bash
# 最近 1 小时按级别计数，只看前 3 组
tracekit query --dir ./traces --last 1h \
  --agg count --group-by level --top 3 --format text
# count group=level:info = 940  events=940 samples=940 skipped=0
# count group=level:warn = 210  events=210 samples=210 skipped=0
# count group=level:error = 130  events=130 samples=130 skipped=0

# 按事件名汇总字节数，导出 CSV
tracekit query --dir ./traces --agg sum --agg-field bytes \
  --group-by event --format csv > bytes-by-event.csv
```

- `kv:KEY` 按任意字段分组；字段缺失的事件归入 `(missing)`，不会被丢弃。
- `trace`/`span`/`parent` 输出与 JSONL 相同的 `0x` id 形式。
- 分组只影响聚合输出，不影响逐条事件的过滤与 `--limit`。
- CSV/JSON 数组导出同样适用于分组结果；CSV 列为
  `agg,field,group_by,group,value,events,samples,skipped`。

可直接运行的端到端示例：[`example/query-agg`](../example/query-agg/README.md)
（生成确定性数据 → `count`/`group-by` → CSV/JSON 导出，自带测试与预期输出）。
按步骤讲解的教程见
[`aggregation-export-tutorial.md`](aggregation-export-tutorial.md)（每条命令都有
docsite 测试执行并校验文档中的输出）。

### 1.6 常见一行命令速查

复制即用；默认数据目录为 `./traces`，按需替换。按任务分类的完整示例索引见
[`query-examples.md`](query-examples.md)。

```bash
# 最近 15 分钟的 warn/error，表格扫读
tracekit query --dir ./traces --last 15m --level warn --format table

# 只看 warn/error，不含 info/debug/fatal
tracekit query --dir ./traces --last 15m --levels warn,error --format table

# 只看 error 及以上，限制 20 条
tracekit query --dir ./traces --last 1h --level error --limit 20 --format text

# 跟一条 trace 的全链路
tracekit query --dir ./traces --trace 0x9f0000000000000a --format table

# 某个 span 的直接子事件
tracekit query --dir ./traces --parent 0x5a00000000000091 --format table

# 5xx HTTP 请求（数值比较）
tracekit query --dir ./traces --event 'http.request.done' --kv 'status>=500' --format logfmt

# 慢 DB 查询（dur 直接用 5ms，不必换算纳秒）
tracekit query --dir ./traces --event 'db.query' --kv 'dur>=5ms' --format table

# 入站队列中长度 >= 1000 的事件（event glob + 两个 kv 条件，AND）
tracekit query --dir ./traces --event 'queue.*' \
  --kv 'queue=inbound' --kv 'len>=1000' --format logfmt

# 只看扫描了多少行、跳过多少坏行，stdout 保持纯 JSONL
tracekit query --dir ./traces --event 'queue.*' --stats > matches.jsonl

# 失败且错误信息含 deadlock 的 DB 事件
tracekit query --dir ./traces --event 'db.query' \
  --kv 'ok=false' --kv 'err~deadlock' --format table

# 有/没有 reason 字段
tracekit query --dir ./traces --event 'queue.drop' --kv reason --format logfmt
tracekit query --dir ./traces --event 'queue.*' --kv '!reason' --format logfmt

# 最近 30 分钟 HTTP p95 延迟
tracekit query --dir ./traces --event 'http.request.done' \
  --last 30m --agg p95 --agg-field dur --format text

# 最近 30 分钟总字节数
tracekit query --dir ./traces --event 'http.request.done' \
  --last 30m --agg sum --agg-field bytes --format logfmt

# 实时管道：只保留入站队列的 logfmt 行
tail -f /var/log/tracekit/*.ndjson \
  | tracekit query - --event 'queue.*' --kv 'len>=64' --format logfmt \
  | grep 'queue=inbound'

# 默认 JSONL 接 jq，只取关键字段
tracekit query --dir ./traces --level error \
  | jq -c '{ts, event, trace, kv}'

# 先看量和分布，再决定查什么
tracekit stats --dir ./traces --by event --top 10
```

写错参数或过滤语法时，CLI 会给出下一步提示（例如 `did you mean --format?`）。
`tracekit query --help` 看完整语法，`tracekit query --examples` 看多步管道示例。

## 2. 五个典型查询场景

### 场景 1：最近告警/错误速览

**问题**：服务刚出现抖动，先看最近十几分钟有哪些 warn/error，拿到 trace id。

```bash
tracekit query --dir ./traces \
  --last 15m --level warn --format text --limit 20
```

示例输出（有删节）：

```text
2026-12-12T01:51:49.046Z  WARN   queue.drop                      trace=0x9f00000000000004 span=0x5a00000000000036 parent=0x5a00000000000031
    dur=107476 len=270 queue=retry reason=overflow svc=checkout
2026-12-12T01:52:07.983Z  ERROR  db.query                        trace=0x9f0000000000000a span=0x5a00000000000093 parent=0x5a00000000000091
    dur=9246249 err=deadlock ok=false op=select rows=0 svc=checkout table=items
2026-12-12T01:52:08.003Z  ERROR  http.request.done               trace=0x9f0000000000000a span=0x5a00000000000091
    bytes=2894 dur=30697198 err=upstream_failed method=POST ok=false path=/api/v1/items/323
    peer=10.0.129.151 status=500 svc=checkout
```

读法：第一列 UTC 时间，第二列级别，第三列事件名；后面是 trace/span/parent 和
排序后的 kv。先看 `err`、`reason`、`status`，再拿 `trace=` 进入场景 2。

常用变体：

```bash
# 只看 error 及以上
tracekit query --dir ./traces --last 1h --level error --format text

# 明确时间窗，适合对齐告警时间
tracekit query --dir ./traces \
  --since 2026-12-12T01:45:00Z --until 2026-12-12T02:00:00Z \
  --level warn --format text

# 分段正在写入、可能混入坏行时
tracekit query --dir ./traces --last 5m --level warn --skip-bad --format text
```

注意：`--limit` 是按扫描顺序命中的前 N 条，不是“最近 N 条”。要“最近的 N 条”
应先缩小时间窗，或改用 `tracekit tail -f=false -n N` 的快照模式。

### 场景 2：单条 trace 的全链路

**问题**：上面看到 `trace=0x9f0000000000000a`，想看这个请求经过了哪些阶段。

```bash
tracekit query --dir ./traces --trace 0x9f0000000000000a --format text
```

示例输出（有删节）：

```text
2026-12-12T01:52:07.973Z  DEBUG  http.request.start              trace=0x9f0000000000000a span=0x5a00000000000091
    method=POST path=/api/v1/items/323 peer=10.0.129.151 svc=checkout
2026-12-12T01:52:07.974Z  DEBUG  cache.get                       trace=0x9f0000000000000a span=0x5a00000000000092 parent=0x5a00000000000091
    dur=1043790 hit=false key=item:244 svc=checkout
2026-12-12T01:52:07.983Z  ERROR  db.query                        trace=0x9f0000000000000a span=0x5a00000000000093 parent=0x5a00000000000091
    dur=9246249 err=deadlock ok=false op=select rows=0 svc=checkout table=items
2026-12-12T01:52:07.997Z  INFO   ext.call                        trace=0x9f0000000000000a span=0x5a00000000000094 parent=0x5a00000000000091
    dur=14350119 ok=true svc=checkout target=payments
2026-12-12T01:52:08.003Z  ERROR  http.request.done               trace=0x9f0000000000000a span=0x5a00000000000091
    bytes=2894 dur=30697198 err=upstream_failed method=POST ok=false path=/api/v1/items/323
    peer=10.0.129.151 status=500 svc=checkout
```

这条 trace 里，`db.query` 的 deadlock 和 `ext.call` 的耗时都在 root span
（`span=0x...91`）下；`parent=` 可以用来区分直接子调用。继续下钻：

```bash
# 只看某个 span 的直接子事件
tracekit query --dir ./traces --parent 0x5a00000000000091 --format text

# 已知 span id 时直接定位
tracekit query --dir ./traces --span 0x5a00000000000093 --format text

# 机器消费：只取事件名和 kv
tracekit query --dir ./traces --trace 0x9f0000000000000a \
  | jq -c '{event, kv}'
```

`trace`/`span`/`parent` 都接受十进制或 `0x` 十六进制。事件按“文件名字典序 +
段内写入顺序”输出，不会额外按 `ts` 排序；跨分段时如果文件名不是时间序，请以
输出中的 `ts` 为准。

### 场景 3：按业务字段组合过滤

**问题**：只想看“入站队列里长度 ≥ 1000 的丢弃/重试”，或者 5xx 请求。

```bash
# 事件 glob + 两个 kv 条件（AND）
tracekit query --dir ./traces \
  --event 'queue.*' --kv 'queue=inbound' --kv 'len>=1000' \
  --format logfmt --limit 20
```

示例输出（有删节）：

```text
ts=2026-12-12T01:51:45.884636043Z level=info event=queue.enqueue trace=0x9f00000000000003 span=0x5a00000000000025 parent=0x5a00000000000021 dur=466202 len=6253 queue=inbound svc=checkout
ts=2026-12-12T01:51:45.886518059Z level=info event=queue.dequeue trace=0x9f00000000000003 span=0x5a00000000000026 parent=0x5a00000000000021 dur=1882016 len=6253 queue=inbound svc=checkout
ts=2026-12-12T01:52:07.998360062Z level=info event=queue.enqueue trace=0x9f0000000000000a span=0x5a00000000000095 parent=0x5a00000000000091 dur=534250 len=4570 queue=inbound svc=checkout
```

更多实战写法：

```bash
# 5xx 请求
tracekit query --dir ./traces \
  --event 'http.request.done' --kv 'status>=500' --format logfmt

# 慢 DB 查询（duration 直接写 5ms，无需换算纳秒）
tracekit query --dir ./traces \
  --event 'db.query' --kv 'dur>=5ms' --format text

# 只失败且带 deadlock 的 DB 事件
tracekit query --dir ./traces \
  --event 'db.query' --kv 'ok=false' --kv 'err~deadlock' --format text

# 有 reason 字段的 queue.drop，排除没有 reason 的事件
tracekit query --dir ./traces \
  --event 'queue.drop' --kv 'reason' --format logfmt

# 没有 reason 字段的 queue.* 事件
tracekit query --dir ./traces \
  --event 'queue.*' --kv '!reason' --format logfmt
```

字段语义容易踩坑的地方：

- `=`/`!=` 是字符串比较，数字也按落盘文本比较；`status=500` 能命中，但
  `status>=500` 才是数值范围。
- `k!=v` 和 `k!~substr` 对“字段不存在”也返回真；想要求存在，再加 `--kv k`。
- 数值比较只对能解析为数字/duration 的字段生效；非数值字段不会匹配。
- glob 使用 `path.Match`，`queue.*` 不匹配 `queue` 本身；写错了会在执行前报错。

### 场景 4：放进管道，实时或压缩历史

**问题**：日志正在滚动，想持续过滤，或者把历史 `.gz` 解压后直接查。

```bash
# 实时跟随（- 表示 stdin；也可写 --file -）
tail -f /var/log/tracekit/*.ndjson \
  | tracekit query - --event 'queue.*' --kv 'len>=64' --format logfmt \
  | grep 'queue=inbound'
```

```bash
# 解压历史分段，过滤成人类可读视图
zcat /var/log/tracekit/old.ndjson.gz \
  | tracekit query - --since 2026-12-12T00:00:00Z --format text
```

```bash
# 默认 JSONL 继续接 jq；jq 只处理过滤后的少量事件
tracekit query --dir ./traces --level error \
  | jq -c '{ts, event, trace, kv}'
```

```bash
# 过滤结果再喂给 query：先按级别缩小，再按字段收窄
tracekit query --dir ./traces --level error \
  | tracekit query - --kv 'err~timeout'
```

约束与行为：

- `-` 必须是唯一输入源，不能和 `--dir`/其它 `--file` 混用，否则输出顺序没有
  良定义；`-` 可以写在过滤参数前面，CLI 会先摘出裸 `-`。
- stdin 的 EOF 是确定的：管道最后一行没有换行也会被解析；文件输入把无换行的
  尾行视为“写入中”，本次忽略，下一次查询再读。
- 坏 JSON 默认报错（`stdin:行号` 或 `file:行号`）；`--skip-bad` 跳过。
  单行上限 8 MiB。
- `tracekit tail` 跟随目录时按文件身份识别轮转：同路径文件被替换（即使新文件
  更大或等大）、同一文件被截断，或同一 inode 被 `copytruncate` 原地重写并回涨
  到旧偏移以上（按旧偏移前 64 字节指纹判断），都会从偏移 0 重新读取并在 stderr
  告警；正常追加前缀不变，不会重复读取。
- 不自动解压 gzip；先 `zcat`/`gunzip -c`。
- `--limit`、时间窗、级别、event/kv 在 stdin 上同样生效。

### 场景 5：用聚合看延迟，而不是逐条翻日志

**问题**：想知道最近 30 分钟 HTTP/db 的 p95、平均延迟或总字节，不需要看每一条。

```bash
# HTTP 请求 p95（默认字段 dur）
tracekit query --dir ./traces --event 'http.request.done' \
  --last 30m --agg p95 --agg-field dur --format text

# DB 查询平均耗时（logfmt，适合脚本采集）
tracekit query --dir ./traces --event 'db.query' \
  --last 30m --agg avg --agg-field dur --format logfmt

# 30 分钟总字节数
tracekit query --dir ./traces --event 'http.request.done' \
  --last 30m --agg sum --agg-field bytes --format text

# 最近 1 小时错误按事件名分组，直接看谁在刷屏
tracekit query --dir ./traces --last 1h --level error \
  --agg count --group-by event --top 5 --format text

# 按状态码看 DB 延迟分布，导出 CSV 给表格
tracekit query --dir ./traces --event 'db.query' --last 1h \
  --agg p95 --agg-field dur --group-by 'kv:status' --format csv \
  > db-p95-by-status.csv
```

示例输出：

```text
# text
p95 dur = 33481966  events=283 samples=283 skipped=0

# logfmt
agg=avg field=dur value=6266658.989399293 events=283 samples=283 skipped=0
```

比较两个时间窗时，直接运行两次并记录 `value`：

```bash
for w in 1h 15m; do
  printf '%s ' "$w"
  tracekit query --dir ./traces --event 'http.request.done' \
    --last "$w" --agg p95 --format logfmt
done
```

配套的 `stats` 适合先看“量和分布”，再决定查什么：

```bash
# 按级别/事件名汇总；--top 控制事件行数（0 = 全部）
tracekit stats --dir ./traces --by event --top 10

# 按 trace/span 找热点；JSON 给脚本
tracekit stats --dir ./traces --by trace --top 5 --json
tracekit stats --dir ./traces --by level --json
```

`stats` 复用 query 的过滤参数（`--since`、`--level`、`--event`、`--kv` 等），
但输出的是分段数、事件数、字节数、时间范围、级别分布和 Top N 事件/分组，不会
逐条打印；需要重复统计大目录时加 `--index auto` 复用段级缓存跳过无关分段。
`tail` 则用于持续跟随。

### 1.7 历史库：SQLite bridge

跨天/跨机器保留并需要索引查询时，用 `tracekit bridge` 把 NDJSON 增量落入
SQLite。过滤语法与 NDJSON `query` 一致：

```bash
# 一次性补齐（幂等，可重复执行）
tracekit bridge sync  --db ./trace.db --dir ./traces

# 持续跟随分段增长与轮转；--from end 只跟新内容
tracekit bridge sync  --db ./trace.db --dir ./traces --from end --watch --quiet

# 查询/统计（--format、--limit、--level 等与 query 相同）
tracekit bridge query --db ./trace.db --level warn --last 1h --format table
tracekit bridge stats --db ./trace.db --by event --top 10

# 每个源文件的 offset、插入数、是否有截断
tracekit bridge info  --db ./trace.db --json
```

`info` 会保留已删除分段的历史 source 行；WAL 并发、SIGKILL 续传与清理方式见
[`p5-bridge.md`](p5-bridge.md)。桥查询也支持六种 `--format` 与别名，输出与
`query --format` 逐字节一致；`--raw` 与显式 `--format` 互斥，`--stats` 只影响
stderr。

## 3. 性能提示

基准环境：Linux amd64、共享 20 核、页缓存已预热；每场景 1 次预热 + 5 次测量取
中位，stdout 写 `/dev/null`。数据集为 10 MB / 38,778 事件 和 100 MB / 387,552
事件（6 段）。完整表格与复现方式见 [`benchmarks.md` §5](benchmarks.md#5-query-cli-端到端t-09)。
下表取两轮各 5 次中位中较慢的一轮：

| 场景 | 10 MB | 100 MB |
| --- | ---: | ---: |
| 全量输出 `all` | 358 ms | 3,756 ms |
| `--event 'http.*'` | 323 ms | 3,149 ms |
| `--level warn` | 232 ms | 2,415 ms |
| `--kv 'status>=500'` | 221 ms | 2,243 ms |
| 时间窗（约 95% 命中） | 358 ms | 3,485 ms |
| `--limit 100` | 6–12 ms | 4–7 ms |
| `--format text --limit 1000` | 16–20 ms | 11–18 ms |
| `--agg p95 --agg-field dur` | 247–271 ms | 2,810–2,907 ms |
| stdin `-` + `http.*` | 305–317 ms | 2,560–3,024 ms |
| 峰值 RSS | 12 MB | 12 MB（p95 16 MB） |

结论与可操作建议：

1. **先 `--limit`，再放开。** `--limit 100` 在 100 MB 上约 6 ms，因为命中 100
   条就停止扫描。适合“先看几条确认字段/事件名”，确认后再去掉 limit 做全量。
   注意它取的是扫描顺序的前 N 条，不是最近 N 条。
2. **缩小输入范围比堆过滤条件更有效。** NDJSON 没有时间索引，`--since`/`--until`
   仍要读取被选中的每个分段，只是少输出。按天/小时切分目录，或用 `--file` 只
   指向相关分段，可以真正减少解码量。
3. **选择性过滤先做保守头部预筛选，命中才构造 `kv`。** 文件输入下
   `--level`/`--event`/`--since` 等头部过滤先经保守行级预筛选：规范 ASCII 行若
   可证明不匹配，只做整行 `json.Valid` 校验即跳过结构解码；转义/非 ASCII/
   大小写折叠键、字段类型异常与复杂 glob 自动回退完整解码，诊断与计数不变。
   头部命中后才构造 `kv` map，`--kv` 也只在命中后解码；stdin/`tail` 走
   `DecodeLine`，仍立即解码 `kv`。微基准见 benchmarks §39；端到端仍主要花在
   逐条重新编码和写出。
4. **只关心数字时用 `--agg`。** 聚合不输出逐条事件，100 MB p95 为 2.81–2.91 s，
   快于全量 3.6–3.8 s。`sum`/`avg` 是 O(1) 内存；`p95` 需要保留样本，内存随
   样本数增长，但仍远小于输入（100 MB 时峰值约 16 MB）。
5. **只关心“有多少”时用 `stats`。** 它同样要扫描解码，但不逐条写 stdout，适合
   作为排障第一步；不要用 `query | wc -l` 代替，后者还要付出格式化/管道成本。
6. **默认 JSONL，展示才用 text/table/logfmt。** JSONL 最适合继续喂给 `jq` 或
   下一次 `query`；`text`/`table`/`logfmt` 是终端阅读和 `grep`/`awk` 的终点格式。
   `table` 逐行输出、内存恒定，但列宽按常见长度固定，超长事件名会推后右侧列；
   不要为了“好看”在长管道中间转成表格。
7. **stdin 多一次管道复制。** 100 MB 的 stdin 查询（2.56–3.02 s）与同过滤的
   文件路径（3.10–3.15 s）同量级。实时 `tail -f` 场景这点开销通常可接受；离线
   大批量优先直接 `--dir`/`--file`。
8. **按需要开 `--skip-bad`。** 它适合正在写入、可能截断的分段；正常归档数据
   不开，避免掩盖真正的坏行。文件尾部的半行本来就会忽略，stdin 的 EOF 则会解析
   最后一行。
9. **内存基本恒定。** 10 MB 和 100 MB 全量查询的峰值 RSS 都是约 12 MB，说明
   CLI 是流式扫描 + 逐条输出；只有 p95 会为样本多留一点内存。长时间/大目录查询
   不会因为输入变大而线性吃内存。
10. **冷缓存与共享机器会放大耗时。** 上表是页缓存预热后的中位值；首次读冷盘
    可能再增加 0.1–0.5 s。对比优化效果时，固定数据、固定机器、多次取中位。

## 4. 常见错误与排查

| 现象 | 原因/处理 |
| --- | --- |
| `provide --dir DIR or --file FILE` | 没有输入源；补 `--dir`/`--file`，或 `query -` 读 stdin |
| `--dir "...": stat ...: no such file` | 目录拼错或未生成数据；先 `stats --dir` 确认 |
| `--dir "...": not a directory` | `--dir` 只接受目录；单个分段用 `--file` |
| `unknown flag --formt (did you mean --format?)` | 参数拼写错误，按提示修正；`--help` 看完整列表 |
| `unknown level "nope"` | 级别只能是 `trace/debug/info/warn/error/fatal` |
| `--event "a[": invalid glob` | glob 语法错误；检查 `[`/`]` 是否成对 |
| `--last cannot be combined with --since or --until` | 三种时间写法互斥 |
| `--group-by requires --agg` / `--top requires --agg` / `--top requires --group-by` | 分组只作用于聚合，且 `--top` 需要分组维度 |
| `--group-by: unknown "service"` | 维度只能是 `level/event/trace/span/parent/kv:KEY` |
| `--format: unknown "xlsx"` | `query` 支持 `jsonl/json-array/csv/text/table/logfmt`；`tail` 支持 `raw/jsonl/text/table/logfmt` |
| `stdin ("-") must be the only source` | 不要同时给 `-` 和 `--dir`/其它文件 |
| `stdin:1: ...` / `file:line: ...` | 坏 JSON；修复数据或用 `--skip-bad` |
| 查询结果为空但路径存在 | 条件确实没命中；用 `stats` 看事件名/级别，先放宽时间窗和 `--kv` |

几个容易忽略的语义：

- `--dir` 只读该目录下的 `*.ndjson`，不递归子目录；项目分目录时对每个目录分别
  查询，或使用 `tail --project`。
- 事件名/字段名区分大小写；`--event` 是精确匹配或 glob，不是正则。
- `--level warn` 是“warn 及以上”，不是“仅 warn”；只看 warn/error 用
  `--levels warn,error`，不需要再 `grep`。`--levels` 与 `--level` 同时给出时
  取交集。
- 没有匹配是成功退出（退出码 0），空输出不代表命令失败；参数/路径/坏行错误
  返回 1，未知或缺少子命令返回 2，错误只写 stderr。帮助（`help`/`-h`/`--help`）
  写 stdout 并返回 0。完整表格见 [CLI API 参考](api-reference/cli.md#0-退出码与输出流)。

## 5. 验证与延伸阅读

```bash
go build ./... && go vet ./...
go test ./... -count=1

# 只跑 query/CLI 相关测试
go test ./cmd/tracekit -run 'TestQuery' -v
```

- 过滤与时间窗：[`p1-query-extras.md`](p1-query-extras.md)、
  [`p2-query-hardening.md`](p2-query-hardening.md)
- 输出格式/stdin：[`p3-query-ux.md`](p3-query-ux.md)、
  [`t07-query-cli-ux.md`](t07-query-cli-ux.md)
- stats/tail/agg 可复制命令：[`query-stats-tail-agg.md`](query-stats-tail-agg.md)
- 聚合查询实战配方：[`query-aggregation-examples.md`](query-aggregation-examples.md)
- 聚合与 SDK 错误语义：[`t09-query-polish.md`](t09-query-polish.md)
- 输出稳定性与重复运行验证：[`query-output-stability.md`](query-output-stability.md)
- 基准与复现：[`benchmarks.md`](benchmarks.md)
- 历史 SQLite 查询：[`p5-bridge.md`](p5-bridge.md)

## 6. T-58 追加：六种 `query` 格式与 SDK 对齐

`tracekit query` 与 `tracekit bridge query` 的六种格式
`jsonl|json-array|csv|text|table|logfmt` 现在全部复用核心
`tracekit.EventEncoder`，CLI 输出字节与 Go 核心/Go SDK/Python SDK 的
`EventEncoder`/`Export`/`export` 完全一致；既有命令、别名、空结果行为与
`--stats` 只写 stderr 的约定不变（`table` 空结果仍只输出表头，
`json-array` 空结果仍为 `[]`）。`tail` 保持 `raw` 默认与
`raw/jsonl/text/table/logfmt` 子集，容器格式继续在写出前拒绝。

SDK 侧对应入口：Go `tracekit.Export`/`ExportFile` 与 `tracekitx` 的
`ExportJSONL`/`ExportJSONArray`/`ExportCSV`/`ExportText`/`ExportTable`/
`ExportLogfmt`；Python `export`/`export_file`/`Reader.export` 与
`EXPORT_*` 常量。逐字节回归由 `cmd/tracekit/export_display_test.go`、
`sdk/python/tests/test_cli_contract.py` 与跨语言 parity 用例固定。

## 7. T-67 追加：原子落盘与 gzip 导出

`query` 与 `bridge query` 新增可选的 `--out FILE`、`--gzip` 与 `--force`。
不传 `--out` 时行为与之前完全相同；需要把结果可靠地保存到磁盘时，用
`--out` 替代 shell 重定向 `>`：

```bash
# stdout 仍为空，文件内容与直接输出完全相同；父目录不存在会自动创建
tracekit query --dir ./traces --event 'http.*' --format jsonl \
  --out ./exports/http.ndjson

# 一步写出 gzip；解压后与上面的未压缩文件逐字节一致
tracekit query --dir ./traces --event 'http.*' --format jsonl --gzip \
  --out ./exports/http.ndjson.gz
gunzip -c ./exports/http.ndjson.gz | jq -c .

# --gzip 也可以单独用于 stdout 管道
tracekit query --dir ./traces --level error --format csv --gzip > errors.csv.gz

# 已有文件默认拒绝覆盖；确认后显式加 --force
tracekit query --dir ./traces --agg p95 --agg-field dur \
  --group-by event --format csv --out ./exports/p95.csv --force

# bridge query 的逐行/--raw 与聚合路径复用同一输出目标
tracekit bridge query --db ./trace.db --agg count --group-by level \
  --stats --format jsonl --out ./exports/counts.jsonl
```

要点：

- **原子替换**：`--out` 先写目标目录里的 `.NAME.tmp-*` 临时文件，全部成功
  后才 `chmod 0644` 并 rename 到目标路径。坏行、格式错误或 I/O 失败不会留下
  半截目标文件；原有目标保持原内容，临时文件也会被清理。
- **覆盖保护**：目标已存在时默认报
  `--out: "FILE" exists (use --force to replace it)`；只有 `--force` 才替换。
  `--force` 必须配合 `--out` 使用。
- **早期校验**：空 `--out`、`--out=-`（stdout 请直接省略 `--out`）、无
  `--out` 的 `--force`、已存在的目标（未加 `--force`）以及非法格式都在
  扫描（`query`）或打开数据库（`bridge query`）之前失败，退出码 `1`；
  `--out` 文件此时不会被创建或修改。
- **压缩范围**：`--gzip` 包裹整份输出流，对六种 `--format`、`--agg`、
  `bridge query --raw` 都适用；它只压缩字节，不改文件名或内容。解压后的
  内容与不压缩时 stdout 模式逐字节相同。
- **流分离**：`--stats` 的计数 JSON 行与所有错误诊断仍只写 stderr；`--out`
  文件或 `--gzip` 流里不会混入计数/日志。`tail`、`stats`、`index` 与
  `bridge sync/stats/prune/info` 不接受这三个参数。
- **与 shell 重定向的取舍**：`tracekit query ... > out.ndjson` 仍是合法的
  快速用法，但中途失败可能留下不完整文件；需要原子性、覆盖保护或内建压缩时
  使用 `--out`/`--gzip`。


## 8. T-69 追加：CSV 列选择

`query --format csv` 与 `bridge query --format csv` 现在可以用 `--columns`
选择列并指定顺序，不再只能固定输出八列：

```bash
# 只要时间、级别、事件和字段，按此顺序写出
tracekit query --dir ./traces --event 'http.*' --format csv \
  --columns ts,level,event,kv > http.csv

# 逗号分隔或重复 --columns 都可以；名字两侧空白会被裁剪
tracekit query --dir ./traces --format csv \
  --columns ' ts , event ' --columns level

# 与原子输出/gzip 组合，解压后的 CSV 仍是所选列
tracekit query --dir ./traces --level error --format csv \
  --columns ts,level,event,kv --gzip --out ./errors.csv.gz

# 历史桥与 NDJSON 查询对同一列列表逐字节一致
tracekit bridge query --db ./trace.db --format csv --columns event,level,kv
```

要点：

- **合法列**：`ts`、`ts_ns`、`level`、`event`、`trace`、`span`、`parent`、
  `kv`，与 SDK `ExportOptions.Columns`/`columns=` 同一集合；单列也有表头。
- **默认不变**：省略 `--columns` 仍是
  `ts,ts_ns,level,event,trace,span,parent,kv`；显式列全八列与省略逐字节相同。
- **只限事件 CSV**：`--columns` 需要 `--format csv`，不能与 `--agg`（聚合
  CSV 固定八列）或 `bridge query --raw` 组合；`tail`/`stats`/`index` 不提供该
  标志。
- **早期失败**：空列表、未知列、重复列、与 `--agg`/`--raw` 冲突以及非 CSV
  格式都在扫描或打开数据库前报错（退出码 `1`、stdout 为空，不创建 `--out`
  目标或数据库）。例如 `--columns: unknown column "nope"`、
  `--columns: duplicate column "event"`、
  `--columns requires --format csv`。
- **与输出参数协同**：`--out`、`--gzip`、`--stats` 与过滤/limit 对所选列同样
  生效；`--stats` 计数行仍只写 stderr。


## 9. T-70 追加：`tail` 流式 CSV 与列选择

`tail` 不再只支持 `raw/jsonl/text/table/logfmt`：现在可用 `--format csv`
持续输出 CSV，并用与 `query`/`bridge query` 相同的 `--columns` 选择列和顺序。
表头在启动时写一次，之后每个命中事件写一行；`-f=false` 快照与
`query --format csv` 逐字节一致（含过滤与 `-n` 截取最近 N 行）：

```bash
# 最近 50 条 warn 以上事件，只要时间和级别/事件列
tracekit tail --dir ./traces --follow=false -n 50 --level warn \
  --format csv --columns ts,level,event > recent-warnings.csv

# 实时跟随写入 CSV，表头只出现一次，不会因追加/轮转重复
tracekit tail --dir ./out --format csv --columns event,level,kv

# 按项目流式过滤，列顺序与 SDK 导出一致
tracekit tail --dir ./out --project platoon --format csv \
  --columns ts_ns,event,trace,span,kv
```

- `--columns` 可逗号分隔或重复指定，名字两侧空白会被裁剪；省略时仍是默认
  八列 `ts,ts_ns,level,event,trace,span,parent,kv`。
- 校验在写表头/输出任何数据前完成：非 `--format csv`、空列表、未知列、
  重复列、`--format json-array` 与 `--json` 冲突都会以退出码 `1` 失败且
  stdout 为空。
- `tail` 的 `-n`、`--last`、`--project` 过滤、轮转/截断跟随与 `--json` 语义
  不变；CSV 不附加 `project` 列；聚合 CSV 仍固定列。


## 10. T-71 追加：`tail` 原子输出与 gzip

T-67 的 `--out FILE`、`--gzip`、`--force` 现在同样适用于 `tail`。省略这些
参数时仍直接写 stdout，字节与之前一致；`--out` 使用目标目录内的
`.NAME.tmp-*` 临时文件，成功后 `chmod 0644` 并原子 rename，失败或取消清理
临时文件。`--out` 模式下 stdout 为空，所有轮转/截断诊断仍只写 stderr。

```bash
# 有界快照：与 stdout / query --format csv 字节一致，可压缩保存
tracekit tail --dir ./traces --follow=false -n 100 --level warn \
  --format csv --columns ts,level,event,kv \
  --gzip --out ./recent-warnings.csv.gz

# 持续跟随写入文件；Ctrl-C/SIGTERM 正常停止时原子提交
tracekit tail --dir ./out --format csv --columns event,level,kv \
  --out ./live.csv

# 覆盖已有快照需要显式 --force；默认拒绝覆盖
tracekit tail --dir ./traces --follow=false -n 20 --format table \
  --out ./tail-table.txt --force

# 只压缩 stdout 交给管道
tracekit tail --dir ./traces --follow=false -n 50 --gzip > snapshot.ndjson.gz
```

要点：

- **快照**：`--follow=false`（可配 `-n`/`--last`/`--columns` 与过滤）在全部
  输出写完后提交；文件内容与不带 `--out` 的 stdout 逐字节相同，`--gzip`
  解压后同样一致。
- **follow**：默认跟随模式写入同目录临时文件并在每个轮询周期刷新 buffer
  （`--gzip` 时执行 sync flush）；收到 `SIGINT`/`SIGTERM` 或 context 取消后
  关闭 gzip、提交并原子发布。CSV/table 表头仍只出现一次，后续追加/轮转/
  截断重读的事件继续按行写入。
- **覆盖保护与早期校验**：未加 `--force` 时已存在的目标在写表头/校验来源前
  报 `--out: "FILE" exists (use --force to replace it)`；空白路径、`--out=-`、
  无 `--out` 的 `--force` 同样在输出前失败（退出码 `1`、stdout 为空，不创建
  目标或 `--out` 文件）。来源或写入失败会清理临时文件，已有目标保持原内容。
- **适用范围**：`--agg`/`--format json-array`/`--stats` 仍不适用于 `tail`；
  `stats`、`index`、`bridge sync|stats|prune|info` 不接受这三个标志。

## 11. T-73 追加：原子落盘与 gzip 导出

`query` 与 `bridge query` 新增可选的 `--out FILE`、`--gzip` 与 `--force`。
不传 `--out` 时行为与之前完全相同；需要把结果可靠地保存到磁盘时，用
`--out` 替代 shell 重定向 `>`：

```bash
# stdout 仍为空，文件内容与直接输出完全相同；父目录不存在会自动创建
tracekit query --dir ./traces --event 'http.*' --format jsonl \
  --out ./exports/http.ndjson

# 一步写出 gzip；解压后与上面的未压缩文件逐字节一致
tracekit query --dir ./traces --event 'http.*' --format jsonl --gzip \
  --out ./exports/http.ndjson.gz
gunzip -c ./exports/http.ndjson.gz | jq -c .

# --gzip 也可以单独用于 stdout 管道
tracekit query --dir ./traces --level error --format csv --gzip > errors.csv.gz

# 已有文件默认拒绝覆盖；确认后显式加 --force
tracekit query --dir ./traces --agg p95 --agg-field dur \
  --group-by event --format csv --out ./exports/p95.csv --force

# bridge query 的逐行/--raw 与聚合路径复用同一输出目标
tracekit bridge query --db ./trace.db --agg count --group-by level \
  --stats --format jsonl --out ./exports/counts.jsonl
```

要点：

- **原子替换**：`--out` 先写目标目录里的 `.NAME.tmp-*` 临时文件，全部成功
  后才 `chmod 0644` 并 rename 到目标路径。坏行、格式错误或 I/O 失败不会留下
  半截目标文件；原有目标保持原内容，临时文件也会被清理。
- **覆盖保护**：目标已存在时默认报
  `--out: "FILE" exists (use --force to replace it)`；只有 `--force` 才替换。
  `--force` 必须配合 `--out` 使用。
- **早期校验**：空 `--out`、`--out=-`（stdout 请直接省略 `--out`）、无
  `--out` 的 `--force`、已存在的目标（未加 `--force`）以及非法格式都在
  扫描（`query`）或打开数据库（`bridge query`）之前失败，退出码 `1`；
  `--out` 文件此时不会被创建或修改。
- **压缩范围**：`--gzip` 包裹整份输出流，对六种 `--format`、`--agg`、
  `bridge query --raw` 都适用；它只压缩字节，不改文件名或内容。解压后的
  内容与不压缩时 stdout 模式逐字节相同。
- **流分离**：`--stats` 的计数 JSON 行与所有错误诊断仍只写 stderr；`--out`
  文件或 `--gzip` 流里不会混入计数/日志。`tail` 的同组输出参数见 §10（T-71）；`stats`、`index` 与
  `bridge sync/stats/prune/info` 不接受这三个参数。
- **与 shell 重定向的取舍**：`tracekit query ... > out.ndjson` 仍是合法的
  快速用法，但中途失败可能留下不完整文件；需要原子性、覆盖保护或内建压缩时
  使用 `--out`/`--gzip`。

## 11. T-72 追加：`stats` 原子输出与 gzip

`tracekit stats` 与 `tracekit bridge stats` 现在与 `query`/`bridge query`/
`tail` 共用 `--out FILE`、`--gzip`、`--force`。省略时仍写 stdout，字节与之前
一致；`--out` 写目标目录临时文件并在成功后原子 rename，默认拒绝覆盖已有文件，
`--force` 才替换。`--out` 模式下 stdout 为空，`--json` 与文本输出写出的文件
均与 stdout 模式逐字节一致，`--gzip` 解压后同样一致。

```bash
# 文本 stats 原子落盘并压缩
tracekit stats --dir ./traces --by kv:queue --top 0 \
  --gzip --out ./stats.txt.gz

# JSON stats 覆盖已有快照
tracekit stats --dir ./traces --json --out ./stats.json --force

# SQLite 桥统计同样支持
tracekit bridge stats --db ./trace.db --by event --json \
  --gzip --out ./bridge-stats.json.gz
```

空白路径、`--out=-`、无 `--out` 的 `--force` 与已存在目标（未加 `--force`）
在扫描或打开数据库前失败（退出码 `1`、stdout 为空）；坏行/缺来源/缺库/写入
失败清理临时文件并保持已有目标不变。`index`、`bridge sync|prune|info` 仍不
接受这三个参数。
