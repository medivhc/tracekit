# tracekit 性能基准

> 测量日期：2026-12-12　分支：`t05-sdk-bench`（基于 `origin/main` = `4112a26`）
> 版本：v0.2.0　目的：给出可复现的 ring 写入、并发、查询 QPS 与 SDK 基线；
> 不是 CI 门槛。

## 环境

| 项 | 值 |
| --- | --- |
| CPU | 12th Gen Intel(R) Core(TM) i7-12700（20 线程） |
| 内存 | 32 GB |
| OS | Linux amd64（kernel 5.15） |
| Go | 1.23.1 |
| Python | 3.8.10（T-03 数据；T-05 未改 Python 路径） |
| 磁盘 | 本机 NVMe SSD，非网络盘 |

所有命令均在仓库根目录执行。`-count=5`/`-count=10` 取多次结果，表中给范围；
`-benchtime=1s`（查询与 ring）或默认值（如未注明）。QPS 是整次 `Query` 调用
的吞吐，不是网络服务吞吐；查询期间页缓存已预热。

## 1. ring 写入（Go，零分配）

```bash
go test -run '^$' -bench 'Benchmark(Emit|EmitSpan|EmitParallel|EmitAfterClose)$' \
  -benchmem -benchtime=1s -count=5 .
go test -run '^$' -bench 'BenchmarkSDK' -benchmem -benchtime=1s -count=5 ./sdk/go/tracekitx
```

| 基准 | 场景 | ns/op | B/op | allocs/op |
| --- | --- | --- | --- | --- |
| `BenchmarkEmit` | 直接 `Emit`，3 个 kv 字段 | **108.8–113.6** | 0 | **0** |
| `BenchmarkEmitSpan` | `EmitSpan`，3 个 kv 字段 | **111.4–127.4** | 0 | **0** |
| `BenchmarkEmitParallel` | 20 线程同时写同一 ring | **72.8–76.3** | 0 | **0** |
| `BenchmarkEmitAfterClose` | `Close` 后 `Emit`（拒绝路径） | **12.4–13.1** | 0 | **0** |
| `BenchmarkSDKEmit` | `tracekitx.EmitRoot` 包装层 | **110.5–122.5** | 0 | **0** |
| `BenchmarkSDKEmitError` | `tracekitx.EmitError`（错误字段合并） | **147.4–159.0** | 0 | **0** |

结论：

- 满足硬指标 `< 200ns`、`0 allocs/op`；ring 在长时间基准中自然环绕，覆盖
  稳态丢包与槽复用路径。
- 单线程约 **8.8–9.2M events/s**；20 线程并行按墙钟约 **13.1–13.7M
  events/s**。并行 `ns/op` 是墙钟/事件，扩展比受 `writePos` 原子竞争限制。
- 关闭后 emit 只做原子检查 + `Rejected` 计数（约 12–13ns），不 panic、不触碰
  ring；这是 v0.2 关闭契约的固定回归项。
- `tracekitx` 是薄封装，比底层多约 0–10ns；`EmitError` 用栈上字段数组合并
  错误字段，错误路径同样 0 分配。
- 本分支只稳定 SDK API/示例，未改 ring 写入路径；与 T-04 差异在机器噪声范围内。

## 2. 查询 QPS（Go）

数据：单段 20,000 条事件，约 3.8 MiB，字段含 `queue/len/sampled`，其中 10% 为
`warn`。`Scan` 流式回调；`Query` 聚合为切片；`ScanFiltered` 加
`--level warn --event 'bench.*'` 等价过滤；`QueryLimit100` 只取前 100 条。

```bash
go test -run '^$' -bench 'Benchmark(Scan|ScanFiltered|Query|QueryLimit100)$' \
  -benchmem -benchtime=1s -count=10 .
```

| 基准 | 每次耗时 | 处理吞吐 | 查询 QPS | B/op | allocs/op |
| --- | --- | --- | --- | --- | --- |
| `BenchmarkScan` | 84.6–118.9 ms | 168k–236k events/s | — | 40.9 MB | 640,010 |
| `BenchmarkScanFiltered` | 70.2–112.4 ms | 178k–285k events/s | — | 40.9 MB | 640,010 |
| `BenchmarkQuery` | 81.9–97.9 ms | 204k–244k events/s | **10.2–12.2** | 50.9 MB | 640,032 |
| `BenchmarkQueryLimit100` | **0.46–0.81 ms** | — | **1,233–2,174** | 302.9 KB | 3,214 |

