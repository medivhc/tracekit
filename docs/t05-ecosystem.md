# T-05 生态产品化

> 版本：v0.2.0 · 分支：`t05-ecosystem`（从 main 新建）

T-05 不改变事件模型和 NDJSON 格式，目标是把 v0.1 的能力变成五个项目可以直接
照抄的接入方案，并让 CLI 具备按项目排障的入口。

## 交付

| 交付 | 位置 |
| --- | --- |
| 《五项目接入指南 v2》 | [`integration-guide-v2.md`](integration-guide-v2.md) |
| `tail --project/--level/--json` | [`cmd/tracekit/tail.go`](../cmd/tracekit/tail.go) |
| `tracekit version` + `tracekit.Version` | [`cmd/tracekit/main.go`](../cmd/tracekit/main.go)、[`version.go`](../version.go) |
| 变更记录 | [`CHANGELOG.md`](../CHANGELOG.md) |

## 目录约定

```text
<trace-root>/
├── platoon/
├── tun-cake/
├── agent-runtime/
├── fwdstack/
└── certwarden/
```

每个项目把 `Dir` 指向 `<trace-root>/<project>`，目录名即 `--project` 的取值。
`tracekit tail --project fwdstack` 未显式给 `--dir` 时默认读取 `./out`，与 SDK
的 `DefaultDir` 一致。

## CLI 语义

- `--project NAME`：可重复/逗号分隔；每轮 poll 重新发现项目目录，新项目和新
  分段会被自动拾取。名字必须是单个目录名，拒绝 `.`、`..`、`/`、`\` 和隐藏目录。
- `--json`：先解码再按规范化字段输出，并在顶层插入 `"project"`；无
  `--project` 时不插入该字段，输出与原始段一致。
- `--level`：复用 query/stats 的最小级别语义；`--project`、`--json` 可组合。
- 显式 `--file` 输入按父目录判定项目归属，因此 `--project` 同样生效。
- `--last` 仍被拒绝：tail 是有界快照/跟随，时间下界请用 `--since`。

## 测试

`cmd/tracekit/cli_test.go` 覆盖：

- 项目 + 级别 + JSON 组合输出与 `project` 字段；
- 显式文件按父目录过滤；
- 跟随模式下新分段的发现；
- 非法项目名拒绝；
- 无 `--project` 时 JSON 不注入 `project`。

## 兼容

- 事件 schema 仍为 `v:1`；`version.go` 只描述模块版本。
- 默认输出仍是原始 NDJSON 行，脚本无需修改。
- CLI 可继续读取 v0.1 生成的分段。
