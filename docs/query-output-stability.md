# query CLI 输出稳定性

> 面向把 `tracekit query/stats` 接进脚本、告警、golden diff 或发布回归的使用方。
> 本文说明“同样的数据 + 同样的命令 = 逐字节相同的输出”覆盖哪些部分、边界在
> 哪里，以及如何自己验证。配套可运行示例见
> [`example/query-stability`](../example/query-stability/README.md)。

## 0. 为什么单独讲稳定性

热路径预算测试 `TestEmitHotPathBudget` 最近改为用 `testing.AllocsPerRun`
采样分配（见 [`CHANGELOG.md`](../CHANGELOG.md)）：采样窗口内固定
`GOMAXPROCS(1)`，只统计被测热路径的 per-op 分配，不再把后台 GC/运行时 goroutine
的偶发分配算进来。这是**测试侧**的确定性修复，不改变生产代码。

从使用方视角，对应的要求是：查询结果不能依赖 map 迭代顺序、调度顺序或机器
负载。否则 `diff`、`cmp`、告警去重和发布回归都会出现“内容没变但输出变了”的
假警报。tracekit 的顺序、排序和序列化规则如下。

## 1. 先造一份确定性数据

```bash
go run ./example/query-stability -dir ./traces-stability
```

输出（文件大小固定）：

```text
dir=traces-stability events=6 segments=2 bytes=1255
scan order: segment-01.ndjson, segment-02.ndjson (lexical, creation order ignored)
```

示例故意**先写 `segment-02.ndjson`、再写 `segment-01.ndjson`**，并且：

- 三个 `http.request.end` 的 `bytes` 总和完全相同，用来暴露聚合并列时的排序；
- 一个 `queue.enqueue` 没有 `dur`，用来展示 `skipped` 而不是按 0 计算；
- 时间戳、trace/span id 全部固定，重复生成得到逐字节相同的数据。

先构建 CLI，后续命令都在仓库根目录执行：

```bash
go build -o ./bin/tracekit ./cmd/tracekit
```

## 2. 顺序契约

| 场景 | 规则 |
| --- | --- |
| `--dir` / 目录参数 | 只读 `*.ndjson`，按**文件名升序**扫描；创建顺序、mtime 不参与 |
| `--file` / 位置参数 | 同样先收集再按路径升序排序；重复路径去重 |
| 文件内 | 严格按行顺序；半行（末尾无换行）忽略，坏行默认报错 |
| `--limit N` | 在上述顺序上取前 N 条，不是随机/抽样 |
| stdin（`-`） | 保持输入行顺序；不能与 `--dir`/`--file` 混用 |
| `tail -f` | 持续追加，天然会随写入变化，不属于 golden diff 场景 |

因此即使 `segment-02` 先落盘，前三条仍然是 `segment-01` 里的 `/alpha`、
`/beta`、`/gamma`：

```bash
./bin/tracekit query --dir ./traces-stability --limit 3 --format logfmt
```

```text
ts=2026-12-13T00:00:00Z level=info event=http.request.end trace=0x100 span=0x101 bytes=100 dur=1000000 path=/alpha status=200
ts=2026-12-13T00:00:00.001Z level=info event=http.request.end trace=0x100 span=0x102 bytes=100 dur=1000000 path=/beta status=200
ts=2026-12-13T00:00:00.002Z level=info event=http.request.end trace=0x100 span=0x103 bytes=100 dur=1000000 path=/gamma status=200
```

把同样的两个文件按 `segment-01`、`segment-02` 顺序喂给 stdin，输出与 `--dir`
逐字节相同：

```bash
cat ./traces-stability/*.ndjson | ./bin/tracekit query - --format logfmt
```

（glob 的顺序由 shell/locale 决定；需要绝对可移植时显式写两个文件名或先
`sort`。）

## 3. 聚合排序与“采样”

