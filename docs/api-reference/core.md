# 核心 Go 包 API 参考

> 包：`medivhc/tracekit` · 适用：v0.4.x（`Version = "0.4.0"`）
> 关联：[API 参考总览](../api-reference.md)、[设计文档](../DESIGN.md)、
> [存储后端](../backends.md)、[线格式契约](../sdk-wire-contract.md)

核心包负责 ring buffer、span、NDJSON 落盘和只读查询。服务端通常直接用
[Go embed SDK](go-sdk.md)；需要自定义存储后端、做只读查询或只依赖核心包时
使用本页的公开面。

## 1. 生命周期与包级入口

| 符号 | 签名 | 说明 |
| --- | --- | --- |
| `Version` | `const Version = "0.4.0"` | 模块版本，与事件 schema `v` 无关 |
| `Init` | `func Init(Config) (*Tracer, error)` | 创建 tracer 并安装为进程默认；再次 Init 替换默认指针，旧 tracer 由调用方关闭 |
| `Default` | `func Default() *Tracer` | 返回最后一次 Init 的 tracer；未初始化时为 `nil` |
| `Close` | `func Close() error` | 关闭进程默认 tracer |
| `ErrClosed` | `var ErrClosed = errors.New("tracekit: closed")` | 关闭后 `Flush` 返回的哨兵错误 |

`Config` 的零值可用：64k ring、仅内存。

| 字段 | 类型 | 默认 | 说明 |
| --- | --- | --- | --- |
| `Capacity` | `int` | `65536` | ring 容量，向上取整到 2 的幂；负值报错 |
| `Dir` | `string` | `""` | 非空时启用默认 NDJSON 后端 |
| `Backend` | `Backend` | `nil` | 自定义存储后端；nil 且 `Dir` 为空时仅内存 |
| `SegmentBytes` | `int64` | `8 MiB` | 分段滚动阈值，同时传给后端 |
| `FlushInterval` | `time.Duration` | `100ms` | 后台 drain/flush 周期 |
| `MinLevel` | `Level` | `LevelTrace` | 低于该级别的事件不进入 ring |

包级快捷方式使用进程默认 tracer：`Emit`、`EmitSpan`、`Snapshot`、`Flush`、
`Close`、`Stats`/`DefaultStats`、`Query`、`StartSpanContext`、
`EndSpanContext`。`Init` 之前调用 emit 是 no-op。

## 2. `*Tracer` 方法

| 方法 | 签名 | 说明 |
| --- | --- | --- |
| `Emit` | `(Level, string, ...Field)` | 写普通事件；并发安全、不阻塞 |
| `EmitSpan` | `(Span, Level, string, ...Field)` | 写到显式 span；零 span 写入零 id，不自动建根 |
| `StartSpan` | `(parent Span, name string) Span` | 创建 span 并写 `span.start` |
| `StartSpanContext` | `(ctx context.Context, name string) (context.Context, Span)` | 创建子 span 并把 span 放进 context |
| `End` | `(Span)` | 写 `span.end` 和耗时 |
| `EndSpanContext` | `(ctx context.Context)` | 结束 context 中的 span |
| `NewSpan` | `(parent Span) Span` | 只创建 span，不写事件；零 parent 开新 trace |
| `Snapshot` | `() []Event` | ring 当前内容，最旧在前；不阻塞 |
| `Flush` | `() error` | 同步 drain 并 flush；无落盘时 no-op，关闭后返回 `ErrClosed` |
| `Close` | `() error` | 停止 writer、drain、关闭 sink；幂等 |
| `Stats` | `() Stats` | 计数器快照 |
| `LastError` | `() error` | 最近一次 sink 写/flush 错误 |
| `Query` | `(QueryFilter) ([]Event, error)` | 默认查询本 tracer 的分段目录 |

`StartSpanContext`/`SpanFromContext` 是跨包传递 span 的方式：把返回的 context
传给下游，下游继续 `StartSpanContext` 或用 `SpanFromContext` 读取。`nil` ctx
会按 `context.Background()` 处理。

## 3. 字段与值类型

字段构造器全部返回 `Field`，热路径不分配、不含 `interface{}`：

| 构造器 | 签名 | wire 类型 |
| --- | --- | --- |
| `Str` | `func Str(key, value string) Field` | string |
| `Int` | `func Int(key string, value int64) Field` | number(int) |
| `Uint` | `func Uint(key string, value uint64) Field` | number(int) |
| `Bool` | `func Bool(key string, value bool) Field` | bool |
| `Float` | `func Float(key string, value float64) Field` | number(float) |
| `Dur` | `func Dur(key string, value time.Duration) Field` | number(int)，纳秒 |

| 类型 | 关键字段/常量 |
| --- | --- |
| `Level` | `LevelTrace`、`LevelDebug`、`LevelInfo`、`LevelWarn`、`LevelError`、`LevelFatal`；`String()` 返回小写 wire 名 |
| `ParseLevel` | `func ParseLevel(string) (Level, bool)`；接受 wire 名及 `warning`/`err`/`critical`/`crit` 别名 |
| `Span` | `TraceID`、`ID`、`ParentID`、`StartNS`；`IsZero()` |
| `SpanFromContext` | `func SpanFromContext(context.Context) (Span, bool)` |
| `Event` | `Version`、`Time`、`TimeNS`、`Level`、`TraceID`、`SpanID`、`ParentID`、`Name`、`KV`、`Truncated`；`MarshalJSON()` |
| `Stats` | `Capacity`、`Emitted`、`Dropped`、`Truncated`、`Written`、`WriteErrors`、`Rejected`、`RingLen`、`Segments`、`Persist`、`Closed` |
| `FieldKind` | `KindString`、`KindInt`、`KindUint`、`KindBool`、`KindFloat`、`KindDuration` |

