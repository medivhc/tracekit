# stats / tail / agg 命令示例

> 本页聚焦三类“不逐条翻日志”的查询：`stats` 先看量和分布、`tail` 跟最新事件、
> `tracekit query --agg` 做聚合。每类至少给出 2 条可直接复制的命令；过滤语法、
> 参数细节分别见 [query CLI 实战指南](query-cli-guide.md) 与
> [查询示例索引](query-examples.md)。

## 0. 准备数据与 CLI

```bash
# 构建 CLI
go build -o ./bin/tracekit ./cmd/tracekit

# 确定性生成 2000 条事件（http/db/queue/cache/ext，含 5xx、慢调用和错误）
go run ./example/demo/seed -dir ./traces -events 2000 -seed 7

# 先确认目录可查
./bin/tracekit stats --dir ./traces --by event --top 5
```

生成器输出约 `2000 events / 283 traces / 3 segments`；同一 `-seed` 可重复。
下面命令都假设当前目录是仓库根目录，数据目录按需替换。

## 1. stats：先看量和分布

`stats` 不逐条格式化事件，适合作为排障第一步。`--by level|event|trace|span`，
`--top N`（0 = 全部），`--json` 给脚本；已构建段级缓存时可用 `--index auto` 或
`--index PATH` 跳过不可能命中的分段，结果与不带索引时一致。

### 1.1 按事件名看 Top N

```bash
./bin/tracekit stats --dir ./traces --by event --top 5
```

```text
segments	3
events	2000
bytes	553039
range	2026-... .. 2026-...
truncated	0
event	cache.get=283 db.query=283 ext.call=283 http.request.done=283 http.request.start=283
```

### 1.2 按级别看错误占比

```bash
./bin/tracekit stats --dir ./traces --by level --last 1h --top 3
```

```text
level	info=1347 debug=566 warn=66 error=21
```

### 1.3 按 trace 找热点（JSON 给脚本）

```bash
./bin/tracekit stats --dir ./traces --by trace --top 5 --json \
  | jq '{events, levels, groups}'
```

`--json` 的 map 键会排序；`groups` 是 `trace id -> 事件数`，按数量降序、
组名升序截断。想看单个项目的分布时加过滤条件：

```bash
./bin/tracekit stats --dir ./traces --event 'db.query' --by span --top 10
```

## 2. tail：跟随最新事件

`tail` 默认持续跟随（`-f=true`），`-n` 是初始匹配行数；用 `-f=false` 可做
**有界快照**后退出。`--last` 不支持，快照请用 `-n`（`--since`/`--until` 仍可用）。
默认 `--format raw` 原样回放匹配的 JSON 行，另有 `jsonl`、`text`、`table`、
`logfmt`，输出与 `query` 对应格式逐字节一致；`--json` 是 `--format jsonl` 的别名，
会重新序列化并在顶层附加 `project` 归属字段。实时流没有结束边界，所以不接受
`json-array`/`csv`。

### 2.1 最近 5 条 warn 及以上（快照）

```bash
./bin/tracekit tail --dir ./traces -f=false -n 5 --level warn --json
```

输出每行一个 JSON 事件，适合接 `jq`：

```bash
./bin/tracekit tail --dir ./traces -f=false -n 5 --level warn --json \
  | jq -c '{level, event, kv}'
```

### 2.2 最近 3 条队列事件（快照，按事件过滤）

```bash
./bin/tracekit tail --dir ./traces -f=false -n 3 --event 'queue.*' --json
```

### 2.3 持续跟随慢 DB 查询

```bash
./bin/tracekit tail --dir ./traces -n 0 --event 'db.query' \
  --kv 'dur>=5ms' --json | jq -c '{ts, event, dur: .kv.dur}'
```

`-n 0` 只输出启动后的新事件；`Ctrl-C` 退出。实时跟随不承诺两次输出相同，
golden diff 请用 `-f=false` 快照。

### 2.4 跟随单个项目

```bash
./bin/tracekit tail --dir ./out --project platoon --level warn -n 0 --json
```