聚合没有随机采样：每个命中事件都会进入累加器，`p50`/`p90`/`p95`/`p99` 用
nearest-rank，数字来自完整样本集合（字段缺失/非数值只增加 `skipped`）。

| 情况 | 规则 |
| --- | --- |
| 分组排序 | `value` 降序，然后组名升序（稳定 tie-break） |
| `--top N` | 先完整排序再截断，不是流式近似 |
| `count` | 与字段无关，`value == events`，所有命中都算 sample |
| `sum/avg/p50/p90/p95/p99` | 缺字段或非数值计入 `skipped`，不当作 0 |
| `p50/p90/p95/p99` | 排序后取第 `ceil(p*n)` 个样本（如 p95 为 `ceil(0.95*n)`），不插值；整数纳秒 |
| 非分组聚合 | 只输出一行，字段为 `-` 时按 count 渲染 |

三个 `kv:path` 分组的 `bytes` 总和都是 100，输出按组名升序，而不是 map 顺序：

```bash
./bin/tracekit query --dir ./traces-stability --event 'http.*' --agg sum --agg-field bytes --group-by kv:path --format text
```

```text
sum bytes group=kv:path:/alpha = 100  events=1 samples=1 skipped=0
sum bytes group=kv:path:/beta = 100  events=1 samples=1 skipped=0
sum bytes group=kv:path:/gamma = 100  events=1 samples=1 skipped=0
```

`queue.enqueue` 有 2 条事件，但只有 1 条带 `dur`；p95 明确报告 `skipped=1`，
并按 value 降序排在 `http.request.end` 前面：

```bash
./bin/tracekit query --dir ./traces-stability --agg p95 --agg-field dur --group-by event --format jsonl
```

```text
{"agg":"p95","field":"dur","group_by":"event","group":"db.query","events":1,"samples":1,"skipped":0,"value":3000000}
{"agg":"p95","field":"dur","group_by":"event","group":"queue.enqueue","events":2,"samples":1,"skipped":1,"value":2000000}
{"agg":"p95","field":"dur","group_by":"event","group":"http.request.end","events":3,"samples":3,"skipped":0,"value":1000000}
```

## 4. 序列化契约

| 输出 | 稳定性保证 |
| --- | --- |
| `jsonl`（默认） | 一行一个事件/聚合结果；对象字段顺序固定；空结果不输出行 |
| `json-array` | 顺序同扫描顺序；空结果输出 `[]` |
| `csv` | 表头固定（事件：`ts,ts_ns,level,event,trace,span,parent,kv`；聚合：`agg,field,group_by,group,value,events,samples,skipped`），`kv` 是紧凑 JSON |
| `text/table` | 时间固定为 UTC 毫秒/表头固定；KV 按 key 升序，长行折行只依赖内容 |
| `logfmt` | 固定字段顺序，KV key 升序；需要引用的值统一用 Go 引号规则 |
| 数字 | 聚合值用最短十进制表示（`strconv.FormatFloat(..., 'f', -1, 64)`），不随 locale 变化 |
| 时间 | 来自事件的 `ts_ns`，不是查询时刻；同一数据不会因运行时间变化 |

CSV 中 `kv` 的 key 也被排序，即使写入时 map 的插入顺序不同：

```bash
./bin/tracekit query --dir ./traces-stability --event 'queue.*' --format csv
```

```text
ts,ts_ns,level,event,trace,span,parent,kv
2026-12-13T00:00:00.003Z,1797120000003000000,info,queue.enqueue,0x100,0x104,,"{""bytes"":256,""dur"":2000000,""len"":64,""queue"":""inbound""}"
2026-12-13T00:00:00.004Z,1797120000004000000,warn,queue.enqueue,0x100,0x105,,"{""bytes"":32,""len"":8,""queue"":""outbound""}"
```

`stats --json` 的 map 同样按键排序；`segments/events/bytes` 取决于实际文件内容，
同一份数据下固定：

```bash
./bin/tracekit stats --dir ./traces-stability --json
```

