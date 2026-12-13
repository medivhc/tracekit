# T-38 · 五项目 wt-tracekit 接入健康巡检

> 分支：`t38-par-adopt`（基于 `origin/main@c143334`）
> 日期：2026-12-14
> tracekit 基线：`main@c143334`，模块 `Version = "0.4.0"`（最新模块 tag 为
> `v0.2.0`；仓库里的 `v1.0.0` 是 platoon 发布标签，不是 tracekit 模块版本）
> 环境：Linux amd64；只读 `git ls-remote` / `git show` / `git ls-tree`
> 方式：不改五项目工作树，不推送下游分支；用
> [`scripts/verify-wt-regression.py`](../scripts/verify-wt-regression.py)
> 对每个项目的 `wt-tracekit` 分支做源码事件字面量审计
> 相关页面：[T-36 五项目 W-T 回归](t36-wt-regression.md)、
> [T-37 真实链路抽样](t37-wt-live.md)、
> [W-T 事件覆盖抽查](wt-coverage-audit.md)

## 1. 结论摘要

- **5/5 都有 `wt-tracekit` 分支，关键事件类别 5/5 达标**：platoon / tun-cake /
  agent-runtime / fwdstack / certwarden 的类别数为 **3 / 3 / 5 / 4 / 4**，
  均 ≥3 类。
- **按严格口径，5 个分支都不是“最新”**：没有项目同时满足“本地与远端一致、
  已合入项目 `main`、依赖当前 tracekit 0.4.0”三项。
  - 本地与远端一致：**3/5**；agent-runtime 本地领先 `origin/wt-tracekit`
    16 个提交，platoon 只有本地分支。
  - 已合入项目 `main`：**4/5**；agent-runtime 的分支不是 `main` 祖先。
  - 依赖当前 tracekit 0.4.0：**0/5**；四个项目仍固定 0.1.0 / 0.2.0 / 早期
    vendored 快照，agent-runtime 使用 `replace ../tracekit` 的环境路径。
- **事件目录完整度分化**：`wt-tracekit` 分支命中为 **7/7、5/7、6/6、5/7、4/7**；
  tun-cake、fwdstack、certwarden 三个分支相对 v0.4 目录有缺口，但这些缺口在
  各自当前 `main` 已补齐（`main` 审计 5/5 全目录命中）。
- **优先级**：agent-runtime 风险最高（分支未合并、远端落后、依赖不可复现）；
  其次是 certwarden / fwdstack / tun-cake（旧依赖 + 目录缺口）；platoon 已合并，
  但 vendored SDK 仍是 0.2.0。

### 1.1 总表

| 项目 | `wt-tracekit` | 远端 | 与项目 `main` | tracekit 依赖 | 类别 | 目录 | `main` 目录 |
| --- | --- | --- | --- | --- | ---: | ---: | ---: |
| platoon | `e5ca859` | 无同名远端分支 | 祖先，落后 159 | vendored `0.2.0` @`2c54526` | A/B/E（3） | 7/7 | 7/7 |
| tun-cake | `9d36a3b` | `9d36a3b` | 祖先，落后 173 | vendored `440a926`（早于 v0.1.0） | A/C/E（3） | 5/7 | 7/7 |
| agent-runtime | `cfcde1a` | `032d9ec`（本地领先 16） | **不是祖先**，落后 78 | `v0.0.0` + `replace ../tracekit` | A/B/C/D/E（5） | 6/6 | 6/6 |
| fwdstack | `de62409` | `de62409` | 祖先，落后 110 | `v0.1.0`（GitHub release） | A/B/D/E（4） | 5/7 | 7/7 |
| certwarden | `7e1e28a` | `7e1e28a` | 祖先，落后 170 | `v0.1.0`（GitHub release） | A/B/D/E（4） | 4/7 | 7/7 |

