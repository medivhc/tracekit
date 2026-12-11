# tracekit 性能基准

> 测量日期：2026-12-12　分支：`t03-sdk`（含 T-01 + P1 + P2）
> 目的：给出可复现的热路径、查询路径与多语言 SDK 基线；不是 CI 门槛。

## 环境

| 项 | 值 |
| --- | --- |
| CPU | 12th Gen Intel(R) Core(TM) i7-12700（20 线程） |
| OS | Linux amd64 |
| Go | 1.22.5 |
| Python | 3.8.10 |
| 磁盘 | 本机临时目录（tmpfs/本地 SSD），非网络盘 |

所有命令均在仓库根目录执行。`-count=3` 取三次，表中给范围；`-benchtime`
统一 500ms（热路径）或默认 1s（如未注明）。

## 1. 热路径（Go，零分配）

```bash
go test -run '^$' -bench 'Benchmark(Emit|EmitSpan)' -benchmem -benchtime=500ms -count=3 .
go test -run '^$' -bench 'BenchmarkSDKEmit' -benchmem -benchtime=500ms -count=3 ./sdk/go/tracekitx
```

| 基准 | 场景 | ns/op | B/op | allocs/op |
| --- | --- | --- | --- | --- |
| `BenchmarkEmit` | 直接 `Emit`，3 个 kv 字段 | **104–112** | 0 | **0** |
| `BenchmarkEmitSpan` | `EmitSpan`，3 个 kv 字段 | **106–115** | 0 | **0** |
| `BenchmarkSDKEmit` | `tracekitx.EmitRoot` 包装层 | **113–119** | 0 | **0** |

结论：

- 满足硬指标 `< 200ns`、`0 allocs/op`；基准中 ring 自然环绕，覆盖稳态丢包路径。
- `tracekitx` 薄封装只增加约 5–8ns，仍有 0 分配，适合直接作为项目接入层。
- ring 容量默认 65536；写满后丢最旧并在 `Stats.Dropped` 计数，emit 不阻塞。

## 2. 查询/回放（Go）

数据：单段 20,000 条事件，约 3.8 MiB，字段含 `queue/len/sampled`，其中 10% 为
`warn`。`Scan` 流式回调；`Query` 聚合为切片；`ScanFiltered` 加
`--level warn --event 'bench.*'` 等价过滤。

```bash
go test -run '^$' -bench 'Benchmark(Scan|ScanFiltered|Query)' -benchmem -benchtime=500ms -count=3 .
```

| 基准 | 20k 事件耗时 | 吞吐 | B/op | allocs/op |
| --- | --- | --- | --- | --- |
| `BenchmarkScan` | 84–93 ms | 40–45 MB/s | 40.9 MB | 640,010 |
| `BenchmarkScanFiltered` | 87–100 ms | 38–44 MB/s | 40.9 MB | 640,010 |
| `BenchmarkQuery` | 97–106 ms | 36–39 MB/s | 50.9 MB | 640,032 |

结论：

- 单条约 **4.2–5.3µs**，主要成本是 `encoding/json` 解码与 `Event.KV` map 分配
  （约 32 allocs/事件）。查询是离线/诊断路径，不是热路径。
- 流式 `Scan` 比 `Query` 少约 10 MB/op（不保留全部事件），大文件/实时消费优先用
  `Scan`（`stats`/`tail` 已使用）。
- 过滤条件在解码后应用，因此 `ScanFiltered` 与 `Scan` 成本接近；若要进一步提速，
  下一步可在解码前做行级预筛选。

## 3. Python embed SDK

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
- 查询基准数据由测试临时生成，不依赖仓库 fixture。
- 如需更稳定的统计，可使用：

```bash
go test -run '^$' -bench . -benchmem -count=10 . > old.txt
# 修改后
go test -run '^$' -bench . -benchmem -count=10 . > new.txt
benchstat old.txt new.txt
```

## 5. 历史对比

| 版本 | Emit | EmitSpan |
| --- | --- | --- |
| T-01（Go 1.23.1，DESIGN.md §8） | 110–115 ns/op | 115–120 ns/op |
| T-03（Go 1.22.5，本机） | 104–112 ns/op | 106–115 ns/op |

差异在测量噪声范围内；T-02/T-03 的 SDK 与查询改动没有触碰 emit 热路径。
