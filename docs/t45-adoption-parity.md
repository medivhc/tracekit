# T-45 五项目 v0.5.0 采纳回访与 README 契约修复

> 基线：`origin/main@9ff8faa`（T-44 合入后）
> 下游：2026-12-19 各仓 `origin/main`（platoon `b396c6a`、tun-cake `f0d824f`、
> agent-runtime `10b55ef`、fwdstack `5b95b7a`、certwarden `23596e0`）
> 范围：五个采纳项目的依赖/接线/事件基线回访，`docs/adoption/` 与集成指南
> 状态回刷，以及 T-44 引入的 Go/Python README parity 示例失效修复。

## 1. 结论

- **1/5 已升到 v0.5.0**：agent-runtime 的 `go.mod` 已改为
  `require medivhc/tracekit v0.5.0` + `replace` 到
  `github.com/medivhc/tracekit v0.5.0`，并在 `cmd/agent-runtime/main.go`
  补上了 `process.stop`。
- **fwdstack 的 CLI 已补进程级接线**：`cmd/fwdstack/daemon.go` 的
  `runDataplane` 在配置 `trace: true` 时调用 `trace.New`，emit
  `dataplane.start/stop`、`iface.open/close` 并复用 `route.add/route.invalid`；
  `-check-config`/`-print-config` 仍只做配置校验，转发管线尚未组装。
- **仍未升级**：platoon 仍 vendored Python SDK `0.2.0`，tun-cake 仍 vendored
  `third_party/tracekit` `0.3.0`，fwdstack 仍 `v0.1.0`，certwarden 仍
  `v0.1.0`。P50 的升级步骤仍适用。
- **事件基线 5/5 仍覆盖，但 agent-runtime 有两条分类项漂移**：
  `testdata/wt-coverage.json` 记录的 `session.end`（B 类）与
  `provider.first_delta`（D 类）在当前 `origin/main` 的生产代码中已不存在
  （它们在 `wt-tracekit` 记录提交 `cfcde1a` 上存在）；当前主线改用
  `session.complete`、`provider.chat_stream` 等事件。`event-catalog.json`
  的 6 条基线事件在五个项目仍全部命中。
- **T-44 合入后主干上的 README parity 测试是红的**：
  `TestSDKParityREADMEExamples` 因 Go README 示例改用 `log.Println`
  （`fmt` 变成未使用导入；`log` 还写 stderr 且带时间戳）以及 Python 示例
  改成无格式 `print` 而失败。本工作包恢复了 `fmt.Printf` 与 Python `%g`
  格式化，测试重新通过。

## 2. 依赖矩阵（下游 `origin/main`）

| 项目 | `origin/main` | 依赖声明 | 是否 v0.5.0 | 证据 |
| --- | --- | --- | --- | --- |
| platoon | `b396c6a` | vendored `src/platoon/_vendor/tracekit_embed/` `0.2.0` | 否 | `VENDORED.md` 记上游 `2c54526`（2026-12-12），`_tracer.py` `VERSION = "0.2.0"` |
| tun-cake | `f0d824f` | vendored `third_party/tracekit` `0.3.0`，`replace medivhc/tracekit => ./third_party/tracekit` | 否 | `VERSION`=`0.3.0`、`UPSTREAM`=`ca49cef365fd00e6e59aa58ce7788da6e36ee627` |
| agent-runtime | `10b55ef` | `require medivhc/tracekit v0.5.0` + `replace => github.com/medivhc/tracekit v0.5.0` | 是 | `go.mod` 第 8/27 行 |
| fwdstack | `5b95b7a` | `require medivhc/tracekit v0.1.0` + `replace => github.com/medivhc/tracekit v0.1.0` | 否 | `go.mod` 第 5/12 行 |
| certwarden | `23596e0` | `require medivhc/tracekit v0.1.0` + `replace => github.com/medivhc/tracekit v0.1.0` | 否 | `go.mod` 第 13/35 行 |

## 3. 接线与生命周期回访

| 项目 | 进程级接线 | 本轮相对 P50 的变化 |
| --- | --- | --- |
| platoon | 默认关闭，`PLATOON_TRACE=on`/`PLATOON_TRACE_DIR` 显式开启；未安装 `tracekit_embed` 时回退 vendored 副本 | 无；vendored 仍是 `0.2.0` |
| tun-cake | `cmd/tun-cake` 已是进程级接线 | 无；vendored 仍是 `0.3.0` |
| agent-runtime | `cmd/agent-runtime/main.go` 对 `serve`/`run`/`replay`/`doctor`/`token`/`service` 六个子命令初始化 tracing，写 `process.start`，并在同一个 defer 链里先 emit `process.stop` 再 `tracing.Close()` | **已升 v0.5.0，`process.stop` 已接线** |
| fwdstack | `cmd/fwdstack/daemon.go` `runDataplane`：配置 `trace: true` 时 `trace.New` 并 emit `dataplane.start`、`iface.open/close`、`dataplane.stop`；route 通过 `route.NewWithTrace(tr)` 复用 `route.add/route.invalid`；`defer tr.Close()` | **CLI daemon 模式已接 tracer**；`-check-config`/`-print-config` 仍不初始化 tracer，转发管线未组装 |
| certwarden | `cmd/warden-agent/main.go` `tracing.InitFromEnv()`、`process.start`、defer 链里先 emit `process.stop` 再 `End`/`Close` | 无；依赖仍 `v0.1.0` |

## 4. 事件基线核对

