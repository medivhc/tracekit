# 跨端契约矩阵（Go 核心 / Go SDK v0.4 / Python SDK / query CLI）

> 基准：Go SDK v0.4（[`sdk-api-v0.4.md`](sdk-api-v0.4.md)）是公开语义的权威；
> CLI 与 Python SDK 以其为准。
> 共享 fixture：[`testdata/contract-matrix.json`](../testdata/contract-matrix.json)

本矩阵把“同一份事件在不同入口下必须得到同一结果”的部分固定为一份 fixture，
并在 Go 核心、Go SDK、CLI、Python SDK 四处分别跑断言。相对时间、错误文本和
流式边界等只有一个入口才有的行为，放在各自的 surface 测试里，并在下表标注
“有意差异”。

任何修改字段算子、级别别名、时间窗或编码的行为，都必须同步更新 fixture 并让
四端测试同时通过，避免某一端“自洽但与其它端不兼容”。

## 1. 覆盖面

| 契约 | Go SDK v0.4 | Python SDK v0.4 | `tracekit query` CLI | 共享用例 / 备注 |
| --- | --- | --- | --- | --- |
| 字段存在 `k` / `!k` | `KVFilter{Op:"exists"/"!exists"}` | `parse_kv_filter("k"/"!k")` + `match_kv` | `--kv k` / `--kv '!k'` | `exists` / `not-exists` |
| 精确匹配 `=` / `==` | `Op:""` / `"="` | `parse_kv_filter` 归一化为 `op=""` | 同一 grammar；`==` 是 `=` 的别名 | `eq-number` / `eq-double` / `eq-double-string` |
| 不等 `!=`（缺键算不等） | `matchKV` 缺键返回 true | `match_kv` 同 | `--kv k!=v` | `ne-number` / `not-equal-bool` / `missing-ne` |
| 子串 `~` / `!~`（缺键算不包含） | `strings.Contains` | `in` | `--kv k~s` / `k!~s` | `substring` / `not-substring` |
| 数值/时长排序 `> >= < <=` | 数字或 Go duration；非数字不匹配 | 数字或 Go-style duration（ns 基准） | 同一 grammar | `duration-*` / `int-gte` / `float-*` / `nonnumeric-order` |
| 布尔/字符串/带空格值 | JSON bool/string 字符串化 | 同 | 同 | `bool-*` / `string-with-space` |
| 多字段 AND | `KV` 切片逐条 AND | `scan(kv=[...])` | 重复 `--kv` | `and-status-path` / `duration-range` |
| 事件精确/glob | `QueryFilter.Event` + `path.Match` | `scan(event=...)` + 统一 glob | `--event` | `event_patterns` |
| 级别别名 | 核心 `ParseLevel` 大小写敏感；SDK 入口归一 | `try_parse_level` 小写归一 | `--level` 小写归一 | `warning/err/critical/crit` 均可用；`WARN` 只在 CLI/Python 可用 |
| 相对时间 | 不收字符串；调用方传 `time.Time` | 不收字符串；调用方传 `since/until` | `--since/--until/--last` 支持 `now/today/yesterday`、`10m`、`1h30m`、纯整数 Unix | 纯整数按 Unix；带单位按“多久以前” |
| 时间边界 | `Since` 含、`Until` 含 | `since`/`until` 含 | 同 | `inclusive_time_window` |
| 配置错误 | `errors.Is(err, ErrInvalidConfig)` | 抛 `ErrInvalidConfig`（`ValueError` 子类） | 退出码 1 + `tracekit <cmd>:` | Python 保持向后兼容 |
| 关闭后 flush | `ErrClosed` | `ErrClosed` | N/A（每次进程） | 两端文案均为 `tracekit: closed` |
| 关闭后 emit | 计数 `Stats.Rejected` | 计数 `stats().rejected` | N/A | 关闭水位后不写 ring |
| 查询错误 | `tracekitx: query:` 前缀 + `%w` | `QueryError` 带 `<path>:<line>` 与底层原因 | `tracekit query:` 前缀 | CLI 参数/路径/数据错误 1；未知或缺少子命令 2 |
| 8 MiB 行上限 | 文件/stdin 均为 8 MiB | `MAX_LINE_BYTES` 同 | 同 | 超限报 `line exceeds` / `line too long` |
| 文件尾部半行 | 忽略 | `scan` 忽略 | 忽略 | 写者可能尚未写完 |
| stdin 尾行无换行 | N/A（Go SDK 读文件） | N/A | 仍解码 | pipe EOF 是最终边界 |
| 坏行 | `SkipBad=false` 返回 `path:line` | `scan` 同；`load_events` 宽松跳过 | 同；`--skip-bad` 跳过 | `skip_bad` 同时跳过超长行 |
| `--limit` 跨文件 | `QueryFilter.Limit` | `scan(limit=)` | `--limit` | 命中计数跨段 |
| 空目录 | 返回空结果 | 返回空迭代 | 返回空结果（合法） | 缺失路径仍是错误 |
| NDJSON 顶层字段 | 固定顺序 `v,ts,ts_ns,level,trace,span,parent,event,kv` | 同顺序；`to_dict()` 同 | 读取时忽略未知字段 | 任一侧改字段/顺序都会让 Go/Python 用例同时失败 |

