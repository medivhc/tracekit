# TK-P1 · 查询工具扩展与接入示例（设计）

> 分支：`p1-query-extras`　依赖：`t01-core`（核心库 + `query` 子命令）
> 范围：`tracekit stats`、`tracekit tail`、`example/` 演示服务。不改事件 schema，不引入第三方依赖。

实现落点：`scan.go`（流式 `Scan`/`DecodeLine`/`MatchEvent`/`Files`）、
`cmd/tracekit/{filters,stats,tail}.go` 与 `cmd/tracekit/cli_test.go`、
`example/demo/`。

> P2（`docs/p2-query-hardening.md`）在此基础上补充了相对时间、`--last`、
> `--kv` 操作符、`--skip-bad` 与 `tail -f` 别名。

## 1. 目标

`query` 负责“按条件取出历史事件”，P1 补齐日常排障最常用的两个动作：

| 命令 | 用途 | 机器可读输出 |
| --- | --- | --- |
| `tracekit stats` | 对 NDJSON 分段做聚合：事件数、级别分布、事件名 Top N、时间范围、截断数 | 默认表格；`--json` 输出单个 JSON 对象 |
| `tracekit tail` | 跟随分段文件增量输出新事件，自动发现轮转产生的新分段 | JSONL（每条一行，原样保留事件字段） |

设计约束沿用总览：机器可读优先、仅 stdlib、不阻塞、不做彩色排版。

## 2. 公共选择与过滤

`stats` 与 `tail` 复用 `query` 的文件选择与过滤语义，避免三套规则：

```
--dir DIR           读取 DIR 下全部 *.ndjson，按文件名排序
--file FILE         指定分段文件，可重复或逗号分隔；也接受目录
--event NAME        精确事件名或 path.Match 通配（span.* / *drop*）
--kv k=v            解码后 kv 相等匹配，可重复（全部满足）
--trace ID          十进制或 0x 十六进制
--span ID
--parent ID
--level LEVEL       最低级别 trace|debug|info|warn|error|fatal
--since TIME        RFC3339 / 日期 / Unix 秒 / Unix 纳秒
--until TIME        含上界
```

规则：

- `--dir` 与 `--file` 至少给一个；两者可同时给，去重后按文件名字典序读取。
- `--since > --until` 直接报错退出（exit 1），空过滤表示全量。
- 单个分段坏行：`query`/`stats` 报错并中止，错误带 `文件:行号`；`tail` 是长驻排障工具，坏行写 stderr 后跳过，不中断跟随。

## 3. `tracekit stats`

### 3.1 用法

```
tracekit stats --dir ./traces
tracekit stats --dir ./traces --event 'span.*' --since 2026-12-12T00:00:00Z
tracekit stats --dir ./traces --by event --top 20 --json
tracekit stats --file a.ndjson,b.ndjson --by level
```

### 3.2 输出（默认表格）

```
segments  12
events    483920
bytes     38123456
range     2026-12-12T01:00:00.123456789Z .. 2026-12-12T01:05:00.987654321Z
truncated 17
level     info=470112 warn=12004 error=1800 fatal=4
event     span.start=120000 span.end=120000 http.request=60000
```

- `range` 取匹配事件的最小/最大 `ts_ns`；无匹配时为 `-`。
- `truncated` 统计 `trunc_kv` 或 `trunc_name` 为 true 的事件数。
- `--by level|event|span|trace` 控制分组行：默认同时给 `level` 与 `event`（`event` 只列 `--top` 个，默认 10，按次数降序，同次数按名称升序）。
- `--top 0` 表示不限制。

### 3.3 输出（`--json`）

单行 JSON，便于 `jq`：

```json
{"segments":12,"events":483920,"bytes":38123456,"truncated":17,"from_ns":1765501200123456789,"to_ns":1765501500987654321,"levels":{"info":470112,"warn":12004,"error":1800,"fatal":4},"events_by_name":{"span.start":120000,"span.end":120000,"http.request":60000}}
```

