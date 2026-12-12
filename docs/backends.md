# 存储后端（Backend / Sink）

> 状态：v0.2 之后的 T-10 迭代。默认行为与 v0.2.0 完全一致：`Config.Dir`
> 非空时写 NDJSON 分段；新增的是可替换存储目标的抽象。

tracekit 的写入路径分成两段：

1. **热路径**：`Emit` 只把事件复制进定长 ring，不碰磁盘、不分配；
2. **drain 路径**：后台 writer 把 ring 中的事件编码成一行 NDJSON，再交给
   [`Sink`](../backend.go) 落盘。

`Sink` 是存储目标，`Backend` 是它的工厂。默认的 `NDJSONBackend` 把行写入
按大小轮转的 `tracekit-<startNS>-<seq>.ndjson` 分段；自定义 Backend 可以把
同一批行送到对象存储、消息队列、审计文件或测试用的内存缓冲。

## 1. 接口契约

```go
type Backend interface {
    Open(cfg BackendConfig) (Sink, error)
}

type Sink interface {
    WriteLine(line []byte) error
    Flush() error
    Close() error
}

type BackendConfig struct {
    Dir          string // 调用方配置的输出目录，可为空
    SegmentBytes int64  // 已填默认值的轮转阈值
    StartNS      int64  // tracer 启动时间（Unix 纳秒）
}
```

实现 Sink 时必须遵守：

- **串行调用**：`WriteLine`、`Flush`、`Close` 由 tracekit 的 `flushMu`
  串行化，后台 writer 与调用方不会同时进入；Sink 内部不需要加锁。
- **不保留切片**：`line` 是 tracekit 复用的缓冲区，返回后会被覆盖。需要
  异步发送时必须自行 `append([]byte(nil), line...)`。
- **不阻塞热路径**：`WriteLine` 在后台 goroutine 中执行；即使它很慢，
  `Emit` 也不会等待，ring 满后按既有策略丢弃并计入 `Stats.Dropped`。
- **错误只影响统计**：`WriteLine` 返回错误时，tracekit 增加
  `Stats.WriteErrors`、记录 `LastError()`，然后继续处理下一条；不会 panic，
  也不会回滚 ring 读指针。
- **幂等关闭**：`Close` 只会在 tracer 关闭时调用一次；tracer 自身的
  `Close` 是幂等的。

`Backend.Open` 在 `Init` 时调用一次。返回错误会让 `Init` 失败，并且不会替换
进程默认 tracer。

## 2. 配置与优先级

```go
tr, err := tracekit.Init(tracekit.Config{
    Dir:     "./traces",          // 默认 NDJSON 后端使用
    Backend: tracekit.NDJSONBackend{},
})
```

| `Config.Dir` | `Config.Backend` | 结果 |
| --- | --- | --- |
| 空 | `nil` | 仅内存，`Snapshot`/`Stats` 可用，不写盘 |
| 非空 | `nil` | 使用 `NDJSONBackend`（v0.2+ 的默认行为） |
| 任意 | 自定义 | 使用自定义 Backend；`Dir` 原样放进 `BackendConfig` |

`Stats.Persist` 表示“打开了 Sink”，对自定义 Backend 同样为 `true`。
`Stats.Segments` 只在 Sink 实现可选接口 `SinkStatser` 时才有值：

```go
type SinkStats struct{ Segments uint64 }

type SinkStatser interface {
    SinkStats() SinkStats
}
```

## 3. 自定义 Backend 示例

下面的 Backend 把 NDJSON 行写到任意 `io.Writer`（例如审计管道、标准输出或
带压缩的 writer）。它不轮转，所以不实现 `SinkStatser`，`Stats.Segments`
保持 0。

```go
package main

import (
    "io"
    "os"

    "medivhc/tracekit"
)

type streamBackend struct{ w io.Writer }

func (b streamBackend) Open(tracekit.BackendConfig) (tracekit.Sink, error) {
    return &streamSink{w: b.w}, nil
}

type streamSink struct{ w io.Writer }

func (s *streamSink) WriteLine(line []byte) error {
    _, err := s.w.Write(line) // line 在本调用内有效
    return err
}

func (s *streamSink) Flush() error {
    if f, ok := s.w.(interface{ Flush() error }); ok {
        return f.Flush()
    }
    return nil
}

func (s *streamSink) Close() error { return nil }

func main() {
    _, err := tracekit.Init(tracekit.Config{
        Backend: streamBackend{w: os.Stdout},
    })
    if err != nil {
        panic(err)
    }
    defer tracekit.Close()

    tracekit.Emit(tracekit.LevelInfo, "audit.write", tracekit.Str("actor", "cli"))
}
```

如果 Backend 需要目录（对象存储的本地缓存、按天分文件等），直接使用
`cfg.Dir`；不要假设它一定非空。

## 4. 查询与读取

`Backend` 只负责写。默认 NDJSON 后端的文件可以被以下读取端直接消费：

- `tracekit query/stats/tail`；
- Python `tracekit_embed.Reader`；
- `tracekit bridge sync` 到 SQLite。

自定义 Backend 需要提供自己的读取路径；`Tracer.Query` 仍只按
`Config.Dir`/`QueryFilter.Files` 查找 `*.ndjson`。如果自定义后端也写目录，
把同一个目录放进 `Config.Dir` 即可复用现有查询。

## 5. 回归覆盖

`backend_test.go` 用内存 Sink 验证了：

- 自定义 Backend 收到完整、可解析的 NDJSON 行（含结尾换行）；
- `BackendConfig` 传递 `Dir`/`SegmentBytes`/`StartNS`；
- `Stats.Persist`、`Written` 与可选的 `Segments`；
- `Open` 失败不会替换默认 tracer；
- `WriteLine` 失败只增加 `WriteErrors`/`LastError`，热路径继续接收事件；
- 显式 `NDJSONBackend` 仍按 `SegmentBytes` 轮转。

运行：

```bash
go test . -run 'TestCustomBackend|TestNDJSONBackend|TestExplicitNDJSON' -v
```
