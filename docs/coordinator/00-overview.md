# tracekit 协调者总览

> 2026-12-12 建仓。舰队统一 trace 设施，一次设计实现，五项目接入。

## 阶段

**T-01 设计+实现（串行单包，一个 worker 完成）**：
- API 设计（Init/Emit/Span/Query/Snapshot）+ ring buffer + NDJSON 落盘 + 查询 CLI
- 基准：emit 单事件 < 200ns、零 alloc（testing.AllocsPerRun==0）
- 测试：并发压测、丢包计数、回放查询

**T-02 舰队接入（各项目并行）**：每个项目一个工作包 W-T：
- platoon：worker 循环事件、验收事件、合并事件
- tun-cake：Enqueue/Dequeue/drop/ECN/shaper 事件（热路径零 alloc 是硬要求）
- agent-runtime：会话/工具调用/凭据 lease 审计事件（与 audit 哈希链衔接）
- fwdstack：包级采样 trace（采样率可配）、conntrack 建删、NAT 映射
- certwarden：签发/分发/续期/重载事件

**门槛 GT**：tracekit v0.1 合入 main + 5 项目各接入 ≥3 类关键事件并合入。

## 决策记录
- D1：仅 stdlib，单 module 公开仓库 medivhc/tracekit
- D2：NDJSON 落盘 + 内存 ring 双层；不引入 OTel（接口预留 exporter）
- D3：事件 schema 版本化 `v` 字段
