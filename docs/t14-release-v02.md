# T-14 · v0.2 发布准备与查询基线收口

> 分支：`t14-release-v02`（基于 `main` `8a54ee6`）
> 日期：2026-12-12　环境：Linux amd64，Go 1.23.1，Python 3.8.10
> 目标：核对 v0.2.0 版本/CHANGELOG/发布说明是否一致，把 CLI 查询性能基线
> 固化进文档并加自动回归门槛，收口 docs 索引。

## 1. 版本与发布元数据

v0.2.0 已发布，tag 已存在；T-14 **只读核对，不移动、不重打 tag**。以下位置
均已是 `0.2.0`，无需改动：

| 位置 | 当前值 |
| --- | --- |
| `version.go` | `tracekit.Version = "0.2.0"` |
| `sdk/VERSION` | `0.2.0` |
| `sdk/go/tracekitx/version.go` | 别名 `tracekit.Version` |
| `sdk/python/tracekit_embed/_tracer.py` | `VERSION = "0.2.0"` |
| `sdk/python/pyproject.toml` | `version = "0.2.0"` |
| `README.md` | `当前版本：**v0.2.0**` |
| `CHANGELOG.md` | 最新带日期小节 `[0.2.0] - 2026-12-12` |
| `docs/releases/v0.2.0.md` | 存在且标题为 `tracekit v0.2.0` |

`CHANGELOG.md` 的 `[Unreleased]` 保留 v0.2.0 之后的 T-12/P7/T-14 变更，不与
已发布小节混写；`TestReleaseMetadata` 继续校验上述所有位置。

## 2. CLI 查询性能基线

`docs/benchmarks.md` §5 保留 T-09 的 10 MB / 100 MB 实测数据；T-14 增加
“回归门槛”小节，并新增
`TestQueryCLIPerformanceRegression`（`cmd/tracekit/query_perf_test.go`）：

| 断言 | 门槛 | 本机实测 |
| --- | --- | --- |
| `--limit 100` 提前退出 | 全量耗时的 1/5 以内 | 约 1/55（54.7×） |
| 全量每事件墙钟 | < 250 µs（`-race` 放宽到 3 ms） | 约 7.8 µs（`-race` 约 47 µs） |
| 全量每事件分配 | < 128 allocs/event | 约 47 |

测试在进程内生成并复用 20,000 条确定性分段（60% HTTP / 20% queue / 20% DB），
只做相对与数量级断言，避免把共享机器上易抖动的绝对耗时写进 CI；`-short`
跳过。真实性能对比仍使用 `benchstat`。

## 3. docs 索引

- `docs/index.md` 的“性能基准”入口补充 CLI 回归门槛（T-14）。
- 本页加入“历史工作包”，保证 `TestDocsIndexCoversAllDocs` 可覆盖。
- `TestDocsLinkIntegrity`、`TestDocsIndexNavigation`、
  `TestDocsIndexCoversAllDocs` 全绿。

## 4. 验证

```bash
go build ./...
go vet ./...
go test ./... -count=1
go test -race ./... -count=1

go build -o /tmp/tracekit ./cmd/tracekit
PYTHONPATH=sdk/python TRACEKIT_BIN=/tmp/tracekit \
  python3 -m unittest discover -s sdk/python/tests -t sdk/python
```

结果：Go build/vet 通过，全量测试与 race 测试通过，Python 56 个用例通过。
`main` 未修改，`v0.2.0` tag 未改动；仅推送 `t14-release-v02`。
