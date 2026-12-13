# platoon · 10 分钟接入 tracekit

> 项目：`platoon`（Python：任务编排 / worker 池 / 验收闭环）
> 目标：pipeline 阶段、派工和验收结果可查询；默认关闭，显式开启才落盘。
> 状态：`wt-tracekit`（`625ae7d`）已合入 main；SDK 以 vendored
> `src/platoon/_vendor/tracekit_embed/` 兜底，已安装 `tracekit_embed` 时优先用安装版。
>
> 这是五份指南里唯一的 Python 项目，片段是 Python；其余四份是 Go。

## 1. 先看结论

platoon 的接入点是**一个进程级 tracer + 三个埋点封装**：

- `src/platoon/tracing.py`：`configure()` / `ensure_configured()` /
  `shutdown()` / `stage_start()` / `stage_end()` / `emit()`；
- 默认 **no-op**：没有 `PLATOON_TRACE_DIR` / `PLATOON_TRACE_PATH`，且
  `PLATOON_TRACE` 未显式开启时，不建文件、不起线程；
- `org.py` / `actions.py` / `agent.py` 在 submit / dispatch / acceptance /
  agent.turn 处埋点；
- `api.py` / `cli.py` 在进程入口调用 `configure_tracing` / `shutdown_tracing`；
- 退出时 `shutdown()` 写 `lifecycle.stop` 并 `close()`。

## 2. 加依赖

```bash
# 安装版（推荐生产）
pip install "git+https://github.com/medivhc/tracekit@v0.5.0#subdirectory=sdk/python"

# 或直接用仓库，无需安装
PYTHONPATH=/path/to/tracekit/sdk/python python3 your_service.py
```

platoon 的 vendored fallback 只在未安装时使用；生产环境建议安装版本化 SDK，
避免两份实现漂移。

## 3. 快速接入片段（可复制可跑）

```bash
PYTHONPATH=sdk/python \
  python3 example/adoption/platoon/main.py --dir ./out

# 默认关闭：不传 --dir 且不设 PLATOON_TRACE_DIR 时什么都不写
PYTHONPATH=sdk/python python3 example/adoption/platoon/main.py
```

