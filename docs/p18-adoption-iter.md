# P18 · 接入方视角：五项目常见坑与 SDK 错误信息改进

> 分支：`p18-adoption-iter`（基于 `origin/main` `b9e0630`）
> 日期：2026-12-12
> 起点：[WT-A 五项目接入覆盖巡检](integration-audit.md)
> 输入：[5 个项目 10 分钟接入](adoption/README.md)、
> [SDK 接入 5 步](sdk-quickstart.md)、[Go SDK 错误语义](sdk-integration.md)、
> [Python 读写设计](t12-sdk.md)，以及五个项目 `main` 的 tracekit 接线代码。
> 边界：只读五项目，不改它们的代码；本轮改动只在 tracekit 的 SDK 错误文案、
> 对应测试和文档。

## 1. 结论摘要

- 五项目在事件类别上已经达标（WT-A 判定 5/5），本轮不再补事件类型。真正拖慢
  接入的是**依赖形态、初始化/目录语义、span 关联、关闭顺序、查询路径**这几类
  问题，而不是“事件不够多”。
- 五个项目分别踩到了不同的坑：platoon 默认关闭 + vendored 兜底，tun-cake
  旧副本 + `os.Exit` 跳过关闭，agent-runtime 本地 `replace` + 无 span 事件
  各自成 trace，fwdstack CLI 未接线，certwarden 依赖 v0.1.0 且 renewal 缺
  事件断言。
- 本轮落地 4 处低风险 SDK 错误文案改进：Python 配置错误带字段名、Python
  环境变量时长错误带变量名、Python/Go 把“文件当目录”从**静默空结果**改成
  可执行的错误提示。它们都补了定向测试，不改变正常路径。
- 仍建议下一轮处理 6 项：缺失目录的 SDK 行为、核心
  `tracekit.Query` 的路径上下文、`Init` 建目录错误、Python 直接解码的
  行号、Python 级别变量文案、`EmitError` 截断标记。见 §5.2。

## 2. 走查方法

1. 以 WT-A 的逐项目接入点、缺口和 P0/P1 清单为索引，先建立“项目 → 入口 →
   配置 → span → 关闭 → 查询”的路径图。
2. 对照 `docs/adoption/*.md` 的“常见坑”和 `docs/sdk-quickstart.md` §7，
   找出**文档已经提醒过、但接入方仍容易踩**的点。
3. 在 tracekit 仓库里用最小 Go/Python 程序复现错误路径，确认哪些是文档问题、
   哪些是 SDK 文案问题、哪些必须由项目侧改代码。
4. 只对 SDK 文案做低风险改动；涉及跨语言语义或核心查询行为的，放进 §5.2
   建议，避免在轻验收分支里引入行为漂移。

> 说明：WT-A 的项目快照是 `platoon@971ab21`、`tun-cake@a24d65b`、
> `agent-runtime@92a7a17`、`fwdstack@99af061`、`certwarden@440f762`。
> 本轮读代码时部分工作区已前进（例如 platoon、tun-cake），但 tracing 接线
> 形态与 WT-A 结论一致；本文引用 WT-A 的文件/行为作为证据。

## 3. 五项目接入画像

| 项目 | 语言 | 真实入口 | 配置 | span / 事件形态 | 关闭 | 依赖形态 | 本轮观察 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| platoon | Python | `src/platoon/tracing.py` 的 `configure()` / `shutdown()` | `PLATOON_TRACE*` | 进程 tracer + `pipeline.stage.*` / `task.*` / `acceptance.result` | `shutdown_tracing()` + `atexit` | vendored `_vendor/tracekit_embed` 兜底 | 默认关闭；`lifecycle.*` 无 e2e 断言；HTTP API 无请求级事件 |
| tun-cake | Go | `cmd/tun-cake/main.go` 的 `initTrace()` | `--trace-dir` / `--trace-level` | 进程根 span + `tun-cake.session` + queue/flow/ack 事件 | 正常/`abortSession` 显式 `Close()` | `third_party/tracekit` 固定旧副本 | 旧副本早于 v0.2；`fatalf` 会跳过 `defer`；零 span 易丢关联 |
| agent-runtime | Go | `cmd/agent-runtime/main.go` + `internal/tracing` | `AGENT_TRACE*` | 入口 `Start(ctx)`，session → tool/provider 向下传 `ctx` | `defer tracing.Close()` | `replace ../tracekit` | 单独 clone 不可构建；无 `process.stop`；无 span 事件各自成 trace |
| fwdstack | Go | `internal/trace.New`（包级） | `FWDSTACK_TRACE_DIR` / `TracePath` | 进程根 span + route/UDP/ICMP/TCP 事件 | `trace.stop` + `Close()` | v0.1.0 + 版本化 replace | `cmd/fwdstack` 仍是 stub，启动后不落盘；无业务路径 → NDJSON 的 e2e |
| certwarden | Go | `internal/tracing` + `cmd/warden-*` | `CERTWARDEN_TRACE*` | `InitFromEnv` + HTTP middleware + process/ACME/renewal 事件 | `defer rt.Close()` | v0.1.0 + 版本化 replace | 要求 Go 1.25；`renewal.*` 测试未断言事件；部分指南事件名未实现 |

