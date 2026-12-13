# 输出稳定性示例：确定性数据 + 逐字节可重复的查询结果

`example/query-stability` 是
[`docs/query-output-stability.md`](../../docs/query-output-stability.md) 的可运行
配套示例。它不启动服务，直接写两份**固定时间戳、固定 id** 的 NDJSON 分段，然后
用 `tracekit query/stats` 演示：

- 文件扫描顺序按文件名升序，与创建顺序无关；
- 聚合并列时按组名升序，`--top` 先排序再截断；
- 缺失字段计入 `skipped`，不当成 0；
- CSV 表头、KV key 顺序、JSONL 字段顺序固定；
- 同一份数据重复查询，stdout 逐字节相同。

## 1. 生成数据

```bash
go run ./example/query-stability -dir ./traces-stability
```

```text
dir=traces-stability events=6 segments=2 bytes=1255
scan order: segment-01.ndjson, segment-02.ndjson (lexical, creation order ignored)
```

生成器会先写 `segment-02.ndjson`，再写 `segment-01.ndjson`；重复执行只覆盖
`segment-*.ndjson`，不会累积重复事件。数据固定为：

| 文件 | 事件 | 关键字段 |
| --- | --- | --- |
| `segment-01.ndjson` | 3× `http.request.end` | `path=/alpha|/beta|/gamma`，`bytes=100`，`dur=1ms` |
| `segment-01.ndjson` | 2× `queue.enqueue` | `inbound` 带 `dur`；`outbound` 故意缺 `dur` |
| `segment-02.ndjson` | 1× `db.query` | `table=items`，`dur=3ms` |

所有时间戳从 `2026-12-13T00:00:00Z` 起每毫秒一条，trace id 固定为 `0x100`。

## 2. 观察顺序与并列

先构建 CLI，以下命令都在仓库根目录执行：

```bash
go build -o ./bin/tracekit ./cmd/tracekit
```

虽然 `segment-02` 先创建，`--limit 3` 仍取 `segment-01` 的前三条：

```bash
./bin/tracekit query --dir ./traces-stability --limit 3 --format logfmt
```

```text
ts=2026-12-13T00:00:00Z level=info event=http.request.end trace=0x100 span=0x101 bytes=100 dur=1000000 path=/alpha status=200
ts=2026-12-13T00:00:00.001Z level=info event=http.request.end trace=0x100 span=0x102 bytes=100 dur=1000000 path=/beta status=200
ts=2026-12-13T00:00:00.002Z level=info event=http.request.end trace=0x100 span=0x103 bytes=100 dur=1000000 path=/gamma status=200
```

三个分组的 `sum(bytes)` 都是 100，输出按组名升序：

```bash
./bin/tracekit query --dir ./traces-stability --event 'http.*' --agg sum --agg-field bytes --group-by kv:path --format text
```

```text
sum bytes group=kv:path:/alpha = 100  events=1 samples=1 skipped=0
sum bytes group=kv:path:/beta = 100  events=1 samples=1 skipped=0
sum bytes group=kv:path:/gamma = 100  events=1 samples=1 skipped=0
```

`queue.enqueue` 有两条事件，但 `outbound` 没有 `dur`，所以 `samples=1`、
`skipped=1`：

```bash
./bin/tracekit query --dir ./traces-stability --agg p95 --agg-field dur --group-by event --format jsonl
```

```text
{"agg":"p95","field":"dur","group_by":"event","group":"db.query","events":1,"samples":1,"skipped":0,"value":3000000}
{"agg":"p95","field":"dur","group_by":"event","group":"queue.enqueue","events":2,"samples":1,"skipped":1,"value":2000000}
{"agg":"p95","field":"dur","group_by":"event","group":"http.request.end","events":3,"samples":3,"skipped":0,"value":1000000}
```

CSV 的 `kv` 是紧凑 JSON，key 已排序：

```bash
./bin/tracekit query --dir ./traces-stability --event 'queue.*' --format csv
```

```text
ts,ts_ns,level,event,trace,span,parent,kv
2026-12-13T00:00:00.003Z,1797120000003000000,info,queue.enqueue,0x100,0x104,,"{""bytes"":256,""dur"":2000000,""len"":64,""queue"":""inbound""}"
2026-12-13T00:00:00.004Z,1797120000004000000,warn,queue.enqueue,0x100,0x105,,"{""bytes"":32,""len"":8,""queue"":""outbound""}"
```

## 3. 验证逐字节稳定

```bash
for i in 1 2 3; do
  ./bin/tracekit query --dir ./traces-stability \
    --agg p95 --agg-field dur --group-by event --format jsonl > "out.$i"
done
cmp out.1 out.2 && cmp out.2 out.3 && sha256sum out.1
```

stdin 按相同文件顺序输入时，输出与 `--dir` 相同：

```bash
cat ./traces-stability/*.ndjson | ./bin/tracekit query - --format logfmt
```

## 4. 自动测试

```bash
go test ./example/query-stability -v
```

测试覆盖：

- 两次生成的文件名与内容逐字节相同；
- 文档里的每个查询连续执行 3 次，stdout 完全一致，并与 golden 输出比对；
- `stdin` 与 `--dir` 在 `logfmt/text/csv/json-array` 下输出相同。

完整契约、边界与 `fix-hotpath-budget` 审阅结论见
[`docs/query-output-stability.md`](../../docs/query-output-stability.md)；过滤和
聚合语法见 [`docs/query-cli-guide.md`](../../docs/query-cli-guide.md)。