<!-- e2e: example/adoption/platoon/main.py -->
```python
#!/usr/bin/env python3
"""10-minute adoption snippet for platoon (Python).

It mirrors ``src/platoon/tracing.py``: tracing stays off unless a directory or
``PLATOON_TRACE*`` environment variable enables it, stages are timed with
``pipeline.stage.start/end``, and dispatch/acceptance events share one trace.

    PYTHONPATH=sdk/python \
      python3 example/adoption/platoon/main.py --dir ./out
"""
from __future__ import annotations

import argparse
import os
import sys
import time
from typing import Any

from tracekit_embed import Bool, Config, Dur, Field, Float, Int, Level, Str, Tracer

_SERVICE = "platoon"
_tracer: Tracer | None = None


def configure(directory: str | None = None, service: str | None = None) -> None:
    global _tracer
    raw = os.environ.get("PLATOON_TRACE", "").strip().lower()
    env_dir = os.environ.get("PLATOON_TRACE_DIR") or os.environ.get("PLATOON_TRACE_PATH")
    if raw in {"off", "0", "false", "no", "disabled"}:
        return
    if not directory and not env_dir and raw not in {"on", "1", "true", "yes"}:
        return  # platoon's default: no file, no background thread.
    cfg = Config.from_env("PLATOON", service=service or _SERVICE)
    if directory:
        cfg.dir = str(directory)
    elif not cfg.dir:
        cfg.dir = str(env_dir or "")
    cfg.disabled = False
    _tracer = Tracer(cfg)
    emit(Level.INFO, "lifecycle.start",
         service=_tracer.service, pid=os.getpid())


def emit(level: Level, event: str, **kv: Any) -> None:
    if _tracer is None:
        return
    fields = []
    for key, value in kv.items():
        if value is None:
            continue
        if isinstance(value, Field):
            # Already typed (for example Dur(...) -> integer nanoseconds);
            # wrapping it again would stringify the Field object.
            fields.append(value)
        elif isinstance(value, bool):
            fields.append(Bool(key, value))
        elif isinstance(value, int):
            fields.append(Int(key, value))
        elif isinstance(value, float):
            fields.append(Float(key, value))
        else:
            fields.append(Str(key, str(value)))
    _tracer.emit(level, event, *fields)


def stage_start(stage: str, **kv: Any) -> float:
    emit(Level.INFO, "pipeline.stage.start", stage=stage, **kv)
    return time.perf_counter()


def stage_end(stage: str, started: float, **kv: Any) -> None:
    emit(Level.INFO, "pipeline.stage.end", stage=stage,
         dur=Dur("dur", max(0.0, time.perf_counter() - started)), **kv)


def shutdown() -> None:
    global _tracer
    tracer, _tracer = _tracer, None
    if tracer is None:
        return
    try:
        tracer.emit(Level.INFO, "lifecycle.stop", Str("service", tracer.service))
    finally:
        tracer.close()


def run(directory: str | None, service: str) -> None:
    configure(directory, service)
    try:
        started = stage_start("submit", task="login")
        emit(Level.INFO, "task.dispatch",
             task="login", source="pm", target="coder", goal_len=5)
        stage_end("submit", started, task="login")

        started = stage_start("acceptance", task="login")
        emit(Level.INFO, "acceptance.result",
             task="login", result="accepted", by="pm", rejections=0)
        emit(Level.WARN, "acceptance.result",
             task="login", result="rejected", by="pm",
             rejections=1, reason="missing_tests")
        stage_end("acceptance", started, task="login")
    finally:
        shutdown()


def main() -> int:
    parser = argparse.ArgumentParser(description="platoon tracekit adoption snippet")
    parser.add_argument("--dir", default=None,
                        help="NDJSON segment directory (default: PLATOON_TRACE_DIR or off)")
    parser.add_argument("--service", default=_SERVICE, help="trace service name")
    args = parser.parse_args()
    run(args.dir, args.service)
    print("platoon: wrote NDJSON to %s" % (args.dir or os.environ.get("PLATOON_TRACE_DIR", "<disabled>")))
    return 0


if __name__ == "__main__":
    sys.exit(main())
```

这个程序就是 `example/adoption/platoon/main.py`，CI 会逐字比对并用 Python SDK
实际运行，再用 Go 的 `tracekit.Query` 读取 NDJSON。

## 4. 在项目中的落点

| 片段 | platoon 真实文件 | 说明 |
| --- | --- | --- |
| `configure()` / `Config.from_env("PLATOON", ...)` | `src/platoon/tracing.py` | 默认关闭，目录显式开启 |
| `pipeline.stage.start/end` | `tracing.stage_start/stage_end` | submit/dispatch/acceptance/agent.turn |
| `task.dispatch` | `src/platoon/org.py`、`actions.py` | task/parent/source/target/goal_len |
| `acceptance.result` | `src/platoon/agent.py` | accepted/rejected，rejected 为 warn |
| `lifecycle.start/stop` | `tracing.configure/shutdown` | service/version/pid |
| `shutdown()` | `src/platoon/api.py`、`cli.py` | 幂等，退出时 flush |

## 5. 配置与默认值

| 变量 | 默认 | 含义 |
| --- | --- | --- |
| `PLATOON_TRACE_DIR` | 关闭 | 分段目录；设置即开启 |
| `PLATOON_TRACE_PATH` | — | NDJSON 路径（取父目录），与 `_DIR` 二选一 |
| `PLATOON_TRACE` | — | `on/1/true/yes` 开启（未给目录时写 `<record-dir>/trace/`）；`off/0/false/no/disabled` 关闭 |
| `PLATOON_TRACE_LEVEL` | `info` | `trace/debug/info/warn/error/fatal` |
| `PLATOON_TRACE_CAPACITY` | SDK 默认 | ring 容量 |
| `PLATOON_TRACE_SEGMENT_BYTES` | SDK 默认 | 分段阈值 |
| `PLATOON_TRACE_FLUSH` | SDK 默认 | 刷盘周期 |
| `PLATOON_TRACE_SERVICE` | `platoon` | service 名 |

