# T-12 · 下游接入演示：5 个项目 10 分钟指南

> 分支：`t12-adoption`（基于 `origin/main` `6601b46`）
> 日期：2026-12-12　环境：Linux amd64，Go 1.23.1，Python 3.8.10
> 目标：为 platoon / tun-cake / agent-runtime / fwdstack / certwarden 各提供
> 一份 10 分钟、可复制可跑的接入指南，并用 e2e 证明指南不是设计稿。

## 1. 交付物

| 路径 | 内容 |
| --- | --- |
| `docs/adoption/README.md` | 选型表、共同 10 分钟路径、span 语义、统一目录与查询 |
| `docs/adoption/platoon.md` | Python SDK、默认关闭、pipeline/dispatch/acceptance |
| `docs/adoption/tun-cake.md` | Go 数据面、固定 Field 热路径、queue.drop |
| `docs/adoption/agent-runtime.md` | `AGENT_TRACE*`、session→tool→provider、错误路径 |
| `docs/adoption/fwdstack.md` | route/UDP/ICMP、存储探针与降级、路径语义 |
| `docs/adoption/certwarden.md` | ACME/证书仓库/备份、HTTP middleware、`X-Trace-ID` |
| `example/adoption/platoon/main.py` | 可运行 Python 片段（跨语言验证） |
| `example/adoption/{tun-cake,agent-runtime,fwdstack,certwarden}/` | 4 个 Go 程序 + 各自的 `main_test.go` |
| `example/adoption/guide_test.go` | 文档片段与源码逐字比对、执行文档命令、跑 Python 片段 |

## 2. “10 分钟”是怎么保证的

每份指南固定 10 节：

1. 先看结论（真实入口与 3 条主链路）；
2. 加依赖（Go `require`+`replace` / Python pip 或 PYTHONPATH）；
3. 快速接入片段（完整程序，复制即可 `go run` / `python3`）；
4. 在项目中的落点（片段 → 真实文件/函数）；
5. 配置与默认值；
6. 事件约定（事件名、级别、kv）；
7. 运行与查询（`tracekit query/stats/tail`）；
8. 验收清单；
9. 常见坑；
10. 状态与后续。

片段只保留接入必需的最小闭环：初始化一次 → 3 类事件 → 关闭 → 查询。
完整事件集放在事件表与“落点”里，避免 300 行代码吓退接入方。

## 3. e2e 如何证明指南真实性

`example/adoption/guide_test.go` 做三件事：

| 测试 | 证明 |
| --- | --- |
| `TestGuidesEmbedRunnableCode` | 每份指南 `<!-- e2e: ... -->` 后的第一个代码块与源码**逐字一致**（只忽略行尾空白） |
| `TestDocumentedCommands` | 用 `go run` 执行指南里印出的 4 条 Go 命令，退出 0 且 NDJSON 命中关键事件 |
| `TestPlatoonGuidePython` | 用 `python3` + `PYTHONPATH=sdk/python` 运行 Python 片段，再用 Go `tracekit.Query` 读取并断言事件 |

此外每个示例目录都有自己的 `main_test.go`，断言：

- 关键事件名存在；
- `trace.start`/`trace.stop`（Go SDK）或 `lifecycle.start/stop`（Python）；
- 业务事件共享正确的 trace/span；
- `queue.drop`/`route.lookup_miss` 为 warn，错误路径为 error 且带 `error`；
- fwdstack 存储不可用时 `trace.degraded` warn 且目录降级为空；
- certwarden 502 的 `http.request.end` 为 error。

## 4. 五项目状态（巡检 2026-12-12）

| 项目 | `wt-tracekit` | 合入 main | 依赖形态 | 指南片段 |
| --- | --- | --- | --- | --- |
| platoon | `625ae7d` | ✅ | vendored Python SDK | Python |
| tun-cake | `9d36a3b` | ✅ | `third_party/tracekit` | Go |
| agent-runtime | `cfcde1a` | ❌ | `replace ../tracekit` | Go |
| fwdstack | `de62409` | ✅ | pin v0.1.0 | Go |
| certwarden | `7e1e28a` | ✅ | pin v0.1.0 | Go |

已知缺口：

- agent-runtime 的 `wt-tracekit` 未合入 main；指南中的查询命令对 main 版本不成立。
- fwdstack `cmd/fwdstack` 仍是配置校验工具，未初始化 `trace.New`；包级/嵌入方
  可用，进程级 smoke test 待补。
- fwdstack / certwarden 仍 pin v0.1.0，建议升 v0.2.0 复用 `tracekitx` 的错误语义。
- platoon 默认关闭，生产需显式设置 `PLATOON_TRACE_DIR`。

## 5. 验证结果

```bash
go build ./...                    # OK
go vet ./...                      # OK
go test ./... -count=1            # OK（含 example/adoption）
go test -race ./... -count=1      # OK

go build -o /tmp/tracekit ./cmd/tracekit
PYTHONPATH=sdk/python TRACEKIT_BIN=/tmp/tracekit \
  python3 -m unittest discover -s sdk/python/tests -t sdk/python -q
# Ran 53 tests ... OK
```

`example/adoption` 的关键输出：

```text
--- PASS: TestGuidesEmbedRunnableCode (5 guides)
--- PASS: TestDocumentedCommands (tun-cake/agent-runtime/fwdstack/certwarden)
--- PASS: TestPlatoonGuidePython
```

## 6. 复现

```bash
# 只验证指南真实性
go test ./example/adoption/... -count=1 -v

# 手动跑某一份
go run ./example/adoption/tun-cake -dir ./out -packets 32 -fail
./bin/tracekit query --dir ./out --event 'queue.*' --level warn --format text
```
