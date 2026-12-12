# T-07 集成审计整改回访

> 原审计：[`integration-audit-t07.md`](integration-audit-t07.md)，基线 `tracekit@2c54526`
> 回访基线：`tracekit v0.2.0`（`main` `9f391ad`，P7 分支 `p7-ecosystem`）
> 回访时间：2026-12-12　环境：Linux amd64，Go 1.23.1，Python 3.8.10
> 方式：只读五项目 `main`，不修改其代码；固定提交后运行现有测试。

## 1. 结论摘要

| 项目 | 原审计 | 回访 | 固定提交 | 关键变化 |
| --- | --- | --- | --- | --- |
| tracekit | P0 `v0.2.0` 未发布 | ✅ 已发布 | `v0.2.0` | tag、`sdk/VERSION`、双语言示例、接入指南 |
| platoon | ❌ 0/3 未接入 | ✅ 已接入 | `51fa587` | `src/platoon/tracing.py`、`tests/e2e/test_tracing.py` |
| tun-cake | ✅ 4/4 | ✅ 仍达标 | `1648f44` | 全量测试通过；仍用 vendored 副本 |
| agent-runtime | ✅ 4/4 | ✅ main 已接线 | `92a7a17` | `internal/tracing` + `cmd` 接线；仍 `replace ../tracekit` |
| fwdstack | ⚠️ 包内达标、CLI 未接线 | ⚠️ 仍部分达标 | `99af061` | 包级埋点/降级完整；CLI 仍是配置工具 |
| certwarden | ✅ 6/6 | ✅ 仍达标 | `3b074e3` | ACME/HTTP/仓库/备份已接线；仍 pin v0.1.0 |

结论：**五个项目全部合入 tracekit 相关改动**（platoon 从 0 到 1），但
fwdstack 的进程入口和四个 Go 项目的版本化依赖仍未完成；详见第 4 节。

## 2. tracekit 侧整改

原审计第 4 节的系统性风险是“`v0.2.0` 未发布，下游停在 vendored/本地路径/
v0.1.0”。本次回访确认：

| 审计项 | 状态 | 证据 |
| --- | --- | --- |
| P0 发布 `v0.2.0` tag | ✅ | 远端 annotated tag；`tracekit version` 输出 `tracekit 0.2.0` |
| 各语言版本号统一 | ✅ | `sdk/VERSION`；`TestReleaseMetadata`；`test_version_sync.py` |
| 可复制接入示例 | ✅ | `example/adoption/`（4 Go + 1 Python）；`example/ecosystem/`（双语言） |
| 按实际事件名修订指南 | ✅ | `docs/adoption/*.md` 使用 `session.*`/`queue.*`/`udp.*`/`acme.*` 等真实事件 |
| `trace.start` 可审计 SDK 版本 | ✅ | 新增 `sdk`/`version` 字段，Go/Python 一致 |
| 文档索引覆盖 | ✅ | `docs/index.md` 已纳入 T-12 与 P7 文档 |

`v0.2.0` 的 Go module 仍声明为 `medivhc/tracekit`，因此下游继续使用
`replace medivhc/tracekit => github.com/medivhc/tracekit v0.2.0`；Python 用
`pip install "git+https://github.com/medivhc/tracekit@v0.2.0#subdirectory=sdk/python"`。

## 3. 逐项目回访

### 3.1 platoon — ✅ 已接入

原审计结论是“0/3，完全未接入”。回访确认：

- `main` `51fa587` 已包含 `src/platoon/tracing.py`：
  `configure` / `shutdown` / `stage_start` / `stage_end` / `emit`；
- `src/platoon/api.py` 提供 `configure_tracing` / `shutdown_tracing`；
- `tests/e2e/test_tracing.py` 跑完整任务闭环并读取 NDJSON；
- `pyproject.toml` 说明 SDK 以 vendored 副本兜底，已安装 `tracekit_embed` 时优先用安装版。

回访测试：

```text
$ PYTHONPATH=src .venv/bin/python -m pytest tests/e2e/test_tracing.py -q
2 passed
```

覆盖 `pipeline.stage.start/end`、`task.dispatch`、`acceptance.result`、
`lifecycle.start/stop`，并断言 trace/span 关联。原审计的 P0 已关闭。

剩余：生产镜像应安装版本化 Python SDK，并移除 vendored 双实现风险；
默认仍是关闭，需要显式 `PLATOON_TRACE_DIR`。

### 3.2 tun-cake — ✅ 仍达标

- `main` `1648f44` 保留 `cmd/tun-cake` 的 `initTrace` 与 `internal/trace/kit.go`；
- 事件覆盖 `session.*`、`queue.*`、`flow.*`、`ack.*`；
- 回访全量测试通过：

```text
$ go test ./... -count=1
ok  .../internal/trace
ok  .../internal/engine
ok  .../tests/contract
ok  .../tests/integration
```

剩余：`go.mod` 仍 `replace medivhc/tracekit => ./third_party/tracekit`，
vendored 副本早于 v0.2。升级项（原审计 P1）仍未关闭。

### 3.3 agent-runtime — ✅ main 已接线，但依赖形态未整改

注意：`wt-tracekit` 分支本身不是 `main` 的祖先（后续 `main` 已演进），但
`main` 已包含等价的 tracing 接线：