代码内也可 `api.configure_tracing(directory=..., service=...)`，
退出时 `api.shutdown_tracing()`。

## 6. 事件约定

| 类别 | 事件 | 级别 | 常用 kv |
| --- | --- | --- | --- |
| 阶段 | `pipeline.stage.start` / `.end` | info | `stage`、`task`、`role`、`to`、`dur` |
| 派工 | `task.dispatch` | info | `task`、`parent`、`source`、`target`、`goal_len` |
| 验收 | `acceptance.result` | info/warn | `task`、`result`、`by`、`rejections`、`next_state`、`reason` |
| 生命周期 | `lifecycle.start` / `.stop` | info | `service`、`version`、`pid` |

规则：

- `stage` 固定为 `submit` / `dispatch` / `acceptance` / `agent.turn`；
- 被拒绝的 `acceptance.result` 用 `warn`；
- 只记录稳定标识；**不记录 goal、验收正文、完整模型输出或凭据**；
- 耗时用 `Dur("dur", seconds)`，Python SDK 会写成整数纳秒。

## 7. 运行与查询

```bash
# 生产：统一目录 <trace-root>/<project>，与总览的查询布局一致
PLATOON_TRACE_DIR=/var/log/tracekit/platoon \
PLATOON_TRACE_LEVEL=info \
platoon run org.yaml --script turns.yaml --submit "交付登录功能" --to pm

tracekit stats --dir /var/log/tracekit/platoon --by event --top 20
tracekit query --dir /var/log/tracekit/platoon --event 'pipeline.stage.*' --format text
tracekit query --dir /var/log/tracekit/platoon --event 'acceptance.result' --kv 'result=rejected'
tracekit tail  --dir /var/log/tracekit --project platoon --level warn --json
```

本地跑 §3 的片段时，把路径换成 `./out` 即可。

## 8. 验收清单

- [ ] 未设置目录时零文件、零线程（默认 no-op）；
- [ ] 开启后一次任务闭环有 `pipeline.stage.start/end`、`task.dispatch`、
      `acceptance.result`；
- [ ] 所有事件共享同一个非零 trace id，span 非零；
- [ ] rejected 验收为 warn，且带 `reason`；
- [ ] 退出时 `lifecycle.stop` 落盘，`close()` 幂等；
- [ ] `pytest tests/e2e/test_tracing.py -q` 通过。

## 9. 常见坑

1. **以为默认会写文件**：platoon 默认关闭；既不给 `--dir`、也不设
   `PLATOON_TRACE_DIR`/`PLATOON_TRACE_PATH`、也不设 `PLATOON_TRACE=on` 时没有
   任何输出（`on` 且无目录时写 `<record-dir>/trace/`）。
2. **`PLATOON_TRACE=off` 仍设置目录**：`off` 优先，目录被忽略。
3. **记录 goal 正文**：只放 `goal_len`；正文可能含敏感需求。
4. **重复 `configure()`**：只有第一次生效；测试里先 `shutdown()` 再重配。
5. **vendored 与安装版并存**：import 顺序决定用哪份；生产固定安装版。

## 10. 状态与后续

- `wt-tracekit` 已合入 main；默认关闭是刻意设计，便于渐进启用。
- 建议在生产镜像里安装版本化 `tracekit-embed`，移除 vendored fallback 的
  双实现风险。
- 新增事件时同步更新 `tests/e2e/test_tracing.py` 与本文事件表。
