# T-37 · 五项目真实链路抽样与 Go/Python SDK 基准

> 分支：`t37`（基于 `origin/main@7fc0fa3`，T-36 已合入）
> 日期：2026-12-14
> 环境：Linux amd64；i7-12700（20 线程）、32 GB、Linux 5.15、NVMe；
> Go 1.23.1；Python 3.13.5（platoon `.venv`）；共享主机 load 3–11
> 方式：五项目只读；能直接启动产品进程的项目跑真实 CLI/daemon，fwdstack
> 用 `go test -overlay` 注入一次性探针，不修改其工作树
> 脚本：[`scripts/wt-live-smoke.sh`](../scripts/wt-live-smoke.sh)
> 相关页面：[T-36 W-T 回归与 SDK 稳定性](t36-wt-regression.md)、
> [W-T 事件覆盖审计](wt-coverage-audit.md)、
> [性能基准 §26](benchmarks.md#26-t-37-真实链路回归轮次的双-sdk-基准)。

## 1. 结论摘要

- **真实链路抽样 5/5 通过。** 每个项目都产出了可解析的 NDJSON，并验证了
  至少 1 个目录关键事件；实际验证的是多事件集合：
  - platoon：`pipeline.stage.start`、`task.dispatch`、`task.deliver`、
    `acceptance.result`；
  - tun-cake：`session.start`、`session.stop`；
  - agent-runtime：`process.start`、`api.request`；
  - fwdstack：`udp.mux.open`、`udp.endpoint.bind`、`udp.deliver`、
    `udp.write`、`udp.endpoint.close`、`udp.mux.close`；
  - certwarden：`process.start`、`process.stop`。
- **事件数与 trace 关联可核验。** 五个样本分别产生 47、5、12、11、4 条
  事件，trace id 数分别为 5、1、3、1、1；所有事件均带 trace id。
- **双 SDK 基准已入档。** Go SDK 3 轮 × 5 样本、Python SDK 6 轮，
  数字写入 [`docs/benchmarks.md` §26](benchmarks.md#26-t-37-真实链路回归轮次的双-sdk-基准)。
  Go 热路径 `Emit 119.5 ns`、`EmitError 161.6 ns`，均 0 alloc；窗口索引
  **7.15×**。Python emit **6.49 µs/event**，窗口扫描 **9.42×**、窗口导出
  **6.52×**；全量扫描/导出保持中性。
- **没有修改下游仓。** platoon、tun-cake、agent-runtime、certwarden 只执行
  构建或测试；fwdstack 的探针通过 `-overlay` 虚拟加入，仓库工作树保持干净。

## 2. 真实链路抽样

### 2.1 抽样脚本

[`scripts/wt-live-smoke.sh`](../scripts/wt-live-smoke.sh) 为每个项目选择一条
可复跑的真实路径，并在临时目录收集 NDJSON：

| 项目 | 真实路径 | 关键事件校验 |
| --- | --- | --- |
| platoon | `pytest tests/e2e/test_tracing.py` 完整任务闭环 | `pipeline.stage.start`、`task.dispatch`、`task.deliver`、`acceptance.result` |
| tun-cake | 编译并启动 `tun-cake --run`，创建临时 TUN，SIGTERM 关闭 | `session.start`、`session.stop` |
| agent-runtime | 编译并启动 `agent-runtime serve`，带 token 请求 `/v1/healthz` | `process.start`、`api.request` |
| fwdstack | 用 `go test -overlay` 在 UDP 包上注入磁盘 tracer 探针 | `udp.mux.*`、`udp.endpoint.*`、`udp.deliver`、`udp.write` |
| certwarden | 编译并执行 `warden-server migrate` | `process.start`、`process.stop` |

脚本递归读取所有 `*.ndjson`，统计事件名、级别和 trace id；缺事件或没有
NDJSON 时返回非零。`--json` 输出机器可读摘要，`--log-dir` 保留结果与日志。

> tun-cake 的 daemon 样本需要 root/CAP_NET_ADMIN；脚本会创建并删除
> `t37t<pid>` 临时 TUN，不配置地址或路由，不承载业务流量。
> fwdstack 的 data plane 还没有 trace 配置入口，因此用 overlay 探针直接
> 驱动真实 `internal/udp` mux 与磁盘 tracer；探针只存在于临时目录。

### 2.2 结果

```text
$ WT_ROOT=/home/appen/repos ./scripts/wt-live-smoke.sh
PASS platoon: mode=pytest-e2e events=47 files=5
PASS tun-cake: mode=daemon-run events=5 files=1
PASS agent-runtime: mode=serve-healthz events=12 files=1
PASS fwdstack: mode=udp-overlay-test events=11 files=1
PASS certwarden: mode=cli-migrate events=4 files=1
project        status head       mode                  events  expected
agent-runtime  pass   12527af    serve-healthz             12  process.start,api.request
certwarden     pass   8dfe7c9    cli-migrate                4  process.start,process.stop
fwdstack       pass   1238151    udp-overlay-test          11  udp.mux.open,udp.endpoint.bind,udp.deliver,udp.write,udp.endpoint.close,udp.mux.close
platoon        pass   34ef417    pytest-e2e                47  pipeline.stage.start,task.dispatch,task.deliver,acceptance.result
tun-cake       pass   5cf0e9b    daemon-run                 5  session.start,session.stop
wt-live-smoke: checked=5 passed=5 failed=0
```

| 项目 | 分支 / HEAD | 模式 | 事件数 | trace id 数 | 关键事件命中 | 结果 |
| --- | --- | --- | ---: | ---: | --- | --- |
| platoon | `main@34ef417` | `pytest-e2e` | 47 | 5 | 4/4 | PASS |
| tun-cake | `main@5cf0e9b` | `daemon-run` | 5 | 1 | 2/2 | PASS |
| agent-runtime | `main@12527af` | `serve-healthz` | 12 | 3 | 2/2 | PASS |
| fwdstack | `main@1238151` | `udp-overlay-test` | 11 | 1 | 6/6 | PASS |
| certwarden | `main-dev@8dfe7c9` | `cli-migrate` | 4 | 1 | 2/2 | PASS |

> certwarden 的共享工作树当时在 `main-dev`（高于 `main@ba4fb06`）；本轮
> 真实链路抽样使用该工作树，并由脚本记录 `git_branch`/`git_head`。T-36 §8
> 的源码覆盖审计仍按 `main` 进行。

### 2.3 逐项目观察

- **platoon**：`tests/e2e/test_tracing.py` 的完整任务闭环产出
  `task.dispatch`、`task.deliver`、`acceptance.result` 和 9 组
  `pipeline.stage.start/end`。5 个 NDJSON 文件来自 6 个 pytest 用例，
  既覆盖显式 `configure_tracing`，也覆盖 `PLATOON_TRACE_*` 环境变量路径。
- **tun-cake**：daemon 在真实 TUN 上启动后立即写入 `session.start`；
  SIGTERM 后 `session.stop` 落盘。关闭时 runner 读到已关闭的 TUN 会产生
  1 条 `runner.error`，这是预期的关闭噪声，不影响两个 session 事件。
- **agent-runtime**：空数据目录启动 `serve`，先写 `process.start`，随后
  写 `store.recover`、`session.recover`、`engine.recover`、
  `engine.readonly`；带 Bearer token 的 `GET /v1/healthz` 写
  `api.request`。3 个 trace id 分别对应进程根、恢复流程和 HTTP 请求。
- **fwdstack**：overlay 探针通过真实 `udp.NewMux` 绑定端点、收包、回写、
  关闭端点和 mux，产生完整的 UDP 事件链，并以磁盘 tracer 写入 NDJSON。
  这证明 `wt-tracekit` 的 UDP 埋点在当前 `main` 仍可运行。
- **certwarden**：`migrate` 通过带 tracing 的 CLI 入口执行，产出
  `process.start` 和 `process.stop`。没有启动证书服务端口，避免在共享主机
  上留下监听进程。

### 2.4 复跑

```bash
cd /home/appen/repos/tracekit-t37-wt-live
WT_ROOT=/home/appen/repos ./scripts/wt-live-smoke.sh
WT_ROOT=/home/appen/repos ./scripts/wt-live-smoke.sh --json
WT_ROOT=/home/appen/repos ./scripts/wt-live-smoke.sh --project tun-cake
WT_ROOT=/home/appen/repos ./scripts/wt-live-smoke.sh --log-dir /tmp/t37-live
```

## 3. 双 SDK 基准

### 3.1 Go SDK

命令与 §24/§25 相同：公开 `Runtime` API、固定负载集、3 轮 × 5 样本，
`-benchtime=1s -benchmem`。下表取 15 个样本的中位；Go 轮次开始时
load average 为 9.06、7.73、7.08。

| 场景 | T-34 §24 | T-36 §25 | **T-37** | 相对 T-36 | 分配（T-37） |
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

### 3.2 Python SDK

Python 使用 3.13.5，`bench_smoke.py --json` 与 `bench_index.py --runs 5`
共跑 6 轮（两批各 3 轮）。下表取 6 个轮次的中位；load 在 3.1–11.2 之间
波动，单轮绝对值受宿主争用影响。

**smoke / query / stats**

| 场景 | T-34 §24 | T-36 §25 | **T-37** | 相对 T-36 |
| --- | ---: | ---: | ---: | ---: |
| emit memory | 8.383 µs/event | 8.127 µs | **6.494 µs** | -20.1% |
| emit persist | 8.494 µs/event | 8.258 µs | **6.505 µs** | -21.2% |
| scan-all | 152.13 ms | 152.54 ms | **152.66 ms** | +0.1% |
| query-filtered | 160.35 ms | 164.20 ms | **129.35 ms** | -21.2% |
| query-limit100 | 0.850 ms | 0.840 ms | **0.666 ms** | -20.7% |
| agg-p95 | 186.29 ms | 178.94 ms | **149.73 ms** | -16.3% |
| stats empty | 0.875 µs | 0.862 µs | **0.671 µs** | -22.2% |
| stats full | 21.18 µs | 17.49 µs | **10.96 µs** | -37.3% |

**index / window**

| 场景 | T-34 §24 | T-36 §25 | **T-37 中位** |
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

单轮窗口比值用于说明宿主噪声：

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
- `bench/baseline.json` 未刷新，§14 的 10% 门禁继续有效。

## 4. 复现命令

```bash
# 真实链路抽样（五项目；tun-cake 需要 root）
cd /home/appen/repos/tracekit-t37-wt-live
WT_ROOT=/home/appen/repos ./scripts/wt-live-smoke.sh --log-dir /tmp/t37-live

# Go SDK：3 轮 × 5 样本
for r in 1 2 3; do
  go test -run '^$' -bench \
    'BenchmarkSDK(Emit|EmitError|QueryAllFixedWorkload|QueryFilteredFixedWorkload|QueryLimit100FixedWorkload|AggregateP95FixedWorkload|QueryWindowUnindexedFixedWorkload|QueryWindowIndexedFixedWorkload|ExportJSONLFixedWorkload|ExportFilteredFixedWorkload|StatsEmpty|StatsFull)$' \
    -benchmem -benchtime=1s -count=5 ./sdk/go/tracekitx
done

# Python SDK：smoke + index
PY=/home/appen/repos/platoon/.venv/bin/python
for r in 1 2 3; do
  PYTHONPATH=sdk/python "$PY" sdk/python/bench/bench_smoke.py --json
  PYTHONPATH=sdk/python "$PY" sdk/python/bench/bench_index.py --runs 5
done
```

## 5. 结论与观察

- **真实链路可抽样、可核验**：五个项目都能在真实入口或真实 mux 上产出
  带 trace id 的 NDJSON，关键事件集合 5/5 命中。
- **双 SDK 基准稳定**：Go 热路径和窗口索引与 T-34/T-36 同档；Python
  窗口扫描/导出继续显示索引收益，全量路径保持中性。
- **需要继续观察**：
  - tun-cake 的 daemon 样本依赖 root/CAP_NET_ADMIN，CI 中应显式跳过或
    使用带 TUN 权限的 runner；
  - fwdstack 的 data plane 还没有 trace 配置入口，本轮用 overlay 探针
    驱动真实 UDP mux，后续应在产品入口接上 `trace.Config`；
  - agent-runtime 的空数据目录会写恢复/只读事件，生产抽样时应使用已有
    数据目录或接受这些启动事件；
  - Python 基准在共享主机上波动明显，回归判断优先看同轮比值和分配数。