- `internal/tracing/tracing.go`：`FromEnv`/`Init`/`Close`/`Start`/`Event`；
- `cmd/agent-runtime/main.go`：`tracing.Init(tracing.FromEnv())`、
  `process.start`、`defer tracing.Close()`；
- `internal/session/trace_test.go`、`internal/tools/trace_test.go`、
  `internal/provider/openai/trace_test.go` 覆盖会话/工具/provider。

回访全量测试通过：

```text
$ go test ./... -count=1
ok  .../internal/session
ok  .../internal/store
ok  .../internal/tools
ok  .../internal/tracing
```

未关闭的整改项：

1. `go.mod` 仍是 `replace medivhc/tracekit => ../tracekit`，单独 clone 不能构建；
2. 没有 `process.stop`；
3. `tracing.Event` 无 span 时是否回退进程根 span，仍需与 v0.2 `tracekitx` 语义对齐；
4. `auth.*` / `audit.link` 仍未实现（指南已按实际事件修订）。

### 3.4 fwdstack — ⚠️ 仍部分达标

- 包级 `internal/trace.New` / `ProbeStorage` / `trace.degraded` 完整；
- `internal/route`、`internal/udp`、`internal/icmp`、`internal/tcpterm` 有埋点；
- 回访全量测试通过：

```text
$ go test ./... -count=1
ok  .../internal/trace
ok  .../internal/udp
ok  .../internal/route
ok  .../internal/icmp
```

未关闭的 P0：`cmd/fwdstack/main.go` 仍是配置校验工具，没有
`trace.New`/根 span/`Config.Trace` 读取；启动后不会按文档落盘。依赖仍是
`github.com/medivhc/tracekit v0.1.0`。

### 3.5 certwarden — ✅ 仍达标

- `internal/tracing`：`InitFromEnv` / `Middleware` / `Emit` / `EmitError`；
- `cmd/warden-server` / `cmd/warden-agent` 写 `process.start/stop`；
- ACME、证书仓库、备份、HTTP 中间件均有 tracing。

回访的 tracing 子集通过：

```text
$ go test ./internal/tracing ./internal/api ./internal/acme \
    ./internal/certrepo ./internal/backup ./cmd/warden-server \
    -run 'Trace|Tracing|Middleware|HTTP|Process|Emit' -count=1
ok  .../internal/tracing
ok  .../internal/api
ok  .../internal/acme
ok  .../internal/certrepo
ok  .../internal/backup
ok  .../cmd/warden-server
```

说明：certwarden 全量 `go test ./...` 有 3 个 `TestDoctor*` 失败，原因是回访
环境 `/tmp` 可用空间低于 512 MiB 的磁盘阈值；与 tracekit 无关。依赖仍是
v0.1.0，`renewal.*` 仍缺少显式事件断言。

## 4. 剩余缺口与优先级

| 优先级 | 项目 | 事项 | 状态 |
| --- | --- | --- | --- |
| P0 | tracekit | 发布 `v0.2.0` | ✅ 完成 |
| P0 | platoon | 接入 Python SDK，≥3 类事件 + 测试 | ✅ 完成 |
| P0 | fwdstack | 真实 CLI 初始化 tracer | ❌ 未开始 |
| P1 | agent-runtime | 去掉 `../tracekit`，补 `process.stop` | ❌ 未开始 |
| P1 | tun-cake | 删除 vendored 拷贝，升级 v0.2 | ❌ 未开始 |
| P1 | fwdstack | UDP/TCP/route 端到端落盘测试 | ❌ 未开始 |
| P1 | certwarden | 升级 v0.2，补 `renewal.*` 断言 | ❌ 未开始 |
| P1 | 全部 | 按实际事件名修订接入指南 | ✅ 完成（`docs/adoption/`） |
| P2 | 全部 | 部署模板写入 `<trace-root>/<project>` | ⚠️ 文档已给示例，未改默认值 |

## 5. 复现命令

```bash
# tracekit
cd /path/to/tracekit
go build ./... && go vet ./... && go test ./... -count=1
go test -race ./... -count=1
go build -o /tmp/tracekit ./cmd/tracekit
PYTHONPATH=sdk/python TRACEKIT_BIN=/tmp/tracekit \
  python3 -m unittest discover -s sdk/python/tests -t sdk/python -q

# 五项目
cd /path/to/platoon && PYTHONPATH=src .venv/bin/python -m pytest tests/e2e/test_tracing.py -q
cd /path/to/tun-cake && go test ./... -count=1
cd /path/to/agent-runtime && go test ./... -count=1
cd /path/to/fwdstack && go test ./... -count=1
cd /path/to/certwarden && go test ./internal/tracing ./internal/api \
  ./internal/acme ./internal/certrepo ./internal/backup ./cmd/warden-server \
  -run 'Trace|Tracing|Middleware|HTTP|Process|Emit' -count=1
```

## 6. 回访结论

- 原审计的 **P0 主链路**已基本关闭：`v0.2.0` 发布、platoon 接入；只剩
  fwdstack CLI 未接线。
- **版本漂移风险**在 tracekit 侧已收敛：`sdk/VERSION` + 跨语言测试；但下游
  tun-cake/fwdstack/certwarden/agent-runtime 的依赖形态仍需各自整改。
- **文档与实现漂移**已按实际事件名修订，新增的 10 分钟指南和双语言示例
  都有 e2e 校验，不再依赖设计稿。
- 下一轮回访只需聚焦第 4 节的 6 个未关闭项；完成后再把本审计升级为
  “五项目全绿”。