`--project NAME` 读取 `<dir>/NAME/*.ndjson`，可重复或逗号分隔；不写 `--dir` 时
默认从 SDK 输出根 `./out` 下按项目查找。

### 2.5 输出格式与 `query` 对齐

`--format text|table|logfmt|jsonl` 与 `query` 对应格式逐字节一致；默认 `raw`
保留原始行，`--json` 等价于 `--format jsonl`。表格快照会先输出一行表头：

```bash
./bin/tracekit tail --dir ./traces -f=false -n 3 --event 'queue.*' --format table
```

```bash
./bin/tracekit tail --dir ./traces -f=false -n 2 --level warn --format logfmt
```

实时流没有结束边界，`json-array`/`csv` 这类容器格式会被拒绝；脚本消费优先用
`--format logfmt` 或 `--json`。`table` 表头只在启动时写一次，长事件名会推后右侧
列。启动后的新分段从头读取；同路径分段被 rename+recreate 替换（不论新文件比旧
偏移更大还是等大）、同一文件变短，或同一 inode 经 `copytruncate` 原地重写并回涨
到旧偏移以上/等长（按旧偏移前 64 字节指纹判断）时，`tail` 都会从偏移 0 重新读取
并在 stderr 告警，避免漏掉轮转后的开头事件；正常追加不会重复读取。

## 3. agg：用聚合代替逐条翻日志

`--agg count|sum|avg|p50|p90|p95|p99`，`--agg-field` 默认 `dur`，`--group-by` 支持
`level|event|trace|span|parent|kv:KEY`，`--top` 在排序后截断。

### 3.1 HTTP 延迟 p95

```bash
./bin/tracekit query --dir ./traces --event 'http.request.done' \
  --agg p95 --agg-field dur --format text
```

```text
p95 dur = 33481966  events=283 samples=283 skipped=0
```

### 3.2 DB 平均耗时（logfmt 给脚本）

```bash
./bin/tracekit query --dir ./traces --event 'db.query' \
  --agg avg --agg-field dur --format logfmt
```

```text
agg=avg field=dur value=6266658.989399293 events=283 samples=283 skipped=0
```

### 3.3 总响应字节数

```bash
./bin/tracekit query --dir ./traces --event 'http.request.done' \
  --agg sum --agg-field bytes --format text
```

```text
sum bytes = 1124029  events=283 samples=283 skipped=0
```

### 3.4 按级别计数，保留前 3 组

```bash
./bin/tracekit query --dir ./traces \
  --agg count --group-by level --top 3 --format text
```

```text
count group=level:info = 1347  events=1347 samples=1347 skipped=0
count group=level:debug = 566  events=566 samples=566 skipped=0
count group=level:warn = 66  events=66 samples=66 skipped=0
```

### 3.5 按状态码分组并导出 CSV

```bash
./bin/tracekit query --dir ./traces --event 'http.request.done' \
  --agg count --group-by kv:status --top 5 --format csv > status.csv
```

```text
agg,field,group_by,group,value,events,samples,skipped
count,,kv:status,200,260,260,260,0
count,,kv:status,404,12,12,12,0
count,,kv:status,500,11,11,11,0
```

