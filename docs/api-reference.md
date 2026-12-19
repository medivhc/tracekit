# tracekit API 参考

> 适用：`sdk/VERSION` 当前为 `0.5.0`；事件 schema 固定为 `v=1`。
> 本页是 API 参考的入口，按公开面拆成四页：核心 Go 包、Go embed SDK、
> Python SDK、CLI。各页给出符号、签名与参数；行为契约、兼容承诺和错误语义
> 以对应专项文档为准。

| 公开面 | 导入/命令 | 参考页 | 行为契约 |
| --- | --- | --- | --- |
| 核心 Go 包 | `medivhc/tracekit` | [核心包参考](api-reference/core.md) | [DESIGN](DESIGN.md) |
| Go embed SDK | `medivhc/tracekit/sdk/go/tracekitx` | [Go SDK 参考](api-reference/go-sdk.md) | [sdk-api-v0.5.md](sdk-api-v0.5.md) |
| Python SDK | `import tracekit_embed` | [Python SDK 参考](api-reference/python.md) | [Python README](../sdk/python/README.md) |
| CLI | `tracekit query/stats/tail/bridge` | [CLI 参考](api-reference/cli.md) | [query CLI 指南](query-cli-guide.md) |
| NDJSON 线格式 | Go/Python/CLI 共用 | [线格式契约](sdk-wire-contract.md) | [契约矩阵](contract-matrix.md) |

## 按任务选页

| 想做的事 | 先看 |
| --- | --- |
| 在 Go 服务里初始化、写事件、开 span | [Go SDK 参考](api-reference/go-sdk.md) |
| 自定义存储后端、只读查询分段、看 ring 统计 | [核心包参考](api-reference/core.md) |
| 在 Python 服务/脚本里读写同一批 NDJSON | [Python SDK 参考](api-reference/python.md) |
| 把 NDJSON 增量落入 SQLite，与 Go/CLI 共用历史库 | [Python SQLite 历史桥](python-sdk/bridge.md)、[Go SQLite 桥](p5-bridge.md) |
| 查日志、写管道、做聚合/导出 | [CLI 参考](api-reference/cli.md)、[查询示例索引](query-examples.md) |
| 确认跨语言字段顺序、错误文案和加法兼容 | [线格式契约](sdk-wire-contract.md) |

## 版本与兼容

- 模块版本以 [`sdk/VERSION`](../sdk/VERSION) 为唯一来源，当前为 `0.5.0`；
  Go 的 `tracekit.Version`、`tracekitx.Version`、Python 的
  `tracekit_embed.VERSION` 与 CLI `tracekit version` 都由它派生。
- 事件 schema 版本 `Event.Version`（JSON `v`）独立于模块版本，固定为 `1`。
- v0.5.x 只做加法：导出符号只增不减，NDJSON 顶层字段顺序和类型不变。
  破坏性变更必须进入下一个 minor，并至少保留一个 minor 的弃用期。
  当前契约见 [sdk-api-v0.5.md](sdk-api-v0.5.md)，v0.2 契约保留为
  [历史版本](sdk-api-v0.2.md)。
- 线格式与错误语义由
  [`wire_alignment_test.go`](../wire_alignment_test.go)、
  [`contract_matrix_test.go`](../contract_matrix_test.go) 和
  [`test_wire_alignment.py`](../sdk/python/tests/test_wire_alignment.py) 守卫。

## 验证

```bash
# 各端 API/字段契约
go test ./sdk/go/tracekitx -count=1
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python

# 版本/契约元数据与当前文档页
go test . -run 'TestReleaseMetadata' -v

# 文档链接、索引覆盖与查询示例索引
go test . -run 'TestDocs' -v
```