结论：

- 全量 `Query` 每次扫描 20k 条，**约 10–12 QPS**（等价 204k–244k events/s）；
  单条约 **4.1–4.9µs**，主要成本是 `encoding/json` 解码与 `Event.KV` map
  分配（约 32 allocs/事件）。
- `Scan` 比 `Query` 少约 10 MB/op（不保留全部事件），大文件/实时消费优先用
  `Scan`（`stats`/`tail` 已使用）。
- `Limit=100` 提前停止，**约 1.2k–2.2k QPS**，内存降到约 303 KB/op；适合
  “只看最近/前 N 条”的排障路径。它仍按顺序解码到第 100 个匹配，片段越大、
  `--level` 过滤越稀，QPS 越低。
- 过滤在解码后应用，因此 `ScanFiltered` 与 `Scan` 成本接近；下一步若要提高
  全量 QPS，可在解码前做行级预筛选（当前未实现）。
- 查询是离线/诊断路径，不是热路径；QPS 数字对页缓存、CPU 频率和 GC 很敏感。

## 3. Python embed SDK

> T-03 基线，T-05 未修改 Python SDK。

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
- 有界 ring + 后台 writer 保证 emit 不等待磁盘；ring 满丢最旧并计入
  `stats().dropped`。
- 写出的 NDJSON 与 Go 完全兼容，已由 `TestPythonSDKInterop` 跨语言验证。

## 4. SDK API 稳定性基线

v0.2.0 固定了 Go SDK 的公开面与行为，详见
[`sdk-api-v0.2.md`](sdk-api-v0.2.md)。与性能相关的保证：

- `EmitRoot` / `Emit` / `EmitSpan` / `EmitContext` 保持 0 alloc；`EmitError`
  在调用方字段 < 8 时 0 alloc。
- `Start(nil, ...)` 返回非 nil context，不引入额外热路径分配。
- `Close` 后拒绝路径约 12–13ns，且不阻塞并发 writer。
- API 签名由 `sdk/go/tracekitx/stability_test.go` 编译期断言。

## 5. 复现与注意事项

- 结果对 CPU 频率、后台负载、文件系统敏感；建议在同机、空载下对比。
- Go 基准的 `allocs/op` 是硬指标；吞吐/QPS 数字仅作趋势参考。
- 查询基准数据由测试临时生成，不依赖仓库 fixture（约 3.8 MiB/次）。
- `BenchmarkEmitParallel` 使用 `b.RunParallel`，`ns/op` 为墙钟/事件；比较扩展比
  时同时看单线程 `BenchmarkEmit`。
- `BenchmarkQueryLimit100` 不设置 `SetBytes`，因此不报告 MB/s（它没有读完整段）。
- 如需更稳定的统计，可使用：

```bash
go test -run '^$' -bench . -benchmem -count=10 . > old.txt
# 修改后
go test -run '^$' -bench . -benchmem -count=10 . > new.txt
benchstat old.txt new.txt
```

## 6. 历史对比

| 版本 | Emit | EmitSpan | 全量 Query | 说明 |
| --- | --- | --- | --- | --- |
| T-01（Go 1.23.1，DESIGN.md §8） | 110–115 ns/op | 115–120 ns/op | — | 初始实现 |
| T-03（Go 1.22.5，另一 worker 环境） | 104–112 ns/op | 106–115 ns/op | — | SDK 包装，未改 emit |
| T-04（Go 1.23.1，本机） | 111–114 ns/op | 114–116 ns/op | 94–95 ms | 增加关闭水位/in-flight 计数 |
| T-05（Go 1.23.1，本机） | **108.8–113.6 ns/op** | **111.4–127.4 ns/op** | **81.9–97.9 ms** | SDK API 稳定化；查询增加 QPS 报告 |

T-05 未修改 ring 写入和查询实现；差异主要来自机器噪声。热路径仍为
`<200ns`、0 alloc，全量查询约 10–12 QPS。