`events` 是命中数，`samples` 是真正参与计算的数值数，`skipped` 是缺失/非数值
字段数；`p95` 用 nearest-rank，没有样本时 `value=0`。完整语义见
[query CLI 实战指南](query-cli-guide.md#15-聚合) 与
[聚合与导出教程](aggregation-export-tutorial.md)。

## 4. 组合排查顺序

1. `stats --by event` 找出刷屏的事件名；
2. `query --agg p95/p99/avg` 确认延迟或错误分布；
3. `tail -f=false -n N --event ...` 看最近几条完整字段；
4. 需要持续观察时再 `tail -n 0`，或回到 `query` 加时间窗。

```bash
# 一条命令看错误按事件名分布
./bin/tracekit query --dir ./traces --level error \
  --agg count --group-by event --top 10 --format text
```

## 5. 校验

```bash
go build ./... && go vet ./...
go test . -run 'TestDocsQueryCommandExamples' -v
scripts/verify-docs.sh
```

`TestDocsQueryCommandExamples` 会执行本页的 `stats`/`tail -f=false`/`agg` 示例，
`TestDocsLinkIntegrity` 与 `TestDocsIndexCoversAllDocs` 保证站内链接和索引入口
没有死链。

## 6. 相关文档

- [查询示例索引](query-examples.md)：按过滤、导出、管道、SQLite 组织。
- [聚合查询实战配方](query-aggregation-examples.md)：按排障顺序组织的
  stats/tail/agg 可复制命令与可核对输出。
- [query CLI 实战指南](query-cli-guide.md)：权威语法、五个场景与错误表。
- [查询输出稳定性](query-output-stability.md)：排序、并列与重复运行验证。
- [CLI API 参考](api-reference/cli.md)：`stats`/`tail`/`query` 全部参数。
- [性能基准](benchmarks.md)：查询、聚合与 CLI 端到端数据。

## 7. T-61 追加：`stats --by parent` / `--by kv:KEY`

> 2026-12-20 追加；§1–§6 的命令、输出与编号不变。§1 开头的 `--by` 取值列表
> 由本节扩展。

`stats` 的分组维度现在与 `query --agg --group-by` 完全对齐：除既有的
`level|event|span|trace` 外，新增 `parent` 与 `kv:KEY`，`none` 仍是只输出总量。
同一批事件在两个命令下的分组键与计数一致，因为两者共用
`internal/agg.GroupKey` 的渲染规则。

按父 span 看扇出（根事件的 parent 为 `0`）：

```bash
./bin/tracekit stats --dir ./traces --by parent --top 5
```

按业务字段看分布，缺键的事件归入 `(missing)`：

```bash
./bin/tracekit stats --dir ./traces --by kv:queue --top 5
```

```text
segments	3
events	2000
bytes	553041
range	2026-... .. 2026-...
truncated	0
kv:queue	(missing)=1415 inbound=220 outbound=189 retry=176
```

排查顺序上的用法：`stats --by kv:queue` 先确认哪个队列占比最高，再用
`query --kv queue=inbound --agg p95 --agg-field dur` 看该队列的延迟，两者
`--top` 语义一致（默认 10，`0` 表示全部）。分组行与 `event` 行共用 `--top`；
`level` 行仍不截断，`--json` 的 `by` 字段是规范化维度拼写。

维度拼错（例如只写 `--by kv:` 而不给字段名）时在扫描前失败、stdout 为空，
stderr 为 `tracekit stats: unknown --by "kv:" (want level|event|span|trace|parent|kv:KEY|none)`。

## 8. T-66 追加：`tail --last` 回看后继续跟随

> 2026-12-21 追加；§0–§7 的命令、输出与编号不变。§2 开头“`--last` 不支持”
> 一句由本节取代。

`tail` 现在支持 `--last D`，与 `query`/`stats` 同一时间语法：`D` 限制初始
快照只匹配 `[now-D, now]` 内的事件，再按 `-n` 输出最近 N 条。默认 follow
模式下，快照输出后继续跟随新追加事件，不受快照 `until=now` 限制；若要让
时间界一直作用于后续事件，请显式使用 `--since`/`--until`（二者不可与
`--last` 同用）。

```bash
# 只看最近 1 小时内最后 5 条 warn+ 后退出
./bin/tracekit tail --dir ./traces --last 1h --level warn -n 5 -f=false --json

# 只看最近 10 分钟内最近 3 条队列事件后退出
./bin/tracekit tail --dir ./traces --last 10m -n 3 --event 'queue.*' -f=false --format logfmt

# 回看最近 10 分钟的队列事件后持续跟随新事件（去掉 -f=false）
./bin/tracekit tail --dir ./traces --last 10m -n 20 --event 'queue.*' --format logfmt
```

非法时长（如 `--last soon`）或与 `--since`/`--until` 冲突会在输出前失败：
退出码 `1`、stdout 为空、stderr 带 `tracekit tail:` 前缀。

验证命令追加：

```bash
./bin/tracekit tail --dir ./traces --last 1h --level warn -n 5 -f=false --json
```


## 9. T-70 追加：`tail` 流式 CSV 与列选择

`tail` 新增 `--format csv` 与 `--columns LIST`，表头只在启动时写出一次；
`--follow=false` 快照与 `query --format csv` 对同一过滤和列顺序逐字节一致，
`-n N` 仍选择最近 N 条匹配行。默认 follow 会先写表头（即使 `-n 0` 没有历史
行），随后追加/轮转/截断产生的事件继续按行输出；`--project` 只做过滤，不向
CSV 增加 `project` 列。

```bash
# 有界快照：与 query --format csv --columns 一致
tracekit tail --dir ./out --follow=false -n 10 --format csv \
  --columns ts,level,event,kv

# 实时流：表头一次，之后逐事件追加 CSV 行
tracekit tail --dir ./out --level warn --format csv \
  --columns event,level,trace,kv
```

`--columns` 只接受 `ts,ts_ns,level,event,trace,span,parent,kv`，逗号分隔、
可重复、裁剪空白并保留顺序，省略时默认八列；非 `--format csv`、显式空列表、
未知列、重复列及 `--json` 冲突在写出任何内容前失败（退出码 `1`、stdout
为空）。`--format json-array` 仍因持续流没有结束边界被拒绝；`tail` 仍不支持
`--out`/`--gzip`/`--force`。


## 10. T-71 追加：`tail` 原子输出与 gzip

`tail` 现在与 `query`/`bridge query` 共用 `--out FILE`、`--gzip`、`--force`：
省略时仍写 stdout；`--out` 写目标目录临时文件并在成功后原子 rename，默认
拒绝覆盖已有文件，`--force` 才替换。`--follow=false` 快照提交后文件内容与
stdout 模式逐字节一致；默认 follow 在运行期间写临时文件，正常停止
（`SIGINT`/`SIGTERM`/context 取消）时关闭 gzip 并原子发布，stdout 为空。
CSV/table 表头仍只写一次，轮转/截断/原地重写告警继续只写 stderr。

```bash
# 最近 50 条 warn+ 的 CSV 快照原子落盘并压缩
tracekit tail --dir ./traces --follow=false -n 50 --level warn \
  --format csv --columns ts,level,event,kv \
  --gzip --out ./recent-warnings.csv.gz

# 持续跟随写入 CSV 文件，Ctrl-C 后原子提交
tracekit tail --dir ./out --format csv --columns event,level,kv \
  --out ./live.csv

# 覆盖已有快照需显式 --force
tracekit tail --dir ./traces --follow=false -n 20 --format table \
  --out ./tail-table.txt --force
```

显式空白路径、`--out=-`、无 `--out` 的 `--force` 与已存在目标（未加
`--force`）都在写表头或校验来源之前失败（退出码 `1`、stdout 为空）；
`--gzip` 解压后与未压缩输出逐字节一致。`--agg`、`--format json-array`、
`--stats` 仍不适用于 `tail`。


## 11. T-72 追加：`stats` 原子输出与 gzip

`tracekit stats` 与 `tracekit bridge stats` 现在接受与 `query`/`tail` 相同的
`--out FILE`、`--gzip`、`--force`：省略时仍写 stdout 且字节不变；`--out` 自动
创建父目录，写同目录临时文件后原子 rename，默认拒绝覆盖已有文件，`--force`
才替换。文本汇总与 `--json` 汇总落到文件的内容与 stdout 模式逐字节一致，
`--gzip` 解压后也一致。

```bash
# 队列分组统计压缩落盘
tracekit stats --dir ./traces --by kv:queue --top 0 --gzip --out ./stats.txt.gz

# 历史桥 JSON 统计原子替换
tracekit bridge stats --db ./trace.db --by parent --top 0 --json \
  --out ./bridge-stats.json --force
```

参数错误（空白路径、`--out=-`、无 `--out` 的 `--force`、未加 `--force` 的
已存在目标）在扫描或打开数据库前失败，退出码 `1`、stdout 为空；来源/坏行/
缺库/写入失败会清理临时文件并保留已有目标。`index`、`bridge sync|prune|info`
仍不接受这三个参数。
