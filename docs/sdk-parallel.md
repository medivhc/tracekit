# 并行接入示例：Go worker pool 与 Python 线程池（T-42）

> 日期：2026-12-14
> 基线：`origin/main@5d1151c`（`t41-par-sdk` 已合入）
> 范围：`t42-sdk-iter`
> 相关页面：[SDK 接入 5 步](sdk-quickstart.md)、
> [T-41 双 SDK 稳定性 sweep 与错误截断](t41-sdk-sweep.md)、
> [T-04 SDK 健壮性](t04-sdk-robust.md)、
> [Go 使用指南](sdk/go.md)、[Python 使用指南](sdk/python.md)

T-42 不新增 wire 字段，也不改变 `v:1`。它把 **一个进程共用一份 tracer、多个
goroutine/线程并发写入** 的接入方式固定成可运行示例，并用 Go/Python 两套回归
测试覆盖 import、核心调用、关闭竞态与异常路径。示例源码本身也随仓库测试
执行，避免文档和代码再次漂移。

## 1. 先记住五条规则

| 规则 | 原因 |
| --- | --- |
| 每个进程只初始化一次 tracer | ring、后台 writer 和根 span 都由它持有；重复初始化会写出多份 `trace.start` |
| 在 worker pool 启动前初始化，在 pool join 后关闭 | `Close` 会 drain ring、flush 当前段并停止 writer；提前关闭会让后续 emit 变成 `Rejected` |
| 每个任务创建自己的 span | span 是值类型；任务之间共享一个“当前 span”会把父子关系写错 |
| 跨 goroutine/线程传 `context`/`ctx`，不要只传 span | Go 用 `Start`/`EmitContext`/`EndContext`；Python 用 contextvars 的 `tracer.span` |
| 关闭只调用一次，重复调用安全 | Go/Python 的 `Close`/`close` 都是幂等的；但不要在每个任务结束时关闭共享 tracer |

ring 满时的行为是**丢最旧、不阻塞、可观测**：`Dropped` 增加，业务写入不会
被卡住。容量应覆盖一个 flush 周期的并发突发；需要严格不丢时，优先调大
`Capacity` 或降低 flush 间隔，而不是在热路径加锁。

## 2. Go：一个 Runtime + worker pool

完整可运行版本在 [`example/sdk-workers/main.go`](../example/sdk-workers/main.go)，
它还演示 ring 满和关闭后拒绝。下面是最小接入骨架：

```go
package main

import (
    "context"
    "log"
    "sync"

    "medivhc/tracekit/sdk/go/tracekitx"
)

func main() {
    rt, err := tracekitx.Init(tracekitx.Config{
        Dir:      "./out",
        Capacity: 1 << 16,
        Service:  "worker-pool",
    })
    if err != nil {
        log.Fatal(err) // errors.Is(err, tracekitx.ErrInvalidConfig)
    }
    defer rt.Close()

    var wg sync.WaitGroup
    for worker := 0; worker < 8; worker++ {
        wg.Add(1)
        go func(worker int) {
            defer wg.Done()
            for job := 0; job < 100; job++ {
                ctx, _ := rt.Start(context.Background(), "job.handle")
                rt.EmitContext(ctx, tracekitx.LevelInfo, "job.start",
                    tracekitx.Int("worker", int64(worker)),
                    tracekitx.Int("job", int64(job)))
                rt.EmitContext(ctx, tracekitx.LevelInfo, "job.done",
                    tracekitx.Int("worker", int64(worker)),
                    tracekitx.Int("job", int64(job)))
                rt.EndContext(ctx)
            }
        }(worker)
    }
    wg.Wait()

    if err := rt.Close(); err != nil {
        log.Fatal(err)
    }
    st := rt.Stats()
    log.Printf("emitted=%d written=%d dropped=%d rejected=%d",
        st.Emitted, st.Written, st.Dropped, st.Rejected)
}
```

运行：

```bash
go run ./example/sdk-workers -capacity 65536 -workers 8 -events 100 -json
```

要点：

- `Start` 总是返回非 nil context；即使 tracer 已禁用/关闭，`EndContext` 也安全。
- 一个任务内的业务事件用 `EmitContext` 挂在同一个 span 上；任务之间不共享
  `Span` 变量。
- `Close` 放在 `wg.Wait()` 之后；`defer rt.Close()` 只作为异常退出兜底，重复
  调用是幂等的。
- 启动失败先看 `errors.Is(err, tracekitx.ErrInvalidConfig)`；变量名和期望范围
  会在错误里给出。

## 3. Python：一个 Tracer + ThreadPoolExecutor

完整可运行版本在
[`sdk/python/examples/threaded_workers.py`](../sdk/python/examples/threaded_workers.py)，
它同时演示 span、`stats()` 与关闭后 `rejected` 计数。最小骨架：

```python
from concurrent.futures import ThreadPoolExecutor

from tracekit_embed import Config, Dur, Int, Level, Reader, Str, Tracer


def handle_job(tracer: Tracer, worker: int, job: int) -> None:
    # contextvars 让每个线程的 span 互不干扰，不需要业务自己加锁。
    with tracer.span("job.handle") as span:
        tracer.emit_span(span, Level.INFO, "job.start",
                         Str("worker", "w%d" % worker), Int("job", job))
        tracer.emit_span(span, Level.INFO, "job.done",
                         Str("worker", "w%d" % worker), Int("job", job),
                         Dur("dur", 0.001))


tracer = Tracer(Config(dir="./out", service="worker-pool",
                       capacity=1 << 16))
try:
    with ThreadPoolExecutor(max_workers=8) as pool:
        futures = [
            pool.submit(handle_job, tracer, worker, job)
            for worker in range(8)
            for job in range(100)
        ]
        for future in futures:
            future.result()
finally:
    tracer.close()  # 只关闭一次；重复调用安全

stats = tracer.stats()
print("emitted=%d written=%d dropped=%d rejected=%d" % (
    stats.emitted, stats.written, stats.dropped, stats.rejected))
print("job.done=%d" % Reader("./out").count(event="job.done"))
```

