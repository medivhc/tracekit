# ecosystem · Go + Python 双语言示例

一个最小但完整的“同一 trace 根目录、两种 SDK”示例：

```text
out/ecosystem/
├── gateway/   # Go tracekitx：一次 checkout 请求
└── worker/    # Python tracekit_embed：一次 job 处理
```

两个目录写出的都是 schema `v:1` 的 NDJSON，生命周期事件一致，`trace.start`
都带 `sdk` 与 `version` 字段：

```json
{"v":1,"event":"trace.start","level":"info","kv":{"sdk":"go","version":"0.2.0",...}}
{"v":1,"event":"trace.start","level":"info","kv":{"sdk":"python","version":"0.2.0",...}}
```

## 运行

```bash
# Go gateway + Python worker（会自动把 sdk/python 加入 PYTHONPATH）
go run ./example/ecosystem

# 只跑 Go 侧，不依赖 Python
go run ./example/ecosystem -no-python

# 指定输出根目录
go run ./example/ecosystem -dir /tmp/trace-ecosystem
```

输出示例：

```text
gateway  events=8   sdk=go     version=0.2.0
         db.query=1 http.request=1 http.response=1 span.end=1 span.start=2 trace.start=1 trace.stop=1
worker   events=7   sdk=python version=0.2.0
         job.claim=1 job.done=1 span.end=1 span.start=2 trace.start=1 trace.stop=1

ecosystem: wrote NDJSON under ./out/ecosystem
  tracekit query --dir ./out/ecosystem/gateway --event 'http.*' --format text
  tracekit query --dir ./out/ecosystem/worker --event 'job.*' --format text
  tracekit tail  --dir ./out/ecosystem --project worker --level info --json
```

进程根 span 只在启动时写一条 `span.start`，进程结束由 `trace.stop` 表示，
不再单独写根 span 的 `span.end`；请求/任务 span 仍然成对。因此每个项目是
`span.start=2` / `span.end=1`。

## 验证

```bash
go test ./example/ecosystem -count=1 -v
```

测试会：

1. 运行 Go gateway，再以子进程运行 `worker.py`；
2. 用 `tracekit.Query` 分别读取两个项目目录；
3. 断言关键事件、`v=1`、非零 trace/span、请求内 trace 关联；
4. 断言两个 `trace.start` 的 `sdk` 分别是 `go`/`python`，`version` 都等于
   `tracekit.Version`（即 `sdk/VERSION`）。

`worker.py` 也可以直接运行：

```bash
PYTHONPATH=sdk/python python3 example/ecosystem/worker.py --dir ./out/ecosystem/worker
```

## 相关文档

- [SDK 总览](../../sdk/README.md)
- [10 分钟接入指南](../../docs/adoption/README.md)
- [P7 SDK 生态迭代](../../docs/p7-ecosystem.md)
