# Changelog

All notable changes to tracekit are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

The event schema version (`Event.Version`, JSON `v`) is independent of the module
version and remains `1`.

## [0.2.0] - 2026-12-12

生态产品化版本。NDJSON 格式不变，旧段仍可直接查询；新增内容均为向后兼容。

### Added

- `tracekit tail --project NAME`：只跟随 `<dir>/<project>/*.ndjson`，支持重复
  参数与逗号分隔；未显式指定 `--dir`/`--file` 时默认根目录 `./out`。项目名
  会校验，拒绝 `.`、`..`、路径分隔符和隐藏目录。
- `tracekit tail --json`：输出规范化 JSON，并在顶层带 `"project"` 归属；
  不指定 `--project` 时不注入该字段。默认输出仍为原始 NDJSON 行。
- `tracekit tail --level`：与 `query/stats` 相同的最小级别过滤，可与
  `--project`/`--json` 组合。
- `tracekit version`（及 `--version`）：输出模块版本，当前 `0.2.0`。
- `tracekit.Version` 常量，便于服务在启动事件中记录库版本。
- 《五项目接入指南 v2》`docs/integration-guide-v2.md`：platoon / tun-cake /
  agent-runtime / fwdstack / certwarden 的推荐事件集、埋点位置、排障命令与
  验收清单。
- `tail` 的项目过滤/JSON/级别测试，以及新段跟随回归测试。

### Changed

- 推荐的落盘布局统一为 `<trace-root>/<project>/*.ndjson`，与 SDK 的
  `DefaultDir`（`./out`）和 `--project` 约定一致。
- README 与设计文档补充 project 目录约定与 v0.2.0 入口。
- `docs/DESIGN.md` 状态更新到 v0.2.0（SDK 已合入主线，不再指向临时分支）。

### Fixed

- `tail --project` 在跟随模式下每轮重新发现项目目录，新建项目/新分段会被
  自动拾取；显式 `--file` 输入按父目录判定项目归属。

### Compatibility

- 模块 `go 1.22`，仅依赖标准库。
- `query`/`stats` 行为与参数不变；新增参数均可选。
- Go/Python SDK 写出的 NDJSON 字段与顺序不变，跨语言互操作测试继续通过。

## [0.1.0] - 2026-12-10

首个可用版本：ring buffer、span、NDJSON 分段落盘、`query`/`stats` CLI、
Go/Python SDK、关闭与并发语义加固、基准与 CI。
