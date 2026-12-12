# T-12 · 跨语言 SDK 设计与 Python 读写 SDK MVP

> 分支：`t12-sdk`（基于 T-11）
> 范围：固定跨语言 SDK 的分层与兼容策略；在已有 Python 写入端上补齐
> **读**侧（查询/过滤/聚合）和可运行示例。NDJSON schema 不变（`v:1`），
> Go/Python 继续共用同一分段目录和 CLI。

## 1. 目标与非目标

T-03/T-06 已经交付 Go/Python 写入 SDK，T-11 固化了 Go/Python/CLI 的线格式
契约。Python 侧能写但读只能靠 `load_events()` 全量返回 dict，无法按
event/kv/level/trace/时间过滤，也没有与 `tracekit query` 对齐的聚合。

T-12 的目标是让 Python 服务在不依赖 Go 二进制、不启动子进程的前提下完成：

1. 写入：沿用现有 `Tracer`（后台 writer + 有界 ring + 轮转分段）；
2. 读取：按 Go `QueryFilter` 语义选择事件，支持重复 `kv` 过滤；
3. 聚合：`count`/`sum`/`avg`/`p95`、`group_by` 分组与 CSV 导出，与 CLI `--agg` 对齐；
4. 示例：真实目录查询 + 写后读闭环。

非目标：

- 不复制 Go 热路径 ring/编码实现；Python 仍是便利优先。
- 不做远程 exporter、OpenTelemetry 兼容层或实时 `tail -f`（需要跟随偏移/
  轮转的复杂度，继续用 CLI）。
- 不为 Python 引入第三方依赖；仍要求 Python 3.8+ 与标准库。

## 2. 设计：线格式是唯一契约

```text
             NDJSON v:1（唯一跨语言契约）
        ┌──────────────────────────────┐
        │ {"v":1,"ts":...,"kv":{...}}  │
        └──────────────┬───────────────┘
                       │
      ┌────────────────┴────────────────┐
      │                                 │
  Go writer                        Python writer
  tracekitx / ring                 Tracer / _tracer.py
      │                                 │
  Go reader                        Python reader
  tracekit.Query                   Reader / _read.py
      │                                 │
      └────────── tracekit CLI ─────────┘
```

约束：

- 顶层字段、类型、id 表示（`0` 或 `0x` 十六进制）、`dur` 纳秒整数不变；
  新增 kv 字段属于加法，读取方忽略未知字段。
- 两套读侧都按**文件名顺序**流式读取，只消费完整行；文件末尾未换行的半行
  留到下次读取（适合仍在写入的段）。
- 过滤条件全部 AND；`--kv` 可重复；`exists`/`!exists`、字符串、子串、
  数值/时长比较语义与 Go `matchKV` 一致。
- 显式 `files` 中的缺失路径报错；目录不存在时按“暂无分段”返回空结果，
  与 Go `collectFiles` 一致。
- Python 读取端按需解析，不加载整目录到内存；`limit` 跨文件累计并可提前
  停止迭代。

### 2.1 版本与兼容

读 SDK 是 Python 包内的加法 API，不改 Go 模块版本或事件 schema：

| 变更 | 策略 |
| --- | --- |
| 新增 `Reader`/`QueryFilter`/`KVFilter`/`Event`/`aggregate` | 加法，旧 `load_events()` 保留 |
| 过滤语义 | 以 Go `query.go`/`scan.go` 为准；跨语言测试守卫 |
| 文件布局 | 继续使用 `tracekit-<start_ns>-<seq>.ndjson` |
| 未来破坏性变更 | 提升 Python 包 minor，并保留旧入口至少一个周期 |

## 3. Python 读 API