```text
{"segments":2,"events":6,"bytes":1255,"truncated":0,"from_ns":1797120000000000000,"to_ns":1797120000005000000,"levels":{"info":5,"warn":1},"events_by_name":{"db.query":1,"http.request.end":3,"queue.enqueue":2}}
```

## 5. 预算采样确定性（P-fix-hotpath 审阅结论）

`fix-hotpath-budget` 只改了两个测试文件里的约定，没有改 `tracekit`/CLI 的行为：

- 分配预算：`testing.AllocsPerRun(ops, fn)` 内部固定 `GOMAXPROCS(1)` 后采样，
  返回 per-op 平均值；真正的热路径回归（每事件分配 1 个对象）仍会失败，后台 GC
  的一次性分配不再误报。
- 时间预算：先 `runtime.GC()`，计时窗口内 `debug.SetGCPercent(-1)`，跑 5 轮取
  最优；结束后恢复原 GC 百分比。墙钟预算在共享机器上仍有理论抖动，但不再受
  分配采样影响。
- 对使用方：Emit/EmitSpan 仍是 0 alloc、~110–125ns/op；查询输出不读取这些
  计数，也不依赖 `GOMAXPROCS`。

复跑门槛测试（Linux/macOS/Windows）：

```bash
go test -run '^TestEmitHotPathBudget$' -count=5 -v .
```

审阅时观察到：分配断言在 5 次复跑中始终是 `0 allocs`；墙钟断言在机器满载时
仍可能出现一次 `EmitSpan` 超过 200ns 的抖动（本机曾出现 217ns，其余轮次
124–165ns）。因此把墙钟预算当作趋势门槛：失败时先确认机器负载并复跑，不要
据此判断 query 输出不稳定；只有 `allocs != 0` 才是确定性的热路径回归。

## 6. 自己验证输出稳定

```bash
go build -o ./bin/tracekit ./cmd/tracekit
go run ./example/query-stability -dir ./traces-stability

for i in 1 2 3; do
  ./bin/tracekit query --dir ./traces-stability \
    --agg p95 --agg-field dur --group-by event --format jsonl > "out.$i"
done
cmp out.1 out.2 && cmp out.2 out.3 && sha256sum out.1
```

期望三次哈希相同。仓库内还有两类自动校验：

```bash
go test ./example/query-stability -v
go test . -run 'TestDocsQueryStability' -v
```

前者验证数据集逐字节可复现、每个文档命令连续运行 3 次输出相同、stdin 与
`--dir` 等价；后者从本页抓取命令并比对下方预期输出，防止文档漂移。

## 7. 边界

- **正在写入的目录**：两次查询之间可能新增完整行；做 golden diff 前先停写或
  复制一份目录。只有完整行参与查询，半行会被忽略。
- **ring 丢弃**：高负载下 tracer 可能因为 ring 满而丢弃事件（见
  `Stats.Dropped`）；查询只看到已落盘的部分。稳定性指“同一批文件”，不是
  “任意时刻的采样快照”。
- **显式文件参数也会排序**：`--file b --file a` 与 `--file a --file b` 等价；
  需要自定义顺序时请用 stdin。
- **locale/时区**：时间和排序均为 UTC/字节序，不受 locale 影响；shell glob 的
  顺序仍由 shell 决定。
- **`tail -f`/未关闭段**：属于流式视图，不承诺两次输出相同。

## 8. 相关文档

- [查询语法权威指南](query-cli-guide.md)：过滤、时间窗、格式与聚合参数。
- [查询示例索引](query-examples.md)：按任务组织的可复制命令。
- [聚合与导出教程](aggregation-export-tutorial.md)：从 count 到 CSV/JSON 数组。
- [可运行示例](../example/query-stability/README.md)：本文数据的生成器与端到端测试。
- [性能基准](benchmarks.md)：热路径、查询 QPS 与 CLI 端到端数据。
