# v0.2.0 产品视角验收报告

> 日期：2026-12-12　基线：`origin/main` `9f391ad`（含 p6 文档站与 t12-adoption）
> 环境：Linux amd64，Go 1.22.5，Python 3.8.10
> 范围：一个第一次接触 tracekit 的服务开发者，能否只靠 README 与 `docs/`
> 完成“生成数据 → 查询 → 接入 Go/Python → 历史查询”。
> 本报告不替代单元测试、跨端契约测试和性能基准，只回答产品路径是否走得通。

## 结论

| 用户路径 | 入口 | 实测结果 | 结论 |
| --- | --- | --- | --- |
| 安装、生成演示数据、第一条查询 | [README](../README.md) → [文档导航](index.md) | 2000 事件 / 283 trace / 3 段；warn、5xx、p95 均可查 | 通过 |
| Go 服务按 10 分钟指南接入 | [tun-cake 指南](adoption/tun-cake.md) | 41 事件；`queue.*` 与级别查询正常 | 通过 |
| Python 服务按 10 分钟指南接入 | [platoon 指南](adoption/platoon.md) | 12 事件；修复后 `dur` 为整数纳秒，p95 可聚合 | 通过（修复 1 项） |
| 五项目指南“文档即代码” | [adoption 总览](adoption/README.md) | 5 份片段逐字一致；4 个 Go 命令 + 1 个 Python 片段执行通过 | 通过 |
| 历史/离线查询 | [SQLite 桥](p5-bridge.md) | 2000 事件入库；`info`/`query`/`stats` 正常 | 通过 |
| 文档站导航与链接 | [docs/index.md](index.md) | 链接完整性、四主入口、全量可达性测试通过 | 通过（修复 1 项） |

产品判断：**v0.2.0 的主路径可用**。本轮发现并修复了两个会直接卡住新用户的问题：
文档站遗漏新接入指南、Python 指南把耗时写成字符串。两者都已加入回归测试。

## 1. 从 README 到第一条查询

```bash
go build -o /tmp/tracekit ./cmd/tracekit
go run ./example/demo/seed -dir /tmp/tk/demo -events 2000
/tmp/tracekit stats --dir /tmp/tk/demo
```

关键输出：

```text
wrote 2000 events / 283 traces in 3 segment(s), 540.1 KiB
segments 3
events   2000
level    info=1347 debug=566 warn=66 error=21
event    cache.get=283 db.query=283 ext.call=283 http.request.done=283 ...
```

第一次排障的三条命令都符合 README 的描述：

```bash
# 人类可读的 warn/error
/tmp/tracekit query --dir /tmp/tk/demo --last 30m --level warn --format text --limit 3

# 5xx 请求，默认 NDJSON 可接 jq
/tmp/tracekit query --dir /tmp/tk/demo --event 'http.request.done' --kv 'status>=500' --limit 3

# 延迟分位数（纳秒）
/tmp/tracekit query --dir /tmp/tk/demo --event 'db.query' --agg p95 --agg-field dur
```

实测 `db.query` 的 p95 为 `11470433` ns（约 11.47 ms）；无命中时退出码 0、stdout
为空，适合脚本判断“没有结果”而不是“命令失败”。

## 2. Go：按指南接入并验证

```bash
go run ./example/adoption/tun-cake -dir /tmp/tk/tun-cake
/tmp/tracekit query --dir /tmp/tk/tun-cake --event 'queue.*' --limit 3 --format text
/tmp/tracekit stats --dir /tmp/tk/tun-cake
```

关键输出：

```text
tun-cake: 16 packets, trace=0x3fb13aef7557beea, dir=/tmp/tk/tun-cake
events 41
level  info=37 warn=4
event  queue.enqueue=16 queue.dequeue=12 queue.drop=4 ... trace.start=1 trace.stop=1
```

指南里的 span 语义（`Start` 无父 span 时新建 trace、`dur/sojourn` 落盘为整数
纳秒）与实际输出一致；`--agg-field dur` 对没有 `dur` 字段的事件会计入
`skipped`，这是按字段聚合的预期行为，tun-cake 应使用 `sojourn` 聚合。