## 2. 可执行用例

| Surface | 测试 |
| --- | --- |
| Go 核心 | [`contract_matrix_test.go`](../contract_matrix_test.go)：`TestContractMatrixFieldOperators`、`TestContractMatrixEventPatterns`、`TestContractMatrixCoreLevels` |
| Go SDK | [`sdk/go/tracekitx/contract_matrix_test.go`](../sdk/go/tracekitx/contract_matrix_test.go)：`TestSDKContractFieldOperators`、`TestSDKContractTimeWindowIsInclusive`、`TestSDKContractDefaultsToRuntimeDir`、`TestSDKContractQueryErrorSemantics`、`TestSDKContractCloseSemantics`、`TestSDKContractPythonFieldOperators` |
| CLI | [`cmd/tracekit/contract_matrix_test.go`](../cmd/tracekit/contract_matrix_test.go)：`TestCLIContractFieldOperators`、`TestCLIContractEventPatterns`、`TestCLIContractLevelAliases`、`TestCLIContractRelativeTime`、`TestCLIContractErrorSemantics`、`TestCLIContractStreamingBoundaries` |
| Python SDK | [`sdk/python/tests/test_contract_matrix.py`](../sdk/python/tests/test_contract_matrix.py)：`FieldOperatorMatrixTest`、`LevelMatrixTest`、`EncodingMatrixTest`、`StreamingBoundaryTest`、`ErrorSemanticsTest`、`TimeAndIdentityMatrixTest`；[`test_wire_alignment.py`](../sdk/python/tests/test_wire_alignment.py)：顶层字段顺序/类型、Go 行解码、未知字段忽略 |
| 双端字段对齐 | [`wire_alignment_test.go`](../wire_alignment_test.go)：`TestPythonSDKNDJSONFieldAlignment` 让 Go/Python 各写一个分段，逐行比较顶层 key 顺序并用 `DecodeLine` 读回 |

其中 `TestSDKContractPythonFieldOperators` 会让 Python SDK 用同一份 fixture 写出
NDJSON，再由 Go SDK 跑全部字段算子，确保编码端与读取端没有各自“自洽但互不
兼容”的实现；`test_contract_matrix.py` 的 `EncodingMatrixTest` 则验证 Python
自己编码后再用 Python 读端得到同一结果。

## 3. 有意差异（不是 bug）

1. **核心 `ParseLevel` 大小写敏感**：Go SDK 文档把归一化放在 CLI/环境变量层；
   Python 与 CLI 都会 `lower()`，所以 `WARN` 在 CLI/Python 可用、在
   `tracekit.ParseLevel` 不可用。fixture 用 `core_valid` 标记。
2. **Python `load_events` 宽松**：为兼容已有脚本，它跳过非法 JSON/超长行并忽略
   缺失目录。需要与 CLI 一致的严格诊断时用 `scan`。
3. **查询错误前缀**：Go SDK 用 `tracekitx: query:`，CLI 用 `tracekit <cmd>:`；
   Python 的 `QueryError` 直接携带 `<path>:<line>` 与底层异常链，便于 Python
   调用方按异常类型处理。
4. **相对时间只在 CLI**：Go/Python SDK 接收绝对时间，避免库层偷偷读时钟；
   CLI 的 `--since 10m` 表示 `now-10m`，纯整数 `0` 表示 Unix epoch。

## 4. 验证命令

```bash
# Go 核心 + CLI + Go SDK（含 Python 互操作）
go test ./...
go test . -run 'Contract' -v
go test ./cmd/tracekit -run 'Contract' -v
go test ./sdk/go/tracekitx -run 'Contract' -v

# Python（含共享 fixture）
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python -v
```