共同点：五个项目都不是“不会写事件”，而是**接入生命周期**上的选择不一致。
下面的坑清单按接入顺序排列，便于新项目逐项自查。

## 4. 接入方常见坑清单

### 4.1 依赖与版本

| # | 症状 | 根因 | 正确做法 | 证据 |
| ---: | --- | --- | --- | --- |
| 1 | `go get medivhc/tracekit` 报 `malformed module path: missing dot` | 模块声明路径是 `medivhc/tracekit`，与仓库 URL `github.com/medivhc/tracekit` 不同 | 用 `require medivhc/tracekit v0.2.0` + `replace medivhc/tracekit => github.com/medivhc/tracekit v0.2.0` | P16 已在 README / quickstart 固化；fwdstack `go.mod` 有同样注释 |
| 2 | 升级后行为与文档不一致 | 项目仍用 vendored 副本、`replace ../tracekit` 或 v0.1.0 | 统一到 v0.2.0；删除 `third_party/` 与本地路径 replace | tun-cake、agent-runtime、fwdstack、certwarden、platoon |
| 3 | Python 改了 SDK 却不生效 | `src/platoon/_vendor/tracekit_embed` 在 import 顺序上覆盖安装版 | 生产镜像安装版本化 `tracekit-embed`，删除 vendored fallback；测试显式校验 `tracekit_embed.__file__` | platoon `tracing.py` 的 `try import` / `except ImportError` |
| 4 | Go 1.25 项目在本地构建失败 | 工具链版本低于项目要求 | 用 `GOTOOLCHAIN=auto` 或固定 CI 工具链 | certwarden 要求 Go 1.25 |

### 4.2 初始化与配置

| # | 症状 | 根因 | 正确做法 | 证据 |
| ---: | --- | --- | --- | --- |
| 5 | 启动后没有任何 NDJSON | `dir` 为空/`-`、`*_TRACE=off`，或初始化失败被忽略 | 启动时检查 `rt.Dir()` / `tracer.dir` 与 `Enabled()`；配置错误必须处理 `ErrInvalidConfig` / `ValueError` | platoon 默认关闭；fwdstack `-` 是仅内存 |
| 6 | 文件写到意外位置，或 `TracePath` 下没有文件 | `*_TRACE_PATH` 取的是**父目录**，不是把事件追加到该文件 | 目录用 `*_TRACE_DIR`；只有确实想要“文件所在目录”时才用 `PATH` | fwdstack `resolveDir`、certwarden `CERTWARDEN_TRACE_PATH` |
| 7 | 配置错误被吞，服务“看起来正常” | `Init` / `configure` 返回的错误只记日志或忽略 | 启动阶段 fail fast；至少 `errors.Is(err, ErrInvalidConfig)` 单独提示修哪个变量 | `sdk-integration.md` §5；platoon `configure()` 的异常处理 |
| 8 | 环境变量怎么设都不生效 | 前缀写错：agent-runtime 是 `AGENT_TRACE*`，不是 `AGENT_RUNTIME_*` | 以项目指南的前缀表为准；启动日志打印生效的 prefix/dir/service | agent-runtime `internal/tracing` |
| 9 | 每个请求都 `Init` / `configure`，内存和文件句柄上涨 | 把 tracer 当请求级对象；Go `Init` 会替换进程默认指针，旧 tracer 未关闭 | 进程启动初始化一次；测试里先 `Close`/`shutdown` 再重配 | platoon `configure()` 只有第一次生效；Go `tracekit.Init` 的 default tracer |
| 10 | 磁盘满/无权限后数据面被拖慢或 panic | 没有探测目录可写性，写失败只在后台累积 | 启动做一次写探针；失败降级到内存 ring 并发 `trace.degraded` warn；运行期看 `LastError()` / `write_errors` | fwdstack `newRuntime` 的 probe/degrade |

