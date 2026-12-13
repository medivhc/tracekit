# T-34 · 五项目 W-T 接入稳定性复跑

> 巡检时间：2026-12-13（T-34 轮次）
> tracekit 基线：`origin/main@937046e`（T-33 合入后），本轮分支
> `t34-consistency`
> 下游 checkout：五项目当前 `main` HEAD（见 §1.1），不是 `wt-tracekit`
> 分支快照
> 环境：Linux amd64；Go 1.23.1（certwarden 通过 `GOTOOLCHAIN=auto` 使用
> go1.26.12）；platoon `.venv` Python 3.13.5；tracekit Python 基准 3.8.10
> 方式：`scripts/wt-stability.sh` 多轮拉起 `scripts/wt-acceptance.sh`，
> 并用 `WT_REPEAT=3` 在每个进程内重复测试；全程只读五项目，不修改其代码

本页回答一个问题：**已经合入 main 的五个 W-T 接入，在重复运行时是否稳定，
是否出现 flake？** 事件命名与词表一致性见
[T-34 使用一致性抽查](wt-consistency-p34.md)，类别覆盖与目录缺口见
[T-31 覆盖抽查](wt-coverage-audit.md)，SDK 基准数字见
[性能基准 §24](benchmarks.md)。

## 1. 结论摘要

- **干净复跑 100/100 项目级通过**：10 轮 × 2 模式（`latest` / `pinned`）×
  5 项目 = 100 个项目级运行；每个运行内部再 `WT_REPEAT=3`，即 300 次测试
  重复。0 fail、0 skip。
- **首轮观察到 1 次 certwarden flake**：5 轮 × 2 模式的首轮里，第 5 次
  `latest` 的 certwarden 失败（10.14 s），通过率 98.0%（49/50）。随后
  100/100 干净复跑、100 个项目级补充 acceptance、10 次 certwarden 直跑和
  1 次 `-race` 全部通过，未复现。
- **覆盖矩阵仍绿**：`verify-wt-coverage.py --strict-head` 检查 5 个项目、
  0 失败；`go test -run TestWTCoverageMatrix` 通过。
- **五项目当前 HEAD 都是 main**：platoon `e6a2573`、tun-cake `8c3e1c1`、
  agent-runtime `50442a4`、fwdstack `b936420`、certwarden `20f65ef`。
- **结论**：接入稳定性可接受；建议 CI 固定 3 轮 × `WT_REPEAT=3`，失败时
  保留日志，并把 certwarden 的偶发失败作为观察项。

### 1.1 巡检对象

| 项目 | 当前分支 | HEAD | `wt-tracekit` 快照 | 测试入口 |
| --- | --- | --- | --- | --- |
| platoon | `main` | `e6a2573` | `e5ca859` | `pytest tests/e2e/test_tracing.py` |
| tun-cake | `main` | `8c3e1c1` | `9d36a3b` | `go test ./tests/contract` |
| agent-runtime | `p36-docs-audit`（= main） | `50442a4` | `cfcde1a` | `go test ./internal/api` |
| fwdstack | `main` | `b936420` | `de62409` | `go test ./internal/{icmp,udp,route}` |
| certwarden | `p45-security-hardening`（= main） | `20f65ef` | `7e1e28a` | `go test ./internal/... ./cmd/warden-server` |

> `wt-tracekit` 快照普遍落后 main，agent-runtime 的本地分支也不是 main
> 祖先；本轮稳定性巡检跑的是**当前 checkout（均为 main HEAD）**，因为
> “W-T 接入已合入”指的是 main。`wt-tracekit` 快照的命名/覆盖由 T-31、
> T-33、T-34 一致性文档单独审计。

## 2. 口径与命令

### 2.1 两种依赖模式

`scripts/wt-acceptance.sh` 支持两种模式：

- `--latest`：用临时 `go.work` 把 Go 项目指向本 checkout，platoon 的
  `PYTHONPATH` 指向本 checkout 的 `sdk/python`；验证“当前 SDK + 下游代码”
  的兼容性，不修改下游 `go.mod`。
- `--pinned`：各项目使用自己的 `go.mod` / vendored SDK；验证下游已提交的
  依赖组合仍然可测。

两种模式都在临时目录或项目自身目录内运行，不写下游仓库；缺少项目目录时
报告 `SKIP`。

### 2.2 重复与 flake 口径

- `WT_REPEAT=N` 让 Go 测试使用 `-count=N`，platoon 连续跑 N 次 pytest；
  默认 1，稳定性巡检使用 3。
- `scripts/wt-stability.sh` 每个 iteration 启动一个**全新的 acceptance
  进程**，解析 `PASS` / `FAIL` / `SKIP` 行，并记录耗时。
- **flake** 指同一项目在多轮运行中既有 PASS 又有 FAIL，或出现任何 FAIL；
  `SKIP` 单独统计，不算失败。
- 默认同时运行一次 `verify-wt-coverage.py --strict-head` 和
  `TestWTCoverageMatrix`，把覆盖矩阵纳入同一份巡检结果。
- `--log-dir DIR` 会把失败的 acceptance 日志复制到 `DIR`；即使使用
  `--json`，失败日志的最后 80 行也会打印到 stderr。

### 2.3 复现命令

```bash
export PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=auto

# 干净复跑：10 轮 × 2 模式 × 每进程重复 3 次
WT_ROOT=/home/appen/repos ./scripts/wt-stability.sh \
  --iterations 10 --count 3 --mode both \
  --log-dir /tmp/t34-stability --json

# 只跑 latest（CI 更快）
WT_ROOT=/home/appen/repos ./scripts/wt-stability.sh \
  --iterations 3 --count 3 --mode latest --json

# 单独跑某个项目（排查 flake）
WT_ROOT=/home/appen/repos WT_REPEAT=10 \
  ./scripts/wt-acceptance.sh --latest
```

