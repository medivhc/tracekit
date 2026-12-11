# tracekit 基准报告（v0.1.0 / T-02）

> 日期：2026-12-12
> 代码：`main` @ `440a926`（T-01 + p1-query-extras），基准补丁见 T-02 分支
> 结论：热路径 `Emit`/`EmitSpan` 稳定在 **约 109 / 117 ns/op，0 B/op，0 allocs/op**；ring 全量查询 64k 事件约 **71 ms**；NDJSON flush 吞吐约 **5.1M events/s**。

## 1. 机器与环境

| 项 | 值 |
|---|---|
| CPU | 12th Gen Intel(R) Core(TM) i7-12700，20 个逻辑核，报告主频 4.5 GHz |
| 内存 | 32 GB（benchmark 时可用约 20 GB） |
| 内核 | Linux 5.15.0-139-generic（Ubuntu 20.04） |
| 架构 | linux/amd64 |
| Go | go1.23.1 |
| 存储 | NVMe（`/dev/nvme0n1p2`），基准写临时目录 |
| 并发 | 默认 `GOMAXPROCS=20` |

> 绝对数字会随机器、内核、磁盘和 CPU 频率变化；关注量级、分配次数和相对关系。

## 2. 复现命令

```bash
GOPROXY=https://goproxy.cn,direct \
  go test -run '^$' -bench . -benchmem -count=3
```

每个基准跑 3 轮，下表取中位数。基准代码见 `bench_test.go`。

## 3. 结果摘要

| 基准 | 场景 | 中位数 | 内存/轮 | 分配/轮 | 摊薄 |
|---|---|---:|---:|---:|---:|
| `BenchmarkEmit` | ring 写入，3 个 kv 字段 | **108.7 ns/op** | 0 B | 0 | — |
| `BenchmarkEmitSpan` | ring 写入，带 span，3 个 kv 字段 | **116.5 ns/op** | 0 B | 0 | — |
| `BenchmarkSnapshot` | ring 全量查询 65,536 事件 | **70.93 ms/op** | 100.8 MB | 1,314,808 | 1.08 µs/事件 |
| `BenchmarkQuery` | NDJSON 查询 20,000 事件（事件名 + kv 过滤） | **59.79 ms/op** | 47.4 MB | 600,031 | 2.99 µs/事件 |
| `BenchmarkNDJSONFlush` | 2,048 事件 drain + 渲染 + bufio flush | **399.9 µs/op** | 66.6 KB | 2,048 | 195 ns/事件 |

派生吞吐（单核、单 goroutine）：

- ring 写入：约 **9.2M events/s**（`Emit`）/ **8.6M events/s**（`EmitSpan`）。
- ring 全量查询：约 **0.92M events/s**（64k 事件整批 `Snapshot`）。
- 文件查询：约 **0.33M events/s**（含 JSON 解码与过滤）。
- NDJSON flush：约 **5.1M events/s**（页缓存写入，未 fsync）。

## 4. 逐项说明

### 4.1 ring 写入（热路径）

```
BenchmarkEmit-20       108.7 ns/op   0 B/op   0 allocs/op
BenchmarkEmitSpan-20   116.5 ns/op   0 B/op   0 allocs/op
```

- 覆盖 `time.Now`、原子序号、per-slot `TryLock`、kv 编码和定长槽复制。
- 基准运行时间足够长，ring 会自然环绕，包含稳态覆盖（丢最旧）路径。
- 满足 T-01 硬指标：**< 200 ns、`testing.AllocsPerRun == 0`**。
- 相对 T-01 首测（约 110–120 ns）无回退。

原始三轮：

```
BenchmarkEmit-20       10988190   108.7 ns/op   0 B/op   0 allocs/op
BenchmarkEmit-20        9626617   109.4 ns/op   0 B/op   0 allocs/op
BenchmarkEmit-20        9843538   108.1 ns/op   0 B/op   0 allocs/op
BenchmarkEmitSpan-20    9113109   116.9 ns/op   0 B/op   0 allocs/op
BenchmarkEmitSpan-20    9248686   116.5 ns/op   0 B/op   0 allocs/op
BenchmarkEmitSpan-20    9162764   114.0 ns/op   0 B/op   0 allocs/op
```

### 4.2 ring 查询（`Snapshot`）

```
BenchmarkSnapshot-20   15–16   70.93 ms/op   100.8 MB/op   1,314,808 allocs/op
```

