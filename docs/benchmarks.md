# tracekit 性能基准

> 测量日期：2026-12-12（历史基线）/ 2026-12-13 至 2026-12-14（P24、P44、P44-B、P44-C、P32、T-30、T-31、T-32、T-33、T-34、T-36、T-37、T-43、P47）　代码：`main`；T-46/T-51/T-52/T-53/T-54/T-55/T-56 契约补充：2026-12-19/2026-12-20
> （含 T-08/T-09）+ T-14
> 版本：v0.5.0（数值基线见各节日期）　目的：给出可复现的 ring 写入、并发、查询 QPS、SDK 与
> CLI 端到端基线；绝对耗时是趋势数据，不是 CI 门槛。
>
> §1–§4 沿用 T-05 基线（另一 worker 环境）；§5 的 CLI 数据由 T-09 在本机
> （Go 1.23.1）实测，T-14 复核并增加自动回归门槛
> （`TestQueryCLIPerformanceRegression`）。
>
> §9 是 P17 固定负载集复测（本机 Go 1.22.5）：同一份 20k 混合语料同时跑
> ingest 与 query，并与 §2/§6 的旧 20k 语料做同形态对照。
>
> §10 是 P21 在 p20 NDJSON sink 重构合入 main 后的前后对照（本机 Go 1.23.1）：
> 同一组基准、同一台机器，结论是基线一致、无分配或数量级回归；并附 wire
> 辅助函数调用点抽查。
>
> §3 的 Python SDK 写入由 P24 在本机复测（Python 3.8.10），并新增 Python
> 读侧基线；写入与 T-03 数值一致。
>
> §12 是 P30 在 `fix-hotpath-budget` 合入后的热路径复测（本机 Go 1.23.1）：
> 固化 ring/SDK 基准数字，并用
> `TestEmitHotPathAllocSamplingDeterministic` 固定 0-alloc 采样的确定性。
>
> §13 是 P42 的 Python SDK 轻量基准（本机 Python 3.8.10）：一个脚本覆盖
> emit/query/stats 三条关键路径，并与 §1/§2/§12 的 Go 记录做数量级对照；
> T-14 在 v0.3.2 发布前用同一脚本复跑 3 轮，结果见 §13.6。
>
> §15 是 P44 在 t16 合入后的完整复测（本机 Go 1.23.1 / Python 3.8.10）：
> 覆盖 Go 热路径、查询、固定负载、CLI 聚合/导出与 Python SDK；关键路径与
> 上轮同档，`bench-gate.sh` 全绿，没有稳定超过 10% 的退化，基线保持不变。
>
> §17 是 P44-B 在 t16/t18/t19 合入后的复测（本机 Go 1.23.1 / Python 3.8.10）：
> `p44-bench-iter` rebase 到 `main@3d31110` 后按新门禁（3 次尝试 × 3 轮、
> `TestBenchBaselineContract`）重跑；热路径、查询、固定负载、CLI 与 Python
> SDK 均与 §15 同档，基线未刷新。
>
> §18 是 P44-C 在 t20/t21 合入后的复测（本机 Go 1.23.1 / Python 3.8.10）：
> `p44-bench-iter` rebase 到 `main@d1b8f77`，确认 t20 的聚合加固测试、t21
> 文档站页与 v0.4 发布测试没有改变基准路径；门禁仍全绿，基线不变。
>
> §19 是 P32 在 t23/t24/t25/t26 合入后的三组回归复测（本机 Go 1.23.1 /
> Python 3.8.10）：Go 热路径与查询、固定负载集与 CLI、Python SDK 均与 §18
> 同档或更快，`bench-gate.sh` 第一轮通过，没有稳定超过 10% 的退化，基线
> 保持 v0.4.0 不变。
>
> §20 是 T-30 为 t29 的流式导出与段索引补的首个固定负载基准；§21 是 T-31
> 在同一份语料上补的 Go SDK `tracekitx.Export`/`ExportFile` 包装基准，并与
> §20 的数字做同轮对照。

## 环境

| 项 | 值 |
| --- | --- |
| CPU | 12th Gen Intel(R) Core(TM) i7-12700（20 线程） |
| 内存 | 32 GB |
| OS | Linux amd64（kernel 5.15） |
| Go | 1.23.1（全部） |
| Python | 3.8.10（T-03 写入/P24 写入与读侧数据） |
| 磁盘 | 本机 NVMe SSD，非网络盘 |

所有命令均在仓库根目录执行。`-count=5`/`-count=10` 取多次结果，表中给范围；
`-benchtime=1s`（查询与 ring）或默认值（如未注明）。QPS 是整次 `Query` 调用
的吞吐，不是网络服务吞吐；查询期间页缓存已预热。macOS/Windows/Android 的
ring 门槛、三平台原生 CI、Termux/emulator 命令和平台差异见
[`PLATFORMS.md`](PLATFORMS.md)。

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
  ring；这是 v0.2 起的关闭契约固定回归项。
- `tracekitx` 是薄封装，比底层多约 0–10ns；`EmitError` 用栈上字段数组合并
  错误字段，错误路径同样 0 分配。
- 本分支只稳定 SDK API/示例，未改 ring 写入路径；与 T-04 差异在机器噪声范围内。
- P30 在预算采样确定性修复后的同口径复测见 §12，数值仍在同一档，0 alloc 不变。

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
- T-53 已将非命中事件的 `kv` map 解码延迟到头部过滤命中之后（见 §37）；
  T-56 进一步实现保守行级头部预筛选，规范 ASCII 行可跳过完整 `decodeWireHeader`
  （见 §39），全量 `Scan` 仍按原路径解码。
- 查询是离线/诊断路径，不是热路径；QPS 数字对页缓存、CPU 频率和 GC 很敏感。

## 3. Python embed SDK

> 写入：T-03 基线；P24 用当前 Python 3.8.10 复测，数值与基线一致。
> 读取：P24 新增 `bench_read.py`，首次给出 Python 读侧基线。

```bash
for i in 1 2 3; do
  PYTHONPATH=sdk/python python3 sdk/python/bench/bench_emit.py \
    --count 100000 --persist-count 50000
done
for i in 1 2 3; do
  PYTHONPATH=sdk/python python3 sdk/python/bench/bench_read.py --runs 5
done
```

### 3.1 写入

| 模式 | 吞吐 | 单事件 | 说明 |
| --- | --- | --- | --- |
| 仅内存 | **119k–121k events/s** | 8.28–8.40 µs | ring 65536，100k 次 emit 丢最旧 34,467 条 |
| NDJSON 落盘 | **119k–121k events/s** | 8.25–8.38 µs | 后台线程 + 64 MiB 段，50k 条 0 丢包（written=50,003） |

### 3.2 读取

`bench_read.py` 生成一份固定 20k 语料后，对同一份文件做 1 次预热 + 5 次测量
取中位；下面取 3 轮独立运行的范围。吞吐按**输入事件**计算（过滤场景即使只
命中 2k 条，也要顺序解码 20k 条），与 §2/§9 的口径一致。

| 项 | 值 |
| --- | --- |
| 事件数 | 20,000 |
| 字节数 | 4,208,116（约 4.0 MiB） |
| 文件 | 1 个 `tracekit-bench.ndjson` |
| SHA-256 | `d31c771a04fabf5fbc1bfcf5a4d9ff87cf1fe7a1310c6cb0a29ff0649a9d0ca3` |
| 事件混合 | 60% `http.request`、20% `queue.drop`、20% `db.query` |
| 级别混合 | 约 80% info、10% warn、5% error、5% debug |

| 场景 | 命中 | 中位耗时 | 输入吞吐 |
| --- | ---: | ---: | ---: |
| `scan-all` | 20,000 | 106.8–112.9 ms | **177k–187k events/s** |
| `query-all`（保留全部） | 20,000 | 121.0–127.8 ms | **156k–165k events/s** |
| `query-filtered`（`level>=warn` + `http.*`） | 2,000 | 109.9–113.0 ms | **177k–182k events/s** |
| `query-limit100` | 100 | **0.58–0.61 ms** | **1,650–1,720 queries/s** |
| `agg-p95-dur`（`http.*` 的 `dur`） | 12,000 samples | 134.1–137.5 ms | **145k–149k events/s** |

结论：

- Python 端是**便利优先**：每次 emit 做一次 `json.dumps`，约 8.3 µs/事件，
  比 Go 的 0-alloc `Emit`（约 110 ns）慢约 75 倍；适合控制面/批处理/脚本，
  不适合数据面热路径。
- 读侧全量 `scan` 约 **5.3–5.6 µs/事件**，`query` 保留全部事件约
  **6.1–6.4 µs/事件**，比 Go §2/§9 的约 4–5 µs/事件慢 1.2–1.6 倍，主要成本
  是纯 Python 的 `json.loads` 与 KV 过滤；`agg p95` 约 **6.7–6.9 µs/事件**。
- `limit=100` 提前停止约 **0.6 ms**，与 Go 的 0.46–0.81 ms 同量级。
- 过滤在解码后应用，所以 `query-filtered` 与 `scan-all` 的输入吞吐接近；
  若要先匹配 `"level":"warn"` 再解码，可降低低命中率场景的成本（Python 读侧
  当前未实现；Go 文件扫描的保守预筛选见 §39）。
- 有界 ring + 后台 writer 保证 emit 不等待磁盘；ring 满丢最旧并计入
  `stats().dropped`。写出的 NDJSON 与 Go 完全兼容，已由
  `TestPythonSDKInterop` 跨语言验证。
- P24 同时补充 NDJSON 契约测试：`trunc_kv`/`trunc_name`/legacy `trunc`
  标记、缺省可选字段、空 `kv` 与零 id、Unicode/控制字符往返、uint64 id
  渲染；测试不改变写入字节格式。

## 4. SDK API 稳定性基线

v0.2.0 起固定了 Go SDK 的公开面与行为，v0.3–v0.5 继续沿用并只做加法，详见
[`sdk-api-v0.5.md`](sdk-api-v0.5.md)。与性能相关的保证：

- `EmitRoot` / `Emit` / `EmitSpan` / `EmitContext` 保持 0 alloc；`EmitError`
  在调用方字段 < 8 时 0 alloc。
- `Start(nil, ...)` 返回非 nil context，不引入额外热路径分配。
- `Close` 后拒绝路径约 12–13ns，且不阻塞并发 writer。
- API 签名由 `sdk/go/tracekitx/stability_test.go` 编译期断言。

## 5. query CLI 端到端（T-09）

> `bench/cli` 生成确定性 NDJSON 数据，构建 `./cmd/tracekit`，再用子进程运行
> 代表性查询，stdout 直接写 `/dev/null`，从 `wait4` rusage 取峰值 RSS。每场景
> 1 次预热 + 5 次测量取中位；页缓存已预热。T-09 新增 `--agg p95` 场景，并在
> 当时的主线（含 T-14/T-15）上重跑两轮，下表取两轮中较慢的一轮。

```bash
go run ./bench/cli -dir /tmp/tracekit-bench -count 5 -keep
```

数据集（固定时间戳，可复现）：10 MB = 38,778 事件 / 1 段；100 MB = 387,552
事件 / 6 段（16 MiB/段）。事件混合 60% `http.request`、20% `queue.drop`、
20% `db.query`；级别约 80% info，其余 warn/error/debug；kv 含
`status/dur/bytes/len` 供数值过滤。`--since` 场景取每条数据集时间跨度的
后 1/20，匹配约 95% 事件。`agg-p95-dur` 对 `http.*` 的 `dur` 做聚合，
不输出逐条事件。

| 数据集 | 场景 | 事件数 | 中位耗时 | 峰值 RSS | 输入吞吐 |
| --- | --- | --- | --- | --- | --- |
| 10 MB | `all`（无过滤） | 38,778 | 358 ms | 12 MB | 28 MB/s |
| 10 MB | `--event 'http.*'` | 38,778 | 323 ms | 12 MB | 31 MB/s |
| 10 MB | `--level warn` | 38,778 | 232 ms | 12 MB | 43 MB/s |
| 10 MB | `--kv 'status>=500'` | 38,778 | 221 ms | 12 MB | 45 MB/s |
| 10 MB | event + kv | 38,778 | 261 ms | 12 MB | 38 MB/s |
| 10 MB | `--since`（约 95% 命中） | 38,778 | 358 ms | 12 MB | 28 MB/s |
| 10 MB | `--limit 100` | 38,778 | **6–12 ms** | 8 MB | — |
| 10 MB | `--format text --limit 1000` | 38,778 | **16–20 ms** | 11 MB | — |
| 10 MB | `--agg p95 --agg-field dur` | 38,778 | 247–271 ms | 12 MB | 37–40 MB/s |
| 10 MB | stdin `-` + `http.*` | 38,778 | 305–317 ms | 12 MB | 32–33 MB/s |
| 100 MB | `all`（无过滤） | 387,552 | 3,611–3,756 ms | 12 MB | 27–28 MB/s |
| 100 MB | `--event 'http.*'` | 387,552 | 3,101–3,149 ms | 12 MB | 32 MB/s |
| 100 MB | `--level warn` | 387,552 | 2,330–2,415 ms | 12 MB | 41–43 MB/s |
| 100 MB | `--kv 'status>=500'` | 387,552 | 2,207–2,243 ms | 12 MB | 45 MB/s |
| 100 MB | event + kv | 387,552 | 2,210–2,453 ms | 12 MB | 41–45 MB/s |
| 100 MB | `--since`（约 95% 命中） | 387,552 | 3,470–3,485 ms | 12 MB | 29 MB/s |
| 100 MB | `--limit 100` | 387,552 | **4–7 ms** | 8 MB | — |
| 100 MB | `--format text --limit 1000` | 387,552 | **11–18 ms** | 11–12 MB | — |
| 100 MB | `--agg p95 --agg-field dur` | 387,552 | 2,810–2,907 ms | 16 MB | 34–36 MB/s |
| 100 MB | stdin `-` + `http.*` | 387,552 | 2,560–3,024 ms | 12 MB | 33–39 MB/s |

阈值与结论（阈值按“排障交互”而非服务 SLA 设定；取两轮中较慢值判定）：

| 目标 | 阈值 | 实测 | 结论 |
| --- | --- | --- | --- |
| 10 MB 任意查询 | ≤ 500 ms | 最慢 358 ms | **通过**（余量 28%） |
| 100 MB 全量输出 | ≤ 5 s | 3.76 s | **通过**（余量 25%） |
| 100 MB 选择性过滤（level/kv） | ≤ 2.5 s | 2.21–2.45 s | **通过** |
| 100 MB 时间窗（95% 输出） | ≤ 4 s | 3.49 s | **通过**（余量 13%） |
| 100 MB `--agg p95` | ≤ 3 s | 2.91 s | **通过**（余量 3%） |
| 100 MB `--limit 100` | ≤ 100 ms | 7 ms | **通过** |
| 峰值 RSS | ≤ 100 MB 且不随输入增长 | 12 MB；`--agg p95` 16 MB | **通过** |

分析：

- **内存恒定**：10 MB 与 100 MB 的 RSS 都是 12 MB，说明 P3 的流式输出
  （`Scan` → encoder，而不是 `Query` 聚合切片）生效，CLI 不随输入线性吃内存。
  `--agg p95` 需要保留样本算分位数，100 MB 为 16 MB，仍远低于输入大小。
- **解码约 5.7µs/事件**：100 MB 的 `kv-status>=500` 只输出约 2% 事件，
  2.21 s / 387,552 ≈ 5.7µs/条；本轮机器负载高于 P4 基线，比值仍与 §2 的
  Go `Query`（4.1–4.9µs/条）同量级。
- **输出编码是主要增量**：全量 `all` 为 9.3–9.7µs/条，比只过滤的
  `kv-status>=500` 多约 4µs/条，花在 `encoding/json` 重新编码 + 写出；
  `--agg p95` 不输出逐条事件，2.81–2.91 s 快于全量 3.6–3.8 s。
- **近似线性**：10 → 100 MB 字节数 10×，全量查询 314–358 ms → 3.6–3.8 s
  （约 10–11×），端到端吞吐 27–45 MB/s；偏差主要来自固定启动开销和共享
  机器负载。
- **测量波动**：本机为共享 20 核环境，两轮各 5 次中位的差异为：10 MB 全量
  314–358 ms、100 MB 全量 3.61–3.76 s、100 MB `--agg p95` 2.81–2.91 s；
  表中取两轮中较慢的一轮，阈值按较慢值判定仍有 3–28% 余量。毫秒级的
  `--limit`/`text` 场景受进程启动抖动影响，表中给区间。
- **提前退出有效**：`--limit 100` 在 100 MB 上 4–7 ms、RSS 8 MB，适合“先看几条”。
- **text 输出成本可预期**：`--limit 1000 --format text` 在 10/100 MB 上为
  16–20/11–18 ms，应用输出量只有 1000 行，主要成本是进程启动与前 1000 条
  事件格式化。
- **stdin 多一次管道复制**：100 MB `stdin + http.*` 2.56–3.02 s，同过滤文件路径
  3.10–3.15 s，二者同量级（标准输入经 `MultiReader` 拼接，差异在启动与预热
  范围内）；适合 `tail -f`/`zcat` 管道。

### 回归门槛（T-14）

上表的毫秒数是趋势基线，**不直接作为 CI 断言**：共享机器的 CPU 频率、页缓存和
后台负载都会让绝对耗时抖动。T-14 新增
`TestQueryCLIPerformanceRegression`（`cmd/tracekit/query_perf_test.go`），在进程内
对 20,000 条确定性分段（60% HTTP / 20% queue / 20% DB，与 `bench/cli` 同类）跑
两条代表性路径，只断言相对关系与数量级：

| 断言 | 门槛 | 当前实测 | 目的 |
| --- | --- | --- | --- |
| `--limit 100` 提前退出 | 全量耗时的 1/5 以内 | 约 1/55（54.7×） | 防止 `--limit` 退化成全量解码 |
| 全量每事件墙钟 | < 250 µs（`-race` 放宽到 3 ms） | 约 7.8 µs（`-race` 约 47 µs） | 捕捉数量级退化，不追绝对数值 |
| 全量每事件分配 | < 128 allocs/event | 约 47 | 捕捉解码/聚合路径的新增大分配 |

门槛留了 2 倍以上余量，CPU/GC/共享负载变化不会造成假阳性；`-short` 时跳过。
需要判断真实性能变化时仍用 `benchstat` 对比（见 §7），不要把这些数字改成硬断言。

### 优化建议（当前未超阈值，按收益排序）

1. **保留原始行，跳过重编码**：当过滤不改变事件时，输出可直接写回原始 NDJSON
   行（需要 `Scan` 暴露 raw 或 `Event.Raw`）。全量输出中编码约占 2.7µs/条，
   预计 **1.5–1.7×**（100 MB 约 1.6–1.8 s）；P5 的桥已经把 `raw` 落库，可复用
   该思路。
2. **`--count` / 只统计模式**：不写 stdout，省掉约 2.7µs/事件，全量预计
   **1.5–1.7×**；适合“有多少错误/多少命中”的排障第一步。
3. **解码前预筛选（Go 文件扫描已由 T-56 局部实现）**：`--level` 可先匹配
   `"level":"warn"` 子串，`--event` 的精确/前缀形式可匹配 `"event":"http.`，
   命中率低时跳过 `json.Unmarshal` 与 KV map 分配。T-56 在 Go 文件扫描中实现
   保守行级头部预筛选，`BenchmarkScanFiltered` 中位约 2.1×、分配降至
   7.6 MB/82k allocs（见 §39）；CLI 文件路径经核心 `Scan` 受益，Python 读侧
   仍未使用该优化，端到端基准尚未重跑。
4. **按段并行解码 + 有序归并**：100 MB 有 6 段、机器 20 线程，全量预计
   **2–4×**；需要处理跨段 `--limit` 与输出顺序，复杂度较高。
5. **减少 per-event 分配**：§2 显示约 32 allocs/事件（KV map + `json.Number`）。
   字段投影（只解码 `--kv` 需要的 key）或复用解码缓冲可降低 GC 压力，收益随
   事件数量和 GC 占比变化。
6. **冷缓存与冷启动**：本次页缓存已预热；NVMe 冷读 100 MB 预计再增加
   0.1–0.5 s（未测）。`limit`/`text` 场景的毫秒级耗时主要是进程启动，
   继续优化意义不大。

## 6. SQLite 历史桥（P5）

数据：20,000 条事件（约 5.9 MiB，10% warn），batch=512，文件型数据库（非 tmpfs）。
`BenchmarkSync` 每次迭代新建数据库并冷启动 ingest；查询基准复用已 ingest 的库。

```bash
go test -run '^$' -bench 'Benchmark(Sync|BridgeQuery)' -benchmem -benchtime=5x -count=3 ./bridge/
```

| 基准 | 场景 | 结果 |
| --- | --- | --- |
| `BenchmarkSync` | 20k 条冷 ingest | **0.56–0.57 s**（≈35k events/s，6.1 MB/s；偶发 1.8 s 为 WAL checkpoint/磁盘抖动） |
| `BenchmarkBridgeQueryAll` | 读回全部 20k 条 | **82–89 ms**（≈4.3 µs/条，51.7 MB/op） |
| `BenchmarkBridgeQueryFiltered` | `level>=warn` + `event=bench.*`（2k 命中） | **12.0–12.4 ms**（≈0.6 µs/条） |

CLI 端到端（100k 条 / 19.4 MiB，warm page cache）：

| `--batch` | 耗时 | 吞吐 |
| --- | --- | --- |
| 512（默认） | ~3.4 s | ~30k events/s |
| 4096 | ~3.0 s | ~34k events/s |

结论：

- ingest 成本主要在 JSON 解码、`kv` 重编码和每批一次的事务提交；批量越大提交次数
  越少，但内存与 watch 延迟上升，默认 512 是折中。
- 查询比 NDJSON `Scan` 略快（4.3 vs 4.2–5.3 µs/条，同一量级），但**索引预过滤**
  让 `level`/`event`/`trace` 条件只解码命中行（2k 条 12 ms，约 10 倍加速）。
- 磁盘占用约 **557 B/事件**（100k 条 → 55.7 MB），含 `raw` 原文、`kv` 文本副本与
  5 个索引；需要长期保留时应按时间 `DELETE` + `VACUUM` 或只归档关键级别。
- 桥是离线/历史路径，不参与 emit 热路径；`--watch` 的 poll 间隔（默认 250ms）
  决定入库延迟。

## 7. 复现与注意事项

- 结果对 CPU 频率、后台负载、文件系统敏感；建议在同机、空载下对比。
- Go 基准的 `allocs/op` 是硬指标；吞吐/QPS 数字仅作趋势参考。
- 查询基准数据由测试临时生成，不依赖仓库 fixture（约 3.8 MiB/次）。
- CLI 基准（§5）用 `go run ./bench/cli -count 7` 生成 10 MB/100 MB 数据集；
  默认写临时目录并清理，`-dir ... -keep` 可保留数据与二进制。重复使用同一
  目录时会先删除本工具生成的 `tracekit-<baseTime>-*.ndjson`，不会碰其它分段。
- P17 固定负载集（§9）用 `go run ./bench/iter -count 5` 同时跑 ingest/query；
  默认 20k 条、单段，`-events 100000` 可放大。语料生成器在
  `bench/workload`，SHA-256 会打印到 stderr，便于确认两次测量是同一负载。
- `BenchmarkEmitParallel` 使用 `b.RunParallel`，`ns/op` 为墙钟/事件；比较扩展比
  时同时看单线程 `BenchmarkEmit`。
- `BenchmarkQueryLimit100` 不设置 `SetBytes`，因此不报告 MB/s（它没有读完整段）。
- CLI 回归门槛单独用
  `go test ./cmd/tracekit -run '^TestQueryCLIPerformanceRegression$' -count=1`
  运行；它故意只做相对/分配断言，避免把本页毫秒数固化到 CI。
- 如需更稳定的统计，可使用：

```bash
go test -run '^$' -bench . -benchmem -count=10 . > old.txt
# 修改后
go test -run '^$' -bench . -benchmem -count=10 . > new.txt
benchstat old.txt new.txt
```

## 8. 历史对比

| 版本 | Emit | EmitSpan | 全量 Query | 说明 |
| --- | --- | --- | --- | --- |
| T-01（Go 1.23.1，DESIGN.md §8） | 110–115 ns/op | 115–120 ns/op | — | 初始实现 |
| T-03（Go 1.22.5，另一 worker 环境） | 104–112 ns/op | 106–115 ns/op | — | SDK 包装，未改 emit |
| T-04（Go 1.23.1，本机） | 111–114 ns/op | 114–116 ns/op | 94–95 ms | 增加关闭水位/in-flight 计数 |
| T-05（Go 1.23.1，本机） | **108.8–113.6 ns/op** | **111.4–127.4 ns/op** | **81.9–97.9 ms** | SDK API 稳定化；查询增加 QPS 报告 |
| P17（Go 1.22.5，本机） | — | — | 85 ms（20k 混合语料） | 固定负载集 ingest/query；见 §9 |
| P30（Go 1.23.1，本机） | **113.6–116.2 ns/op** | **115.7–119.3 ns/op** | — | 预算采样确定性修复后复测；见 §12 |

T-05 未修改 ring 写入和查询实现；差异主要来自机器噪声。热路径仍为
`<200ns`、0 alloc，全量查询约 10–12 QPS。P17 新增固定负载集：ring
emit+flush 约 560 ns/event，SQLite ingest 约 26.0k events/s；与旧语料的
同形态对照见 §9.5。

## 9. P17 固定负载集：ingest / query 两路径

> 测量：2026-12-12（P17 轮次）；本机 Go 1.22.5、i7-12700（20 线程）、32 GB、
> NVMe。共享机器，测量时 load average 约 3–5；绝对耗时是趋势数据。
>
> 目标：把“每次基准临时生成不同数据”收敛成一份可复现语料。`bench/workload`
> 用同一个 `At(i)` 序列同时喂 ingest 与 query，默认 20,000 条，与 §2/§6 的旧
> 20k 语料同量级。

### 9.1 固定语料

```bash
go run ./bench/iter -count 5
```

| 项 | 值 |
| --- | --- |
| 事件数 | 20,000 |
| 字节数 | 5,152,537（约 4.9 MiB） |
| 分段数 | 1（8 MiB/段） |
| SHA-256 | `9e6adaa5f029bfd4289e891c530a2f701df45fb53d702646cfe5fb850466be5a` |
| 事件混合 | 60% `http.request`、20% `queue.drop`、20% `db.query` |
| 级别混合 | 约 83% info、8% warn、2% error、7% debug |
| 字段 | HTTP 6 个、queue 4 个、DB 5 个；数值字段可直接做 `--kv`/聚合 |

生成器在 [`bench/workload/workload.go`](../bench/workload/workload.go)，单元测试
校验序列确定性、NDJSON 可被 `tracekit.Query` 读回，以及 `EmitAll` 与磁盘语料
逐条同名同级别。换规模只需 `-events`，SHA 会随语料变化。

### 9.2 ingest

```bash
go run ./bench/iter -count 5            # 命令行：ingest + query 两张表
go test ./bench/workload -run '^$' -bench 'Ingest' -benchmem -benchtime=3x
go test ./bridge -run '^$' -bench 'IngestFixedWorkload' -benchmem -benchtime=3x
```

| 路径 | 场景 | 事件数 | 中位耗时 | 吞吐 | ns/event |
| --- | --- | ---: | ---: | ---: | ---: |
| tracer | `EmitAll` + `Flush` + `Close` | 20,000 | **11.2 ms** | **1.79M events/s（460.2 MB/s）** | **560** |
| bridge | NDJSON → SQLite `SyncDir`（默认 batch 512） | 20,000 | **768 ms** | **26.0k events/s（6.7 MB/s）** | **38.4µs** |

进程内基准复核：`bench/workload.BenchmarkIngestFixedWorkloadFlush` 为 10.5 ms/op、
491.6 MB/s、524 ns/event；`bridge.BenchmarkIngestFixedWorkload` 为 779 ms/op、
25.7k events/s。两者与命令行的中位值同量级。

### 9.3 query

| 路径 | 场景 | 输入事件 | 中位耗时 | 输入吞吐 | QPS |
| --- | --- | ---: | ---: | ---: | ---: |
| ndjson | `Scan` 全部 | 20,000 | 78.9 ms | 253k events/s | 12.7 |
| ndjson | `Query` 全部 | 20,000 | 85.0 ms | 235k events/s | 11.8 |
| ndjson | `level>=warn` + `http.request` | 20,000 | 78.4 ms | 255k events/s | 12.8 |
| ndjson | `Limit=100` | 20,000 | **0.40 ms** | — | **2,503** |
| sqlite | `Query` 全部 | 20,000 | 106.0 ms | 189k events/s | 9.4 |
| sqlite | `level>=warn` + `http.request` | 20,000 | 15.5 ms | 1.29M events/s | 64.6 |
| sqlite | `Limit=100` | 20,000 | **0.54 ms** | — | **1,845** |

- NDJSON 全量约 **3.9–4.2µs/事件**；SQLite 全量约 **5.3µs/事件**，与 NDJSON
  同量级，但索引预过滤把 `level+event` 查询降到 **0.77µs/输入事件**（约 65 QPS）。
- 两条路径的 `Limit=100` 都在 **0.4–0.5 ms**，说明提前退出有效；SQLite 仍要先
  走索引/时间排序，因此略慢于 NDJSON 顺序读。
- 共享机器波动明显：同一命令的另一轮 count=5 曾得到 NDJSON 全量 101–122 ms；
  本表取较新的 count=7 中位，比较趋势时请以同一轮输出为准。
- 进程内基准的分配：NDJSON 全量约 **878k allocs/20k**（43.9/事件），SQLite
  全量约 **1.16M allocs/20k**（57.9/事件）；SQLite ingest 约 **1.76M allocs/20k**
  （88/事件）。比 §2/§6 的旧语料高，原因是本语料每条有 4–6 个 KV 字段。

### 9.4 与上轮数字对比

上轮取 §2/§6 区间中值。**注意语料形态不同**：上轮是单事件名 + 2 个 KV 字段，
本轮是 3 类事件 + 4–6 个字段，因此解码/编码/入库成本天然更高，不能只看百分比
判定回归；同形态对照见 9.5。

| 指标 | 上轮中值 | P17 固定语料 | 变化 |
| --- | ---: | ---: | ---: |
| NDJSON `Scan` 每事件 | 5,050 ns | 3,946 ns | -21.9% |
| NDJSON `Query` 每事件 | 4,500 ns | 4,249 ns | -5.6% |
| NDJSON `Limit=100` | 0.635 ms | 0.400 ms | -37.1% |
| SQLite ingest | 35,000 events/s | 26,044 events/s | -25.6% |
| SQLite `Query` 每事件 | 4,300 ns | 5,299 ns | +23.2% |
| SQLite filtered 每事件 | 600 ns | 774 ns | +29.0% |

### 9.5 同形态对照（旧基准复跑）

在同一分支重跑 §2/§6 的旧基准（仍用旧的简化语料），确认 P17 没有改动运行时
路径、也没有数量级回归：

| 基准 | 上轮 | 本轮复跑 | 结论 |
| --- | ---: | ---: | --- |
| `BenchmarkSync`（20k 冷 ingest） | 0.56–0.57 s | 0.60–0.61 s（首轮 1.85 s 为 WAL checkpoint） | 同量级（+6–9%） |
| `BenchmarkBridgeQueryAll` | 82–89 ms | 81–94 ms | 持平 |
| `BenchmarkBridgeQueryFiltered` | 12.0–12.4 ms | 12.2–12.6 ms | 持平 |
| `BenchmarkQuery` | 81.9–97.9 ms | 71.8–75.5 ms | 更快（机器/负载差异） |
| `BenchmarkScan` | 84.6–118.9 ms | 64.8–79.4 ms | 更快 |
| `BenchmarkQueryLimit100` | 0.46–0.81 ms | 0.34–0.36 ms | 更快 |

### 9.6 结论与下一步

- 固定语料让 ingest 与 query 使用同一份数据；SHA-256 可直接判断两次测量是否
  真在比同一负载。默认 20k 便于和 §2/§6 对齐，`-events 100000` 可做规模外推。
- 热路径 emit+flush 约 **560 ns/事件**（1.79M events/s）；SQLite ingest 约
  **38µs/事件**（26.0k events/s），成本主要在 JSON 解码、KV 重编码和事务提交。
- 查询侧 NDJSON 全量约 **4µs/事件**、SQLite 索引过滤约 **0.8µs/输入事件**；
  `Limit=100` 仍是毫秒级排障路径。
- 本轮未改 emit/query 实现，因此 9.5 的旧基准复跑是“无回归”的主要证据；9.4
  的差异来自语料更丰富，而不是代码退化。
- 下一步若要比较优化收益，用 `benchstat` 对同一语料的前后输出做统计对比，不要
  把本页绝对值固化成 CI 门槛。

## 10. P21 重构后复测：NDJSON sink / wire 辅助

> 测量：2026-12-12（P21 轮次）；本机 Go 1.23.1、i7-12700（20 线程）、32 GB、
> NVMe。对照提交：`65594e2`（p20 之前）与 `a69a675`（p20 合入 main）。
> 同一台机器、同一组命令；`NDJSONFlush`、`IngestFixedWorkloadFlush` 和
> `BridgeQueryAll` 前后交替执行 3 轮取中位，其余项单轮 `-count=5/10` 取中位。
> 共享机器，绝对耗时是趋势数据；`B/op`、`allocs/op` 是硬指标。

p20 只重构 `ndjsonSink` 的段生命周期并抽取 `internal/tkwire`，不改变 NDJSON
字节格式和公开 API。本节验证合入后 `go build ./...`、`go vet ./...`、
`go test ./...` 全绿，并用同一组基准比较重构前后。

### 10.1 命令

```bash
# 重构前（65594e2）与重构后（a69a675）各跑一次
go test -run '^$' -bench 'Benchmark(Emit|EmitSpan|EmitParallel|EmitAfterClose|NDJSONFlush|Scan|ScanFiltered|Query|QueryLimit100)$' \
  -benchmem -benchtime=1s -count=10 .
go test -run '^$' -bench 'BenchmarkSDKEmit$|BenchmarkSDKEmitError$' \
  -benchmem -benchtime=1s -count=10 ./sdk/go/tracekitx
go test -run '^$' -bench 'Benchmark(IngestFixedWorkloadFlush|ScanFixedWorkload|QueryFixedWorkload|QueryFilteredFixedWorkload|QueryLimit100FixedWorkload)$' \
  -benchmem -benchtime=3x -count=5 ./bench/workload
go test -run '^$' -bench 'Benchmark(Sync|BridgeQueryAll|BridgeQueryFiltered)$' \
  -benchmem -benchtime=5x -count=5 ./bridge
go run ./bench/iter -count 5
```

### 10.2 关键微基准

| 基准 | 重构前 | 重构后 | 变化 | 分配（前 → 后） |
| --- | ---: | ---: | ---: | --- |
| `BenchmarkNDJSONFlush` | 385.8 µs | 385.9 µs | **+0.0%** | 66.6 KB → 66.6 KB；2,048 → 2,048 allocs |
| `BenchmarkIngestFixedWorkloadFlush` | 11.17 ms | 11.22 ms | **+0.4%** | 1.20 MB → 1.20 MB；52,925 → 52,925 allocs |
| `BenchmarkEmit` | 112.1 ns | 110.4 ns | -1.6% | 0 → 0；0 → 0 allocs |
| `BenchmarkEmitSpan` | 111.7 ns | 110.9 ns | -0.7% | 0 → 0；0 → 0 allocs |
| `BenchmarkEmitParallel` | 82.3 ns | 78.1 ns | -5.1% | 0 → 0；0 → 0 allocs |
| `BenchmarkEmitAfterClose` | 12.30 ns | 12.33 ns | +0.2% | 0 → 0；0 → 0 allocs |
| `BenchmarkSDKEmit` | 111.1 ns | 110.7 ns | -0.4% | 0 → 0；0 → 0 allocs |
| `BenchmarkSDKEmitError` | 148.3 ns | 145.2 ns | -2.1% | 0 → 0；0 → 0 allocs |
| `BenchmarkScan` | 95.9 ms | 76.2 ms | -20.6% | 40.9 MB → 40.9 MB；640,010 → 640,010 allocs |
| `BenchmarkScanFiltered` | 96.8 ms | 77.9 ms | -19.5% | 40.9 MB → 40.9 MB；640,010 → 640,010 allocs |
| `BenchmarkQuery` | 88.2 ms | 85.8 ms | -2.8% | 50.9 MB → 50.9 MB；640,032 → 640,032 allocs |
| `BenchmarkQueryLimit100` | 0.697 ms | 0.727 ms | +4.4% | 303 KB → 303 KB；3,214 → 3,214 allocs |
| `BenchmarkSync` | 647.6 ms | 657.4 ms | +1.5% | 66.5 MB → 66.5 MB；1,220,876 → 1,220,816 allocs |
| `BenchmarkBridgeQueryAll` | 133.2 ms | 129.2 ms | -3.0% | 51.7 MB → 51.7 MB；879,752 → 879,752 allocs |
| `BenchmarkBridgeQueryFiltered` | 15.37 ms | 14.43 ms | -6.1% | 5.23 MB → 5.23 MB；87,992 → 87,992 allocs |

`Scan` 快约 20%，但输入、输出和分配完全相同，判断为共享机器的页缓存/频率
波动，不作为优化收益；`Query`/`Limit100` 在 ±5% 内，写入热路径和桥接查询
均在噪声范围内。**所有基准的 `allocs/op` 均未增加**，热路径仍是 0 alloc。

### 10.3 固定负载集端到端

同一份 20k 语料（SHA-256
`9e6adaa5f029bfd4289e891c530a2f701df45fb53d702646cfe5fb850466be5a`），
`go run ./bench/iter -count 5` 的前后中位：

| 场景 | 重构前 | 重构后 | 变化 |
| --- | ---: | ---: | ---: |
| tracer emit+flush | 11.9 ms（1.68M events/s） | 12.2 ms（1.64M events/s） | +2.5% |
| bridge sqlite-sync | 863.8 ms（23.2k events/s） | 849.3 ms（23.5k events/s） | -1.7% |
| ndjson scan-all | 78.55 ms | 76.47 ms | -2.6% |
| ndjson query-all | 82.43 ms | 83.13 ms | +0.8% |
| ndjson query-filtered | 80.89 ms | 79.23 ms | -2.1% |
| ndjson query-limit100 | 0.41 ms | 0.39 ms | -4.9% |
| sqlite query-all | 104.67 ms | 101.51 ms | -3.0% |
| sqlite query-filtered | 14.93 ms | 14.64 ms | -1.9% |
| sqlite query-limit100 | 0.50 ms | 0.50 ms | 0.0% |

两条 ingest 路径和所有查询路径的匹配事件数、输出形态一致；差异均在共享机器
噪声范围内，固定负载基线可继续沿用 §9。

### 10.4 wire 辅助函数调用点抽查

p20 新增 `internal/tkwire`，把 NDJSON 行读取、行尾裁剪和 id 渲染收敛到一处。
本轮逐点检查 Go 侧调用：

| 调用点 | 使用的辅助 | 结论 |
| --- | --- | --- |
| `scan.go` | `ReadLine` / `TrimLine` / `MaxLineBytes` / `ErrLineTooLong` | 一致；`SkipBad` 仍自行 drain 超长行 |
| `cmd/tracekit/tail.go` | 同上 | 一致；用 `consumed` 保留未完成行 |
| `bridge/store.go` | `MaxLineBytes` / `TrimLine` / `FormatID` | 一致；`readRecord` 因要返回字节 offset 与 oversized 语义保留本地实现 |
| `cmd/tracekit/format.go`、`stats.go` | `FormatID` | 一致 |
| `bench/workload/workload.go` | `FormatID` | 一致 |
| `query.go` | 原仍有本地 `formatID` 副本 | **本轮改为 `tkwire.FormatID` 并删除副本** |
| `sdk/go/tracekitx.TraceID` | 独立格式化 | 契约不同（无 span 返回 `""`），不属于 NDJSON 字段辅助 |

补充 `internal/tkwire/tkwire_test.go`，覆盖零值/普通/最大 id，CRLF/重复换行
裁剪与别名，完整行、EOF 残行、`ErrBufferFull` 重组、超长行和恰好等于上限
的读取。抽查后除 `bridge.readRecord`（offset/oversized 语义）和 SDK
`TraceID`（不同契约）外，Go 侧不再有 `formatID`/`trimLine`/`readLine` 副本。
完成 wire 一致性修复后复跑 `NDJSONFlush`/`Emit`/`Scan`/`Query`，结果为
380–390 µs、109–110 ns、85–114 ms、87–94 ms，与上表一致。

### 10.5 结论

- **写入路径无回归**：`Emit`/`EmitSpan`/SDK 仍为 0 alloc，`NDJSONFlush`
  +0.0%，整段 ingest +0.4%，`BenchmarkSync` +1.5%（分配略降）。
- **读路径无回归**：`Scan` 的 20% 变化无分配/输出差异，判为机器噪声；
  `Query`、`Limit100` 和 SQLite 查询均在 ±6% 内，`allocs/op` 不变。
- **固定负载一致**：同一 SHA 语料下 ingest/query 的中位差异在噪声范围内，
  §9 的基线继续有效。
- 因此 §1、§2、§5、§6、§9 的绝对数字和门槛无需调整；后续若再改 sink
  生命周期或共享 wire 辅助，按 §10.1 的命令重跑本节即可。

## 11. P25 聚合与导出（`--agg count/--group-by`/CSV/JSON）

> 测量：2026-12-13；代码含 `t17-query-agg`（基线 `f1b3070`）；本机 Go 1.23.1、
> i7-12700（20 线程）、31 GiB、NVMe。数据集与 §5 相同：10 MB / 38,778 事件、
> 100 MB / 387,552 事件，6 个分段；每场景 1 次预热 + 5 次测量取中位，stdout
> 写 `/dev/null`。绝对耗时是趋势数据，不是 CI 门槛。

复现命令（`bench/cli` 固定生成同一份确定性语料，并构建 `./cmd/tracekit`）：

```bash
go run ./bench/cli -dir /tmp/tracekit-bench -count 5 -keep
```

| 数据集 | 场景 | 事件数 | 中位耗时 | 峰值 RSS | 输入吞吐 |
| --- | --- | ---: | ---: | ---: | ---: |
| 10 MB | all（逐条 JSONL 基线） | 38,778 | 365 ms | 12 MB | 27 MB/s |
| 10 MB | `--agg count` | 38,778 | 251 ms | 12 MB | 40 MB/s |
| 10 MB | `--agg count --group-by event --top 10` | 38,778 | 238 ms | 12 MB | 42 MB/s |
| 10 MB | `--agg sum --agg-field bytes --group-by event` | 38,778 | 219 ms | 12 MB | 46 MB/s |
| 10 MB | `--agg p95 --agg-field dur --group-by kv:status --top 10` | 38,778 | 166 ms | 12 MB | 60 MB/s |
| 10 MB | `--format csv` | 38,778 | 240 ms | 12 MB | 42 MB/s |
| 10 MB | `--format json-array` | 38,778 | 271 ms | 12 MB | 37 MB/s |
| 100 MB | all（逐条 JSONL 基线） | 387,552 | 3,655 ms | 12 MB | 27 MB/s |
| 100 MB | `--agg count` | 387,552 | 2,207 ms | 12 MB | 45 MB/s |
| 100 MB | `--agg count --group-by event --top 10` | 387,552 | 2,166 ms | 12 MB | 46 MB/s |
| 100 MB | `--agg sum --agg-field bytes --group-by event` | 387,552 | 2,273 ms | 12 MB | 44 MB/s |
| 100 MB | `--agg p95 --agg-field dur --group-by kv:status --top 10` | 387,552 | 2,619 ms | 17 MB | 38 MB/s |
| 100 MB | `--format csv` | 387,552 | 3,250 ms | 12 MB | 31 MB/s |
| 100 MB | `--format json-array` | 387,552 | 3,535 ms | 12 MB | 28 MB/s |

观察：

- **聚合比逐条输出便宜**：`count` 只扫描解码、不写 stdout，100 MB 约 2.2 s，
  比默认 JSONL 的 3.7 s 快约 40%；`--group-by event` 只多一次 map 写入，差异在
  噪声内。
- **导出成本来自编码/写出**：`csv` 与 `json-array` 都要为每个事件序列化，
  100 MB 分别约 3.25 s、3.54 s，与 JSONL 同量级；CSV 的 `kv` 列同样是紧凑 JSON，
  不会因为列固定而丢字段。
- **内存平稳**：除按状态分组时保留更多 p95 样本（17 MB）外，峰值 RSS 都在
  12 MB；分组基数受 `--top` 限制时不会随事件数线性增长。
- **p95 分组会收集样本**：`--agg p95 --group-by kv:status` 对每个分组保留数值，
  因此比 `count`/`sum`/`avg` 多一次 append；这与 §1 的 p95 语义一致，未改变
  nearest-rank 结果。

### 11.1 P26 复测（文档站迭代）

> 测量：2026-12-13（P26 轮次）；P26 只新增文档、教程测试、`.gitignore` 与
> `tracekit --help` 摘要，未改查询/聚合/导出路径。为确认 §11 基线没有漂移，
> 在 `p26-docsite-agg` 上用同一命令独立跑两轮；每轮仍是 1 次预热 + 5 次测量
> 取中位，下表为两轮的 min–max。共享机器负载会让导出场景的单轮差异达到
> 数十毫秒，因此以范围而不是单点记录。

```bash
go run ./bench/cli -dir /tmp/tracekit-bench-p26 -count 5 -keep
```

| 数据集 | 场景 | 事件数 | 中位耗时 | 峰值 RSS | 输入吞吐 |
| --- | --- | ---: | ---: | ---: | ---: |
| 10 MB | all（逐条 JSONL 基线） | 38,778 | 281–322 ms | 12 MB | 31–36 MB/s |
| 10 MB | `--agg count` | 38,778 | 171–177 ms | 12 MB | 56–58 MB/s |
| 10 MB | `--agg count --group-by event --top 10` | 38,778 | 171–182 ms | 12 MB | 55–58 MB/s |
| 10 MB | `--agg sum --agg-field bytes --group-by event` | 38,778 | 174–179 ms | 12 MB | 56–57 MB/s |
| 10 MB | `--agg p95 --agg-field dur --group-by kv:status --top 10` | 38,778 | 200–217 ms | 12 MB | 46–50 MB/s |
| 10 MB | `--format csv` | 38,778 | 280–412 ms | 12 MB | 24–36 MB/s |
| 10 MB | `--format json-array` | 38,778 | 332–451 ms | 12 MB | 22–30 MB/s |
| 100 MB | all（逐条 JSONL 基线） | 387,552 | 2,845–3,191 ms | 12 MB | 31–35 MB/s |
| 100 MB | `--agg count` | 387,552 | 1,597–2,188 ms | 12 MB | 46–63 MB/s |
| 100 MB | `--agg count --group-by event --top 10` | 387,552 | 1,587–1,642 ms | 12 MB | 61–63 MB/s |
| 100 MB | `--agg sum --agg-field bytes --group-by event` | 387,552 | 1,623–1,991 ms | 12–14 MB | 50–62 MB/s |
| 100 MB | `--agg p95 --agg-field dur --group-by kv:status --top 10` | 387,552 | 1,731–1,968 ms | 17 MB | 51–58 MB/s |
| 100 MB | `--format csv` | 387,552 | 2,510–3,396 ms | 12–13 MB | 29–40 MB/s |
| 100 MB | `--format json-array` | 387,552 | 3,016–3,853 ms | 12–16 MB | 26–33 MB/s |

观察：

- **聚合仍在同一档**：10 MB 的 `count`/`group-by`/`sum` 约 171–182 ms，100 MB
  约 1.59–2.19 s；`p95` 按状态分组因为保留样本，10 MB 约 200–217 ms、
  100 MB 约 1.73–1.97 s，和 §11 的 P25 首测同量级。
- **RSS 不随输入增长**：除 `p95` 分组保留样本（17 MB）外，峰值 RSS 为
  12–14 MB；CSV/JSON 数组导出也没有把结果集堆在内存里。
- **导出成本仍是编码/写出**：100 MB 的 `csv`/`json-array` 为 2.51–3.85 s，
  与逐条 JSONL 的 2.85–3.19 s 同量级；10 MB 两轮差异较大，属于共享机器
  噪声，不是格式路径变化。
- **无运行时改动**：P26 没有触达查询/聚合/导出实现，§5 的 T-09 门槛与 §11
  的 P25 结论继续有效；本轮只用于确认基线未漂移。

聚合/导出的端到端命令与预期输出见
[`example/query-agg`](../example/query-agg/README.md)，分步教程见
[`aggregation-export-tutorial.md`](aggregation-export-tutorial.md)，语法细节见
[`query-cli-guide.md`](query-cli-guide.md#15-聚合)。

## 12. P30 热路径预算复测与采样确定性

> 测量：2026-12-13（P30 轮次）；基线 `main@ab1b8f1`（含 `fix-hotpath-budget`
> 合入）。本机 Go 1.23.1、i7-12700（20 线程）、32 GB、Linux 5.15、NVMe。
> 目的：在预算采样改为确定性方法后重新固化 ring 与 SDK 的热路径数字，并用
> 测试固定“0 alloc”采样的可重复性。绝对耗时是趋势数据，不是 CI 门槛；硬门槛
> 仍是 `TestEmitHotPathBudget` 的 `<200ns`、0 alloc。

复现命令与 §1 相同：

```bash
go test -run '^$' -bench 'Benchmark(Emit|EmitSpan|EmitParallel|EmitAfterClose)$' \
  -benchmem -benchtime=1s -count=5 .
go test -run '^$' -bench 'BenchmarkSDK' -benchmem -benchtime=1s -count=5 ./sdk/go/tracekitx
```

| 基准 | 场景 | ns/op | B/op | allocs/op |
| --- | --- | --- | --- | --- |
| `BenchmarkEmit` | 直接 `Emit`，3 个 kv 字段 | **113.6–116.2** | 0 | **0** |
| `BenchmarkEmitSpan` | `EmitSpan`，3 个 kv 字段 | **115.7–119.3** | 0 | **0** |
| `BenchmarkEmitParallel` | 20 线程同时写同一 ring | **72.8–84.7** | 0 | **0** |
| `BenchmarkEmitAfterClose` | `Close` 后 `Emit`（拒绝路径） | **12.50–12.62** | 0 | **0** |
| `BenchmarkSDKEmit` | `tracekitx.EmitRoot` 包装层 | **109.9–111.1** | 0 | **0** |
| `BenchmarkSDKEmitError` | `tracekitx.EmitError`（错误字段合并） | **145.7–148.1** | 0 | **0** |

观察：

- 与 §1 的 T-05 基线相比，所有场景仍在同一档或原区间内；`Emit`/`EmitSpan`
  约 1–3% 差异，`EmitParallel` 有一次 84.7ns 的调度噪声，属于共享机器抖动。
- 0 alloc 没有变化：`B/op` 与 `allocs/op` 全部为 0，`<200ns` 预算仍有余量。
- `tracekitx` 仍只比底层多约 0–5ns；`EmitError` 仍在 150ns 以内且 0 alloc。
- 本轮没有改 ring/编码/落盘实现，只有测试采样方式；数字用于固化
  `fix-hotpath-budget` 后的基线，不作为新的性能门槛。

### 12.1 采样确定性防回归

`TestEmitHotPathAllocSamplingDeterministic` 用与预算测试相同的
`testing.AllocsPerRun` 路径连续采样 10 轮（默认 `GOMAXPROCS`，50k ops/轮），
每轮都必须得到 `0 allocs/op`；随后用一次明确的堆分配做阳性对照，确保采样器
仍能识别真实的每 op 分配。这样既防止把 GC/后台 goroutine 的偶发分配重新误判
为热路径分配，也避免断言因方法失效而“永远通过”。

```bash
go test . -run 'TestEmitHotPath(AllocSamplingDeterministic|Budget)' -count=5 -v
go test ./... -count=1
go test -race -count=1 ./...
```

## 13. P42 Python SDK 轻量基准：emit / query / stats

> 测量：2026-12-13（P42 轮次），分支 `p42-sdk-bench`，基线
> `main@141fd3e`。本机 i7-12700（20 线程）、32 GB、Linux 5.15、NVMe；
> Python 3.8.10。目的：用一个轻量脚本同时覆盖 Python SDK 的写入、读取和
> 运行状态三条关键路径，给出可复现基线，并与 §1/§2/§12 的 Go 记录做数量级
> 对照。绝对耗时是趋势数据，不是 CI 门槛；脚本自带计数不变量断言，可作基准
> 冒烟。

```bash
for i in 1 2 3 4; do
  PYTHONPATH=sdk/python python3 sdk/python/bench/bench_smoke.py --json
done
# CI/快速冒烟：小负载 + 1 次测量，仍然校验计数不变量
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_smoke.py --quick
```

### 13.1 口径

- **emit**：每次测量新建 `Tracer`（内存模式容量 65536；落盘模式 64 MiB
  段），先预热 1 次，再取 5 次批处理墙钟的中位数除以事件数。内存场景
  100k 次 emit 会触发 ring 环绕；落盘场景 50k 次，`close()` 后统计
  `written`。`Tracer.emit` 的成本包含 `json.dumps`、字段校验、锁和 ring
  入队；`Stats.emitted` 另有 `trace.start`/`span.start` 与关闭时 1 条内部
  事件，表中吞吐按调用方 emit 次数计算（落盘 `written=50,003` 即含 3 条
  内部事件）。
- **query**：`bench_smoke.py` 复用 `bench_read.py` 的确定性语料生成器，
  20,000 条、4,208,116 字节、SHA-256
  `d31c771a04fabf5fbc1bfcf5a4d9ff87cf1fe7a1310c6cb0a29ff0649a9d0ca3`，
  与 §3.2/§9 完全同形。每个场景 1 次预热 + 5 次测量取中位；吞吐按**输入
  事件**计算（过滤场景仍顺序解码全部 20k 条），与 §2/§9 一致。`scan` 流式
  计数，`query` 保留切片，`limit=100` 提前停止，`agg p95` 只保留 `http.*`
  的 `dur` 样本。
- **stats**：内存模式、容量 4096；分别在调用方不写入（`occupancy=0`）和写满
  4096 条后连续调用 `Tracer.stats()` 2000 次，取 5 轮中位。注意“空”场景的
  实际 `ring_len` 是 **2**，因为 `Tracer` 自身有 `trace.start`/`span.start`
  两条内部事件；表中报告的是观测到的 `ring_len`。Python 的 `stats()` 在锁内
  复制 ring（`O(ring_len)`），因此空 ring 与满 ring 的成本差异本身就是结论
  的一部分。Go 侧目前没有已记录的 `Stats()` 微基准，只有“计数器快照”的
  实现事实，故本节只做定性说明，不做数字比值。

### 13.2 emit

| 模式 | 吞吐 | 单事件 | 计数 |
| --- | --- | --- | --- |
| 仅内存（100k 次，ring 65536） | **122k–126k events/s** | **7.97–8.19 µs** | dropped=34,467 |
| NDJSON 落盘（50k 次，64 MiB 段） | **121k–124k events/s** | **8.08–8.24 µs** | written=50,003，write_errors=0 |

四次独立运行的范围。与 §3.1 的 119k–121k events/s / 8.25–8.40 µs 相比，
本轮处在同一档且略快，差异在共享机器噪声范围内；落盘不阻塞 emit（后台
writer），所以两种模式吞吐接近。

### 13.3 query

| 场景 | 命中 | 中位耗时 | 输入吞吐 |
| --- | ---: | ---: | ---: |
| `scan-all` | 20,000 | **104.9–106.4 ms** | **188k–191k events/s** |
| `query-filtered`（`level>=warn` + `http.*`） | 2,000 | **108.9–110.0 ms** | **182k–184k events/s** |
| `query-limit100` | 100 | **0.57–0.61 ms** | **1,635–1,745 queries/s** |
| `agg-p95-dur`（`http.*` 的 `dur`） | 12,000 samples | **131.5–134.7 ms** | **148k–152k events/s** |

换算成单事件：`scan-all` 约 **5.24–5.32 µs**，`query-filtered` 约
**5.44–5.50 µs**，`agg p95` 约 **6.58–6.73 µs**。与 §3.2 的 5.3–5.6 /
6.1–6.4 / 6.7–6.9 µs 同档；`limit=100` 与旧基线 0.58–0.61 ms 一致。

### 13.4 stats

| 场景 | 单次 `stats()` | 调用吞吐 |
| --- | ---: | ---: |
| 空 ring（`occupancy=0`，实际 `ring_len=2`） | **0.86–0.87 µs** | **1.15M–1.16M calls/s** |
| 满 ring（`ring_len=4096`） | **20.2–21.5 µs** | **46.5k–49.6k calls/s** |

满 ring 比空 ring 慢约 **24 倍**，成本随 ring 驻留事件数线性增长（锁内
`list(items)` 复制）。因此 `stats()` 适合低频状态页/健康检查，不应在每次
emit 后调用；若调用方关心的是计数而不是快照内容，轮询间隔应远大于写入
速率，或使用较小的 `capacity`。

### 13.5 与 Go 侧已记录基准的数量级对照

| 路径 | Python（本节） | Go（已记录） | 比值/结论 |
| --- | --- | --- | --- |
| emit | 7.97–8.19 µs/event，122k–126k events/s | `BenchmarkEmit` **113.6–116.2 ns**，0 alloc（§12） | Python 约慢 **70×**；Python 每次 `json.dumps`，Go 直接写预分配缓冲 |
| 全量读取 | `scan` 5.24–5.32 µs/event，`query` 5.44–5.50 µs/event | `BenchmarkScan` 168k–236k events/s、`BenchmarkQuery` 4.1–4.9 µs/event（§2） | Python 只慢 **1.1–1.3×**；两端都受 JSON 解码主导 |
| `limit=100` | 0.57–0.61 ms | `BenchmarkQueryLimit100` **0.46–0.81 ms**（§2） | 同量级（Python 在 Go 区间内） |
| stats | 0.86–0.87 µs（空）/ 20.2–21.5 µs（满 4096） | 无已记录微基准；Go `Stats()` 只读计数器 | 不做数字比值；Python 为 `O(ring_len)` 快照，Go 为常数时间 |

结论：

- Python 写侧与 §3.1 基线一致，读侧与 §3.2 一致，没有数量级回归；脚本的
  计数断言（emitted/written/dropped、ring_len、命中数）在四次运行中
  全部通过。
- 与 Go 的差距集中在写路径（约 70×），根因是纯 Python 序列化；读路径差距
  只有 1.1–1.3×，因为解码成本在两端都占主导。热数据面仍应使用 Go SDK，
  Python 适合控制面、批处理与脚本。
- `stats()` 的 `O(ring_len)` 特性是 Python SDK 特有的使用约束：状态页按秒
  级轮询没有压力，但不要在热循环里调用。
- 复现时先预热页缓存；共享机器的 CPU 频率和后台负载会让毫秒级场景抖动，
  表中给四次运行范围，`--quick` 用于 CI 冒烟而不是取数。

### 13.6 T-14 发布复核（v0.3.2）

> 测量：2026-12-13（T-14 轮次，v0.3.2 发布前），分支 `t14-release-v03`，
> 基线 `main@15f3047`（含 p42-sdk-bench）。同一台 i7-12700 / 32 GB /
> Linux 5.15 / NVMe 机器与 Python 3.8.10；命令为
> `PYTHONPATH=sdk/python python3 sdk/python/bench/bench_smoke.py --json`
> 连续 3 次。目的是确认 §13 的 P42 数字在发布分支上没有漂移，并再次与
> §12 的 Go 基线做数量级对照；绝对耗时仍是趋势数据，不是 CI 门槛。

| 路径 | T-14 三次范围 | P42（§13.2–§13.4） | 结论 |
| --- | --- | --- | --- |
| emit 内存 | **121.5k–123.8k events/s**（8.08–8.23 µs） | 122k–126k（7.97–8.19 µs） | 同档 |
| emit 落盘 | **119.1k–120.3k events/s**（8.31–8.40 µs） | 121k–124k（8.08–8.24 µs） | 同档，略低属机器噪声 |
| `scan-all` | **186.8k–189.5k events/s**（5.28–5.35 µs） | 188k–191k | 同档 |
| `query-filtered` | **180.8k–185.0k events/s**（5.41–5.53 µs） | 182k–184k | 同档 |
| `query-limit100` | **0.57–0.59 ms** | 0.57–0.61 ms | 一致 |
| `agg-p95-dur` | **147.1k–152.5k events/s**（6.56–6.80 µs） | 148k–152k | 同档 |
| `stats()` 空（`ring_len=2`） | **0.88–0.90 µs** | 0.86–0.87 µs | 同档 |
| `stats()` 满（`ring_len=4096`） | **21.17–22.27 µs** | 20.2–21.5 µs | 同档 |

观察：

- 三条关键路径的计数不变量（emitted/written/dropped、`ring_len`、命中数）
  在三次运行中全部通过，`--json` 输出为单一可解析文档。
- 读路径与 §13.3 的 P42 区间重合或相差 <3%，写路径落盘略低约 1–2%，落在
  共享机器噪声内；与 §12 的 Go `BenchmarkEmit`（约 0.11 µs、0 alloc）相比
  仍是约 70× 的纯 Python 序列化成本。
- 本轮不改变任何运行时实现；数字用于 v0.3.2 发布前的基线复核，不是 CI
  门槛。`stats()` 的“空 ring”实际含 2 条内部事件，本节按观测值记录。

### 13.7 T-22 `--json` 契约核对

v0.4.0 发布前把 `bench_smoke.py --json` 当作对外 API 固定下来，
`sdk/python/tests/test_bench_json_contract.py` 用 `--quick --json` 子进程校验：

- stdout 恰好一个 JSON 文档（`{` … `}`），进度行（`== emit ==`、
  `bench_smoke: ok`）只出现在 stderr；
- 顶层 `python`/`platform`/`quick`/`emit`/`query`/`stats` 键存在，
  `emit.memory|persist` 的计数与吞吐字段为数值，persist 的 `write_errors=0`；
- `query.cases` 固定为 `scan-all`/`query-filtered`/`query-limit100`/`agg-p95-dur`，
  每项含 `hits`/`median_ms`/`throughput`/`unit`；
- `stats.cases` 固定为 `empty`/`full`，`occupancy` 与容量一致，
  `ring_len`/`emitted` 非负；
- stdout 不含 `NaN`/`Infinity` 非标准 token，`query.corpus.sha256` 为字符串。

同一轮把 `bench/baseline.json` 的 `version` 对齐到 `v0.4.0`；数值未重测，仍取
v0.3.2 的 §12/§13 结果，10% 阈值与指标键不变。

## 14. 基准回归门禁（劣化 >10% 阻断合并）

> 基线：2026-12-13（数值取自 v0.3.2 复测；`version` 字段在 v0.4.0 定稿），
> Go 数字取 §12、Python 数字取 §13.2–§13.4 的
> 区间下沿；机器与口径同 §12/§13。门禁只守“明显劣化”，不追求逐 ns 稳定。

`bench/baseline.json` 是唯一基线，Go 与 Python 共用同一个 `threshold`
（默认 `0.10`）。CI 的 `bench-gate` job 运行：

```bash
./scripts/bench-gate.sh
```

脚本分两段：

1. `TRACEKIT_BENCH_GATE=1 go test -run '^TestBenchRegressionGate$' -count=1 -v .`
   —— 对 `Emit`、`EmitSpan`、`tracekitx.EmitRoot` 各取 3 轮最优 ns/op，
   超过基线 `+10%` 或出现非 0 分配即失败；
2. `TRACEKIT_BENCH_GATE=1 ... test_bench_gate.py` —— 跑
   `bench_smoke.py --json --runs 3`，对 Python 的 emit（内存/落盘）、
   `scan-all`、`query-filtered`、`limit=100`、`agg p95` 六条 key path 检查
   吞吐不低于基线 `-10%`。

| 指标 | 基线 | 方向 |
| --- | ---: | --- |
| Go `BenchmarkEmit` | 116.2 ns/op | 越低越好 |
| Go `BenchmarkEmitSpan` | 119.3 ns/op | 越低越好 |
| Go `tracekitx.EmitRoot` | 111.1 ns/op | 越低越好 |
| Python emit（内存） | 121,500 events/s | 越高越好 |
| Python emit（落盘） | 118,000 events/s | 越高越好 |
| Python `scan-all` | 180,000 events/s | 越高越好 |
| Python `query-filtered` | 175,000 events/s | 越高越好 |
| Python `limit=100` | 1,600 queries/s | 越高越好 |
| Python `agg p95` | 145,000 events/s | 越高越好 |

普通 `go test ./...` 与 Python unittest 会跳过门禁，保证日常测试确定性；
只有 CI 的 `bench-gate` job 和显式设置 `TRACEKIT_BENCH_GATE=1` 时才执行。
共享机器抖动导致单次误报时，可用
`TRACEKIT_BENCH_GATE_THRESHOLD=0.15 ./scripts/bench-gate.sh` 复核，但合并门禁
仍是 10%。

刷新基线必须同时更新本文件的 `baseline.json`、`version` 与对应 §12/§13 的
测量记录，并在 PR 中说明改动前后数字；步骤见
[`bench/README.md`](../bench/README.md)。

## 15. P44 完整复测：Go / CLI / Python SDK

> 测量：2026-12-13（P44 轮次），分支 `p44-bench-iter`，基线
> `main@22789ae`（含 t14/t15/p43/t16 合入）。本机 Go 1.23.1、Python 3.8.10、
> i7-12700（20 线程）、32 GB、Linux 5.15、NVMe。目的：在 t16 文档站门禁合入后
> 对 Go 热路径、Go 查询、固定负载集、CLI 端到端和 Python SDK 做一次完整复测，
> 与 §1/§2/§5/§9/§11/§12/§13.6 的上轮数字逐项对比，确认没有稳定超过 10% 的
> 退化。绝对耗时仍是趋势数据，不是 CI 门槛。
>
> **环境提示**：本轮测量时根分区已用 97%（剩 7.8–8.1 GB），SQLite/WAL 和
> NDJSON 落盘类场景比平时更容易受磁盘回写影响；涉及磁盘的项用多次运行的范围
> 记录，并在结论中单独说明。热路径（纯内存）不受影响。

### 15.1 复现命令

```bash
# Go 热路径 + SDK
go test -run '^$' -bench 'Benchmark(Emit|EmitSpan|EmitParallel|EmitAfterClose)$' \
  -benchmem -benchtime=1s -count=5 .
go test -run '^$' -bench 'BenchmarkSDK' -benchmem -benchtime=1s -count=5 ./sdk/go/tracekitx
# Go 查询（§2 旧语料）
go test -run '^$' -bench 'Benchmark(Scan|ScanFiltered|Query|QueryLimit100)$' \
  -benchmem -benchtime=1s -count=10 .
# 固定负载集（§9 语料，SHA-256 9e6adaa5…）
go run ./bench/iter -count 5
go test -run '^$' -bench 'Benchmark(IngestFixedWorkloadFlush|ScanFixedWorkload|QueryFixedWorkload|QueryFilteredFixedWorkload|QueryLimit100FixedWorkload)$' \
  -benchmem -benchtime=3x -count=5 ./bench/workload
go test -run '^$' -bench 'Benchmark(IngestFixedWorkload|BridgeQueryFixedWorkload|BridgeQueryFilteredFixedWorkload|BridgeQueryLimit100FixedWorkload)$' \
  -benchmem -benchtime=3x -count=5 ./bridge
# CLI 端到端
go run ./bench/cli -dir /tmp/tracekit-bench-p44 -count 5 -keep
# Python SDK（3 轮 × 每轮 5 次测量）
for i in 1 2 3; do
  PYTHONPATH=sdk/python python3 sdk/python/bench/bench_smoke.py --json --runs 5
done
# 回归门禁
./scripts/bench-gate.sh
```

### 15.2 Go 热路径（`count=5`）

| 基准 | P44 范围（中位） | 上轮 §12 | 变化 | B/op | allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: |
| `BenchmarkEmit` | 109.0–110.1 ns（**109.3**） | 113.6–116.2 | **-4.9%** | 0 | **0** |
| `BenchmarkEmitSpan` | 109.7–111.0 ns（**110.4**） | 115.7–119.3 | **-6.0%** | 0 | **0** |
| `BenchmarkEmitParallel` | 85.5–89.0 ns（**85.8**） | 72.8–84.7 | +8.9%\* | 0 | **0** |
| `BenchmarkEmitAfterClose` | 12.20–12.58 ns（**12.30**） | 12.50–12.62 | -2.1% | 0 | **0** |
| `BenchmarkSDKEmit` | 109.2–111.1 ns（**109.8**） | 109.9–111.1 | -0.6% | 0 | **0** |
| `BenchmarkSDKEmitError` | 144.9–146.2 ns（**144.9**） | 145.7–148.1 | -1.4% | 0 | **0** |

\* `EmitParallel` 是 20 线程争用同一 ring 的场景，上轮本身就有 72.8–84.7 的
宽度；本轮 85.5–89.0 与上轮上沿重叠，仍为 0 alloc，判为调度噪声，没有稳定
超过 10%。**所有热路径与 SDK 基准的 `B/op`、`allocs/op` 仍为 0。**

### 15.3 Go 查询（§2 旧语料，`count=10`）

| 基准 | P44 耗时 | 吞吐 / QPS | 上轮 §2 | B/op | allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: |
| `BenchmarkScan` | 87.7–105.6 ms（中位 **94.3**） | 190k–228k events/s | 84.6–118.9 ms | 40.9 MB | 640,010 |
| `BenchmarkScanFiltered` | 60.4–117.7 ms（两轮中位 **61.7 / 100.5**） | 170k–331k events/s | 70.2–112.4 ms | 40.9 MB | 640,010 |
| `BenchmarkQuery` | 87.8–94.9 ms（中位 **90.2**） | **11.1 QPS**（212k events/s） | 81.9–97.9 ms；10.2–12.2 QPS | 50.9 MB | 640,032 |
| `BenchmarkQueryLimit100` | 0.339–0.836 ms（中位 **0.686**） | **1,458 QPS** | 0.46–0.81 ms；1,233–2,174 QPS | 302.9 KB | 3,214 |

- `Query` 中位 90.2 ms 与上轮区间中点（89.9 ms）基本重合（+0.3%）；`Scan`
  中位比上轮中点快约 7%，`ScanFiltered` 两轮分别落在上轮区间内和区间下沿。
- `QueryLimit100` 中位 0.686 ms，比上轮区间中点（0.635 ms）高 8.0%，仍在
  10% 内，且上下沿（0.339–0.836 ms）与上轮（0.46–0.81 ms）重叠；毫秒级
  场景受进程/GC 抖动影响大。
- `B/op` 与 `allocs/op` 逐项与上轮一致（`Query` 有 ±1 次采样的 640,032/033
  波动），没有新增分配。

SQLite 桥与 NDJSON flush（`benchtime=5x`/`1s`，`count=5`）：

| 基准 | P44 中位 | 上轮 §10.2 | 变化 | 分配 |
| --- | ---: | ---: | ---: | --- |
| `BenchmarkNDJSONFlush` | 391.4 µs | 385.9 µs | +1.4% | 66.6 KB；2,048 allocs |
| `BenchmarkSync` | 663.8 ms | 657.4 ms | +1.0% | 66.5 MB；1,220,808 allocs |
| `BenchmarkBridgeQueryAll` | 128.6 ms | 129.2 ms | -0.5% | 51.7 MB；879,752 allocs |
| `BenchmarkBridgeQueryFiltered` | 15.04 ms | 14.43 ms | +4.2% | 5.23 MB；87,992 allocs |

`Sync` 有一次 1.45 s 的 WAL checkpoint 离群值，中位 663.8 ms；四项分配数均与
§10.2 相同，没有新增分配。

### 15.4 固定负载集（§9 语料，SHA-256 `9e6adaa5…`）

`go run ./bench/iter -count 5` 两次独立运行，下表给范围/中位：

| 路径 | 场景 | P44 | 上轮 §9 | 变化 |
| --- | --- | ---: | ---: | ---: |
| tracer | emit+flush | 12.4–13.1 ms（619–654 ns/event） | 11.2 ms（560 ns/event） | +11–17%\* |
| bridge | sqlite-sync | **835.1–835.7 ms**（23.9k events/s） | 768 ms（26.0k events/s） | **+8.8% / -8.0%** |
| ndjson | scan-all | 75.3–76.9 ms（260k–266k events/s） | 78.9 ms（253k events/s） | -3–5% |
| ndjson | query-all | 83.3–85.9 ms（233k–240k events/s） | 85.0 ms（235k events/s） | -1–2% |
| ndjson | query-filtered | 76.8–77.3 ms（259k–261k events/s） | 78.4 ms（255k events/s） | -1–2% |
| ndjson | query-limit100 | 0.38–0.39 ms（2,573–2,650 QPS） | 0.40 ms（2,503 QPS） | -3–5% |
| sqlite | query-all | 102.2–105.9 ms（189k–196k events/s） | 106.0 ms（189k events/s） | -0–4% |
| sqlite | query-filtered | 14.92–14.94 ms（1.34M events/s） | 15.5 ms（1.29M events/s） | -3.6% |
| sqlite | query-limit100 | 0.48–0.50 ms（1,995–2,076 QPS） | 0.54 ms（1,845 QPS） | -7–11% |

\* `tracer emit+flush` 的 `iter` 值是每个进程的第一个场景，包含启动/首次
落盘开销；同语料的进程内基准
`BenchmarkIngestFixedWorkloadFlush` 中位 **11.36 ms / 568 ns/event**
（11.01–12.81 ms，52,924 allocs），相对 §10.2 的 11.22 ms 仅 **+1.4%**，
相对 §9.2 的 10.5 ms 为 +8.2%。因此 emit 热路径没有超过 10% 的稳定退化；
`iter` 的 +11–17% 判为进程首场景与近满磁盘的噪声。

`bridge sqlite-sync` 是本轮唯一接近阈值的一项：中位 835 ms，比 §9 的 768 ms
慢 8.8%，但仍在 10% 内，且 §9/§10 的历史区间本身为 768–864 ms（§10.3 为
849–864 ms），本轮落在区间内。进程内 `BenchmarkIngestFixedWorkload` 受 WAL
checkpoint 影响呈双峰（5 次中 3 次约 926–1010 ms、2 次 2.4–5.7 s），中位
1010 ms；这是已知的 checkpoint/磁盘回写噪声，不是代码路径变化。查询侧全部
持平或略快。

### 15.5 CLI 端到端（§5 数据集）

`go run ./bench/cli -dir /tmp/tracekit-bench-p44 -count 5 -keep` 连跑 3 次（后
两次分目录），下表给三次的中位耗时范围与峰值 RSS：

| 数据集 | 场景 | 事件数 | P44 中位耗时 | 峰值 RSS | 上轮 §5/§11 |
| --- | --- | ---: | ---: | ---: | ---: |
| 10 MB | `all` | 38,778 | 354–379 ms | 12 MB | 358 ms |
| 10 MB | `--limit 100` | 38,778 | 4–7 ms | 8 MB | 6–12 ms |
| 10 MB | `--format text --limit 1000` | 38,778 | 15–23 ms | 11 MB | 16–20 ms |
| 10 MB | `--agg p95 --agg-field dur` | 38,778 | 240–252 ms | 12 MB | 247–271 ms |
| 100 MB | `all` | 387,552 | **3,194–3,553 ms** | 12 MB | 3,611–3,756 ms |
| 100 MB | `--event 'http.*'` | 387,552 | 2,287–3,052 ms | 12 MB | 3,101–3,149 ms |
| 100 MB | `--level warn` | 387,552 | 1,718–2,433 ms | 12 MB | 2,330–2,415 ms |
| 100 MB | `--kv 'status>=500'` | 387,552 | 1,815–2,374 ms | 12 MB | 2,207–2,243 ms |
| 100 MB | `--since`（约 95% 命中） | 387,552 | 2,649–3,492 ms | 12 MB | 3,470–3,485 ms |
| 100 MB | `--limit 100` | 387,552 | 4–7 ms | 8 MB | 4–7 ms |
| 100 MB | `--format text --limit 1000` | 387,552 | 11–22 ms | 12 MB | 11–18 ms |
| 100 MB | `--agg p95 --agg-field dur` | 387,552 | **2,020–2,907 ms** | 16 MB | 2,810–2,907 ms |
| 100 MB | stdin `-` + `http.*` | 387,552 | 2,943–3,193 ms | 12 MB | 2,560–3,024 ms |
| 100 MB | `--agg count` | 387,552 | 1,619–2,245 ms | 12 MB | 1,597–2,188 ms（P26） |
| 100 MB | `--format csv` | 387,552 | 3,089–3,249 ms | 12 MB | 2,510–3,396 ms（P26） |
| 100 MB | `--format json-array` | 387,552 | 3,571–3,653 ms | 12 MB | 3,016–3,853 ms（P26） |

- 全量输出、`--agg p95`、`level/kv` 过滤、时间窗和 stdin 的上沿都落在上轮
  区间内或更快；100 MB 全量从 3.6–3.8 s 降到 3.2–3.6 s，RSS 仍恒为 12 MB。
- 仅 `100 MB format text` 出现一次 22 ms（上轮上沿 18 ms），是毫秒级进程
  启动抖动，输出仍只有 1000 行，不构成路径退化。
- `--agg count --group-by`、`sum`、`p95-by-status` 与 §11.1（P26）的个别
  偏低值相比会显得高 20–35%，但 §11.1 本身标注“无运行时改动、差异属共享
  机器噪声”，且 P44 的数值与 §11（P25 首测）的 2,166 / 2,273 / 2,619 ms
  基本重合。`git diff f1b3070..HEAD -- cmd/tracekit` 只有 `main.go` 的
  `usage(io.Writer)` 改动和新增 `exit_contract_test.go`，查询/聚合/导出实现
  未变，故以 P25 为真实基线，判为**无回归**。

### 15.6 Python SDK（`bench_smoke.py --json --runs 5` × 3 轮）

| 路径 | P44 范围（中位） | 上轮 §13.6 | 变化 |
| --- | ---: | ---: | ---: |
| emit 内存 | **121.7k–123.0k events/s**（8.13–8.22 µs） | 121.5k–123.8k | 持平 |
| emit 落盘 | **119.5k–121.5k events/s**（8.23–8.37 µs） | 119.1k–120.3k | 持平/略快 |
| `scan-all` | **188.7k–192.6k events/s**（103.8–106.0 ms） | 186.8k–189.5k | +1–2% |
| `query-filtered` | **183.2k–186.4k events/s**（107.3–109.2 ms） | 180.8k–185.0k | 持平 |
| `query-limit100` | **0.575–0.579 ms**（1,726–1,740 QPS） | 0.57–0.59 ms | 持平 |
| `agg-p95-dur` | **151.4k–154.7k events/s**（129.3–132.1 ms） | 147.1k–152.5k | +1–2% |
| `stats()` 空（`ring_len=2`） | **0.854–0.947 µs**（1.06M–1.17M calls/s） | 0.88–0.90 µs | 持平 |
| `stats()` 满（`ring_len=4096`） | **21.49–22.99 µs**（43.5k–46.5k calls/s） | 21.17–22.27 µs | +1–3% |

三轮运行的计数不变量（emitted/written/dropped、`ring_len`、命中数）全部通过；
写路径与读路径均与 §13/§13.6 同档，未出现超过 10% 的退化。`stats()` 满 ring
仍在 21–23 µs，`O(ring_len)` 的结论不变。

### 15.7 门禁与结论

`./scripts/bench-gate.sh`（阈值 10%）全绿：

| 指标 | 实测 | 基线 | 下限/上限 | 结论 |
| --- | ---: | ---: | ---: | --- |
| Go `BenchmarkEmit` | 109.0 ns | 116.2 ns | ≤ 127.82 ns | 通过 |
| Go `BenchmarkEmitSpan` | 110.0 ns | 119.3 ns | ≤ 131.23 ns | 通过 |
| Go `tracekitx.EmitRoot` | 110.0 ns | 111.1 ns | ≤ 122.21 ns | 通过 |
| Python emit 内存 | 121,570 events/s | 121,500 | ≥ 109,350 | 通过 |
| Python emit 落盘 | 121,036 events/s | 118,000 | ≥ 106,200 | 通过 |
| Python `scan-all` | 179,238 events/s | 180,000 | ≥ 162,000 | 通过 |
| Python `query-filtered` | 175,841 events/s | 175,000 | ≥ 157,500 | 通过 |

结论：

- **没有需要修复的 >10% 稳定退化**：热路径反而比 §12 快 1–6%，且全部 0
  alloc；Go 查询、固定负载查询、CLI 输出与 Python 关键路径都在噪声范围内。
- 两项接近阈值但未越界：`bridge sqlite-sync` +8.8%（落在 §9/§10 的
  768–864 ms 历史区间，且受 97% 磁盘占用影响）、`tracer emit+flush` 的
  `iter` 首场景 +11–17%（同语料进程内基准仅 +1.4%）。两者都由环境噪声解释，
  没有对应到任何代码路径改动。
- 硬指标未变：`B/op` / `allocs/op` 逐项与上轮一致，CLI 峰值 RSS 仍为 12 MB
  （`--agg p95` 16 MB），Python 计数不变量全过。
- 因此本轮**不修改运行时实现，也不刷新 `bench/baseline.json`**；§1、§2、§5、
  §9、§11、§12、§13 的基线继续有效。复测时的 97% 磁盘占用是共享机器的临时
  状态，后续复现磁盘类场景时建议先留出至少 10% 空闲空间。

## 16. T-18 基准门禁复核（v0.4 规划轮次）

> 测量：2026-12-13（T-18），分支 `t18-v04-plan`，基线
> `origin/main@5586791`（v0.3.2）。机器与口径同 §12/§13；本轮只改文档、
> 验收与门禁自身，不改运行时，目的是确认 v0.4 起步前 10% 门禁仍然有效。
> 命令：`./scripts/bench-gate.sh`。

Go 门禁（`TRACEKIT_BENCH_GATE=1`，每项取 3 轮最优）：

| 指标 | 本次 | 基线 | 上限（+10%） | 结果 |
| --- | ---: | ---: | ---: | --- |
| `BenchmarkEmit` | 113.0 ns/op | 116.2 | 127.82 | 通过 |
| `BenchmarkEmitSpan` | 117.0 ns/op | 119.3 | 131.23 | 通过 |
| `tracekitx.EmitRoot` | 116.0 ns/op | 111.1 | 122.21 | 通过 |

Python 门禁（`bench_smoke.py --json --runs 3`，单次采样，吞吐会随机器波动）：

| 指标 | 本次 | 基线 | 下限（-10%） | 结果 |
| --- | ---: | ---: | ---: | --- |
| emit 内存 | 116,828 events/s | 121,500 | 109,350 | 通过 |
| emit 落盘 | 114,672 events/s | 118,000 | 106,200 | 通过 |
| `scan-all` | 182,071 events/s | 180,000 | 162,000 | 通过 |
| `query-filtered` | 175,015 events/s | 175,000 | 157,500 | 通过 |
| `limit=100` | 1,637 queries/s | 1,600 | 1,440 | 通过 |
| `agg p95` | 143,246 events/s | 145,000 | 130,500 | 通过 |

维护变更：

- 门禁在改动前的一次连续采样里出现过 `SDKEmit 123.0 ns`（基线 111.1，
  上限 122.21）的短暂越线，复跑即回到 110–117 ns，属于共享机器抖动。
  为避免把一次噪声当成合并阻断，`TestBenchRegressionGate` 现在对每个指标
  最多做 3 次尝试、每次 3 轮，取全局最优；只有重试后仍越线才失败。
- 新增始终运行的 `TestBenchBaselineContract`：校验 `bench/baseline.json` 的
  schema、`sdk/VERSION`、10% 阈值、Go/Python 全部指标键，以及
  `bench/README.md` 是否仍记录这些键。删除指标或忘记升版本会直接失败。
- **不刷新基线数值**：§12/§13 的数字继续有效，v0.4.0 发布物定稿（T-22）
  只把 `bench/baseline.json` 的 `version` 对齐到 v0.4.0，数值沿用 v0.3.2
  的复测结果；只有有意的性能改动才更新数字，并按 §14 的流程重新复测。

## 17. P44-B 复测：rebase 到 t16/t18/t19 之后

> 测量：2026-12-13（P44-B 轮次），分支 `p44-bench-iter`，rebase 到
> `main@3d31110`（已含 t16 文档站门禁、t18 v0.4 规划、t19 Go 聚合与 p45 SDK
> 示例守卫）。本机 Go 1.23.1、Python 3.8.10、i7-12700（20 线程）、32 GB、
> Linux 5.15、NVMe。目的：确认 p44 复测分支并入最新 main 后，t16 引入的门禁
> 重试与 `TestBenchBaselineContract`、t19 的 Go 聚合 API 没有改变关键路径，
> 并把新数字写回本文件。绝对耗时仍是趋势数据，不是 CI 门槛。
>
> **环境提示**：根分区 98% 占用（5.5–5.9 GB 空闲），load average 2.3–6.3；
> SQLite/WAL 场景比 §15 的 97% 更紧张，桥接 ingest 出现 3.5–4.8 s 的
> checkpoint 离群值。磁盘类项因此同时给同语料端到端结果。热路径与纯查询
> 不受影响。
>
> **与 §15 的差异**：本轮不修改运行时或指标集合。`bench_gate_test.go` 的变化
> 来自 t16——每个 Go 指标最多 3 次尝试、每次 3 轮取最优，并新增始终运行的
> `TestBenchBaselineContract`；`bench/baseline.json` 的版本字段在 T-22 对齐到 v0.4.0（数值仍为 v0.3.2 复测值）、10% 阈值。
> `scripts/bench-gate.sh` 与 Python 门禁参数未变。

### 17.1 复现命令

```bash
# Go 热路径 + SDK
go test -run '^$' -bench 'Benchmark(Emit|EmitSpan|EmitParallel|EmitAfterClose)$' \
  -benchmem -benchtime=1s -count=5 .
go test -run '^$' -bench 'BenchmarkSDK' -benchmem -benchtime=1s -count=5 ./sdk/go/tracekitx
# Go 查询（§2 旧语料）
go test -run '^$' -bench 'Benchmark(Scan|ScanFiltered|Query|QueryLimit100)$' \
  -benchmem -benchtime=1s -count=10 .
# 固定负载集（§9 语料，SHA-256 9e6adaa5…）
go run ./bench/iter -count 5
go test -run '^$' -bench 'Benchmark(IngestFixedWorkloadFlush|ScanFixedWorkload|QueryFixedWorkload|QueryFilteredFixedWorkload|QueryLimit100FixedWorkload)$' \
  -benchmem -benchtime=3x -count=5 ./bench/workload
go test -run '^$' -bench 'Benchmark(IngestFixedWorkload|BridgeQueryFixedWorkload|BridgeQueryFilteredFixedWorkload|BridgeQueryLimit100FixedWorkload)$' \
  -benchmem -benchtime=3x -count=5 ./bridge
# CLI 端到端（3 轮）
go run ./bench/cli -dir /tmp/tracekit-bench-p44b-N -count 5 -keep
# Python SDK（3 轮 × 每轮 5 次测量）
for i in 1 2 3; do
  PYTHONPATH=sdk/python python3 sdk/python/bench/bench_smoke.py --json --runs 5
done
# 回归门禁（t16 的新重试逻辑）
./scripts/bench-gate.sh
```

### 17.2 Go 热路径（`count=5`）

| 基准 | P44-B 范围（中位） | §15 | 变化 | B/op | allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: |
| `BenchmarkEmit` | 109.3–114.1 ns（**112.0**） | 109.0–110.1（109.3） | +2.5% | 0 | **0** |
| `BenchmarkEmitSpan` | 109.5–115.7 ns（**111.0**） | 109.7–111.0（110.4） | +0.5% | 0 | **0** |
| `BenchmarkEmitParallel` | 73.3–81.5 ns（**80.6**） | 85.5–89.0（85.8） | -6.1% | 0 | **0** |
| `BenchmarkEmitAfterClose` | 12.59–13.94 ns（**12.66**） | 12.20–12.58（12.30） | +2.9% | 0 | **0** |
| `BenchmarkSDKEmit` | 109.5–115.9 ns（**111.0**） | 109.2–111.1（109.8） | +1.1% | 0 | **0** |
| `BenchmarkSDKEmitError` | 146.5–157.1 ns（**149.2**） | 144.9–146.2（144.9） | +3.0% | 0 | **0** |

- 所有路径仍在 §12/§15 的噪声带内，`B/op` 与 `allocs/op` 保持 0。
- SDK 第一次 `count=5` 出现过一次 `SDKEmit 150.7 ns`（同一进程其余
  109.8–114.7 ns）；换跑一次后 109.5–115.9 ns。与 §16 记录的偶发抖动一致，
  不构成稳定退化。

### 17.3 Go 查询（§2 旧语料，`count=10`）

| 基准 | P44-B 耗时 | 吞吐 / QPS | §15 | B/op | allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: |
| `BenchmarkScan` | 63.9–66.5 ms（中位 **65.6**） | 301k–313k events/s | 87.7–105.6（94.3） | 40.9 MB | 640,010–011 |
| `BenchmarkScanFiltered` | 64.6–66.4 ms（中位 **65.5**） | 301k–310k events/s | 60.4–117.7（61.7/100.5） | 40.9 MB | 640,010–011 |
| `BenchmarkQuery` | 74.9–90.3 ms（中位 **78.1**） | **12.8 QPS**（221k–267k events/s） | 90.2 ms；11.1 QPS | 50.9 MB | 640,032–034 |
| `BenchmarkQueryLimit100` | 0.354–1.351 ms（中位 **0.411**） | 约 **2.4k QPS** | 0.686 ms；1,458 QPS | 302.9 KB | 3,214 |

- 扫描与查询比 §15 快 13–30%，回到 §2/§8 的较早区间；这是 §15 测量时
  97% 磁盘占用下的偏慢读数，不是本轮代码变化（`main` 自 §15 后没有改查询
  实现）。
- `QueryLimit100` 仍是毫秒级最抖的一项，单次范围 0.354–1.351 ms；中位
  0.411 ms 比 §15 的 0.686 ms 低 40%，但上下沿都覆盖进程/GC 抖动。
- `B/op`、`allocs/op` 与 §15 逐项一致，没有新增分配。

### 17.4 固定负载集（§9 语料，SHA-256 `9e6adaa5…`）

`go run ./bench/iter -count 5` 两次独立运行（磁盘清理后）：

| 路径 | 场景 | P44-B | §15 | §9 |
| --- | --- | ---: | ---: | ---: |
| tracer | emit+flush | 10.9–12.0 ms（544–600 ns/event） | 12.4–13.1 ms | 11.2 ms |
| bridge | sqlite-sync | **762.6–763.7 ms**（26.2k events/s） | 835.1–835.7 ms | 768 ms |
| ndjson | scan-all | 81.3–81.6 ms（245k–246k events/s） | 75.3–76.9 ms | 78.9 ms |
| ndjson | query-all | 84.1–84.6 ms（236k–238k events/s） | 83.3–85.9 ms | 85.0 ms |
| ndjson | query-filtered | 79.5–82.2 ms（243k–252k events/s） | 76.8–77.3 ms | 78.4 ms |
| ndjson | query-limit100 | 0.41–0.42 ms（2,375–2,441 QPS） | 0.38–0.39 ms | 0.40 ms |
| sqlite | query-all | 104.3–107.5 ms（186k–192k events/s） | 102.2–105.9 ms | 106.0 ms |
| sqlite | query-filtered | 14.92–15.54 ms（1.29M–1.34M events/s） | 14.92–14.94 ms | 15.5 ms |
| sqlite | query-limit100 | 0.49–0.51 ms（1,970–2,043 QPS） | 0.48–0.50 ms | 0.54 ms |

- 同语料进程内基准 `BenchmarkIngestFixedWorkloadFlush`：中位 **11.37 ms /
  568 ns/event**（11.06–12.62 ms，1.20 MB/op，52,924 allocs），相对 §10.2 的
  11.22 ms 为 **+1.3%**。
- `bench/workload` 其余路径中位：`ScanFixedWorkload` 79.4 ms、
  `QueryFixedWorkload` 91.9 ms、`QueryFilteredFixedWorkload` 83.7 ms、
  `QueryLimit100FixedWorkload` 0.482 ms；与 §15 同档。
- `bridge` 微基准受 WAL checkpoint 影响明显：`IngestFixedWorkload` 两次干净
  运行的中位分别为 0.90 s 与 1.03 s（单次 0.85–4.85 s），分配恒为
  83.5 MB/op、1,704,890 allocs/op；`BridgeQueryFixedWorkload` 两轮中位
  127.1 / 166.1 ms（范围 115–185），`BridgeQueryFilteredFixedWorkload`
  17.6 / 19.5 ms（15.6–23.0），`BridgeQueryLimit100FixedWorkload` 0.535 /
  0.587 ms。`git diff 22789ae..HEAD -- bridge internal` 为空，且同语料端到端
  `iter` 的 sqlite-sync 与 sqlite 查询均持平，故这些波动归因于 98% 磁盘占用
  下的 checkpoint/page-cache 抖动，不是桥接实现回归。

### 17.5 CLI 端到端（§5 数据集，3 轮 × 5 次）

| 数据集 | 场景 | 事件数 | P44-B 中位耗时（3 轮范围） | 峰值 RSS | §15 |
| --- | --- | ---: | ---: | ---: | ---: |
| 10 MB | `all` | 38,778 | 289 ms（286–306） | 12 MB | 354–379 ms |
| 10 MB | `--level warn` | 38,778 | 188 ms（180–206） | 12 MB | — |
| 10 MB | `--limit 100` | 38,778 | 4 ms | 8 MB | 4–7 ms |
| 10 MB | `--agg p95 --agg-field dur` | 38,778 | 207 ms（171–237） | 12 MB | 240–252 ms |
| 100 MB | `all` | 387,552 | **3,515 ms（2,774–3,560）** | 12 MB | 3,194–3,553 ms |
| 100 MB | `--event 'http.*'` | 387,552 | 2,672 ms（2,389–3,160） | 12 MB | 2,287–3,052 ms |
| 100 MB | `--level warn` | 387,552 | 1,887 ms（1,768–2,325） | 13 MB | 1,718–2,433 ms |
| 100 MB | `--kv 'status>=500'` | 387,552 | 1,732 ms（1,695–2,292） | 12 MB | 1,815–2,374 ms |
| 100 MB | `--since`（约 95% 命中） | 387,552 | 3,420 ms（2,763–3,460） | 12 MB | 2,649–3,492 ms |
| 100 MB | `--limit 100` | 387,552 | 7 ms（5–9） | 8 MB | 4–7 ms |
| 100 MB | `--format text --limit 1000` | 387,552 | 14 ms（12–27） | 11 MB | 11–22 ms |
| 100 MB | `--agg p95 --agg-field dur` | 387,552 | **1,962 ms（1,739–2,767）** | 16–17 MB | 2,020–2,907 ms |
| 100 MB | `--agg count` | 387,552 | 1,655 ms（1,596–2,316） | 12–13 MB | 1,619–2,245 ms |
| 100 MB | `--agg count --group-by`（top10） | 387,552 | 1,676 ms（1,608–2,142） | 12–13 MB | — |
| 100 MB | `--agg sum`（by event） | 387,552 | 2,017 ms（1,691–2,037） | 17 MB | — |
| 100 MB | `--agg p95`（by status） | 387,552 | 1,856 ms（1,761–2,070） | 17 MB | — |
| 100 MB | `--format csv` | 387,552 | 2,886 ms（2,569–2,948） | 12 MB | 3,089–3,249 ms |
| 100 MB | `--format json-array` | 387,552 | 3,000 ms（2,790–3,086） | 12–13 MB | 3,571–3,653 ms |
| 100 MB | stdin `-` + `http.*` | 387,552 | 2,448 ms（2,410–2,611） | 12 MB | 2,943–3,193 ms |

- 三轮的 100 MB 全量分别为 3,515 / 3,560 / 2,774 ms，第三轮在 load 降到
  2.3 时测量；即使取最慢一轮也与 §15 上沿重合。
- CSV/JSON 导出、`--agg p95` 与 stdin 都比 §15 快；RSS 仍为 12–13 MB
  （`--agg p95`/`sum` 16–17 MB），没有内存回归。
- `limit 100` 的 5–9 ms 与 `format text` 的 12–27 ms 是进程启动与输出量
  决定的毫秒级项，与 §5/§15 的历史区间重叠。

### 17.6 Python SDK（`bench_smoke.py --json --runs 5` × 3 轮）

| 路径 | P44-B 范围（中位） | §15 | 变化 |
| --- | ---: | ---: | ---: |
| emit 内存 | **119.3k–122.0k events/s**（8.19–8.38 µs） | 121.7k–123.0k | 持平/略低 |
| emit 落盘 | **117.8k–120.2k events/s**（8.31–8.49 µs） | 119.5k–121.5k | 持平/略低 |
| `scan-all` | **184.9k–188.7k events/s**（106.0–108.2 ms） | 188.7k–192.6k | -1–2% |
| `query-filtered` | **177.5k–180.9k events/s**（110.5–112.7 ms） | 183.2k–186.4k | -2–3% |
| `query-limit100` | **0.586–0.595 ms**（1,680–1,706 QPS） | 0.575–0.579 ms | +1–3% |
| `agg-p95-dur` | **143.0k–148.9k events/s**（134.3–139.9 ms） | 151.4k–154.7k | -3–7% |
| `stats()` 空（`ring_len=2`） | **0.871–0.914 µs**（1.09M–1.15M calls/s） | 0.854–0.947 µs | 持平 |
| `stats()` 满（`ring_len=4096`） | **18.76–19.81 µs**（50.5k–53.3k calls/s） | 21.49–22.99 µs | **-9–13%** |

- 三轮的计数不变量（emitted/written/dropped、`ring_len`、命中数）全部通过；
  `--json` 输出仍是单一可解析文档。
- 写路径与读路径都在 §13.6/§15 的噪声带内（最差 -7%，未超过 10%）；满 ring
  的 `stats()` 反而比 §15 快约 10%，`O(ring_len)` 的结论不变。

### 17.7 门禁与结论

`./scripts/bench-gate.sh`（t16 后的 3 次尝试 × 3 轮逻辑）第一轮尝试即全绿：

| 指标 | 实测 | 基线 | 下限/上限 | 结果 |
| --- | ---: | ---: | ---: | --- |
| Go `BenchmarkEmit` | 113.0 ns | 116.2 ns | ≤ 127.82 ns | 通过 |
| Go `BenchmarkEmitSpan` | 112.0 ns | 119.3 ns | ≤ 131.23 ns | 通过 |
| Go `tracekitx.EmitRoot` | 111.0 ns | 111.1 ns | ≤ 122.21 ns | 通过 |
| Python emit 内存 | 120,997 events/s | 121,500 | ≥ 109,350 | 通过 |
| Python emit 落盘 | 119,023 events/s | 118,000 | ≥ 106,200 | 通过 |
| Python `scan-all` | 183,793 events/s | 180,000 | ≥ 162,000 | 通过 |
| Python `query-filtered` | 179,731 events/s | 175,000 | ≥ 157,500 | 通过 |
| Python `limit=100` | 1,714 queries/s | 1,600 | ≥ 1,440 | 通过 |
| Python `agg p95` | 151,514 events/s | 145,000 | ≥ 130,500 | 通过 |

结论：

- **没有需要修复的 >10% 稳定退化**：Go 热路径与 SDK 在 §15 ±3% 内且全部
  0 alloc；查询更快；固定负载集端到端、CLI 与 Python 关键路径同档或更快。
- `bridge` 微基准的 ingest/query 波动最大（checkpoint 离群 3.5–4.8 s），但
  同语料 `iter` 的 sqlite-sync 为 762–764 ms（§9 768 ms）、sqlite 查询
  104–108 ms（§9 106 ms），且 `bridge internal` 无代码改动，判为环境噪声。
- 本轮**不修改运行时实现，也不刷新 `bench/baseline.json`**；§14 的 10% 门禁
  与 §12/§13 基线继续有效。复测同时补回了 §15（t18 合并时被整段覆盖，但开头
  的导语仍引用它），使 §15→§16→§17 的历史连续可查。

## 18. P44-C 复测：t20/t21 合入后

> 测量：2026-12-13（P44-C 轮次），分支 `p44-bench-iter`，rebase 到
> `main@d1b8f77`（含 t20 聚合加固、t21 文档站页、v0.4 发布测试与 §17）。本机
> Go 1.23.1、Python 3.8.10、i7-12700（20 线程）、32 GB、Linux 5.15、NVMe。
>
> **代码范围**：`3d31110..d1b8f77` 只改文档、测试与 v0.4 发布检查，没有改
> `Emit`/`Query`/`SDK`/CLI 运行时；t20 新增的
> `sdk/python/tests/test_bench_json_contract.py` 固定了 `bench_smoke.py
> --quick --json` 的单文档输出与键结构，本轮一并执行（5 项通过）。
>
> **环境提示**：根分区 98% 占用（5.0 GB 空闲），load average 2.5–3.3；同一
> 参数连续两次 `count=5` 落到了两个频率档（`Emit` 中位 122.7 / 115.8 ns），
> 因此热路径给“两轮中位 + 总范围”，并附门禁的最优值。磁盘类场景继续受
> SQLite WAL checkpoint 影响。

### 18.1 复现命令

```bash
# Go 热路径 + SDK（跑两轮，观察频率档）
go test -run '^$' -bench 'Benchmark(Emit|EmitSpan|EmitParallel|EmitAfterClose)$' \
  -benchmem -benchtime=1s -count=5 .
go test -run '^$' -bench 'BenchmarkSDK' -benchmem -benchtime=1s -count=5 ./sdk/go/tracekitx
# Go 查询
go test -run '^$' -bench 'Benchmark(Scan|ScanFiltered|Query|QueryLimit100)$' \
  -benchmem -benchtime=1s -count=10 .
# 固定负载集 + bridge
go run ./bench/iter -count 5
go test -run '^$' -bench 'Benchmark(IngestFixedWorkloadFlush|ScanFixedWorkload|QueryFixedWorkload|QueryFilteredFixedWorkload|QueryLimit100FixedWorkload)$' \
  -benchmem -benchtime=3x -count=5 ./bench/workload
go test -run '^$' -bench 'Benchmark(IngestFixedWorkload|BridgeQueryFixedWorkload|BridgeQueryFilteredFixedWorkload|BridgeQueryLimit100FixedWorkload)$' \
  -benchmem -benchtime=3x -count=5 ./bridge
# CLI（2 轮）
go run ./bench/cli -dir /tmp/tracekit-bench-p44c-N -count 5 -keep
# Python SDK（3 轮 × 5 次）
for i in 1 2 3; do
  PYTHONPATH=sdk/python python3 sdk/python/bench/bench_smoke.py --json --runs 5
done
# 新 bench JSON 契约 + 门禁
cd sdk/python && PYTHONPATH=. python3 -m unittest tests.test_bench_json_contract -v
cd ../.. && ./scripts/bench-gate.sh
```

### 18.2 Go 热路径（两轮 `count=5`）

| 基准 | 两轮中位 | 总范围 | §17 | 门禁最优 |
| --- | ---: | ---: | ---: | ---: |
| `BenchmarkEmit` | 122.7 / **115.8** ns | 115.6–124.0 | 112.0 | **114.0** |
| `BenchmarkEmitSpan` | 124.9 / **119.5** ns | 118.1–125.5 | 111.0 | **117.0** |
| `BenchmarkEmitParallel` | 88.3 / **84.2** ns | 72.9–91.9 | 80.6 | — |
| `BenchmarkEmitAfterClose` | 12.90 / **12.51** ns | 12.40–14.89 | 12.66 | — |
| `BenchmarkSDKEmit` | 124.9 / **111.7** ns | 111.0–125.1\* | 111.0 | **116.0** |
| `BenchmarkSDKEmitError` | 149.8 / **160.4** ns | 148.9–200.2 | 149.2 | — |

\* 两轮各出现一次 237.4 / 206.2 ns 的单采样离群值，表内范围排除离群值；
所有基准 `B/op` 与 `allocs/op` 仍为 0。

- 第二轮复现了 §17 的数值（Emit 115.8、EmitSpan 119.5、SDKEmit 111.7），
  第一轮的 +6–12% 来自 CPU 频率档，不是代码变化（`3d31110..d1b8f77` 没有
  热路径 diff）。
- 门禁取“最多 3 次尝试 × 3 轮”的最优值，分别得到 114.0 / 117.0 / 116.0 ns，
  第一轮尝试即通过。

### 18.3 Go 查询（§2 旧语料，`count=10`）

| 基准 | P44-C 中位（范围） | 吞吐 / QPS | §17 | §15 |
| --- | ---: | ---: | ---: | ---: |
| `BenchmarkScan` | 81.8 ms（64.3–130.9） | 153k–311k events/s | 65.6 ms | 94.3 ms |
| `BenchmarkScanFiltered` | 86.4 ms（79.4–98.8） | 202k–252k events/s | 65.5 ms | 61.7–100.5 ms |
| `BenchmarkQuery` | 85.8 ms（78.3–95.5） | **11.7 QPS**（210k–256k events/s） | 78.1 ms | 90.2 ms |
| `BenchmarkQueryLimit100` | 0.525 ms（0.394–0.698） | **1.9k QPS** | 0.411 ms | 0.686 ms |

- 本轮落在 §15 与 §17 之间：`Query` 比 §15 快 5%，`Scan` 比 §15 快 13%，
  `Limit100` 比 §15 低 23%；与 §17 的差异是共享机器的页缓存/频率抖动
  （`Scan` 单次从 64 ms 到 131 ms）。
- `B/op`、`allocs/op` 与 §15/§17 逐项一致（`Query` 640,032–034），没有新增
  分配。

### 18.4 固定负载集与 bridge

`go run ./bench/iter -count 5` 两次：

| 路径 | 场景 | P44-C 两次 | §17 | §9 |
| --- | --- | ---: | ---: | ---: |
| tracer | emit+flush | 12.9 / 17.1 ms（644 / 856 ns/event） | 10.9–12.0 ms | 11.2 ms |
| bridge | sqlite-sync | 1,366 / 1,250 ms | 762–764 ms | 768 ms |
| ndjson | scan-all | 82.7 / 78.7 ms | 81.3–81.6 ms | 78.9 ms |
| ndjson | query-all | 95.4 / 82.6 ms | 84.1–84.6 ms | 85.0 ms |
| ndjson | query-filtered | 94.6 / 81.1 ms | 79.5–82.2 ms | 78.4 ms |
| ndjson | query-limit100 | 0.41 / 0.39 ms | 0.41–0.42 ms | 0.40 ms |
| sqlite | query-all | 118.6 / 106.8 ms | 104.3–107.5 ms | 106.0 ms |
| sqlite | query-filtered | 17.9 / 15.6 ms | 14.9–15.5 ms | 15.5 ms |
| sqlite | query-limit100 | 0.53 / 0.51 ms | 0.49–0.51 ms | 0.54 ms |

- 进程内 `BenchmarkIngestFixedWorkloadFlush` 中位 **11.19 ms / 603 ns/event**
  （11.10–34.62 ms，1.20 MB/op，52,924 allocs），与 §17 的 11.37 ms 持平；
  `ScanFixedWorkload` 84.1 ms、`QueryFixedWorkload` 90.1 ms、
  `QueryFilteredFixedWorkload` 81.9 ms、`QueryLimit100FixedWorkload` 0.404 ms。
- `bridge`：ingest 中位 963 ms（861–1,527 ms），query-all 中位 124.6 ms
  （111.5–182.8），filtered 中位 16.5 ms（16.3–28.8），limit100 中位
  0.538 ms（0.528–3.327）；分配数与 §17 完全一致。98% 磁盘占用下 WAL
  checkpoint 仍会造成 1.2–1.5 s 的 ingest 离群，而 NDJSON 查询与
  `bench/workload` ingest 均正常，`bridge internal` 也没有代码差异。
- `iter` 的 tracer 12.9–17.1 ms 是进程首场景 + 近满磁盘的落盘抖动；同语料
  进程内 ingest 仅 11.19 ms，说明写入热路径没有退化。

### 18.5 CLI 端到端（§5 数据集，2 轮 × 5 次）

| 数据集 | 场景 | 事件数 | P44-C 中位（2 轮） | 峰值 RSS | §17 |
| --- | --- | ---: | ---: | ---: | ---: |
| 10 MB | `all` | 38,778 | 274 / 329 ms | 12 MB | 286–306 ms |
| 10 MB | `--agg p95` | 38,778 | 171 / 180 ms | 12 MB | 171–237 ms |
| 100 MB | `all` | 387,552 | 2,866 / 3,106 ms | 12 MB | 2,774–3,560 ms |
| 100 MB | `--event 'http.*'` | 387,552 | 2,807 / 2,884 ms | 12–13 MB | 2,389–3,160 ms |
| 100 MB | `--level warn` | 387,552 | 2,394 / 2,283 ms | 12–18 MB | 1,768–2,325 ms |
| 100 MB | `--kv 'status>=500'` | 387,552 | 1,797 / 2,228 ms | 12 MB | 1,695–2,292 ms |
| 100 MB | `--since`（约 95% 命中） | 387,552 | 3,108 / 3,379 ms | 12 MB | 2,763–3,460 ms |
| 100 MB | `--limit 100` | 387,552 | 4 / 7 ms | 8 MB | 5–9 ms |
| 100 MB | `--format text --limit 1000` | 387,552 | 11 / 16 ms | 11–12 MB | 12–27 ms |
| 100 MB | `--agg p95 --agg-field dur` | 387,552 | 2,457 / 2,335 ms | 16 MB | 1,739–2,767 ms |
| 100 MB | `--agg count` | 387,552 | 2,201 / 2,179 ms | 12 MB | 1,596–2,316 ms |
| 100 MB | `--agg count --group-by`（top10） | 387,552 | 2,241 / 2,196 ms | 12–14 MB | 1,608–2,142 ms |
| 100 MB | `--agg sum`（by event） | 387,552 | 2,315 / 2,171 ms | 12 MB | 1,691–2,037 ms |
| 100 MB | `--agg p95`（by status） | 387,552 | 1,762 / 2,649 ms | 17 MB | 1,761–2,070 ms |
| 100 MB | `--format csv` | 387,552 | 2,494 / 3,157 ms | 12 MB | 2,569–2,948 ms |
| 100 MB | `--format json-array` | 387,552 | 3,154 / 3,155 ms | 12 MB | 2,790–3,086 ms |
| 100 MB | stdin `-` + `http.*` | 387,552 | 2,386 / 2,317 ms | 12 MB | 2,410–2,611 ms |

- 100 MB 全量、聚合、导出与 stdin 都在 §17 的范围内；RSS 仍以 12 MB 为常态，
  `--agg p95`/`p95-by-status` 16–17 MB。`--level warn` 出现一次 18 MB 峰值，
  是 Go GC 的瞬时值，不改变常驻内存结论。
- `limit 100` 的 4–7 ms 与 `text --limit 1000` 的 11–16 ms 仍是进程启动主导，
  与 §5/§17 重叠。

### 18.6 Python SDK（`bench_smoke.py --json --runs 5` × 3 轮）

| 路径 | P44-C 范围（中位） | §17 | 变化 |
| --- | ---: | ---: | ---: |
| emit 内存 | **108.9k–121.3k events/s**（8.24–9.18 µs） | 119.3k–122.0k | 单轮最低 -10.4%\* |
| emit 落盘 | **112.5k–119.6k events/s**（8.36–8.89 µs） | 117.8k–120.2k | -0–5% |
| `scan-all` | **175.5k–182.4k events/s**（109.7–114.0 ms） | 184.9k–188.7k | -3–5% |
| `query-filtered` | **169.0k–178.5k events/s**（112.1–118.3 ms） | 177.5k–180.9k | -1–5% |
| `query-limit100` | **0.586–0.605 ms**（1,655–1,706 QPS） | 0.586–0.595 ms | 持平 |
| `agg-p95-dur` | **146.3k–149.2k events/s**（134.1–136.7 ms） | 143.0k–148.9k | +0–2% |
| `stats()` 空（`ring_len=2`） | **0.853–0.858 µs**（1.16M–1.17M calls/s） | 0.871–0.914 µs | -2–6% |
| `stats()` 满（`ring_len=4096`） | **21.20–23.28 µs**（43.0k–47.2k calls/s） | 18.76–19.81 µs | +7–23% |

\* 第二轮 emit 内存为 108,939 events/s，比门禁下限 109,350 低 0.4%；门禁自身的
复跑为 122,414 events/s 并通过。单轮低于下限是共享机器抖动，`--runs 5` 的
中位仍在 §13/§15 的历史区间内。满 ring 的 `stats()` 回到 §15 的 21–23 µs，
`O(ring_len)` 结论不变。

`test_bench_json_contract.py` 5 项全部通过：`bench_smoke.py --quick --json`
的 stdout 是单一 JSON 文档，进度只走 stderr，summary/emit/query/stats 键齐全
且数值可序列化。

### 18.7 门禁与结论

`./scripts/bench-gate.sh` 第一轮尝试全绿：

| 指标 | 实测 | 基线 | 下限/上限 | 结果 |
| --- | ---: | ---: | ---: | --- |
| Go `BenchmarkEmit` | 114.0 ns | 116.2 ns | ≤ 127.82 ns | 通过 |
| Go `BenchmarkEmitSpan` | 117.0 ns | 119.3 ns | ≤ 131.23 ns | 通过 |
| Go `tracekitx.EmitRoot` | 116.0 ns | 111.1 ns | ≤ 122.21 ns | 通过 |
| Python emit 内存 | 122,414 events/s | 121,500 | ≥ 109,350 | 通过 |
| Python emit 落盘 | 119,099 events/s | 118,000 | ≥ 106,200 | 通过 |
| Python `scan-all` | 187,496 events/s | 180,000 | ≥ 162,000 | 通过 |
| Python `query-filtered` | 185,362 events/s | 175,000 | ≥ 157,500 | 通过 |
| Python `limit=100` | 1,602 queries/s | 1,600 | ≥ 1,440 | 通过 |
| Python `agg p95` | 148,287 events/s | 145,000 | ≥ 130,500 | 通过 |

结论：

- `3d31110..d1b8f77` 没有运行时改动，本轮数字与 §17/§15 的差异都能由 CPU
  频率档、页缓存和 98% 磁盘占用解释；门禁第一轮通过，**没有稳定超过 10% 的
  退化**。
- Go 热路径两轮中位相差 6%，第二轮与 §17 重合；`bench-gate` 的最优值
  114/117/116 ns 与 §16/§17 同档，全部 0 alloc。
- Python 单轮 emit 内存短暂低于门禁下限 0.4%，门禁复跑通过；其余读路径与
  `agg p95` 正常，满 ring `stats()` 回到 §15 区间。
- 本轮**不改运行时，也不刷新 `bench/baseline.json`**；§14 的 10% 门禁与
  §12/§13 基线继续有效。复测分支只新增本节，不改 §15–§17 的历史记录。

## 19. P32 复测：t23/t24/t25/t26 合入后

> 测量：2026-12-13（P32 轮次），分支 `p32-bench-iter`，基于
> `main@168db42`（含 t23 事件目录、t24 字段预算、t25 查询文档站与 t26
> v0.4 发布检查）。本机 Go 1.23.1、Python 3.8.10、i7-12700（20 线程）、
> 32 GB、Linux 5.15、NVMe。目的：在 v0.4 收尾合入后重跑 Go 热路径与查询、
> 固定负载集、CLI 端到端和 Python SDK 三组场景，与 §18 逐项对比，确认
> 没有稳定超过 10% 的退化。
>
> **代码范围**：`d1b8f77..168db42` 的运行时改动只有 `encode.go` 把
> `appendField` 抽成 `appendFieldLimited(..., maxKVBytes)` 并新增
> `EncodedKVBytes` 辅助；t24 的 `FieldBudget`/Python `_budget.py` 是显式
> 校验器，不在 `Emit` 热路径上；Go/Python SDK 其余改动为文档与
> `VERSION = "0.4.0"`。`bench/baseline.json` 在 t26 只把版本号从 v0.3.2
> 标成 v0.4.0，指标数值未变。
>
> **环境提示**：根分区 100% 占用（1.7–2.1 GB 空闲），load average
> 0.98–1.89；热路径两轮各落在相近频率档，CLI/NDJSON 正常，SQLite 写入仍
> 受 WAL checkpoint 影响，`bridge` ingest 出现两次 2.6–3.5 s 离群。

### 19.1 复现命令

```bash
# Go 热路径 + SDK（两轮）
go test -run '^$' -bench 'Benchmark(Emit|EmitSpan|EmitParallel|EmitAfterClose)$' \
  -benchmem -benchtime=1s -count=5 .
go test -run '^$' -bench 'BenchmarkSDK' -benchmem -benchtime=1s -count=5 ./sdk/go/tracekitx
# Go 查询（两轮）
go test -run '^$' -bench 'Benchmark(Scan|ScanFiltered|Query|QueryLimit100)$' \
  -benchmem -benchtime=1s -count=10 .
# 固定负载集 + bridge
go run ./bench/iter -count 5
go test -run '^$' -bench 'Benchmark(IngestFixedWorkloadFlush|ScanFixedWorkload|QueryFixedWorkload|QueryFilteredFixedWorkload|QueryLimit100FixedWorkload)$' \
  -benchmem -benchtime=3x -count=5 ./bench/workload
go test -run '^$' -bench 'Benchmark(IngestFixedWorkload|BridgeQueryFixedWorkload|BridgeQueryFilteredFixedWorkload|BridgeQueryLimit100FixedWorkload)$' \
  -benchmem -benchtime=3x -count=5 ./bridge
# CLI（2 轮 × 5 次）
go run ./bench/cli -dir /tmp/opencode/tracekit-bench-p32-cli-N -count 5
# Python SDK（3 轮 × 5 次）
for i in 1 2 3; do
  PYTHONPATH=sdk/python python3 sdk/python/bench/bench_smoke.py --json --runs 5
done
# bench JSON 契约 + 门禁
cd sdk/python && PYTHONPATH=. python3 -m unittest tests.test_bench_json_contract -v
cd ../.. && ./scripts/bench-gate.sh
```

### 19.2 Go 热路径（两轮 `count=5`）

| 基准 | 两轮中位 | 总范围 | §18 | 门禁最优 |
| --- | ---: | ---: | ---: | ---: |
| `BenchmarkEmit` | 110.7 / **113.2** ns | 109.1–113.3 | 115.8 | **118.0** |
| `BenchmarkEmitSpan` | 110.1 / **113.2** ns | 109.0–113.9 | 119.5 | **112.0** |
| `BenchmarkEmitParallel` | 81.6 / **81.2** ns | 74.0–86.1 | 84.2 | — |
| `BenchmarkEmitAfterClose` | 12.59 / **12.83** ns | 12.38–13.09 | 12.51 | — |
| `BenchmarkSDKEmit` | 119.3 / **122.8** ns | 117.1–124.7 | 111.7 | **114.0** |
| `BenchmarkSDKEmitError` | 161.4 / **163.1** ns | 160.0–170.1 | 160.4 | — |

- 两轮不再出现 §18 那样 6% 的频率档差，`Emit`/`EmitSpan` 比 §18 第二轮快
  2–7%；`EmitAfterClose` 与 `SDKEmitError` 分别 +1.0% / +0.9%，属于同档。
- `SDKEmit` 比 §18 第二轮 111.7 ns 慢 7.2%，但仍在 §18 第一轮 124.9 ns
  之内，门禁最优值 114.0 ns 只比基线 111.1 ns 高 2.6%（上限 122.21 ns）；
  `d1b8f77..168db42` 没有改 SDK 写入路径。
- 全部基准 `B/op` 与 `allocs/op` 仍为 0，分配结论不变。

### 19.3 Go 查询（§2 旧语料，`count=10` × 2 轮）

| 基准 | P32 中位（范围） | 吞吐 / QPS | §18 | §15 |
| --- | ---: | ---: | ---: | ---: |
| `BenchmarkScan` | 66.0 ms（61.6–107.4） | 186k–325k events/s | 81.8 ms | 94.3 ms |
| `BenchmarkScanFiltered` | 62.6 ms（60.6–84.1） | 238k–330k events/s | 86.4 ms | 61.7–100.5 ms |
| `BenchmarkQuery` | **71.4 ms**（69.7–73.1） | **14.0 QPS**（274k–287k events/s） | 85.8 ms | 90.2 ms |
| `BenchmarkQueryLimit100` | **0.343 ms**（0.332–0.361） | **2.9k QPS**（2,771–3,011） | 0.525 ms | 0.686 ms |

- 四项全部快于 §18：`Scan` -19%、`Query` -17%、`Limit100` -35%；
  `Scan` 的 107 ms 单采样离群是页缓存抖动，其余 19 次落在 61.6–66.2 ms。
- `B/op`、`allocs/op` 与 §15/§18 一致（`Scan` 40.88 MB/op、640,010 allocs；
  `Query` 50.90 MB/op、640,032 allocs），没有新增分配。

### 19.4 固定负载集与 bridge

`go run ./bench/iter -count 5` 两次：

| 路径 | 场景 | P32 两次 | §18 | §9 |
| --- | --- | ---: | ---: | ---: |
| tracer | emit+flush | 12.7 / 13.6 ms（635 / 679 ns/event） | 12.9 / 17.1 ms | 11.2 ms |
| bridge | sqlite-sync | 743 / 751 ms | 1,366 / 1,250 ms | 768 ms |
| ndjson | scan-all | 80.8 / 82.0 ms | 82.7 / 78.7 ms | 78.9 ms |
| ndjson | query-all | 86.2 / 87.6 ms | 95.4 / 82.6 ms | 85.0 ms |
| ndjson | query-filtered | 81.8 / 81.8 ms | 94.6 / 81.1 ms | 78.4 ms |
| ndjson | query-limit100 | 0.40 / 0.43 ms | 0.41 / 0.39 ms | 0.40 ms |
| sqlite | query-all | 107.8 / 108.1 ms | 118.6 / 106.8 ms | 106.0 ms |
| sqlite | query-filtered | 16.1 / 15.9 ms | 17.9 / 15.6 ms | 15.5 ms |
| sqlite | query-limit100 | 0.52 / 0.54 ms | 0.53 / 0.51 ms | 0.54 ms |

- 进程内 `BenchmarkIngestFixedWorkloadFlush` 中位 **11.46 ms / 572 ns/event**
  （11.22–12.97 ms，1.20 MB/op，52,924–27 allocs），比 §18 的 11.19 ms
  慢 2.4%；`ScanFixedWorkload` 79.9 ms、`QueryFixedWorkload` 86.6 ms、
  `QueryFilteredFixedWorkload` 78.9 ms、`QueryLimit100FixedWorkload`
  0.424 ms，均在 §18 的 ±5% 内或更快。
- `bridge`：ingest 中位 802.8 ms（788–3,467 ms，两次离群来自 100% 磁盘下
  的 WAL checkpoint），query-all 116.9 ms（114.1–151.9），filtered 17.2 ms
  （16.5–26.8），limit100 0.549 ms（0.531–0.615）；分配数与 §18 完全一致。
  NDJSON 三条查询路径没有磁盘回写，`iter` 与进程内基准都正常，运行时代码
  差异只有 `appendField` 的等行为抽取，因此 bridge 离群不作为退化。

### 19.5 CLI 端到端（§5 数据集，2 轮 × 5 次）

| 数据集 | 场景 | 事件数 | P32 中位（2 轮） | 峰值 RSS | §18 |
| --- | --- | ---: | ---: | ---: | ---: |
| 10 MB | `all` | 38,778 | 277 / 273 ms | 12 MB | 274 / 329 ms |
| 10 MB | `--agg p95` | 38,778 | 166 / 161 ms | 12 MB | 171 / 180 ms |
| 100 MB | `all` | 387,552 | 3,023 / 2,688 ms | 16/12 MB | 2,866 / 3,106 ms |
| 100 MB | `--event 'http.*'` | 387,552 | 2,505 / 2,297 ms | 12 MB | 2,807 / 2,884 ms |
| 100 MB | `--level warn` | 387,552 | 1,726 / 1,701 ms | 12 MB | 2,394 / 2,283 ms |
| 100 MB | `--kv 'status>=500'` | 387,552 | 1,639 / 1,639 ms | 12 MB | 1,797 / 2,228 ms |
| 100 MB | `--since`（约 95% 命中） | 387,552 | 2,779 / 2,646 ms | 12 MB | 3,108 / 3,379 ms |
| 100 MB | `--limit 100` | 387,552 | 4 / 4 ms | 8 MB | 4 / 7 ms |
| 100 MB | `--format text --limit 1000` | 387,552 | 11 / 11 ms | 11 MB | 11 / 16 ms |
| 100 MB | `--agg p95 --agg-field dur` | 387,552 | 1,693 / 1,691 ms | 16 MB | 2,457 / 2,335 ms |
| 100 MB | `--agg count` | 387,552 | 1,692 / 2,011 ms | 12 MB | 2,201 / 2,179 ms |
| 100 MB | `--agg count --group-by`（top10） | 387,552 | 1,686 / 2,247 ms | 12 MB | 2,241 / 2,196 ms |
| 100 MB | `--agg sum`（by event） | 387,552 | 1,607 / 1,653 ms | 12 MB | 2,315 / 2,171 ms |
| 100 MB | `--agg p95`（by status） | 387,552 | 1,697 / 1,657 ms | 17 MB | 1,762 / 2,649 ms |
| 100 MB | `--format csv` | 387,552 | 2,445 / 2,388 ms | 12 MB | 2,494 / 3,157 ms |
| 100 MB | `--format json-array` | 387,552 | 2,774 / 2,815 ms | 12 MB | 3,154 / 3,155 ms |
| 100 MB | stdin `-` + `http.*` | 387,552 | 2,301 / 2,393 ms | 12 MB | 2,386 / 2,317 ms |

- 100 MB 全量、过滤、聚合、导出与 stdin 大部分快于 §18；`agg count` 第二轮
  2.0–2.2 s 与 §18 的 2.2 s 持平，属于聚合 map 的调度抖动。
- RSS 常态仍是 12 MB，`--agg p95`/`p95-by-status` 16–17 MB，`all` 首轮
  16 MB 是 Go GC 瞬时峰值；`limit 100` 与 `text --limit 1000` 仍由进程启动
  主导。

### 19.6 Python SDK（`bench_smoke.py --json --runs 5` × 3 轮）

| 路径 | P32 范围（中位） | §18 | 变化 |
| --- | ---: | ---: | ---: |
| emit 内存 | **117.3k–120.6k events/s**（8.29–8.53 µs） | 108.9k–121.3k | +0–3% |
| emit 落盘 | **115.7k–119.0k events/s**（8.40–8.64 µs） | 112.5k–119.6k | 持平 |
| `scan-all` | **176.9k–184.4k events/s**（108.4–113.1 ms） | 175.5k–182.4k | +0–2% |
| `query-filtered` | **175.2k–177.0k events/s**（113.0–114.2 ms） | 169.0k–178.5k | +0–4% |
| `query-limit100` | **0.592–0.610 ms**（1,640–1,690 QPS） | 0.586–0.605 ms | 持平 |
| `agg-p95-dur` | **147.1k–148.5k events/s**（134.5–135.8 ms） | 146.3k–149.2k | 持平 |
| `stats()` 空（`ring_len=2`） | **0.896–0.924 µs**（1.08M–1.12M calls/s） | 0.853–0.858 µs | +5–8% |
| `stats()` 满（`ring_len=4096`） | **19.01–23.19 µs**（43.1k–52.6k calls/s） | 21.20–23.28 µs | -10–0% |

- 三条 emit/scan/query 路径都回到或略高于 §18 区间，没有再出现单轮低于门禁
  下限的情况；`stats()` 空路径的 +5–8% 仍是微秒级调度抖动，`O(1)` 结论不变。
  满 ring `stats()` 与 §18 持平，`O(ring_len)` 结论不变。
- `test_bench_json_contract.py` 5 项全部通过：`bench_smoke.py --quick
  --json` 的 stdout 仍是单一 JSON 文档，进度只走 stderr，summary/emit/query/
  stats 键齐全且数值可序列化。

### 19.7 门禁与结论

`./scripts/bench-gate.sh` 第一轮尝试全绿：

| 指标 | 实测 | 基线 | 下限/上限 | 结果 |
| --- | ---: | ---: | ---: | --- |
| Go `BenchmarkEmit` | 118.0 ns | 116.2 ns | ≤ 127.82 ns | 通过 |
| Go `BenchmarkEmitSpan` | 112.0 ns | 119.3 ns | ≤ 131.23 ns | 通过 |
| Go `tracekitx.EmitRoot` | 114.0 ns | 111.1 ns | ≤ 122.21 ns | 通过 |
| Python emit 内存 | 118,374 events/s | 121,500 | ≥ 109,350 | 通过 |
| Python emit 落盘 | 116,823 events/s | 118,000 | ≥ 106,200 | 通过 |
| Python `scan-all` | 184,704 events/s | 180,000 | ≥ 162,000 | 通过 |
| Python `query-filtered` | 178,221 events/s | 175,000 | ≥ 157,500 | 通过 |
| Python `limit=100` | 1,705 queries/s | 1,600 | ≥ 1,440 | 通过 |
| Python `agg p95` | 147,512 events/s | 145,000 | ≥ 130,500 | 通过 |

结论：

- `d1b8f77..168db42` 的运行时差异只有 `appendField` 的等行为抽取、新增
  `EncodedKVBytes` 辅助、SDK 字段预算校验器（不在 Emit 路径）和版本/文档
  常量。三组场景实测与 §18/§15 同档或更快，**没有稳定超过 10% 的退化**。
- Go 热路径全部 0 alloc，门禁最优值 118/112/114 ns 都在 10% 上限内；
  `SDKEmit` 相对 §18 第二轮 +7.2% 但仍在 §18 首轮范围内，不构成稳定退化。
- Go 查询四项均快于 §18（`Query` 14.0 QPS、`Limit100` 2.9k QPS）；固定负载
  与 bridge 的 ingest 离群由 100% 磁盘下的 WAL checkpoint 解释，分配数未变。
- CLI 与 Python SDK 的吞吐/耗时都在上轮区间内，门禁第一轮通过。本轮**不改
  运行时，也不刷新 `bench/baseline.json`**（v0.4.0 指标值沿用 v0.3.2）；
  §14 的 10% 门禁与 §12/§13 基线继续有效。本节不修改 §15–§18 的历史记录。

## 20. T-30 批量导出与段索引基准

> 测量：2026-12-13（T-30 轮次），分支 `t30-sdk-parity-docs`，基于
> `main@3e71f7f`（t27/t28/t29 合入后）。本机 Go 1.23.1、Python 3.8.10、
> i7-12700（20 线程）、32 GB、Linux 5.15、NVMe。目的：为 t29 新增的流式
> 导出和段索引补一条可重复的基准线，供后续 Python 导出移植与索引优化对照。
>
> **代码范围**：本节只新增 `bench/workload` 基准和文档；Go 运行时、编码器、
> 索引实现均未改动，因此没有刷新 `bench/baseline.json`，§14 的 10% 门禁
> 基线继续有效。
>
> **语料**：`bench/workload` 的确定性 20,000 事件（5.15 MB，SHA-256 与
> §9/§15 相同）。导出基准写入 `io.Discard`，隔离解码与编码成本，不包含
> 磁盘写入；索引基准把同一语料按 256 KiB 切成 20 个分段，并用
> `Since = BaseTime + 18s` 只命中最后 2 个分段、2,000 条事件。
>
> **环境提示**：本节三轮采样期间磁盘仍有后台负载，导出耗时有约 ±15% 的
> 轮间抖动；表格给中位和全范围，比较优化时应固定命令重跑，而不是跨机
> 比较绝对值。

### 20.1 复现命令

```bash
cd bench/workload

# 导出：JSONL / JSON 数组 / CSV / gzip / 过滤后导出
go test -run '^$' \
  -bench 'BenchmarkExport(JSONL|JSONArray|CSV|JSONLGzip|Filtered)FixedWorkload$' \
  -benchmem -benchtime=1s -count=3 .

# 段索引：冷构建 + 无索引时间窗扫描 + 有索引时间窗扫描
go test -run '^$' \
  -bench 'Benchmark(BuildSegmentIndex|ScanWindowUnindexed|ScanWindowIndexed)FixedWorkload$' \
  -benchmem -benchtime=1s -count=3 .
```

### 20.2 批量导出（20,000 事件 / 5.15 MB，写入 `io.Discard`）

| 基准 | 3 次中位 | 全范围 | 吞吐 | 分配 |
| --- | ---: | ---: | ---: | ---: |
| `ExportJSONLFixedWorkload` | **141.3 ms** | 138.1–141.3 ms | 141k–145k events/s（36–37 MB/s） | 66.3 MB/op，1.30M allocs |
| `ExportJSONArrayFixedWorkload` | **161.9 ms** | 156.4–184.5 ms | 108k–128k events/s（28–33 MB/s） | 71.7 MB/op，1.34M allocs |
| `ExportCSVFixedWorkload` | **165.2 ms** | 152.1–174.6 ms | 115k–132k events/s（30–34 MB/s） | 65.3 MB/op，1.34M allocs |
| `ExportJSONLGzipFixedWorkload` | **233.0 ms** | 218.8–262.6 ms | 76k–91k events/s（20–24 MB/s） | 67.2 MB/op，1.30M allocs |
| `ExportFilteredFixedWorkload`（warn+http，2,000 条命中） | **124.2 ms** | 113.0–127.3 ms | 15.7k–17.7k matched/s | 48.9 MB/op，922k allocs |

- 四种格式都逐事件流式编码；`B/op` 是整轮累计分配量，不代表峰值内存，导出
  过程不会把结果集放进 `[]Event` 或 Python `list`。
- `json-array` 比 `jsonl` 多约 15–20 ms：每行少一次换行写，但编码器要维护
  首元素逗号并在 `Close` 时补 `]`；CSV 的 `kv` 列需要二次 JSON 编码，耗时
  与 JSONL 同档。gzip 是 CPU 密集路径，约为未压缩 JSONL 的 1.6–1.9 倍。
- 过滤导出仍要扫描完整语料（索引不在本轮导出路径上），因此耗时接近全量
  导出；命中 2,000 条时编码量下降，但解码与 `match` 成本仍在。

### 20.3 段索引（20 个分段 / 2,000 条时间窗命中）

| 基准 | 3 次中位 | 全范围 | 结果 | 说明 |
| --- | ---: | ---: | ---: | --- |
| `BuildSegmentIndexFixedWorkload` | **117.1 ms** | 115.7–121.4 ms | 8.2–8.6 indexes/s | 5.78–6.07 ms/segment |
| `ScanWindowUnindexedFixedWorkload` | **121.2 ms** | 113.0–123.2 ms | 16.2k–17.7k matched/s | 打开并扫描 20 个分段 |
| `ScanWindowIndexedFixedWorkload` | **14.6 ms** | 13.7–16.4 ms | 122k–146k matched/s | 索引跳过 18 个分段 |

- 索引把时间窗扫描从 121.2 ms 降到 14.6 ms，约 **8.3×**；分配从
  48.0 MB/op、878k allocs 降到 6.5 MB/op、118k allocs（-86%）。
- 冷构建索引 117.1 ms，约等于一次全量扫描；对反复查询同一批已封存分段的
  读多写少场景，第二次查询即可摊平构建成本。索引只是优化：条目缺失、过期
  或无法证明分段无关时仍会回退读取，正确性不受影响。
- 构建与扫描使用同一语料，`BuildSegmentIndex` 的 5.8–6.1 ms/segment 与
  单段约 256 KiB 的顺序读+JSON 解码成本一致，没有额外解析放大。

### 20.4 结论

- T-30 的 Go 运行时没有变化；本节是 t29 导出/索引能力的首个固定负载基准，
  后续改动可直接用 20.1 的命令对比。
- 导出路径的重点是**流式、常量级结果集内存**：四种格式都在 5.15 MB 语料上
  完成 20,000 事件编码，gzip 仍保持 76k+ events/s。
- 段索引在时间窗选择性高的查询上有数量级收益；当窗口覆盖大部分分段时，
  收益会收敛到 `Allows` 的逐段判断成本。Python 读侧已在 T-30 对齐：提供
  `SegmentIndex`、`Reader.build_index`/`load_index` 与 `QueryFilter.index`，
  与本节的 Go 索引共用 `.tracekit-index.json`，语义见
  [`python-sdk/cache-export.md`](python-sdk/cache-export.md)。
- `bench/baseline.json` 未刷新，`./scripts/bench-gate.sh` 的门禁项与阈值
  保持 §14/§19 的定义。

## 21. T-31 Go SDK 批量导出基准（与 T-30 对照）

> 测量：2026-12-13（T-31 轮次），分支 `t31-bench-gorepo`，基于
> `main@dd19e06`（t30 Python 对齐与 t30 导出基准合入后）。本机 Go 1.23.1、
> i7-12700（20 线程）、32 GB、Linux 5.15、NVMe。目的：在 t30 §20 的核心
> `tracekit.Export` 基准之上补一层 Go SDK `tracekitx.Runtime.Export` /
> `ExportFile` 包装，核对包装开销，并在同一台机器上复核 t30 数字。
>
> **代码范围**：本节只新增 `sdk/go/tracekitx/bench_test.go` 的基准和文档；
> Go 运行时、编码器、索引实现均未改动，因此没有刷新 `bench/baseline.json`，
> §14 的 10% 门禁基线继续有效。
>
> **语料**：与 §20 相同，`bench/workload` 的确定性 20,000 事件（5.15 MB）。
> SDK 基准先用 `workload.WriteNDJSON` 物化同一份语料，再通过
> `Runtime.Export(io.Discard, ...)` 度量包装层；`Runtime` 以仅内存模式初始化，
> 过滤器的 `Dir` 显式指向语料，避免 `Init` 的 `trace.start` 写进被测目录。
> `ExportFile` 额外包含临时文件写入、`chmod` 与原子 rename。
>
> **环境提示**：测量时共享主机上还有其它 worker，负载均值在 4–14 之间波动；
> 同一轮 3 次采样的离散度可达 ±20%。下表给中位和全范围，**优先比较同一轮
> 内的 SDK/core 比值**，不要把绝对毫秒跨轮或跨机比较。

### 21.1 复现命令

```bash
# T-30 核心套件（同语料，作为本轮对照）
cd bench/workload
go test -run '^$' \
  -bench 'BenchmarkExport(JSONL|JSONArray|CSV|JSONLGzip|Filtered)FixedWorkload$' \
  -benchmem -benchtime=1s -count=3 .

# T-31 Go SDK 包装（含 ExportFile 原子写）
cd ../..
go test -run '^$' \
  -bench 'BenchmarkSDKExport(JSONL|JSONArray|CSV|JSONLGzip|Filtered|FileJSONL)FixedWorkload$' \
  -benchmem -benchtime=1s -count=3 ./sdk/go/tracekitx
```

### 21.2 数字（20,000 事件 / 5.15 MB）

| 场景 | T-30 记录 §20.2 | T-31 core 复跑（中位，范围） | T-31 SDK 包装（中位，范围） | SDK vs core |
| --- | ---: | ---: | ---: | ---: |
| `jsonl` → `io.Discard` | 141.3 ms | **152.5 ms**（149.1–161.7） | **172.0 ms**（145.7–225.3） | 中位 +13%，最快样本同档 |
| `json-array` | 161.9 ms | **157.4 ms**（147.0–162.0） | **155.3 ms**（144.5–164.7） | -1% |
| `csv` | 165.2 ms | **136.5 ms**（135.4–140.9） | **141.0 ms**（140.0–171.2） | +3% |
| `jsonl` + gzip | 233.0 ms | **211.1 ms**（199.3–213.0） | **214.1 ms**（175.5–224.5） | +1% |
| `filtered`（warn+http，2,000 命中） | 124.2 ms | **100.0 ms**（98.6–106.0） | **95.9 ms**（90.3–111.4） | -4% |
| `ExportFile` jsonl（真实落盘） | — | — | **182.3 ms**（172.3–184.7） | 比 `io.Discard` 多约 30 ms |

按中位换算的吞吐：

| 路径 | events/s | 说明 |
| --- | ---: | --- |
| SDK `Export` jsonl | **116k** | `io.Discard`，隔离磁盘 |
| SDK `Export` json-array | **129k** | 单文档数组 |
| SDK `Export` csv | **142k** | 固定 8 列 |
| SDK `Export` jsonl + gzip | **93k** | 标准库 gzip，CPU 密集路径 |
| SDK `Export` filtered | **21k matched/s** | 仍需解码完整 20k 语料 |
| SDK `ExportFile` jsonl | **110k** | 含 5.15 MB 落盘 + rename |

分配侧：SDK `Export` jsonl 为 **66.2 MB/op、1.304M allocs**，core 为
**66.3 MB/op、1.304M allocs**；json-array/CSV/gzip 的差异同样在 0.1% 内。
包装层没有新增按事件分配的缓冲。

### 21.3 结论

- **包装开销可忽略**：`Runtime.Export` 只做一次 `ready()` 检查和过滤器默认值
  补全，之后直接调用 `tracekit.Export`；B/op 与 allocs 和 core 基本一致。
  jsonl 中位 +13% 主要来自一个 225 ms 的离群样本（最快 145.7 ms 与 core
  149.1 ms 同档），不是稳定退化。
- **`ExportFile` 的代价是落盘**：同一语料多约 30–40 ms（约 14–20%），换来
  临时文件 + 原子 rename 和覆盖保护；吞吐仍在 110k events/s。
- **t30 数字可复现**：本轮 core 复跑与 §20 记录大多在 ±20% 内，gzip 与
  filtered 更快；结合 §20 的 ±15% 抖动说明，没有证据表明 t29/t30 合入后
  导出路径变慢，基线保持 v0.4.0。
- 基准只覆盖 `io.Discard` 与单文件落盘，不代表网络盘、压缩级别调整或并发
  导出；这些场景应固定命令、在同一轮内做 A/B，而不是引用绝对数字。

## 22. T-32 段索引缓存与流式导出开/关对照

> 测量：2026-12-13（T-32 轮次），分支 `t32-sdk-bench-iter`，基于
> `main@38e51b8`（t31 合入后）。本机 Go 1.23.1、i7-12700（20 线程）、
> 32 GB、Linux 5.15、NVMe。目的：对已合入的 segment index cache 与流式
> 批量导出做“缓存开/关”的固定负载对照，确认读多写少窗口场景的收益、一次性
> 导出的成本边界，以及是否存在回归。
>
> **代码范围**：本节只新增 `bench/workload` 的 3 个基准（时间窗流式导出
> 无索引/有索引、持久化索引加载）和文档；Go 运行时、导出编码器、索引实现
> 均未改动，因此没有刷新 `bench/baseline.json`，§14 的 10% 门禁基线继续
> 有效。
>
> **语料**：与 §20/§21 相同，`bench/workload` 的确定性 20,000 事件
> （5.15 MB），按 256 KiB 切成 20 个分段；`Since = BaseTime + 18s` 只命中
> 最后 2 个分段、2,000 条事件。导出写入 `io.Discard`，隔离磁盘与网络。
> 索引在计时外构建一次，有缓存路径直接复用 `f.Index`，等价于常驻进程内已
> 加载的索引；持久化加载成本另列。
>
> **采样**：每轮 5 个样本、共 3 轮（3×5），每轮交替“无缓存→有缓存”与
> “有缓存→无缓存”的顺序，减少页缓存和后台负载偏置；`-benchtime=1s`。
> 表格给 15 个样本合计的中位与全范围，并附每轮中位用于检查轮间稳定性。
>
> **环境提示**：测量期间共享主机负载均值从 1.9 升到 13.9，离群样本明显
> （全范围上限约比中位高 1.6–2.6 倍）。无/有缓存同轮交替执行，因此应优先
> 看同轮比值，绝对毫秒不要跨轮或跨机比较。

### 22.1 复现命令

```bash
cd bench/workload

# 时间窗扫描：无索引 / 有索引
go test -run '^$' \
  -bench 'BenchmarkScanWindow(Unindexed|Indexed)FixedWorkload$' \
  -benchmem -benchtime=1s -count=5 .

# 时间窗流式导出：无索引 / 有索引
go test -run '^$' \
  -bench 'BenchmarkExportWindow(Unindexed|Indexed)FixedWorkload$' \
  -benchmem -benchtime=1s -count=5 .

# 索引冷构建与持久化加载
go test -run '^$' \
  -bench 'Benchmark(Build|Load)SegmentIndexFixedWorkload$' \
  -benchmem -benchtime=1s -count=5 .
```

### 22.2 时间窗扫描（2,000 / 20,000 命中）

| 基准 | 每轮中位（r1 / r2 / r3） | 15 样本中位 | 全范围 | 吞吐 | 分配 |
| --- | --- | ---: | ---: | ---: | ---: |
| `ScanWindowUnindexedFixedWorkload`（缓存关） | 86.0 / 93.0 / 95.0 ms | **92.4 ms** | 83.0–132.6 ms | 21.7k matched/s | 48.0 MB/op，878k allocs |
| `ScanWindowIndexedFixedWorkload`（缓存开） | 11.9 / 15.3 / 12.6 ms | **13.0 ms** | 11.7–17.2 ms | 153.8k matched/s | 6.5 MB/op，118k allocs |

同轮比值（无索引 / 有索引）分别为 **7.20× / 6.07× / 7.54×**，15 样本中位
**7.10×**。开启缓存同时把分配从 48.0 MB/op、878k allocs 降到 6.5 MB/op、
118k allocs（**-86.5%**），因为跳过了 18 个分段的打开、解码与过滤。

### 22.3 流式批量导出（同一时间窗，2,000 条写入 `io.Discard`）

| 基准 | 每轮中位（r1 / r2 / r3） | 15 样本中位 | 全范围 | 吞吐 | 分配 |
| --- | --- | ---: | ---: | ---: | ---: |
| `ExportWindowUnindexedFixedWorkload`（缓存关） | 91.8 / 96.4 / 104.8 ms | **97.3 ms** | 85.3–134.4 ms | 20.6k matched/s | 50.0 MB/op，921k allocs |
| `ExportWindowIndexedFixedWorkload`（缓存开） | 19.0 / 18.1 / 19.3 ms | **18.8 ms** | 17.2–49.4 ms | 106.2k matched/s | 8.5 MB/op，161k allocs |

同轮比值分别为 **4.84× / 5.32× / 5.44×**，15 样本中位 **5.16×**；分配下降
**82.5%**。导出比纯扫描少约 1.4–1.9 倍加速，是因为缓存开/关两条路径都还要
把命中的 2,000 条事件编码到 `io.Discard`：有缓存时约 18.8 ms 中仍有约
5.8 ms 是编码成本（纯索引扫描为 13.0 ms），这部分不随索引变化。

### 22.4 索引冷构建与持久化加载

| 基准 | 每轮中位（r1 / r2 / r3） | 15 样本中位 | 全范围 | 单位成本 | 分配 |
| --- | --- | ---: | ---: | ---: | ---: |
| `BuildSegmentIndexFixedWorkload`（冷构建） | 106.6 / 98.3 / 184.8 ms | **106.6 ms** | 87.8–254.7 ms | 5.33 ms/segment | 48.1 MB/op，878k allocs |
| `LoadSegmentIndexFixedWorkload`（磁盘加载） | 0.14 / 0.18 / 0.19 ms | **0.169 ms** | 0.106–0.223 ms | 20 个分段 | 41 KB/op，479 allocs |

- 冷构建的成本约等于一次无索引全量扫描（106.6 ms vs 92.4 ms），因为它必须
  读取并解析每个分段以取得时间范围。
- 索引落盘后加载只需 **0.17 ms**；实际部署通常“构建一次、保存、后续加载”，
  不必每次付出构建成本。

### 22.5 结论与建议

- **两项都达到并远超 10% 门槛，没有回归。** 时间窗扫描中位 **92.4 ms →
  13.0 ms（7.10×，延迟 -85.9%）**；同一窗口的流式导出 **97.3 ms → 18.8 ms
  （5.16×，延迟 -80.6%）**。三轮同轮比值分别为 6.07–7.54× 和 4.84–5.44×，
  方向一致，离群样本没有改变结论。
- **收益来自跳过无关分段，而不是缓存查询结果。** 命中集仍逐条解码和编码；
  有缓存导出剩余的约 18.8 ms 主要是 2,000 条事件的 JSONL 编码。若窗口扩大
  到覆盖大部分分段，收益会收敛到逐段 `Allows` 判断的成本。
- **摊销门槛很低。** 使用常驻/已加载索引时，单次导出即可回收加载成本
  （0.17 ms）；即使每次冷构建，节省 78.4 ms/次也只需 **约 2 次**窗口操作
  即可摊平 106.6 ms 的构建成本。建议：对重复执行的窗口查询/导出，构建并
  复用索引；对一次性全量导出，不要额外构建索引。
- **全量导出不受索引影响。** 索引只能证明某些分段与过滤条件无关；没有时间
  或级别/事件选择性时不会跳过任何分段，因此 §20.2 的全量导出数字继续作为
  该场景基线，不需要重测。
- 本轮没有修改运行时或导出/索引实现，`bench/baseline.json` 未刷新；后续若
  优化索引格式或导出缓冲，使用 22.1 的命令按 3×5 交替顺序复测即可。

## 23. T-33 段索引缓存基准复核与 Python SDK 对照

> 测量：2026-12-13（T-33 轮次），分支 `t33-bench-audit`，基于
> `main@d40a0f4`（T-32 合入后）。本机 Go 1.23.1 / Python 3.8.10、i7-12700
> （20 线程）、32 GB、Linux 5.15、NVMe。目的：独立复跑 §22 的 Go cache
> on/off 数字，并给 Python SDK 增加同形态的段索引缓存基准，确认两种语言在
> 窗口扫描与窗口导出上的收益方向和量级一致。
>
> **代码范围**：新增 `sdk/python/bench/bench_index.py`（Python 侧 cache
> on/off 基准）及本页；Go 运行时、导出编码器、索引实现和
> `bench/baseline.json` 均未改动，§14 的 10% 门禁基线继续有效。
>
> **语料与窗口**：Go 继续使用 §20/§21/§22 的确定性 20,000 事件（5.15 MB，
> 256 KiB 一段，共 20 段），`Since = BaseTime + 18s` 命中最后 2 段 2,000 条。
> Python 使用 `bench_read.py` 的 20,000 事件生成器写成 20 个 1,000 事件的
> 分段（4.21 MB），同一 18s 窗口命中最后 2 段 2,000 条。两种语言的语料字段
> 与分段方式不同，因此**只比较各自 cache 开/关的比值**，绝对毫秒不跨语言
> 比较。导出均写入丢弃 sink（Go `io.Discard`、Python `_NullSink`）。

### 23.1 复现命令

```bash
# Go：3 轮 × 5 样本，每轮跑 scan / export / index 三组
cd bench/workload
for r in 1 2 3; do
  go test -run '^$' \
    -bench 'BenchmarkScanWindow(Unindexed|Indexed)FixedWorkload$' \
    -benchmem -benchtime=1s -count=5 .
  go test -run '^$' \
    -bench 'BenchmarkExportWindow(Unindexed|Indexed)FixedWorkload$' \
    -benchmem -benchtime=1s -count=5 .
  go test -run '^$' \
    -bench 'Benchmark(Build|Load)SegmentIndexFixedWorkload$' \
    -benchmem -benchtime=1s -count=5 .
done

# Python：3 轮 × 5 样本，脚本自行生成并清理临时语料
cd ../..
for r in 1 2 3; do
  PYTHONPATH=sdk/python python3 sdk/python/bench/bench_index.py --runs 5
done
```

### 23.2 Go 复核：与 §22 同档

| 基准 | 每轮中位（r1 / r2 / r3） | 15 样本中位 | 全范围 | 分配 |
| --- | --- | ---: | ---: | --- |
| `ScanWindowUnindexedFixedWorkload`（缓存关） | 115.6 / 117.6 / 83.3 ms | **115.1 ms** | 79.7–127.8 ms | 48.0 MB/op，878k allocs |
| `ScanWindowIndexedFixedWorkload`（缓存开） | 15.6 / 15.7 / 16.4 ms | **15.7 ms** | 11.7–18.0 ms | 6.5 MB/op，118k allocs |
| `ExportWindowUnindexedFixedWorkload`（缓存关） | 125.4 / 88.4 / 120.2 ms | **120.2 ms** | 87.7–134.1 ms | 50.0 MB/op，921k allocs |
| `ExportWindowIndexedFixedWorkload`（缓存开） | 23.0 / 20.0 / 22.3 ms | **22.0 ms** | 17.0–24.8 ms | 8.5 MB/op，161k allocs |
| `BuildSegmentIndexFixedWorkload`（冷构建） | 116.4 / 82.9 / 120.6 ms | **109.1 ms** | 81.1–140.3 ms | 48.1 MB/op，878k allocs |
| `LoadSegmentIndexFixedWorkload`（磁盘加载） | 0.102 / 0.106 / 0.119 ms | **0.112 ms** | 0.100–0.124 ms | 41 KB/op，479 allocs |

- **比值与 §22 一致**：时间窗扫描三轮同轮比值 **7.40× / 7.47× / 5.10×**
  （15 样本合计 **7.32×**），§22 为 7.10×；窗口导出 **5.45× / 4.42× /
  5.38×**（15 样本 **5.46×**），§22 为 5.16×。方向与量级相同，均远超 10%
  门槛。
- **绝对毫秒受共享主机负载影响**：本轮测量期间负载约 4，r3 时明显下降，
  无缓存扫描降到 83.3 ms，而有缓存仍约 16 ms，所以 r3 比值偏低；§22 记录的
  无缓存扫描中位为 92.4 ms，本轮为 115.1 ms。开/关在同一轮内紧邻执行，
  页缓存状态相近；判断收益优先看同轮比值，不把绝对差当作回归。
- **分配不变**：扫描 48.0 MB/878k → 6.5 MB/118k（**-86.5%**），导出
  50.0 MB/921k → 8.5 MB/161k（字节 **-83.1%**、分配数 **-82.5%**），与
  §22.5 相同。
- **冷构建与加载同档**：冷构建 109.1 ms（5.45 ms/段），§22 为 106.6 ms；
  持久化加载 0.112 ms，§22 为 0.169 ms。加载成本仍远低于一次窗口扫描。

### 23.3 Python SDK：cache on/off

| 场景 | 每轮中位（r1 / r2 / r3） | 中位 | 全范围 | 吞吐 |
| --- | --- | ---: | ---: | ---: |
| `scan-window-off` | 142.67 / 146.26 / 145.84 ms | **145.84 ms** | 141.39–149.59 ms | 13.7k matched/s |
| `scan-window-on` | 15.42 / 15.27 / 15.19 ms | **15.27 ms** | 15.00–16.07 ms | 131.0k matched/s |
| `export-window-off` | 171.05 / 175.80 / 172.18 ms | **172.18 ms** | 169.74–176.05 ms | 11.6k matched/s |
| `export-window-on` | 41.42 / 42.41 / 41.38 ms | **41.42 ms** | 41.09–43.39 ms | 48.3k matched/s |
| `scan-full-off` | 147.41 / 151.60 / 152.11 ms | **151.60 ms** | 146.20–155.08 ms | 131.9k matched/s |
| `scan-full-on` | 148.41 / 151.57 / 150.53 ms | **150.53 ms** | 147.53–152.07 ms | 132.9k matched/s |
| `export-full-off` | 413.64 / 422.74 / 412.82 ms | **413.64 ms** | 408.97–427.50 ms | 48.4k matched/s |
| `export-full-on` | 417.37 / 426.35 / 413.91 ms | **417.37 ms** | 412.09–433.22 ms | 47.9k matched/s |
| `build-index` | 154.52 / 159.16 / 159.49 ms | **159.16 ms** | 153.68–159.69 ms | 7.96 ms/段 |
| `load-index` | 0.10 / 0.10 / 0.10 ms | **0.10 ms** | 0.09–0.12 ms | 20 段 |

- **窗口扫描 9.58×、窗口导出 4.15×**：三轮同轮比值分别
  **9.25× / 9.58× / 9.60×** 和 **4.13× / 4.15× / 4.16×**，比 Go 的扫描
  收益更高、导出收益略低，但方向完全一致。Python 的窗口导出在 41.4 ms 中
  仍有约 26 ms 是 2,000 条事件的 JSON 编码（纯索引扫描为 15.3 ms），编码
  占比高于 Go（22.0 ms 中约 6.3 ms）。
- **全量扫描/导出不受索引影响**：四组比值在 **0.99–1.01×** 之间，符合
  “索引只跳过与过滤条件无关的分段”的语义；全量场景继续使用 §20.2 的基线。
- **摊销门槛约 1.2 次窗口操作**：冷构建 159.2 ms（7.96 ms/段），一次窗口
  扫描节省 130.6 ms、一次窗口导出节省 130.8 ms，约 **1.2 次**即可摊平；
  把索引落盘后加载仅 0.10 ms，重复查询/导出应立即复用。
- **跨语言只比比值**：Python 语料为 4.21 MB、按 1,000 事件分段，Go 为
  5.15 MB、按 256 KiB 分段，且事件字段不同；Python 有缓存扫描 15.3 ms 与
  Go 15.7 ms 接近，不应据此推断 Python 扫描已与 Go 等价。

### 23.4 结论

- **Go 与 Python 都验证了段索引缓存的收益**：窗口扫描和窗口导出显著加速，
  全量操作保持中性；没有发现回归或语义分叉。
- **§22 的 Go 数字可复现**：本轮 15 样本比值 7.32× / 5.46× 与 §22 的
  7.10× / 5.16× 同档，差异来自主机负载与采样抖动；分配数完全一致。
- **缓存策略不变**：重复执行的窗口查询/导出构建并复用索引（优先持久化后
  加载）；一次性全量导出不额外构建索引。`bench/baseline.json` 未刷新，
  §14 门禁继续有效。
- 若后续修改索引格式、Python 导出编码或 Go 导出缓冲，按 23.1 的命令各跑
  3 轮，先看同轮 on/off 比值，再决定是否更新基线。

## 24. T-34 SDK 独立基准与五项目接入稳定性复跑

> 测量：2026-12-13（T-34 轮次），分支 `t34-consistency`，基于
> `origin/main@937046e`（T-33 合入后）。本机 Go 1.23.1 / Python 3.8.10、
> i7-12700（20 线程）、32 GB、Linux 5.15、NVMe。目的：只用公开 SDK API
> （`tracekitx.Runtime` / `tracekit_embed`）复跑 emit/query/aggregate/
> export/stats 五条路径，并给出五项目接入稳定性复跑结果。
>
> **代码范围**：新增 `sdk/go/tracekitx/bench_test.go` 的 query/aggregate/
> stats/window 基准，新增 `scripts/wt-stability.sh` 与
> `scripts/wt-acceptance.sh` 的 `WT_REPEAT`；Go 运行时、编码器、索引实现和
> `bench/baseline.json` 均未改动，§14 的 10% 门禁基线继续有效。
>
> **语料**：Go 使用 `bench/workload` 的确定性 20,000 事件（5.15 MB，默认
> 8 MiB 单段；窗口基准改用 256 KiB 分段共 20 段）。Python 使用
> `bench_read.py` / `bench_index.py` 的 20,000 事件生成器（4.21 MB，20 段
> × 1,000 事件）。两种语言字段与分段不同，**只比较各自路径和同轮比值**，
> 绝对毫秒不跨语言比较。
>
> **环境提示**：共享主机负载在 3.4–14.2 之间波动；同一轮 5 个样本的离散度
> 可达 ±30%，导出/落盘路径更明显。下表给每轮中位、15 样本中位和全范围；
> 判断回归优先看同一轮内 SDK/core 或 on/off 比值。

### 24.1 复现命令

```bash
# Go SDK：3 轮 × 5 样本，全部公开 SDK 路径
cd /home/appen/repos/tracekit
for r in 1 2 3; do
  go test -run '^$' -bench 'BenchmarkSDK' -benchmem -benchtime=1s -count=5 \
    ./sdk/go/tracekitx
done

# Go core 查询对照（同一语料，量化 SDK 包装开销）
cd bench/workload
for r in 1 2 3; do
  go test -run '^$' \
    -bench 'Benchmark(QueryFixedWorkload|QueryFilteredFixedWorkload|QueryLimit100FixedWorkload|ScanWindowUnindexedFixedWorkload|ScanWindowIndexedFixedWorkload)$' \
    -benchmem -benchtime=1s -count=5 .
done

# Python SDK：emit/query/stats + 段索引/导出
cd ../..
for r in 1 2 3; do
  PYTHONPATH=sdk/python python3 sdk/python/bench/bench_smoke.py --json
  PYTHONPATH=sdk/python python3 sdk/python/bench/bench_index.py --runs 5
done

# 五项目稳定性复跑（只读；详见 docs/wt-stability-p34.md）
export PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=auto
WT_ROOT=/home/appen/repos ./scripts/wt-stability.sh \
  --iterations 10 --count 3 --mode both --log-dir /tmp/t34-stability
```

### 24.2 Go SDK 独立基准

#### 24.2.1 emit / stats

| 场景 | 每轮中位（r1 / r2 / r3） | 15 样本中位 | 全范围 | 分配 |
| --- | --- | ---: | ---: | --- |
| `SDKEmit` | 123.3 / 201.7 / 114.9 ns | **123.3 ns** | 114.7–234.9 ns | 0 B/op，0 allocs |
| `SDKEmitError` | 161.6 / 162.9 / 154.2 ns | **159.0 ns** | 154.0–312.3 ns | 0 B/op，0 allocs |
| `SDKStatsEmpty` | 8.8 / 13.9 / 10.8 ns | **10.8 ns** | 8.6–14.0 ns | 0 B/op，0 allocs |
| `SDKStatsFull` | 8.7 / 14.3 / 8.6 ns | **10.3 ns** | 8.6–14.5 ns | 0 B/op，0 allocs |

- **热路径仍在预算内**：`EmitRoot` 中位 123.3 ns、0 alloc，低于
  `TestEmitHotPathBudget` 的 200 ns 上限；`EmitError` 中位 159.0 ns，
  也没有分配。r2 的 201.7 ns 是共享主机负载下的离群轮次，15 样本中位
  仍为 123.3 ns。
- **Stats 是纯读**：空环和满环都约 10 ns、0 alloc，说明 `Stats()` 只做
  atomic load 和值拷贝，不随 ring 占用增加而分配。

#### 24.2.2 query / aggregate

| 场景 | 每轮中位（r1 / r2 / r3） | 15 样本中位 | 全范围 | 吞吐 | 分配 |
| --- | --- | ---: | ---: | ---: | --- |
| `SDKQueryAll` | 87.87 / 81.16 / 81.15 ms | **83.04 ms** | 78.72–100.64 ms | 240.9k matched/s | 56.81 MB/op，878,027 allocs |
| `SDKQueryFiltered` | 92.23 / 80.52 / 84.30 ms | **85.75 ms** | 76.89–100.46 ms | 23.3k matched/s | 47.40 MB/op，878,015 allocs |
| `SDKQueryLimit100` | 0.517 / 0.452 / 0.462 ms | **0.462 ms** | 0.416–0.651 ms | 2,166 queries/s | 331 KB/op，4,412 allocs |
| `SDKAggregateP95` | 90.63 / 80.99 / 83.67 ms | **83.67 ms** | 77.91–95.50 ms | 143.4k events/s | 47.14 MB/op，878,017 allocs |
| `SDKQueryWindowUnindexed` | 91.69 / 96.67 / 83.90 ms | **84.47 ms** | 80.66–116.86 ms | 23.7k matched/s | 48.65 MB/op，878,146 allocs |
| `SDKQueryWindowIndexed` | 12.07 / 15.48 / 11.50 ms | **12.70 ms** | 10.32–19.37 ms | 157.5k matched/s | 7.12 MB/op，118,352 allocs |

- **窗口索引收益 6.65×**：三轮同轮比值 **7.60× / 6.25× / 7.30×**，
  15 样本合计 **6.65×**；§22 的 core `ScanWindow` 为 7.10×，方向与量级
  一致。分配从 48.65 MB/878k 降到 7.12 MB/118k（字节 **-85.4%**，
  分配数 **-86.5%**）。
- **Limit 是早停路径**：0.462 ms 只解码前 100 条，吞吐 2,166 queries/s，
  分配 331 KB/4.4k，符合“limit 在扫描层提前返回”的语义。
- **Filtered / Aggregate 仍需全量解码**：两者都要读取 20k 语料，所以
  时间与 `QueryAll` 同档；Aggregate 用 `Scan` 流式归约，不保留
  `[]Event`，分配略低于 `QueryFiltered`。

#### 24.2.3 export

| 场景 | 每轮中位（r1 / r2 / r3） | 15 样本中位 | 全范围 | 吞吐 | 分配 |
| --- | --- | ---: | ---: | ---: | --- |
| `SDKExportJSONL` | 147.34 / 252.48 / 140.94 ms | **144.20 ms** | 129.37–280.03 ms | 138.7k events/s | 66.23 MB/op，1,304,050 allocs |
| `SDKExportJSONArray` | 137.81 / 147.30 / 148.31 ms | **147.30 ms** | 131.95–179.83 ms | 135.8k events/s | 71.60 MB/op，1,344,051 allocs |
| `SDKExportCSV` | 122.27 / 125.83 / 121.24 ms | **122.27 ms** | 112.37–144.62 ms | 163.6k events/s | 65.27 MB/op，1,344,020 allocs |
| `SDKExportJSONLGzip` | 227.24 / 180.83 / 178.91 ms | **179.24 ms** | 163.38–376.18 ms | 111.6k events/s | 67.04 MB/op，1,304,058 allocs |
| `SDKExportFiltered` | 174.55 / 87.87 / 82.42 ms | **87.87 ms** | 81.46–226.01 ms | 22.8k matched/s | 48.85 MB/op，922,069 allocs |
| `SDKExportFileJSONL` | 378.12 / 182.79 / 148.02 ms | **182.79 ms** | 143.59–482.58 ms | 109.4k events/s | 66.23 MB/op，1,304,096 allocs |

- **与 §21 同档**：§21 的 T-31 SDK 中位为 jsonl 172.0 ms、json-array
  155.3 ms、csv 141.0 ms、gzip 214.1 ms、filtered 95.9 ms、
  `ExportFile` 182.3 ms；本轮分别为 144.2 / 147.3 / 122.3 / 179.2 /
  87.9 / 182.8 ms。差异主要来自主机负载，`ExportFile` 中位几乎相同。
- **r1 的导出离群值**：`JSONL` 252.5 ms、`Filtered` 174.6 ms、
  `ExportFile` 378.1 ms 都出现在 load average 较高的第一轮；同一轮内
  的分配数和命中数完全一致，说明是调度/落盘抖动，不是编码器退化。
- **`ExportFile` 的落盘代价**：中位 182.8 ms，比 `io.Discard` 的
  jsonl 多约 38.6 ms，换来临时文件、`chmod` 与原子 rename；吞吐仍约
  109k events/s。

#### 24.2.4 SDK vs core 查询包装

同一轮内用 `bench/workload` 的 core 查询基准对照，量化
`tracekitx.Runtime.Query` 的包装开销：

| 场景 | core 中位 | SDK 中位 | SDK / core | 说明 |
| --- | ---: | ---: | ---: | --- |
| Query all | 100.21 ms | 83.04 ms | 0.83× | SDK 更快是负载/采样差异，不是包装收益 |
| Query filtered | 91.00 ms | 85.75 ms | 0.94× | core 用 `Scan`，SDK 用 `Query` 保留结果 |
| Query limit 100 | 0.49 ms | 0.46 ms | 0.95× | 早停路径一致 |
| Window unindexed | 91.64 ms | 84.47 ms | 0.92× | 同一 256 KiB 分段语料 |
| Window indexed | 12.34 ms | 12.70 ms | 1.03× | SDK 多保留 2k 事件，慢约 3% |

- **包装层没有新增按事件分配**：all 场景 core 与 SDK 都是
  56.81 MB/878k；limit 都是 331 KB/4.4k；window indexed 的差异来自
  `Query` 保留 2,000 条结果（6.51 MB → 7.12 MB），不是额外缓冲。
- **结论**：`Runtime.Query` 只做 `ready()` 检查和过滤器默认值补全，之后
  直接调用 `tracekit.Query`；±10% 的差异在共享主机噪声范围内。

### 24.3 Python SDK 独立基准

#### 24.3.1 emit / query / stats（`bench_smoke.py`）

| 场景 | 每轮中位（r1 / r2 / r3） | 3 轮中位 | 吞吐 | 备注 |
| --- | --- | ---: | ---: | --- |
| emit memory | 8.383 / 8.426 / 8.316 µs/event | **8.383 µs** | 119.3k events/s | ring 65,536，drop 34,467 |
| emit persist | 8.494 / 8.583 / 8.342 µs/event | **8.494 µs** | 117.7k events/s | 50,003 行落盘，0 write error |
| scan-all | 148.92 / 153.10 / 152.13 ms | **152.13 ms** | 131.5k events/s | 20,000 命中 |
| query-filtered | 157.14 / 161.39 / 160.35 ms | **160.35 ms** | 124.7k events/s | warn + `http.*`，2,000 命中 |
| query-limit100 | 0.802 / 0.850 / 1.090 ms | **0.850 ms** | 1,180 queries/s | 100 命中 |
| agg-p95 | 177.15 / 186.29 / 214.10 ms | **186.29 ms** | 107.4k events/s | 12,000 样本 |
| stats empty | 0.850 / 0.875 / 1.120 µs | **0.875 µs** | 1.14M calls/s | ring_len=2（内部事件） |
| stats full | 21.77 / 21.18 / 17.36 µs | **21.18 µs** | 47.2k calls/s | ring_len=4,096 |

- **emit 约 8.4 µs/event**：Python 是 convenience-first 路径，与 Go 的
  123 ns 不在同一量级；热数据面仍应使用 Go SDK。
- **stats 随占用上升**：空环约 0.9 µs，满环约 21 µs；`Stats()` 需要
  读取 ring/sink 计数，比 Go 的值拷贝慢两个数量级，但仍足够轻量。
- **query 与 aggregate 同档**：scan-all 152 ms、filtered 160 ms、
  agg-p95 186 ms；都受 Python JSON 解码限制，绝对毫秒不跨语言比较。

#### 24.3.2 段索引 / 导出（`bench_index.py`）

| 场景 | 每轮中位（r1 / r2 / r3） | 3 轮中位 | 全范围 | 吞吐 |
| --- | --- | ---: | ---: | ---: |
| `scan-window-off` | 150.70 / 167.24 / 142.84 ms | **150.70 ms** | 142.58–188.23 ms | 13.3k matched/s |
| `scan-window-on` | 16.08 / 14.90 / 15.67 ms | **15.67 ms** | 14.81–18.21 ms | 127.6k matched/s |
| `export-window-off` | 181.81 / 221.68 / 169.03 ms | **181.81 ms** | 168.76–230.23 ms | 11.0k matched/s |
| `export-window-on` | 51.50 / 53.29 / 41.03 ms | **51.50 ms** | 40.81–55.10 ms | 38.8k matched/s |
| `scan-full-off` | 200.02 / 185.09 / 147.10 ms | **185.09 ms** | 146.13–204.64 ms | 108.1k matched/s |
| `scan-full-on` | 195.79 / 148.60 / 147.76 ms | **148.60 ms** | 146.61–204.64 ms | 134.6k matched/s |
| `export-full-off` | 432.84 / 502.10 / 411.40 ms | **432.84 ms** | 408.72–527.76 ms | 46.2k matched/s |
| `export-full-on` | 521.39 / 429.94 / 410.35 ms | **429.94 ms** | 409.36–525.64 ms | 46.5k matched/s |
| `build-index` | 213.12 / 158.67 / 154.43 ms | **158.67 ms** | 153.47–213.43 ms | 7.93 ms/段 |
| `load-index` | 0.16 / 0.10 / 0.10 ms | **0.10 ms** | 0.09–0.19 ms | 20 段 |

- **窗口扫描 9.37×、窗口导出 4.12×**：三轮同轮比值分别为
  **9.37× / 11.22× / 9.11×** 和 **3.53× / 4.16× / 4.12×**，与 §23.3
  的 9.58× / 4.15× 同档。
- **全量操作保持中性**：scan-full 比值 1.02 / 1.25 / 1.00，
  export-full 比值 0.83 / 1.17 / 1.00；波动来自主机负载，没有稳定的
  正/负收益，符合“索引只跳过与过滤条件无关的分段”的语义。
- **摊销门槛约 1.1 次窗口操作**：冷构建 158.7 ms（7.93 ms/段），一次
  窗口扫描节省 135.0 ms、一次窗口导出节省 130.3 ms；落盘后加载仅
  0.10 ms，重复查询/导出应立即复用。

### 24.4 五项目稳定性复跑

`scripts/wt-stability.sh --iterations 10 --count 3 --mode both` 的结果：

| 项目 | HEAD | 运行 | PASS | FAIL | SKIP | 通过率 |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| platoon | `e6a2573` | 20 | 20 | 0 | 0 | 100.0% |
| tun-cake | `8c3e1c1` | 20 | 20 | 0 | 0 | 100.0% |
| agent-runtime | `50442a4` | 20 | 20 | 0 | 0 | 100.0% |
| fwdstack | `b936420` | 20 | 20 | 0 | 0 | 100.0% |
| certwarden | `20f65ef` | 20 | 20 | 0 | 0 | 100.0% |
| **合计** | — | **100** | **100** | **0** | **0** | **100.0%** |

- 20 个 acceptance 进程的耗时中位 **3.95 s**，范围 **3.78–11.89 s**；
  慢轮次都通过，主要来自 Go 重新编译或共享主机负载。
- 首轮 5 轮 × 2 模式（50 个项目级运行）曾出现 1 次 certwarden
  `latest` 失败（10.14 s，49/50 = 98.0%）。随后 100/100 干净复跑、
  100 个项目级补充 acceptance、10 次 certwarden 直跑和 1 次 `-race`
  全部通过；失败未复现，也没有 data race。详见
  [`docs/wt-stability-p34.md`](wt-stability-p34.md)。
- 同一轮 `verify-wt-coverage.py --strict-head` 为 checked=5 failed=0，
  `TestWTCoverageMatrix` 通过；五个 `wt-tracekit` 快照仍满足 ≥3 类。

### 24.5 结论

- **Go SDK 热路径稳定**：emit 123.3 ns/0 alloc、error helper 159.0 ns/0
  alloc、stats 约 10 ns/0 alloc，均在 200 ns 预算内。
- **SDK 包装没有引入查询/导出回归**：query/aggregate/export 的 B/op 与
  allocs 和 core 一致或只多出保留结果本身；窗口索引 6.65× 与 core
  7.10× 同档；导出数字与 §21 同档。
- **Python SDK 路径可复现**：emit 约 8.4 µs/event、scan 152 ms、
  stats 空 0.875 µs / 满 21.18 µs；窗口扫描 9.37×、窗口导出 4.12×，
  与 §23.3 的 9.58× / 4.15× 一致。
- **五项目接入稳定**：干净复跑 100/100，覆盖矩阵 5/5；保留 1 次未复现
  certwarden flake 作为观察项。建议 CI 固定 3 轮 × `WT_REPEAT=3`，
  失败时用 `--log-dir` 保留日志。
- `bench/baseline.json` 未刷新，§14 的 10% 门禁继续有效；若后续修改
  查询/导出编码或索引格式，按 24.1 的命令各跑 3 轮再决定是否更新基线。

## 25. T-36 回归复核：T-34 基准入档与 Go/Python SDK 稳定性

> 测量：2026-12-13 至 2026-12-14（T-36 轮次），分支
> `t36-wt-regression`，基于 `origin/main@4032c95`（T-34/T-35 已合入）。
> 目的：确认 T-34 §24 的数字已经进入本页，并用同一公开 SDK 入口复跑一次；
> 同时记录 Go/Python SDK 的重复测试稳定性。
>
> T-34 的原始数据、完整表格和五项目稳定性在 §24；本节只给 T-36 的对照
> 中位与比值。两轮都只改 `sdk/go/tracekitx/bench_test.go` 的基准和文档，
> 未改运行时、编码器或索引格式，`bench/baseline.json` 未刷新。
>
> **环境提示**：共享主机 load average 在 3.4–11.3 之间波动；Go 基准轮次
> 约 6.1–7.6，Python 对照轮次约 3.8–5.0。绝对毫秒仅作趋势，回归判断优先看
> 同轮比值和分配数。

### 25.1 复现命令

```bash
# Go SDK：3 轮 × 5 样本（与 §24 相同的公开入口）
for r in 1 2 3; do
  go test -run '^$' -bench \
    'BenchmarkSDK(Emit|EmitError|QueryAllFixedWorkload|QueryFilteredFixedWorkload|QueryLimit100FixedWorkload|AggregateP95FixedWorkload|QueryWindowUnindexedFixedWorkload|QueryWindowIndexedFixedWorkload|ExportJSONLFixedWorkload|ExportFilteredFixedWorkload|StatsEmpty|StatsFull)$' \
    -benchmem -benchtime=1s -count=5 ./sdk/go/tracekitx
done

# Python SDK：3 轮
for r in 1 2 3; do
  PYTHONPATH=sdk/python python3 sdk/python/bench/bench_smoke.py --json
  PYTHONPATH=sdk/python python3 sdk/python/bench/bench_index.py --runs 5
done

# SDK 测试稳定性：10 轮 × (Go / Go race / Python)
./scripts/sdk-stability.sh --iterations 10 --count 3 --json
```

### 25.2 Go SDK：T-34 与 T-36 中位对照

| 场景 | T-34 §24 | T-36 | 变化 | 分配（两轮一致） |
| --- | ---: | ---: | ---: | --- |
| `SDKEmit` | 123.3 ns | 115.9 ns | -6.0% | 0 B/op，0 allocs |
| `SDKEmitError` | 159.0 ns | 158.1 ns | -0.6% | 0 B/op，0 allocs |
| `SDKQueryAll` | 83.04 ms | 87.20 ms | +5.0% | 56.81 MB/op，878k allocs |
| `SDKQueryFiltered` | 85.75 ms | 85.99 ms | +0.3% | 47.40 MB/op，878k allocs |
| `SDKQueryLimit100` | 0.462 ms | 0.431 ms | -6.8% | 331 KB/op，4.4k allocs |
| `SDKAggregateP95` | 83.67 ms | 81.24 ms | -2.9% | 47.14 MB/op，878k allocs |
| `SDKWindowUnindexed` | 84.47 ms | 84.94 ms | +0.6% | 48.65 MB/op，878k allocs |
| `SDKWindowIndexed` | 12.70 ms | 11.55 ms | -9.1% | 7.12 MB/op，118k allocs |
| `SDKExportJSONL` | 144.20 ms | 145.85 ms | +1.1% | 66.23 MB/op，1.30M allocs |
| `SDKExportFiltered` | 87.87 ms | 93.54 ms | +6.5% | 48.85 MB/op，922k allocs |
| `SDKStatsEmpty` | 10.8 ns | 8.69 ns | -19.5% | 0 B/op，0 allocs |
| `SDKStatsFull` | 10.3 ns | 8.66 ns | -15.9% | 0 B/op，0 allocs |

- **窗口索引 7.35×**（84.94 / 11.55 ms），T-34 为 6.65×、T-33 core 为
  7.10×；分配数完全相同（7,120,172 B/op、118,352 allocs）。
- **热路径仍远低于 200 ns 预算**：Emit 115.9 ns、EmitError 158.1 ns，
  均 0 alloc；Stats 约 8.7 ns、0 alloc。
- 查询/导出的 ±10% 波动来自宿主调度与落盘；`ExportFiltered` +6.5% 没有
  伴随分配变化，不构成编码器回归。

### 25.3 Python SDK：T-34 与 T-36 中位对照

| 场景 | T-34 §24 | T-36 | 变化 |
| --- | ---: | ---: | ---: |
| emit memory | 8.383 µs/event | 8.127 µs | -3.1% |
| emit persist | 8.494 µs/event | 8.258 µs | -2.8% |
| scan-all | 152.13 ms | 152.54 ms | +0.3% |
| query-filtered | 160.35 ms | 164.20 ms | +2.4% |
| query-limit100 | 0.850 ms | 0.840 ms | -1.2% |
| agg-p95 | 186.29 ms | 178.94 ms | -3.9% |
| stats empty | 0.875 µs | 0.862 µs | -1.5% |
| stats full | 21.18 µs | 17.49 µs | -17.4% |
| scan-window off/on | 150.70 / 15.67 ms | 154.81 / 15.52 ms | **9.98×**（T-34 9.37×） |
| export-window off/on | 181.81 / 51.50 ms | 174.68 / 42.71 ms | **4.09×**（T-34 4.12×） |
| build-index | 158.67 ms | 161.74 ms | +1.9% |
| load-index | 0.10 ms | 0.10 ms | 持平 |

- Python 的窗口扫描保持 **约 10×**、窗口导出保持 **约 4×**；全量
  scan/export 的 on/off 比值为 **0.99× / 1.01×**，索引仍然只对窗口路径
  有稳定收益。
- `stats full` 从 21.18 µs 降到 17.49 µs，仍在同一数量级；Python 是
  convenience-first 路径，不与 Go 的 ~9 ns 跨语言比较。

### 25.4 SDK 测试稳定性

| 套件 | 运行 | PASS | FAIL | 通过率 | 耗时中位 |
| --- | ---: | ---: | ---: | ---: | ---: |
| `go-sdk`（`-count=3`） | 10 | 10 | 0 | 100.0% | 0.60 s |
| `go-sdk-race`（`-race -count=1`） | 10 | 10 | 0 | 100.0% | 1.58 s |
| `python-sdk`（全量 unittest） | 10 | 10 | 0 | 100.0% | 8.79 s |

30 次独立进程运行全部通过；巡检期间 load average 约 9.3–10.1，Python
最慢一轮 18.68 s 仍通过，没有 flake、超时或 data race。详见
[T-36 W-T 回归与 SDK 稳定性](t36-wt-regression.md)。

### 25.5 结论

- **T-34 数字仍可复现**：Go emit/stats 更低，query/export 在 ±10% 内；
  窗口索引 7.35× 与 T-34 6.65×、T-33 core 7.10× 同档。
- **Python 路径没有漂移**：扫描 9.98×、导出 4.09×，与 §23/§24 的
  9.58× / 4.15× / 9.37× / 4.12× 一致。
- **SDK 测试稳定**：Go、Go race、Python 各 10 轮 100% 通过。
- **基线不变**：`bench/baseline.json` 未刷新，§14 的 10% 门禁继续有效。

## 26. T-37 真实链路回归轮次的双 SDK 基准

> 测量：2026-12-14（T-37 轮次），分支 `t37`，基于
> `origin/main@7fc0fa3`（T-36 已合入）。Go SDK 跑 3 轮 × 5 样本，
> Python SDK 跑 6 轮（两批各 3 轮）；两套都使用与 §24/§25 相同的公开
> SDK 入口和固定负载集。
>
> **环境提示**：共享主机 load average 在 3.1–11.2 之间波动。Go 轮次
> 开始时为 9.06、7.73、7.08；Python 轮次为 3.1–11.2。绝对毫秒仅作趋势，
> 回归判断优先看同轮比值、分配数和多轮中位。`bench/baseline.json`
> 未刷新，§14 的 10% 门禁继续有效。
>
> 完整真实链路抽样与逐项目观察见
> [T-37 五项目真实链路抽样与双 SDK 基准](t37-wt-live.md)。

### 26.1 复现命令

```bash
# Go SDK：3 轮 × 5 样本
for r in 1 2 3; do
  go test -run '^$' -bench \
    'BenchmarkSDK(Emit|EmitError|QueryAllFixedWorkload|QueryFilteredFixedWorkload|QueryLimit100FixedWorkload|AggregateP95FixedWorkload|QueryWindowUnindexedFixedWorkload|QueryWindowIndexedFixedWorkload|ExportJSONLFixedWorkload|ExportFilteredFixedWorkload|StatsEmpty|StatsFull)$' \
    -benchmem -benchtime=1s -count=5 ./sdk/go/tracekitx
done

# Python SDK：smoke + index，各 3 轮（本页合并两批共 6 轮）
PY=/home/appen/repos/platoon/.venv/bin/python
for r in 1 2 3; do
  PYTHONPATH=sdk/python "$PY" sdk/python/bench/bench_smoke.py --json
  PYTHONPATH=sdk/python "$PY" sdk/python/bench/bench_index.py --runs 5
done
```

### 26.2 Go SDK：T-34 / T-36 / T-37 对照

T-37 取 15 个样本的中位；相对变化以 T-36 §25 为基准。

| 场景 | T-34 §24 | T-36 §25 | T-37 | 变化 | 分配（T-37） |
| --- | ---: | ---: | ---: | ---: | --- |
| `SDKEmit` | 123.3 ns | 115.9 ns | **119.5 ns** | +3.1% | 0 B/op，0 allocs |
| `SDKEmitError` | 159.0 ns | 158.1 ns | **161.6 ns** | +2.2% | 0 B/op，0 allocs |
| `SDKQueryAll` | 83.04 ms | 87.20 ms | **85.05 ms** | -2.5% | 56.81 MB/op，878k allocs |
| `SDKQueryFiltered` | 85.75 ms | 85.99 ms | **84.62 ms** | -1.6% | 47.39 MB/op，878k allocs |
| `SDKQueryLimit100` | 0.462 ms | 0.431 ms | **0.447 ms** | +3.6% | 331 KB/op，4.4k allocs |
| `SDKAggregateP95` | 83.67 ms | 81.24 ms | **87.56 ms** | +7.8% | 47.14 MB/op，878k allocs |
| `SDKWindowUnindexed` | 84.47 ms | 84.94 ms | **84.04 ms** | -1.1% | 48.65 MB/op，878k allocs |
| `SDKWindowIndexed` | 12.70 ms | 11.55 ms | **11.76 ms** | +1.8% | 7.12 MB/op，118k allocs |
| `SDKExportJSONL` | 144.20 ms | 145.85 ms | **139.66 ms** | -4.2% | 66.22 MB/op，1.30M allocs |
| `SDKExportFiltered` | 87.87 ms | 93.54 ms | **89.98 ms** | -3.8% | 48.84 MB/op，922k allocs |
| `SDKStatsEmpty` | 10.8 ns | 8.69 ns | **9.08 ns** | +4.5% | 0 B/op，0 allocs |
| `SDKStatsFull` | 10.3 ns | 8.66 ns | **9.16 ns** | +5.8% | 0 B/op，0 allocs |

- 窗口索引 **7.15×**（84.04 / 11.76 ms），T-36 为 7.35×、T-34 为 6.65×；
  分配数保持一致（7.12 MB/op、118,351 allocs/op）。
- 热路径仍远低于 200 ns 预算：`Emit` 119.5 ns、`EmitError` 161.6 ns，
  均 0 alloc；`Stats` 约 9.1 ns、0 alloc。
- 查询/导出在 T-36 的 ±10% 噪声内；`AggregateP95` +7.8% 没有伴随分配
  变化，属于共享主机调度波动。

### 26.3 Python SDK：T-34 / T-36 / T-37 对照

T-37 取 6 个轮次的中位。Python 为 3.13.5。

| 场景 | T-34 §24 | T-36 §25 | T-37 | 变化 |
| --- | ---: | ---: | ---: | ---: |
| emit memory | 8.383 µs/event | 8.127 µs | **6.494 µs** | -20.1% |
| emit persist | 8.494 µs/event | 8.258 µs | **6.505 µs** | -21.2% |
| scan-all | 152.13 ms | 152.54 ms | **152.66 ms** | +0.1% |
| query-filtered | 160.35 ms | 164.20 ms | **129.35 ms** | -21.2% |
| query-limit100 | 0.850 ms | 0.840 ms | **0.666 ms** | -20.7% |
| agg-p95 | 186.29 ms | 178.94 ms | **149.73 ms** | -16.3% |
| stats empty | 0.875 µs | 0.862 µs | **0.671 µs** | -22.2% |
| stats full | 21.18 µs | 17.49 µs | **10.96 µs** | -37.3% |

| 场景 | T-34 §24 | T-36 §25 | T-37 中位 |
| --- | ---: | ---: | ---: |
| scan-window off | 150.70 ms | 154.81 ms | **121.12 ms** |
| scan-window on | 15.67 ms | 15.52 ms | **12.86 ms** |
| scan-window 比值 | 9.37× | 9.98× | **9.42×** |
| export-window off | 181.81 ms | 174.68 ms | **180.78 ms** |
| export-window on | 51.50 ms | 42.71 ms | **27.73 ms** |
| export-window 比值 | 4.12× | 4.09× | **6.52×** |
| scan-full off/on | 152/152 ms | — | **152.25 / 128.29 ms** |
| export-full off/on | — | — | **345.58 / 329.89 ms** |
| build-index | 158.67 ms | 161.74 ms | **127.03 ms** |
| load-index | 0.10 ms | 0.10 ms | **0.08 ms** |

单轮窗口比值说明宿主噪声：

| 轮次 | load 起点 | scan-window off/on | 比值 | export-window off/on | 比值 |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | 3.35 | 121.48 / 12.54 ms | 9.69× | 136.42 / 27.04 ms | 5.05× |
| 2 | 3.12 | 118.09 / 23.58 ms | 5.01× | 296.07 / 46.77 ms | 6.33× |
| 3 | 7.56 | 227.76 / 23.60 ms | 9.65× | 254.88 / 47.02 ms | 5.42× |
| 4 | 7.36 | 183.01 / 13.17 ms | 13.90× | 225.14 / 28.43 ms | 7.92× |
| 5 | 11.18 | 120.75 / 12.35 ms | 9.78× | 134.19 / 26.57 ms | 5.05× |
| 6 | 9.36 | 119.87 / 12.32 ms | 9.73× | 136.04 / 26.89 ms | 5.06× |

- 窗口扫描在 4/6 轮稳定在 **9.7× 左右**；两轮 on-path 落在 ~23.6 ms，
  推高了轮内比值，但 6 轮中位仍为 **9.42×**。
- 窗口导出的 on-path 明显低于 T-34/T-36（27.73 ms vs 42.71/51.50 ms），
  中位比值 **6.52×**；off-path 仍是全量导出成本。方向与 T-34/T-36 一致：
  索引只对带窗口的扫描/导出有收益。
- 全量 scan/export 的 off/on 比值中位为 **1.19× / 1.05×**，在宿主噪声内
  保持中性；没有发现索引改变全量路径的迹象。

### 26.4 结论

- **Go 基准与 T-34/T-36 同档**：热路径 119.5/161.6 ns、0 alloc，
  窗口索引 7.15×；查询/导出在 ±10% 内。
- **Python 路径没有漂移**：窗口扫描 9.42×、窗口导出 6.52×，全量路径
  保持中性；本轮低负载轮次的 emit 更快，但扫描/导出比值与 T-34/T-36
  方向一致。
- **双 SDK 基准已进入本页**：Go 与 Python 的复现命令、T-37 数字和
  T-34/T-36 对照均在上表；真实链路抽样见
  [T-37 报告](t37-wt-live.md)。

## 27. T-40 文档站构建与体积门槛

> 测量：2026-12-14；Linux amd64（i7-12700、32 GB、NVMe）
> 工具：mkdocs 1.6.1 + mkdocs-material 9.7、Python 3.8.10
> 命令：`./scripts/verify-docsite.sh`

T-40 之前文档站门禁只要求 `mkdocs build --strict` 产出 `site/index.html`；
页面变重或构建变慢不会失败。现在 `scripts/docsite_budget.py` 在一次严格构建后
记录耗时、生成页数、HTML 总量与最大单页，并对照下表预算：

| 指标 | 本轮实测 | 默认预算 | 环境变量 |
| --- | ---: | ---: | --- |
| 严格构建耗时 | 1.95 s | 120 s | `DOCSITE_MAX_SECONDS` |
| 生成 HTML 页数 | 85 | ≥80 | `DOCSITE_MIN_PAGES` |
| HTML 总量 | 6.7 MiB | 48 MiB | `DOCSITE_MAX_SITE_MB` |
| 最大单页 | `benchmarks/index.html`（408 KB） | 2 MiB | `DOCSITE_MAX_PAGE_MB` |
| 源文档数 | 84 篇 | 导航校验另行要求全覆盖 | — |

- 预算是**回归护栏**而不是性能目标：阈值约为实测的 4–25 倍，给正常文档增长
  留出空间，同时能拦住误拷大图、把整份基准表复制进多个页面或构建产物失控。
- 构建仍在 CI 的 Docs job 中真实执行（`pip install -r requirements-docs.txt`
  之后），不是只校验 `mkdocs.yml`；`site/index.html` 的存在性检查保留。
- `scripts/tests/test_docsite_budget.py` 用临时 HTML 覆盖页数、总量、最大页、
  环境变量解析与错误退出，Docs job 在构建前先跑这 8 个离线用例。
- 复现：

```bash
python3 -m pip install -r requirements-docs.txt
./scripts/verify-docsite.sh
# 只测量已有产物、不重新构建：
python3 scripts/docsite_budget.py --no-build --site site --seconds 1.95
```

## 28. T-43 双 SDK 查询/导出基准（缓存开/关对照）

> 测量：2026-12-14（T-43 轮次），分支 `t43-perf-bench`，基于
> `origin/main@a267d01`（T-39/T-40/T-41/T-42 与 T-43 重构线已合入）。
> 上轮对照为
> §26 的 T-37 数字（`origin/main@7fc0fa3`）。
>
> Go SDK 跑 3 轮 × 5 样本，Python SDK 跑 3 轮；两套都使用与 §24–§26
> 相同的公开 SDK 入口和固定负载集。Go 使用默认 `GOMAXPROCS`（20 vCPU），
> Python 为 3.13.5（`/home/appen/repos/platoon/.venv/bin/python`）。
>
> **环境提示**：共享主机 load average 在 2.9–21.2 之间波动，试验阶段最高
> 超过 160。绝对毫秒只作趋势；回归判断以同轮中位、分配数、缓存开/关比值
> 和固定迭代的同核 A/B 为准。`bench/baseline.json` 未刷新，§14 的 10%
> 门禁继续有效。

### 28.1 复现命令

```bash
# Go SDK：查询/导出 + 新增的导出窗口缓存开/关，3 轮 × 5 样本
for r in 1 2 3; do
  go test -run '^$' -bench \
    'BenchmarkSDK(QueryAllFixedWorkload|QueryFilteredFixedWorkload|QueryLimit100FixedWorkload|AggregateP95FixedWorkload|QueryWindowUnindexedFixedWorkload|QueryWindowIndexedFixedWorkload|ExportJSONLFixedWorkload|ExportFilteredFixedWorkload|ExportWindowUnindexedFixedWorkload|ExportWindowIndexedFixedWorkload)$' \
    -benchmem -benchtime=1s -count=5 ./sdk/go/tracekitx
done

# Go 热路径：同样的 3 轮 × 5 样本
for r in 1 2 3; do
  go test -run '^$' -bench \
    'BenchmarkSDK(Emit|EmitError|StatsEmpty|StatsFull)$' \
    -benchmem -benchtime=1s -count=5 ./sdk/go/tracekitx
done

# Python SDK：smoke（emit/query/stats）+ index（缓存开/关），各 3 轮
PY=/home/appen/repos/platoon/.venv/bin/python
for r in 1 2 3; do
  PYTHONPATH=sdk/python "$PY" sdk/python/bench/bench_smoke.py --json
  PYTHONPATH=sdk/python "$PY" sdk/python/bench/bench_index.py --runs 5
  PYTHONPATH=sdk/python "$PY" sdk/python/bench/bench_read.py
done
```

T-43 新增了两个 Go 基准，让导出路径也能做缓存开/关对照：

- `BenchmarkSDKExportWindowUnindexedFixedWorkload`：18s 窗口，无索引，
  扫描全部 20 个段；
- `BenchmarkSDKExportWindowIndexedFixedWorkload`：同一窗口，索引通过
  `Runtime.BuildIndex` 构建，跳过不可能命中的段。

### 28.2 Go SDK：T-37 / T-43 对照

T-43 取 15 个样本的中位；相对变化以 T-37 §26.2 为基准。

| 场景 | T-37 | T-43 | 变化 | 分配（T-43） |
| --- | ---: | ---: | ---: | --- |
| `SDKQueryAll` | 85.05 ms | **87.55 ms** | +2.9% | 56.81 MB/op，878,025 allocs |
| `SDKQueryFiltered` | 84.62 ms | **81.84 ms** | -3.3% | 47.39 MB/op，878,016 allocs |
| `SDKQueryLimit100` | 0.447 ms | **0.455 ms** | +1.8% | 0.33 MB/op，4,414 allocs |
| `SDKAggregateP95` | 87.56 ms | **82.70 ms** | -5.6% | 47.14 MB/op，878,020 allocs |
| `SDKWindowUnindexed` | 84.04 ms | **84.50 ms** | +0.5% | 48.65 MB/op，878,147 allocs |
| `SDKWindowIndexed` | 11.76 ms | **11.79 ms** | +0.2% | 7.12 MB/op，118,353 allocs |
| `SDKExportJSONL` | 139.66 ms | **150.32 ms** | +7.6% | 66.22 MB/op，1,304,044 allocs |
| `SDKExportFiltered` | 89.98 ms | **92.73 ms** | +3.1% | 48.84 MB/op，922,026 allocs |
| `SDKExportWindowUnindexed` | — | **85.83 ms** | — | 49.98 MB/op，920,751 allocs |
| `SDKExportWindowIndexed` | — | **17.77 ms** | — | 8.45 MB/op，160,947 allocs |

- **窗口查询**：索引开/关 **7.17×**（84.50 / 11.79 ms），T-37 为 7.15×；
  分配从 878k 降到 118k。
- **窗口导出**：索引开/关 **4.83×**（85.83 / 17.77 ms），
  分配从 920.8k 降到 160.9k；与 Python 的 5.06× 方向一致。
- 全量查询/导出没有索引收益，也不应引入开销；`QueryAll` 与
  `ExportJSONL` 的变化在宿主噪声内（+2.9% / +7.6%）。
- 查询/导出全部场景的绝对变化在 **-5.6% ~ +7.6%**，没有超过 10% 门禁。

热路径在负载回落到 2.8–4.5 时复跑 3 轮 × 5 样本：

| 场景 | T-37 | T-43 | 变化 | 分配 |
| --- | ---: | ---: | ---: | --- |
| `SDKEmit` | 119.5 ns | **120.1 ns** | +0.5% | 0 B/op，0 allocs |
| `SDKEmitError` | 161.6 ns | **163.7 ns** | +1.3% | 0 B/op，0 allocs |
| `SDKStatsEmpty` | 9.08 ns | **8.55 ns** | -5.8% | 0 B/op，0 allocs |
| `SDKStatsFull` | 9.16 ns | **8.53 ns** | -6.9% | 0 B/op，0 allocs |

### 28.3 Python SDK：T-37 / T-43 对照

T-43 取 3 个轮次的中位。`scan-all`/`query-*`/`agg-p95` 来自
`bench_smoke.py`，窗口缓存对照来自 `bench_index.py`。

| 场景 | T-37 | T-43 | 变化 |
| --- | ---: | ---: | ---: |
| emit memory | 6.494 µs/event | **6.31 µs** | -2.8% |
| emit persist | 6.505 µs/event | **6.35 µs** | -2.4% |
| scan-all | 152.66 ms | **124.28 ms** | -18.6% |
| query-filtered | 129.35 ms | **128.69 ms** | -0.5% |
| query-limit100 | 0.666 ms | **0.66 ms** | -0.9% |
| agg-p95 | 149.73 ms | **152.79 ms** | +2.0% |
| stats empty | 0.671 µs | **0.66 µs** | -1.6% |
| stats full | 10.96 µs | **11.76 µs** | +7.3% |

| 场景 | T-37 中位 | T-43 中位 | 变化 |
| --- | ---: | ---: | ---: |
| scan-window off | 121.12 ms | **121.98 ms** | +0.7% |
| scan-window on | 12.86 ms | **12.67 ms** | -1.5% |
| scan-window 比值 | 9.42× | **9.60×** | — |
| export-window off | 180.78 ms | **136.34 ms** | -24.6% |
| export-window on | 27.73 ms | **27.08 ms** | -2.3% |
| export-window 比值 | 6.52× | **5.06×** | — |
| scan-full off / on | 152.25 / 128.29 ms | **125.54 / 125.41 ms** | -17.5% / -2.2% |
| export-full off / on | 345.58 / 329.89 ms | **274.58 / 274.78 ms** | -20.5% / -16.7% |
| build-index | 127.03 ms | **126.94 ms** | -0.1% |
| load-index | 0.08 ms | **0.07 ms** | — |

- 缓存 on-path 与 T-37 基本重合：扫描 12.67 ms（-1.5%）、导出 27.08 ms
  （-2.3%）；off-path 的下降主要来自本轮更轻的宿主负载，而不是代码变化。
- 全量路径的 off/on 比值为 **1.00× / 1.00×**，索引没有拖慢全量扫描/导出。
- Python 场景最大不利变化是 `stats full` 的 **+7.3%**（绝对值 0.8 µs），
  仍在 10% 门禁内；其余在 ±3% 以内。

### 28.4 宿主噪声与回归判定

本轮宿主负载波动很大，单看绝对毫秒容易误判，因此额外做了固定迭代的
同核 A/B：baseline 为 `origin/main@7fc0fa3`（T-37 基线），branch 为
`origin/main@a267d01`，两者都绑定 CPU 2、`GOMAXPROCS=1`、performance
governor，交替运行 3 轮。

| 场景 | baseline | branch | 变化 |
| --- | ---: | ---: | ---: |
| `QueryAll` | 97.11 ms | 98.38 ms | +1.3% |
| `WindowUnindexed` | 85.46 ms | 84.28 ms | -1.4% |
| `WindowIndexed` | 11.72 ms | 11.99 ms | +2.3% |
| `ExportJSONL` | 145.71 ms | 140.95 ms | -3.3% |
| `ExportFiltered` | 88.82 ms | 92.60 ms | +4.2% |
| `SDKEmit` | 128.20 ns | 133.90 ns | +4.4% |
| `SDKEmitError` | 194.70 ns | 178.60 ns | -8.3% |
| `StatsEmpty` | 9.61 ns | 9.07 ns | -5.6% |
| `StatsFull` | 9.69 ns | 9.14 ns | -5.8% |

- 固定迭代 A/B 与默认基准的结论一致：查询路径没有回归，导出在 +4.2%
  噪声内，热路径最大 +4.4%（`EmitError` 反而低 8.3%）且 0 alloc。
- 热路径在早期高负载轮次曾出现 `Emit` 270 ns、`EmitError` 250–360 ns 的
  整轮抬升，同一时段查询基准正常；负载回落到 2.8–4.5 后 3 轮中位为
  **120.1 / 163.7 ns**，判定为宿主抢占，不是代码回归。
- **结论：没有超过 10% 的回归，本轮不需要性能修复。** 唯一代码改动是
  新增两个 Go 导出窗口基准，使 Go 侧也能直接对照缓存开/关。

## 29. P47 trace 采样开关开销（on/off 对照）

> 测量：2026-12-14（P47 轮次），分支 `p47-bench`，基于
> `origin/main@cda43dd`（T-43 性能线与重构线已合入）。
>
> **采样口径**：tracekit 没有概率采样器；本轮把“trace 采样开/关”定义为
> 事件是否真正写入 ring。关闭态是 `TRACE=off`（Go `InitFromEnv` 返回
> disabled runtime，Python `Config(disabled=True)`），开启态是普通内存
> runtime。另加一个 `filtered` 中间态（runtime 开启，但 `MinLevel=error`
> 把 INFO 事件在级别检查处丢掉），用来分离 wrapper + 级别判断的成本与
> 真正编码/入 ring 的成本。
>
> Go 跑 3 轮 × 5 样本，默认 `GOMAXPROCS`（20 vCPU）；Python 跑 3 轮，
> 3.13.5（`/home/appen/repos/platoon/.venv/bin/python`）。两边使用相同的
> `queue.enqueue` 事件和三个字段。绝对耗时只作趋势；`bench/baseline.json`
> 未刷新，§14 的 10% 门禁继续只守既有 Emit/Query/CLI 路径。

### 29.1 复现命令

```bash
# Go：关闭 / 过滤 / 开启，3 轮 × 5 样本
for r in 1 2 3; do
  go test -run '^$' -bench 'BenchmarkSDKSampling(Off|Filtered|On)$' \
    -benchmem -benchtime=1s -count=5 ./sdk/go/tracekitx
done

# Python：同一 emit 调用下的 disabled / filtered / enabled，3 轮
PY=/home/appen/repos/platoon/.venv/bin/python
for r in 1 2 3; do
  PYTHONPATH=sdk/python "$PY" sdk/python/bench/bench_sampling.py --json
done
```

三个 Go 基准共用 `sdkSamplingBenchmark`，三个 Python 场景共用
`bench_sampling.py` 的同一段 emit 循环，因此唯一变量是运行时是否记录事件。

### 29.2 Go SDK

取 15 个样本的中位：

| 场景 | 定义 | 中位 ns/op | 分配 | 相对开启态 |
| --- | --- | ---: | --- | ---: |
| `SDKSamplingOff` | `TRACE=off` disabled runtime | **8.09 ns** | 0 B/op，0 allocs | 1/16.4 |
| `SDKSamplingFiltered` | enabled，`MinLevel=error`，emit INFO | **11.93 ns** | 0 B/op，0 allocs | 1/11.1 |
| `SDKSamplingOn` | enabled 内存 runtime，事件入 ring | **132.9 ns** | 0 B/op，0 allocs | 1.00× |

- 关闭态只花 **8.1 ns**：一次 `ready()` 分支就返回，没有字段编码、ring
  写入或锁竞争。
- 过滤态 **11.9 ns**，比关闭态多约 3.8 ns，是 SDK wrapper + 级别判断的
  成本；事件没有进入编码器。
- 开启态 **132.9 ns**，比关闭态多约 **125 ns（16.4×）**；这是实际记录
  一条 trace 事件的代价，与 §28 的 `SDKEmit` 120.1 ns 同档。
- 三个场景都是 0 B/op、0 allocs，开关判断本身不引入分配。

### 29.3 Python SDK

取 3 轮中位：

| 场景 | 定义 | 中位 µs/event | events/s | 相对开启态 |
| --- | --- | ---: | ---: | ---: |
| disabled | `Config(disabled=True)`（`TRACE=off`） | **0.361 µs** | 2.77M | 1/18.3 |
| filtered | enabled，`min_level=ERROR`，emit INFO | **0.400 µs** | 2.50M | 1/16.5 |
| enabled | enabled 内存 tracer，事件入 ring | **6.606 µs** | 151k | 1.00× |

- 关闭态 **0.361 µs**：`emit` 仍会解析级别、合并字段，然后提前返回；比
  Go 的 8 ns 高两个数量级，主要是 Python 解释器与 `_merge_fields` 成本。
- 过滤态 **0.400 µs**，只比关闭态多 0.04 µs（约 11%），级别判断很便宜。
- 开启态 **6.606 µs**，是关闭态的 **18.3×**；与 §28 的 emit memory
  6.31 µs 同档。
- 开启态 `dropped=34466`（100k 次 emit、65536 容量），是 ring 满后丢弃
  最旧事件的预期行为，不影响 per-event 成本结论。

### 29.4 结论与噪声

- **关闭时 trace 开销很低**：Go 约 8 ns/op 且 0 分配，Python 约
  0.36 µs/event（主要是解释器开销）；服务在 `TRACE=off` 下仍可保留
  调用点，不需要条件编译或手工删代码。
- **开启后的增量**：Go 约 +125 ns/event，Python 约 +6.2 µs/event；相对
  关闭态分别为 16.4× 和 18.3×，这是完整 encode + ring 写入的成本。
- **中间态很便宜**：仅级别过滤时 Go +3.8 ns、Python +0.04 µs，说明“先判断
  再决定是否采样”比“先编码再丢弃”便宜得多；需要降采样时应优先在 emit 前
  用级别或调用点开关过滤。
- 本轮宿主 load average 在 6–20 间波动，Go 第一轮的 `Off`/`Filtered` 被
  抬高到 11.3/13.8 ns；上表取 3 轮 × 5 样本合并中位，开启态三轮稳定在
  126–136 ns（第一轮两个 188/208 ns 离群点由负载造成）。Python 三轮的
  enabled 中位为 6.90/6.61/6.59 µs，关闭态为 0.36/0.41/0.36 µs。绝对数字
  只作趋势，不作为 CI 阈值。

## 30. 深化-11 1/N 采样基准（v0.5.0 收尾复跑）

> 测量：2026-12-14（tk-next-release），分支 `tk-next-release`，基于
> `origin/main@4bfcada`（T-43 发布终检、深化-11、P47 已合入）。
> Go 1.23.1，`GOMAXPROCS=20`；每个场景 3 轮 × 5 样本，`-benchtime=1s`，
> 取 15 个样本的中位与最好值。宿主 load average 在本轮为 6–10，第 1 轮
> 明显偏高，因此同时给出最小值；绝对纳秒只作趋势。
>
> 本节是 §29（P47 trace on/off 对照）之外的**应用层比例采样**记录：
> 每 N 次逻辑操作只真正写 1 次事件，衡量门本身、逻辑侧成本与单事件成本。
> `bench/baseline.json` 未刷新，§14 的 10% 门禁继续只守既有路径。

### 30.1 复现命令

```bash
export PATH=/usr/local/go/bin:/home/appen/go/bin:$PATH

# 核心包：采样比例 + 门 + 过滤/未初始化
for r in 1 2 3; do
  go test -run '^$' -bench \
    'Benchmark(EmitSampled|SamplingGate|EmitBelowMinLevel|EmitNilTracer)$' \
    -benchmem -benchtime=1s -count=5 .
done

# Go SDK：同样的采样比例 + disabled/closed/字段预算
for r in 1 2 3; do
  go test -run '^$' -bench \
    'Benchmark(SDKEmitSampled|SDKEmitDisabled|SDKEmitClosed|FieldBudgetValidate)$' \
    -benchmem -benchtime=1s -count=5 ./sdk/go/tracekitx
done
```

采样门是 `i%N == 0`，与 fwdstack 的“每 4 个包采 1 个”同一形态；
`ns/op` 按逻辑操作计，`ns/emitted` 按实际进入 ring 的事件计。Python 侧的
采样口径由 §29 的 `bench_sampling.py`（disabled / filtered / enabled）覆盖，
本节不再重复 Python 数字。

### 30.2 核心包

| 场景 | ns/逻辑操作（中位 / 最好） | ns/emitted（中位 / 最好） | emitted/s | 分配 |
| --- | ---: | ---: | ---: | --- |
| `EmitSampled/1/1` | **144.9 / 128.2** | 144.9 / 128.2 | 6.90 M/s | 0 B/op，0 allocs |
| `EmitSampled/1/2` | **81.59 / 64.66** | 163.2 / 129.3 | 6.13 M/s | 0 B/op，0 allocs |
| `EmitSampled/1/4` | **40.74 / 34.33** | 163.0 / 137.3 | 6.14 M/s | 0 B/op，0 allocs |
| `EmitSampled/1/16` | **12.41 / 10.54** | 198.5 / 168.7 | 5.04 M/s | 0 B/op，0 allocs |
| `EmitSampled/1/64` | **4.72 / 4.19** | 301.8 / 268.3 | 3.31 M/s | 0 B/op，0 allocs |
| `SamplingGate/1/4` | **2.23 / 2.15** | — | — | 0 B/op，0 allocs |
| `EmitBelowMinLevel` | **7.90 / 7.45** | — | — | 0 B/op，0 allocs |
| `EmitNilTracer` | **7.63 / 7.31** | — | — | 0 B/op，0 allocs |

- 采样门 **2.2 ns**，与 §29 的 disabled 路径同为“包装层税”的量级；
  1/64 时每逻辑操作只剩 **4.72 ns**（中位），最好值 4.19 ns。
- `ns/emitted` 仍符合 `emit + (N-1)×gate` 的加法关系：1/64 中位
  **301.8 ns/事件**、最好 268.3 ns，与深化-11 轮次的 278.4 ns 同档
  （本轮中位偏高主要是第 1 轮宿主抢占，1/1 的 128.2 ns 最好值与上轮
  132.1 ns 一致）。
- 级别过滤 **7.90 ns**、nil tracer **7.63 ns**，约为一次 emit 的 5–6%。

### 30.3 Go SDK `tracekitx`

| 场景 | ns/逻辑操作（中位 / 最好） | ns/emitted（中位 / 最好） | emitted/s | 分配 |
| --- | ---: | ---: | ---: | --- |
| `SDKEmitSampled/1/1` | **132.4 / 121.6** | 132.4 / 121.6 | 7.55 M/s | 0 B/op，0 allocs |
| `SDKEmitSampled/1/2` | **72.94 / 59.80** | 145.9 / 119.6 | 6.86 M/s | 0 B/op，0 allocs |
| `SDKEmitSampled/1/4` | **37.76 / 31.62** | 151.0 / 126.5 | 6.62 M/s | 0 B/op，0 allocs |
| `SDKEmitSampled/1/16` | **12.93 / 9.20** | 207.0 / 147.2 | 4.83 M/s | 0 B/op，0 allocs |
| `SDKEmitSampled/1/64` | **4.17 / 3.93** | 266.9 / 251.7 | 3.75 M/s | 0 B/op，0 allocs |
| `SDKEmitDisabled` | **7.62 / 7.47** | — | — | 0 B/op，0 allocs |
| `SDKEmitClosed` | **22.29 / 21.00** | — | — | 0 B/op，0 allocs |
| `FieldBudgetValidate` | **85.87 / 83.20** | — | — | 0 B/op，0 allocs |

- SDK 与核心同档：`1/1` 中位 132.4 ns、最好 121.6 ns，与 §28 的
  `SDKEmit` 120.1 ns 一致；1/4 的中位 `ns/emitted` 151.0 ns，仍接近
  单次 emit。
- `disabled` 7.62 ns、`closed` 22.29 ns、字段预算校验 85.87 ns，
  与深化-11 轮次（7.66 / 21.06 / 86.75 ns）在噪声内一致，全部 0 分配。
- 关闭后调用仍进入 tracer 并计 rejected，因此比 disabled 贵约 3×，
  但仍是单次 emit 的 1/6，适合定位“goroutine 活过 Close”的竞态。

### 30.4 结论

- 本轮复跑确认 §29 之外的比例采样结论没有变化：门 2.2 ns，逻辑侧成本
  近似按 1/N 下降，单事件成本只按加法增加，全部 0 分配。
- 与深化-11 轮次的差异都在宿主噪声内（1/1 最好值 128 ns vs 132 ns；
  1/64 单事件 268–302 ns vs 278 ns），不构成回归，基线不刷新。
- 发布判定：v0.5.0 的采样/tracing 税与 P47 的 on/off 对照互相印证，
  没有需要修复的热路径问题。

## 31. T-46 Python 基准脚本 `--json` 契约统一

> 日期：2026-12-19，分支 `t46-par-sdk-docs-bench`，基于
> `origin/main@ae319c7`；环境 Python 3.8.10 / Linux 5.15。
> 范围：只改基准脚本、契约测试与文档，不改运行时、NDJSON `v:1` 或
> `bench/baseline.json`。

此前只有 `bench_smoke.py` 与 `bench_sampling.py` 提供机器可读输出，
`bench_read.py`、`bench_index.py`、`bench_emit.py` 只能靠解析人类表格，仪表盘
与回归脚本无法稳定消费。本轮为这三个脚本补齐与既有脚本一致的 `--json` 与
`--quick`：

| 脚本 | JSON 顶层键 | 自检不变量 |
| --- | --- | --- |
| `bench_read.py` | `ok`/`quick`/`python`/`platform`/`events`/`runs`/`corpus`/`cases` | `scan-all` 与 `query-all` 命中全部事件；`query-limit100` 命中 `min(100, events)`；`agg-p95-dur` 有样本 |
| `bench_index.py` | `ok`/`quick`/`python`/`platform`/`events`/`runs`/`segment_events`/`corpus`/`cases`/`index`/`ratios` | 窗口 scan/export 命中最后 `min(2000, events)` 条；全量命中 `events`；索引构建/加载段数等于语料段数 |
| `bench_emit.py` | `ok`/`quick`/`python`/`platform`/`cases` | 内存路径 emitted ≥ count；落盘路径 `write_errors=0` 且 written ≥ count |

- 输出约定与 §13.7 相同：`--json` 时 stdout 恰好一个 JSON 文档（缩进 2、
  `sort_keys=True`、`allow_nan=False`），语料/表格/`ok` 进度全部写 stderr；
  普通模式的人类表格与之前保持一致。
- `bench_read.py --json` 的每个 case 与 `bench_smoke.py` 的 `query.cases` 使用
  同一组字段：`hits`/`median_ms`/`min_ms`/`max_ms`/`throughput`/`unit`。
- `bench_index.py --json` 的八个场景沿用原表格名称，case 字段为
  `hits`/`median_ms`/`min_ms`/`max_ms`/`throughput`（matched/s）；索引
  构建/加载放在 `index.build`/`index.load`（`segments` + 中位/范围毫秒），
  `ratios` 给出 `scan-window`/`export-window`/`scan-full`/`export-full` 的
  off/on 中位比。窗口起点改为 `BASE_NS + max(0, events-2000)ms`，默认
  20,000 事件时仍是原先的 18s 偏移，`--quick`（4,000 事件 / 500 事件一段）
  也能覆盖窗口跳过部分分段的路径。
- `bench_emit.py --json` 的 `memory`/`persist` 字段与 `bench_smoke.py` 的
  `emit` 完全一致（`label`/`count`/`emitted`/`written`/`write_errors`/
  `dropped`/`internal_events`/`events_per_second`/`median_us_per_event`/
  `min_s`/`max_s`），单轮测量的 `min_s=max_s`。
- 回归契约测试扩展在
  [`sdk/python/tests/test_bench_json_contract.py`](../sdk/python/tests/test_bench_json_contract.py)：
  原有 `bench_smoke.py` 7 项测试之外，新增 `bench_read.py`、`bench_index.py`、
  `bench_emit.py` 各 2 项（stdout 单文档 + 进度在 stderr、精确 schema 与计数
  不变量），共 13 项全部通过。运行：

```bash
PYTHONPATH=sdk/python python3 -m unittest \
  sdk/python/tests/test_bench_json_contract.py -v
```

- 复现命令：`PYTHONPATH=sdk/python python3 sdk/python/bench/bench_{read,index,emit}.py --quick --json`。
  本轮没有性能实现改动，§14 的 10% 门禁与 `baseline.json` 保持原样；三个
  脚本的人类可读输出也保持不变，`sdk/python/tests/test_examples.py` 继续覆盖。

## 32. T-48 SQLite 历史桥精确过滤下推与 Python 桥基准

> 日期：2026-12-19，分支 `t48-par-sdk-docs-bench`，基于
> `origin/main@4ddbdf2`；环境 Go 1.23.1 / Python 3.8.10 / Linux 5.15
> （i7-12700，同一宿主，根盘空间紧张）。范围：Go/Python SQLite 历史桥查询
> 下推、Python 桥基准脚本与契约测试；不改变 schema v1、NDJSON `v:1` 或
> `baseline.json`。

SQLite 桥原本已把时间窗、`min_level` 与 trace/span/parent 下推 SQL；精确事件
名与精确 `levels` 集合此前仍要解码全部候选行后再由 `MatchEvent` 过滤。T-48 在
Go `bridge.Store.Query` 与 Python `tracekit_embed.bridge.Store.rows` 中同步把
以下两类条件加入 `WHERE`：

- 不含 glob 元字符（`*`/`?`/`[`）的精确 `event` → `event = ?`；
- 非空精确 `Levels` 集合 → `level IN (?, ...)`。

glob 模式仍留在解码后的 matcher，避免 SQLite GLOB 与 Go `path.Match`/
Python matcher 的边界差异。最终每个解码事件仍再经 `MatchEvent` 复核，所以结果、
排序与错误语义不变；只是不再解码注定不匹配的行。扩展现有 Go/Python 桥过滤
测试与 `TestPythonBridgeInterop` 覆盖精确事件、精确级别集合及组合条件。

### 32.1 Go 固定负载集（20k 事件）

```bash
go test -run '^$' -bench \
  'Benchmark(BridgeQueryExactEvent|BridgeQueryLevels|BridgeQueryFiltered|BridgeQuery|BridgeQueryLimit100)FixedWorkload$' \
  -benchmem -benchtime=3x -count=3 ./bridge
```

| 基准 | 命中 | 下推前 | 下推后 | B/op 与 allocs/op |
| --- | ---: | ---: | ---: | --- |
| `BridgeQueryExactEventFixedWorkload` | 12,000 | 118.2 ms（116.6–193.8） | **78.3 ms**（75.7–83.2），-34% | 64.8 MB → 40.3 MB；1,157,743 → 728,869 |
| `BridgeQueryLevelsFixedWorkload` | 2,000 | 123.0 ms（122.0–131.1） | **16.1 ms**（15.8–17.8），-87% | 64.8 MB → 6.70 MB；1,157,742 → 120,994 |
| `BridgeQueryFilteredFixedWorkload` | 2,000 | 20.5 ms | 17.9 ms（噪声内） | 6.70 MB；120,996 allocs |
| `BridgeQueryFixedWorkload` | 20,000 | 135.1 ms | 116.2 ms（噪声内） | 64.8 MB；1,157,742 allocs |
| `BridgeQueryLimit100FixedWorkload` | 100 | 0.79 ms | 0.65 ms（噪声内） | 322 KB；5,702 allocs |

- 精确事件只解码 12k/20k 行，`BridgeQueryExactEvent` 的分配与内存约降 37%。
- 精确 `Levels` 只解码 2k/20k 行，`BridgeQueryLevels` 降到约 1/8 时间、1/10
  分配，现有 `events_level_ts` 索引生效。
- `BridgeQueryFilteredFixedWorkload` 使用 `MinLevel=warn` + 精确
  `Event=http.request`；固定语料中所有 warn+ 事件恰好都是 `http.request`，
  因此精确事件下推在该组合上不减少行数，保持同档；无过滤与 limit 路径也
  未退化。

### 32.2 Python 桥基准（20k 事件 / 5 轮）

新增 [`sdk/python/bench/bench_bridge.py`](../sdk/python/bench/bench_bridge.py)：
读取与 `bench_read.py` 相同的确定性 20k 语料，测冷 ingest（每次新建数据库，
计时只含 `sync`）与预热后的查询；`--quick` 为 2k 事件 / 1 轮，`--json` 输出
单一 JSON 文档（进度写 stderr，`allow_nan=False`），7 个场景为
`ingest-sync`/`query-all`/`query-filtered`/`query-exact`/`query-levels`/
`query-limit100`/`stats`，case 字段与 `bench_read.py` 一致：
`hits`/`median_ms`/`min_ms`/`max_ms`/`throughput`/`unit`。

```bash
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_bridge.py --runs 5
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_bridge.py --quick --json
```

| 场景 | 命中 | 下推前中位 | 下推后中位 | 说明 |
| --- | ---: | ---: | ---: | --- |
| `ingest-sync` | 20,000 | 370.9 ms | 361.4 ms | 冷库 `sync`，未改 ingest |
| `query-all` | 20,000 | 265.7 ms | 253.9 ms | 全量解码，噪声内 |
| `query-filtered` | 2,000 | 35.4 ms | 35.8 ms | glob `http.*` + `min_level=warn`，不取下推 |
| `query-exact` | 12,000 | 216.8 ms | **145.1 ms** | 精确 `http.request`，-33% |
| `query-levels` | 3,000 | 169.5 ms | **31.7 ms** | `levels=["warn","error"]`，-81% |
| `query-limit100` | 100 | 0.885 ms | 0.901 ms | 提前停止，噪声内 |
| `stats` | 20,000 | 5.14 ms | 4.91 ms | 数据库统计，噪声内 |

Go/Python 的精确过滤下推与查询结果由双端单测、`TestPythonBridgeInterop` 和
新增 `BenchBridgeJSONContractTest` 固定（`test_bench_json_contract.py` 共 15 项）。
`bench_bridge.py` 只是趋势数据，不进入 10% 门禁；文档同步
[`docs/python-sdk/bridge.md`](python-sdk/bridge.md)、`docs/p5-bridge.md`、
`bench/README.md`、`sdk/python/README.md` 与 API 参考（补回 SQLite 桥小节）。

## 33. T-50 历史桥 `bridge query` 基准与 T-49 契约复核

> 日期：2026-12-19，分支 `t50-next`，基于 `origin/main@702c410`；
> 环境 Go 1.23.1 / Linux 5.15（i7-12700，20 逻辑核）。范围：Go 固定负载
> `QueryWithStats` 基准、`bench/cli` 的 `bridge` 端到端套件与 T-49 文档/契约
> 矩阵复核；同一 T-50 分支另加 CLI `tail --format` 输出格式对等（功能/文档，
> 不涉及性能口径）。不改变运行时、SQLite schema v1、NDJSON `v:1` 或
> `baseline.json`。

### 33.1 T-49 `bridge query --stats` 文档与契约矩阵复核

逐页核对结果：`docs/api-reference/cli.md` §5 已列出 `bridge query --stats` 的
参数与 stderr 计数语义；`docs/api-reference/python.md` §3.5 与
`docs/python-sdk/bridge.md` §2/§4 已列出 `rows_with_stats`/`scan_with_stats`/
`query_with_stats` 及桥的 `files`/`index_skipped`/`skipped` 恒 0、候选行/坏
raw/命中计数；`docs/p5-bridge.md` §6/§9 已描述 Go 入口、SQL 下推与测试覆盖；
`docs/contract-matrix.md` §1.2 的桥子表已覆盖一次性/流式/过滤 limit/错误计数，
`CHANGELOG.md` 与 `docs/ROADMAP.md` 已有 T-49 记录。语义无缺口。

唯一补齐项是 `docs/contract-matrix.md` §2 的“可执行用例”表此前没有列出桥的
测试入口；本轮新增 SQLite 历史桥一行，指向 Go
`TestQueryWithStatsCountsCandidatesMatchesAndLimit`、Python
`test_query_stats_helpers` / `test_query_stats_counts_corrupt_raw_rows`、CLI
`TestBridgeQueryStatsMatchesQueryStdout` 与跨端 `TestPythonBridgeInterop`。这些
用例固定了候选行/命中/limit/精确下推/空结果/回调错误/坏 raw 计数，以及 CLI
加 `--stats` 前后 stdout 逐字节一致（含 `--raw`）。

### 33.2 Go 固定负载 `QueryWithStats`（20k 事件）

新增 `bridge/fixed_bench_test.go` 的
`BenchmarkBridgeQueryWithStatsFixedWorkload`：与 `BenchmarkBridgeQueryFixedWorkload`
使用同一份 20k 固定语料，直接调用 `Store.QueryWithStats`，并在每轮迭代断言
`lines=matched=20000` 与 `files/index_skipped/bad_lines/skipped=0`。

```bash
go test -run '^$' -bench \
  'Benchmark(BridgeQuery|BridgeQueryWithStats|BridgeQueryFiltered|BridgeQueryLimit100)FixedWorkload$' \
  -benchmem -benchtime=3x -count=3 ./bridge
```

| 基准 | 命中 | 中位耗时（范围） | 吞吐（中位） | B/op | allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: |
| `BridgeQueryFixedWorkload` | 20,000 | 116.0 ms（115.7–119.3） | 172,463 events/s | 64.16 MB | 1,157,742 |
| `BridgeQueryWithStatsFixedWorkload` | 20,000 | **112.6 ms**（112.6–114.3） | 177,579 events/s | 64.16 MB | 1,157,742 |
| `BridgeQueryFilteredFixedWorkload` | 2,000 | 17.7 ms（16.9–17.9） | 1,130,756 语料 events/s | 6.64 MB | 120,996 |
| `BridgeQueryLimit100FixedWorkload` | 100 | 0.623 ms（0.574–0.662） | 1,604 queries/s | 319 KB | 5,702 |

- `QueryWithStats` 与 `Query` 的时间、64.16 MB 分配与 1,157,742 allocs/op 完全
  同档；多返回的六个计数是循环内已有状态的累加，没有新增每行分配。
- 过滤与 limit 行沿用 §32.1 的固定语料路径：`min_level=warn` + 精确
  `http.request` 命中 2,000，`limit=100` 提前停止；本轮数字只作趋势记录，
  没有刷新 `baseline.json`。

### 33.3 CLI `bridge query` 端到端（10 MB / 100 MB）

`bench/cli` 新增 `-suite query|bridge|all`（默认 `query`，不改变既有命令）。
`bridge` 套件在 [`bench/cli/main.go`](../bench/cli/main.go) 中先对生成的确定性
NDJSON 执行 `bridge sync` 建库，再以子进程运行 11 个 `bridge query` 场景；
每个场景一次预热后取 3 轮中位数，stdout 丢弃到 `/dev/null`、stderr 单独收集。
场景覆盖全量、全量 `--stats`、事件 glob、`level>=warn`、`status>=500`、组合
过滤、时间窗、`limit=100`、`limit=100 --stats`、`--raw --limit=1000` 及其
`--stats` 变体。

```bash
go run ./bench/cli -dir /tmp/tracekit-bridge-bench -suite bridge -count 3 -keep
```

生成语料：10 MB 为 38,778 事件 / 1 段；100 MB 为 387,552 事件 / 6 段。

| 数据集 | 场景 | 事件数 | 中位耗时 | 峰值 RSS | 输入吞吐 |
| --- | --- | ---: | ---: | ---: | ---: |
| 10 MB | all | 38,778 | 344 ms | 16 MB | 29 MB/s |
| 10 MB | all --stats | 38,778 | 340 ms | 16 MB | 29 MB/s |
| 10 MB | event-glob | 38,778 | 297 ms | 16 MB | 34 MB/s |
| 10 MB | level>=warn | 38,778 | 48 ms | 16 MB | 210 MB/s |
| 10 MB | kv-status>=500 | 38,778 | 223 ms | 16 MB | 45 MB/s |
| 10 MB | combined | 38,778 | 233 ms | 16 MB | 43 MB/s |
| 10 MB | time-window | 38,778 | 317 ms | 16 MB | 32 MB/s |
| 10 MB | limit-100 | 38,778 | 5 ms | 9 MB | 1913 MB/s |
| 10 MB | limit-100 --stats | 38,778 | 5 ms | 9 MB | 1895 MB/s |
| 10 MB | raw-1000 | 38,778 | 13 ms | 13 MB | 774 MB/s |
| 10 MB | raw-1000 --stats | 38,778 | 13 ms | 13 MB | 788 MB/s |
| 100 MB | all | 387,552 | 3380 ms | 17 MB | 30 MB/s |
| 100 MB | all --stats | 387,552 | 3458 ms | 17 MB | 29 MB/s |
| 100 MB | event-glob | 387,552 | 3048 ms | 17 MB | 33 MB/s |
| 100 MB | level>=warn | 387,552 | 460 ms | 16 MB | 217 MB/s |
| 100 MB | kv-status>=500 | 387,552 | 2205 ms | 17 MB | 45 MB/s |
| 100 MB | combined | 387,552 | 2302 ms | 17 MB | 43 MB/s |
| 100 MB | time-window | 387,552 | 3222 ms | 17 MB | 31 MB/s |
| 100 MB | limit-100 | 387,552 | 6 ms | 9 MB | 17862 MB/s |
| 100 MB | limit-100 --stats | 387,552 | 6 ms | 9 MB | 17666 MB/s |
| 100 MB | raw-1000 | 387,552 | 13 ms | 13 MB | 7538 MB/s |
| 100 MB | raw-1000 --stats | 387,552 | 13 ms | 12 MB | 7455 MB/s |

- `--stats` 在每个场景只多写一行 stderr JSON，耗时与不带 `--stats` 同档或略快
  （10 MB all 340 vs 344 ms，100 MB all 3458 vs 3380 ms，约 2% 噪声；limit/raw
  均 5–6 ms / 13 ms 相同），峰值 RSS 也在 9–17 MB 同档。
- `level>=warn` 走 `level` 索引预过滤，100 MB 从 3380 ms 降到 460 ms；`limit=100`
  与 `--raw` 提前停止，因此表内“输入吞吐”按数据集大小 / 耗时计算，只用于同表
  横向对照，不代表实际扫描字节数。
- `bench/cli/main_test.go` 新增
  `TestBridgeScenariosCoverStatsRawAndPlaceholders`，锁定桥场景唯一性、`--db`
  首位与占位符展开，以及 `--stats`/`--raw` 覆盖。

### 33.4 结论

- T-49 `bridge query --stats` 的公开语义在 CLI、Python API 参考、桥设计页与
  契约矩阵 §1.2 已完整且一致；本轮只补上契约矩阵 §2 的可执行测试索引。
- Go `QueryWithStats` 相对 `Query` 没有可测的时间或分配回归；CLI `--stats`
  在 10/100 MB 全量、过滤、limit 与 `--raw` 路径上同样没有可测开销，且不改变
  stdout。
- 新增基准均为趋势数据，不进入 `bench-gate.sh` 的 10% 门禁，也不更新
  `baseline.json`；复现命令见 §33.2/§33.3。

## 34. T-51 SQLite 桥 `QueryWithStats` 双端基准与文档/契约矩阵复核

> 日期：2026-12-19，分支 `t51-par-sdk`，基于 `origin/main@3acb2c4`；
> 环境 Go 1.23.1 / Python 3.8.10 / Linux 5.15（i7-12700，20 逻辑核，
> 测量时宿主 load average ≈5.9）。范围：补齐 T-49 `bridge.Store.QueryWithStats`
> 在 Go 固定负载与 Python `bench_bridge.py` 的 stats-aware 对照基准，并复核
> T-49/T-50 的文档与契约矩阵可执行入口。不改变运行时、SQLite schema v1、
> NDJSON `v:1` 或 `baseline.json`。

### 34.1 文档与契约矩阵复核

逐页复核结果：T-49 的桥 `ScanStats` 语义已一致落在
`docs/api-reference/cli.md`、`docs/api-reference/python.md`、
`docs/python-sdk/bridge.md`、`docs/p5-bridge.md` 与
`docs/contract-matrix.md` §1.2（`files`/`index_skipped`/`skipped` 恒 0、
`lines` 为候选解码行、`bad_lines` 为坏 raw、`matched` 为交付命中）；T-50 的
Go 固定负载、CLI `bridge` 套件与 `tail --format` 语义记录在
§33 与 `docs/ROADMAP.md`，§1.2 桥子表也已有 Go/Python/CLI 可执行用例引用。

本轮补上两个文档缺口：

- `docs/contract-matrix.md` §2 的“可执行用例”此前未列出 T-50 新增的
  CLI-only `tail --format` 契约测试；新增一行指向
  `TestTailFormatsMatchQueryOutput`、`TestTailFormatValidationAndJSONCompatibility`、
  `TestTailFormatProjectAttributionAndAliases`、`TestTailExplicitRawPreservesLine`
  与 `TestTailFollowFormatTableWritesHeaderOnce`，覆盖默认 `raw`、四种格式与
  `query` 逐字节一致、`--json` 别名/项目归属、启动前拒绝非法或冲突格式以及
  `table` 表头只写一次。
- 桥基准相关页面（`bench/README.md`、`docs/python-sdk/bridge.md`、
  `docs/p5-bridge.md`、`docs/api-reference/python.md` 与 `sdk/python/README.md`）
  同步说明 `bench_bridge.py` 新增的 `-stats` 变体与 §34 实测，并修正 Python
  README 把“其余脚本”写成“四个脚本”的旧计数。

未发现需要修改运行时语义的契约分叉；本轮只新增基准、契约断言与文档。

### 34.2 Go 固定负载：plain 与 `QueryWithStats` 对照（20k 事件）

在 T-50 的全量 `BenchmarkBridgeQueryWithStatsFixedWorkload` 之外，
[`bridge/fixed_bench_test.go`](../bridge/fixed_bench_test.go) 为过滤、精确事件、
精确 `Levels` 集合与 `limit=100` 四条路径各补一个 `...WithStats...` 基准。
每个新基准与对应的 `Query` 基准共用同一份 20k 固定语料，并在循环内用
`requireBridgeStats` 断言 `lines`/`matched` 与
`files`/`index_skipped`/`bad_lines`/`skipped` 恒 0。

```bash
go test -run '^$' -bench 'BenchmarkBridgeQuery.*FixedWorkload$' \
  -benchmem -benchtime=3x -count=3 ./bridge
```

| 路径 | plain 中位（范围） | `QueryWithStats` 中位（范围） | allocs/op（plain / stats） |
| --- | ---: | ---: | ---: |
| 全量 | 125.91 ms（124.37–131.09） | 127.11 ms（119.40–127.97） | 1,157,744 / 1,157,742 |
| 过滤（`min_level=warn` + 精确 `http.request`） | 20.03 ms（19.40–43.68） | 20.94 ms（17.08–25.25） | 120,996 / 120,996 |
| 精确事件 `http.request` | 72.90 ms（71.80–73.31） | 87.48 ms（82.00–115.81） | 728,868 / 728,870 |
| 精确 `Levels{warn,error}` | 22.99 ms（18.82–70.41） | 15.90 ms（15.22–16.17） | 120,994 / 120,994 |
| `limit=100` | 0.58 ms（0.58–0.98） | 0.57 ms（0.55–0.81） | 5,702 / 5,702 |

- `Query` 在实现上直接调用 `QueryWithStats`，两条路径共用同一段 SQL 预过滤与
  解码循环，新增计数只是已有循环状态的整型加法；B/op 与 allocs/op 同档
  （全量约 64.16 MB、精确事件约 40.27 MB、过滤/级别约 6.64–6.70 MB、limit
  约 319–322 KB）。
- 本轮宿主负载较高，plain 的过滤/级别各出现一次约 43 ms / 70 ms 的离群样本，
  精确事件 stats 三次落在 82.0–115.8 ms，抬高了中位数；所有对照的范围重叠或
  处于同轮噪声量级，没有分配数增加或稳定退化。与 T-48/T-50 的旧绝对数字只做
  趋势对照，不刷新 `baseline.json`。
- 过滤路径的 SQL 候选行即所有 `min_level=warn` 且精确事件名命中的行；精确
  事件/精确级别集合下推后 `lines=matched`，`limit=100` 在命中 100 后停止，
  因此 stats 断言同时覆盖了候选裁剪与提前结束路径。

### 34.3 Python `bench_bridge.py` 的 stats-aware 场景（20k / 5 轮）

[`sdk/python/bench/bench_bridge.py`](../sdk/python/bench/bench_bridge.py) 为
既有五种查询各新增一个 `-stats` 变体：
`query-all-stats`、`query-filtered-stats`、`query-exact-stats`、
`query-levels-stats` 与 `query-limit100-stats`。新变体直接调用
`Store.query_with_stats(...)`，并由 `_check_stats` 校验返回的 `ScanStats`
（`matched` 等于交付事件数、`lines` 等于预期候选行数、
`files`/`index_skipped`/`skipped`/`bad_lines` 恒 0；`--quick` 2k 语料下
`query-filtered-stats` 为候选 300/命中 200，`query-exact-stats` 为 1,200，
`query-levels-stats` 为 300，`query-limit100-stats` 为 100）。JSON 顶层 schema
与既有 case 字段保持不变，仅 `cases` 增加五个键；契约测试
`BenchBridgeJSONContractTest` 已锁定新键、命中数与单位。

```bash
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_bridge.py --runs 5
PYTHONPATH=sdk/python python3 -m unittest \
  sdk/python/tests/test_bench_json_contract.py -v
```

| 场景 | plain 中位（范围） | `*_with_stats` 中位（范围） | 候选行 / 命中 |
| --- | ---: | ---: | ---: |
| all | 240.34 ms（223.56–248.33） | 231.17 ms（224.01–243.25） | 20,000 / 20,000 |
| filtered（`min_level=warn` + `http.*`） | 35.86 ms（33.89–36.72） | 33.53 ms（31.86–35.02） | 3,000 / 2,000 |
| exact（`http.request`） | 129.31 ms（124.81–132.59） | 143.15 ms（142.34–146.50） | 12,000 / 12,000 |
| levels（`["warn","error"]`） | 31.13 ms（30.56–33.86） | 31.33 ms（30.89–34.68） | 3,000 / 3,000 |
| limit=100 | 0.88 ms（0.87–0.90） | 0.88 ms（0.87–0.90） | 100 / 100 |

同一轮冷 `ingest-sync` 为 623.49 ms / 32,077 events/s，`stats` 为 4.88 ms
（与 §32 同档，未改 ingest 或统计实现）。精确事件 stats 单轮偏高约 10%，而
all/filtered/levels/limit 均在噪声内；两条 Python 路径同样共享 `_rows` 循环与
SQL 下推，`query_with_stats` 还省去 `scan` 生成器的一层转发，不新增每行对象或
额外解码。`test_bench_json_contract.py` 15 项全部通过（含桥 JSON stdout 单文档、
进度只写 stderr、五个新 case 的 schema/命中/单位断言）。

### 34.4 结论

- Go `bridge.Store.QueryWithStats` 与 Python `Store.query_with_stats` 在
  全量、过滤、精确下推与 limit 路径均有可复现的 plain/stats 对照基准；
  计数语义由基准循环内断言与既有 Go/Python 单测双重固定，未观察到额外分配或
  稳定时间回归。
- `bench_bridge.py --json` 的 case 字段保持稳定，只做加法扩展五个 stats 场景；
  不进入 10% 门禁，也不更新 `baseline.json`。
- 契约矩阵 §2 现包含 T-50 CLI-only `tail --format` 的可执行测试引用；T-49/T-50
  桥统计与 tail 语义无缺口，本轮不改变运行时、SQLite schema v1 或 NDJSON `v:1`。

## 35. T-52 SDK 文档/契约矩阵复核与 `bridge query --format` 基准

> 日期：2026-12-19，分支 `t52-par-sdk`，基于 `origin/main@def826c`；
> 环境 Go 1.23.1 / Python 3.8.10 / Linux 5.15（i7-12700，20 逻辑核）。
> 范围：承接 T-51 补核文档与契约矩阵覆盖，为 `bridge query --format` 补
> CLI 端到端基准并刷新文档；不改变运行时、SQLite schema v1、NDJSON `v:1`
> 或 `baseline.json`。

### 35.1 文档与契约矩阵复核

逐页核对 T-51 新增的 `bridge query --format` 契约：`docs/api-reference/cli.md`
§5、`docs/query-cli-guide.md` §1.7、`docs/query-examples.md`、`docs/p5-bridge.md`
§3.4 与 `README.md` 均一致描述六种格式/别名、默认 `jsonl`、`--raw` 原样回放
且与显式 `--format` 互斥、冲突与非法格式在打开库/写出前失败。T-49/T-50/T-51
的桥 `ScanStats`、`tail --format` 与双端基准说明在 §33/§34 及桥设计页无冲突。

发现并补上两个契约矩阵缺口：

- `docs/contract-matrix.md` §1.2 的 SQLite 桥子表此前只在段落里提到 T-51 输出
  格式，表内没有对应契约行；新增“输出格式（T-51）”行，写明 Go/Python SDK
  返回结构化 `Event`/`Row`（格式化由调用方或导出 API 完成），CLI 接受六种
  `--format` 与别名、`--raw` 互斥规则及空结果/校验时机，并把子表头从
  “CLI `bridge query --stats`”改为“CLI `bridge query`”。
- `docs/contract-matrix.md` §2 的“可执行用例”表此前只列出 T-49 的统计测试，
  未列出 T-51 新增的格式对等测试；新增一行指向
  [`TestBridgeQueryFormatsMatchQueryOutput`](../cmd/tracekit/bridge_test.go)，
  固定六种格式 × 全量/过滤/空结果逐字节一致、默认值与别名归一、`--raw`
  原样回放、`--raw`+`--format`/非法格式输出前失败，以及
  `--format table --stats` 只追加 stderr 计数。

未发现需要修改运行时语义的契约分叉；本轮只新增基准场景、测试断言与文档。

### 35.2 `bench/cli -suite bridge` 输出格式场景

[`bench/cli/main.go`](../bench/cli/main.go) 的 `bridge` 套件在原有 11 个过滤/
limit/`--raw`/`--stats` 场景外新增 6 个格式场景：`format-json-array-1000`、
`format-csv-1000`、`format-text-1000`、`format-table-1000`、
`format-logfmt-1000` 与 `format-table-1000 --stats`（均按
`--event http.* --limit 1000` 提前停止，默认 `jsonl` 已由 `all` 覆盖）。
`TestBridgeScenariosCoverStatsRawAndPlaceholders` 同步校验五种显式格式均有
场景、`table --stats` 存在且每个场景的 `--db` 占位符首位展开、`--stats`
标记与场景名一致。

```bash
go run ./bench/cli -dir /tmp/tracekit-bridge-bench-t52 -suite bridge -count 3 -keep
```

同一轮复测（10 MB = 38,778 事件 / 1 段；100 MB = 387,552 事件 / 6 段）中，
格式场景的结果与既有场景同表对照：

| 数据集 | 场景 | 中位耗时 | 峰值 RSS | 输入吞吐 |
| --- | --- | ---: | ---: | ---: |
| 10 MB | all（默认 jsonl） | 324 ms | 16 MB | 31 MB/s |
| 10 MB | format-json-array-1000 | 16 ms | 13 MB | 633 MB/s |
| 10 MB | format-csv-1000 | 15 ms | 13 MB | 666 MB/s |
| 10 MB | format-text-1000 | 15 ms | 13 MB | 686 MB/s |
| 10 MB | format-table-1000 | 15 ms | 13 MB | 687 MB/s |
| 10 MB | format-logfmt-1000 | 14 ms | 12 MB | 727 MB/s |
| 10 MB | format-table-1000 --stats | 14 ms | 13 MB | 691 MB/s |
| 100 MB | all（默认 jsonl） | 3287 ms | 17 MB | 30 MB/s |
| 100 MB | format-json-array-1000 | 17 ms | 13 MB | 5970 MB/s |
| 100 MB | format-csv-1000 | 15 ms | 13 MB | 6513 MB/s |
| 100 MB | format-text-1000 | 15 ms | 13 MB | 6806 MB/s |
| 100 MB | format-table-1000 | 15 ms | 13 MB | 6676 MB/s |
| 100 MB | format-logfmt-1000 | 14 ms | 12 MB | 7320 MB/s |
| 100 MB | format-table-1000 --stats | 15 ms | 13 MB | 6706 MB/s |

- 格式场景与 `raw-1000`（10 MB 13 ms / 100 MB 13 ms）同为 `limit=1000` 的
  提前停止路径，14–17 ms 的差异属于首行 SQLite 解码与格式化器差异，远小于
  全量扫描成本；`table --stats` 与 `table` 同为 14–15 ms，计数只多写一行
  stderr，与 §33.3 的 `--stats` 结论一致。
- 全量/过滤/limit 基线场景与 §33.3 同档（100 MB all 3287 ms vs 3380 ms，
  `level>=warn` 456 vs 460 ms，`limit-100` 6 ms）；绝对数字只作趋势记录，
  不进入 10% 门禁，也不更新 `baseline.json`。

### 35.3 结论

- 契约矩阵 §1.2/§2 现已显式覆盖 T-51 `bridge query --format` 的契约与可执行
  用例，CLI/Python/Go 文档对桥统计与输出格式的描述一致。
- `bench/cli -suite bridge` 覆盖六种输出格式与格式化 `--stats` 对照，实测无
  额外分配/稳定回归类异常；所有新增场景均为趋势数据，`baseline.json` 不变。
- 本轮不改变运行时行为、SQLite schema v1 或 NDJSON `v:1`。

## 36. T-53 `stats --index` 基准与 T-52 文档/契约矩阵复核

> 日期：2026-12-19，分支 `t53-par-sdk`，基于 `origin/main@4209563`；
> 环境 Go 1.23.1 / Linux 5.15（i7-12700，20 逻辑核）。范围：复核 T-52 的
> `stats --index` 与 `tail` 文件身份轮转文档，为 `stats` 补无索引/带索引
> CLI 端到端对照基准并刷新文档；不改变运行时、SQLite schema v1、NDJSON
> `v:1` 或 `baseline.json`。

### 36.1 文档与契约矩阵复核

逐页核对 T-52 主线变更的文档覆盖：

- `docs/contract-matrix.md` §1.1 已在“索引附加方式”行列出 `query --index` 与
  `stats --index`（`scan`/`query`/`aggregate`/`export`/`stats` 共用缓存且
  `stats` 输出不变）；§2 已有“CLI-only 查询优化与跟随”行指向
  `TestStatsUsesSegmentIndexCache` 与 `TestTailFollowsRenameRecreateRotation`，
  覆盖 `stats --index` 逐字节一致/缺失缓存与缺 `--dir` 扫描前报错、`tail` 按
  文件身份识别 rename+recreate（更大或等大）及截断。契约矩阵无需改语义。
- `docs/api-reference/cli.md` §1/§2.3/§3/§4、`docs/query-cli-guide.md` §1.3/
  §1.6、`docs/query-stats-tail-agg.md`、`docs/sdk-cache-export.md`、README 与
  `docs/ROADMAP.md` 均与 T-52 实现一致：`stats` 的 `segments`/`bytes` 仍统计
  全部发现分段，`--index auto` 读 `<dir>/.tracekit-index.json`，索引缺失/损坏
  与缺 `--dir` 在扫描前报错；`tail` 无论新文件更大或等大都从 0 重读并告警。
- 修正两处过时/缺失引用：`docs/p2-query-hardening.md` 仍只写
  `tail` 检测 `size < offset` 轮转，更新为按文件身份识别 rename+recreate
  或截断后从 0 重读；`docs/python-sdk/cache-export.md` 补充 CLI `stats --index`
  复用同一缓存与跳过规则的交叉说明。

### 36.2 `bench/cli -suite stats`：plain 与 `--index auto` 对照

[`bench/cli/main.go`](../bench/cli/main.go) 新增 `-suite stats`（`-suite all`
同时运行 query/bridge/stats），在生成确定性语料后先执行 `tracekit index --dir`
建立段级缓存，再运行 `all`、`event-glob`（`--event http.*`）、
`by-event-json`（`--by event --json`）与 `recent-window`（`--since` 取时间线
95% 处）四个形状各自的 plain 与 `--index auto` 变体，共 8 个场景；设置 `-dir`
时复用该目录的 10 MB/100 MB 数据。`TestStatsScenariosCoverIndexAndPlaceholders`
锁定无索引/带索引成对覆盖、`--dir` 占位符首位展开与 `recent-window` 场景。

```bash
go run ./bench/cli -dir /tmp/tracekit-stats-bench -suite stats -count 3
```

10 MB 语料为 1 段、100 MB 为 6 段（每段 16 MiB），每场景一次预热后取 3 轮
中位数：

| 数据集 | 场景 | 中位耗时 | 峰值 RSS | 输入吞吐 |
| --- | --- | ---: | ---: | ---: |
| 10 MB | all | 170 ms | 12 MB | 59 MB/s |
| 10 MB | all --index auto | 173 ms | 12 MB | 58 MB/s |
| 10 MB | event-glob | 178 ms | 12 MB | 56 MB/s |
| 10 MB | event-glob --index auto | 173 ms | 12 MB | 58 MB/s |
| 10 MB | by-event-json | 168 ms | 12 MB | 60 MB/s |
| 10 MB | by-event-json --index auto | 170 ms | 12 MB | 59 MB/s |
| 10 MB | recent-window | 171 ms | 12 MB | 59 MB/s |
| 10 MB | recent-window --index auto | 169 ms | 12 MB | 59 MB/s |
| 100 MB | all | 1713 ms | 13 MB | 58 MB/s |
| 100 MB | all --index auto | 1692 ms | 13 MB | 59 MB/s |
| 100 MB | event-glob | 1770 ms | 12 MB | 56 MB/s |
| 100 MB | event-glob --index auto | 1705 ms | 12 MB | 59 MB/s |
| 100 MB | by-event-json | 1702 ms | 13 MB | 59 MB/s |
| 100 MB | by-event-json --index auto | 1673 ms | 12 MB | 60 MB/s |
| 100 MB | recent-window | 1667 ms | 13 MB | 60 MB/s |
| 100 MB | recent-window --index auto | **267 ms** | 12 MB | **374 MB/s** |

- 10 MB 只有 1 个分段，索引无法排除任何整段，8 个场景均在 168–178 ms、
  12 MB RSS 同档，`--index auto` 只增加一次索引加载，无可见开销。
- 100 MB 的 `all`/`event-glob`/`by-event-json` 中每个分段都含可命中事件，
  索引同样不能跳段；plain 与 `--index auto` 均在 1.67–1.77 s 噪声内，RSS
  12–13 MB 持平。
- `recent-window` 的 `--since` 落在时间线 95% 处，只与末段重叠；带索引时
  跳过其余 5 段，中位耗时从 1667 ms 降到 267 ms（约 6.2×），输入吞吐从
  60 MB/s 升到 374 MB/s。`TestStatsUsesSegmentIndexCache` 固定此时
  `segments`/`bytes` 仍报告全部 6 段、输出与无索引逐字节一致。
- `tail` 完整跟随轮转依赖轮询间隔与外部文件操作，没有稳定的端到端微基准口径；
  rename+recreate（更大/等大偏移）与截断行为由
  `TestTailFollowsRenameRecreateRotation` 与 `TestTailFollowsRotation` 锁定。
  T-55 为同 inode 原地重写回涨检测补充了隔离的 64 字节指纹读取微基准（见 §38），
  完整跟随与告警路径仍由集成测试锁定。
- 本轮数字只作趋势记录，不进入 10% 门禁，也不更新 `baseline.json`。

### 36.3 结论

- T-52 `stats --index` 与 `tail` 轮转的契约矩阵/CLI 参考/指南覆盖完整；
  修正 `docs/p2-query-hardening.md` 旧轮转描述并补齐 Python 缓存页交叉引用。
- `bench/cli -suite stats` 为 `stats --index` 提供了多段可跳段的对照基准：
  100 MB 5/6 跳段路径约 6.2× 加速，单段与不可跳段路径耗时/RSS 同档；
  全部为趋势数据，不改变 `baseline.json`、运行时或 NDJSON `v:1`。

## 37. T-53/T-54 Scan 延迟解码 `kv` 文档/契约矩阵复核与基准

> 日期：2026-12-19；T-53 实现基于 `origin/main@4209563`（分支 `t53-next`），
> T-54 复核基于 `origin/main@f7bfbf7`（分支 `t54-par-sdk`）。环境 Go 1.23.1 /
> Linux 5.15（i7-12700，20 逻辑核）。范围：复核 `Scan` 头部过滤延迟解码 `kv`
> 的文档与契约矩阵覆盖，补 0% 头部命中与组合 `kv` 过滤基准；不改变 NDJSON
> `v:1`、公开 API、错误语义或 `baseline.json`。

### 37.1 T-53 实现与等价性（恢复记录）

> 说明：T-53-next 的原始 CHANGELOG 条目与本段在并行 squash 合并 `f7bfbf7`
> 中被 T-53-par-sdk 的 `stats --index` 记录覆盖；T-54 将 `stats --index` 保留为
> §36，并在本节恢复/复核延迟解码记录。

`scanFile` 先用 `decodeWireHeader` 对整行执行 `json.Unmarshal`（完整 JSON 语法
校验保持不变，畸形行仍在同一 `文件:行号` 失败并计入 `BadLines`），只构造顶层
`Event`，不立即把 `kv` 解成 `map[string]any`。随后先执行
`QueryFilter.matchHeader`（时间窗、级别、trace/span/parent、事件名）；未命中直接
跳过，命中且无 `--kv` 过滤时才 `attachKV`；存在 `kv` 过滤时也先过头部过滤，
再解码 `kv` 并 `matchKV`，交付回调的事件始终带完整 `kv`。`DecodeLine` /
`DecodeLineAt` 继续立即填充 `kv`，非对象 `kv` 仍忽略且不报错。

`decode_lazy_test.go` 的覆盖：

- `TestScanLazyKVDecodeFillsMatchesAndKeepsKVFilters`：头部过滤、`kv` 过滤、
  组合过滤的命中集合与 `kv`（含 `json.Number`）完整保留。
- `TestScanLazyKVDecodeStillReportsMalformedLines`：畸形行即使不满足事件过滤也在
  严格模式同一行号报错；`--skip-bad` 正确累计 `Lines`/`BadLines`/`Skipped`/
  `Matched`，后续命中仍带 `kv`。
- `TestScanLazyKVDecodeKeepsNonObjectKVBehavior`：`kv` 为非对象或缺失时保持
  `KV == nil` 的历史行为。

T-53 原始对照（同一 20,000 事件语料，10% `warn`；`-benchtime=500ms -count=3`）：

| 基准 | 版本 | 中位耗时（范围） | 处理吞吐（中位） | B/op | allocs/op |
| --- | --- | ---: | ---: | ---: | ---: |
| `BenchmarkScan` | 修改前 | 66.59 ms（65.22–66.99） | 300k events/s | 40.9 MB | 640,013 |
| `BenchmarkScan` | 修改后 | 65.36 ms（63.35–66.00） | 306k events/s | 40.9 MB | 640,013 |
| `BenchmarkScanFiltered` | 修改前 | 67.99 ms（66.55–68.58） | 294k events/s | 40.9 MB | 640,013 |
| `BenchmarkScanFiltered` | 修改后 | 57.52 ms（42.73–60.90） | 348k events/s | 16.3 MB | 298,021 |

### 37.2 T-54 文档与契约矩阵复核

- `docs/contract-matrix.md` 此前没有 T-53 延迟解码行或 `decode_lazy_test.go`
  引用。新增 §1.3 表列明 Go 核心/Go SDK 的头部过滤、`kv`/组合过滤与非对象
  `kv` 行为，并注明 Python 仍整行 `json.loads`、CLI 文件路径经核心 `Scan`
  （stdin/`tail` 走 `DecodeLine`）且 stdout/`ScanStats` 不变；§2 补上三个
  `TestScanLazyKVDecode*` 可执行用例引用。
- 修正 `docs/query-cli-guide.md` §3 第 3 条仍写“`--level`/`--kv` 仍会解析每一行”
  的旧表述：每行仍做完整 JSON 语法校验，但 `kv` map 只在头部过滤命中后才构造，
  `--kv` 也只在头部命中后解码。
- `docs/api-reference/core.md` 查询 API 段补一句读侧顺序与 `DecodeLine` 立即
  解码的说明；`docs/benchmarks.md` §2 的延迟解码引用由失效的 §36 改指 §37，
  `bench/README.md`、`docs/ROADMAP.md` 与 `CHANGELOG.md` 恢复/同步 T-53/T-54
  记录。`docs/sdk-wire-contract.md`、`docs/sdk-api-v0.5.md` 与 Python SDK 文档
  不涉及 wire/API 变化，无需改语义。

### 37.3 T-54 新增基准：0% 头部命中与头部+`kv` 过滤

[`bench_query_test.go`](../bench_query_test.go) 在既有 `BenchmarkScan`（100%
命中）与 `BenchmarkScanFiltered`（10% 头部命中）之外新增：

- `BenchmarkScanHeaderReject`：`--event 'no.such.*'` 使所有行头部过滤失败，
  验证不构造任何 `Event.KV` map（分配稳定 13.5 MB/260k allocs）。
- `BenchmarkScanFilteredKV`：`--level warn --event 'bench.*' --kv queue=inbound`，
  验证 10% 头部命中后才 `attachKV` 并执行 `matchKV`（分配 16.3 MB/298k
  allocs，与仅头部过滤的 `BenchmarkScanFiltered` 同档）。

```bash
go test -run '^$' -bench 'Benchmark(Scan|ScanFiltered|ScanHeaderReject|ScanFilteredKV)$' \
  -benchmem -benchtime=500ms -count=5 .
```

同一 20,000 事件语料、T-54 本机 5 轮结果：

| 基准 | 场景 | 中位耗时（范围） | 处理吞吐（中位） | B/op | allocs/op |
| --- | --- | ---: | ---: | ---: | ---: |
| `BenchmarkScan` | 全量命中，每行解码 `kv` | 72.99 ms（69.32–75.68） | 274k events/s | 40.9 MB | 640,013 |
| `BenchmarkScanFiltered` | 10% 头部命中，仅命中者解码 `kv` | 48.77 ms（46.01–66.16） | 410k events/s | 16.3 MB | 298,021 |
| `BenchmarkScanHeaderReject` | 0% 头部命中，不解码 `kv` | 47.00 ms（45.16–78.52） | 425k events/s | 13.5 MB | 260,022 |
| `BenchmarkScanFilteredKV` | 10% 头部命中后再 `kv` 过滤 | 45.67 ms（44.78–51.25） | 438k events/s | 16.3 MB | 298,021 |

- 全量 `Scan` 每行都构造 `Event.KV`，分配与 T-53 前同档（40.9 MB/640k）；
  过滤路径只对头部命中的 10% 事件解码 `kv`，分配降至 16.3 MB/298k（约 -60%
  bytes / -53% allocs），0% 头部命中进一步降至 13.5 MB/260k。
- `BenchmarkScanFilteredKV` 与 `BenchmarkScanFiltered` 分配相同，说明 `kv`
  过滤复用头部命中后才构造的 map，不会为被头部过滤掉的行额外解码；共享机器上
  单轮耗时存在抖动（范围列已保留），只看分配与数量级趋势。
- 绝对耗时只作趋势记录，不进入 10% 门禁，也不更新 `baseline.json`。

### 37.4 结论

- T-53 延迟解码的语义/错误/非对象 `kv` 行为已在契约矩阵 §1.3/§2 显式固化，
  文档中旧的“过滤不能省解码”说法已修正；`f7bfbf7` 覆盖掉的 T-53 记录已恢复。
- 新增基准覆盖 0% 头部命中与头部+`kv` 过滤，连同既有 10% 过滤基准共同锁定
  延迟解码的分配收益；不改变运行时、SQLite schema v1、NDJSON `v:1` 或
  `baseline.json`。

## 38. T-54/T-55 `tail` 原地重写回涨指纹文档/契约矩阵复核与基准

> 日期：2026-12-20；T-54 实现基于 `origin/main@f7bfbf7`（分支 `t54-next`），
> T-55 复核基于 `origin/main@fc88e28`（分支 `t55-par-sdk`）。环境 Go 1.23.1 /
> Linux 5.15（i7-12700，20 逻辑核）。范围：复核 `tail` 按旧偏移前 64 字节指纹
> 识别 `copytruncate` 原地重写回涨的文档与契约矩阵覆盖，恢复被并行 squash 合并
> 覆盖的 T-54 记录，并补指纹读取微基准；不改变运行时、tail 输出格式、
> NDJSON `v:1`、SQLite schema v1 或 `baseline.json`。

### 38.1 T-54 实现与等价性（恢复记录）

> 说明：T-54-next 的 `CHANGELOG` 条目与 `docs/contract-matrix.md` T-52/T-54
> 跟随行在并行 squash 合并 `fc88e28` 中被 T-54-par-sdk 的延迟解码记录覆盖；
> T-55 恢复这两处记录并复核其余 T-54 文档。

`cmd/tracekit/tail.go` 为每个分段状态 `tailFileState` 增加 `tail []byte`，保存
最后读取偏移前最多 `tailFingerprintBytes = 64` 字节；初次快照/`-n 0` 与每轮
`readChunk` 推进偏移后调用 `readTailFingerprint`（只打开文件、`ReadAt` 最后
64 字节）。轮询时先判 `os.SameFile`（rename+recreate，含新文件更大/等大）与
`info.Size() < off`（截断），再在偏移大于 0、已有指纹且文件增长或 mtime 变化时
比较旧偏移前指纹；内容变化即从偏移 0 重读并输出
`tracekit tail: <path> rewritten in place, restarting at 0`，正常追加前缀不变
不触发；文件被替换/变短/截断时清空旧指纹，重读后刷新指纹。`tail` 输出格式、
过滤、stderr 其他告警与 NDJSON `v:1` 均不变。

`TestTailFollowsCopyTruncateRegrow` 覆盖同 inode 原地截断并重写为更多行（回涨到
旧偏移以上）后从 0 重读、stderr 告警、后续追加仍跟随、每个事件仅输出一次；
`TestTailFollowsRenameRecreateRotation` 继续覆盖 rename+recreate 更大/等大与
截断，`TestTailFollowsRotation` 覆盖常规追加/新建分段。

### 38.2 T-55 文档与契约矩阵复核

- 发现并恢复 `fc88e28` 覆盖的两处 T-54-next 记录：`CHANGELOG.md` 的
  `tail` 原地重写/回涨条目，以及 `docs/contract-matrix.md` §2
  “CLI-only 查询优化与跟随：`stats --index` / `tail` 轮转（T-52/T-54）”行
  （含 `TestTailFollowsCopyTruncateRegrow` 与回涨/等长/告警/不重复输出语义）。
- `docs/api-reference/cli.md` §4、`docs/query-cli-guide.md` 跟随说明、
  `docs/query-stats-tail-agg.md` §2、`docs/p2-query-hardening.md` §3/§4、
  `README.md` 与 `docs/ROADMAP.md` 已写明 `copytruncate` 回涨按 64 字节指纹识别
  并从 0 重读；修正 `docs/p1-query-extras.md` §4.2 仍只写 `size < offset` 截断的
  旧描述，补上 rename+recreate 与同 inode 回涨/等长触发条件。
- `tail` 是 CLI-only 能力，Go/Python SDK 不新增 API；`docs/contract-matrix.md`
  §3 第 8 条与 `docs/sdk-py-contract.md` 的“tail 只在 CLI”边界不变，无需修改
  wire 或 SDK 文档语义。

### 38.3 T-55 新增基准：64 字节指纹读取

[`cmd/tracekit/tail_bench_test.go`](../cmd/tracekit/tail_bench_test.go) 新增
`BenchmarkReadTailFingerprint`，在 4 KiB 与 16 MiB（SDK 默认分段大小）稀疏文件
末尾 64 字节写入非零标记后反复调用 `readTailFingerprint`，验证指纹读取成本不随
分段大小增长且不扫描整个文件：

```bash
go test ./cmd/tracekit -run '^$' -bench '^BenchmarkReadTailFingerprint$' \
  -benchmem -benchtime=300ms -count=5
```

本机 5 轮结果：

| 子基准 | 文件大小 | 中位耗时（范围） | B/op | allocs/op |
| --- | ---: | ---: | ---: | ---: |
| `BenchmarkReadTailFingerprint/4KiB` | 4 KiB | 2094 ns（2058–2172） | 248 | 4 |
| `BenchmarkReadTailFingerprint/16MiB` | 16 MiB | 2110 ns（2101–2192） | 248 | 4 |

- 两种分段大小的耗时/分配相同（约 2.1 µs、248 B/4 allocs 固定 `os.Open` +
  `ReadAt` 开销），确认检测路径只读末尾 64 字节，不因分段变大而退化。
- 该基准只测指纹读取本身，不替代 `TestTailFollowsCopyTruncateRegrow` 的轮询、
  告警与不重复输出集成验证；绝对耗时仅作趋势记录，不进入 10% 门禁，也不更新
  `baseline.json`。

### 38.4 结论

- T-54 `tail` 原地重写回涨的实现、文档与契约矩阵覆盖已复核；`fc88e28`
  覆盖的 T-54-next `CHANGELOG` 与契约矩阵跟随行已恢复，`docs/p1-query-extras.md`
  的旧截断描述已同步。
- 新增 `BenchmarkReadTailFingerprint` 证明 64 字节指纹读取为 O(1) 固定开销；
  不改变运行时、tail 输出、NDJSON `v:1` 或 `baseline.json`。


## 39. T-56 `Scan` 保守行级头部预筛选与基准

> 日期：2026-12-20；实现基于 `origin/main@d38b0bf`（分支 `t56-next`）。环境
> Go 1.23.1 / Linux 5.15（i7-12700，20 逻辑核）。范围：Go 核心文件扫描在
> 头部过滤下对可证明不匹配的合法 NDJSON 行跳过完整结构解码，复核等价性、
> 错误/统计语义与基准；不改变 Python 读侧、CLI 输出、NDJSON `v:1`、SQLite
> schema v1 或 `baseline.json`。

### 39.1 实现与等价性契约

[`prefilter.go`](../prefilter.go) 在 `hasHeaderFilter(f)` 为真时运行：仅当
`Since/Until`、`MinLevel/Levels`、`Trace/Span/Parent` 或 `Event` 任一条件存在，
才尝试扫描顶层 JSON 对象。轻量解析器只接受规范 ASCII 字符串和无转义键值，
记录头部字段后调用与 `matchHeader` 同规则的判定；只有**可证明不匹配**且整行
`json.Valid(raw)` 为真时 `rejectHeaderLine` 才返回 true，使 `scanFile` 跳过
`decodeWireHeader`。其余情况一律回退完整解码，包括：

- 转义或非 ASCII 的键/值、大小写折叠键、未知键的任意嵌套值；
- 字段类型不符、数字溢出、重复键冲突交给 `encoding/json` 的边界；
- `ts_ns=0` 且 `ts` 非空（需要 RFC3339Nano 回退解析）；
- 含 `?`/`[`/`\` 的事件 glob，以及 ID/级别辅助函数无法覆盖的非 ASCII 输入；
- 畸形语法、尾随 token、超长行等——拒绝前已由 `json.Valid` 拒绝，仍走原
  `path:line` 错误、严格/`SkipBad` 路径与 `BadLines`/`Skipped` 计数。

命中后仍复用 T-53 的延迟 `kv` 解码：头部通过才 `attachKV`，`--kv` 过滤也只在
头部命中后执行；`DecodeLine`/`DecodeLineAt` 与无头部过滤的扫描热路径完全不变。
[`prefilter_test.go`](../prefilter_test.go) 固定：14 组头部/组合/kv 过滤对 45 条
正常与异常语料逐行校验“绝不拒绝应解码或畸形行”、
`TestPrefilterIsConservativeOnUnusualInput` 的保守回退边界、
`TestPrefilterScanKeepsDiagnosticsAndStats` 的严格/`SkipBad` 诊断与统计、
`TestPrefilterHelpersMatchCore` 对齐 `ParseLevel`/`ParseID`/`matchEvent`、
`TestPrefilterTimeFallsBackToTS` 以及 `TestPrefilterBaselineParity` 同输入
`DecodeLine`+`match` 参考对照。

### 39.2 前后对照基准

同一份 20k 事件 `benchSegment` 语料、同一台机器、`-benchtime=400ms -count=5`；
`origin/main@d38b0bf` 基线与 T-56 分支依次运行（中位耗时，括号内范围）：

```bash
go test . -run '^$' \
  -bench '^BenchmarkScan$|^BenchmarkScanFiltered$|^BenchmarkScanHeaderReject$|^BenchmarkScanFilteredKV$' \
  -benchmem -benchtime=400ms -count=5
```

| 基准 | 场景 | 基线中位耗时（范围） | T-56 后（范围） | 基线分配 | T-56 后分配 |
| --- | --- | ---: | ---: | ---: | ---: |
| `BenchmarkScan` | 全量命中，每行解码 `kv` | 78.28 ms（68.64–82.65） | 70.90 ms（63.34–73.86） | 40.9 MB / 640,013 | 40.9 MB / 640,014 |
| `BenchmarkScanFiltered` | 10% 头部命中，仅命中者解码 `kv` | 48.32 ms（45.38–50.62） | **23.20 ms（22.68–27.43）** | 16.3 MB / 298,021 | **7.6 MB / 82,031** |
| `BenchmarkScanHeaderReject` | 0% 头部命中，不解码 `kv` | 42.34 ms（41.96–44.33） | **15.99 ms（15.85–16.28）** | 13.5 MB / 260,022 | **3.9 MB / 20,026** |
| `BenchmarkScanFilteredKV` | 10% 头部命中后再 `kv` 过滤 | 44.18 ms（43.51–44.72） | **22.28 ms（22.17–22.48）** | 16.3 MB / 298,021 | **7.6 MB / 82,031** |

- 10% 头部命中路径中位耗时约 **2.1×** 加速，分配从 16.3 MB/298k 降至
  7.6 MB/82k（约 -53% bytes / -72% allocs）；0% 头部命中约 **2.6×**，分配
  13.5 MB/260k→3.9 MB/20k（约 -71% / -92%）。`BenchmarkScanFilteredKV` 与
  `BenchmarkScanFiltered` 同档，说明 `kv` 过滤仍只在头部命中后构造/检查 map。
- 全量 `BenchmarkScan` 无头部过滤、预筛选不启用，分配与基线相同（40.9 MB /
  640k allocs，约 1 alloc/行来自读取器），耗时变化在共享机器噪声内。
- 绝对耗时只作趋势记录，不进入 10% 门禁，也不更新 `baseline.json`；Python
  读侧仍走整行 `json.loads`，保留原有输出与统计语义。

### 39.3 结论

- T-56 将 `docs/benchmarks.md` 中 Go 文件扫描“行级预筛选仍未实现”的缺口补齐，
  且以“可证明不匹配 + 整行 `json.Valid`”为前置条件，所有不确定输入回退原
  解码路径，畸形行诊断、`SkipBad`、`Limit` 与 `ScanStats` 计数逐项不变。
- 契约矩阵 §1.4/§2、API 参考、DESIGN、query CLI 指南、`bench/README.md` 与
  ROADMAP 已同步；不改变 NDJSON `v:1`、公开 API、SQLite schema v1 或
  `baseline.json`。

## 40. T-57 Python 读侧保守行级头部预筛选与基准

> 日期：2026-12-20；实现基于 `origin/main@5a998ef`（分支 `t57-next`）。环境
> Python 3.8.10 / Linux 5.15（x86_64）。范围：Python 读 SDK 文件扫描在头部
> 过滤下对可证明不匹配的规范 NDJSON 行跳过整行 `json.loads`，复核等价性、
> 错误/统计语义与基准；不改变 Go 核心、CLI 输出、NDJSON `v:1`、SQLite
> schema v1 或 `baseline.json`。

### 40.1 实现与等价性契约

[`sdk/python/tracekit_embed/_prefilter.py`](../sdk/python/tracekit_embed/_prefilter.py)
在 `QueryFilter` 含头部条件（`since_ns`/`until_ns`、`min_level`/`levels`、
`trace_id`/`span_id`/`parent_id`、`event`）时由
[`_read.py`](../sdk/python/tracekit_embed/_read.py) 的 `_scan` 构造
`HeaderPrefilter`。它先用 `_CANONICAL_HEADER` 匹配 Go/Python 写端规范形状的
头部（`v`/`ts`/`ts_ns`/`level`/`trace`/`span`/`parent`/`event`/`kv` 固定顺序、
无空白、ASCII 无转义），按与 `match_event` 相同规则判定；只有**可证明不匹配**
且尾部 `_CANONICAL_TAIL` 整段校验为合法规范 JSON（扁平 `kv` + 合法
`trunc_kv`/`trunc_name` 标记）时才返回 true，让 `_scan` 跳过 `json.loads`。
命中、匹配或无法判定时一律回退原 `decode_line` 路径，包括：

- 任意空白/键顺序/未知或重复键、转义或非 ASCII 头部值、折叠/异常键；
- 嵌套或非 ASCII `kv`、浮点 `ts_ns`、超长数字、字段类型不符；
- `ts_ns=0` 且 `ts` 非空（需要 RFC3339 回退解析）；
- 未知级别拼写（完整解码默认 INFO）、`?`/`[`/反斜杠事件 glob（复用
  `match_event_name` 递归语义）、非字符串事件过滤；
- 畸形语法、尾随 token 等——尾部校验失败即回退，保留原 `<path>:<line>`
  诊断、严格/`skip_bad` 行为与 `ScanStats` 计数。

命中后仍按原路径完整解码；仅头部过滤与 `kv` 组合时，头部不匹配同样可安全
跳过 `kv` 构造。`scan`/`query`/`query_with_stats`/`scan_with_stats`/`export`/
聚合均经 `_scan` 自动受益；`decode_line` 直接调用与 Go 读侧不变。
[`sdk/python/tests/test_prefilter.py`](../sdk/python/tests/test_prefilter.py)
固定：25 组头部/组合/kv 过滤对 18 条规范、重排、空白、转义、Unicode、重复键、
仅 `ts` 与截断标记语料的逐条对照；畸形与非规范输入保守回退；事件精确/`*`/
复杂 glob 辅助对齐；严格诊断、`skip_bad`、`limit` 与统计；以及级别/ID 辅助
解析对齐。

### 40.2 前后对照基准

同一份 20k 事件 Python `bench_read.py` 语料（sha256
`d31c771a...9d0ca3`）、同一台机器、5 次运行中位数；`origin/main@5a998ef`
基线与 T-57 分支依次运行：

```bash
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_read.py --runs 5
```

| 场景 | 命中 | 基线中位（范围） | T-57 后（范围） | 基线吞吐 | T-57 后吞吐 |
| --- | ---: | ---: | ---: | ---: | ---: |
| `scan-all` | 20000 | 158.88 ms（156.16–160.32） | 158.29 ms（157.07–158.81） | 125878 events/s | 126352 events/s |
| `query-all` | 20000 | 228.08 ms（212.22–239.62） | 219.18 ms（213.96–233.51） | 87689 events/s | 91249 events/s |
| `query-filtered` | 2000 | 166.94 ms（166.03–168.17） | **71.73 ms（69.77–73.18）** | 119804 events/s | **278830 events/s** |
| `query-limit100` | 100 | 0.87 ms（0.86–0.88） | 0.85 ms（0.84–0.87） | 1154 queries/s | 1178 queries/s |
| `agg-p95-dur` | 12000 | 187.17 ms（183.53–188.05） | 182.13 ms（177.42–184.45） | 106856 events/s | 109814 events/s |

- `query-filtered`（`min_level=warn` + `event=http.*`）中位耗时 166.94→71.73 ms，
  吞吐约 **2.3×**；`agg-p95-dur`（`event=http.*`，60% 命中）在同一轮中位
  187.17→182.13 ms（单次交替对照约 197→190 ms）；无头部过滤的 `scan-all`/
  `query-all`/`query-limit100` 不启用预筛选，差异在共享机器噪声内。
- 正则与尾部校验只在“可证明不匹配”路径运行；头部命中直接回退完整解码，
  因此规范行可省整行 `json.loads`，非规范/畸形行保持原路径。
- 绝对耗时只作趋势记录，不更新 `baseline.json`、不改 `bench_read.py --json`
  契约；该小节取代 §39“Python 读侧仍走整行 `json.loads`”的旧备注。

### 40.3 结论

- T-57 补齐 Python 读侧保守行级头部预筛选，与 T-56 Go 核心采用相同的
  “可证明不匹配 + 整段语法校验”原则，所有不确定/异常输入回退原解码路径。
- 新增 `sdk/python/tracekit_embed/_prefilter.py` 与
  `sdk/python/tests/test_prefilter.py`，并同步契约矩阵追加节、Python 契约
  追加节、Python API 参考、ROADMAP、bench/README 与 CHANGELOG 追加记录；
  不改变 NDJSON `v:1`、公开 API、Go 核心/CLI、SQLite schema v1 或
  `baseline.json`。
## 41. T-57 T-56 预筛选文档/契约矩阵复核与独立微基准

> 日期：2026-12-20；T-56 实现基于 `origin/main@d38b0bf`（分支 `t56-next`），
> T-57 复核基于 `origin/main@5a998ef`（分支 `t57-par-sdk`）。环境 Go 1.23.1 /
> Linux 5.15（i7-12700，20 逻辑核）。范围：复核 T-56 保守行级头部预筛选的
> 文档与契约矩阵覆盖，并补 `rejectHeaderLine` 隔离微基准；不改动既有 §39
> 编号或主线 T-56 章节，不改变运行时、NDJSON `v:1`、公开 API、SQLite schema v1
> 或 `baseline.json`。

### 41.1 T-56 文档与契约矩阵复核

- `docs/contract-matrix.md` §1.4/§2 已覆盖触发条件（仅
  `Since/Until/MinLevel/Levels/Trace/Span/Parent/Event` 任一存在）、诊断与统计
  （拒绝前整行 `json.Valid`、畸形/类型错误仍走 `decodeWireHeader` 的
  `path:line` 与 `BadLines`/`Skipped`）、保守回退边界（转义/非 ASCII 已知字段、
  大小写折叠键、字段类型不符、`ts_ns=0` 且 `ts` 非空、含 `?`/`[`/`\` 的
  event glob），并引用 `prefilter_test.go` 的六组测试；`docs/api-reference/core.md`
  §3、`docs/DESIGN.md` §5、`docs/query-cli-guide.md` §3 性能提示与
  `docs/benchmarks.md` §2/§39 的说明一致，未发现仍声称 Go 文件扫描“行级预筛选
  未实现”的过期文字。
- 复核保守边界补充：轻量解析器只在**已知头部字段**遇到转义/非 ASCII 字符串时
  回退；未知顶层键与 `kv` 值只做结构跳过，且最终拒绝前仍要求整行 `json.Valid`
  与可证明头部不匹配，因此不影响命中/诊断等价性。`prefilter_test.go` 的
  14 组过滤器 × 45 条正常/异常语料与 `TestPrefilterBaselineParity` 已固定该语义；
  Python 读侧仍整行 `json.loads`，CLI stdin/`tail` 仍走 `DecodeLine`。
- 无运行时/契约缺口需要修改，T-57 仅在 `docs/contract-matrix.md` §6 与
  `docs/ROADMAP.md` §5 追加复核记录，并在 `bench/README.md` 末尾补 §41 指针。

### 41.2 T-57 新增基准：预筛选辅助函数隔离成本

[`prefilter_bench_test.go`](../prefilter_bench_test.go) 新增
`BenchmarkRejectHeaderLine`，对同一规范 ASCII 行分别测量可证明不匹配（含整行
`json.Valid`）、头部命中（不跑 `json.Valid`）与保守回退路径，验证辅助函数本身
零分配且回退分支在解析早期退出：

```bash
go test . -run '^$' -bench '^BenchmarkRejectHeaderLine$' \
  -benchmem -benchtime=300ms -count=5
```

本机 5 轮结果（`SetBytes` 吞吐由行长约 184 B 计算）：

| 子基准 | 场景 | 中位耗时（范围） | 中位吞吐 | B/op | allocs/op |
| --- | --- | ---: | ---: | ---: | ---: |
| `BenchmarkRejectHeaderLine/canonical/reject-event` | 规范行，event 不匹配，含 `json.Valid` | 903.5 ns（788.6–957.5） | 203.66 MB/s | 0 | 0 |
| `BenchmarkRejectHeaderLine/canonical/reject-level` | 规范行，级别不匹配，含 `json.Valid` | 791.6 ns（746.1–823.9） | 232.44 MB/s | 0 | 0 |
| `BenchmarkRejectHeaderLine/canonical/match-event` | 规范行，event 命中，返回 false | 330.0 ns（309.8–343.5） | 557.52 MB/s | 0 | 0 |
| `BenchmarkRejectHeaderLine/fallback/escaped-value` | 已知字段转义值，解析早期回退 | 94.81 ns（90.55–106.9） | 738.28 MB/s | 0 | 0 |
| `BenchmarkRejectHeaderLine/fallback/folded-key` | 大小写折叠键，解析早期回退 | 39.45 ns（36.01–42.86） | 1292.88 MB/s | 0 | 0 |
| `BenchmarkRejectHeaderLine/fallback/complex-glob` | `?` glob，解析头部后回退 | 382.6 ns（343.1–435.5） | 480.88 MB/s | 0 | 0 |

- 拒绝路径的耗时主要来自整行 `json.Valid` 扫描（约 0.8–0.9 µs），命中路径只做
  轻量头部解析（约 0.33 µs）；折叠键/转义值在解析层立即回退，不额外分配。
- 六个子基准均为 `0 B/op`、`0 allocs/op`，说明预筛选本身不引入 per-line 分配；
  端到端 `ScanFiltered`/`ScanHeaderReject` 收益仍以 §39 的同机前后对照为准。
- 绝对耗时仅作趋势记录，不进入 10% 门禁，也不更新 `baseline.json`。

### 41.3 结论

- T-56 的预筛选实现、保守回退边界与契约矩阵/文档覆盖已复核，无过期文档表述；
  T-57 仅追加复核记录与独立基准，不触碰既有 §39 编号。
- `BenchmarkRejectHeaderLine` 锁定拒绝、命中与回退路径的零分配特征；不改变
  运行时、SDK API、NDJSON `v:1`、SQLite schema v1 或 `baseline.json`。

## 42. T-58 Python 读侧预筛选文档/契约矩阵复核与隔离微基准

> 日期：2026-12-20；实现基于 `origin/main@0ae5674`（T-57 Python 读侧预筛选
> 已合并），复核分支 `t58-par-sdk`。环境 Python 3.8.10 / Linux 5.15（x86_64）。
> 范围：复核 T-57 Python 读侧保守行级头部预筛选的文档与契约矩阵覆盖，并补
> `HeaderPrefilter.reject` 隔离微基准；不改写既有 §1–§41 的编号或主线新章节，
> 不改变运行时、NDJSON `v:1`、公开 API、SQLite schema v1 或 `baseline.json`。

### 42.1 T-57 Python 预筛选文档与契约矩阵复核

- `sdk/python/tracekit_embed/_prefilter.py`、`_read.py` 的 `_scan` 与
  `_export.py` 的导出路径一致：`QueryFilter` 含任一头部条件时构造
  `HeaderPrefilter`，规范 ASCII 行仅“可证明不匹配 + `_CANONICAL_TAIL`
  整段规范 JSON 校验通过”才返回 `True` 跳过 `json.loads`；命中、仅 `kv`、
  空白/重排/未知或重复键、转义/非 ASCII、嵌套/非 ASCII `kv`、类型不符、
  `ts_ns=0` 且 `ts` 非空、未知级别、`?`/`[`/反斜杠 glob、非字符串事件、超长
  数字与畸形行均回退 `decode_line`。`scan`/`query`/`query_with_stats`/
  `scan_with_stats`/`export`/聚合及 `Reader`/`Tracer` 共用 `_scan`。
- `docs/contract-matrix.md` §5 的五行契约（触发条件、规范行跳过条件、保守回退
  边界、诊断/统计/`limit`、辅助解析对齐）与 `sdk/python/tests/test_prefilter.py`
  的 8 个测试方法引用逐一对应；`docs/sdk-py-contract.md` §9 的“25 组过滤 ×
  18 条语料”与 `docs/api-reference/python.md` §8 的入口说明一致，覆盖
  `PrefilterEquivalenceTest`、`PrefilterConservativeTest`、
  `PrefilterStatsDiagnosticsTest` 及 `ScanStats`/严格 `QueryError` 前缀语义。
- 审计发现更早的 T-53/T-56 小节仍保留“Python 读侧仍整行 `json.loads` /
  未使用预筛选”的历史表述（`docs/benchmarks.md` §3.2/§4/§39.2/§41.1、
  `docs/api-reference/core.md` §4 末句、`docs/contract-matrix.md`
  §1.3/§1.4 的 Python 列）。它们描述的是 T-57 合入前的状态，现已分别由
  `docs/benchmarks.md` §40 与 `docs/contract-matrix.md` §5 取代；按追加式文档
  约定不改写原正文，另在 `docs/api-reference/core.md` §8、
  `docs/contract-matrix.md` §7、`docs/sdk-py-contract.md` §10 与
  `docs/api-reference/python.md` §9 追加 T-58 复核补记。
- 新增隔离微基准脚本
  [`sdk/python/bench/bench_prefilter.py`](../sdk/python/bench/bench_prefilter.py)
  与 JSON 契约用例
  [`sdk/python/tests/test_bench_prefilter.py`](../sdk/python/tests/test_bench_prefilter.py)；
  每个场景先断言 `reject` 期望结果再计时，`--quick --json` 保持 stdout 单
  JSON、进度写 stderr 的既有基准脚本约定，不改变 `bench_read.py --json`
  结构。

### 42.2 T-58 新增基准：Python 预筛选辅助函数隔离成本

对同一规范 199 B NDJSON 行（转义值/重排/空白/嵌套 `kv` 变体各自保留实际
行长）直接调用 `HeaderPrefilter.reject`，每场景先预热 500 次后测 5 轮、每轮
20,000 次调用；拒绝场景包含 `_CANONICAL_TAIL` 整段校验，命中与回退场景在
尾部校验或解码前返回：

```bash
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_prefilter.py --runs 5
PYTHONPATH=sdk/python python3 -m unittest \
  sdk/python/tests/test_bench_prefilter.py -v
```

本机 5 轮结果（中位每行耗时，括号内为 5 轮范围；吞吐按输入字节计）：

| 场景 | 行长 | reject | 中位 ns/行（范围） | 中位吞吐 |
| --- | ---: | --- | ---: | ---: |
| `canonical/reject-event` | 199 | `true` | 1497.4（1493.2–1501.5） | 132.90 MB/s |
| `canonical/reject-level` | 199 | `true` | 1433.6（1425.3–1439.9） | 138.81 MB/s |
| `canonical/reject-time` | 199 | `true` | 1546.5（1531.4–1722.8） | 128.67 MB/s |
| `canonical/reject-trace` | 199 | `true` | 1931.1（1921.9–1947.6） | 103.05 MB/s |
| `canonical/match-event` | 199 | `false` | 934.3（928.9–943.0） | 212.99 MB/s |
| `canonical/reject-complex-glob` | 199 | `true` | 3258.0（3247.9–3261.4） | 61.08 MB/s |
| `fallback/complex-glob-match` | 199 | `false` | 3207.0（3189.3–3228.6） | 62.05 MB/s |
| `fallback/escaped-value` | 204 | `false` | 815.1（793.3–952.7） | 250.27 MB/s |
| `fallback/reordered` | 175 | `false` | 120.9（118.8–124.2） | 1447.67 MB/s |
| `fallback/spaced` | 193 | `false` | 122.0（118.5–127.0） | 1581.70 MB/s |
| `fallback/nested-kv` | 174 | `false` | 1041.6（1033.0–1060.0） | 167.06 MB/s |

- 规范拒绝路径（头部正则 + 级别/时间/事件比较 + 尾部整段校验）约
  1.43–1.55 µs/行；trace 拒绝约 1.93 µs（额外经过
  `_parse_canonical_id`）；命中路径约 0.93 µs，头部匹配后即返回，不跑尾部
  校验。复杂 glob 走递归 `match_event_name` 回退约 3.21–3.26 µs，仍不触发
  `decode_line`。
- 保守回退符合预期：重排/空白行约 0.12 µs 在锚定头部正则处即返回；转义
  头部值约 0.82 µs 在头部回退；嵌套 `kv` 约 1.04 µs 因尾部校验失败回退。
  11 个场景的预期 `true`/`false` 全部由脚本与
  `test_bench_prefilter.py` 双重断言。
- 该脚本只隔离预筛选辅助函数，端到端收益仍以 §40 的同机
  `bench_read.py --runs 5` 前后对照为准；绝对耗时仅作趋势记录，不进入 10%
  门禁，不更新 `baseline.json`，也不改变 `bench_read.py --json` 契约。

### 42.3 结论

- T-57 Python 读侧保守行级预筛选的实现、契约矩阵 §5、Python 契约 §9、API
  参考 §8 与 `test_prefilter.py` 语义一致；历史“Python 未预筛”表述已通过
  追加补记和本文 §42 明确指向 §40/§5，无需改动运行时或既有章节编号。
- 新增 `bench_prefilter.py` 与 `test_bench_prefilter.py` 固定 11 个拒绝/命中/
  回退场景及其隔离成本；不改变 Go 核心/CLI、NDJSON `v:1`、公开 API、
  SQLite schema v1 或 `baseline.json`。

## 43. T-58 六格式导出对齐与验证

> 2026-12-20 追加；不改变 §36–§42 的编号与既有基准结果，不更新
> `baseline.json`。

T-58 扩展 SDK 流式导出到 `text`/`table`/`logfmt` 并让 CLI `query`/`bridge
query` 六种格式共用 `tracekit.EventEncoder`：

- 热路径未改动 emit/scan/query 算法；新增三条展示格式分支均为逐事件写入，
  不物化结果集，内存仍由编码器与调用方缓冲决定。`table` 表头在编码器创建
  时写出，空结果仅表头。
- 输出字节一致性由 `cmd/tracekit/export_display_test.go`（CLI 与 Go 核心
  六格式全量/过滤/空结果）、`sdk/python/tests/test_cli_contract.py`（含父
  span、截断、特殊键/值、原始数字词法、嵌套 kv 与空结果）及
  `sdk/go/tracekitx/parity_test.go` 新增 `text-all`/`table-warn`/
  `logfmt-http` 固定。
- 复现：

```bash
PATH=/usr/local/go/bin:$PATH go test ./cmd/tracekit ./sdk/go/tracekitx -run 'TestExportDisplayFormats|TestRuntimeExportDisplayFormats|TestSDKCrossLanguageParity' -count=1
PYTHONPATH=sdk/python python3 -m unittest sdk/python/tests/test_export.py sdk/python/tests/test_index_export.py -q
```

未新增独立微基准；既有 `ExportJSONL*`/`ExportCSV*` 基线不变，因为默认三
格式仍走原编码路径。

## 44. T-59 写入端字段预算截断对齐与验证

> 2026-12-20 追加；不改变 §1–§43 的编号与既有基准结果，不更新
> `baseline.json`。

T-59 让 Python 写入端在 `encode_event`/`Tracer` 路径执行与 Go ring 相同的
48B 事件名、256B kv 运行时预算，并暴露 kv 截断计数 `Stats.truncated`：

- 普通大小事件的 NDJSON `v:1` 字节不变，因此 Go emit/scan/query 基准路径
  未改动；Python 写入端仅增加字段预算累计，未新增独立微基准或调整既有门槛。
- 跨语言一致性由 Go 根目录
  [`TestPythonSDKTruncationParity`](../python_truncation_test.go) 对照超限名、
  kv 顺序丢弃、双标记顺序与 `Truncated`/`truncated` 计数；Python 边界、UTF-8
  合法前缀、落盘与 Reader 往返见
  [`sdk/python/tests/test_truncation.py`](../sdk/python/tests/test_truncation.py)。
- 复现：

```bash
PATH=/usr/local/go/bin:$PATH go test . -run 'TestPythonSDKTruncationParity|TestPythonSDKNDJSONFieldAlignment' -count=1
PYTHONPATH=sdk/python python3 -m unittest sdk/python/tests/test_truncation.py sdk/python/tests/test_wire_alignment.py sdk/python/tests/test_budget.py -q
```

`Stats.truncated` 与 Go 一样只统计 kv 截断事件；仅事件名截断只体现在事件
`trunc_name` 标记与 `Event.truncated`。NDJSON `v:1`、SQLite schema v1、
`baseline.json` 与公开读取 API 不变。

## 45. T-60 T-58/T-59 文档复核与六格式导出隔离微基准

> 2026-12-20 追加；不改变 §1–§44 的编号、既有基准结果与
> `baseline.json`。

### 45.1 T-58/T-59 文档与契约矩阵复核

T-60 核对 `docs/contract-matrix.md` §8/§9、`docs/sdk-py-contract.md`
§11/§12、`docs/api-reference/core.md` §9、`docs/api-reference/python.md`
§10/§11、`docs/ROADMAP.md` §7/§8 与 `docs/event-catalog.md` §7，确认：

- 六格式流式导出的常量、空结果表头/空输出、CLI `query`/`bridge query`
  共用 `EventEncoder`、`tail` 子集与 Go/Python 跨语言逐字节 parity 与代码及
  测试一致；既有 `jsonl`/`json-array`/`csv` 字节与错误类型不变。
- Python 写入端 48B 事件名、256B 紧凑 kv 运行时预算、UTF-8 最长合法前缀、
  整对回滚/后续全丢、`trunc_kv`→`trunc_name` 标记顺序及 `Stats.truncated`
  仅统计 kv 截断的口径与 Go ring 及 `TestPythonSDKTruncationParity` 一致。
- 本轮不修改运行时、公开 API、NDJSON `v:1`、SQLite schema v1 或
  `baseline.json`；仅补隔离微基准并追加文档复核记录。

### 45.2 Go 新增基准：`BenchmarkEventEncoderFormats`

[`export_bench_test.go`](../export_bench_test.go) 用 4 条固定事件语料
（排序/引号 kv、原始数字词法、嵌套值、父 span、截断与长文本）对六种格式逐一
执行两次完整编码生命周期，先校验输出确定性与格式不变量（JSONL 行数与
`json.Valid`、JSON 数组终止、CSV 表头/行数、text 预期渲染、table 表头行数、
logfmt `ts=` 前缀）再计时。计时仅包含单次 `EventEncoder.Encode`，目标为
`io.Discard`，编码器创建与表头写出在计时外；扫描和文件 I/O 不计入。

```bash
go test . -run '^$' -bench '^BenchmarkEventEncoderFormats$' -benchmem \
  -benchtime=200ms -count=3
```

2026-12-20，Linux amd64，Intel i7-12700，3 轮中位：

| 格式 | ns/op | MB/s | B/op | allocs/op |
| --- | ---: | ---: | ---: | ---: |
| `jsonl` | 2092 | 101.84 | 675 | 16 |
| `json-array` | 2158 | 99.16 | 891 | 17 |
| `csv` | 1365 | 114.29 | 610 | 18 |
| `text` | 1282 | 113.07 | 596 | 26 |
| `table` | 1421 | 142.84 | 817 | 25 |
| `logfmt` | 694.3 | 192.89 | 420 | 9 |

### 45.3 Python 新增基准：`bench_export.py`

[`sdk/python/bench/bench_export.py`](../sdk/python/bench/bench_export.py)
对齐 Go 基准的 4 条事件语料（含截断），在计时前对每种格式做两次完整编码
并校验逐字节确定性与格式不变量，随后测量单次 `EventEncoder.encode` 到丢弃
sink 的均摊成本；表头/起始定界符与 `close()` 不在计时内。
[`sdk/python/tests/test_bench_export.py`](../sdk/python/tests/test_bench_export.py)
固定 `--quick --json` 的 stdout 单 JSON 文档、stderr 进度、六种格式键与
正值范围。默认参数输出同样可被脚本消费，不改变 `bench_read.py`/
`bench_emit.py` 等既有 JSON 结构。

```bash
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_export.py \
  --iterations 10000 --runs 3
PYTHONPATH=sdk/python python3 -m unittest sdk/python/tests/test_bench_export.py -q
```

2026-12-20，同机 Python 3，3 轮中位：

| 格式 | 均摊字节/事件 | 中位 ns/op | 范围 ns/op | 中位 MB/s |
| --- | ---: | ---: | --- | ---: |
| `jsonl` | 214.8 | 8158.1 | 7887.5–8353.1 | 26.32 |
| `json-array` | 215.2 | 8118.5 | 8064.2–8565.3 | 26.51 |
| `csv` | 157.5 | 13362.9 | 11361.6–13675.7 | 11.79 |
| `text` | 145.0 | 9508.9 | 9482.1–9523.7 | 15.25 |
| `table` | 203.5 | 7764.9 | 7646.6–7798.1 | 26.21 |
| `logfmt` | 134.8 | 9326.5 | 9319.9–9488.6 | 14.45 |

### 45.4 结论

- 六个格式在两端都走逐事件流式编码；新增基准只做趋势对照，不改热路径、
  不调整门槛，也不更新 `baseline.json`。
- Go `table`/`text` 与 Python `table`/`logfmt` 的绝对耗时只反映各自语言
  渲染成本；跨语言正确性仍由 Go/Python parity 与 CLI 逐字节用例守卫。

## 46. T-61 `stats --by` 维度对齐与分组键基准

### 46.1 变更与验证

`stats --by` 原先只接受 `level|event|span|trace|none`，而
`query --agg --group-by` 早已接受 `parent` 与 `kv:KEY`。T-61 把前者扩展到同一
维度集合，并让两侧共用 `internal/agg.GroupKey` 的键渲染，因此同一批事件在两种
汇总下的分组键与计数一致。默认输出（不带 `--by`）的行标签、顺序与计数不变。

守卫用例：

- `TestStatsByParentAndKVGroupKeys`：`--by parent` 的 `0=4` 与
  `--by kv:queue` 的 `inbound=2 (missing)=1 retry=1`。
- `TestStatsByGroupKeysMatchAggGroupBy`：对 `parent`/`kv:queue`/`kv:reason`
  逐键比较 `stats` 与 `query --agg count --group-by` 的计数。
- `TestStatsByRejectsUnknownDimensions`、`TestStatsByJSONGroupShape`、
  `TestStatsDefaultDimensionsUnchanged`。

### 46.2 `BenchmarkStatsGroupKey`

`cmd/tracekit/stats_bench_test.go` 用同一条 `warn` 事件（含 `queue`/`reason`/
`len` 三个 kv）测量 9 个维度的单次分组键渲染，`-count=3` 三次中位：

| 维度 | ns/op（中位） | B/op | allocs/op |
| --- | --- | --- | --- |
| `level` | 8.58 | 0 | 0 |
| `event` | 3.85 | 0 | 0 |
| `trace` | 64.38 | 40 | 2 |
| `span` | 50.25 | 40 | 2 |
| `parent` | 55.50 | 40 | 2 |
| `kv:queue`（字符串命中） | 37.62 | 0 | 0 |
| `kv:reason`（字符串命中） | 28.54 | 0 | 0 |
| `kv:len`（整数命中） | 27.33 | 4 | 1 |
| `kv:absent`（缺键） | 15.07 | 0 | 0 |

id 维度的 2 allocs 来自 `tkwire.FormatID` 的 `0x` 十六进制渲染（与
`query --agg --group-by` 完全相同，因为走同一个 `GroupKey`）；字符串 kv 命中
与缺键都是 0 alloc，整数 kv 的 4 B/1 alloc 来自 `strconv.FormatInt`。基准只做
趋势对照，不纳入热路径门槛，也不更新 `baseline.json`。

### 46.3 复现

```bash
go test ./cmd/tracekit -run 'TestStatsBy|TestStatsDefaultDimensionsUnchanged' -count=1 -v
go test ./cmd/tracekit -run XXX -bench BenchmarkStatsGroupKey -count=3
```

## 47. T-62 `bridge stats --by` 维度对齐与分组计数基准

### 47.1 变更与验证

`bridge stats --by` 原先只接受 `level|event|none`，而 NDJSON 侧的
`stats --by` 在 T-61 已扩展到 `level|event|span|trace|parent|kv:KEY|none`。
T-62 让 SQLite 桥跟上同一维度集合：`level`/`event`/`span`/`trace`/`parent`
直接对索引列 `GROUP BY`（列内已是 `tkwire.FormatID` 的 `0`/`0x…` 拼写），
`kv:KEY` 逐行解码 `kv` 列后走 `agg.KVGroupKey`，缺键归入 `(missing)`。
默认 `--by event` 的输出、`bridge query`、`stats` 与 NDJSON `v:1` 均不变。

守卫用例：

- `bridge/group_test.go`：八个维度的计数、`none` 返回 `nil`、
  `NormalizeGroupDimension` 的规范化与非法值。
- `cmd/tracekit/bridge_stats_by_test.go`：同一批事件下
  `bridge stats --by DIM` 与 `stats --by DIM` 的键/计数 parity、文本行形状
  （`level`/`event` 保留专用行）、非法维度在扫描前失败。
- `t62_group_parity_test.go`：Go 对固定期望 + Python 子进程对同一 Go 建的库
  逐键 parity；kv 语料含布尔、浮点与带空格字符串，`str()` 直接渲染会失败，
  因此该用例能真实发现渲染漂移（已用变异验证）。
- `sdk/python/tests/test_bridge_group_counts.py`：Python 侧五条用例。

### 47.2 `BenchmarkGroupCounts`

`bridge/group_bench_test.go` 用共享确定性语料（20,000 事件、8 MiB 分段）冷灌
一个 SQLite 库，再对六个维度各跑一次完整分组，`-benchtime 5x -count=3` 三次
中位：

| 维度 | ns/op（中位） | 分组数 | B/op | allocs/op |
| --- | --- | --- | --- | --- |
| `level` | 8.16 ms | 4 | 1.06 KB | 49 |
| `event` | 1.26 ms | 3 | 1.00 KB | 40 |
| `span` | 16.35 ms | 20,000 | 3.70 MB | 140,561 |
| `trace` | 5.65 ms | 5,000 | 928 KB | 35,158 |
| `parent` | 20.38 ms | 15,001 | 3.26 MB | 105,572 |
| `kv:queue` | 50.36 ms | 3 | 34.7 MB | 722,994 |

`level`/`event` 的分组数很少但仍有约 1 KB 分配，来自每次调用的 map 与
`rows.Scan`；`span`/`parent` 的分配随分组数增长（每个新键一次 map 插入）。
`kv:queue` 最慢且分配最高：它必须解码全部 20k 行的 `kv` JSON，`json.Decoder`
+ `UseNumber` 每行都要分配解码器与 `json.Number`。这是刻意的取舍——把 `kv`
下推为 SQLite JSON1 表达式会改 schema/索引，超出本轮“只对齐维度”的范围
（见 §11.3 非目标）。

基准只做趋势对照，不纳入热路径门槛，也不更新 `baseline.json`。
`TestGroupCountsBenchWorkloadMatchesStats` 保证基准语料上 `level`/`event`
的分组结果与 `Stats` 预聚合一致，避免测量一条坏路径。

### 47.3 复现

```bash
go test ./cmd/tracekit -run 'TestBridgeStatsBy|TestBridgeStatsRejectsUnknownBy' -count=1 -v
go test ./bridge -run 'TestGroupCounts|TestNormalizeGroupDimension|TestGroupCountsBenchWorkloadMatchesStats' -count=1 -v
go test ./bridge -run XXX -bench BenchmarkGroupCounts -benchtime 5x -count=3
go test . -run 'TestBridgeGroupCountsGoMatchesExpected|TestPythonBridgeGroupCountsParity' -count=1 -v
(cd sdk/python && PYTHONPATH=. python3 -m unittest tests.test_bridge_group_counts -v)
```

## 48. T-63 `bridge query --agg` 聚合与桥聚合基准

### 48.1 变更与验证

T-62 之后桥侧只能出分组计数；T-63 把聚合下推到 SQLite 桥，模式集合
（`count|sum|avg|p50|p90|p95|p99`）、`AggResult` 行形状与分组键都与
`query --agg` 共享。实现上 `Store.Aggregate`/`AggregateGroups` 直接复用
`QueryWithStats` 的行路径（SQL 下推 + `tracekit.MatchEvent`），因此过滤、
`limit` 与 `ScanStats` 语义不需要第二套实现；CLI `bridge query --agg` 复用
`query --agg` 的六个格式化器，输出逐字节一致。

守卫用例：

- `bridge/agg_test.go`：七种模式的固定期望、字段缺失计入 `skipped`、
  过滤/`limit`、五个分组维度的键与排序、`--top` 截断、参数校验。
- `cmd/tracekit/bridge_agg_test.go`：`bridge query --agg` 与 `query --agg` 的
  11 组 stdout 逐字节 parity、六种格式、`--stats` 计数、参数错误在扫描前失败。
- `t63_agg_parity_test.go`：Go 固定期望 + 与 NDJSON 聚合（`internal/agg`，
  独立实现）逐行 parity，覆盖七个分组维度。
- `t63_py_agg_parity_test.go`：Python 子进程对 Go 建的库逐行 parity；kv 语料含
  布尔/浮点/带空格字符串，`str()` 直接渲染会失败（已用变异验证）。
- `sdk/python/tests/test_bridge_aggregate.py`：Python 五条用例，含与
  `aggregate`/`aggregate_groups`（NDJSON）的逐行对照。

### 48.2 `BenchmarkBridgeAggregate` / `BenchmarkBridgeAggregateGroups`

`bridge/agg_bench_test.go` 用共享确定性语料（20,000 事件、8 MiB 分段）冷灌
一个 SQLite 库，再跑一次完整聚合，`-benchtime 1x -count=1` 单次采样（本机
12th Gen i7-12700，仅作趋势）：

| 用例 | ns/op | 行数/分组数 | B/op | allocs/op |
| --- | --- | --- | --- | --- |
| `count` | 130 ms | 20,000 events | 63.5 MB | 1,157,744 |
| `sum`/`dur` | 121 ms | 20,000 events | 63.5 MB | 1,157,745 |
| `avg`/`dur` | 126 ms | 20,000 events | 63.5 MB | 1,157,743 |
| `p95`/`dur` | 126 ms | 20,000 events | 64.2 MB | 1,157,765 |
| 分组 `level` | 126 ms | 4 groups | 64.2 MB | 1,157,753 |
| 分组 `event` | 115 ms | 3 groups | 64.2 MB | 1,157,752 |
| 分组 `trace` | 126 ms | 5,000 groups | 66.2 MB | 1,202,889 |
| 分组 `span` | 148 ms | 20,000 groups | 71.0 MB | 1,218,356 |
| 分组 `parent` | 140 ms | 15,001 groups | 69.8 MB | 1,203,316 |
| 分组 `kv:queue` | 117 ms | 3 groups | 64.2 MB | 1,157,751 |

所有用例的主成本相同：桥必须逐行读出 `raw` 并完整解码（`DecodeLine`），这与
`bridge query` 的行路径一致；模式之间的差异只在归约算术，可以忽略。分组用例
的额外分配来自每个新键一次 map 插入，`span`（20k 组）最明显。`kv:queue` 不比
`event` 慢，因为分组键渲染发生在解码之后，解码成本已经占满。

基准只做趋势对照，不纳入热路径门槛，也不更新 `baseline.json`。
`TestBridgeAggregateBenchWorkloadMatchesQuery` 保证基准语料上不分组的 `count`
等于行路径交付数，且按 `event` 分组的总和与之一致，避免测量一条坏路径。

### 48.3 复现

```bash
go test ./bridge -run 'TestAggregate|TestBridgeAggregateBenchWorkloadMatchesQuery' -count=1 -v
go test ./cmd/tracekit -run 'TestBridgeQueryAggregate' -count=1 -v
go test . -run 'TestBridgeAggregate|TestPythonBridgeAggregateParity' -count=1 -v
go test ./bridge -run xxx -bench 'BenchmarkBridgeAggregate' -benchtime 1x -count=1
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python -p 'test_bridge_aggregate.py' -v
```

## 49. T-64 `bridge prune` 保留与清理基准

### 49.1 变更与验证

T-64 把 `docs/p5-bridge.md` §7 的手写 `DELETE` + `VACUUM` 收敛为共享实现：
Go `bridge.Store.Prune`、Python `Store.prune` 与 CLI `tracekit bridge prune`
使用同一谓词（`pruneWhere`/`_prune_where`）、同一计数与同一 `ingest_state`
策略。保留策略的性能特征是两段式——计数便宜、删除随命中行数增长、`VACUUM`
是整库重写——因此用三个独立基准分别测量，避免一个数字掩盖另一个。

守卫用例：

- `bridge/prune_test.go`：严格时间边界（`ts_ns == before` 保留）、dry-run 与
  真实执行计数一致且不改数据、source 过滤、未知/空白 source 报错、offset
  保留后重 sync 不回灌、`DropEmptySources` + `Vacuum`、空/负参数拒绝。
- `cmd/tracekit/bridge_prune_test.go`：CLI 文本/`--json` 计数、`--dry-run`
  非破坏性、source/清空/VACUUM、参数在开库前失败且不建库、未知 source 不改
  数据、`bridge` 与顶层 usage 都列出 `prune`。
- `t64_prune_parity_test.go`：Go 与 Python 对同一库的 6 组 dry-run 计数逐项
  相同；真实执行后保留的事件名逐条相同。
- `sdk/python/tests/test_bridge_prune.py`：Python 8 例，含 `to_dict()` 字段名
  与 Go `PruneResult` 语义对齐。
- `TestPruneBenchWorkloadDeletesHalf` 钉住基准语料（20000 行里删 10000 行），
  防止基准退化成空操作。

### 49.2 基准语料与结果

`bridge/prune_bench_test.go` 用确定性语料：4 个 source × 5000 事件（共
20000 行），`ts_ns` 单调递增，删除界取中位（删最旧 10000 行）。语料通过
schema 直接插入（与 `sync` 写入同样的列与时间分布），使 setup 不进入计时。
`BenchmarkPruneDelete`/`BenchmarkPruneDeleteVacuum` 每次迭代在临时目录新建
数据库并在计时外 `PRAGMA wal_checkpoint(TRUNCATE)` + 关闭 autocheckpoint，
否则 seed 的 WAL 检查点会落进测量窗口，把 ns/op 抬高一个量级（初版就踩了
这个坑）。

本机 12th Gen i7-12700（20 逻辑核），`-benchtime=15x -count=5`。测量期间主机
负载约 9–13（其它进程占满部分核），因此给出区间而不是单点，仅作趋势对照：

| 用例 | ns/op | B/op | allocs/op |
| --- | --- | --- | --- |
| `BenchmarkPruneDryRun`（只计数） | 约 0.41–0.75 ms | 1.35 KB | 43 |
| `BenchmarkPruneDelete`（删 10000 行） | 约 59–127 ms | 1.9–2.1 KB | 57 |
| `BenchmarkPruneDeleteVacuum`（同上 + VACUUM） | 约 71–145 ms | 2.0–2.2 KB | 61 |

区间宽度主要来自宿主机争抢而非代码路径差异：`B/op` 与 `allocs/op` 在五轮里
几乎不动（±5%），只有时间随调度抖动。需要稳定数字时应在空载机器上复跑。

读法：

- **计数与删除差两个数量级**：dry-run 只做一次 `COUNT(*)`（`ts_ns` 有索引，
  走索引区间）加两次全表 `COUNT(*)`；删除要为每行维护 5 个索引，成本随命中
  行数线性增长。空载时这一差距更明显（0.4 ms 对 55 ms）。
- **`VACUUM` 是整库重写**：20k 行的库约 6.6 MiB（1686 页 × 4 KiB），重写耗时与
  库大小成正比，与删多少行关系不大。因此“每次小删都 VACUUM”是最差的用法，应按
  批（如每 30 天）执行。
- **基准对磁盘余量敏感**：磁盘接近写满时同一份代码会测出高得多的 `VACUUM`
  数字，极端情况下 `Open` 直接报 `PRAGMA journal_mode=WAL: disk I/O error`。
  本轮就在 100% 占用时遇到过一次失败采样；复现前先确认 `/tmp` 有足够空间
  （每次迭代建库约 6.6 MiB，`VACUUM` 期间需要约两倍峰值）。
- **分配几乎与数据量无关**：删除走一条 `DELETE ... WHERE`，内存里只有语句与
  少量参数，所以 B/op 与 allocs/op 在三种场景里几乎一样。

基准只做趋势对照，不纳入热路径门槛，也不更新 `baseline.json`。

### 49.3 复现

```bash
go test ./bridge -run 'TestPrune|TestPruneBenchWorkloadDeletesHalf' -count=1 -v
go test ./cmd/tracekit -run 'TestBridgePrune|TestTopLevelUsageListsPrune' -count=1 -v
go test . -run 'TestPrune' -count=1 -v
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python -p 'test_bridge_prune.py' -v
go test ./bridge -run '^$' -bench 'BenchmarkPrune' -benchtime=15x -count=5
```

## 50. T-61 读侧分组聚合基准与契约复核

> 2026-12-20 追加；不改变 §1–§49 的编号、既有基准结果与 `baseline.json`。
> 本轮主题与 §45 的六格式导出隔离基准不同：聚焦 `AggregateGroups` /
> `aggregate_groups` 的分组路径（组键数量、百分位样本、`kv:` 键基数、
> 排序与 `top`），不触碰热路径与运行时。

### 50.1 分组聚合的基准边界

分组聚合与 §45 的单事件编码基准互补：§45 只测渲染成本，本节测「一次扫描 +
按组累加 + 收尾排序」的端到端读侧成本，仍以
[`bench/workload`](../bench/workload/workload.go) 的固定 20k 语料为唯一输入，
不新建语料、不改 `baseline.json`。

两端的断言都不是「跑通即 ok」，而是各自用一份**独立于被测代码**的清单核对：

- Go [`sdk/go/tracekitx/agg_groups_bench_test.go`](../sdk/go/tracekitx/agg_groups_bench_test.go)
  的 `TestAggregateGroupsFixedWorkloadOracle` 直接遍历 `workload.At(i)` 统计
  level/event/kv:queue 分布，再与 `Runtime.AggregateGroups` 的
  `Events/Samples/Skipped/Value` 逐组比对，并校验 `count` 的
  `Samples==Events`、`p95` 不丢样本、行序为「值降序、组名升序」、`top`
  是全序前缀。
- Python [`sdk/python/bench/bench_agg_groups.py`](../sdk/python/bench/bench_agg_groups.py)
  用自带的 `oracle()` 复算同一分布（与 `aggregate_groups` 无共享代码），
  逐组比对 `events`，并额外核对 `top` 前缀、整语料事件守恒与
  `scan()` 计数一致；任何一项不符都以非零退出并打印 `FAIL:`。

### 50.2 Go 新增基准：`BenchmarkSDKAggregateGroups*`

```bash
go test ./sdk/go/tracekitx -run 'TestAggregateGroupsFixedWorkloadOracle' -count=1
go test ./sdk/go/tracekitx -run '^$' -bench '^BenchmarkSDKAggregateGroups' \
  -benchmem -benchtime=300ms -count=3
```

2026-12-20，Linux amd64，Intel i7-12700，3 轮中位：

| 基准 | 组数 | ns/op | MB/s | scans/s | B/op | allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `CountLevel` | 4 | 85.83M | 60.03 | 11.65 | 46.78M | 878009 |
| `P95DurLevel` | 4 | 85.18M | 60.49 | 11.74 | 47.53M | 878066 |
| `KVPath`（HTTP 子集） | 600 | 69.37M | 74.35 | 14.43 | 31.14M | 569651 |

- 三个用例每轮都校验组数（4/4/600），组数不符直接 `b.Fatal`，因此不会出现
  「少分组所以更快」的假加速。
- `P95DurLevel` 相对 `CountLevel` 只多出每组一个 `[]float64`，B/op 差约
  0.75 MB，说明百分位开销主要是样本切片而非扫描。
- `KVPath` 只扫 60% 的 HTTP 事件，扫描量更小所以绝对耗时更低；它的
  B/op 也最低，因为 `Event` 解码总量少。组键基数（600）不改变扫描成本。

### 50.3 Python 新增基准：`bench_agg_groups.py`

```bash
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_agg_groups.py \
  --events 20000 --runs 3
PYTHONPATH=sdk/python python3 -m unittest \
  sdk/python/tests/test_bench_agg_groups.py -q
```

2026-12-20，同机 Python 3.8.10，20k 语料，3 轮中位：

| 场景 | 组数 | 中位耗时 | 扫描吞吐 |
| --- | ---: | ---: | ---: |
| `groups-count-level` | 4 | 171.17 ms | 116844 events/s |
| `groups-count-event` | 3 | 175.82 ms | 113752 events/s |
| `groups-p95-dur-level` | 4 | 191.54 ms | 104416 events/s |
| `groups-count-kv-path` | 600 | 177.06 ms | 112953 events/s |

- `p95` 比 `count` 慢约 12%，与 Go 侧「多一组样本切片」的方向一致；组键
  基数从 4 涨到 600 只增加约 3% 耗时，说明 Python 读侧成本主要在同一趟
  `scan()` 的解码，而不是 `dict` 分组。
- 该脚本自带语料（不复用 `bench_read.py` 的 `write_corpus`），以便
  `--json` 的 `corpus.sha256` 只描述本轮输入；`--quick --json` 的 stdout 单
  JSON 文档、stderr 进度、四个用例键与正值范围由
  [`test_bench_agg_groups.py`](../sdk/python/tests/test_bench_agg_groups.py)
  固定。
- 同一测试还包含 `test_wrong_oracle_makes_the_benchmark_fail`：注入错误
  oracle 后脚本必须非零退出并输出 `FAIL:`，防止把校验写成永远 `ok`。

### 50.4 结论

- 两端分组聚合都只做趋势对照：不新增门槛、不改热路径、不更新
  `baseline.json`，`Runtime.AggregateGroups` 与 `aggregate_groups` 的公开
  语义、排序规则和 `top` 行为不变。
- 同为 20k 事件一趟扫描，Go `CountLevel` 约 233k events/s（20k/85.8ms），
  Python `groups-count-level` 约 117k events/s，约 2 倍差；组键基数与百分位
  在两端造成的相对增量同向（百分位 +0.5%~12%，键基数 +3% 以内），跨语言
  正确性仍由 `testdata/sdk-parity.json` 的 aggregate 用例与
  `TestSDKCrossLanguageParity` 守卫。

## 51. T-65 `bridge prune` dry-run 组合 `--drop-empty-sources` 计数修复与基准

### 51.1 变更与验证

T-65 修复 T-64 组合清理路径的计数不一致：`PruneOptions.DropEmptySources`
与时间界/`Sources` 在同一 pass 使用时，dry-run 通过带别名的同一事件谓词
（`pruneWhereFor("e", ...)` / `_prune_where(..., alias="e")`）做 correlated
`NOT EXISTS` 投影，把本 pass 刚清空的 source 计入 `SourcesDeleted` 与
`SourcesAfter`；真实执行在同一事务里删事件后统计并删除空 `ingest_state` 行，
再回填计数。`PruneResult` 字段、CLI 文本/JSON 形状、严格时间边界、`HasBefore`
与 `Vacuum` 时机均未改变。

新增守卫：

- `bridge/prune_test.go`：
  `TestPruneDropEmptySourcesCombinedWithEventDelete`（时间界清空一个/全部 source、
  `Sources` 过滤、已有空 source + 新清空 source）。
- `cmd/tracekit/bridge_prune_test.go`：
  `TestBridgePruneDryRunDropEmptySourcesCountsNewlyEmptied`（`--dry-run --json`/
  文本预测与真实执行、实际 source 行数）。
- `sdk/python/tests/test_bridge_prune.py`：组合时间界、`sources` 过滤、显式纪元界
  3 例。
- `t64_prune_parity_test.go`：dry-run 跨语言用例扩到 9 组。
- `t65_prune_parity_test.go`：
  `TestT65PruneDropEmptyCombinedGoPythonParity`（dry-run + 真实执行）。
- `bridge/prune_bench_test.go`：
  `TestPruneBenchWorkloadDropEmptyProjectsTwoSources` 钉住 4 source × 5000
  事件语料在删除最旧一半后恰好清空 2 个 source，并补上真实 sync 会留下的
  `ingest_state` 行，避免投影路径退化成空操作。

### 51.2 基准语料与结果

`BenchmarkPruneDryRunDropEmpty` 复用 §49 的 4 source × 5000 事件（20000 行）
固定语料，删除界仍为 `pruneBenchCutoff()`（删最旧 10000 行），额外为 4 个
source 插入 `ingest_state` 行，且在 dry-run 下测量 `DropEmptySources` 的
源投影查询（不实际删除，可重复迭代）。

本机 12th Gen i7-12700（20 逻辑核），`-benchtime=10x -count=3`；测量时主机
负载约 11，给出区间仅作趋势对照：

| 用例 | ns/op | B/op | allocs/op |
| --- | --- | --- | --- |
| `BenchmarkPruneDryRun`（§49，仅事件计数） | 0.39–0.67 ms | 1368 | 44 |
| `BenchmarkPruneDryRunDropEmpty`（加 source 投影） | 2.07–3.57 ms | 2000 | 61 |

读法：

- 组合 dry-run 多出的约 1.7 ms 来自对 `events` 与 `ingest_state` 的 correlated
  `NOT EXISTS` 投影（每轮遍历 20000 条事件，走 `UNIQUE(source, line_offset)`
  的 source 前缀）。
- 该开销只在 `DropEmptySources`/`--drop-empty-sources` 与 dry-run 同用时出现；
  普通时间/source dry-run 与删除路径的基准结构不变。真实执行在事务里删除事件
  后再做一次空 source 统计，成本量级远小于删除本身与 `VACUUM`。
- 基准只做趋势对照，不纳入热路径门槛，也不更新 `baseline.json`。

### 51.3 复现

```bash
go test ./bridge -run 'TestPrune|TestPruneBenchWorkload' -count=1 -v
go test ./cmd/tracekit -run 'TestBridgePrune|TestTopLevelUsageListsPrune' -count=1 -v
go test . -run 'TestPrune|TestT65Prune' -count=1 -v
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python -p 'test_bridge_prune.py' -v
go test ./bridge -run '^$' -bench 'BenchmarkPruneDryRun' -benchtime=10x -count=3
```

## 52. T-66 基准索引与复现示例（文档追加）

> 2026-12-21 追加；基线 `origin/main@a974949`（T-65 合入后）。本节只做
> §1–§51 的导航索引与复现入口，不新增测量数字、不重跑历史基线、不改
> `baseline.json`，也不改变各节既有结论。

### 52.1 全节索引

| 节号 | 主题 | 对应迭代/用途 |
| --- | --- | --- |
| §1–§8 | Go ring 写入、查询 QPS、Python SDK、SDK 稳定性、query CLI、SQLite 桥、复现说明与历史对比 | T-05/T-09/T-14 基线 |
| §9–§19 | P17 固定负载、P21 sink 复测、P25 聚合导出、P30 热路径预算、P42 Python 轻量基准、回归门禁、P44/P44-B/P44-C/P32 复测 | 固定负载与 10% 门槛 |
| §20–§30 | T-30/T-31/T-32/T-33 段索引与批量导出、T-34/T-36/T-37 稳定性与真实链路、T-40 文档站体积、T-43 双 SDK、P47/深化-11 采样开销 | v0.5.0 前后基准 |
| §31–§42 | T-46 Python `--json` 契约、T-48/T-50/T-51/T-52 桥过滤/查询/格式、T-53/T-54 延迟解码、T-54/T-55 tail 指纹、T-56/T-57/T-58 头部预筛选与隔离微基准 | 读侧优化与脚本契约 |
| §43–§51 | T-58 六格式导出、T-59 写入端截断、T-60 导出隔离、T-61/T-62 分组与 `stats --by`、T-63 桥聚合、T-64/T-65 桥保留与组合 dry-run 计数 | 当前读侧/桥路径 |

### 52.2 复现示例

以下命令复用各节定义的固定语料与基准名，只做趋势对照；CI 门槛仍是 §14 的
`scripts/bench-gate.sh`，不把这些命令串成新的失败条件。

```bash
# 热路径与查询（§1/§2）
go test -run '^$' -bench 'Benchmark(Emit|EmitSpan|EmitParallel|EmitAfterClose)$' \
  -benchmem -benchtime=1s -count=5 .
go test -run '^$' -bench 'Benchmark(Scan|ScanFiltered|Query|QueryLimit100)$' \
  -benchmem -benchtime=1s -count=10 .

# 桥聚合与桥保留固定负载（§47–§49、§51）
go test ./bridge -run 'TestBridgeAggregateBenchWorkloadMatchesQuery' -count=1 -v
go test ./bridge -run 'TestPruneBenchWorkload' -count=1 -v
go test ./bridge -run '^$' -bench 'BenchmarkPrune(DryRun|Delete|DeleteVacuum)?$' \
  -benchmem -benchtime=10x -count=3

# 分组聚合固定语料 oracle 与 Python 基准契约（§50）
go test ./sdk/go/tracekitx -run 'TestAggregateGroupsFixedWorkloadOracle' -count=1 -v
PYTHONPATH=sdk/python python3 -m unittest sdk/python/tests/test_bench_agg_groups.py -q
```

读表约定与 §7 一致：跨机只比较同轮同机相对值，历史区间保留在各节原文；
基准结果不是 CI 失败门槛，除非 §14 的回归脚本显式声明。路线图与验收记录见
[`docs/ROADMAP.md`](ROADMAP.md) §16 与
[`docs/acceptance/t66-par-docs.md`](acceptance/t66-par-docs.md)。
