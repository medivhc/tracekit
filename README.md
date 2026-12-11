# tracekit

**舰队统一高性能 trace/日志库（Go）。** 所有项目（platoon/tun-cake/agent-runtime/fwdstack/certwarden）共用的问题定位设施。

## 设计原则

1. **机器可读，不为人读优化**：事件是紧凑结构（单行 JSON/二进制流），检索靠 jq/脚本/查询工具，不排版、不加颜色
2. **热路径零分配、非阻塞**：emit 路径禁 map/interface 装箱；ring buffer + 后台落盘，写满按策略丢最旧并计数，绝不阻塞业务 goroutine
3. **两级缓存**：热路径内存 ring（默认 64k 事件）常驻可查；落盘 NDJSON 分段文件可回放
4. **事件模型**：`{ts, level, span, event, kv}`；span 支持嵌套（跨包父子 span id），kv 紧凑编码
5. **查询**：`tracekit query --file --span --event --kv k=v --since --until`；导出 JSONL
6. **零依赖**：仅 stdlib；接入方一行 `tracekit.Init` + `tk.Emit(...)`

## 接入约定（舰队统一）

- 每个项目 `internal/` 直接 `go get medivhc/tracekit`
- 关键事件点：模块边界（入队/出队/丢弃/重试）、错误路径、状态迁移、外部调用耗时
- 项目 CI 必须 `go vet` + tracekit 事件覆盖 smoke test

## 工作包

见 docs/coordinator/00-overview.md 与 issues。
