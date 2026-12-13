# v0.4 规划与落地起步

> 制定：2026-12-13（T-18，分支 `t18-v04-plan`）
> 基线：`origin/main@5586791`，规划时发布版 **v0.3.2**；v0.4.0 发布物已由
> T-22 定稿，事件 schema `v:1`
> 输入：[五项目 W-T 验收复核](adoption/wt-acceptance-v04.md)、
> [基准回归门禁 §16](benchmarks.md#16-t-18-基准门禁复核v04-规划轮次)、
> [W-T 接入包使用指南 v2](wt-adoption-kit-v2.md)

v0.4 是 v0.3.x 之后的**兼容 minor**：NDJSON 线格式仍为 `v:1`，已有 Go/Python
API 不删签名、不改默认语义；新增能力只做加法。T-18 只完成规划、验收复核、
文档站补全和守门维护，**不提前发布 v0.4**，也不在本文承诺未评审的 API。

## 1. 目标与成功标准

| 目标 | v0.4 退出标准 |
| --- | --- |
| 五项目完成接入升级 | platoon / tun-cake / agent-runtime / fwdstack / certwarden 全部 pin 到 v0.4.0，tracing 契约测试通过 |
| 兼容性可证明 | Go/Python 线格式 `v:1`；`TestReleaseMetadata`、`TestPythonSDKInterop`、`test_py_contract` 全绿；无删除/改签名 |
| 文档站可用 | mkdocs 导航覆盖 `docs/` 全部页面；v0.4 升级指南、验收报告、反馈入口可从首页到达 |
| 性能不回退 | `./scripts/bench-gate.sh` 全绿；任一 Go/Python 关键路径不超过基线 +10% |
| 反馈闭环 | 每个接入方至少 1 条 P0/P1 反馈有结论（修复、文档化或明确不做） |

## 2. 从 v0.3.2 出发的现状

- **能力面稳定**：Go 热路径 0 alloc，Python 读写同线格式，CLI `query/stats/tail`
  与 SQLite 桥可用；v0.3.2 的发布回归与 P44 全量复测均无 >10% 稳定退化。
- **接入面滞后**：五个 W-T 项目当前分别 pin 在 v0.1.0–v0.3.0，**没有一个在
  v0.3.2**。用最新 SDK 做兼容验证时五项目的 tracing 行为测试全部通过，
  说明升级可行；真正的成本在 vendored 副本、`replace` 版本和验收证据更新。
- **文档面已起步**：T-16/T-17 建立了 mkdocs 站点、Python SDK 入口、W-T 指南
  v2 和示例；但导航只覆盖 44/68 页，历史发布/审计/查询专题仍不可达。
- **守门面可用**：10% 基准门禁已在 CI；单次共享机器抖动会让 Go 指标偶发
  越线，需要在 v0.4 前把重试/基线契约固化，避免“门禁绿但报告红”。

## 3. 工作流

### WS1 五项目升级与验收（P0）

1. 发布 v0.4.0 tag 后，按项目建立升级 PR：只改依赖 pin + vendored 副本，
   不改业务事件语义。
2. 每个 PR 附 `scripts/wt-acceptance.sh --latest` 或等价证据，至少覆盖：
   tracing 专项测试、NDJSON 落盘、`tracekit query` 读回。
3. 把结果写回 `docs/adoption/wt-acceptance-v04.md` 的复核表，保留项目
   `HEAD`、pin、测试命令与结果。
4. 对 fwdstack 的生产入口、platoon 的 lifecycle/HTTP 事件等遗留缺口，
   由接入方 issue 关闭或明确降级为 P2。

### WS2 兼容 API 候选（P1，先提案后实现）

只接受“可选、加法、默认行为不变”的能力；每项都需要兼容测试与文档：

| 候选 | 触发反馈 | 约束 |
| --- | --- | --- |
| Go 存储降级状态（`Degraded` / `StorageError` / 探针结果） | fwdstack 自建 `ProbeStorage`/`CheckStorage` | 不改变 `Init` 失败语义；nil-safe |
| 进程生命周期 helper（`ProcessStart`/`ProcessStop` 或根 span 约定） | agent-runtime `process.start` 独立 trace、缺 `process.stop` | 不强制业务改造；文档给出推荐写法 |
| 事件目录/字段预算模板 | tun-cake 事件词汇契约、certwarden 256B KV 截断 | 仅文档/测试模板，不改线格式 |
| Python 分发方式 | platoon 离线 vendored fallback | 优先固定 tag 安装；是否发 PyPI 单独评审 |

### WS3 文档站补全（P0）

- 导航覆盖全部 `docs/**/*.md`，历史发布、回归、审计、查询专题进入
  “归档/发布”分组；`TestMkdocsSiteConfig` 从“至少 20 页”升级为“全部页面可达”。
- 新增本页与验收复核页；首页、W-T 指南、adoption 总览互相链接。
- v0.4 发布前补 `docs/releases/v0.4.0.md`、升级指南与 FAQ；历史 release
  页面保留，不删除旧版本证据。
- 发布物一致性由 `TestV04ReleaseArtifacts` 守卫：`sdk/VERSION`、CHANGELOG、
  README 版本徽章与安装片段必须指向同一版本；进入 0.4.x 后还要求 v0.4 发布
  说明与 `docs/sdk-api-v0.4.md` 同时存在。
- 保持 `docs/index.md` 的 sitemap 约束：新增页面必须从首页可达。

### WS4 基准守门（P0）

- 维持 10% 阈值与 `bench/baseline.json` 单一基线；不在无复测的情况下刷新数字。
- Go 门禁对偶发抖动做有限重试（同一指标最多 3 次、取全局最优），仍超过
  上限才失败；失败输出要明确“重试后仍越线”，不能再打印误导性的 ok。
- 增加**非 opt-in** 的基线契约测试：schema、版本、阈值和指标键必须完整，
  防止删掉某项后门禁静默失效。
- v0.4 发布前按 `docs/benchmarks.md` §14 流程复测；只有有意的性能改动才
  更新基线，并在 PR 记录前后数字。

## 4. 里程碑

| 里程碑 | 内容 | 状态 |
| --- | --- | --- |
| M0（T-18） | v0.4 规划、五项目验收快照、文档站全量导航、门禁重试/契约 | ✅ 本轮 |
| M1 | v0.4 API 提案评审；补兼容测试与升级指南草稿 | ✅ T-19/T-21（聚合 API 与发布物守卫） |
| M2 | tun-cake + certwarden 试点升级 v0.4.0-rc；收集第二轮反馈 | 待排期 |
| M3 | 五项目全部升级；文档站补 release/升级页；门禁全绿 | 待排期 |
| M4 | 发布 v0.4.0；验收报告与 CHANGELOG 收口 | 🟡 v0.4.0 发布物已定稿（T-22）；tag 与五项目验收报告待发布流程 |

## 5. 风险与缓解

| 风险 | 影响 | 缓解 |
| --- | --- | --- |
| 下游长期停留在 v0.1/v0.2 | 新能力无法落地，旧 bug 无法修 | 升级 PR 模板 + 每项目契约测试 + 发布后 2 周窗口 |
| vendored 副本漂移 | 文档/版本/行为不一致 | 沿用 tun-cake 的 `VERSION`/`UPSTREAM`/逐字节门禁；在 v0.4 升级指南中固化为步骤 |
| 共享机器基准抖动 | 误报阻断合并 | 有限重试 + 取最优 + 基线契约测试；阈值仍为 10% |
| 文档站导航膨胀 | 首页难找重点 | 首页只保留主入口；历史/审计放“归档”分组，搜索兜底 |
| API 加法失控 | minor 变事实上的大版本 | 候选表逐项评审；默认行为不变；无兼容测试不合并 |

## 6. 非目标

- 不修改 NDJSON `v:1` 字段/语义；若必须改，提升事件 schema 并单独发版。
- 不删除或重命名现有 Go/Python 符号，不改变 `Init`/`Tracer` 默认行为。
- 不在本轮引入新存储后端、重写查询引擎或改变 CLI 默认输出。
- 不把五个下游项目的业务代码复制进 tracekit；只维护接入契约、示例与验收证据。

## 7. 开放问题

1. v0.4 是否提供官方 PyPI 包，还是继续“固定 tag + vendored fallback”？
2. 存储降级能力放在核心 `tracekit` 还是 `tracekitx` 薄封装？
3. 事件目录是否需要机器可读的 `testdata/event-catalog.json`，供接入方 CI 校验？
   ✅ T-23 已落地 [`event-catalog.md`](event-catalog.md) 与
   [`testdata/event-catalog.json`](../testdata/event-catalog.json)，以五项目验收
   事件为基线，并用 `TestEventCatalog` 固定与验收快照/字段预算的一致性。
   ✅ T-24 在 Go `tracekitx` 与 Python `tracekit_embed` 增加字段预算校验入口，
   在 Emit 前对照 `limits` 报告超限与基线外事件。
4. Go 门禁是否需要在 CI 中增加机器校准因子，还是保持“重试 + 最优”并接受
   跨机器绝对阈值？

这些问题在 M1 评审时定稿，不在 T-18 预实现。
