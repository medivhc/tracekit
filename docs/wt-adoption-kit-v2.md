# W-T 接入包使用指南 v2

> 适用版本：**tracekit v0.5.0**（2026-12-14 发布候选）
> 覆盖：platoon · tun-cake · agent-runtime · fwdstack · certwarden
> 本文是 W-T 接入包（tracekit Go/Python SDK + CLI + 示例 + 校验脚本）的
> **单页使用指南**。逐项目的完整落点仍见 [`adoption/`](adoption/README.md)。

v2 相对 v1 的变化：

- 版本矩阵统一到 **v0.5.0**，Go/Python/CLI 共用一个 `sdk/VERSION`；
- 新增 `scripts/bench-gate.sh`：基准劣化 >10% 阻断合并；
- 文档增加 mkdocs 站点入口，Python SDK 有独立文档页；
- 接入路径收敛为“安装 → 初始化 → 埋 3 类事件 → 验证 → 灰度”。

## 1. 接入包里有什么

| 组件 | 位置 | 用途 |
| --- | --- | --- |
| Go SDK `tracekitx` | `sdk/go/tracekitx` | 新服务推荐的薄封装：`Init`/`EmitRoot`/`Middleware`/错误 helper |
| Go 核心包 | 仓库根 `medivhc/tracekit` | ring、span、NDJSON、查询、SQLite 桥 |
| Python SDK | `sdk/python/tracekit_embed` | 零依赖写入端 `Tracer` + 读取端 `Reader`/聚合 |
| CLI | `cmd/tracekit` | `query`/`stats`/`tail`/`bridge` |
| 可运行示例 | `example/adoption/` | 5 个项目的最小接入片段，文档与源码逐字校验 |
| 校验脚本 | `scripts/verify-*.sh`、`scripts/bench-gate.sh` | 安装、契约、基准门禁 |

线格式固定为 NDJSON `v:1`；Go 与 Python 可以互相读取同一目录，升级不需要
迁移历史分段。

## 2. 版本矩阵

| 项 | v0.5.0 要求 |
| --- | --- |
| tracekit 模块 | `medivhc/tracekit v0.5.0` |
| Go | `go 1.22+`（CI 使用 `go.mod` 声明版本） |
| Python | 3.8+，仅标准库 |
| 事件 schema | `v=1` |
| CLI 版本 | `tracekit 0.5.0` |

版本一致性由 `TestReleaseMetadata` 与 Python `test_version_sync.py` 校验；
升级时不要只改 `go.mod` 或 `pyproject.toml` 其中一处。

> **下游现状（2026-12-19 T-45 回访，P51 tag 门禁轮之后）**：platoon 仍
> vendored 0.2.0、tun-cake vendored 0.3.0、fwdstack 仍 v0.1.0、certwarden
> 仍 v0.1.0；agent-runtime 已升到 v0.5.0 并接上 `process.stop`，fwdstack 的
> `cmd/fwdstack` daemon 模式已接 `trace.New`（`trace: true`）。v0.5.0 对
> tracing 面兼容，未升级项目的版本推进仍由下游负责；certwarden 的
> `internal/certutil` 已修复，`internal/api` 在 P49 回访中已可构建并通过测试
> （上一轮深化-11 快照里的合并事故不再复现）。
> 历史证据见
> [深化-11 五项目接入回访](adoption/deepen-11-sweep.md)；T-45 逐项证据见
> [五项目 v0.5.0 采纳回访](t45-adoption-parity.md)，状态表见
> [adoption/README.md](adoption/README.md)。

## 3. 10 分钟接入

### 3.1 Go 服务

```go
// go.mod
require medivhc/tracekit v0.5.0
replace medivhc/tracekit => github.com/medivhc/tracekit v0.5.0
```