> “落后 N”是 `git rev-list --count wt-tracekit..origin/main`；只表示分支快照之后
> 项目主线前进了多少，不表示有 N 个 tracekit 相关修复。

## 2. 判定口径

### 2.1 `wt-tracekit` 是否最新

本巡检把“最新”拆成三项独立事实，不做单一布尔值：

1. **分支同步**：本地 `wt-tracekit` 与 `origin/wt-tracekit` 指向同一提交；
2. **主线吸收**：`wt-tracekit` 是当前 `origin/main` 的祖先；
3. **依赖新鲜度**：分支内的 tracekit 依赖对应 tracekit `main` 的 0.4.0
   （固定版本、vendored 快照或可复现的 replace）。

三项全满足才记为“最新”。这样拆分可以区分“分支已合并但依赖旧”和“依赖新但
分支没推送”两种不同问题。

### 2.2 关键事件 ≥3 类

沿用 A–E 业务语义分类：

| 类别 | 判定 |
| --- | --- |
| A 生命周期/进程 | 启动、关闭、worker/listener 生命周期 |
| B 状态迁移/任务 | 会话、任务、连接、路由等状态变化 |
| C 队列/背压/限流 | enqueue/dequeue/drop、限流、listener full |
| D 外部调用/I/O | 模型、工具、ACME、HTTP、UDP/TCP/ICMP 等 |
| E 错误/拒绝 | error/panic/reject、失败降级路径 |

统计只读非测试 Go/Python 源码里的引号事件字面量；测试文件、配置键和审计
Action 不计入。每个项目至少覆盖 3 类 A–E。事件目录命中作为辅助指标，以
`testdata/event-catalog.json` 的 v0.4 事件名为基线。

## 3. 逐项目结果

### 3.1 platoon — 类别达标，分支为本地快照

**分支与依赖**

- 本地 `wt-tracekit@e5ca859`（2026-12-12），已是 `main@46817c9` 的祖先，
  落后 159 个提交；远端没有 `wt-tracekit`，只有一个本地
  `wt-tracekit-fix@afb01f1`（领先 1、落后 17，未推送）。
- Python 侧按目录 vendored：
  `src/platoon/_vendor/tracekit_embed/VENDORED.md` 记录上游 `0.2.0`
  （提交 `2c54526`），生产入口优先 import 已安装的 `tracekit_embed`，未安装
  时才回退到这份 vendored 副本。

**事件覆盖**

- 类别 **A/B/E（3 类）**：`lifecycle.start/stop`、`pipeline.stage.start/end`、
  `task.dispatch/deliver`、`acceptance.result`。
- v0.4 目录 **7/7** 命中；没有队列/背压（C）与外部 I/O（D）事件。
- 事件名与当前目录一致；`api.launch/replay` 的 tracing 测试可复跑。

**结论**：≥3 类达标；分支已合并，但依赖仍是 0.2.0，且没有远端分支，
不满足“最新”三项。建议下次发布时把 vendored SDK 升到 0.4.0，并决定是否
保留本地 `wt-tracekit-fix`。

### 3.2 tun-cake — 类别达标，vendored 快照早于 v0.1.0

**分支与依赖**

- `wt-tracekit@9d36a3b` 与 `origin/wt-tracekit` 一致，是 `main@5cf0e9b`
  的祖先（落后 173）。
- `go.mod` 用 `replace medivhc/tracekit => ./third_party/tracekit`；
  `README.tun-cake.md` 记录该副本来自上游 `440a926`，早于 v0.1.0 标签
  （`dfbdad0`），也远早于当前 0.4.0。

**事件覆盖**

- 类别 **A/C/E（3 类）**：session、queue/drop 与错误路径；没有 D 类外部 I/O。
- v0.4 目录 **5/7**，缺 `flow.new`、`runtime.export`；两项都已在当前
  `main` 补齐。
- 分支的 tracing 测试可复跑，但覆盖的是旧快照。

