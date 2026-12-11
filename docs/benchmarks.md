# tracekit 性能基准

> 测量日期：2026-12-12　分支：`t04-sdk-robust`（含 T-01 + P1 + P2 + T-03）
> 目的：给出可复现的热路径、并发写入、查询路径与多语言 SDK 基线；不是 CI 门槛。

## 环境

| 项 | 值 |
| --- | --- |
| CPU | 12th Gen Intel(R) Core(TM) i7-12700（20 线程） |
| 内存 | 32 GB |
| OS | Linux amd64（kernel 5.15） |
| Go | 1.23.1 |
| Python | 3.8.10（T-03 数据，T-04 未改 Python 路径） |
| 磁盘 | 本机 NVMe SSD，非网络盘 |

所有命令均在仓库根目录执行。`-count=3` 取三次，表中给范围；`-benchtime`
统一 500ms（热路径/查询）或默认 1s（如未注明）。

## 1. 热路径（Go，零分配）

```bash
go test -run '^$' -bench 'Benchmark(Emit|EmitSpan|EmitParallel|EmitAfterClose)$' \
  -benchmem -benchtime=500ms -count=3 .
go test -run '^$' -bench 'BenchmarkSDK' -benchmem -benchtime=500ms -count=3 ./sdk/go/tracekitx
```

| 基准 | 场景 | ns/op | B/op | allocs/op |
| --- | --- | --- | --- | --- |
| `BenchmarkEmit` | 直接 `Emit`，3 个 kv 字段 | **111–114** | 0 | **0** |
| `BenchmarkEmitSpan` | `EmitSpan`，3 个 kv 字段 | **114–116** | 0 | **0** |
| `BenchmarkEmitParallel` | 20 线程同时写同一 ring | **76.6–77.3** | 0 | **0** |
| `BenchmarkEmitAfterClose` | `Close` 后 `Emit`（拒绝路径） | **13.1–13.2** | 0 | **0** |
| `BenchmarkSDKEmit` | `tracekitx.EmitRoot` 包装层 | **120–127** | 0 | **0** |
| `BenchmarkSDKEmitError` | `tracekitx.EmitError`（错误字段合并） | **166–168** | 0 | **0** |

结论：

- 满足硬指标 `< 200ns`、`0 allocs/op`；基准中 ring 自然环绕，覆盖稳态丢包路径。
- T-04 为 `Close` 竞态增加了 in-flight 计数与关闭水位检查，单写路径增加约
  2–4ns，仍在硬指标内。
- 并行基准的 `ns/op` 是墙钟/事件：20 线程合计约 **13M events/s**，扩展比受
  `writePos` 原子竞争限制；单线程约 **8.8–9.0M events/s**。
- 关闭后 emit 只做两次原子操作 + 计数（约 13ns），不会 panic 或触碰 ring。
- `tracekitx` 薄封装比底层多 8–15ns；`EmitError` 用栈上字段数组合并错误字段，
  错误路径同样 0 分配。
- ring 容量默认 65536；写满后丢最旧并在 `Stats.Dropped` 计数，emit 不阻塞。

## 2. 查询/回放（Go）

数据：单段 20,000 条事件，约 3.8 MiB，字段含 `queue/len/sampled`，其中 10% 为
`warn`。`Scan` 流式回调；`Query` 聚合为切片；`ScanFiltered` 加
`--level warn --event 'bench.*'` 等价过滤。

```bash
go test -run '^$' -bench 'Benchmark(Scan|ScanFiltered|Query)$' \
  -benchmem -benchtime=500ms -count=3 .
```

| 基准 | 20k 事件耗时 | 吞吐 | B/op | allocs/op |
| --- | --- | --- | --- | --- |
| `BenchmarkScan` | 83–99 ms | 38–46 MB/s | 40.9 MB | 640,010 |
| `BenchmarkScanFiltered` | 87–93 ms | 41–44 MB/s | 40.9 MB | 640,010 |
| `BenchmarkQuery` | 94–95 ms | 40 MB/s | 50.9 MB | 640,032 |

结论：

- 单条约 **4.2–4.9µs**，主要成本是 `encoding/json` 解码与 `Event.KV` map 分配
  （约 32 allocs/事件）。查询是离线/诊断路径，不是热路径。
- 流式 `Scan` 比 `Query` 少约 10 MB/op（不保留全部事件），大文件/实时消费优先用
  `Scan`（`stats`/`tail` 已使用）。
- 过滤条件在解码后应用，因此 `ScanFiltered` 与 `Scan` 成本接近；若要进一步提速，
  下一步可在解码前做行级预筛选。
- T-04 未修改查询实现，本表用于确认 SDK/生命周期改动没有引入回归。

## 3. Python embed SDK

> T-03 基线，T-04 未修改 Python SDK。

```bash
for i in 1 2 3; do
  PYTHONPATH=sdk/python python3 sdk/python/bench/bench_emit.py \
    --count 100000 --persist-count 50000
done
```

| 模式 | 吞吐 | 单事件 | 说明 |
| --- | --- | --- | --- |
| 仅内存 | **119k–126k events/s** | 7.9–8.4 µs | ring 65536，100k 次 emit 丢最旧 34,466 条 |
| NDJSON 落盘 | **117k–126k events/s** | 7.9–8.5 µs | 后台线程 + 64 MiB 段，50k 条 0 丢包 |

结论：

- Python 端是**便利优先**：每次 emit 做一次 `json.dumps`，比 Go 慢约 70 倍；
  适合控制面/批处理/脚本，不适合数据面热路径。
- 有界 ring + 后台 writer 保证 emit 不等待磁盘；ring 满丢最旧并计入 `stats().dropped`。
- 写出的 NDJSON 与 Go 完全兼容，已由 `TestPythonSDKInterop` 跨语言验证。

## 4. 复现与注意事项

- 结果对 CPU 频率、后台负载、文件系统敏感；建议在同机、空载下对比。
- Go 基准的 `allocs/op` 是硬指标；吞吐数字仅作趋势参考。
- 查询基准数据由测试临时生成，不依赖仓库 fixture（约 3.8 MiB/次）。
- `BenchmarkEmitParallel` 使用 `b.RunParallel`，`ns/op` 为墙钟/事件；比较扩展比
  时同时看单线程 `BenchmarkEmit`。
- 如需更稳定的统计，可使用：

```bash
go test -run '^$' -bench . -benchmem -count=10 . > old.txt
# 修改后
go test -run '^$' -bench . -benchmem -count=10 . > new.txt
benchstat old.txt new.txt
```

## 5. 历史对比

| 版本 | Emit | EmitSpan | 说明 |
| --- | --- | --- | --- |
| T-01（Go 1.23.1，DESIGN.md §8） | 110–115 ns/op | 115–120 ns/op | 初始实现 |
| T-03（Go 1.22.5，另一 worker 环境） | 104–112 ns/op | 106–115 ns/op | SDK 包装，未改 emit |
| T-04（Go 1.23.1，本机） | 111–114 ns/op | 114–116 ns/op | 增加关闭水位/in-flight 计数 |

T-04 的差异主要来自关闭竞态保护与机器噪声；热路径仍为 `<200ns`、0 alloc。
