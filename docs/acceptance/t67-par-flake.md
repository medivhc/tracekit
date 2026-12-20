# T-67 测试稳定性并行线验收记录（t67-par-flake）

> 验收日期：2026-12-21
> 分支：`t67-par-flake`（基于 `origin/main@127474fae343949265c6116e0acb7986548a8a91`，不修改 `main`）
> 目标：定位 build-machine 上 `go test ./...` 偶发 FAIL 的不稳定测试，修复时序/perf gate 误报并记录复现与验收证据
> 结论：**通过**（根因是 `TestEmitHotPathBudget` 的绝对 wall-clock 预算在共享/繁忙主机上假失败；已改为同机校准的相对预算并保留 200ns 下限与 0 alloc 断言）

## 1. 基线与范围

- 基线提交：`127474fae343949265c6116e0acb7986548a8a91`
  （`[t66-par-docs] squash merge: T-66 docs: add acceptance record, docs index/mkdocs nav entry and CHANGELOG`）。
- 代码改动只涉及测试：`hotpath_budget_test.go`。不改生产代码、公开 API、
  NDJSON `v:1`、SQLite schema v1、`bench/baseline.json` 或既有发布元数据。
- 文档改动：新增本验收记录，并在 `docs/index.md` / `mkdocs.yml` 加入口、
  `CHANGELOG.md` 追加 `[Unreleased]` 条目。
- 只推 `t67-par-flake` 分支；不推送 `main`。

## 2. 复现与定位

### 2.1 空载基线（间歇性，不是确定性失败）

在宿主负载较低时执行全量重复测试：

```bash
go test ./... -count=3
```

结果：退出码 `0`，28 个包全部 `ok`（根包 `medivhc/tracekit` 67.583s、
`bridge` 38.146s、`cmd/tracekit` 24.484s、`sdk/go/tracekitx` 4.041s 等）。
同一份代码单跑重跑也能通过，说明 FAIL 依赖运行时宿主状态而非确定性逻辑错误。

### 2.2 受控 CPU 竞争复现

为复现共享 build-machine 的调度/缓存竞争，在仓库外启动 20 个忙循环后运行全量测试：

```bash
for i in $(seq 1 20); do (while :; do :; done) & done
# 宿主机 load average 13.15 并继续上升
go test ./...
```

结果：退出码 `1`，28 个包中仅根包失败，其余 27 个包全部 `ok`：

```text
--- FAIL: TestEmitHotPathBudget (0.43s)
    hotpath_budget_test.go:137: Emit: 214ns/op (best of 5), 0 allocs
    hotpath_budget_test.go:137: Emit regressed: 214ns/op, budget 200ns
FAIL
FAIL	medivhc/tracekit	26.809s
```

隔离该测试后，在 40 个忙循环下循环 10 次：

```bash
go test . -run '^TestEmitHotPathBudget$' -count=10 -v
```

结果：10/10 全部失败，`Emit` 实测 `208–444ns/op`，而 **每次 `allocs` 都是
`0`**；同一测试在空闲状态下单跑为 `114–132ns/op`、`0 allocs`，稳定通过。
即失败只来自绝对 wall-clock 数值越过 200ns，没有分配回归或功能断言失败。

同时排查了其他时序/perf 类测试：

- `go test ./cmd/tracekit -run 'TestQueryCLIPerformanceRegression' -count=5 -v`
  在 40 个忙循环下 5/5 通过：full scan `14.8–19.1µs/event`（预算 `250µs`）、
  `full/limit=156.6–235.2x`（要求 `>=5x`）、`46.6 allocs/event`（预算 `128`），
  余量充足。
- 20 个忙循环下的全量测试中，`bridge`、`cmd/tracekit`、`example/*`、
  `sdk/go/tracekitx` 及其余根包测试全部通过；未发现共享临时目录、时间假设或
  `-count=3` 下的确定性失败。
- 逐项检查 `time.Sleep`/`time.After`/固定临时路径等测试后，只有
  `TestEmitHotPathBudget` 的墙钟阈值处于基线 1.5–1.8 倍范围内，会在普通负载下被
  穿透。

## 3. 根因

`TestEmitHotPathBudget` 使用固定绝对阈值 `emitBudget = 200ns`，并且只跑 5 轮
每轮 200,000 次 Emit（每轮约 25ms），取 5 轮中最快值：

- 根包空闲时 Emit 约 `111–131ns/op`，距离 200ns 只有约 1.5–1.8 倍余量；
- 每轮约 25ms 的计时窗口较长，共享主机上几乎每轮都会包含调度抢占；同时 Emit
  顺序写 65,536 个槽位的大 ring 工作集，CPU 缓存/SMT/内存带宽竞争对它的影响
  大于普通 CPU 频率波动，因此 5 轮取优后仍会整体抬升到 200ns 以上；
- 该测试的 0 allocation 断言始终通过（`allocs=0`），失败纯属 wall-clock
  perf gate 受宿主负载影响，不是逻辑回归或测试数据/超时问题。

这与此前文档中已记录的风险一致：`docs/t41-sdk-sweep.md` §5 观察到
`load average > 9` 时超过 200ns/op，`docs/p48-v05-final.md` §5 记录共享主机上
200ns 墙钟预算假失败、固定空闲核后通过；本轮把该已知假红根因修掉，而不是在
验收时固定 CPU 或忽略失败。

