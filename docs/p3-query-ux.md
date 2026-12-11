# P3 · query CLI 易用性

> 分支：`p3-query-ux`　基线：`main`（T-01..T-05 + P1/P2）

P1/P2 解决了“查得对”，P3 解决“查得顺手”：同一套过滤条件既能输出机器可读的
NDJSON 接管道，也能输出人类可读的文本；输入侧支持 `stdin`，可以放在
`tail -f` / `zcat` / `kubectl logs` 之后。

## 1. 交付物

| 交付 | 位置 | 说明 |
| --- | --- | --- |
| 文本输出 | [`cmd/tracekit/format.go`](../cmd/tracekit/format.go) | `--format text`：表头 + 缩进 kv |
| stdin 输入 | [`cmd/tracekit/input.go`](../cmd/tracekit/input.go) | `-` / `--file -`，流式匹配 |
| query 接线 | [`cmd/tracekit/main.go`](../cmd/tracekit/main.go) | `--format`、`-` 预处理、复用全部过滤参数 |
| 测试 | [`cmd/tracekit/query_ux_test.go`](../cmd/tracekit/query_ux_test.go) | 格式/管道/时间窗/limit/坏行/混用报错 |
| 文档 | `README.md`、`docs/DESIGN.md` §7.2 | 用法与语义 |

## 2. 过滤语法

多个条件为 AND；`--kv` 可重复。

| 写法 | 语义 |
| --- | --- |
| `--event 'queue.*'` | 事件名精确匹配或 glob（`path.Match`） |
| `--kv k=v` | 字段等于（按字符串比较） |
| `--kv k!=v` | 不等于；字段缺失也算满足 |
| `--kv k~sub` / `k!~sub` | 子串包含/不包含；缺失字段满足 `!~` |
| `--kv k>=n` / `k<n` | 数值或时长比较（`dur>=5ms`、`status>=500`） |
| `--kv k` / `--kv '!k'` | 字段存在/不存在 |
| `--trace/--span/--parent` | 十进制或 `0x` 十六进制 id |

时间窗（含边界）：

```bash
tracekit query --dir ./out --since 2026-12-12T02:00:00Z --until 2026-12-12T03:00:00Z
tracekit query --dir ./out --since 30m --until 5m     # 30 分钟前 .. 5 分钟前
tracekit query --dir ./out --last 10m                 # == --since now-10m --until now
```

支持 RFC3339(Nano)、日期、Unix 秒/纳秒、相对时长与 `now/today/yesterday`；
`--last` 与 `--since/--until` 互斥。负的相对时间会报错，不会静默跑到未来。

## 3. 输出：NDJSON（默认）、text 与 logfmt

### 3.1 `--format jsonl`（默认）

一行一个事件，字段与落盘 schema 一致：

```json
{"v":1,"ts":"2026-12-12T02:00:00.123456789Z","ts_ns":1797031200123456789,"level":"warn","trace":"0xab","span":"0xcd","parent":"0","event":"queue.drop","kv":{"len":7,"queue":"inbound"}}
```

`json`、`ndjson` 是等价别名。默认格式保持不变，因此旧脚本、`jq`、再喂给
`tracekit query -` 都不受影响。

### 3.2 `--format text`

```text
2026-12-12T02:00:00.123Z  WARN   queue.drop                      trace=0xab span=0xcd
    len=7 queue=inbound
```

规则：

- 时间统一 UTC、固定毫秒宽度；级别大写并左对齐 5 列；事件名左对齐 30 列。
- `trace=`/`span=` 始终输出，`parent=` 仅在非零时输出；被截断的事件追加
  `truncated=true`。
- kv 按 key 排序，4 空格缩进，超过 100 列自动换行。
- 字符串默认裸输出（`path=/a`）；包含空格、引号、`=`、反斜杠或为空时用
  Go 风格引号（`note="a b"`）。数字保留原始文本，bool 为 `true/false`。
