# 事件目录与字段预算（v0.4 基线）

> 机器可读文件：[`testdata/event-catalog.json`](../testdata/event-catalog.json)
> 验收证据：[`testdata/wt-acceptance-v04.json`](../testdata/wt-acceptance-v04.json)
> 守卫测试：`go test . -run TestEventCatalog -count=1`
> 基线日期：2026-12-13（T-23）

本页把五个 W-T 项目（platoon、tun-cake、agent-runtime、fwdstack、
certwarden）**验收时实际断言的事件名、常用级别和 kv 提示**整理成一份
机器可读模板，并固定 tracekit 的字段预算。它回应了
[五项目验收复核](adoption/wt-acceptance-v04.md) 中 P2 的 `event-catalog`
反馈：接入方 CI 不必再各自维护一份事件白名单。

目录是**验收基线**，不是运行时全量词表。项目可以在基线之外增加低基数
事件；下游 CI 对基线外事件应给出 warning，而不是直接失败。

## 1. 目录范围

每个项目收录的恰好是该项目的 tracing 契约测试断言过的事件（与
`wt-acceptance-v04.json` 的 `events` 数组逐项一致），共 35 条：

| 项目 | 语言 | 当前 pin | 事件数 | 事件文档 |
| --- | --- | --- | --- | --- |
| platoon | Python | 0.2.0 | 7 | [platoon 接入](adoption/platoon.md) |
| tun-cake | Go | 0.3.0 | 7 | [tun-cake 接入](adoption/tun-cake.md) |
| agent-runtime | Go | 0.2.0 | 6 | [agent-runtime 接入](adoption/agent-runtime.md) |
| fwdstack | Go | 0.1.0 | 7 | [fwdstack 接入](adoption/fwdstack.md) |
| certwarden | Go | 0.1.0 | 7 | [certwarden 接入](adoption/certwarden.md) |

事件名遵循 `<category>.<action>`：全小写、低基数，高基数 id/路径/错误文本
放进 kv，不要拼进事件名。跨语言字段顺序见
[跨语言线格式契约](sdk-wire-contract.md)，统一接入规则见
[W-T 接入包使用指南 v2](wt-adoption-kit-v2.md) §5。

`levels` 是允许的级别集合，`kv` 是文档里列出的**常用**键（不是必填项）。
标 `source` 为验收快照的事件只在行为测试里出现，接入文档尚未给出字段表，
升级对应项目时再补齐。

## 2. 字段预算

预算与 `ring.go` 的固定 slot 一致；超过上限时 tracekit 截断并置位，
不会阻塞 Emit，也不会让整条事件消失。

| 项 | 上限 | 超限行为 | 观测方式 |
| --- | --- | --- | --- |
| 事件名 | 48 字节 | 截断到 48 字节，置 `trunc_name` | `tracekit stats` 的 `truncated` 计数 |
| 单事件 kv（编码后） | 256 字节 | 从放不下的字段起整体丢弃，置 `trunc_kv` | `tracekit stats` 的 `truncated` 计数 |
| 级别 | `trace`/`debug`/`info`/`warn`/`error`/`fatal` | 未知级别按 `trace` 处理 | `tracekit query --level` |
| `error` 字段（SDK helper） | 160 字节 | `EmitError` 自动裁剪 | 读取事件 kv |
| HTTP `path` | 120 字节 | 中间件裁剪 | 读取事件 kv |
| HTTP `remote` | 80 字节 | 中间件裁剪 | 读取事件 kv |
| HTTP `panic` | 160 字节 | 中间件裁剪 | 读取事件 kv |

预算的取舍：

- 256 字节是**编码后**的 kv 总长（含逗号分隔），不是键值对数量上限。
  多个大字段要拆成独立事件或只保留排障必需字段。
- 事件名不要带 id、用户名、路径或错误文本；这些属于 kv。
- `truncated` 上升说明有接入方持续超限，应先修字段，不要放宽预算。
- 逐包/逐请求事件用 `debug`/`trace` 并采样，里程碑与丢弃用 `info`/`warn`。

## 3. 下游 CI 怎么用

Python（platoon 等）：

```python
import json
from pathlib import Path

catalog = json.loads(Path("testdata/event-catalog.json").read_text())
baseline = {
    event["name"]
    for project in catalog["projects"]
    if project["name"] == "platoon"
    for event in project["events"]
}
emitted = {"lifecycle.start", "pipeline.stage.start", "task.dispatch"}
unknown = emitted - baseline
assert not unknown, f"events outside the tracekit baseline: {sorted(unknown)}"
```

Go（tun-cake 等）：

```go
catalog := struct {
	Projects []struct {
		Name   string `json:"name"`
		Events []struct {
			Name string `json:"name"`
		} `json:"events"`
	} `json:"projects"`
}{}
// ... json.Unmarshal(readFile("testdata/event-catalog.json"), &catalog)
known := map[string]bool{}
for _, project := range catalog.Projects {
	if project.Name != "tun-cake" {
		continue
	}
	for _, event := range project.Events {
		known[event.Name] = true
	}
}
for name := range emitted {
	if !known[name] {
		t.Logf("warning: %s is outside the tracekit acceptance baseline", name)
	}
}
```