### 4.3 span 与事件建模

| # | 症状 | 根因 | 正确做法 | 证据 |
| ---: | --- | --- | --- | --- |
| 11 | 一次请求碎成多条 trace | 每层都从 `context.Background()` 重新 `Start` | 入口 `Start` 一次，把返回的 `ctx` 传给所有子调用；后台任务用 `Child(rt.Root(), ...)` | agent-runtime、certwarden 的 HTTP/tool/provider 路径 |
| 12 | 子事件丢了 trace 关联 | 传了零值 `Span{}` / `None`，或用了无 span 的 `Event` | 用 `EmitContext` / `emit_span`；无 span 时显式回退到进程根 span | tun-cake 的 `EmitSpan(tk.Span{}, ...)`；agent-runtime `tracing.Event` 每次新建临时 root |
| 13 | 事件名基数爆炸，`stats --by event` 没法看 | 把用户 ID、路径、错误正文拼进事件名 | 事件名用 `<category>.<action>`，全小写、稳定、低基数；ID/路径/错误文本放 kv | `integration-guide-v2.md` 的事件约定 |
| 14 | `reason` 字段无法聚合 | 把完整错误文本写进 `reason` | `reason` 保持低基数枚举；错误正文用 `EmitError` 自动附加的 `error`（截断 160B） | tun-cake queue.drop、agent-runtime tool/provider |
| 15 | `--agg` 的 `samples=0` | `dur` 落成了字符串，或把已类型化的 `Field` 又包了一层 `Str` | 用 `Dur()` / `timedelta` 生成整数纳秒；不要二次包装 `Field` | `sdk-quickstart.md` §7 |
| 16 | trace 里出现 goal 正文、CSR、私钥、token | 把“方便排障”当成“记录全部输入” | 只记稳定标识、长度、状态、错误类型；敏感正文留在业务日志 | platoon goal、certwarden CSR/ACME 账号 |

### 4.4 关闭与生命周期

| # | 症状 | 根因 | 正确做法 | 证据 |
| ---: | --- | --- | --- | --- |
| 17 | 退出时最后几条事件丢失 | `os.Exit` / `log.Fatal` 跳过 `defer Close()` | 在退出分支显式 `Close()` / `close()`；先写 `process.stop` / `session.stop` 再关闭 | tun-cake `fatalf`；agent-runtime 缺 `process.stop` |
| 18 | 关闭后还在 emit，或重复 Close 报错 | 关闭与业务 goroutine 并发；误以为 Close 只能调一次 | Close 幂等；关闭后 emit 只增加 `Rejected`，不 panic；用 `Stats` 确认生命周期 | `sdk-integration.md` §5；`sdk-quickstart.md` §7 |
| 19 | worker 的最后一批事件没落盘 | 先关 tracer，再停 worker；或 worker 没 drain | 先停止接收 → drain worker → 写 stop 事件 → `Close()` | agent-runtime engine/session 关闭顺序 |

### 4.5 查询与验证

| # | 症状 | 根因 | 正确做法 | 证据 |
| ---: | --- | --- | --- | --- |
| 20 | `tracekit query` 结果为空，但目录里明明有 `.ndjson` | `--dir` 指向了单个文件；SDK 的 `Dir` 也当成了文件 | CLI 用 `--file`；Go 用 `QueryFilter.Files`；Python 用 `Reader(files=[...])`。本轮起 SDK 会直接报“is a file” | fwdstack/certwarden/tun-cake 的目录语义说明 |
| 21 | 目录写错也返回空，难以发现 | SDK 对不存在的 `Dir` 仍按“暂无分段”返回空；CLI 已改为报错 | 查询前先 `os.Stat` / `Reader.files()` / `tracekit stats` 确认路径；下一轮统一缺失目录语义 | 本轮复现：Go/Python SDK 缺失目录均 `0 events, nil` |
| 22 | `--project` 找不到项目 | 目录布局不是 `<trace-root>/<project>/` | 部署模板统一 `<trace-root>/<project>`；`tail --project` 才能开箱可用 | WT-A §4 P2 |
| 23 | 时间窗/级别/glob 组合把事件全过滤掉 | 多个条件是 AND；`--last 1h` 与固定 `since` 互斥 | 先用 `--event '*'` 和 `stats` 确认有数据，再逐步加条件；聚合确认 `dur` 是数值 | `sdk-quickstart.md` §7 |
| 24 | `Flush` 在退出时返回 `ErrClosed` | 在 `Close()` 之后调用 `Flush()` | 先 `Flush` 再 `Close`；关闭后读取用 `Query` / `Reader` | `sdk-integration.md` §5；`sdk-quickstart.md` §7 |