```python
from tracekit_embed import Reader, Level, agg_results_to_csv

reader = Reader("./out")

# 精确名/glob、多个 kv 条件（AND）、最小级别
for ev in reader.scan(event="queue.*", kv=["queue=inbound", "len>=64"],
                      min_level="warn"):
    print(ev.ts_ns, ev.name, ev.kv)

# 按 trace/span 关联；limit 跨文件累计
events = reader.query(trace="0x9f2c01ac", limit=100)

# reader.events(...) 是 query 的别名；直接迭代 Reader 等价于 scan
for ev in reader.events(event="cert.*"):
    print(ev.name)
for ev in reader:
    print(ev.ts_ns, ev.name)

# 时间窗：RFC3339、datetime、Unix 秒/纳秒、相对时长
recent = reader.query(since="10m")

# 聚合一个数值字段（字符串形式的 Go 时长也可比较）
avg = reader.aggregate(mode="avg", field="dur", event="http.*")
print(avg.to_dict())

# 计数，以及按维度分组（level/event/trace/span/parent/kv:KEY）
print(reader.aggregate(mode="count", event="http.*").to_dict())
for row in reader.aggregate_groups(mode="sum", field="dur",
                                   group_by="kv:status", top=5):
    print(row.group, row.value)

# 导出与 CLI --format csv 相同的聚合 CSV
print(agg_results_to_csv(reader.aggregate_groups(mode="count", group_by="level")))
```

### 3.1 类型

| 名称 | 说明 |
| --- | --- |
| `Event` | 解码后的事件：`version/ts/ts_ns/level/trace_id/span_id/parent_id/name/kv/truncated`；`trace/span/parent` 为线上字符串 |
| `QueryFilter` | `dir/files/trace/span/parent/event/kv/since/until/min_level/levels/limit/skip_bad` |
| `KVFilter` | `key/value/op`；`KVFilter.parse("len>=64")` |
| `Reader` | 绑定目录的 `scan/query/events/count/aggregate/aggregate_groups/files`；`reader(...)` 与 `reader.events(...)` 是 `query` 别名，`for ev in reader` 等价于 `scan`；也可用顶层 `scan/query/aggregate/aggregate_groups` |
| `AggResult` | `agg/field/group_by/group/events/samples/skipped/value`，未分组时 JSON 省略 group 字段，与 CLI 一致 |
| `agg_results_to_csv()` | 把聚合行渲染为 CLI `--format csv` 同款 CSV；`AggResult.to_csv_row()` 可取单行 |

### 3.2 kv 语法

与 `tracekit query --kv` 相同：

```text
key          存在
!key         不存在
key=v        精确匹配
key!=v       不等（缺失也算不等）
key~substr   子串
key!~substr  子串不存在（缺失也算不存在）
key>=n 等    数值/时长比较；非数值字段不匹配
```

`dur` 在线上是纳秒整数，比较值可写 `1ms`、`1.5s`、`1h30m`，解析后按纳秒
比较，例如 `kv="dur>=1ms"`。

### 3.3 错误

- 所有 SDK 主动错误都继承 `TracekitError`。`ErrInvalidConfig` / `QueryError`
  同时是 `ValueError`（兼容旧代码），`ErrClosed` 同时是 `RuntimeError`；
  调用方既可精确捕获，也可用 `except TracekitError` 兜底。
- `QueryError`：非法 JSON、坏过滤、`since > until`、超长行等；消息带
  `<path>:<line>`，便于定位半写入/坏段。`dir` 指向单个 `.ndjson` 时直接报
  `dir ... is a file; pass files=[...]`，不再静默返回空结果。
- `skip_bad=True` 跳过坏行/超长行，继续扫描；默认立即失败，与 CLI 相同。
- 显式文件不存在抛 `FileNotFoundError`；空目录返回空结果。
- `Config.min_level`（以及 `emit`/`emit_span` 的 level）拼错时直接报错，消息带
  合法取值 `trace|debug|info|warn|error|fatal`；`emit` 不再静默降级为 `info`。
- 后台写盘失败不中断调用方，但会记录到 `tracer.last_error` /
  `stats().last_error`，并与 `stats().write_errors` 一起增长。

## 4. 示例