```go
import (
    "context"
    "log"

    "medivhc/tracekit/sdk/go/tracekitx"
)

func main() {
    rt, err := tracekitx.New("myapp", "./out")
    if err != nil {
        log.Fatal(err)
    }
    defer rt.Close()

    ctx, span := rt.Start(context.Background(), "request")
    defer rt.End(span)

    rt.EmitContext(ctx, tracekitx.LevelInfo, "request.start",
        tracekitx.Str("route", "/jobs"))
    if err := handle(ctx); err != nil {
        rt.EmitError(ctx, "request.error", err, tracekitx.Str("route", "/jobs"))
    }
}
```

要点：

- `replace` 是必需的：模块声明路径 `medivhc/tracekit` 与仓库 URL 不同，
  直接 `go get medivhc/tracekit` 会失败。
- `tracekitx.New` 在进程入口调用一次；`Close` 负责 drain ring、flush 和
  `trace.stop`。
- 一次请求一条 trace：把 `Start` 返回的 `ctx` 往下传；需要挂进程根时用
  `rt.Child(rt.Root(), "session")`。

完整 API 见 [Go SDK 使用指南](sdk/go.md) 与
[Go SDK v0.4 API 契约](sdk-api-v0.5.md)。

### 3.2 Python 服务

```bash
python3 -m pip install \
  "git+https://github.com/medivhc/tracekit@v0.5.0#subdirectory=sdk/python"
# 或
export PYTHONPATH=/path/to/tracekit/sdk/python
```

```python
from tracekit_embed import Config, Int, Level, Tracer

tracer = Tracer(Config(dir="./out", service="myapp", min_level=Level.INFO))
try:
    with tracer.span("request"):
        tracer.info("request.start", route="/jobs")
        tracer.emit(Level.WARN, "queue.enqueue", Int("len", 42))
finally:
    tracer.close()
```

完整写法（contextvars、HTTP/DB helper、Reader/聚合/CSV）见
[Python SDK 文档站](python-sdk/index.md)。

## 4. 5 个项目怎么选

| 项目 | 语言 | 入口 | 默认目录 | 指南 |
| --- | --- | --- | --- | --- |
| platoon | Python | `platoon.tracing.configure()` | 关闭（显式开启） | [platoon](adoption/platoon.md) |
| tun-cake | Go | `initTrace()` → `tracekit.Init` | `./out` | [tun-cake](adoption/tun-cake.md) |
| agent-runtime | Go | `tracing.Init(tracing.FromEnv())` | `./out` | [agent-runtime](adoption/agent-runtime.md) |
| fwdstack | Go | `trace.New(trace.Config{...})` | `./out/trace.ndjson` 的父目录 | [fwdstack](adoption/fwdstack.md) |
| certwarden | Go | `tracing.InitFromEnv()` | `./out` | [certwarden](adoption/certwarden.md) |

新服务优先用 `sdk/go/tracekitx`；已有 `internal/trace` 薄封装的项目可以保留
封装，内部改为调用 `tracekit`，事件语义不变即可渐进迁移。

## 5. 统一事件契约

- 事件名：`<category>.<action>`，全小写、低基数，例如 `http.request.done`、
  `queue.drop`、`acme.issue.error`。
- 必须覆盖 3 类：
  1. 模块边界：`*.start` / `*.done`；
  2. 错误路径：`*.error`，带 `error` 字段与稳定错误码；
  3. 状态迁移/外部调用：`from`/`to`、`dur`（Go `Dur`，Python 纳秒整数）。
- span：`Start(ctx, name)` 在没有父 span 时创建新 trace；一次请求一条 trace
  需要继续传 `ctx`。
- kv 里放 id、路径、错误文本等**高基数**值；不要拼进事件名。

跨语言字段顺序与类型见 [跨语言线格式契约](sdk-wire-contract.md) 与
[契约矩阵](contract-matrix.md)。

## 6. 目录与查询

推荐生产目录为 `<trace-root>/<project>`，便于 `--project` 过滤：

```text
/var/log/tracekit/
├── platoon/
├── tun-cake/
├── agent-runtime/
├── fwdstack/
└── certwarden/
```

