# P2 · query/tail 加固

> 分支：`p2-queries-hardening`　基线：`main`（含 T-01 + P1）

P2 不新增事件类型，只补查询侧的可用性与边界行为。

## 1. 时间范围

`--since` / `--until` 仍是含边界的 `ts_ns` 过滤，新增输入形式：

| 输入 | 含义 |
| --- | --- |
| `2026-12-12T01:02:03Z` | RFC3339 / RFC3339Nano |
| `2026-12-12` | 本地日期 00:00:00 |
| `1765501323` | Unix 秒 |
| `1765501323000000000` | Unix 纳秒 |
| `10m` / `1h30m` | 相对现在：10 分钟前 / 1.5 小时前 |
| `now` / `today` / `yesterday` | 当前时刻 / 今天 0 点 / 昨天 0 点 |

`--last D` 是 `--since now-D --until now` 的缩写，与 `--since` 互斥：

```bash
tracekit query --dir ./traces --last 10m
tracekit query --dir ./traces --since 30m --until 5m
tracekit stats --dir ./traces --last 1h --by level
```

相对时间一律表示“多久以前”，负数直接报错，避免静默跑到未来。

## 2. 字段过滤（`--kv`）

可重复，多个条件为 AND。语法：

| 写法 | 语义 |
| --- | --- |
| `k=v` | 等于（字符串形式） |
| `k!=v` | 不等于；字段缺失也算不等于 |
| `k~substr` | 子串包含 |
| `k!~substr` | 子串不包含；字段缺失也算不包含 |
| `k>=n` `k>n` `k<=n` `k<n` | 数值/时长比较 |
| `k` | 字段存在 |
| `!k` | 字段不存在 |

数值比较先按数字解析，再尝试 Go duration（`1ms`、`2h`）；因此
`Duration` 字段（编码为纳秒整数）可直接写 `--kv dur>=5ms`。非数值字段
不会匹配排序操作符，避免字符串误命中。

```bash
tracekit query --dir ./traces --kv 'status>=500' --kv 'path~api'
tracekit query --dir ./traces --kv 'ok=false'
tracekit query --dir ./traces --kv '!trace_id'
tracekit tail  --dir ./traces -f --kv 'queue=inbound'
```

`KVFilter` 新增 `Op` 字段，零值保持原有的“精确相等”行为，旧调用不受影响。

## 3. `tail -f`

- `-f` 与 `--follow` 等价（默认 true）；`-f=false` 打印快照后退出。
- `-n N` 先输出现有分段拼接后的最后 N 条匹配事件；`-n 0` 只看新事件。
- 轮转/新建 `*.ndjson` 自动发现；按文件身份（`os.SameFile`）识别同路径
  rename+recreate 轮转（即使新文件比旧偏移更大或等大），与同一文件变短截断
  一样从 0 重读并在 stderr 告警。同一 inode 经 `copytruncate` 原地重写并回涨到
  旧偏移以上（或等长）时，依据旧偏移前 64 字节指纹变化识别并输出
  `rewritten in place, restarting at 0`；正常追加不触发。

```bash
tracekit tail --dir ./traces -f -n 0 --level warn
tracekit tail --dir ./traces -f=false -n 50
```

## 4. 边界行为

| 场景 | 行为 |
| --- | --- |
| 空文件 | 0 条事件，正常退出 |
| 损坏行 | 默认报错并带 `文件:行号`；`--skip-bad` 跳过继续 |
| 未写完的末行（无 `\n`） | 忽略该残行，不报错；下一次查询/下一 tick 再读 |
| 超大行（> 8 MiB） | query/stats 默认明确报错，`--skip-bad` 跳过；tail 跳过该行、stderr 告警并继续 |
| 并发追加 | query 读取 `[0,size)` 快照；tail 用字节偏移增量读取，只消费完整行，不重复 |
| 文件截断/轮转 | tail 检测文件身份变化（rename+recreate）、`size < offset`（截断）或旧偏移前 64 字节指纹变化（`copytruncate` 原地重写回涨/等长）后从头重读 |

## 5. 验证

```bash
go build ./... && go vet ./... && go test ./... && go test -race ./...
```

新增测试：
- `cmd/tracekit/query_test.go`：时间/相对时间、`--last`、kv 全部操作符、空文件、坏行、残行、超大行、`tail -f=false`、超大行跳过、并发追加 + 半行写入。
- `query_hardening_test.go`：核心 `matchKV` 语义、跨文件 `Limit`、残行忽略、`SkipBad`。
