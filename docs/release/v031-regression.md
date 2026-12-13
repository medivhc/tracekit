# P32 · v0.3.1 发布回归

> 分支：`p32-release-prep`（基于 `origin/main` `a75e4b6`）
> 日期：2026-12-13　环境：Linux x86_64，Go 1.23.1，Python 3.8.10
> 目标：把 v0.3.0 之后的 P30/P31 变更收口为 v0.3.1，同步版本号与发布说明，
> 并对 Python SDK 做发版前 import/核心调用冒烟。NDJSON schema 仍为 `v:1`。

## 1. 版本号同步

| 位置 | 值 | 校验 |
| --- | --- | --- |
| `sdk/VERSION` | `0.3.1` | 唯一版本源 |
| `version.go` | `tracekit.Version = "0.3.1"` | `TestReleaseMetadata` |
| `sdk/go/tracekitx/version.go` | `tracekitx.Version = tracekit.Version` | `TestReleaseMetadata` |
| `sdk/python/tracekit_embed/_tracer.py` | `VERSION = "0.3.1"` | `TestReleaseMetadata` / `test_version_sync.py` |
| `sdk/python/pyproject.toml` | `version = "0.3.1"` | `TestReleaseMetadata` |
| `CHANGELOG.md` | `## [0.3.1] - 2026-12-13` | `TestReleaseMetadata` |
| `README.md` | `当前版本：**v0.3.1**` + 安装命令 | `TestReleaseMetadata` |
| `docs/sdk-api-v0.3.md` | 当前 `Version = "0.3.1"` | `TestReleaseMetadata` |
| `docs/releases/v0.3.1.md` | v0.3.1 发布说明 | `TestReleaseMetadata` |
| CLI | `tracekit 0.3.1` | `tracekit version` / `test_version_sync.py` |

```text
$ /tmp/tracekit version
tracekit 0.3.1
```

`docs/releases/v0.3.0.md` 与 `docs/release/v03-regression.md` 保留为历史记录；
当前发布说明与回归证据分别是
[`docs/releases/v0.3.1.md`](../releases/v0.3.1.md) 与本文。

## 2. Python SDK 发版检查

新增 `scripts/verify-python-sdk.sh`，一条命令覆盖 import、核心调用和 CLI
跨端冒烟；可直接在发版前复跑：

```bash
./scripts/verify-python-sdk.sh
```

脚本行为：

1. 用 `CGO_ENABLED=0 go build ./cmd/tracekit` 构建 CLI 并打印版本；
2. 清理 `TRACEKIT_*` 环境后，用 `python -S` 干净进程 import
   `tracekit_embed`，校验 `VERSION == __version__` 与公共导出；
3. 跑 `Tracer` 核心调用：`info`、`span` + `emit_span`、`warn`、`close`、
   `stats()`，断言已落盘、无写错误、`ring_len == 0`、`dropped == 0`；
4. 用 Go CLI 对 Python 写出的段执行 `stats --json` 和
   `tail --follow=false --event 'release.*'`，校验事件数与名称；
5. 带 `TRACEKIT_BIN` 跑完整 Python unittest 套件，让 Go/Python 契约用例真正执行。

本次结果：

```text
==> build CLI
tracekit 0.3.1

==> clean-process import
import ok: 0.3.1

==> core Tracer calls
{"emitted": 8, "written": 8, "segments": 1, "closed": true}

==> CLI stats/tail against Python segments
stats ok: 8 events, 1 segment(s)
tail ok: release.import, release.emit, release.tail

==> Python unittest suite (TRACEKIT_BIN set)
Ran 165 tests in 0.873s
OK

python SDK verified: import, core calls, CLI stats/tail and unittest suite are green
```

P31 的 `sdk/python/tests/test_release_regression.py` 仍在套件内，额外覆盖
`ErrInvalidConfig`、非法 emit 级别、`ErrClosed` 与坏段 `QueryError` 等异常路径。

## 3. 全量测试

```bash
go build ./...
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...
```

结果：四条命令退出码均为 `0`。

- `go test -count=1 ./...`：24 个可测试包/示例全部通过，另
  `example/demo` 无测试文件；`bridge` 约 13.6s，`cmd/tracekit` 约 7.1s。
- `go test -race -count=1 ./...`：全部通过；热路径预算测试按既有约定在 race
  下跳过。
- `TestReleaseMetadata` 校验版本源、CHANGELOG、README 安装段、API 契约、
  发布说明、Release/CI workflow 与六平台资产。
- `TestDocsLinkIntegrity` / `TestDocsIndexCoversAllDocs` 校验新增发布说明与
  回归文档的站内链接及索引可达性。

三语言 quickstart：

```bash
./scripts/verify-quickstart.sh
```

```text
OK: 9 events verified in Go, Python and CLI
quickstart verified: Go SDK, Python SDK and CLI agree on testdata/quickstart-events.json
```

## 4. CHANGELOG 收口

`CHANGELOG.md` 的 `[Unreleased]` 收口为 `## [0.3.1] - 2026-12-13`，汇总：

- P30 热路径基准固化与 `TestEmitHotPathAllocSamplingDeterministic`；
- P30 查询输出稳定性文档与 `example/query-stability`；
- P31 Python SDK 发布回归与 README 版本/stats/tail 说明；
- P31 查询命令文档页；
- P-fix-hotpath 的分配采样与计时修复；
- P32 版本同步、发布说明与本回归脚本。