运行：

```bash
PYTHONPATH=sdk/python python3 sdk/python/examples/threaded_workers.py --dir ./out
```

要点：

- `Tracer.emit` / `emit_span` 可从多线程调用；`with tracer.span(...)` 用
  contextvars 隔离每个线程的当前 span。
- `ThreadPoolExecutor` 的 `with` 会等待所有任务结束；再用 `finally` 关闭
  tracer，保证异常路径也会 flush。
- `close()` 先发一条 `trace.stop`，再把关闭水位打开；之后到达的 emit 只增加
  `stats().rejected`，不会抛异常。
- 读取用 `Reader`/`query`/`count`；它们只读段文件，可以在关闭后并发调用。

## 4. 计数器与错误语义

| 计数器 | Go | Python | 含义 |
| --- | --- | --- | --- |
| 接受入 ring | `Stats.Emitted` | `stats().emitted` | 被接受的 emit 次数（含 span/trace 生命周期） |
| 已写盘 | `Stats.Written` | `stats().written` | 成功交给段 writer 的行数 |
| 丢弃 | `Stats.Dropped` | `stats().dropped` | ring 覆盖最旧或槽竞争 |
| 关闭后拒绝 | `Stats.Rejected` | `stats().rejected` | 关闭水位之后到达的 emit |
| 写盘错误 | `Stats.WriteErrors` | `stats().write_errors` | sink 错误，另见 `LastError`/`last_error` |

异常路径按“启动、写入、读取、导出、关闭”分组，两个 SDK 的回归测试都覆盖
至少 8 条：

| 场景 | Go | Python |
| --- | --- | --- |
| 负容量/负段大小/负 flush | `Init` → `ErrInvalidConfig` | `Tracer(Config(...))` → `ErrInvalidConfig` |
| 环境变量级别/容量/段大小/flush 非法 | `InitFromEnv` → `ErrInvalidConfig` | `Config.from_env` → `ErrInvalidConfig` |
| 目录指向一个文件 | `Query` → “use Files” | `Tracer(Config(dir=file))` → `ErrInvalidConfig` |
| 非法 id / 时间 / 时长 | `tracekit.ParseID/ParseTime` | `parse_id/parse_time/parse_go_duration` |
| 过滤条件非法 | `QueryFilter` 扫描错误 | `Reader.query(...)` → `QueryError` |
| 未知导出格式/列 | `ExportFile` → “unknown format” | `Reader.export_file` → `ExportError` |
| 关闭后 flush | `Flush` → `ErrClosed` | `flush()` → `ErrClosed` |
| emit 级别/事件名/字段非法 | 类型/参数校验错误 | `ValueError` / `TypeError` |

T-41 的错误值预算继续生效：错误消息里回显的用户输入最多 120 个 UTF-8 字节，
超出部分以 `...` 标记；文件路径和段内容保持完整。Go 侧共享常量是
[`diag.MaxValueBytes`](../internal/diag/diag.go)（core、CLI 与 Go SDK 同用），
Python 侧是 [`MAX_ERROR_VALUE_BYTES`](../sdk/python/tracekit_embed/_errors.py)。

## 5. 回归测试与复现命令

| 覆盖 | Go | Python |
| --- | --- | --- |
| import + 初始化 | `TestT42ParallelImportAndInit` | `ParallelImportTest` |
| 并发核心调用 | `TestT42ParallelWorkerPool`、`TestT42ParallelContextPropagation` | `ParallelCoreTest.test_thread_pool_shared_tracer` 等 |
| 关闭竞态 | `TestT42ParallelCloseRace` | `ParallelCoreTest.test_concurrent_close_and_rejected_emits` |
| 异常路径（≥8） | `TestT42ExceptionPaths` | `ParallelExceptionTest` |
| 错误值上限 | `TestT42ErrorValuesAreBounded` | `ParallelExceptionTest.test_long_values_are_bounded` |

源码：

- Go：[`sdk/go/tracekitx/parallel_regression_test.go`](../sdk/go/tracekitx/parallel_regression_test.go)
- Python：[`sdk/python/tests/test_parallel_regression.py`](../sdk/python/tests/test_parallel_regression.py)

本地复现：

```bash
export PATH=/usr/local/go/bin:$PATH

# Go：普通与 race 各跑一遍
go test -count=1 ./sdk/go/tracekitx
go test -race -count=1 ./sdk/go/tracekitx

# Python：单模块与全量
PYTHONPATH=sdk/python python3 -m unittest -v \
  sdk/python/tests/test_parallel_regression.py
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python -q

# 发布门禁与稳定性 sweep
./scripts/verify-python-sdk.sh
./scripts/sdk-stability.sh --iterations 3 --count 1

# 文档站：链接、索引导航与 mkdocs 构建
./scripts/verify-docs.sh
./scripts/verify-docsite.sh
```

`./scripts/sdk-stability.sh` 每轮启动三个独立进程（Go、Go race、Python），
失败日志会写到 `--log-dir`；T-41 的 10 轮基线见
[T-41 双 SDK 稳定性 sweep](t41-sdk-sweep.md)。
