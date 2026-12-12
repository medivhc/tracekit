# T-02 产品化冲刺（v0.2 缺口补齐与接入反馈）

> 分支：`t02-productize`（从 `origin/main` `18bc50e` 新建，含 t09/p16 合入）
> 范围：按 README/CHANGELOG 审计 v0.2 文档与错误语义，补齐跨端契约矩阵，
> 并处理五项目接入反馈中可直接在 tracekit 侧改进的 API 痛点。
> 约束：不动 `main`、不移动 `v0.2.0` tag；所有改动配回归测试。

## 1. 审计结论

| 项目 | 结论 | 处理 |
| --- | --- | --- |
| 版本号 | `sdk/VERSION`、Go/Python 常量、`pyproject.toml`、README banner、发布说明一致 | 无需修改，`TestReleaseMetadata` 继续守卫 |
| 文档索引 | 主入口与链接完整，但跨端契约矩阵只存在于独立分支 | 新增并接入索引 |
| 跨端契约 | Go 核心/Go SDK/CLI/Python 缺少共享 fixture，语义漂移无法被一次发现 | 新增 `testdata/contract-matrix.json` + 四端测试 |
| CLI 错误处理 | `stats` 把缺失目录误报为“无分段”；`tail --follow=false` 静默成功；`bridge query/stats/info` 会偷偷创建空库 | 统一为可诊断错误 |
| CLI 语法 | `==` 别名、`--since 0`、显式 `--agg-field` 缺少 `--agg` 的行为不一致 | 已由 t09/p16 合入，本分支保留四端契约回归 |
| Python 错误语义 | 配置错误只抛 `ValueError`，与 Go `ErrInvalidConfig` 无法按类型对齐 | 新增 `ErrInvalidConfig`（`ValueError` 子类） |
| Python 时长 | `parse_duration` 只支持单一后缀，`1h30m` 抛错 | 支持复合 Go-style 时长 |
| Python emit kwargs | `emit(**kv)` 把已类型化的 `Dur` 重新包成字符串，`--agg` 出现 `samples=0` | 保留 `Field` 类型并加回归 |

## 2. 跨端契约矩阵

fixture：[`testdata/contract-matrix.json`](../testdata/contract-matrix.json)
说明：[`contract-matrix.md`](contract-matrix.md)

- 共享同一份事件、字段算子、事件 glob 与级别别名用例；
- 四端测试：
  - Go 核心：`contract_matrix_test.go`
  - Go SDK：`sdk/go/tracekitx/contract_matrix_test.go`
  - CLI：`cmd/tracekit/contract_matrix_test.go`
  - Python：`sdk/python/tests/test_contract_matrix.py`
- `TestSDKContractPythonFieldOperators` 用 Python 编码、Go SDK 读取，验证两端
  编码/解码互操作；Python 自身的 `EncodingMatrixTest` 验证写后读回。
- 有意差异（核心级别大小写、`load_events` 宽松、错误前缀、相对时间只在 CLI）
  已写入契约文档，避免被误判为回归。

## 3. 错误处理与 API 改进

### CLI

- `stats --dir <missing>` / `--file <missing>`：报 `--dir`/`--file` 错误；
  已存在但为空的目录仍返回合法的零统计（与 `query` 一致）。
- `tail --follow=false`：快照模式校验源路径；follow 模式保持宽松，允许目录或
  分段稍后出现。
- `bridge query|stats|info`：数据库不存在时报错并提示先运行
  `tracekit bridge sync`；只有 `sync` 会创建文件。
- `--since 0` 按 Unix epoch 解析（之前会被 `time.ParseDuration("0")` 当成 now）。
- `==` 作为 `=` 的正式别名；显式传 `--agg-field` 但缺 `--agg` 立即报错。

### Python SDK

- `ErrInvalidConfig`：`Tracer(Config(...))` 的负容量/分段/刷新间隔，以及
  `Config.from_env` 的非法级别/数值/时长，统一抛该哨兵；仍是 `ValueError`
  子类，旧代码不受影响。
- `parse_duration("1h30m")` / `"1m30s"` 等复合时长按 Go `time.ParseDuration`
  语义求和；裸数字仍表示秒。
- `emit(..., dur=Dur("dur", 0.012))` 与 `**kv` 展开时保留已类型化字段，不再
  退化成字符串。

## 4. 五项目接入反馈的处理边界

| 反馈 | tracekit 侧处理 | 项目侧仍需处理 |
| --- | --- | --- |
| fwdstack CLI stub | 不改 API；示例与错误语义已覆盖 | fwdstack 补 CLI 子命令 |
| tun-cake vendored SDK | 跨端契约矩阵固定线格式 | tun-cake 切换安装版/更新 vendored 副本 |
| agent-runtime `replace ../tracekit` | 版本与接口保持兼容 | 改为版本化依赖 |
| certwarden pin v0.1.0 | 文档标注 v0.2 行为 | 升级依赖并回归 |
| platoon Python 写入 | 错误语义/时长/kwargs 修复 | 保持 vendored fallback 与安装版一致 |

## 5. 验证

```bash
go build ./...
go vet ./...
go test ./... -count=1
go test -race ./... -count=1

go build -o /tmp/tracekit ./cmd/tracekit
PYTHONPATH=sdk/python TRACEKIT_BIN=/tmp/tracekit \
  python3 -m unittest discover -s sdk/python/tests -t sdk/python
```

本分支验证结果：Go 全量、race、Python 80 个测试全部通过；
`TestReleaseMetadata`、`TestDocsLinkIntegrity`、`TestDocsIndexCoversAllDocs`、
`TestDocsIndexNavigation` 均为绿色。
