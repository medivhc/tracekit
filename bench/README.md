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

## 刷新基线

只有在**有意的性能改动**并完成复测后才更新：

1. 跑 `docs/benchmarks.md` 里的复现命令，确认新数字稳定；
2. 更新 `docs/benchmarks.md` 对应小节（写明机器、日期、口径）；
3. 同步修改本文件的 `baseline.json` 与 `version`；
4. 在 PR 说明里贴出改动前后数字与原因。

单个 CI 运行抖动较大时，可临时用
`TRACEKIT_BENCH_GATE_THRESHOLD=0.15` 复核；默认合并门禁仍是 10%。