**结论**：≥3 类达标；分支已合并且远端一致，但 vendored 依赖过旧、目录不齐，
不满足“最新”。建议在主线已补齐目录的前提下，升级 vendored 副本或改用
正式模块依赖。

### 3.3 agent-runtime — 类别最全，但分支未合并且依赖不可复现

**分支与依赖**

- 本地 `wt-tracekit@cfcde1a`（2026-12-12 09:37）比
  `origin/wt-tracekit@032d9ec` 领先 **16 个提交**，没有推送；它不是
  `main@12527af` 的祖先（本地独有 1 个提交，落后主线 78）。
- `go.mod` 是 `require medivhc/tracekit v0.0.0` +
  `replace medivhc/tracekit => ../tracekit`，干净 clone 无法构建；依赖内容
  取决于构建机上的 tracekit 工作树。

**事件覆盖**

- 类别 **A/B/C/D/E（5 类，全部）**，是五个分支里最完整的。
- v0.4 目录 **6/6** 命中；`api.request` 在该分支仍以审计 Action 存在，
  tracing 事件版本已在 `main` 落地。

**结论**：≥3 类达标且类别最全；但“分支同步 / 主线吸收 / 依赖可复现”三项
全部不满足，是本次巡检风险最高的项目。建议先推送本地 16 个提交，再把
`replace ../tracekit` 换成固定版本或 vendored 快照，最后合入主线。

### 3.4 fwdstack — 分支已合并，包级达标但生产入口未接线

**分支与依赖**

- `wt-tracekit@de62409` 与远端一致，是 `main@4286dbe` 的祖先（落后 110）。
- `go.mod` 固定 `medivhc/tracekit v0.1.0`，通过
  `replace medivhc/tracekit => github.com/medivhc/tracekit v0.1.0` 映射到
  GitHub release。

**事件覆盖**

- 类别 **A/B/D/E（4 类）**：route、UDP/ICMP I/O、错误与降级；没有 C 类队列。
- v0.4 目录 **5/7**，缺 `trace.degraded`、`tcp.conn.recover`；两项都已在
  当前 `main` 补齐。
- `cmd/fwdstack/main.go` 的 `run()` 仍返回 `errs.ErrNotImplemented`，
  分支内没有生产进程级 `trace.New`，事件只在包级测试中落盘。

**结论**：≥3 类达标；分支已合并且远端一致，但依赖仍是 0.1.0、目录不齐、
生产入口未接线，不满足“最新”。建议升级到 0.4.0 后复用 `main` 已有的
补齐事件，并把 tracer 初始化接到真实 CLI。

### 3.5 certwarden — 分支已合并，目录缺口最多

**分支与依赖**

- `wt-tracekit@7e1e28a` 与远端一致，是 `main@ba4fb06` 的祖先（落后 170）。
- `go.mod` 固定 `medivhc/tracekit v0.1.0`，同样映射到 GitHub release。

**事件覆盖**

- 类别 **A/B/D/E（4 类）**：HTTP/ACME、证书仓库、备份与错误路径；没有 C 类。
- v0.4 目录 **4/7**，缺 `alert.certificate.expiring`、`renewal.failed`、
  `drill.result`；当前 `main` 已补齐，且 `renewal.failed` 实际事件名是
  `alert.renewal.failed`，命名仍需在目录里定稿。
- `cmd/warden-server`、`cmd/warden-agent` 与 `internal/agent` 在该分支仍有
  `errs.ErrNotImplemented` 路径，真实 CLI 只覆盖 `process.*`。

**结论**：≥3 类达标；分支已合并且远端一致，但依赖旧、目录缺口最多、部分
生产入口仍是 stub，不满足“最新”。建议优先把依赖升到 0.4.0，并在事件目录
中确定 `renewal.failed` 的最终名称。

## 4. 机器核对

### 4.1 分支与依赖

