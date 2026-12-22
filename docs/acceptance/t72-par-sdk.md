# T-72-par-sdk 并行 SDK/文档线验收记录（t71-par-sdk）

> 验收日期：2026-12-21
> 分支：`t71-par-sdk`（基于最新 `origin/main@4b4124d9b658464470752f4734f43e0160c2ca23`，原分支基线 `a127ec29` 已随 T-71 并入 main；不修改 `main`）
> 目标：审计 Go/Python SDK 与 CLI 一致性，修复导出格式名归一与顶层帮助漂移，补文档与跨端回归测试
> 结论：**通过**（格式名统一为 `trim` + 大小写不敏感，错误保留原始输入；顶层 `--help` 与 `query --help` 对齐；Go 全量构建/vet/测试与 Python 408 用例全绿）

## 1. 基线与范围

- 基线提交：`4b4124d9b658464470752f4734f43e0160c2ca23`
  （`[t71-next] squash merge: T-71: drop unsupported --out flags from stats usage`；
  原开发基线为 `a127ec29aeac782d046834c1e4e100723f17d8f5`，rebase 后保留 main 的 T-71
  全部条目并以 `T-72-par-sdk` 顺延本支文档编号）。
- 只改该分支与 `/work/wt-w07` worktree；不推送 `main`。
- 范围：导出格式名归一（Go 核心/SDK、Python 全部导出入口、CLI）与
  `tracekit --help` 顶层帮助同步；不改变 NDJSON `v:1`、SQLite schema v1、
  CSV 默认八列、gzip/原子写、`tail` 流式/轮转语义或公开 API 签名。

## 2. 审计发现

1. **导出格式名归一不一致**：CLI 的 `normalizeQueryFormat`/`normalizeTailFormat`
   与 Python 新式 `_export.normalize_export_format`/`EventEncoder` 已
   `TrimSpace`/`strip()` + 小写匹配；但 Go 核心 `normalizeExportFormat`
   （`tracekit.Export`/`ExportFile`/`NewEventEncoder` 与 Go SDK
   `Runtime.Export`/`ExportFile` 共用）与 Python 旧式
   `_read._normalize_export_format`（`Reader.export` 与源优先
   `export(dir, dest)`）只接受精确小写。结果：`" CSV "`、`"JSON"`、
   `"Json-Arr"`、`" NDJSON "` 在 CLI/新式 Python 流式导出可用，在 Go SDK 与
   `Reader.export` 却报 `unknown format`。
2. **顶层帮助漂移**：`tracekit --help` 的 Query `--format` 仅列
   `jsonl/text/table/logfmt`，漏掉 `json-array`、`csv`、别名与大小写不敏感
   说明；Selection `--kv` 仅列部分算子，漏掉 `k<=n`、`k>n`、`k<n` 与 `!k`，
   与 `tracekit query --help` 不一致。

## 3. 修复

- `export.go`：`normalizeExportFormat` 先 `strings.TrimSpace` +
  `strings.ToLower` 再匹配；默认/别名集合不变：`""`/`jsonl`/`json`/`ndjson`
  → `jsonl`，`json-array`/`array`/`json-arr` → `json-array`，`csv`/`text`/
  `table`/`logfmt` 原样；错误仍用 `tktext.Quote(原始输入)`，并延续 120 字节
  诊断预算。
- `sdk/python/tracekit_embed/_read.py`：`_normalize_export_format` 改为
  `str(format or "").strip().lower()` 后匹配同一别名表；旧式 `Reader.export`
  仍抛 `QueryError`，错误仍回显原始输入。
- `cmd/tracekit/main.go`：顶层 usage 补齐 `json-array`/`csv`、别名
  `json/ndjson`/`array/json-arr`、大小写不敏感说明，以及 `--kv` 的
  `k<=n`/`k>n`/`k<n`/`!k`。
- 测试新增：
  - `t71_consistency_test.go`：core 与 CLI 对六格式及别名/大小写/空白变体
    输出逐字节一致；未知带空白格式错误保留原始值；CLI 帮助覆盖完整语法。
  - `sdk/go/tracekitx/t71_consistency_test.go`：`Runtime.Export` 六格式 +
    别名归一，`Runtime.ExportFile` 错误包装与原始值。
  - `sdk/python/tests/test_t71_format_normalization.py`：源优先
    `export(source, dest)`、`Reader.export(stream/path)`、流优先
    `export(stream, source)`、`EventEncoder`、`export_file` 五条路径全部
    覆盖，且旧/新错误类型保持不变。