### 4.6 安全与性能

| # | 症状 | 根因 | 正确做法 | 证据 |
| ---: | --- | --- | --- | --- |
| 25 | 事件被静默丢弃 | ring 满时丢最旧，emit 不返回错误 | 监控 `Dropped()` / `Rejected()`；诊断期调大 `Capacity`；关键事件不要只靠 ring | `sdk-integration.md` §4 |
| 26 | Python 写入成为瓶颈 | 每次 emit 都做 JSON 编码和线程交接 | 热路径用 Go SDK；Python 只用于控制面/批处理 | `sdk-quickstart.md` §7 |
| 27 | HTTP panic 被中间件吞掉 | recover 后只记录，没有重新抛出 | 记录 `http.request.panic` 后继续 `panic(recovered)` | certwarden middleware |
| 28 | tracing 关闭了，业务还在做昂贵序列化 | 先拼字段再调用 no-op facade | 热路径先判断 `Enabled()`；关闭时直接走轻量分支 | agent-runtime `tracing.Enabled()` |

## 5. SDK 错误信息改进

### 5.1 本轮已落地

| 场景 | 改进前 | 改进后 | 位置 | 测试 |
| --- | --- | --- | --- | --- |
| Python `Tracer(Config(capacity=-1))` | `capacity must be >= 0, got -1` | `tracekit_embed: invalid config: Config.capacity must be >= 0, got -1` | `sdk/python/tracekit_embed/_tracer.py` | `test_invalid_config_error_names_field` |
| Python `Config.from_env` 的 `*_TRACE_FLUSH=loud` | `could not convert string to float: 'loud'` | `invalid BADFLUSH_TRACE_FLUSH 'loud' (want seconds or a duration such as 100ms)` | `sdk/python/tracekit_embed/_tracer.py` | `test_env_flush_error_names_variable` |
| Python `Reader(dir=<单个 .ndjson>)` | 静默返回 `[]` | `QueryError: dir '...' is a file; pass files=[...] for a single segment` | `sdk/python/tracekit_embed/_read.py` | `test_dir_pointing_at_file_is_rejected` |
| Go `Runtime.Query(QueryFilter{Dir: <单个 .ndjson>})` | `0 events, nil` | `tracekitx: query: dir "..." is a file; use Files for a single segment` | `sdk/go/tracekitx/tracekitx.go` | `TestQueryDirIsFile` |

实际输出（本机复现）：

```text
go sdk dir=file: tracekitx: query: dir "/tmp/.../tracekit-1.ndjson" is a file; use Files for a single segment
py config: tracekit_embed: invalid config: Config.capacity must be >= 0, got -1
py env flush: invalid BADFLUSH_TRACE_FLUSH 'loud' (want seconds or a duration such as 100ms)
py reader dir=file: QueryError dir '/tmp/.../tracekit-1.ndjson' is a file; pass files=[...] for a single segment
```

这些改动只影响错误路径：

- 正常 `Config`、`from_env`、目录查询行为不变；
- 错误仍然分别是 `ValueError` / `QueryError` / `error`，调用方现有的
  `errors.Is`、`except` 判定不受影响；
- Go/Python 的 SDK 语义保持一致：`Dir` 是目录，单文件走 `Files` /
  `files=[...]`。

### 5.2 仍建议下一轮处理