```bash
for r in fwdstack tun-cake agent-runtime platoon certwarden; do
  cd "/home/appen/repos/$r"
  git fetch origin -q
  echo "== $r"
  git rev-parse --short wt-tracekit origin/wt-tracekit origin/main 2>/dev/null
  git merge-base --is-ancestor wt-tracekit origin/main && echo merged || echo not-merged
  git show wt-tracekit:go.mod | grep -i tracekit
done
```

### 4.2 关键事件类别与目录

```bash
cd /home/appen/repos/tracekit
python3 scripts/verify-wt-regression.py --ref wt-tracekit
python3 scripts/verify-wt-regression.py --ref origin/main
```

`wt-tracekit` 关键输出（略去矩阵 `main_head` 漂移警告）：

```text
PASS platoon: categories=A,B,E (3) head=e5ca859 catalog=7/7
FAIL tun-cake: categories=A,C,E (3) head=9d36a3b catalog=5/7
  - catalog events missing: ['flow.new', 'runtime.export']
PASS agent-runtime: categories=A,B,C,D,E (5) head=cfcde1a catalog=6/6
FAIL fwdstack: categories=A,B,D,E (4) head=de62409 catalog=5/7
  - catalog events missing: ['tcp.conn.recover', 'trace.degraded']
FAIL certwarden: categories=A,B,D,E (4) head=7e1e28a catalog=4/7
  - catalog events missing: ['alert.certificate.expiring', 'renewal.failed', 'drill.result']
verify-wt-regression: checked=5 skipped=0 failed=3 ref=wt-tracekit min_categories=3
```

`origin/main` 关键输出（略去矩阵 `main_head` 漂移与 agent-runtime 快照事件警告）：

```text
PASS platoon: categories=A,B,E (3) head=46817c9 catalog=7/7
PASS tun-cake: categories=A,C,E (3) head=5cf0e9b catalog=7/7
PASS agent-runtime: categories=A,B,C,D,E (5) head=12527af catalog=6/6
PASS fwdstack: categories=A,B,D,E (4) head=4286dbe catalog=7/7
PASS certwarden: categories=A,B,D,E (4) head=ba4fb06 catalog=7/7
verify-wt-regression: checked=5 skipped=0 failed=0 ref=origin/main min_categories=3
```

> `--ref wt-tracekit` 的 FAIL 只表示“分支快照相对 v0.4 目录不完整”，
> 不代表 ≥3 类失败；类别检查 5/5 通过。

## 5. 建议与后续

| 优先级 | 项目 | 动作 |
| --- | --- | --- |
| P0 | agent-runtime | 推送本地 16 个提交；把 `replace ../tracekit` 改为可复现依赖；合并到主线 |
| P1 | certwarden | 依赖升到 0.4.0；补齐/定名 `renewal.failed` 等 3 个目录事件；接真实 CLI |
| P1 | fwdstack | 依赖升到 0.4.0；合入 `trace.degraded`、`tcp.conn.recover`；初始化生产 tracer |
| P2 | tun-cake | 升级 `third_party/tracekit`（或改用模块）；合入 `flow.new`、`runtime.export` |
| P2 | platoon | 升级 vendored Python SDK 到 0.4.0；决定是否推送/删除本地 `wt-tracekit-fix` |

本轮只读五项目，不修改下游代码，也不推送下游分支；本报告只落在 tracekit
仓的 `t38-par-adopt` 分支。

## 6. 边界

- 巡检对象是 `wt-tracekit` 分支快照，不是各项目生产线的完整回归；依赖
  `main` 的全量测试、acceptance 与真实链路结果见
  [T-36](t36-wt-regression.md) 和 [T-37](t37-wt-live.md)。
- 类别计数以源码事件字面量为准，不替代运行期 NDJSON 抽样。
- branch 快照均停在 2026-12-12；之后主线的修复没有回灌到这些分支，因此
  “分支目录缺口”与“项目当前能力”是两件事。
