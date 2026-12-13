# T-36 · 五项目 W-T 回归与 Go/Python SDK 稳定性巡检

> 分支：`t36-wt-regression`（基于 `origin/main@4032c95`，T-34/T-35 已合入）
> 日期：2026-12-13 至 2026-12-14
> 环境：Linux amd64；Go 1.23.1；Python 3.13.5（platoon `.venv`）；
> i7-12700（20 线程）、32 GB、Linux 5.15、NVMe
> 方式：五项目只读 `git show` / 独立 acceptance 进程；SDK 测试在全新进程中
> 重复运行；基准复用 T-34 的公开 SDK 入口
>
> 本页对应 T-36 工作包的三项交付：
>
> 1. 五项目 W-T 接入验收回归（各仓关键事件 ≥3 类校验脚本）；
> 2. Go/Python 双 SDK 稳定性巡检；
> 3. T-34 基准数字入 [`docs/benchmarks.md`](benchmarks.md) §24/§25。
>
> 相关页面：[W-T 事件覆盖审计](wt-coverage-audit.md)（T-31/T-35/T-36 快照与
> main 前沿）、[T-34 使用一致性抽查](wt-consistency-p34.md)、
> [T-34 接入稳定性复跑](wt-stability-p34.md)、
> [性能基准 §24/§25](benchmarks.md)。

## 1. 结论摘要

- **W-T 接入回归 5/5 通过**：`scripts/verify-wt-regression.py --ref main`
  对五仓当前 `main` 检查 **≥3 类 + 目录关键事件**，全部 PASS；类别为
  3/3/5/4/4，目录命中为 7/7、7/7、6/6、7/7、7/7。
- **验收重复 30/30 通过**：`scripts/wt-stability.sh --iterations 3 --count 3
  --mode both` 共 3 轮 × 2 模式 × 5 项目 = 30 个项目级运行，每个运行内部
  `WT_REPEAT=3`；0 fail、0 skip。
- **SDK 稳定性 30/30 通过**：10 轮 × 3 个套件（Go SDK、Go SDK `-race`、
  Python SDK）= 30 次独立进程运行；0 fail。Go SDK 中位 0.60 s，race 中位
  1.58 s，Python 中位 8.79 s。
- **T-34 基准已入档并复核**：§24 保留 T-34 原始数字；§25 给出 T-36 复跑
  对照，Go 查询/窗口/导出与 Python 扫描/索引都在 T-34 的噪声范围内。
- **一个观察项**：agent-runtime 的当前 `main` 不再包含快照里的
  `process.stop`、`session.end`、`provider.first_delta`，但 5 类覆盖和
  6/6 目录命中仍成立；默认只报警告，`--strict-drift` 可升级为失败。

## 2. 五项目 W-T 接入验收回归

### 2.1 新增校验脚本

[`scripts/verify-wt-regression.py`](../scripts/verify-wt-regression.py) 面向
**当前 checkout / `--ref`**，而不是 T-31 的 `wt-tracekit` 快照：

- 读取 `testdata/wt-coverage.json` 的事件→类别映射；
- 用 `git ls-tree` + `git show` 只读收集非测试 Go/Python 源码里的引号事件
  字面量；
- 要求每个项目至少覆盖 **3 类 A–E**；
- 要求 `testdata/event-catalog.json` 的关键事件全部存在；
- 快照事件在当前 ref 缺失时给 warning，`--strict-drift` 时升级为 failure；
- 支持 `--json`，缺失下游目录时 SKIP，适合 tracekit-only CI。

公共的只读 git/事件收集逻辑抽到
[`scripts/wt_coverage_lib.py`](../scripts/wt_coverage_lib.py)，由
`verify-wt-coverage.py`（快照模式）和新脚本共用。

### 2.2 当前 main 结果

审计对象为五仓 `main`（不是工作区 HEAD；certwarden 工作区当时在
`p47-contract-snapshot`）：

| 项目 | `main` | 类别（A–E） | 类别数 | 目录命中 | 快照事件漂移 |
| --- | --- | --- | ---: | ---: | --- |
| platoon | `34ef417` | A/B/E | 3 | 7/7 | 无 |
| tun-cake | `09faafc` | A/C/E | 3 | 7/7 | 无 |
| agent-runtime | `c659f62` | A/B/C/D/E | 5 | 6/6 | `process.stop`、`session.end`、`provider.first_delta` |
| fwdstack | `48d1e5a` | A/B/D/E | 4 | 7/7 | 无 |
| certwarden | `ba4fb06` | A/B/D/E | 4 | 7/7 | 无 |