- 预填满 65,536 槽（默认 ring），每轮完整 `Snapshot` 并解码为 `[]Event`。
- 约 **1.08 µs/事件**、20 次分配/事件，主要来自：
  - 每事件 `Name` 字符串复制；
  - kv JSON body 解码为 `map[string]any`（`json.Decoder` + `json.Number`）；
  - 输出切片扩容。
- 这是**查询/诊断路径**，不在业务热路径上；`Snapshot` 只跳过正在写入的槽，不会阻塞 `Emit`，也不会消费 ring。
- 若仅需少数事件，使用 `Query` 的文件过滤或按 span/时间缩小范围，成本与命中量线性相关。

### 4.3 NDJSON 文件查询（`Query`）

```
BenchmarkQuery-20   18–19   59.79 ms/op   47.4 MB/op   600,031 allocs/op
```

- 单段 20,000 事件，过滤条件 `event == "bench.query"` 且 `kv.queue == "inbound"`，全部命中。
- 约 **2.99 µs/事件**、30 次分配/事件；成本以 JSON 解码和 map 构造为主。
- 文件按名顺序流式读取，`--limit` 会在达到上限后停止，适合先用 `--event`/`--since` 缩小范围。

### 4.4 NDJSON flush（落盘消费端）

```
BenchmarkNDJSONFlush-20   2971–3007   399.9 µs/op   2048 events/flush   66.6 KB/op   2048 allocs/op
```

- 计时只包含 `Flush`：drain ring → 渲染 NDJSON（时间格式化、转义）→ 64 KiB `bufio.Writer` → 内核。
- 每批 2,048 事件，约 **195 ns/事件**、约 **32.5 B/事件**、1 次分配/事件。
- 分配主要是每条事件的时间字符串/格式化临时对象；不在 `Emit` 路径上。
- 未调用 `fsync`，因此这是页缓存写吞吐；持久性边界见 `docs/DESIGN.md` §6.4。
- 固定 1 GiB 段阈值、关闭后台 flush 干扰，测量稳定写路径；分段轮转由 `TestNDJSONPersistRotateAndQuery` 覆盖。

## 5. 解读与建议

1. **热路径足够快**：单事件 109 ns，业务侧每秒 10 万事件仅消耗约 1.1% 单核。
2. **ring 容量与内存**：默认 65,536 槽约 23 MiB；嵌入资源受限进程（如 tun-cake）可配置 `Capacity`，代价是更早覆盖。
3. **落盘不是瓶颈**：flush 约 5.1M events/s，远高于 ring 写入的 9.2M events/s，正常负载下 `Dropped` 应为 0。
4. **查询注意范围**：`Snapshot`/`Query` 会构造 `map[string]any`，适合诊断接口而非高频调用；线上按时间/span/event 过滤后再导出。
5. **不要用 `-race` 数字做容量规划**：race detector 会显著放慢所有路径；本报告为普通构建。

## 6. 原始输出

```
goos: linux
goarch: amd64
pkg: medivhc/tracekit
cpu: 12th Gen Intel(R) Core(TM) i7-12700
BenchmarkEmit-20           10988190       108.7 ns/op       0 B/op       0 allocs/op
BenchmarkEmit-20            9626617       109.4 ns/op       0 B/op       0 allocs/op
BenchmarkEmit-20            9843538       108.1 ns/op       0 B/op       0 allocs/op
BenchmarkEmitSpan-20        9113109       116.9 ns/op       0 B/op       0 allocs/op
BenchmarkEmitSpan-20        9248686       116.5 ns/op       0 B/op       0 allocs/op
BenchmarkEmitSpan-20        9162764       114.0 ns/op       0 B/op       0 allocs/op
BenchmarkSnapshot-20             15    70386008 ns/op   100804150 B/op   1315082 allocs/op
BenchmarkSnapshot-20             16    71128924 ns/op   100794847 B/op   1314808 allocs/op
BenchmarkSnapshot-20             16    70928178 ns/op   100794874 B/op   1314808 allocs/op
BenchmarkQuery-20                19    59461193 ns/op    47381081 B/op    600031 allocs/op
BenchmarkQuery-20                19    60316415 ns/op    47381520 B/op    600031 allocs/op
BenchmarkQuery-20                18    59785981 ns/op    47381400 B/op    600031 allocs/op
BenchmarkNDJSONFlush-20        2989      400401 ns/op        2048 events/flush    66569 B/op    2048 allocs/op
BenchmarkNDJSONFlush-20        2971      399895 ns/op        2048 events/flush    66576 B/op    2048 allocs/op
BenchmarkNDJSONFlush-20        3007      397606 ns/op        2048 events/flush    66563 B/op    2048 allocs/op
PASS
```