| 示例 | 说明 |
| --- | --- |
| [`sdk/python/examples/read_events.py`](../sdk/python/examples/read_events.py) | 查询任意 SDK 写出的目录；支持 event/kv/level/trace/time/limit/agg、`--group-by`/`--top` 与 CSV，输出 jsonl/logfmt |
| [`sdk/python/examples/query_demo.py`](../sdk/python/examples/query_demo.py) | 写事件后用 `Reader` 做过滤、级别、聚合与 trace 关联 |
| [`sdk/python/examples/query_recipes.py`](../sdk/python/examples/query_recipes.py) | 查询配方：event glob、kv 数值、级别、limit、trace 关联与流式 `scan` |
| [`sdk/python/examples/aggregate_report.py`](../sdk/python/examples/aggregate_report.py) | 分组聚合报表：`count`/`sum`/`p95`、`top`、`skipped` 计数与 CSV |
| [`sdk/python/examples/trace_timeline.py`](../sdk/python/examples/trace_timeline.py) | 由 `span`/`parent` 还原单条 trace 的层级时间线 |

```bash
PYTHONPATH=sdk/python python3 sdk/python/examples/query_demo.py
PYTHONPATH=sdk/python python3 sdk/python/examples/read_events.py \
  --dir ./out --event 'queue.*' --kv 'len>=64' --format logfmt
PYTHONPATH=sdk/python python3 sdk/python/examples/read_events.py \
  --dir ./out --event 'http.*' --agg p95 --agg-field dur
PYTHONPATH=sdk/python python3 sdk/python/examples/read_events.py \
  --dir ./out --agg count --group-by level --top 3 --format csv

PYTHONPATH=sdk/python python3 sdk/python/examples/query_recipes.py
PYTHONPATH=sdk/python python3 sdk/python/examples/aggregate_report.py
PYTHONPATH=sdk/python python3 sdk/python/examples/trace_timeline.py
```

后三个示例自带确定性数据，可直接运行；`test_examples.py` 会逐个执行并比对
stdout，文档中的输出因此不会漂移。

`read_events.py` 的默认输出是 NDJSON，可继续管道给 `jq` 或再次进入
`tracekit query`；聚合结果也支持 `--format csv`。

## 5. 测试

### 5.1 Python 单元测试

`sdk/python/tests/test_reader.py`：

- 解码、`to_dict/to_json`、id/RFC3339/时长解析；
- event glob（含 `*`/`?` 不跨 `/` 的 Go `path.Match` 语义）；
- kv 全语法与缺失键语义、AND 组合；
- level/trace/span/parent/时间窗/limit/去重/空目录/缺失文件；
- 坏行、无换行半行与 `skip_bad`；
- 写后读回、关闭后读取、`count/sum/avg/p95` 与 skipped 计数、分组与 CSV。

### 5.2 跨语言契约

| 测试 | 方向 | 断言 |
| --- | --- | --- |
| `TestPythonSDKInterop`（已有） | Python 写 → Go `Query` | schema、span 关联、`dur>=1ms` |
| `TestPythonReadSDKInterop`（新增） | Go 写 → Python `read_events.py` | event/kv/trace 过滤、`avg dur` 结果 |
| `test_python_reader_matches_cli_query` | Python 写 → CLI vs Python Reader | 9 组过滤结果逐条一致 |
| `test_python_reader_matches_cli_aggregate` | 同上 | `sum/avg/p95` JSON 完全一致 |
| `test_count_groups_and_csv_parity` | 同上 | `count`、分组排序/`top`、时间窗与 CSV 完全一致 |
| `test_skip_bad_parity` | 同上 | 坏行默认失败、`--skip-bad` 结果一致 |

## 6. 验证

```bash
go build ./...
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...

go build -o /tmp/tracekit ./cmd/tracekit
PYTHONPATH=sdk/python TRACEKIT_BIN=/tmp/tracekit \
  python3 -m unittest discover -s sdk/python/tests -t sdk/python -v
```

## 7. 后续

- 若 Python 需要实时消费，增加 `tail`/轮转跟随接口，复用 CLI 的偏移策略。
- 统计摘要（`stats --by level|event|span`）可按需加入读 SDK；当前用
  `count`/`aggregate` 覆盖 MVP。
- 其他语言（Node/Rust）按同一分层实现：writer 产生 v:1，reader 复刻
  `QueryFilter` 语义，并用跨语言契约测试固定。
