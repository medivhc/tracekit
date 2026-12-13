# T-41 · Go/Python 双 SDK 稳定性 sweep 与错误信息打磨

> 日期：2026-12-14
> 基线：`origin/main@6a5612a`（T-39/T-40 已合入）
> 范围：`t41-par-sdk`
> 相关页面：[SDK 缓存与批量导出](sdk-cache-export.md)、
> [W-T 回归与 SDK 稳定性（T-36）](t36-wt-regression.md)、
> [跨语言 NDJSON 线格式契约](sdk-wire-contract.md)、
> [SDK 快速开始 §7.1](sdk-quickstart.md#71-python-侧常见错误3-例)

T-41 不新增读写能力，也不改 NDJSON `v:1`。它做两件事：用重复进程确认
Go/Python 两个 SDK 在当前 `main` 上没有 flake 或 data race；把错误信息里
**回显用户输入**的部分收敛到统一上限，避免一次超长参数把日志刷成 MB 级。

## 1. 稳定性 sweep

入口仍是 [`scripts/sdk-stability.sh`](../scripts/sdk-stability.sh)，每轮启动
三个独立进程：

| 套件 | 命令 | 目的 |
| --- | --- | --- |
| `go-sdk` | `go test -count=3 ./sdk/go/tracekitx` | 包内测试重复 3 次 |
| `go-sdk-race` | `go test -race -count=1 ./sdk/go/tracekitx` | 数据竞争 |
| `python-sdk` | `PYTHONPATH=sdk/python python -m unittest discover -s sdk/python/tests` | Python 全量 unittest（281 用例，22 skipped） |

```bash
export PATH=/usr/local/go/bin:$PATH
./scripts/sdk-stability.sh --iterations 10 --count 3 \
  --log-dir /tmp/t41-sdk-stability --json \
  > /tmp/t41-sdk-stability/summary.json
```

| 套件 | 运行 | PASS | FAIL | 通过率 | 耗时中位 | 范围 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `go-sdk` | 10 | 10 | 0 | 100.0% | 0.60 s | 0.53–1.09 s |
| `go-sdk-race` | 10 | 10 | 0 | 100.0% | 1.60 s | 1.55–2.14 s |
| `python-sdk` | 10 | 10 | 0 | 100.0% | 8.65 s | 8.21–14.64 s |
| **合计** | **30** | **30** | **0** | **100.0%** | — | — |

巡检期间共享主机 load average 约 **3–6**；Python 最慢一轮 14.64 s
仍是 PASS，失败日志目录为空。`summary.json` 的 `"ok": true` 可以作为
CI/发布前的机器可读门禁。

失败时脚本会保留每个套件的完整日志，并打印最后 80 行：

```bash
./scripts/sdk-stability.sh --iterations 3 --log-dir /tmp/t41-fail
```

## 2. 错误截断契约

目标不是“隐藏错误”，而是**限制回显的用户输入**。两类内容保持完整：

- **文件系统路径**：`Config.dir`、`--dir`、`--file`、`QueryError` 的
  `<path>:<line>`。错误必须能指出具体文件，否则无法修复。
- **分段内容**：坏行只带行号与格式说明；不把整行 NDJSON 复制进错误。

其余“因为非法才被回显”的值统一裁剪到 **120 UTF-8 字节**，超长时追加
`...`，且不会切断多字节 rune。短值保持原样（Go `%q`、Python `repr()`），
所以既有错误文案和测试不变。

| 语言/入口 | 实现 | 覆盖值 |
| --- | --- | --- |
| Go 核心 | `diag.Quote`（`internal/diag/diag.go`） | `ParseID`/`ParseTime` 输入、导出格式、CSV 列 |
| Go SDK | `diag.Quote`（`internal/diag/diag.go`） | `*_TRACE_LEVEL/CAPACITY/SEGMENT_BYTES/FLUSH`、`agg`、`group_by`、字段预算的 key |
| Go CLI | `quoteDiag`（`cmd/tracekit/diag.go`，委托 `internal/diag`） | `--event` glob、`--level`/`--levels`、`--kv`、`--last`/相对时间、`--agg`/`--group-by`、`--format`/`--by`/`--project`、未知子命令 |
| Python | `error_value`（`_errors.py`） | id、duration、time、level、导出格式/CSV 列、`agg`/`group_by`、`Config.from_env` |

示例：

```go
_, err := tracekit.ParseID(strings.Repeat("x", 4096))
// tracekit: parse id "xxxxxxxx...xxx": want decimal or 0x-prefixed hex: invalid syntax
```

```python
from tracekit_embed._errors import MAX_ERROR_VALUE_BYTES, error_value

assert MAX_ERROR_VALUE_BYTES == 120
assert error_value("loud") == "'loud'"
assert error_value("x" * 4096).endswith("...'")
```

同一类错误在 Go 和 Python 中都只保留“字段/值上限/修复方式”三部分，
`docs/sdk-quickstart.md` §7.1 的排障表已补一行说明。

## 3. 示例与 doc comment

- Go：新增 `ExampleParseID`，同时钉住成功值（`0x2a -> 42`）和失败文案；
  `Clip`、`New`、`Aggregate`、`Middleware` 的既有示例继续由
  `go test ./...` 编译执行。
- Python：`_errors.error_value` 增加 doctest，`_read`/`_tracer` 的既有
  doctest 仍在 `test_doctests.py` 中执行；模块列表新增 `_errors`，避免
  文档示例与实现漂移。
- 新增 `sdk/python/tests/test_error_truncation.py`（13 例），覆盖短值原样、
  长值上限、UTF-8 边界、读/写/导出三侧错误。
- Go 侧新增 `diag_test.go`、`sdk/go/tracekitx/diag_test.go`、
  `cmd/tracekit/diag_test.go`，逐层验证 120 字节上限与 `...` 标记。

## 4. 门禁与复现

```bash
export PATH=/usr/local/go/bin:$PATH

# 全量
go build ./... && go vet ./... && go test -count=1 ./...
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python
./scripts/verify-docs.sh

# 错误截断
go test -count=1 -run 'TestQuoteDiagnostic|TestNormalizeExport|TestNormalizeCSV|ExampleParseID' .
go test -count=1 -run 'TestErrValue|TestInitFromEnvClips|TestAggErrors' ./sdk/go/tracekitx
go test -count=1 -run 'TestQuoteDiag|TestFilterErrors' ./cmd/tracekit
PYTHONPATH=sdk/python python3 -m unittest sdk/python/tests/test_error_truncation.py -v

# 稳定性 sweep
./scripts/sdk-stability.sh --iterations 10 --count 3 --json
```

## 5. 剩余风险

- **共享主机噪声**：`TestEmitHotPathBudget` 在 load average > 9 时会超过
  200 ns/op；这是热路径基准对调度抖动的敏感性，不是本分支引入的分配或
  逻辑回归。发布门禁应在空闲机器或固定 CPU 配额上跑。
- **路径不裁剪**：极长路径仍会完整出现在错误里。这是有意的取舍；如果
  下游有日志字段上限，应在采集端再截断。
- **仅回显值**：`strconv`/`encoding/json` 等库错误若自带输入片段，本分支
  已改为重建原因（如 `ParseID` 的 `invalid syntax`/`value out of range`）；
  新增错误路径仍应遵守同一规则。