方法：用 `scripts/wt_coverage_lib.py` 的 `collect_events` 对每个下游仓库的
只读 `origin/main` ref 收集非测试 Go/Python 生产代码里的引号事件字面量，
再与 `testdata/event-catalog.json` 和 `testdata/wt-coverage.json` 的声明集合
比对；不 checkout、不修改下游工作区。

| 项目 | 生产事件字面量 | 目录基线命中 | 声明类别覆盖（A–E） | 备注 |
| --- | --- | --- | --- | --- |
| platoon | 45 | 7/7 | A 2/2、B 4/4、E 1/1 | 无缺口；对比基线之外的项目本地事件视为扩展 |
| tun-cake | 29 | 7/7 | A 2/2、C 6/6、E 3/3 | 无缺口 |
| agent-runtime | 77 | 6/6 | A 6/6、B 7/8、C 4/4、D 9/10、E 12/12 | 当前 main 缺 `session.end`、`provider.first_delta`（记录提交 `cfcde1a` 上存在）；主线重构后改用 `session.complete`、`provider.chat_stream` 等名字 |
| fwdstack | 54 | 7/7 | A 2/2、B 6/6、D 5/5、E 6/6 | 无缺口；`cmd/fwdstack` 新增 `dataplane.*`/`iface.*` 为本地扩展 |
| certwarden | 126 | 7/7 | A 2/2、B 6/6、D 12/12、E 9/9 | 无缺口 |

`testdata/wt-coverage.json` 仍固定记录各仓 `wt-tracekit` 分支提交，`go test`
按快照校验；上述两条 agent-runtime 漂移属于“当前主线 vs 旧快照”的差异，
需要在下一次覆盖矩阵刷新时同步 `head`/`main_head` 与分类事件名。

## 5. README parity 示例回归修复

T-44（`9ff8faa`）把两段要求输出一致的 README 示例改成了：

- `sdk/go/tracekitx/README.md`：`fmt.Printf(...)` → `log.Println(...)`；
- `sdk/python/README.md`：`print("%d %d %d %g" % ...)` → `print(row.events, ...)`。

`TestSDKParityREADMEExamples` 把 Go 片段包进带 `fmt` 与 `log` 导入的临时
`main.go` 并比对两端 stdout，因此在主干上直接失败：

```text
sdk_doc_examples_test.go:289: go run README parity example: exit status 1
    ./main.go:4:2: "fmt" imported and not used
```

即使补掉未使用导入，`log.Println` 默认写 stderr 且带时间戳，也无法与 Python
stdout 逐字节一致。修复为：

- Go 片段恢复 `fmt.Printf("0x%x %v\n", ev.SpanID, ev.KV["status"])` 与
  `fmt.Printf("%d %d %d %g\n", row.Events, row.Samples, row.Skipped, row.Value)`；
- Python 片段恢复 `print("%d %d %d %g" % (row.events, row.samples, row.skipped, row.value))`。

修复后 `go test . -run TestSDKParityREADMEExamples -count=1` 通过，Go/Python
输出逐字节一致（query 行 `0x11 500`，p95 行 `2 2 0 ...`）。

## 6. 文档回刷清单

- `docs/adoption/README.md`：状态表刷新到本轮五个 `origin/main`；标注
  agent-runtime 已升 v0.5.0 且 `process.stop` 已接线、fwdstack CLI daemon 已接
  tracer，并链接本文。
- `docs/adoption/agent-runtime.md`：状态头、§2 依赖、§4 落点、§6 事件表、§9
  关闭顺序、§10 状态与后续全部改为 `v0.5.0` + `process.stop` 已接线。
- `docs/adoption/fwdstack.md`：状态头、§4 落点、§9 常见坑、§10 后续补充
  `daemon.go` `runDataplane` 与 `trace: true` 语义。
- `docs/integration-guide-v2.md`：实测摘要、结论、agent-runtime 与 fwdstack
  章节、§9 已知差异同步本轮事实。
- `docs/wt-adoption-kit-v2.md`：下游现状块更新为 T-45 回访结果。
- `docs/adoption/v050-upgrade-plan.md`：顶部追加 T-45 回访提示，保留 P50 的
  历史 dry-run 记录。
- `docs_adoption_consistency_test.go`：同步下游状态断言，防止旧结论回流。

## 7. 验证记录

在 `t45-par-adoption-parity` 分支（基于 `origin/main@9ff8faa`）上执行：

```bash
export PATH=$PATH:/usr/local/go/bin
go build ./...
go vet ./...
go test -count=1 ./...
./scripts/verify-docs.sh
PYTHON=/tmp/p50-docsite-venv/bin/python ./scripts/verify-docsite.sh
```

结果（2026-12-19）：

- `go build ./...`、`go vet ./...`：通过。
- `go test -count=1 ./...`：全部包通过，含根包 `18.9s`、
  `example/adoption` `1.4s`、`sdk/go/tracekitx` `0.4s`。
- `TestSDKParityREADMEExamples`：单独复跑通过（`0.9s`），修复前失败、
  修复后 Go/Python 输出一致。
- `./scripts/verify-docs.sh`：通过（无断链、所有 `docs/` 页面可从
  `docs/index.md` 到达、nav 有效）。
- `PYTHON=/tmp/p50-docsite-venv/bin/python ./scripts/verify-docsite.sh`：
  通过，99 页、8.2 MiB HTML、6.01s，在预算内。
- `./scripts/verify-python-sdk.sh`：通过，Python unittest 315 项 OK
  （跳过 1 项）。