同时建议在 CI 里跑一次真实分段校验：

```bash
tracekit stats --dir ./out --by event --top 20
tracekit query --dir ./out --level warn --format text
```

`stats` 的 `truncated` 大于 0 时，检查是否有事件名超过 48 字节或 kv 超过
256 字节。

## 4. SDK 字段预算校验工具（T-24）

`testdata/event-catalog.json` 的 `limits` 就是字段预算模板。Go SDK
`tracekitx` 与 Python SDK `tracekit_embed` 都提供了校验入口：加载目录后，
在 Emit 之前检查事件名、级别、编码后 kv 和裁剪字段，返回结构化问题列表。
超限是 error，目录基线外的事件是 warning（与 §1 的“基线不是运行时全量
词表”一致）。

Go：

```go
catalog, err := tracekitx.LoadEventCatalog("testdata/event-catalog.json")
if err != nil {
    log.Fatal(err)
}
issues := catalog.ValidateProject("tun-cake", "queue.enqueue",
    tracekitx.LevelInfo,
    tracekitx.Str("flow", "f1"),
    tracekitx.Int("len", 64),
)
for _, issue := range issues {
    if !issue.Warning {
        log.Printf("%s", issue) // error: kv_bytes: encoded kv is ...
    }
}
```

Python：

```python
from tracekit_embed import Level, Str, load_event_catalog

catalog = load_event_catalog("testdata/event-catalog.json")
issues = catalog.validate(
    "queue.enqueue", Level.INFO, Str("flow", "f1"), project="tun-cake"
)
assert not [i for i in issues if not i.warning], issues
```

问题规则：

| `rule` | 含义 | 默认是否失败 |
| --- | --- | --- |
| `event_name_bytes` | 事件名超过 48 字节 | 是 |
| `kv_bytes` | 编码后 kv 超过 256 字节（Emit 会置 `trunc_kv`） | 是 |
| `level` | 级别不在目录枚举内 | 是 |
| `clip_bytes` | `error`/HTTP 字段超过 helper 裁剪上限 | 是 |
| `event_unknown` | 事件不在目录基线内 | 否（warning） |
| `project_unknown` | 项目不在目录内 | 否（warning） |

不加载目录时也可以用 `tracekitx.DefaultFieldBudget()` /
`tracekit_embed.default_budget()`，数值与 v0.4 模板一致。编码后 kv 的长度
可直接用 `tracekit.EncodedKVBytes`（Go）或 `tracekit_embed.encoded_kv_bytes`
（Python）获取，两者与各自 Emit 使用同一套 JSON 编码。

## 5. 维护规则

1. 新增/重命名验收事件时，同一次改动里更新
   [`testdata/wt-acceptance-v04.json`](../testdata/wt-acceptance-v04.json)
   和 [`testdata/event-catalog.json`](../testdata/event-catalog.json)；
   `TestEventCatalog` 会逐项目比对两者的事件集合。
2. 只有 `levels` 和 `kv` 可以随文档完善而细化；事件名必须保持低基数。
3. 预算值改动必须同时改 `ring.go`、本页和目录 JSON，并重跑
   `go test -race . -run 'TestEventCatalog|TestRing'`。
4. 发布新 minor 时另建 `event-catalog-vX.Y.json`，不要原地改写历史基线。

## 6. 验证

```bash
go test . -run TestEventCatalog -count=1 -v
go test -race . -run TestEventCatalog -count=1
go test ./sdk/go/tracekitx -run 'Budget|Catalog' -count=1 -v
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests \
  -t sdk/python -p 'test_budget.py' -v
./scripts/verify-docs.sh
```

守卫测试检查：schema 版本、项目/事件集合与验收快照一致、事件名格式与
48 字节上限、级别枚举、kv 键格式与去重、预算值与 `ring.go` 常量一致、
本页在 mkdocs 导航与首页可达。SDK 侧另有 `TestDefaultFieldBudgetMatchesCatalog`
与 `test_default_budget_matches_catalog` 固定 Go/Python 预算模板与目录一致。

## 7. T-59 运行时截断对齐补记（2026-12-20 追加）

> §1–§6 的预算值与目录契约不变。Python 写入端现与 Go ring 一样在
> `encode_event`/`Tracer` 运行时执行本节 §2 的 48B 名称与 256B kv 预算，
> 不再只能靠发前 `FieldBudget.validate` 发现超限：

- 超限事件名截断并置 `trunc_name:true`；kv 按字段顺序保留前缀，从第一个
  放不下的字段起整对丢弃并置 `trunc_kv:true`，正常事件无标记。
- Go/Python 的 `Stats.Truncated`/`Stats.truncated` 只统计 kv 截断事件；
  CLI `stats` 的 `truncated` 按读取后的事件标记计数，事件名截断也会计入。
- Python 多字节名称截断保持合法 UTF-8；普通大小事件字节、NDJSON `v:1` 与
  `baseline.json` 不变。详见 [`sdk-wire-contract.md`](sdk-wire-contract.md) §10
  与 [`test_truncation.py`](../sdk/python/tests/test_truncation.py)。
