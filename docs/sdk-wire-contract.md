# 跨语言 NDJSON 线格式契约

> 适用：tracekit v0.5.x（Go 核心/Go SDK、Python embed SDK、CLI）
> 本页把三端共享的 NDJSON 线格式、Python 读写错误语义和 `emit_error*` helper
> 写成可执行清单。p20–p23 的 SDK/CLI 迭代都在这里收口，相关测试可直接复制运行。

线格式是 Go 与 Python 之间**唯一**的耦合点：两者可以写同一个目录，也可以互相
读取对方的分段。CLI 只依赖同一份线格式，不依赖任何 SDK。修改线格式前，先读
[事件兼容性与加法规则](#3-加法兼容规则)。

## 1. 顶层字段（固定顺序）

Go writer 与 Python writer 都按下面的顺序输出，测试逐行断言 key 顺序：

```json
{"v":1,"ts":"2026-12-12T02:00:00.123456789Z","ts_ns":1797037200123456789,
 "level":"info","trace":"0x9f2c01ac","span":"0x1a2b3c","parent":"0",
 "event":"wire.align","kv":{"queue":"inbound","len":64,"dur":1500000}}
```

| 顺序 | 字段 | JSON 类型 | 说明 |
| --- | --- | --- | --- |
| 1 | `v` | number(int) | 事件 schema 版本，当前固定 `1`，与模块版本无关 |
| 2 | `ts` | string | RFC3339Nano UTC，固定 9 位小数，例如 `...00.123456789Z` |
| 3 | `ts_ns` | number(int) | Unix 纳秒，排序/时间窗以它为准 |
| 4 | `level` | string | `trace`/`debug`/`info`/`warn`/`error`/`fatal` |
| 5 | `trace` | string | 十进制 `0` 或 `0x` 十六进制 trace id |
| 6 | `span` | string | 十进制 `0` 或 `0x` 十六进制 span id |
| 7 | `parent` | string | 十进制 `0` 或 `0x` 十六进制 parent span id |
| 8 | `event` | string | 非空、点分低基数事件名，例如 `queue.enqueue` |
| 9 | `kv` | object | typed 业务字段；键不重复，值见下一节 |

可选的 `trunc_kv`（`bool`）只在该行发生 kv 截断时出现，**固定排在第 10 位**，
读取侧不要把未知字段当成解析失败。

## 2. kv 类型映射

| 语义 | Go helper | Python helper | JSON 类型 | 示例 |
| --- | --- | --- | --- | --- |
| 字符串 | `Str` | `Str` | string | `"inbound"` |
| 有符号整数 | `Int` | `Int` | number(int) | `64` |
| 无符号整数 | `Uint` | `Uint` | number(int) | `4096` |
| 布尔 | `Bool` | `Bool` | bool | `true` |
| 浮点 | `Float` | `Float` | number(float) | `0.5` |
| 耗时 | `Dur` | `Dur` | number(int) | `1500000`（纳秒） |

约定：

- 所有耗时都用 `Dur`/`dur`，线上是**整数纳秒**；这样
  `--agg p95 --agg-field dur` 与 Python `aggregate(field="dur")` 都能直接工作。
- `dur` 不要先转字符串再包一层 `Str`，否则聚合会得到 `samples=0`。
- 写入端不做浮点格式化差异处理；读取端按 JSON 原生类型解析。
- 业务字段只放稳定标识、长度、状态和耗时，不放凭据、私钥、完整正文。

## 3. 加法兼容规则

1. **读取端忽略未知顶层字段和未知 kv 键。** 新版本可以增加字段而不破坏旧
   reader；`test_wire_alignment.py` 用带 `future_field` 的 Go 行验证这一点。
2. **写入端不改已有字段的顺序和类型。** 读取端不应依赖 key 顺序，但契约测试
   会把顺序钉住，防止无意漂移。
3. **`trunc_kv` 是可选加法字段。** 它出现时排在最后；普通事件没有该键。
4. **单行上限 8 MiB。** Go 侧为 `internal/tkwire.MaxLineBytes`，Python 侧为
   `MAX_LINE_BYTES`；超长行报错时提示拆分事件或启用 `skip_bad`。
5. **EOF 残行忽略。** 正在写入、尚未出现换行的最后一行不会被当成坏行；
   下一次读取会看到完整行。

## 4. Python 写侧错误（t16 + p23）

写侧在参数错误时给出可执行的修复建议，而不是只抛通用异常：

| 症状 | 错误文本关键片段 | 修复 |
| --- | --- | --- |
| 事件名为空 | `event name must be a non-empty string` | 用 `module.action`，例如 `queue.enqueue` |
| 位置参数不是 `Field` | `emit fields must be Field values` | 用 `Str/Int/Uint/Bool/Float/Dur` 或 `**kwargs` |
| 字段 key 为空 | `field key must be a non-empty string` | 检查 helper 的第一个参数 |
| 位置参数与 `kwargs` 重复 | `duplicate field key` | 同一个 key 只写一次 |
| 非法 `*_TRACE_LEVEL` | `invalid ..._TRACE_LEVEL` 并列出允许值 | 改成 `trace|debug|info|warn|error|fatal` |
| 非法 `Config.min_level` | `invalid config: Config.min_level ... is not a valid level` | 用 `Level` 枚举或合法名称/别名 |
| `emit`/`emit_span` 级别拼错 | `invalid level 'loud' (want trace|...|fatal)` | 用 `Level` 或合法名称；不再静默降级 |
| 非法容量/分段/刷新间隔 | 提示 `0` 表示默认值 | 传正整数；刷新间隔支持 `100ms`/`1h30m` |
| `close()` 后调用 `flush()` | `ErrClosed ... call flush() before close()` | 把 `flush()` 放到 `close()` 之前 |

`Config.dir` 指向单个 `*.ndjson` 文件时，错误会提示改用
`Reader(files=[...])`；目录只用于分段。

## 5. Python 读侧错误（p23 / T17）

读侧错误统一带**文件名 + 行号 + 修复方式**（`QueryError`，`ValueError` 与
`TracekitError` 的子类）：

| 症状 | 错误文本关键片段 | 修复 |
| --- | --- | --- |
| 空行 | `empty NDJSON line (want one JSON object per line)` | 跳过空行或修正 writer |
| 非法 JSON | `invalid NDJSON: ... (want one compact JSON object per line)` | 一行一个紧凑 JSON 对象 |
| 非对象行 | `NDJSON line must be a JSON object, got list` | 每行只能是事件对象 |
| 分段中的坏行 | `<path>:<line>: <原因>` | 修 writer；诊断期可 `skip_bad=True` |
| `dir` 指向文件 | `dir ... is a file (want a segment directory)` | 用 `Reader(files=[...])` |
| 超过 8 MiB 的行 | `line exceeds 8388608 bytes` | 拆分事件或 `skip_bad=True` |
| 非法 `min_level` | `min_level ... is not a valid level` 并列出允许值 | 用合法级别 |
| `since` 晚于 `until` | `since is after until (inclusive bounds)` | 检查时间窗顺序 |
| 负数 `limit` | `limit must be >= 0 (0 means no limit)` | 用 `0` 表示不限 |
| 空 kv 过滤 | `empty kv filter (want key, key=value, ...)` | 给出完整 `key=value`/`key>=number` |
| 未知聚合模式 | `unknown agg ... (want "count", "sum", "avg", "p50", "p90", "p95", or "p99")` | 用七种模式之一 |
| 空聚合字段 | `agg field must not be empty (for durations use field='dur')` | 指定数值字段（`count` 不需要） |
| 未知分组维度 | `group_by: unknown ... (want level/event/trace/span/parent/kv:KEY)` | 用列出的维度 |

过滤语义与 CLI 完全一致：event glob、`kv` 全语法、级别、trace/span/parent、
时间窗、`limit` 跨文件累计、`skip_bad`。未知加法字段不会让读取失败。

## 6. `emit_error*` helper

Python SDK 提供三个入口，Go 侧对应 `EmitError`：

| Python | 写入位置 | 典型场景 |
| --- | --- | --- |
| `tracer.emit_error(event, err, *fields)` | 当前 context span（无则根 span） | 请求处理中的失败分支 |
| `tracer.emit_error_span(span, event, err, *fields)` | 显式 span | 已持有 span 的 worker/子任务 |
| `tracer.emit_error_root(event, err, *fields)` | 进程根 span | 启动、关闭、后台守护错误 |

三者共享同一套语义：

- `err` 不为 `None` 时自动追加 `error` 字段，按 160 个 UTF-8 字节截断；
- 发生截断时再追加 `trunc_error=true`（普通 kv 布尔字段，不是顶层线格式字段）；
- `err is None` 时不写 `error` 字段；
- 调用方显式传入 `error` 时不重复追加，显式传入 `trunc_error` 时不覆盖；
- 不改变业务控制流：Python 侧仍由调用方 `raise`，Go 入口仍返回原 error；
- SDK 不 panic、不阻塞写盘；写盘失败通过 `stats().write_errors` 暴露。

## 7. p20–p23 迭代落点

| 迭代 | 结果 | 文档/测试入口 |
| --- | --- | --- |
| p20 | 纯重构 `ndjsonSink` 段生命周期，抽取 `internal/tkwire`；字节格式与公开 API 不变 | [benchmarks §10](benchmarks.md) · [`internal/tkwire`](../internal/tkwire/tkwire.go) |
| p21 | 同一台机器复测 p20 前后基线，确认热路径 0 alloc、无数量级回归 | [benchmarks §10](benchmarks.md) |
| p22 | quickstart 命令/预期输出修正，新增 5 条新用户 FAQ | [sdk-quickstart §10](sdk-quickstart.md) |
| p23 | Python 读侧错误带文件/行号/修复方式；新增 Go/Python wire 对齐契约测试 | 本页 · [contract-matrix](contract-matrix.md) · [sdk-quickstart §7.1](sdk-quickstart.md) |

p23 的两个权威测试：

- [`wire_alignment_test.go`](../wire_alignment_test.go)：Go/Python 各写真实分段，
  逐行比较顶层 key 顺序，并用 Go `DecodeLine` 读回；
- [`sdk/python/tests/test_wire_alignment.py`](../sdk/python/tests/test_wire_alignment.py)：
  Python 侧字段顺序/类型、`trunc_kv` 位置、忽略未知加法字段，以及读取 Go 行。

## 8. 可执行验证

```bash
# Go 侧跨语言字段对齐
go test . -run 'TestPythonSDKNDJSONFieldAlignment' -v

# Python 侧 wire 契约与读侧错误文案
PYTHONPATH=sdk/python python3 -m unittest \
  sdk.python.tests.test_wire_alignment sdk.python.tests.test_error_messages

# 全量门槛
go build ./... && go vet ./... && go test ./...

# 三端 quickstart 事件集合一致
./scripts/verify-quickstart.sh
```

## 9. 相关文档

- [SDK quickstart](sdk-quickstart.md)：5 步接入、五项目事件、Python 常见错误。
- [跨端契约矩阵](contract-matrix.md)：字段算子、级别、时间窗与错误语义的覆盖项。
- [Python SDK README](../sdk/python/README.md)：`Tracer`/`Reader` API 与环境变量。
- [query CLI 实战指南](query-cli-guide.md)：同一批分段的过滤、聚合与输出格式。
- [SQLite 历史桥](p5-bridge.md)：需要跨天/跨机器保留时的历史查询路径。
- [性能基准](benchmarks.md)：p21 重构前后复测与固定负载集基线。

## 10. 写入端运行时字段预算截断（T-59 追加）

> 2026-12-20 追加；§1–§9 的字段顺序与既有语义不变，§1 的 `trunc_kv` 说明
> 与 §3 的加法规则由本节补全事件名与双标记细节。Go ring 与 Python 写入端
> 共用同一运行时预算，超限事件仍写成合法、紧凑的单行 NDJSON（`v:1`）。

- 事件名（`event`）：按 UTF-8 原始字节最多 48；超限时截断并追加可选加法字段
  `trunc_name:true`。Go 按原始字节切片，ASCII 输入与 Python 逐字节一致；Python
  若第 48 字节落在多字节字符中间，会回退到不超过 48 字节的最长合法 UTF-8
  前缀，不产生半截 rune。
- kv（`kv`）：按字段插入顺序把紧凑 JSON 的 `"key":value`（含相邻字段间逗号）
  累计到最多 256 个 UTF-8 字节。第一个放不下的字段整对回滚并丢弃，其后字段
  全部丢弃；保留字段仍是合法 `kv` 对象（可能为 `{}`），并追加 `trunc_kv:true`。
  不会输出半截 key/value，也不会切断多字节字符。
- 标记位置与顺序：普通事件没有这两个键；`trunc_kv` 与 `trunc_name` 都排在
  `kv` 之后，同时触发时固定为
  `...,"kv":{...},"trunc_kv":true,"trunc_name":true}`。
- 计数：读取端把任一或 legacy `trunc` 标记折叠为 `Event.truncated` /
  `Event.Truncated=true`。Go `Stats.Truncated` 与 Python `Stats.truncated`
  与核心设计一致，只统计发生 kv 截断的事件（`trunc_kv`）；仅事件名截断可见于
  事件标记但不递增该计数。CLI `stats` 则按读取后的 `truncated` 事件计数。
- 兼容：正常大小事件的字节与既有输出完全相同；`trunc_kv`/`trunc_name`/
  legacy `trunc` 均可读，未知加法字段继续忽略。
- 测试：Python [`test_truncation.py`](../sdk/python/tests/test_truncation.py)
  覆盖 48/256 边界、UTF-8 前缀、顺序丢弃、双标记与落盘往返；跨语言
  [`TestPythonSDKTruncationParity`](../python_truncation_test.go) 对照 Go/Python
  线行与计数；[`test_wire_alignment.py`](../sdk/python/tests/test_wire_alignment.py)
  固定读取兼容。