```text
$ python3 scripts/verify-wt-regression.py --ref main
PASS platoon: categories=A,B,E (3) head=34ef417 catalog=7/7
PASS tun-cake: categories=A,C,E (3) head=09faafc catalog=7/7
PASS agent-runtime: categories=A,B,C,D,E (5) head=c659f62 catalog=6/6
  - snapshot event drift (warning): ['process.stop', 'provider.first_delta', 'session.end']
PASS fwdstack: categories=A,B,D,E (4) head=48d1e5a catalog=7/7
PASS certwarden: categories=A,B,D,E (4) head=ba4fb06 catalog=7/7
verify-wt-regression: checked=5 skipped=0 failed=0 ref=main min_categories=3
```

agent-runtime 的 3 个漂移事件属于 `wt-tracekit` 快照的历史叫法；`main` 已
使用 `process.start`、`session.*`、`provider.request/response` 等事件，因此
类别覆盖和目录命中不受影响。需要“快照事件一个都不能少”时运行
`--strict-drift`，此时只有 agent-runtime 失败。

### 2.3 快照矩阵

T-31/T-35 的 `wt-tracekit` 快照仍可复现：

```text
$ python3 scripts/verify-wt-coverage.py --strict-head
PASS platoon: categories=A,B,E (3) head=e5ca859 catalog=7/7
PASS tun-cake: categories=A,C,E (3) head=9d36a3b catalog=5/7
PASS agent-runtime: categories=A,B,C,D,E (5) head=cfcde1a catalog=5/6
PASS fwdstack: categories=A,B,D,E (4) head=de62409 catalog=5/7
PASS certwarden: categories=A,B,D,E (4) head=7e1e28a catalog=4/7
verify-wt-coverage: checked=5 skipped=0 failed=0 (matrix 2026-12-13)
```