## 3. Python：按指南接入（本轮修复）

```bash
PYTHONPATH=sdk/python python3 example/adoption/platoon/main.py --dir /tmp/tk/platoon
/tmp/tracekit query --dir /tmp/tk/platoon --event 'pipeline.*' --limit 3 --format text
/tmp/tracekit query --dir /tmp/tk/platoon --agg p95 --agg-field dur
```

修复前：

```text
dur="Field(key='dur', value=15405)"
{"agg":"p95","field":"dur","events":12,"samples":0,"skipped":12,"value":0}
```

原因是指南里的 `emit(**kv)` 便利函数把已经类型化的 `Dur(...)` 又当成普通值包了
一层 `Str`，落盘成 `Field(...)` 的字符串。修复后：

```text
dur=14680 stage=submit task=login
{"agg":"p95","field":"dur","events":12,"samples":2,"skipped":10,"value":26902}
```

`TestPlatoonGuidePython` 现在额外断言 `pipeline.stage.end.dur` 必须是 JSON 数字，
避免再次退化成字符串。

## 4. 五项目指南与历史查询

```bash
go test ./example/adoption/... -count=1
```

`example/adoption/guide_test.go` 会逐字比对 5 份指南中的代码块与可运行源码，并
执行指南里印出的 4 个 Go 命令和 1 个 Python 片段；本轮全部通过。

SQLite 历史桥用同一份演示数据验证：

```bash
/tmp/tracekit bridge sync --db /tmp/tk/trace.db --dir /tmp/tk/demo
/tmp/tracekit bridge info --db /tmp/tk/trace.db
/tmp/tracekit bridge query --db /tmp/tk/trace.db --level warn --limit 2
```

实测 2000 事件、3 个来源入库，`info` 的 range/bytes 与源目录一致，`query` 返回
与 NDJSON 路径相同的 warn 事件。

## 5. 文档站验收

`origin/main` 在 t12-adoption 合入后曾出现一次红灯：`docs/t12-adoption.md` 没有被
p6 的导航索引覆盖，`TestDocsIndexCoversAllDocs` 失败。本轮修复：

- 在 [docs/index.md](index.md) 新增“五项目接入（adoption）”分区，直接链接总览、
  5 份项目指南、T-12 交付说明与可运行示例。
- `TestDocsIndexNavigation` 固定这 7 个入口、四个主入口和“产品视角验收”入口，
  防止后续文档合并再次漏挂。
- 导航覆盖测试保留“传递可达”语义：规范页链接的补充文档也算可达，但孤立文档
  仍会失败。

```bash
go test . -run 'TestDocs' -v
```

## 6. 已知缺口（不阻塞本次验收）

- **跨端契约矩阵已补齐（T-02）**：`testdata/contract-matrix.json`、
  `docs/contract-matrix.md` 与 Go 核心/Go SDK/CLI/Python 四端测试已合入
  `t02-productize`，文档索引的传递可达性测试保持绿色。
- **部分项目仍 pin v0.1.0**：`t12-adoption` 记录了 fwdstack/certwarden 的依赖
  版本差异，指南按 v0.2 API 编写，迁移属于各项目侧工作。
- **性能数据来自共享机器**：CLI 10/100 MB 的波动范围见
  [性能基准](benchmarks.md)，本报告不重复给出新的性能结论。

## 7. 复现清单

```bash
# 单元、示例与文档站
go test ./...
go test ./example/adoption/... -count=1 -v
go test . -run 'TestDocs' -v

# Python SDK
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python

# 产品路径（见上文各节）
go run ./example/demo/seed -dir /tmp/tk/demo -events 2000
go run ./example/adoption/tun-cake -dir /tmp/tk/tun-cake
PYTHONPATH=sdk/python python3 example/adoption/platoon/main.py --dir /tmp/tk/platoon
```

验收结论：**通过**。主路径可复制、可运行、可排障；本轮修复的两个问题均已有
自动化回归。