```bash
tracekit query --dir /var/log/tracekit/tun-cake --event 'queue.*' --level warn
tracekit stats --dir /var/log/tracekit/agent-runtime --by event --top 20
tracekit tail  --dir /var/log/tracekit --project certwarden --level warn --json
tracekit query --dir /var/log/tracekit/certwarden --event 'acme.issue.done' \
  --agg p95 --agg-field dur
```

过滤语法、时间窗、聚合与导出见 [query CLI 实战指南](query-cli-guide.md) 与
[查询示例索引](query-examples.md)。

## 7. 验证与合并门禁

接入 PR 至少跑：

```bash
go build ./... && go vet ./... && go test -count=1 ./...

go build -o /tmp/tracekit ./cmd/tracekit
PYTHONPATH=sdk/python TRACEKIT_BIN=/tmp/tracekit \
  python3 -m unittest discover -s sdk/python/tests -t sdk/python

./scripts/verify-python-sdk.sh
./scripts/verify-docsite.sh
```

涉及热路径或 SDK 的改动还要跑基准门禁：

```bash
./scripts/bench-gate.sh
```

门禁读取 [`bench/baseline.json`](../bench/baseline.json)，任一指标比基线慢
**超过 10%**（或吞吐低超过 10%）即失败；Go 热路径与 Python SDK 关键路径都
覆盖。刷新基线的方法见 [性能基准 §14](benchmarks.md)。

接入方自己的 CI 建议加一条“至少一条事件落盘”的 smoke test，避免只 import
成功但 tracer 未启用。

## 8. 灰度与回滚

1. **先只开一个低风险进程**：`dir` 指向独立目录，`min_level=INFO`，观察
   `stats().dropped/rejected/write_errors`。
2. **确认落盘与查询**：`stats --by event` 有预期事件；`tail` 能跟上。
3. **逐步扩大**：按服务/流量比例放量；ring 满时优先调大 `capacity`，不要
   在请求路径上同步 flush。
4. **回滚**：把 `disabled` 设为 true 或移除初始化即可停止写入；历史分段
   仍可被旧版本读取（schema `v:1` 不变）。

## 9. 常见问题

| 现象 | 原因 | 处理 |
| --- | --- | --- |
| `go get medivhc/tracekit` 失败 | 模块路径与仓库 URL 不同 | 用 `require` + `replace`（见 §3.1） |
| 进程退出后没有文件 | 只依赖 `defer`，或忘了 `Close` | 在 `main` 末尾显式 `Close()`；`os.Exit` 前先关闭 |
| `query` 查不到事件 | `dir` 不一致/未启用/级别过滤 | 打印 `stats()`，确认 `emitted>0`、目录与 `--dir` 一致 |
| span 各自成 trace | 没有把父 `ctx` 往下传 | `Start` 返回的 `ctx` 继续传；或 `Child(Root(), ...)` |
| Python `ModuleNotFoundError` | 没设 `PYTHONPATH`/没安装 | `PYTHONPATH=sdk/python` 或按 §3.2 安装 |
| 版本不一致 | 只改了一处版本文件 | 以 `sdk/VERSION` 为准，跑 `TestReleaseMetadata` |
| ring 丢事件 | 写入速率超过消费/刷盘 | 调大 `capacity`、缩短 `flush_interval`，看 `dropped` |
| 基准门禁失败 | 热路径/读路径劣化 >10% | 先看 `scripts/bench-gate.sh` 输出，复跑确认；修复后再合并 |

## 10. 相关文档

- [五项目接入总览](adoption/README.md) · [接入指南 v2（实测）](integration-guide-v2.md)
- [深化-11 五项目接入回访](adoption/deepen-11-sweep.md) · [W-T 事件覆盖抽查](wt-coverage-audit.md)
- [SDK 接入 5 步](sdk-quickstart.md) · [SDK 总览](sdk/README.md)
- [Go SDK 使用指南](sdk/go.md) · [Python SDK 文档站](python-sdk/index.md)
- [查询 CLI 指南](query-cli-guide.md) · [性能基准](benchmarks.md)
- [平台支持](PLATFORMS.md) · [发布流程](releasing.md)