- 没有 kv 的事件只占一行，便于 `grep`/`wc -l`。

### 3.3 `--format logfmt`

```text
ts=2026-12-12T02:00:00.123Z level=warn event=queue.drop trace=0xab span=0xcd len=7 queue=inbound
```

固定字段顺序为 `ts level event trace span [parent] [truncated]`，随后是排序后的
kv；一行一个事件，适合 `grep`/`awk`/`cut`。字符串按需加引号，时间使用
RFC3339Nano（UTC）。

三种格式只改变展示，不改变过滤与排序；需要继续处理时用默认 JSONL。

## 4. stdin：把 query 放进管道

```bash
# 位置参数 - 或 --file - 等价
tail -f /var/log/tracekit/*.ndjson \
  | tracekit query - --event 'fwd.*' --kv 'len>=64' \
  | jq -c '{event, kv}'

zcat old.ndjson.gz | tracekit query - --since 2026-12-01 --format text

# 过滤结果继续作为下一次查询的输入
tracekit query --dir ./out --level error \
  | tracekit query - --kv 'reason~timeout'
```

约束与语义：

- `-` 必须是唯一输入源；与 `--dir`/其它 `--file` 混用直接报错，避免输出顺序
  不确定。
- `-` 可以写在过滤参数之前（CLI 会先摘出裸 `-` 再交给 flag 解析），例如
  `query - --event x`；`--file -` 在任意位置都可以。
- stdin 的 EOF 是确定的：**管道最后一行没有换行也会被解析**；文件输入仍按
  写入中处理、忽略无换行的尾行。
- 空行跳过；坏 JSON 默认报错（`stdin:行号`），`--skip-bad` 跳过；单行上限
  8 MiB。
- `--limit`、`--since/--until`、`--level`、`--event`、`--kv` 全部同样生效，
  匹配逻辑复用 `tracekit.MatchEvent`，与文件查询一致。

## 5. 错误信息

```text
$ tracekit query --format yaml --dir ./out
tracekit query: --format: unknown "yaml" (want "jsonl" or "text")

$ tracekit query - --dir ./out
tracekit query: stdin ("-") must be the only source; remove --dir/--file

$ printf 'not json\n' | tracekit query -
tracekit query: stdin:1: invalid character 'o' in literal null (expecting 'u')
```

`tracekit query|stats|tail -h/--help` 打印各子命令的 flag 列表并以 0 退出，
不再出现 `flag: help requested`。

## 6. 测试

| 测试 | 覆盖 |
| --- | --- |
| `TestQueryTextFormat` | 表头对齐、parent、排序 kv、按需引号 |
| `TestQueryTextFormatWrapsLongKV` | 100 列换行与缩进 |
| `TestQueryTextFormatNoKV` | 无 kv 时单行 |
| `TestQueryDefaultFormatIsJSONL` | 默认格式与 `json`/`ndjson` 别名 |
| `TestQueryLogfmtFormat` | 单行字段顺序、parent、排序与引号 |
| `TestQueryStdinFiltersAndLimit` | stdin + event/kv/level/limit、无尾换行、`--file -` |
| `TestQueryStdinTimeWindow` | stdin 上 `--since/--until` |
| `TestQueryStdinSkipBadAndPartialLine` | 坏行报错/跳过、text 输出 |
| `TestQueryStdinCannotMixSources` | `-` 与 dir/file 混用报错 |
| `TestQueryFormatValidation` / `TestQueryStdinEmpty` | 非法格式、空输入 |

原有 P1/P2 的查询/时间/kv/tail 测试全部保留并通过。

## 7. 非目标与兼容性

- 不引入颜色/分页/TUI；机器可读优先，text 仅做基本对齐。
- 不改变默认 NDJSON 字段与顺序；`--format` 是纯增量参数。
- 不做 SQL/表达式语言；过滤仍是固定 flag，便于脚本拼装。
- 不自动识别 gzip；压缩输入先用 `zcat`/`gunzip -c`。