## 4. 验收结果

```bash
export PATH=/usr/local/go/bin:$PATH
go build ./...
go vet ./...
go test ./... -count=1
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python -q
```

- 运行前 `uptime`：`load average: 13.78, 18.02, 11.38`。
- `go build ./...` 与 `go vet ./...` 退出码 `0`。
- `go test ./... -count=1` 退出码 `0`：全部包 `ok`（根包 `15.374s`、
  `bridge` `13.893s`、`cmd/tracekit` `7.500s`、
  `sdk/go/tracekitx` `1.253s`）。
- Python 全量：`Ran 408 tests in 33.692s` — `OK (skipped=23)`。
- 定向用例：
  `go test . -run 'TestT71' -count=1 -v`（2/2 PASS）、
  `go test ./sdk/go/tracekitx -run 'TestT71' -count=1 -v`（1/1 PASS）、
  `python3 -m unittest sdk/python/tests/test_t71_format_normalization.py -v`
  （2/2 OK）。

## 5. 文档与风险

- 追加 [`docs/contract-matrix.md`](../contract-matrix.md) §22、
  [`docs/api-reference/cli.md`](../api-reference/cli.md) §20、
  [`docs/api-reference/core.md`](../api-reference/core.md) §13、
  [`docs/api-reference/python.md`](../api-reference/python.md) §18、
  [`docs/ROADMAP.md`](../ROADMAP.md) §22，并更新 `docs/index.md`、
  `mkdocs.yml` 验收记录入口与 `CHANGELOG.md` `[Unreleased]`。
- 风险：此前依赖精确小写拒绝混合大小写/空白格式名的调用方会改为成功；
  这是与 CLI/Python 新式入口对齐的行为放宽，不改变任何输出字节或错误前缀。

## 6. 补充：`kv:KEY` 分组键与桥 kv 存储对齐

> 2026-12-21 追加；不改写 §1–§5 的既有正文与编号。

- **缺陷**：`sdk/python/tracekit_embed/_read.py::_format_kv_value` 丢失
  `_RawInt`/`_RawFloat` 原始数字词法且浮点格式与 Go 不同，导致 Python
  `Reader.aggregate_groups`/`Store.aggregate_groups` 的 `kv:KEY` 组键与 CLI
  （Go `internal/agg.FormatValue`）不一致：`1e6` 与 `1000000.0` 被合并为
  `1000000`，`1e-7`/`1e21` 被展开。`bridge.Store._flush_batch` 的
  `json.dumps` 也与 Go `json.Marshal` 的键排序/HTML 转义/raw token 不同。
- **修复**：`_read._format_kv_value` 委托 `_display.format_kv_value`；
  `bridge.Store._flush_batch` 改用 `_compact_json(event.kv)`；
  `bridge.Store.group_counts` 解码持久化 kv 时保留 `_RawInt`/`_RawFloat`。
  不修改 schema、输出格式或公开 API。
- **新增回归**：`sdk/python/tests/test_agg_hardening.py`
  （raw token 与复合值）、`sdk/python/tests/test_bridge_aggregate.py`
  （`BridgeKVGroupKeyTest` 对照 NDJSON/桥聚合/`group_counts`）、
  `t71_consistency_test.go::TestT71KVGroupKeysMatchPythonAndCLI`（CLI、
  Python Reader/桥、Go 桥双向读写）。
- **补充后全量验收**（2026-12-21 16:10 UTC 实际执行）：
  - 运行前 `uptime`：`load average: 20.23, 16.44, 15.39`。
  - `export PATH=/usr/local/go/bin:$PATH && go build ./... && go vet ./... && go test ./... -count=1` 退出码 `0`：全部包 `ok`（根包 `14.327s`、`bridge` `13.392s`、`cmd/tracekit` `2.671s`、`sdk/go/tracekitx` `0.903s`）。
  - `PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python -q`：`Ran 408 tests in 22.950s` — `OK (skipped=23)`。

