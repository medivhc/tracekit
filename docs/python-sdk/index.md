# Python SDK 文档站

> `tracekit_embed` · Python 3.8+ · 仅标准库 · 当前版本 **v0.5.0**
> 本页是 mkdocs 文档站的 Python SDK 入口：先跑通写入与读取，再按需跳到
> 生命周期、契约、API 与基准页。

Python SDK 与 Go 服务共用同一份 NDJSON 分段：`Tracer` 负责写入，`Reader`
负责读取与聚合，不需要 Go 二进制或子进程。线格式固定为 `v:1`，Go/Python
可以互相读取对方写出的目录。

## 1. 安装

```bash
# 从仓库直接使用
export PYTHONPATH=/path/to/tracekit/sdk/python

# 或固定发布 tag 安装
python3 -m pip install \
  "git+https://github.com/medivhc/tracekit@v0.5.0#subdirectory=sdk/python"
```

```python
import tracekit_embed
print(tracekit_embed.VERSION)  # 0.5.0
```

要求 Python 3.8+，无第三方依赖。完整安装方式与可编辑安装见
[Python SDK 使用指南](../sdk/python.md#1-安装)。

## 2. 写入：30 秒跑通

```python
from tracekit_embed import Config, Int, Level, Tracer

tracer = Tracer(Config(
    dir="./out",
    service="myapp",
    capacity=65536,
    min_level=Level.INFO,
))
try:
    with tracer.span("request") as span:
        tracer.emit_span(span, Level.INFO, "request.start", Int("status", 200))
        tracer.emit_span(span, Level.WARN, "queue.enqueue", Int("len", 42))
finally:
    tracer.close()
```

- `dir=""` 表示仅内存；落盘必须设置目录。
- `emit` 可从多线程调用；`Tracer` 在进程/服务入口创建一次。
- 退出前必须 `close()`，否则 ring 中未刷盘的事件会丢失。
- 事件命名用 `<category>.<action>`，id/路径/错误文本放 kv。

更多写法（contextvars、异常 helper、span 父子关系）见
[Python SDK 使用指南](../sdk/python.md) 与
[可运行示例](../sdk/examples/README.md)。

## 3. 读取：scan / query / aggregate

```python
from tracekit_embed import Reader

reader = Reader("./out")

# 流式扫描（不保留整个结果集）
for event in reader.scan(event="queue.*", min_level="warn"):
    print(event.event, event.kv)

# 过滤查询
warn = reader.query(event="http.*", kv="status>=500", limit=100)

# 单值聚合与分组聚合
p95 = reader.aggregate(mode="p95", field="dur", event="http.*")
by_event = reader.aggregate_groups(mode="count", group_by="event", top=10)

print(p95.value, p95.samples, p95.skipped)
for row in by_event:
    print(row.group, row.value)

# 同一次扫描的计数：files/index_skipped/lines/bad_lines/skipped/matched
events, stats = reader.query_with_stats(event="queue.*")
print(len(events), stats.to_dict())
```

需要流式处理并把计数留给进度/健康检查时用 `scan_with_stats`：返回
`(Iterator[Event], ScanStats)`，统计随迭代推进更新，提前停止时只含已消费前缀。
模块级 `query_with_stats`/`scan_with_stats` 与 `Tracer` 同名快捷方式参数同
`query`/`scan`，字段与 Go `tracekitx.ScanStats` 保持同名同义（snake_case）。

过滤语法与 Go `tracekit.QueryFilter` 一致：时间窗 `since`/`until`（RFC3339、
Unix 时间或 `10m` 这类相对时间）、`min_level`/`levels`、`event` 通配、`kv`
操作符、`trace`/`span`/`parent` 和 `limit`。逐项语义见
[Python 读侧契约](../sdk-py-contract.md)。

目录拼错默认返回空结果；需要快速失败时用
`Reader("./out", require_dir=True)` 或 `QueryFilter(require_dir=True)`，
空目录仍返回空结果。

## 4. 配置

| 字段 | 含义 | 默认 |
| --- | --- | --- |
| `dir` | NDJSON 目录；`""`/`"-"` 仅内存 | `""` |
| `service` | 根 span 名称 | `service` |
| `capacity` | ring 容量（事件数） | `65536` |
| `segment_bytes` | 单段滚动阈值 | `8 MiB` |
| `flush_interval` | 后台刷盘间隔（秒，或 `100ms`） | `0.1` |
| `min_level` | 低于该级别的事件被过滤 | `Level.TRACE` |
| `disabled` | 全部方法安全 no-op | `False` |

环境变量映射与 `Config.from_env("MYAPP")` 见
[Python SDK 使用指南](../sdk/python.md#22-环境变量)。

## 5. 生命周期与错误

- `close()` 幂等；关闭后 `emit` 抛 `ErrClosed`。
- `stats()` 返回 `emitted/written/dropped/rejected/ring_len/...`；满 ring 时
  `dropped` 精确计数。
- 非法配置抛 `ErrInvalidConfig`，过滤/参数错误抛 `QueryError`，SQLite 历史桥
  的打开/同步/查询错误抛 `BridgeError`。
- 读侧默认在坏行上抛 `QueryError`；设 `skip_bad=True` 可跳过并继续。

详见 [生命周期与关闭语义](../t06-python-sdk.md) 与
[异常层次](../sdk-py-contract.md#7-异常契约)。

## 6. 性能与基准

Python 写路径约 122k–126k events/s（内存）、121k–124k（落盘），单事件
8.0–8.2 µs；读路径 182k–191k events/s。写侧比 Go 0-alloc `Emit` 慢约 70×
（纯 Python 序列化），读侧只慢 1.1–1.3×。完整数据、机器与复现命令见
[性能基准 §13](../benchmarks.md)。

热数据面优先 Go SDK；Python 适合控制面、批处理、脚本与跨语言读取。
基准脚本 `bench_smoke.py`/`bench_read.py`/`bench_index.py`/`bench_emit.py`
都支持 `--quick --json`（stdout 单一 JSON、进度走 stderr），键名与计数不变量
由 `test_bench_json_contract.py` 固定，说明见
[bench/README.md](../../bench/README.md)。

## 7. 继续阅读

- [Python SDK 使用指南](../sdk/python.md)：安装、contextvars、HTTP/DB 埋点、FAQ。
- [生命周期与关闭语义](../t06-python-sdk.md)：与 Go 对齐的关闭/拒绝/统计语义。
- [读侧契约](../sdk-py-contract.md)：stats、tail 顺序、聚合排序、CSV 与异常。
- [索引缓存与流式导出](cache-export.md)：`Reader.build_index`/`load_index`、
  `SegmentIndex.save`、`Reader.export/export_file`、gzip/取消/原子写。
- [SQLite 历史桥](bridge.md)：`tracekit_embed.bridge.Store` 增量 sync、与 Go
  共享 schema v1 的历史查询/统计及双向互操作，仅用标准库 `sqlite3`。
- [跨语言 SDK 设计](../t12-sdk.md)：为什么以 NDJSON 为唯一契约。
- [Python API 参考](../api-reference/python.md)：公开符号、签名与默认值。
- [SDK 接入 5 步](../sdk-quickstart.md)：Go/Python 共同的最小接入路径。
- [仓库内 Python SDK README](../../sdk/python/README.md)：包级说明与版本矩阵。
