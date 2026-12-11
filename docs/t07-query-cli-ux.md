# T07 · query CLI 易用性迭代

> 分支：`t07-parallel-query-ux`　基线：`main`（含 P3/P4/P5/T06）

P3 解决了“查得对”和基础管道能力；这次迭代补齐三类日常摩擦：

1. **输出格式**：新增单行 `logfmt`，介于 JSONL 与多行 text 之间。
2. **错误提示**：参数拼错、源路径不存在、glob/level 非法时给出可执行的提示。
3. **示例**：`query --help` 内置过滤语法与命令示例，`query --examples` 给出
   可直接复制的排障/管道命令；`tracekit help query` 同样可用。

## 1. 输出格式

```bash
tracekit query --dir ./out --format jsonl   # 默认，一行一个 JSON 事件
tracekit query --dir ./out --format text    # 对齐表头 + 缩进 kv
tracekit query --dir ./out --format logfmt  # 一行 key=value
```

`logfmt` 示例：

```text
ts=2026-12-12T02:00:00.123456789Z level=warn event=queue.drop trace=0xab span=0xcd parent=0xef len=7 queue=inbound
```

规则：

- 字段顺序固定：`ts level event trace span [parent] [truncated]`，随后是 kv。
- kv 按 key 排序，保持确定性；字符串按需加引号（空格/引号/`=`/反斜杠/空值）。
- 一行一个事件，适合 `grep`、`awk`、`cut` 或继续接 shell 管道。
- `parent=` 仅非零时输出，`truncated=true` 仅在事件被截断时输出。
- 时间使用 RFC3339Nano（UTC）；与 JSONL 的 `ts` 语义一致。

格式只影响展示；过滤、排序、`--limit` 与 stdin 行为不变。

## 2. 帮助与示例

```bash
tracekit query --help       # 过滤语法、格式说明、常用示例
tracekit query --examples   # 更完整的排障/管道示例
tracekit help query         # 等价入口（写到 stdout）
```

示例覆盖：

```bash
# 最近 10 分钟，人类可读
tracekit query --dir ./out --last 10m --format text

# 单条 trace 的错误
tracekit query --dir ./out --trace 0x9f2c01ac --level error --format text

# AND 组合字段过滤
tracekit query --dir ./out --event 'queue.*' --kv 'len>=64' --kv queue=inbound

# stdin -> logfmt，接 grep/awk
tail -f /var/log/tracekit/*.ndjson \
  | tracekit query - --event 'fwd.*' --format logfmt
```

`--help` 输出到 stdout 并以 0 退出；未知参数不再打印 `flag` 包的长篇默认
usage，而是只保留一行可执行错误。

## 3. 错误提示

| 场景 | 提示 |
| --- | --- |
| `query --formt text` | `unknown flag --formt (did you mean --format?)` + help 提示 |
| `query --event` | `flag --event needs a value` + help 提示 |
| `query --event 'a['` | `--event "a[": invalid glob: syntax error in pattern` |
| `query --level nope` | `unknown level "nope" (want trace/debug/info/warn/error/fatal)` |
| `query --dir /typo` | `--dir "/typo": stat /typo: no such file or directory` |
| `query --dir segment.ndjson` | `--dir "...": not a directory (use --file for one segment)` |
| `query --file /missing` | `--file "/missing": stat /missing: no such file or directory` |
| `query --last 5m --until now` | `--last cannot be combined with --since or --until` |
| `query --since ... --until ...`（反向） | 报错中带两个格式化后的时间 |
| `query --kv '=x'` | 保留 `--kv "=x": missing key before "="` 上下文 |

不再静默返回空结果的典型场景：`--dir`/`--file` 拼错、事件 glob 写坏。空目录
仍然合法（可能还没产生分段），不会报错。

## 4. 兼容性

- 默认输出仍是 JSONL，字段与顺序不变；旧脚本无感。
- `json`、`ndjson` 仍是 `jsonl` 的别名；`text` 行为不变。
- `--examples`/`logfmt` 是纯增量参数/格式。
- `--last` 之前只与 `--since` 互斥；现在同时拒绝 `--until`，避免静默覆盖。
- 帮助从 stderr 改为 stdout；错误仍写 stderr，退出码不变。

## 5. 测试

| 测试 | 覆盖 |
| --- | --- |
| `TestQueryLogfmtFormat` | 字段顺序、parent、kv 排序、字符串引号 |
| `TestQueryLogfmtTypeAndKeyQuoting` | 特殊 key、bool/null、事件名引号 |
| `TestQueryHelpAndExamples` | help/examples 内容与 stdout/stderr |
| `TestQueryUnknownFlagSuggestion` | 拼写建议、无 flag 默认 usage 噪声 |
| `TestQueryActionableErrors` | 无源、坏路径、坏 glob、坏 level、last+until |
| `TestQueryFormatValidation` | 非法格式列出三种合法值 |

原有 P3/P4 的 text/JSONL/stdin/时间窗/limit/坏行测试全部保留并通过。