## 3. 结果

### 3.1 干净复跑

| 项目 | 运行 | PASS | FAIL | SKIP | 通过率 |
| --- | ---: | ---: | ---: | ---: | ---: |
| platoon | 20 | 20 | 0 | 0 | 100.0% |
| tun-cake | 20 | 20 | 0 | 0 | 100.0% |
| agent-runtime | 20 | 20 | 0 | 0 | 100.0% |
| fwdstack | 20 | 20 | 0 | 0 | 100.0% |
| certwarden | 20 | 20 | 0 | 0 | 100.0% |
| **合计** | **100** | **100** | **0** | **0** | **100.0%** |

20 个 acceptance 进程的耗时中位 **3.95 s**，范围 **3.78–11.89 s**。
`latest` 与 `pinned` 都有 8–12 s 的慢轮次，但都通过；慢轮次主要出现在
Go 重新编译或共享主机负载升高时，不是测试失败。

### 3.2 首轮单次失败

第一次巡检使用 5 轮 × 2 模式（50 个项目级运行），结果：

| 轮次 | 模式 | 失败项目 | 耗时 | 结果 |
| --- | --- | --- | ---: | --- |
| 5 | `latest` | certwarden | 10.14 s | FAIL（其余 4 项目 PASS） |

首轮通过率 **49/50 = 98.0%**。当时的脚本版本没有保留 acceptance 日志，
因此没有拿到具体失败断言；本轮已给 `wt-stability.sh` 增加 `--log-dir`
并在失败时打印日志尾部，下一次可直接定位。

为确认是否可复现，随后做了四组补充：

| 补充检查 | 规模 | 结果 |
| --- | --- | --- |
| 干净稳定性复跑 | 10 轮 × 2 模式 × 5 项目 = 100 个项目级运行 | 100 PASS |
| 补充 acceptance 循环 | 20 个进程 × 5 项目 = 100 个项目级运行 | 100 PASS |
| certwarden 直跑 | 10 次 × `-count=3` | 10 PASS |
| certwarden `-race` | `-race -count=3`，8 个包 | 全部 ok，无 data race |

合计 **211 个项目级运行 / 约 633 次测试重复**（首轮失败之后）全部通过。
失败没有复现，也没有在 `-race` 下发现数据竞争。最可能的解释是共享主机
负载（巡检期间 load average 在 3.4–14.2 之间波动）叠加 certwarden
`FlushInterval: 5 ms` 的时序敏感测试；这仍是**未确认的观察项**，不应当
被当作已修复。

> 如果后续再次出现，优先用 `--log-dir` 抓取失败日志，并对 certwarden
> 单独跑 `WT_REPEAT=10`；必要时检查测试在 `Flush()` 后是否仍有并发
> producer（tracekit 的 `Flush` 文档假设调用时 producer 已安静）。

### 3.3 覆盖矩阵

同一轮巡检执行：

```text
PASS platoon: categories=A,B,E (3) head=e5ca859 catalog=7/7
PASS tun-cake: categories=A,C,E (3) head=9d36a3b catalog=5/7
PASS agent-runtime: categories=A,B,C,D,E (5) head=cfcde1a catalog=5/6
PASS fwdstack: categories=A,B,D,E (4) head=de62409 catalog=5/7
PASS certwarden: categories=A,B,D,E (4) head=7e1e28a catalog=4/7
verify-wt-coverage: checked=5 skipped=0 failed=0
```

`TestWTCoverageMatrix` 同时通过，说明五个 `wt-tracekit` 快照仍满足 ≥3 类，
且 `testdata/wt-coverage.json` 记录的目录缺口与实算一致。类别数分布为
3/3/5/4/4，与 [T-34 使用一致性抽查](wt-consistency-p34.md) 的结论一致。

### 3.4 与命名一致性抽查的关系

- [T-34 使用一致性抽查](wt-consistency-p34.md) 关注**事件名语法/词表**：
  115 个事件名全部匹配 `<category>.<action>`，但生命周期前缀、完成后缀、
  错误后缀和 HTTP 边界仍有语义漂移。
- 本页关注**运行时稳定性**：同一批接入在重复 acceptance 中是否稳定，
  以及覆盖矩阵是否仍然成立。
- 两页都只读五项目；本轮没有修改、提交或推送任何下游代码。

## 4. 结论与建议

- **稳定性可接受**：干净复跑 100/100，补充运行也没有再失败；覆盖矩阵
  5/5。没有发现需要阻断合入的稳定性问题。
- **保留 1 次未复现 flake 的记录**：certwarden 在首轮 `latest` 失败一次，
  之后 211 个项目级运行通过。建议把它作为观察项，而不是直接关闭。
- **CI 建议**：至少 `--iterations 3 --count 3 --mode latest`；如果时间允许，
  再加 `--mode pinned`。失败时用 `--log-dir` 保留日志，避免再次丢失证据。
- **下游建议**：certwarden 的时序敏感测试可以在 `Flush()` 后显式
  `Close()` 或增加一次重试；这属于下游测试健壮性，不需要改 tracekit
  运行时。
- **下次快照**：下游 main 已推进到 §1.1 的 HEAD；更新
  `testdata/wt-coverage.json` 的 `main_head` 时应同步复核
  `reachable_from_main` 和目录缺口。