`testdata/wt-coverage.json` 的 `main_head` 已刷新到 §2.2 的五个 SHA；
`head`、`catalog.missing` 和矩阵的 ≥3 类规则未改。详见
[W-T 事件覆盖审计 §8](wt-coverage-audit.md#8-t-36-接入验收回归当前-main-的-3-类与关键事件)。

### 2.4 验收重复

```bash
export PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=auto
WT_ROOT=/home/appen/repos ./scripts/wt-stability.sh \
  --iterations 3 --count 3 --mode both \
  --log-dir /tmp/t36-stability --json
```

| 项目 | 运行 | PASS | FAIL | SKIP | 通过率 |
| --- | ---: | ---: | ---: | ---: | ---: |
| platoon | 6 | 6 | 0 | 0 | 100.0% |
| tun-cake | 6 | 6 | 0 | 0 | 100.0% |
| agent-runtime | 6 | 6 | 0 | 0 | 100.0% |
| fwdstack | 6 | 6 | 0 | 0 | 100.0% |
| certwarden | 6 | 6 | 0 | 0 | 100.0% |
| **合计** | **30** | **30** | **0** | **0** | **100.0%** |

6 个 acceptance 进程的耗时中位 **3.83 s**，范围 **3.77–4.40 s**；
本轮没有出现 10 s 级慢轮次，`latest` 与 `pinned` 都稳定在 4 s 附近。同一轮
`verify-wt-coverage.py --strict-head` 与 `TestWTCoverageMatrix` 均通过。

## 3. Go/Python SDK 稳定性巡检

### 3.1 新增脚本

[`scripts/sdk-stability.sh`](../scripts/sdk-stability.sh) 每轮启动三个独立
进程：

| 套件 | 命令 | 目的 |
| --- | --- | --- |
| `go-sdk` | `go test -count=N ./sdk/go/tracekitx` | Go SDK 包内测试重复 N 次 |
| `go-sdk-race` | `go test -race -count=1 ./sdk/go/tracekitx` | 数据竞争 |
| `python-sdk` | `PYTHONPATH=sdk/python python -m unittest discover -s sdk/python/tests` | Python SDK 全量 unittest |

脚本记录每个套件的耗时、PASS/FAIL，失败时可用 `--log-dir` 保留日志并打印
尾部；`--json` 输出机器可读摘要。

### 3.2 结果

```bash
./scripts/sdk-stability.sh --iterations 10 --count 3 \
  --log-dir /tmp/t36-sdk-stability --json
```

| 套件 | 运行 | PASS | FAIL | 通过率 | 耗时中位 | 范围 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `go-sdk` | 10 | 10 | 0 | 100.0% | 0.60 s | 0.53–2.49 s |
| `go-sdk-race` | 10 | 10 | 0 | 100.0% | 1.58 s | 1.54–2.05 s |
| `python-sdk` | 10 | 10 | 0 | 100.0% | 8.79 s | 8.26–18.68 s |
| **合计** | **30** | **30** | **0** | **100.0%** | — | — |

巡检期间共享主机 load average 约 **9.3–10.1**，Python 最慢一轮 18.68 s
仍通过；没有出现 SDK 测试 flake、超时或 data race。失败日志目录为空。

> Go SDK 的 `-count=3` 只重复 `sdk/go/tracekitx` 包；`-race` 每轮 `count=1`，
> 避免把 race 构建时间误当成测试重复。Python 套件每轮都是全新进程，覆盖
> 模块级状态泄漏。

## 4. T-34 基准数字入档与复跑

T-34 的完整数字在 [`benchmarks.md` §24](benchmarks.md#24-t-34-sdk-独立基准与五项目接入稳定性复跑)：
Go emit/query/aggregate/export/stats、Python emit/query/stats/index，以及
五项目稳定性。T-36 在 §25 增加一次同入口复跑，确认数字仍可复现，并把
T-34 中位与 T-36 中位并排列出。

### 4.1 Go SDK 对照

| 场景 | T-34 §24 中位 | T-36 中位 | 变化 | 分配 |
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

- **窗口索引收益 7.35×**（84.94 / 11.55 ms），T-34 §24 为 6.65×，T-33
  core 为 7.10×；方向和量级一致，分配数完全一致（7,120,172 B/op、
  118,352 allocs）。
- 查询/导出差异在共享主机负载（本轮 Go 负载 6.1–7.6）的 ±10% 噪声内；
  `ExportFiltered` 的 +6.5% 来自全量解码与落盘抖动，不是编码器回归。

### 4.2 Python SDK 对照

| 场景 | T-34 §24 中位 | T-36 中位 | 变化 |
| --- | ---: | ---: | ---: |
| emit memory | 8.383 µs/event | 8.127 µs | -3.1% |
| emit persist | 8.494 µs/event | 8.258 µs | -2.8% |
| scan-all | 152.13 ms | 152.54 ms | +0.3% |
| query-filtered | 160.35 ms | 164.20 ms | +2.4% |
| query-limit100 | 0.850 ms | 0.840 ms | -1.2% |
| agg-p95 | 186.29 ms | 178.94 ms | -3.9% |
| stats empty | 0.875 µs | 0.862 µs | -1.5% |
| stats full | 21.18 µs | 17.49 µs | -17.4% |
| scan-window off/on | 150.70 / 15.67 ms | 154.81 / 15.52 ms | 9.98×（T-34 9.37×） |
| export-window off/on | 181.81 / 51.50 ms | 174.68 / 42.71 ms | 4.09×（T-34 4.12×） |
| build-index | 158.67 ms | 161.74 ms | +1.9% |
| load-index | 0.10 ms | 0.10 ms | 持平 |

- Python 本轮在 load average **3.8–5.0** 下重跑，3 轮中位与 T-34 同档；
  扫描窗口 **9.98×**、导出窗口 **4.09×**，与 T-34 的 9.37× / 4.12×
  一致。
- 全量 scan/export 的 on/off 比值为 **0.99× / 1.01×**，索引保持中性；
  没有发现 Python 编解码或索引回归。

## 5. 复现命令

```bash
# 五项目当前 main 的 ≥3 类 + 关键事件
python3 scripts/verify-wt-regression.py --ref main
python3 scripts/verify-wt-regression.py --ref main --json

# 快照矩阵与 Go 单测
python3 scripts/verify-wt-coverage.py --strict-head
go test -run TestWTCoverageMatrix -count=1 .

# 五项目 acceptance 重复
export PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=auto
WT_ROOT=/home/appen/repos ./scripts/wt-stability.sh \
  --iterations 3 --count 3 --mode both --json

# Go/Python SDK 稳定性
./scripts/sdk-stability.sh --iterations 10 --count 3 --json

# 基准（§24/§25 的入口）
go test -run '^$' -bench 'BenchmarkSDK' -benchmem -benchtime=1s -count=5 \
  ./sdk/go/tracekitx
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_smoke.py --json
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_index.py --runs 5
```

## 6. 结论

- **接入回归可复跑**：当前五仓 `main` 通过 ≥3 类与目录关键事件检查，
  acceptance 30/30、快照矩阵 5/5。
- **SDK 稳定**：Go SDK、Go `-race`、Python SDK 各 10 轮全部通过；没有
  观察到 flake 或 data race。
- **T-34 基准没有漂移**：Go 窗口索引 7.35×、Python 窗口扫描 9.98× /
  导出 4.09×，与 T-34/T-33 同档；分配数不变，`bench/baseline.json` 未刷新，
  §14 的 10% 门禁继续有效。
- **需要继续观察**：agent-runtime 的快照事件漂移、fwdstack CLI 未接线、
  certwarden 续期/业务入口 stub；这些是下游接入缺口，不是 tracekit
  回归失败。
