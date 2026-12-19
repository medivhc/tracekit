# 基准回归门禁

`baseline.json` 是 `scripts/bench-gate.sh` 与 `TestBenchRegressionGate` /
Python `test_bench_gate.py` 共用的基线。门禁在**当前指标比基线差超过
`threshold`（默认 10%）**时失败，用来阻断热路径或 SDK 的明显劣化。

| 字段 | 说明 |
| --- | --- |
| `go.emit_ns` | `BenchmarkEmit` 的 ns/op（越低越好） |
| `go.emit_span_ns` | `BenchmarkEmitSpan` 的 ns/op |
| `go.sdk_emit_ns` | `tracekitx.EmitRoot` 的 ns/op |
| `python.emit_memory_eps` | Python 内存 ring 写入 events/s（越高越好） |
| `python.emit_persist_eps` | Python NDJSON 落盘写入 events/s |
| `python.scan_eps` | Python `scan-all` events/s |
| `python.query_filtered_eps` | Python `query-filtered` events/s |
| `python.query_limit100_qps` | Python `limit=100` queries/s |
| `python.agg_p95_eps` | Python `agg-p95-dur` events/s |

## 运行

```bash
./scripts/bench-gate.sh
```

脚本会先跑 Go 门禁（`TRACEKIT_BENCH_GATE=1 go test -run '^TestBenchRegressionGate$'`），
再跑 Python 门禁（`TRACEKIT_BENCH_GATE=1` 下的 `test_bench_gate.py`）。普通
`go test ./...` / `python -m unittest` 会跳过性能采样，避免把共享机器的抖动
带进日常测试；但 `TestBenchBaselineContract` 始终运行，校验 schema、版本、
10% 阈值和全部指标键，防止门禁静默丢项。

Go 门禁对每个指标最多做 3 次尝试、每次 3 轮，取所有轮次的最优 ns/op；只有
重试后仍超过基线 +10% 才失败。这样偶发的调度/频率抖动不会阻断合并，稳定
劣化仍会失败。

## Python 基准脚本的 `--json` 契约

`sdk/python/bench/` 下的六个脚本（下表）都支持 `--json`（stdout 恰好一个
JSON 文档，人类可读进度写 stderr）与 `--quick`（CI 冒烟的小负载）。固定的
键名与计数不变量由
[`sdk/python/tests/test_bench_json_contract.py`](../sdk/python/tests/test_bench_json_contract.py)
锁定：

| 脚本 | 顶层键（除 `ok`/`quick`/`python`/`platform` 外） | 关键用例 |
| --- | --- | --- |
| `bench_smoke.py` | `emit`、`query`、`stats` | 内存/落盘 emit、四种 query、空/满 stats |
| `bench_read.py` | `events`、`runs`、`corpus`、`cases` | `scan-all`/`query-all`/`query-filtered`/`query-limit100`/`agg-p95-dur` |
| `bench_index.py` | `events`、`runs`、`segment_events`、`corpus`、`cases`、`index`、`ratios` | 窗口/全量 scan/export 开关、`build`/`load`、四个 off/on 比值 |
| `bench_emit.py` | `cases`（`memory`/`persist`） | emitted/written/dropped/write_errors 与单轮耗时 |
| `bench_sampling.py` | `count`、`runs`、`cases`、`ratios` | disabled/filtered/enabled 与三个比值 |
| `bench_bridge.py` | `events`、`runs`、`corpus`、`cases` | SQLite 桥冷 `ingest-sync`、`query-all`/`query-filtered`/`query-exact`/`query-levels`/`query-limit100` 及各自 `-stats` 变体（校验 `ScanStats` 候选行/命中）、`stats` |

`bench_read.py` 的 case 字段与 `bench_smoke.py` 的 `query.cases` 对齐为
`hits`/`median_ms`/`min_ms`/`max_ms`/`throughput`/`unit`；`bench_index.py` 的
case 额外给出 `matched/s` 语义的 `throughput`，索引构建/加载在 `index` 下以
`segments` + 中位/范围毫秒记录；`bench_emit.py` 的 case 字段与
`bench_smoke.py` 的 `emit.memory|persist` 完全一致；`bench_bridge.py` 复用
`hits`/`median_ms`/`min_ms`/`max_ms`/`throughput`/`unit`，覆盖 Go/Python
SQLite 历史桥的精确事件/级别索引下推对照。JSON 用
`allow_nan=False` 输出，任何脚本都不会在 stdout 写出 `NaN`/`Infinity`。