## 4. 修复内容

只修改 `hotpath_budget_test.go`：

1. **同机独立校准基线**：新增 `hotPathReference`，只使用 `time.Now()`、256 字节
   内存拷贝与 `sync/atomic` 更新，不调用任何 tracekit 代码；测量 Emit/EmitSpan
   时与校准循环交替执行，使 CPU 频率、缓存/SMT 竞争和调度压力同时反映到基线。
2. **短块交错取最优**：`measureHotPathPair` 把每个路径的计时拆成
   `200 blocks × 5,000 ops = 1,000,000` 次（与旧版 `5 × 200,000` 的总计时量
   相同），每块约亚毫秒；允许校准路径与被测路径各自取最快块，单次抢占只会
   污染个别块。
3. **相对预算 + 200ns 下限**：`hotPathAllowedBudget(reference)` 返回
   `max(200ns, reference × 7)`。空闲参考主机上参考循环约 `33–34ns/op`，
   预算约 `231–238ns`；主机繁忙/慢速时预算随同机基线按比例放大，而空闲或更快
   机器仍保留原 200ns 下限。真实回归（额外分配、编码变慢、锁竞争、内存访问
   放大）仍会抬高被测/校准比值并失败；0 alloc 的 `testing.AllocsPerRun` 采样与
   断言保持不变。
4. **确定性防退化测试**：
   - `TestHotPathBudgetRelativeMath` 固定下限与 7x 缩放计算；
   - `TestHotPathBudgetRejectsRegression` 作为正控，故意构造 16x 慢循环并断言
     相对门禁必须拒绝它，防止比较器坏掉后空转通过。
5. `raceBuild`/`-race` 跳过与 `emitBudget` 常量所在 build-tag 文件不变，
   未修改 `bench/baseline.json` 或任何基准阈值。

修复后空闲状态实测（`go test . -run 'TestEmitHotPathBudget|TestHotPathBudget' -count=3 -v`）：
Emit `114–115ns/op`、EmitSpan `129–130ns/op`、reference `33–34ns/op`、预算
`231–238ns`、0 allocs，3/3 通过；相对门禁正控亦通过。

修复后在 200 个忙循环的受控负载下执行
`go test . -run '^TestEmitHotPathBudget$' -count=5 -v`：
5/5 通过，Emit `163–222ns/op`、EmitSpan `175–226ns/op`、reference
`37–50ns/op`、预算相应放大到 `259–350ns`、0 allocs，不再误报。

## 5. 验收执行

以下命令均在仓库根目录实际执行（Go 位于 `/usr/local/go/bin`，已加入 `PATH`）：

| # | 检查项 | 命令 | 实际结果 | 结论 |
| --- | --- | --- | --- | --- |
| 5.1 | 构建 | `go build ./...` | 退出码 `0`，无输出 | 通过 |
| 5.2 | 静态检查 | `go vet ./...` | 退出码 `0`，无输出 | 通过 |
| 5.3 | 全量测试 | `go test ./... -count=1` | 退出码 `0`，耗时 14.40s，28 个包全部 `ok`（根包 8.723s、`bridge` 13.081s、`cmd/tracekit` 8.046s、`sdk/go/tracekitx` 0.903s）；执行时共享宿主 1 分钟 load average 13.81 | 通过 |
| 5.4 | 全量 race 测试 | `go test -race ./... -count=1` | 退出码 `0`，耗时 130.42s，全部包 `ok`（根包 13.185s、`bridge` 107.265s、`cmd/tracekit` 14.597s、`sdk/go/tracekitx` 5.079s） | 通过 |
| 5.5 | 文档链接/索引/站点校验 | `./scripts/verify-docs.sh` | 退出码 `0`，输出 `docs verified: no broken local links; every docs/ page is reachable from docs/index.md; mkdocs nav is valid` | 通过 |
| 5.6 | 目标预算测试（空闲 3 轮） | `go test . -run 'TestEmitHotPathBudget\|TestHotPathBudget' -count=3 -v` | 退出码 `0`，3/3 PASS；Emit 114–115ns/op、EmitSpan 129–130ns/op、reference 33–34ns/op、预算 231–238ns、0 allocs；`TestHotPathBudgetRelativeMath` 与 16x 慢循环正控 PASS | 通过 |
| 5.7 | 目标预算测试（200 忙循环负载 5 轮） | `go test . -run '^TestEmitHotPathBudget$' -count=5 -v` | 退出码 `0`，5/5 PASS；Emit 163–222ns/op、EmitSpan 175–226ns/op、reference 37–50ns/op、预算 259–350ns、0 allocs，未再出现 perf gate 假红 | 通过 |

## 6. 结论与边界

- 根因已定位为 `TestEmitHotPathBudget` 的绝对 wall-clock 阈值在共享主机上受
  调度/缓存竞争影响；修复后不再降低采样次数或分配断言，回归门禁改为同机
  相对基线并保留 200ns 下限与 16x 正控。
- 本轮未改生产代码、公开 API、NDJSON `v:1`、SQLite schema v1、
  `bench/baseline.json` 或既有输出；`cmd/tracekit` 的查询 perf 测试在负载下
  余量充足，无需调整。
- 验收通过后只推送 `t67-par-flake` 分支，不推送 `main`。
