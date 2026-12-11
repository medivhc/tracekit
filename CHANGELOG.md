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
- Go SDK API 契约 `docs/sdk-api-v0.2.md`：固定 v0.2.x 公开面、nil/禁用/context/
  关闭语义与兼容策略；`tracekitx.Version` 与模块版本一致。
- `sdk/go/tracekitx/stability_test.go`：编译期签名断言 + nil context/非法配置/
  版本回归测试。
- 查询基准新增 `queries/s` 与 `events/s` 指标，并增加 `BenchmarkQueryLimit100`
  与 QPS 文档（`docs/benchmarks.md`）。
- 《五项目接入指南 v2》`docs/integration-guide-v2.md`：platoon / tun-cake /
  agent-runtime / fwdstack / certwarden 的推荐事件集、埋点位置、排障命令与
  验收清单。
- `tail` 的项目过滤/JSON/级别测试，以及新段跟随回归测试。
- Python SDK v0.2：`new(service, dir)`、`VERSION`/`__version__=0.2.0`、
  `ErrClosed`、级别快捷方法，以及关闭后 `rejected` 计数。
- Python 行为对齐测试 `sdk/python/tests/test_go_alignment.py`；Go 侧
  `TestPythonSDKInterop` 增加根 span、`span.end` 关联与字段断言。

### Changed

- 推荐的落盘布局统一为 `<trace-root>/<project>/*.ndjson`，与 SDK 的
  `DefaultDir`（`./out`）和 `--project` 约定一致。
- README 与设计文档补充 project 目录约定与 v0.2.0 入口。
- `docs/DESIGN.md` 状态更新到 v0.2.0（SDK 已合入主线，不再指向临时分支）。
- `example/sdk-workers` 打磨：参数校验、`-json` 输出、关闭状态与吞吐摘要、
  独立 README；保持单/多 writer 计数确定性。
- Go SDK `Start`/`EndContext`/`EmitContext` 统一 nil context 语义，`Start` 始终
  返回非 nil context。
- Python SDK 生命周期与 Go v0.2 对齐：构造时先发根 `span.start` 再发
  `trace.start`；`span.end` 只写 `dur`；关闭后 `emit` 计入 `rejected`，
  `flush()` 抛 `ErrClosed`；非法容量/段大小/刷盘间隔在构造时抛 `ValueError`。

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
