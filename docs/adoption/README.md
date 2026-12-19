# 下游接入：5 个舰队项目的 10 分钟指南

> 适用版本：**tracekit v0.5.0**（2026-12-14）
> 覆盖：platoon · tun-cake · agent-runtime · fwdstack · certwarden
> 每个指南都有一份**可复制、可运行**的最小程序；`example/adoption/` 下是它的
> 源码，`example/adoption/guide_test.go` 会逐字校验文档与源码一致并真正执行命令。

这套文档面向“已经有一个服务，想在一个迭代内接上 tracekit”的场景。每份指南
控制在 10 分钟阅读 + 10 行改动以内：初始化一次、埋 3 类事件、退出时关闭、
用 `tracekit query` 验证。真实项目的完整事件集和落点放在各自的“在项目中的
落点”一节，便于照着扩。

需要一页式总览（安装、版本矩阵、验证门禁、灰度与常见问题）时，先看
[W-T 接入包使用指南 v2](../wt-adoption-kit-v2.md)。

## 选哪份

| 项目 | 语言 | 真实入口 | 默认目录 | 运行示例 |
| --- | --- | --- | --- | --- |
| [platoon](platoon.md) | Python | `platoon.tracing.configure()` | 关闭（显式开启） | `PYTHONPATH=sdk/python python3 example/adoption/platoon/main.py --dir ./out` |
| [tun-cake](tun-cake.md) | Go | `initTrace()` → `tracekit.Init` | `./out` | `go run ./example/adoption/tun-cake -dir ./out` |
| [agent-runtime](agent-runtime.md) | Go | `tracing.Init(tracing.FromEnv())` | `./out` | `go run ./example/adoption/agent-runtime -dir ./out` |
| [fwdstack](fwdstack.md) | Go | `trace.New(trace.Config{...})` | `./out/trace.ndjson` 的父目录 | `go run ./example/adoption/fwdstack -path ./out/trace.ndjson` |
| [certwarden](certwarden.md) | Go | `tracing.InitFromEnv()` | `./out` | `go run ./example/adoption/certwarden -dir ./out` |

platoon 是唯一的 Python 项目，所以它的片段是 Python；其余四份是 Go。四份 Go
指南使用公开的 [`sdk/go/tracekitx`](../../sdk/go/tracekitx)（新服务推荐的接入面），
并在“在项目中的落点”里对应到项目现有的 `internal/trace` / `internal/tracing`
薄封装——两者事件语义一致，项目可以渐进迁移。

## 10 分钟共同路径

1. **加依赖**：Go 项目在 `go.mod` 加
   `require medivhc/tracekit v0.5.0` 和
   `replace medivhc/tracekit => github.com/medivhc/tracekit v0.5.0`；
   Python 项目 `pip install "git+https://github.com/medivhc/tracekit@v0.5.0#subdirectory=sdk/python"`
   或直接 `PYTHONPATH=/path/to/tracekit/sdk/python`。
2. **初始化一次**：进程启动时创建 runtime/tracer；目录来自环境变量或启动参数，
   不要在每个请求里重建。
3. **埋 3 类事件**：模块边界（`*.start/.done`）、错误路径（`*.error` + `error`
   字段）、状态迁移或外部调用耗时（`from/to`、`dur`）。事件名用
   `<category>.<action>`，全小写、低基数；id/路径/错误文本放 kv。
4. **退出时关闭**：`Close()` / `tracer.close()` 负责 drain ring、flush、写
   `trace.stop`。`os.Exit` 前要显式关闭，不能只依赖 `defer`。
5. **验证**：`tracekit query --dir <dir> --event '<category>.*'` 至少命中一条；
   `stats --by event` 能看到事件分布；`tail --project <name>` 能在统一目录下
   跟随单个项目。

## 一条必须知道的 span 语义

`Start(context.Background(), "x")` / `tracer.span("x")` 在**没有父 span** 时会
创建一条**新 trace**，而不是挂到进程根 span。想要“一次请求一条 trace”：

- 把 `Start` 返回的 `ctx` 继续往下传；子调用用同一个 `ctx` 再 `Start`；
- 或把业务 span 建成进程根的子 span：Go 用 `rt.Child(rt.Root(), "session")`，
  Python 用 `with tracer.span("session", parent=tracer.root)`。

指南里的示例按各自项目的真实形态演示了两种写法：tun-cake 挂进程根，
agent-runtime/certwarden 由入口 `Start` 出新 trace 并向下传 `ctx`。

## 统一目录与查询

推荐生产目录为 `<trace-root>/<project>`，这样 `--project` 可以直接工作：

```text
/var/log/tracekit/
├── platoon/
├── tun-cake/
├── agent-runtime/
├── fwdstack/
└── certwarden/
```