## 4. 查询 API

`QueryFilter` 全字段可选；空过滤器返回所有选中事件：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `Files` | `[]string` | 显式文件或目录；目录展开为 `*.ndjson` |
| `Dir` | `string` | 读该目录下所有 `*.ndjson`，按文件名排序 |
| `Trace` / `Span` / `Parent` | `*uint64` | id 精确匹配 |
| `Event` | `string` | 精确事件名或 `path.Match` glob |
| `KV` | `[]KVFilter` | 全部条件 AND |
| `Since` / `Until` | `time.Time` | 闭区间；零值表示不限 |
| `MinLevel` | `*Level` | 最低级别（含） |
| `Levels` | `[]Level` | 精确级别集合；与 `MinLevel` 取交集 |
| `Limit` | `int` | 命中上限，跨文件累计；`0` 表示不限 |
| `SkipBad` | `bool` | 跳过坏行而不是整次查询失败 |
| `RequireDir` | `bool` | `Dir` 非空且不存在时报错；零值保持“缺失目录 = 空结果” |

`KVFilter{Key, Value, Op}` 的 `Op` 支持：

| `Op` | 语义 |
| --- | --- |
| `""` / `"="` / `"=="` | 字符串精确相等 |
| `"!="` | 不相等；字段缺失也算满足 |
| `"~"` / `"!~"` | 子串包含/不包含；缺失字段满足 `!~` |
| `">"` / `">="` / `"<"` / `"<="` | 数值或 Go duration 比较；非数值不匹配 |
| `"exists"` | 字段存在 |
| `"!exists"` | 字段不存在 |

| 函数 | 签名 | 说明 |
| --- | --- | --- |
| `Query` | `func Query(QueryFilter) ([]Event, error)` | 返回全部匹配事件，文件顺序 |
| `Scan` | `func Scan(QueryFilter, func(Event) error) error` | 流式读取；回调返回错误即停止 |
| `Files` | `func Files(QueryFilter) ([]string, error)` | 选择、去重并排序分段 |
| `MatchEvent` | `func MatchEvent(QueryFilter, Event) bool` | 单事件过滤，语义与 Query 一致 |
| `DecodeLine` | `func DecodeLine([]byte) (Event, error)` | 解码一行 NDJSON |
| `DecodeLineAt` | `func DecodeLineAt([]byte, source string, lineNo int) (Event, error)` | 解码一行并把错误前缀为 `source:lineNo` |
| `ParseID` | `func ParseID(string) (uint64, error)` | 十进制或 `0x` 十六进制 id |
| `ParseTime` | `func ParseTime(string) (time.Time, error)` | RFC3339、日期、Unix 秒/纳秒 |

## 5. 存储后端

| 符号 | 签名/字段 | 说明 |
| --- | --- | --- |
| `Backend` | `Open(BackendConfig) (Sink, error)` | 后端工厂；每次 Init 调用一次 |
| `BackendConfig` | `Dir`、`SegmentBytes`、`StartNS` | Init 时派生，Open 后不得保留 |
| `Sink` | `WriteLine([]byte) error`、`Flush() error`、`Close() error` | 单 writer 串行调用；`WriteLine` 收到含换行的完整行，切片会被复用 |
| `NDJSONBackend` | `struct{}` | 默认后端，写时间戳分段 |
| `SinkStatser` | `SinkStats() SinkStats` | 可选接口，暴露 `Segments` |
| `SinkStats` | `Segments uint64` | 后端计数器 |

自定义后端的最小实现与测试约束见 [存储后端 Backend/Sink](../backends.md)。

## 6. 生命周期与错误语义

- ring 满时丢最旧并累计 `Stats.Dropped`；emit 永不阻塞、不返回错误。
- `Close` 幂等；关闭后 emit 只增加 `Stats.Rejected`，不 panic。
- `Flush` 在 `Close` 后返回 `ErrClosed`；`Snapshot`/`Query`/`Stats`/`LastError`
  关闭后仍可读。
- `Query` 未提供 `Dir`/`Files` 时返回空结果；空目录同样是合法的“暂无数据”。
  缺失的 `Dir` 默认也按空结果处理；设置 `QueryFilter.RequireDir` 后可改为
  返回 `tracekit: query: dir "...": no such file`。`Dir` 指向文件始终报错，
  并提示改用 `Files`。
- 单行上限 8 MiB；`SkipBad` 只跳过坏行，不掩盖 I/O 错误。
- `Init` 拒绝负的 `Capacity`/`SegmentBytes`/`FlushInterval`；`SegmentBytes` 和
  `FlushInterval` 为零时使用默认值。

## 7. 验证

```bash
go test . -count=1
go test . -run 'TestEmit|TestQuery|TestSpan|TestContract' -v
go vet ./...
```
