# T-19 · v0.3.0 发布回归

> 分支：`t19-release-v03`（基于 `origin/main` `c6bd89f`）
> 日期：2026-12-13　环境：Linux x86_64，Go 1.23.1，Python 3.8.10
> 目标：版本号与文档同步、全量 Go/Python 测试、CLI/query 冒烟，为 v0.3.0
> 发布提供可复现证据。NDJSON schema 仍为 `v:1`。

## 1. 版本号同步

| 位置 | 值 | 校验 |
| --- | --- | --- |
| `sdk/VERSION` | `0.3.0` | 唯一版本源 |
| `version.go` | `tracekit.Version = "0.3.0"` | `TestReleaseMetadata` |
| `sdk/go/tracekitx/version.go` | `tracekitx.Version = tracekit.Version` | `TestReleaseMetadata` |
| `sdk/python/tracekit_embed/_tracer.py` | `VERSION = "0.3.0"` | `TestReleaseMetadata` / `test_version_sync.py` |
| `sdk/python/pyproject.toml` | `version = "0.3.0"` | `TestReleaseMetadata` |
| `CHANGELOG.md` | `## [0.3.0] - 2026-12-13` | `TestReleaseMetadata` |
| `README.md` | `当前版本：**v0.3.0**` + 安装命令 | `TestReleaseMetadata` |
| `docs/sdk-api-v0.3.md` | `当前 Version = "0.3.0"` | `TestReleaseMetadata` |
| `docs/releases/v0.3.0.md` | v0.3.0 发布说明 | `TestReleaseMetadata` |
| CLI | `tracekit 0.3.0` | `tracekit version` / `test_version_sync.py` |

`docs/sdk-api-v0.2.md` 保留为历史契约；当前公开面与兼容策略见
[`docs/sdk-api-v0.3.md`](../sdk-api-v0.3.md)。

```text
$ /tmp/tracekit version
tracekit 0.3.0
```

## 2. 全量测试

### 2.1 Go

```bash
go build ./...
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...
```

结果：四条命令退出码均为 `0`。

`go test -count=1 ./...` 覆盖 23 个包/示例（含 `bridge`、`cmd/tracekit`、
`bench/*`、`example/*`、`internal/*`、`sdk/go/tracekitx`），关键耗时：

```text
ok  medivhc/tracekit                   2.094s
ok  medivhc/tracekit/bridge            1.546s
ok  medivhc/tracekit/cmd/tracekit      1.120s
ok  medivhc/tracekit/example/adoption  0.923s
ok  medivhc/tracekit/example/query-agg 0.339s
ok  medivhc/tracekit/sdk/go/tracekitx  0.089s
```

`go test -race -count=1 ./...` 同样全部通过，其中 `bridge` 17.526s、
根包 5.952s；`TestEmitHotPathBudget` 按既有约定在 race 下跳过。

发布元数据与文档链接单独回归：

```bash
go test . -run \
  'TestReleaseMetadata|TestDocsLinkIntegrity|TestDocsIndexNavigation|TestDocsIndexCoversAllDocs' \
  -count=1
```

结果：`ok medivhc/tracekit`（`TestReleaseMetadata` 校验版本源、CHANGELOG、
README 安装段、API 契约、发布说明、Release/CI workflow 与六平台资产）。

### 2.2 Python

```bash
go build -o /tmp/tracekit ./cmd/tracekit

PYTHONPATH=sdk/python TRACEKIT_BIN=/tmp/tracekit \
  python3 -m pytest sdk/python/tests -q

PYTHONPATH=sdk/python TRACEKIT_BIN=/tmp/tracekit \
  python3 -m unittest discover -s sdk/python/tests -t sdk/python -q
```

结果：

```text
157 passed in 0.86s
Ran 157 tests in 0.695s
OK
```

`TRACEKIT_BIN` 已设置，因此 Go/Python/CLI 契约用例实际执行而非跳过。
用例包含 `test_version_sync.py`（CLI 与 `sdk/VERSION` 一致）、
`test_doctests.py`（`_read.py`/`_tracer.py` 共 9 个 doctest 示例）、
`test_readme_snippets.py`（README quickstart 实跑）与
`test_cli_contract.py`（Python Reader vs CLI 过滤/聚合）。

### 2.3 三端 quickstart

```bash
./scripts/verify-quickstart.sh
```

结果：`exit=0`。

```text
README quickstart: 1 segment(s), 506 events
Go SDK example      dir=.../go events=16 rejected_after_close=1
Python SDK example  dir=.../py events=16 rejected_after_close=1
OK: 9 events verified in Go, Python and CLI
quickstart verified: Go SDK, Python SDK and CLI agree on
testdata/quickstart-events.json
```

## 3. CLI/query 冒烟

数据由确定性种子生成：

```bash
rm -rf /tmp/t19-traces
go run ./example/demo/seed -dir /tmp/t19-traces -events 200
```

```text
wrote 204 events / 29 traces in 1 segment(s), 55.1 KiB -> /tmp/t19-traces
```

| 场景 | 命令 | 观测 |
| --- | --- | --- |
| 版本 | `tracekit version` | `tracekit 0.3.0` |
| 统计 | `tracekit stats --dir /tmp/t19-traces` | `events 204`、`warn=5`、`error=2`、`truncated 0` |
| 过滤 + logfmt | `query --event 'http.*' --limit 3 --format logfmt` | 3 行 `ts=... level=... event=http.request.*` |
| 精确级别 | `query --levels warn,error --limit 5 --format logfmt` | 只出现 `level=warn/error` |
| 分组聚合 CSV | `query --agg count --group-by level --format csv` | 表头 + `info,139`、`debug,58`、`warn,5`、`error,2` |
| 数值聚合 | `query --agg avg --agg-field dur --format logfmt` | `agg=avg field=dur value=7604355.8 events=204 samples=175 skipped=29` |
| JSON 数组 | `query --event 'queue.*' --limit 2 --format json-array` | 单行 `[{...},{...}]`，顶层字段顺序保持 `v,ts,ts_ns,...` |
| tail 快照 | `tail --dir /tmp/t19-traces --follow=false` | 输出最后写入的 NDJSON 行 |

`query --help` 同时确认 `--levels`、`--group-by`、`--top`、`--format` 均已注册：

```text
--levels LIST      exact level set, comma-separated or repeatable
--format FORMAT    jsonl (default) | json-array | csv | text | table | logfmt
--group-by DIM     group aggregates by level|event|trace|span|parent|kv:KEY
--top N            keep the top N groups by value (0 = all; requires --group-by)
```

## 4. 结论

- 全量 Go 测试（含 race）、Python 157 用例、doctest、README/quickstart 三端
  校验与 CLI/query 冒烟全部通过。
- 版本号在 `sdk/VERSION`、Go、Python、CLI、CHANGELOG、README、API 契约与
  发布说明之间一致。
- 事件 schema 仍为 `v:1`；v0.2.0 段无需迁移，旧 CLI/SDK 调用方式保持兼容。
- 本分支只推送 `t19-release-v03`；`main` 与已发布 `v0.2.0` tag 未移动。