```bash
tracekit tail  --dir /var/log/tracekit --project certwarden --level warn --json
tracekit query --dir /var/log/tracekit/tun-cake --event 'queue.*' --level warn
tracekit stats --dir /var/log/tracekit/agent-runtime --by event --top 20
tracekit query --dir /var/log/tracekit/certwarden --event 'acme.issue.done' \
  --agg p95 --agg-field dur
```

## 自验

```bash
# 文档片段 == 可运行源码；执行 4 个 Go 命令；跨语言运行 platoon 片段
go test ./example/adoption/... -count=1 -v

# 只跑某个项目的示例
go test ./example/adoption/tun-cake -count=1 -v
```

`guide_test.go` 会读取每份 `docs/adoption/*.md` 中
`<!-- e2e: example/adoption/... -->` 标记后的第一个代码块，要求它与源码逐字
一致；随后用 `go run` 执行指南里印出的命令，并用 `tracekit.Query` 断言关键
事件确实落盘。文档改了、代码没改（或反过来）都会让测试失败。

## 状态（P50 升级跟踪，T-45 于 2026-12-19 回刷）

| 项目 | `origin/main` | 依赖形态 | 备注 | 升级计划 |
| --- | --- | --- | --- | --- |
| platoon | `b8d38b6` | vendored Python SDK v0.2.0 | 默认关闭，需显式开启；T-45 事件基线 7/7 命中，仍建议升 v0.5.0 | [v0.5.0 步骤](v050-upgrade-plan.md#platoon) |
| tun-cake | `e144388` | vendored `third_party/tracekit` v0.3.0 | 合同测试通过；`VERSION`/`UPSTREAM` 仍为 0.3.0，`VERSION`/副本需同步升级 | [v0.5.0 步骤](v050-upgrade-plan.md#tun-cake) |
| agent-runtime | `14d5dfd` | `require v0.5.0` + `replace` 到 github | 已升 v0.5.0 并接上 `process.stop`；T-45 事件基线 6/6 命中，`wt-coverage` 的两条分类项已随主线重构消失 | [v0.5.0 步骤](v050-upgrade-plan.md#agent-runtime) |
| fwdstack | `a22e600` | v0.1.0 | 包级埋点齐全；`cmd/fwdstack` daemon 模式已接 `trace.New`（`trace: true`），配置校验模式仍不初始化 tracer | [v0.5.0 步骤](v050-upgrade-plan.md#fwdstack) |
| certwarden | `5048c2d` | v0.1.0 | tracing/alerts/backup/`internal/api` 均通过；上一轮的 `internal/api` 合并事故已不可复现 | [v0.5.0 步骤](v050-upgrade-plan.md#certwarden) |

T-46（2026-12-19）把覆盖矩阵刷新到表中五个 `origin/main` 提交，并让
`verify-wt-coverage.py --strict-head` 与
`verify-wt-regression.py --ref origin/main --strict-main --strict-drift`
同为 5/5 PASS；事件类别与目录缺口变化见
[`../wt-coverage-audit.md`](../wt-coverage-audit.md) §16。

T-45 回访核对了五个 `origin/main`、依赖形态、进程生命周期接线与事件基线：
agent-runtime 已升到 `v0.5.0` 并补上 `process.stop`，fwdstack 的 CLI 已补进程级
`runDataplane`，其余三个项目仍停在旧版本；完整证据与 README parity 修复见
[`../t45-adoption-parity.md`](../t45-adoption-parity.md)。

P49 的接入方视角走查重新核对了五个 `origin/main`、依赖形态与
`process.stop`/`internal/api` 等结论：五仓的事件类别与 tracing 面仍 5/5 达标，
但 P49/P50 当时**没有一个项目升到当前版本**。P50 在此基础上给出逐项目的升级步骤、风险与
验证命令：[`v050-upgrade-plan.md`](v050-upgrade-plan.md)；五条路径都已在各仓
临时 worktree 上 dry-run（不提交下游）。完整证据、依赖矩阵与“本轮关闭 /
仍在下游 / 本轮新发现”的问题回收见
[`deepen-11-sweep.md`](deepen-11-sweep.md)；历史 v0.4 快照保留在
[`wt-acceptance-v04.md`](wt-acceptance-v04.md)。可重复执行
`WT_ROOT=/home/appen/repos ./scripts/wt-acceptance.sh --latest`，但下游工作区
若有未提交改动，应改用报告里的 `git archive origin/main` 只读复现。

P49 之前的最近一次事件类别与生产接线回访见
[`sweep-2026-12.md`](sweep-2026-12.md)；矩阵刷新见
[`../wt-coverage-audit.md`](../wt-coverage-audit.md) §15（§14 为 P48 轮，
§13 为 tk-next-release 轮，§12 为深化-11）；总体差异见
[`../integration-guide-v2.md`](../integration-guide-v2.md)。
