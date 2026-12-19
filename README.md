# tracekit

[![version](https://img.shields.io/badge/version-0.5.0-blue.svg)](https://github.com/medivhc/tracekit/releases/tag/v0.5.0)

**舰队统一高性能 trace/日志库（Go）。** 所有项目（platoon/tun-cake/agent-runtime/fwdstack/certwarden）共用的问题定位设施。

> 当前版本：**v0.5.0**（`tracekit version`）。生态接入见
> [`docs/integration-guide-v2.md`](docs/integration-guide-v2.md)；
> 5 个舰队项目的 10 分钟接入指南见
> [`docs/adoption/`](docs/adoption/README.md)，变更见
> [`CHANGELOG.md`](CHANGELOG.md)，发布说明见
> [`docs/releases/v0.5.0.md`](docs/releases/v0.5.0.md)。
>
> 全部文档入口见 [`docs/index.md`](docs/index.md)；按公开面拆分的
> [`docs/api-reference.md`](docs/api-reference.md) 列出核心 Go 包、Go/Python SDK
> 与 CLI 的符号和参数，[`docs/query-examples.md`](docs/query-examples.md) 按任务
> 汇总可复制查询命令。文档站用 mkdocs 构建（先
> `pip install -r requirements-docs.txt`，再 `mkdocs serve`），Python SDK 入口见
> [`docs/python-sdk/`](docs/python-sdk/index.md)，W-T 接入包一页指南见
> [`docs/wt-adoption-kit-v2.md`](docs/wt-adoption-kit-v2.md)。

## 安装

### CLI

从 [v0.5.0 Release](https://github.com/medivhc/tracekit/releases/tag/v0.5.0)
下载对应平台的 `tracekit` 二进制和 `SHA256SUMS`，或从源码构建：

```bash
go build -o ./bin/tracekit ./cmd/tracekit
./bin/tracekit version
```

当前不能用 `go install github.com/medivhc/tracekit/cmd/tracekit@v0.5.0`：
模块声明路径是 `medivhc/tracekit`，与仓库 URL 不同。发布流水线会为
Linux/macOS/Windows（amd64/arm64）构建二进制，避免用户受本地工具链影响。

### Go 库

```go
// go.mod
require medivhc/tracekit v0.5.0
replace medivhc/tracekit => github.com/medivhc/tracekit v0.5.0
```

`replace` 是模块声明路径与仓库 URL 不一致时的标准用法；v0.5.0 的 Go SDK
（`medivhc/tracekit/sdk/go/tracekitx`）随同一 module 发布。

### Python SDK

```bash
pip install "git+https://github.com/medivhc/tracekit@v0.5.0#subdirectory=sdk/python"

# 或直接从仓库使用，无需安装
PYTHONPATH=/path/to/tracekit/sdk/python python3 your_service.py
```

维护者发版流程见 [`docs/releasing.md`](docs/releasing.md)。

### 平台支持（Linux / macOS / Windows / Android）

核心库、Go SDK 和 CLI 都是纯 Go（`CGO_ENABLED=0`），Linux、macOS、Windows
与 Android（Termux）使用同一套安装/查询语义；Release 为 Linux/macOS/Windows
的 amd64/arm64 提供二进制，CI 在 Linux/macOS/Windows 原生矩阵上运行 Go 测试
与 Python SDK/CLI 契约。平台差异（盘符/UNC 路径、Ctrl+C 与 SIGTERM、权限、
SQLite/WAL、Android 私有目录）和各平台冒烟脚本见
[`docs/PLATFORMS.md`](docs/PLATFORMS.md)。

```bash
# Linux / macOS
./scripts/macos-smoke.sh --skip-bench
```

```powershell
# Windows
.\scripts\windows-smoke.ps1
```

```bash
# Android / Termux
scripts/termux-smoke.sh
```

## 快速上手（3 步）

目标：不写代码、不启服务，5 分钟内走完 build → capture → query 的排障闭环。

### 第 1 步：构建 CLI

```bash
go build -o ./bin/tracekit ./cmd/tracekit
./bin/tracekit version
```

### 第 2 步：采集一份演示数据

`example/demo/seed` 生成可复现、带真实感的 NDJSON：每个请求一条 trace，覆盖
HTTP、cache、DB、外部调用与队列；包含慢调用、4xx/5xx、`queue.drop` 等错误
路径，默认分布在最近 15 分钟并按 256 KiB 滚动分段。

```bash
go run ./example/demo/seed -dir ./traces -events 2000
```

也可以启动真实 demo 服务，用 curl 触发请求：

```bash
go run ./example/demo -addr :8080 -dir ./traces

# 另一个终端
curl -s 'localhost:8080/job?id=42'
curl -s 'localhost:8080/job?id=43&fail=1'
```

### 第 3 步：查询

```bash
# 最近 30 分钟的 warn/error，人类可读
./bin/tracekit query --dir ./traces --last 30m --level warn --format text

# 5xx 请求；默认输出 NDJSON，可继续接 jq
./bin/tracekit query --dir ./traces --event 'http.request.done' --kv 'status>=500'

# 按事件汇总 / 实时跟随
./bin/tracekit stats --dir ./traces --by event --top 10
./bin/tracekit tail  --dir ./traces -n 0 --level warn
```

完整参数见 `./bin/tracekit query --help`，过滤语法见下方「查询 CLI」小节；更多
可运行示例见 [`example/demo/README.md`](example/demo/README.md)，生成器设计与
测试见 [`docs/t08-onboarding.md`](docs/t08-onboarding.md)。`./traces/` 已在
`.gitignore` 中，不会误提交。

## 设计原则

1. **机器可读，不为人读优化**：事件是紧凑结构（单行 JSON/二进制流），检索靠 jq/脚本/查询工具，不排版、不加颜色
2. **热路径零分配、非阻塞**：emit 路径禁 map/interface 装箱；ring buffer + 后台落盘，写满按策略丢最旧并计数，绝不阻塞业务 goroutine
3. **两级缓存**：热路径内存 ring（默认 64k 事件）常驻可查；落盘 NDJSON 分段文件可回放
4. **事件模型**：`{ts, level, span, event, kv}`；span 支持嵌套（跨包父子 span id），kv 紧凑编码
5. **查询**：`tracekit query --file --span --event --kv k=v --since --until`；导出 JSONL
6. **核心零依赖**：库与 SDK 仅 stdlib；可选 SQLite 历史桥使用纯 Go 驱动（无 cgo），见 [docs/p5-bridge.md](docs/p5-bridge.md)

## 架构

```text
业务代码（Go: tracekitx / Python: tracekit_embed）
  │  Emit / EmitSpan / EmitContext       热路径：零分配、不阻塞
  ▼
内存 ring（有界，默认 65,536 事件）  ──►  Snapshot / Query（进程内可查）
  │  后台 writer（默认 100ms；单段 8 MiB 轮转）
  ▼
存储 Sink（默认 NDJSONBackend，可替换；见 docs/backends.md）
  ├── *.ndjson 分段（schema v1）             默认落盘格式
  ├── tracekit query / stats / tail          命令行排障
  ├── Python Reader（scan/query/aggregate）   程序化读取
  └── tracekit bridge sync → SQLite          历史/离线查询
```

| 层 | 入口 | 职责 |
| --- | --- | --- |
| 采集 | `sdk/go/tracekitx`、`sdk/python/tracekit_embed` | 进程根 span、业务事件、HTTP 中间件；Go/Python 写同一 wire format |
| 缓冲 | 核心 `tracekit` ring | 有界队列，满了丢最旧并计数；`Emit` 不等待磁盘 |
| 落盘 | 后台 writer → `Sink` | 按 `FlushInterval` drain；默认 `NDJSONBackend` 按 `SegmentBytes` 轮转，失败计入 `Stats.WriteErrors`；可用 `Config.Backend` 替换存储目标 |
| 查询 | `cmd/tracekit`、Python `Reader`、`bridge` | 同一过滤/聚合语义；`bridge` 把 NDJSON 同步到 SQLite |

热路径只写 ring；落盘与查询都在后台或独立进程，因此 `Emit` 的延迟不随磁盘 I/O 抖动。
默认 NDJSON 后端之外，存储目标通过 `tracekit.Backend`/`Sink` 插拔，契约见
[docs/backends.md](docs/backends.md)。
Go 与 Python 的示例共用 [`testdata/quickstart-events.json`](testdata/quickstart-events.json)
和 `./scripts/verify-quickstart.sh` 校验，CLI 是同一份事件的第三个消费端。

## 库接入最小示例

```go
tk, err := tracekit.Init(tracekit.Config{
    Capacity: 65536,
    Dir:      "/var/log/tracekit", // 空 = 仅内存
    MinLevel: tracekit.LevelInfo,
})
if err != nil { panic(err) }
defer tk.Close()

ctx := context.Background()
ctx, span := tk.StartSpanContext(ctx, "queue.enqueue")
defer tk.EndSpanContext(ctx)

tk.EmitSpan(span, tracekit.LevelInfo, "queue.enqueue",
    tracekit.Str("queue", "inbound"),
    tracekit.Int("len", 42),
)
```

包级默认实例：`tracekit.Init(...)` 后可直接 `tracekit.Emit(...)` / `tracekit.StartSpanContext(...)`。

## 接入自己的服务（三步）

### 第一步：进程启动时初始化一次

```go
tk, err := tracekit.Init(tracekit.Config{
    Capacity:      65536,                    // ring 事件数，默认 64k
    Dir:           "/var/log/tracekit",      // 空 = 仅内存
    SegmentBytes:  8 << 20,                  // 单段约 8 MiB
    FlushInterval: 100 * time.Millisecond,   // 后台落盘周期
    MinLevel:      tracekit.LevelInfo,       // 低于 info 的不进 ring
})
if err != nil {
    return err
}
defer tk.Close() // 停后台、drain ring、flush、关段
```

- 每个进程只初始化一次；包级函数会使用最近一次 `Init` 的默认实例。
- 测试或库代码可用 `tracekit.Default()` 显式传 tracer，避免依赖全局状态。
- `Dir` 为空时仍可用 `Snapshot()` 查内存 ring，只是不落盘。

### 第二步：在模块边界埋三类以上关键事件

```go
// 普通事件：入队
tk.Emit(tracekit.LevelInfo, "queue.enqueue",
    tracekit.Str("queue", "inbound"),
    tracekit.Int("len", 42),
)

// 请求级 span：跨包传 ctx 或 Span 值
ctx, span := tk.StartSpanContext(ctx, "handle.request")
defer tk.EndSpanContext(ctx)

// 挂到 span 上的外部调用耗时
start := time.Now()
if err := callUpstream(ctx); err != nil {
    tk.EmitSpan(span, tracekit.LevelError, "ext.call",
        tracekit.Str("target", "upstream"),
        tracekit.Dur("dur", time.Since(start)),
        tracekit.Str("err", "upstream_unavailable"),
    )
}
```

最低要求（每个项目至少三类）：**模块边界（入队/出队/丢弃/重试）、错误路径、状态迁移或外部调用耗时**。
`tun-cake` 等包处理热路径必须使用定长 `Field` 构造器，不要拼字符串、不要 `fmt.Sprintf`。

### 第三步：CI 与线上排障闭环

```bash
# 项目 CI
go vet ./...
go test ./...

# 事件覆盖 smoke test：触发一次关键路径，断言 Snapshot 中出现预期事件
go test -run TraceSmoke ./...

# 线上排障
tracekit query --dir /var/log/tracekit --event 'queue.*' --level warn --since 2026-12-12T00:00:00Z
tracekit stats --dir /var/log/tracekit --by event --top 20
tracekit tail  --dir /var/log/tracekit -n 0 --level error
```

## 接入 SDK（多语言）

推荐服务通过 SDK 接入，而不是直接调底层 API：

| SDK | 路径 | 用法 |
| --- | --- | --- |
| Go | [`sdk/go/tracekitx`](sdk/go/tracekitx) | `tracekitx.InitFromEnv("MYAPP", "myapp")`，带根 span、上下文、HTTP 中间件 |
| Python | [`sdk/python`](sdk/python) | `new("myapp", "./out")` / `Tracer(Config.from_env("MYAPP"))`；`Reader` 读取/过滤/聚合 |

最小 Go 接入（服务名 + 输出目录两参数）：

```go
rt, err := tracekitx.New("myapp", "./out")
if err != nil { return err }
defer rt.Close()

rt.Info("queue.enqueue", tracekitx.Str("queue", "inbound"), tracekitx.Int("len", 42))
rt.Warn("queue.retry", tracekitx.Int("attempt", 1))
```

需要环境变量或细调时用 `InitFromEnv` / `Init`：

```go
rt, err := tracekitx.InitFromEnv("MYAPP", "myapp")
if err != nil { log.Fatal(err) }
defer rt.Close()
srv := &http.Server{Addr: ":8080", Handler: rt.Middleware(mux)}
```

```python
tracer = Tracer(Config.from_env("MYAPP", service="myapp"))
with tracer.span("job.run"):
    tracer.emit(Level.INFO, "job.done", Dur("dur", 0.012))
tracer.close()
```

两个 SDK 写出完全相同的 NDJSON；跨语言契约由 `TestPythonSDKInterop` 与
`TestPythonReadSDKInterop`（Go 写 → Python 读）双向验证。

Python 侧还能直接读取分段，过滤/聚合语义与 CLI 对齐：

```python
from tracekit_embed import Reader, agg_results_to_csv

reader = Reader("./out")
for ev in reader.scan(event="queue.*", kv="len>=64", min_level="warn"):
    print(ev.ts_ns, ev.name, ev.kv)
print(reader.aggregate(mode="p95", field="dur", event="http.*").to_dict())
print(reader.aggregate_groups(mode="count", group_by="level", top=3))
print(agg_results_to_csv(reader.aggregate_groups(
    mode="sum", field="bytes", group_by="event")))
```

可直接运行的示例：

| 示例 | 演示 |
| --- | --- |
| [`example/sdk-minimal`](example/sdk-minimal) | 最小生命周期与业务事件 |
| [`example/sdk-http`](example/sdk-http) | HTTP 中间件 + context span + 错误路径 |
| [`example/sdk-workers`](example/sdk-workers) | 多 goroutine 写入 + ring 满 + 关闭后拒绝 |
| [`example/sdk-errors`](example/sdk-errors) | 错误语义可运行示例：配置/关闭/查询错误判定 |
| [`example/fleet-integration`](example/fleet-integration) | fwdstack 数据面 + certwarden 控制面真实模板 |
| [`example/ecosystem`](example/ecosystem) | Go gateway + Python worker 双语言 schema/版本/查询闭环 |
| [`example/adoption`](example/adoption) | 5 个舰队项目的 10 分钟可复制片段（4 Go + 1 Python） |
| [`sdk/python/examples/read_events.py`](sdk/python/examples/read_events.py) | Python 读 SDK 查询目录，jsonl/logfmt/agg |
| [`sdk/python/examples/query_demo.py`](sdk/python/examples/query_demo.py) | 写后读、过滤、聚合、trace 关联闭环 |
| [`sdk/python/examples/query_recipes.py`](sdk/python/examples/query_recipes.py) | Python 查询配方：glob/kv/level/limit/trace/scan |
| [`sdk/python/examples/aggregate_report.py`](sdk/python/examples/aggregate_report.py) | Python 分组聚合报表与 CSV 导出 |
| [`sdk/python/examples/trace_timeline.py`](sdk/python/examples/trace_timeline.py) | Python 单 trace 层级时间线 |
| [`example/sdk-quickstart`](example/sdk-quickstart) | Go/Python 5 步接入示例，与 `docs/sdk-quickstart.md` 逐字一致 |
| [`example/sdk-aggregate`](example/sdk-aggregate) | Go SDK 类型化聚合示例（示例本身用 `count`/`sum`/`avg`/`p95`；完整模式为 `count`/`sum`/`avg`/`p50`/`p90`/`p95`/`p99`）：`top`、`skipped`、`-json`；与 Python 示例共用同一数据集 |
| [`example/query-agg`](example/query-agg) | 聚合/导出 quickstart：`count`、`--group-by`、CSV 与 JSON 数组；分步教程见 [`docs/aggregation-export-tutorial.md`](docs/aggregation-export-tutorial.md) |
| [`example/query-stability`](example/query-stability) | 固定数据/并列值/缺字段的输出稳定性示例：三次运行逐字节一致，stdin 与 `--dir` 等价 |

上手先看 [`docs/sdk-quickstart.md`](docs/sdk-quickstart.md)（5 步接入、五项目事件
速查、常见错误）；SDK 设计见 [`sdk/README.md`](sdk/README.md)、
[`docs/t03-sdk.md`](docs/t03-sdk.md)、
[`docs/t04-sdk-robust.md`](docs/t04-sdk-robust.md) 与
[`docs/t12-sdk.md`](docs/t12-sdk.md)；Go SDK 的 v0.5 公开面与兼容策略见
[`docs/sdk-api-v0.5.md`](docs/sdk-api-v0.5.md)，可直接复制的接入模板与错误语义
见 [`docs/sdk-integration.md`](docs/sdk-integration.md)。全部导出符号与参数见
[`docs/api-reference.md`](docs/api-reference.md)（核心包、Go/Python SDK、CLI）。
Go/Python/CLI 的版本号
统一以 [`sdk/VERSION`](sdk/VERSION) 为准，并由 `TestReleaseMetadata` 与
`test_version_sync.py` 在 CI 中校验。

## 查询 CLI

```bash
go build -o tracekit ./cmd/tracekit

# 机器/管道：默认输出 NDJSON（一行一事件）
tracekit query --dir /var/log/tracekit --event 'queue.*' --level warn
tracekit query --dir /var/log/tracekit --span 0x9f2c01ac --kv queue=inbound
tracekit query --dir /var/log/tracekit --last 10m --kv 'status>=500'

# 人类可读：固定宽度表头 + 缩进排序的 kv
tracekit query --dir /var/log/tracekit --last 10m --format text

# 表格：TIME LEVEL EVENT TRACE SPAN PARENT KV，一行一事件，方便横向扫读
tracekit query --dir /var/log/tracekit --last 10m --level warn --format table

# 单行 logfmt：一行一个 key=value，适合 grep/awk
tracekit query --dir /var/log/tracekit --last 10m --format logfmt

# 批量导出：一个 JSON 数组，或带表头的 CSV（kv 为紧凑 JSON 列）
tracekit query --dir /var/log/tracekit --last 1h --format json-array > events.json
tracekit query --dir /var/log/tracekit --last 1h --level error --format csv > errors.csv

# 聚合：count | sum | avg | p50 | p90 | p95 | p99（默认字段 dur）
tracekit query --dir /var/log/tracekit --event 'http.*' --agg p95 --agg-field dur

# 分组计数：按 level 分组，保留前 3 组
tracekit query --dir /var/log/tracekit --last 1h --agg count \
  --group-by level --top 3 --format text

# 按事件名汇总字节数，直接导出 CSV
tracekit query --dir /var/log/tracekit --agg sum --agg-field bytes \
  --group-by event --format csv > bytes-by-event.csv

# 不确定参数/过滤写法时看示例
tracekit query --help
tracekit query --examples

tracekit stats --dir /var/log/tracekit --by event --top 10
tracekit tail  --dir /var/log/tracekit -f -n 0 --level warn
tracekit tail  --dir /var/log/tracekit --project fwdstack --level warn --json
tracekit version
```

`query` 的过滤语法（多个条件为 AND）：

| 写法 | 含义 |
| --- | --- |
| `--event 'queue.*'` | 事件名/glob |
| `--kv k=v` / `k!=v` | 精确/不等（缺失字段满足 `!=`） |
| `--kv k~substr` / `k!~substr` | 子串包含/不包含 |
| `--kv k>=n` / `k<n` | 数值或时长比较（`dur>=5ms`） |
| `--kv k` / `!k` | 字段存在/不存在 |
| `--since/--until` | RFC3339、日期、Unix、相对时间（`10m`、`1h30m`） |
| `--last 10m` | 等价 `--since now-10m --until now` |
| `--agg count\|sum\|avg\|p50\|p90\|p95\|p99` | 计数，或聚合 `--agg-field`（默认 `dur`）的数值；百分位用 nearest-rank |
| `--group-by level\|event\|trace\|span\|parent\|kv:KEY` | 聚合分组维度；`--top N` 只保留前 N 组 |

`--format jsonl`（默认）保持管道友好：stdin 读入、stdout 输出都是 NDJSON，
可直接接 `jq`、`grep` 或再次喂给 `query`；`--format json-array` 输出一个 JSON
数组，适合批量导出；`--format csv` 输出 `ts,ts_ns,level,event,trace,span,parent,kv`
表头，`kv` 为紧凑 JSON，适合表格/BI；`--format text` 输出对齐表头与缩进 kv；
`--format table` 输出带表头的固定列宽表格（`TIME LEVEL EVENT TRACE SPAN PARENT
KV`），适合横向扫读；`--format logfmt` 输出单行 `key=value`，适合 `grep`/`awk`。
六种格式只改变展示，不改变筛选语义。

`--agg count|sum|avg|p50|p90|p95|p99` 不输出逐条事件，而是输出一个汇总对象（JSON/CSV/text/
table/logfmt 由 `--format` 决定）：`events` 是命中事件数，`samples` 是参与聚合的
数值数，`skipped` 是缺失或非数值字段数，`value` 是结果。`count` 与字段无关。
`p50`/`p90`/`p95`/`p99` 使用 nearest-rank（排序后取第 `ceil(p*n)` 个样本，如 p95 为 `ceil(0.95*n)`，不插值），未命中样本时 `value=0`。
`--group-by` 把聚合拆成多行（`level/event/trace/span/parent/kv:KEY`），按 value
降序、组名升序排序，`--top N` 截断；缺失字段归入 `(missing)`。

`--help` 和 `--examples` 给出可直接复制的排障命令；参数拼错会提示
`did you mean --format?`，`--dir`/`--file` 不存在会在扫描前直接报错，而不是
静默返回空结果。完整语法、5 个典型查询场景与性能提示见
[docs/query-cli-guide.md](docs/query-cli-guide.md)；分步聚合/导出教程见
[docs/aggregation-export-tutorial.md](docs/aggregation-export-tutorial.md)；
按任务组织的可复制命令见
[docs/query-examples.md](docs/query-examples.md)。

```bash
# tail -f 持续过滤（- 表示 stdin；也可写 --file -）
tail -f /var/log/tracekit/*.ndjson \
  | tracekit query - --event 'fwd.*' --kv 'len>=64' \
  | jq -c '{event, kv}'

# grep/awk 友好：每行一个匹配
tail -f /var/log/tracekit/*.ndjson \
  | tracekit query - --event 'fwd.*' --format logfmt \
  | grep 'queue=inbound'

# 解压历史日志后过滤成人类可读视图（管道最后一行可以没有换行）
zcat old.ndjson.gz | tracekit query - --since 2026-12-01 --format text
```

`-` 必须作为唯一输入源（不能和 `--dir`/其它文件混用），以保证输出顺序确定。

推荐的落盘布局是 `<trace-root>/<project>/*.ndjson`（例如
`/var/log/tracekit/fwdstack/`），这样 `tail --project` 可以直接按项目排障。

`stats` 汇总级别/事件名/时间范围（可用 `--index PATH|auto` 跳过无关分段），
`tail` 跟随分段轮转（按文件身份识别 rename+recreate 与截断，并按偏移前指纹识别 `copytruncate` 原地重写回涨）；`--project` 按项目
目录过滤，`--json` 输出带 `"project"` 归属的规范化 JSON。完整参数见
[docs/p1-query-extras.md](docs/p1-query-extras.md)、
[docs/p2-query-hardening.md](docs/p2-query-hardening.md)、
[docs/p3-query-ux.md](docs/p3-query-ux.md)、
[docs/t07-query-cli-ux.md](docs/t07-query-cli-ux.md)、
[docs/t09-query-polish.md](docs/t09-query-polish.md)、
[docs/t15-cli-ux.md](docs/t15-cli-ux.md) 与
[docs/t11-release-regression.md](docs/t11-release-regression.md)，可运行示例见
[example/demo](example/demo)。

## 历史查询：NDJSON → SQLite 桥

`tail -f` 适合实时观察；需要**跨天/跨机器保留并按索引查询历史**时，用 bridge
把 NDJSON 增量落入 SQLite（重启安全、幂等、WAL 并发读）：

```bash
# 持续跟随目录（可作为 sidecar / systemd 服务）
tracekit bridge sync --db /var/lib/tracekit/trace.db --dir /var/log/tracekit --watch

# 一次性补齐 + 查询/统计（过滤语法与 NDJSON 查询一致）
tracekit bridge sync --db /var/lib/tracekit/trace.db --dir /var/log/tracekit
tracekit bridge query --db /var/lib/tracekit/trace.db --last 2h --event 'fwd.*' --kv 'len>=64'
tracekit bridge stats --db /var/lib/tracekit/trace.db --by event --top 10
tracekit bridge info  --db /var/lib/tracekit/trace.db

# 只看新写入（首次运行从文件末尾开始）
tracekit bridge sync --db /var/lib/tracekit/trace.db --dir /var/log/tracekit --from end --watch
```

- 每个源文件记录字节偏移，偏移与事件在**同一个事务**提交；重复运行不会重复插入。
- 只消费以换行结尾的完整行；轮转出来的新分段是独立源；文件变短视为截断并重放（`tail` 还按旧偏移前指纹识别同 inode 原地重写回涨）。
- `query` 复用 NDJSON 路径的 `MatchEvent`，时间/级别/span/event/glob/kv 语义完全一致；
  `bridge query --format` 支持与 `query` 相同的六种格式（`--raw` 原样回放原始行，
  不能与显式 `--format` 同用）。
- 详细设计、schema 与限制见 [docs/p5-bridge.md](docs/p5-bridge.md)。

设计细节、事件 schema、ring 丢包口径见 [docs/DESIGN.md](docs/DESIGN.md)；
五项目接入（按 `wt-tracekit` 实测更新的事件集/配置/验收）见
[docs/integration-guide-v2.md](docs/integration-guide-v2.md)；5 个项目的
10 分钟可复制接入片段见 [docs/adoption/](docs/adoption/README.md)；
T-12 下游接入演示的交付与验证见 [docs/t12-adoption.md](docs/t12-adoption.md)；
P18 接入方常见坑与 SDK 错误文案改进见
[docs/p18-adoption-iter.md](docs/p18-adoption-iter.md)；
P7 SDK 生态迭代见 [docs/p7-ecosystem.md](docs/p7-ecosystem.md)，T-07 审计整改
回访见 [docs/integration-audit-followup.md](docs/integration-audit-followup.md)，
五项目最新覆盖巡检见 [docs/integration-audit.md](docs/integration-audit.md)；
v0.3.1 发布回归与 CLI/query 冒烟证据见
[docs/release/v031-regression.md](docs/release/v031-regression.md)；v0.3.2
发布说明与 Python 基准复核见
[docs/releases/v0.3.2.md](docs/releases/v0.3.2.md)；v0.4.0
发布说明与新增聚合能力见
[docs/releases/v0.4.0.md](docs/releases/v0.4.0.md)；v0.5.0
发布候选与索引/导出/巡检收口见
[docs/releases/v0.5.0.md](docs/releases/v0.5.0.md)；
v0.3.0 发布回归见 [docs/release/v03-regression.md](docs/release/v03-regression.md)；
v0.2.0 发布回归、bridge 长跑与 SDK/CLI 契约见
[docs/t11-release-regression.md](docs/t11-release-regression.md)；
emit/查询/Python SDK/SQLite 桥的实测数据见 [docs/benchmarks.md](docs/benchmarks.md)；
P17 固定负载集可一条命令复跑 ingest/query：`go run ./bench/iter -count 5`。
query CLI 的 10 MB/100 MB 端到端耗时与 RSS 可用
`go run ./bench/cli -count 7` 复现；SQLite 桥 `bridge query` 的同类端到端基准
（含 `--stats`、`--raw`、过滤、limit 与六种输出格式）用
`go run ./bench/cli -suite bridge -count 3` 复现；`stats --index auto` 的单段/
多段跳段对照用 `go run ./bench/cli -suite stats -count 3` 复现。

## 健壮性与关闭语义

- **多写入端**：`Emit` 对任意数量 goroutine 并发安全；序号原子领取 + 槽锁，
  不持有全局锁，不阻塞业务。
- **ring 写满**：丢最旧、不阻塞，`Stats.Dropped` 精确计数；无消费者时
  `Dropped == Emitted - Capacity`（单 writer、无槽竞争）。
- **关闭竞态**：`Close` 设置关闭水位并等待 in-flight writer，之后到达的 emit
  只增加 `Stats.Rejected`，不写 ring、不 panic；`Close` 幂等。
- **错误返回**：`Flush` 在关闭后返回 `ErrClosed`；sink 写盘错误累计到
  `Stats.WriteErrors`，可用 `LastError()` / `Flush()` 取出。
- **关闭后只读**：`Stats` / `Snapshot` / `Query` / `LastError` 仍可调用，用于
  进程退出前的最后诊断。

```go
st := rt.Stats()
slog.Info("tracekit", "emitted", st.Emitted, "dropped", st.Dropped,
    "rejected", st.Rejected, "ring", st.RingLen, "write_errors", st.WriteErrors)
if err := rt.Close(); err != nil { slog.Error("tracekit close", "err", err) }
```

## 接入约定（舰队统一）

- 每个项目 `internal/` 用 `require medivhc/tracekit v0.5.0` +
  `replace medivhc/tracekit => github.com/medivhc/tracekit v0.5.0` 引入（模块
  路径与仓库 URL 不同，不能直接 `go get` 该模块路径）
- 关键事件点：模块边界（入队/出队/丢弃/重试）、错误路径、状态迁移、外部调用耗时
- 项目 CI 必须 `go vet` + tracekit 事件覆盖 smoke test

## 常见问题 FAQ

SDK 接入（Go/Python）专属问题见
[`docs/sdk-quickstart.md` 的新用户接入 FAQ](docs/sdk-quickstart.md)。下面是
CLI/运行时通用问题。

**Q1. `query` 明明刚跑过，为什么没有结果？**

先 `tracekit stats --dir ./traces` 确认目录里有事件。常见原因：

- `--dir` 指向错目录；单个分段用 `--file`。用 `ls ./traces/*.ndjson` 核对。
- 时间窗：`--last 10m` 只查最近 10 分钟；演示数据默认分布在生成前的 15 分钟。
- `--level` 是“最低级别”，`--level warn` 不会返回 info/debug；只看 warn/error
  用 `--levels warn,error`（可重复/逗号分隔，和 `--level` 同时给出时取交集）。
- `--event` 是精确名或 glob：`http.request.done`、`http.*` 都能匹配，`request` 不能。
- 服务还在运行且未 flush：等一个 `FlushInterval`（默认 100ms），或正常退出触发
  `Close()`；实时观察用 `tail -f`。

**Q2. 事件什么时候落盘？`kill -9` 会丢多少？**

后台按 `FlushInterval` 落盘；`Close()` 会停止后台、drain ring、flush 并关段。
正常退出（Ctrl-C）不会丢已进 ring 且未超容量的事件；`kill -9` 可能丢掉最后
一次 flush 之后的数据。ring 满时按“丢最旧”策略丢弃，只在 `Stats().Dropped`
计数，不阻塞业务。

**Q3. 为什么目录里有多个 `.ndjson` 文件？**

按 `SegmentBytes` 滚动（库默认约 8 MiB，演示生成器默认 256 KiB）。`query --dir`
按文件名顺序读取全部段；分段名带纳秒时间戳，因此顺序与写入时间一致。

**Q4. 重复生成演示数据会怎样？**

生成器只创建新的 `tracekit-*.ndjson`，不会删除目录里的其它文件；重复跑会累加。
需要干净数据时用新目录（`-dir ./traces-a`），或先 `rm -rf ./traces`（仅演示
目录）。不要对生产日志目录这么做。

**Q5. `dur` 为什么是很大的整数？**

落盘保持原始纳秒整数，避免编码/解析开销。查询支持时长比较：
`--kv 'dur>=5ms'`、`--kv 'dur<1s'`；展示层原样输出数值，不改变数据。

**Q6. 多个服务/项目如何共用一个 trace 根目录？**

推荐 `<root>/<project>/*.ndjson`。`tail --project fwdstack` 只读对应子目录；
`query --dir <root>/<project>` 查单个项目，也可以重复 `--file` 合并多个目录或
文件。

**Q7. 能在管道里用吗？**

可以。默认输出 NDJSON：

```bash
tail -f /var/log/tracekit/*.ndjson \
  | tracekit query - --event 'queue.*' --kv 'len>=64' \
  | jq -c '{event, kv}'
```

`-` 必须是唯一输入源，不能同时给 `--dir`/`--file`；管道最后一行即使没有换行
也会解析。`--format text` 只改展示，不改过滤结果。

**Q8. 生产环境会不会拖慢业务？**

热路径只做定长 `Field` 拷贝 + ring 入队，不持有全局锁、不格式化、不写盘；写盘在
后台 goroutine。ring 满丢最旧并计数（`Stats().Dropped`），不会阻塞业务。定位
丢包或写错误时看 `Stats()` 与 `LastError()`。

**Q9. 时间边界包含端点吗？**

`--since/--until` 都是闭区间；`--last D` 等价于 `--since now-D --until now`。
时间支持 RFC3339(Nano)、日期、Unix 秒/纳秒和 `10m`/`1h30m`。

## 工作包

完整导航见 [docs/index.md](docs/index.md)，任务拆分见
[docs/coordinator/00-overview.md](docs/coordinator/00-overview.md) 与 issues。
SDK/CLI 的线格式与错误语义收口在
[docs/sdk-wire-contract.md](docs/sdk-wire-contract.md)；p20–p23 的迭代结果也在
该页有入口。