- `levels` 只包含出现过的级别，不受 `--top` 限制。
- `events_by_name` 受 `--top` 限制（默认 10，`0` 为全部），按次数降序、同次数按名称升序。
- `--by span|trace` 时额外输出 `"by":"span"` 与 `"groups":{"0x...":N}`，`groups` 同样受 `--top` 限制。
- `--by none` 只影响表格输出（不打印 level/event 行）；`--json` 始终包含完整汇总。

## 4. `tracekit tail`

### 4.1 用法

```
tracekit tail --dir ./traces                 # 先输出末尾 10 条，再持续跟随
tracekit tail --dir ./traces -n 0            # 不回溯，只看新事件
tracekit tail --dir ./traces --follow=false  # 打印当前内容后退出
tracekit tail --dir ./traces --level warn --event '*drop*'
```

### 4.2 行为

- 启动时读取目录内现有分段；`-n N`（默认 10）表示先输出“全部现有分段拼接后的最后 N 条匹配事件”；`-n 0` 不回溯。
- 跟随阶段每 100ms 轮询一次（`--interval` 可调），按文件身份、`(size, offset)` 与偏移前 64 字节指纹增量读取，不重复输出。
- 自动发现轮转/新建的 `*.ndjson`：新文件从头读取（视为新事件）；同路径被 rename+recreate 替换（即使新文件更大或等大）时从偏移 0 重读并在 stderr 告警。
- 文件被截断（`size < offset`）或同一 inode 经 `copytruncate` 原地重写并回涨到旧偏移以上/等长（旧偏移前指纹变化）时从 0 重读并输出 stderr 诊断，不中断；正常追加不触发。
- 输出为原始 NDJSON 行经解析/过滤后再编码，保证过滤后仍是合法 JSONL；不改变字段。
- `SIGINT`/`SIGTERM` 优雅退出，exit 0。
- 过滤条件与 `stats`/`query` 一致；`--since` 在 tail 中表示“只输出该时间之后的事件”，`--until` 到点后自然过滤掉后续事件。

## 5. 需要核心库暴露的最小流式接口

`cmd/tracekit` 是独立 `main` 包，无法访问 `tracekit` 内部 `wireEvent`/`match`。P1 计划新增（只加不改，放在 `scan.go`）：

```go
// Scan 按过滤条件流式回调事件，回调返回非 nil 即停止。
func Scan(f QueryFilter, fn func(Event) error) error

// DecodeLine 解析一条 NDJSON 事件行。
func DecodeLine(line []byte) (Event, error)

// MatchEvent 判断事件是否满足过滤条件。
func MatchEvent(f QueryFilter, ev Event) bool

// Files 返回过滤条件对应的分段文件列表（去重、排序）。
func Files(f QueryFilter) ([]string, error)
```

`Query` 可改为基于 `Scan` 的薄封装，行为不变。这样 `stats`/`tail` 不必复制解析逻辑。

## 6. `example/` 演示服务

`example/demo`：stdlib `net/http` 小服务，展示“接入一行 Init + 关键路径 Emit/Span”。

```
go run ./example/demo -addr :8080 -dir ./traces
curl -s localhost:8080/job?id=42
curl -s localhost:8080/healthz
```

- 每个 `/job` 请求开启 root span，内部 stage（load/compute/save）用父子 span，记录耗时与错误路径。
- `/panic` 演示 error/fatal 事件（recover 后返回 500）。
- 退出时 `tracekit.Close()`，保证 ring 落盘。
- 配套 `example/demo/README.md` 给出 `stats`/`tail`/`query` 联调命令。
- `example/demo/seed` 可离线生成一份可复现、带真实感的 NDJSON（含 4xx/5xx、
  queue.drop、慢调用），方便不启服务直接练习查询；详见
  [docs/t08-onboarding.md](t08-onboarding.md)。
- `example` 不引入新依赖，不注册全局副作用；`go build ./...` 必须包含它。

## 7. 验收

1. `go build ./... && go vet ./... && go test ./...` 通过。
2. `stats` 对同一目录与 `query --limit 0 | wc -l` 的事件数一致。
3. `tail --follow=false` 输出与 `query` 对同一过滤条件的结果一致（顺序一致）。
4. `tail` 跟随写入：追加 N 行后 500ms 内可见；轮转新文件可见。
5. 示例服务可启动、产生 ≥3 类事件、Ctrl-C 后分段文件完整可查询。