```bash
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_read.py --quick --json
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_index.py --quick --json
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_emit.py --quick --json
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_bridge.py --quick --json
PYTHONPATH=sdk/python python3 -m unittest \
  sdk/python/tests/test_bench_json_contract.py -v
```

`bench_index.py --quick` 使用 4,000 事件 / 500 事件一段 / 1 次运行，窗口固定为
最后 2,000 事件（默认 20,000 事件时仍是 `since` 偏移 18s）；因此快速模式也
能覆盖“窗口只跳过部分分段”的索引路径。`bench/cli` 默认运行 NDJSON/CLI `query` 套件（`-suite query`）；`-suite bridge`
在同一份确定性语料上先用 `bridge sync` 建库，再以子进程运行 `bridge query`
的各过滤/limit/`--raw` 场景、六种 `--format` 输出（`json-array`/`csv`/`text`/
`table`/`logfmt` 与默认 `jsonl`）及对应 `--stats` 变体；`-suite stats` 先构建
段级索引，再对照 `stats` 的 `all`/`event-glob`/`by-event-json`/`recent-window`
plain 与 `--index auto` 场景（`-suite all` 三者都跑）。`bridge` 与 `stats`
套件只用于趋势对照，不写入 `baseline.json`。

```bash
go run ./bench/cli -dir /tmp/tracekit-bench -count 5
go run ./bench/cli -dir /tmp/tracekit-bridge-bench -suite bridge -count 3 -keep
go run ./bench/cli -dir /tmp/tracekit-stats-bench -suite stats -count 3
```

`bench_bridge.py --quick` 使用 2,000
事件 / 1 轮（默认 20,000 事件 / 5 轮），覆盖冷 ingest、预热查询及
`query_with_stats` 对照（校验候选行与命中计数）。绝对耗时仍只是趋势数据，
不写入 `baseline.json`；CLI `bridge` 套件实测见
[`docs/benchmarks.md`](../docs/benchmarks.md) §33，Go/Python 固定负载与
`*_with_stats` 对照见 §34，T-52 的 `bridge query --format` 端到端对照见 §35，
T-53 的 `stats --index` 端到端对照见 §36，T-54 的 `Scan` 延迟解码 `kv` 基准
（及 T-53-next 记录恢复）见 §37，T-55 的 `tail` 原地重写回涨指纹复核与读取
基准见 §38，T-56 的 `Scan` 保守行级头部预筛选前后对照见 §39。

## 刷新基线

只有在**有意的性能改动**并完成复测后才更新：

1. 跑 `docs/benchmarks.md` 里的复现命令，确认新数字稳定；
2. 更新 `docs/benchmarks.md` 对应小节（写明机器、日期、口径）；
3. 同步修改本文件的 `baseline.json` 与 `version`；
4. 在 PR 说明里贴出改动前后数字与原因。

单个 CI 运行抖动较大时，可临时用
`TRACEKIT_BENCH_GATE_THRESHOLD=0.15` 复核；默认合并门禁仍是 10%。

## T-57 Python 读侧预筛选

T-57 的 Python 读侧保守行级头部预筛选前后对照见
[`docs/benchmarks.md`](../docs/benchmarks.md) §40；`bench_read.py --json` 结构与
`baseline.json` 不变。
## 索引补充（T-57）

T-56 的 `Scan` 保守行级头部预筛选端到端前后对照见
[`docs/benchmarks.md`](../docs/benchmarks.md) §39；T-57 追加的
`BenchmarkRejectHeaderLine` 隔离微基准（规范拒绝/命中与转义值、折叠键、复杂
glob 回退，均 0 B/op、0 allocs/op）见同文档 §41，不改变既有小节编号与
`baseline.json`。

## T-58 Python 读侧预筛选隔离基准

T-57 Python 读侧保守行级头部预筛选文档/契约矩阵复核与新增隔离微基准见
[`docs/benchmarks.md`](../docs/benchmarks.md) §42：`sdk/python/bench/bench_prefilter.py`
对 11 个规范拒绝/命中/保守回退场景直接测 `HeaderPrefilter.reject`，
`sdk/python/tests/test_bench_prefilter.py` 固定 `--quick --json` 输出结构与
预期判定；不改变 `bench_read.py --json`、`baseline.json` 或既有小节编号。