| 场景 | 当前行为 | 建议 | 为什么不在本轮改 |
| --- | --- | --- | --- |
| Go 核心 `tracekit.Query(Dir=missing)` | 默认 `0 events, nil`；`RequireDir` 开启时返回 `tracekit: query: dir "...": no such file`（T-39 已落地） | 返回 `tracekit: query: dir "...": no such file`，或明确文档化为“空目录语义” | 默认改成错误会破坏既有“空结果”调用方；T-39 先提供加法开关并统一文件/目录报错 |
| Python `Reader(dir=missing)` | 默认 `0 events`；`require_dir=True` 时抛 `QueryError`（T-39 已落地） | 与上一条同步；显式 `files` 缺失仍抛 `FileNotFoundError` | 跨语言契约当前明确写的是“目录不存在返回空”；T-39 先提供加法开关 |
| Go `tracekit.Init` / `tracekitx.Init` 的 `Dir=<file>` | `tracekit: create segment dir "...": mkdir ...: not a directory`（T-38 已落地） | 包一层 `tracekit: create segment dir "...": ...`，直接指出是目录参数 | ~~属于核心 `ensureDir` 文案，影响面比 SDK 大~~；T-38 已按建议改为带目录参数的核心文案 |
| Python `decode_line(bad_json)` 直接调用 | `QueryError: invalid JSON: ...`，无文件/行号 | 增加可选 `source`/`line` 参数；`Reader` 已自动补 `<path>:<line>` | ~~直接调用是低层 API，先保持兼容~~；T-39 已加可选 `source`/`line_no`，默认行为不变 |
| Python `*_TRACE_LEVEL=loud` | `invalid X_TRACE_LEVEL 'loud'` | 补 `(want trace|debug|info|warn|error|fatal)`，与 Go 对齐 | ~~纯文案，可与其他 Python 配置错误一起做~~；P27 已补全 |
| `EmitError` 的 160B 截断 | 静默截断，事件本身不标记 | 增加 `trunc_error=true` 或 `Stats.Truncated` 计数 | ~~涉及 wire schema/统计口径，需单独评审~~；T-39 已加 kv 加法标记，不改线格式 |

## 6. 验证与复现

```bash
# Go SDK 定向测试
GOTOOLCHAIN=auto go test ./sdk/go/tracekitx \
  -run 'TestQueryDirIsFile|TestQueryErrorIsWrapped' -count=1 -v

# Python SDK 全量单测（本轮 59 tests，7 skipped）
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python -q

# 全仓构建/静态检查/测试
GOTOOLCHAIN=auto go build ./...
GOTOOLCHAIN=auto go vet ./...
GOTOOLCHAIN=auto go test -count=1 ./...
```

错误路径的手工复现（不依赖五项目）：

```bash
# Go：把文件当目录
cat >/tmp/p18-errors.go <<'EOF'
package main

import (
    "fmt"
    "os"
    "path/filepath"

    "medivhc/tracekit/sdk/go/tracekitx"
)

func main() {
    dir, _ := os.MkdirTemp("", "p18-")
    defer os.RemoveAll(dir)
    file := filepath.Join(dir, "tracekit-1.ndjson")
    os.WriteFile(file, []byte("{}\n"), 0o644)
    rt, _ := tracekitx.Init(tracekitx.Config{Service: "p18", Capacity: 8})
    defer rt.Close()
    _, err := rt.Query(tracekitx.QueryFilter{Dir: file})
    fmt.Println(err)
}
EOF
GOTOOLCHAIN=auto go run /tmp/p18-errors.go

# Python：文件当目录 / 配置错误
PYTHONPATH=sdk/python python3 - <<'PY'
import os, tempfile
from tracekit_embed import Config, Reader, Tracer

for cfg in (Config(capacity=-1), Config(segment_bytes=-1)):
    try:
        Tracer(cfg)
    except Exception as exc:
        print(exc)

os.environ["BADFLUSH_TRACE_FLUSH"] = "loud"
try:
    Config.from_env("BADFLUSH")
except Exception as exc:
    print(exc)
finally:
    os.environ.pop("BADFLUSH_TRACE_FLUSH", None)

with tempfile.TemporaryDirectory() as d:
    p = os.path.join(d, "tracekit-1.ndjson")
    open(p, "w").write("{}\n")
    try:
        Reader(dir=p).query()
    except Exception as exc:
        print(exc)
PY
```

## 7. 结论

- 接入方最需要的不是更多事件模板，而是**一条可验证的接入路径**：依赖固定 →
  初始化一次 → 入口建 span → 退出显式关闭 → 用目录查询验证。
- 五项目的事件覆盖已经足够；下一轮应优先处理依赖统一（P1）和 fwdstack 的
  生产接线（P0），而不是继续扩事件类别。
- SDK 错误文案应遵守“**症状 → 根因 → 下一步命令**”三件事：本轮 4 处改动
  都把“静默/底层错误”变成了可直接行动的提示；缺失目录和核心查询上下文
  留到下一轮统一。
- 新项目接入时，建议把 §4 的 28 条清单当 checklist 逐项打勾，再用
  `docs/sdk-quickstart.md` 的可运行示例做一次端到端验证。
