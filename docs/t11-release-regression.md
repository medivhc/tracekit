# T-11 · v0.2.0 发布收尾与回归验收

> 分支：`t11-release-regression`（基于 `t10-release-v02`，含 T-09/T-10）
> 日期：2026-12-12　环境：Linux amd64，Go 1.23.1，Python 3.8.10
> 目标：发布元数据回归、bridge 长跑稳定性、Go/Python/CLI 契约、
> 五项目接入文档按 `wt-tracekit` 实测更新。

## 1. v0.2.0 发布回归

### 1.1 tag

| 检查 | 结果 |
| --- | --- |
| tag 类型 | annotated tag `v0.2.0`（远端对象 `9ddc4f6`） |
| 指向提交 | `c46a5a0`（T-10 release 提交） |
| 与 `tracekit version` | `tracekit 0.2.0`，一致 |
| 是否移动/重打 | **否**；按 `docs/releasing.md` 只追加 patch 版本 |

tag 已随 T-10 推送，本次只读核验，不重打、不移动。

### 1.2 元数据

`TestReleaseMetadata` 在原有 Python/CHANGELOG/README/SDK 契约/发布说明检查
之外，新增：

- `readme install`：Release 链接、`SHA256SUMS`、Go `replace`、Python
  `pip install git+...#subdirectory=sdk/python`、`go install` 限制说明、
  六平台二进制说明；
- `workflows`：Release 必须由 `v*` tag 触发、校验版本、跑 race 与
  `TestReleaseMetadata`、跑 Python 契约测试、构建
  linux/darwin/windows × amd64/arm64、生成 `SHA256SUMS`、用
  `docs/releases/vX.Y.Z.md` 发布；CI 必须包含 Python 契约任务；
- `releasing assets`：发布后检查 **6 个平台资产**（原文写 5 个，已修正）。

### 1.3 workflow 变更

| 文件 | 变更 |
| --- | --- |
| `.github/workflows/ci.yml` | 新增 `python-sdk` job：构建 CLI → `TRACEKIT_BIN` + `PYTHONPATH=sdk/python` 跑 Python 套件 |
| `.github/workflows/release.yml` | 增加 `setup-python`、`go test -race`、`TestReleaseMetadata`、Python SDK/CLI 契约测试 |
| `docs/releasing.md` | 发版前命令加入 Python 契约测试；平台资产 5 → 6；补充 release workflow 校验项 |

安装文档（`README.md`、`docs/releases/v0.2.0.md`）经核对与 v0.2.0 实际模块
路径、Release 资产、Python 子目录安装方式一致，未改动内容。

## 2. bridge 长时间运行稳定性

新增 `bridge/stability_test.go`，覆盖三类长期运行风险：

| 用例 | 场景 | 断言 |
| --- | --- | --- |
| `TestOpenConcurrentWAL` | 6 个 Store 同时 Open 同一 DB，并各自 Sync | Open 的 WAL `SQLITE_BUSY` 重试生效；schema 只建一次；6 行都在；`journal_mode=wal` |
| `TestLongRunningIncrementalSync` | 60 轮追加（600 事件），每 25 轮重开 Store，另开只读连接持续 Query | 每轮只插入新增行、无重复；重开后不重放；最终行数/唯一 source offset 都等于 600 |
| `TestSyncRecoversAfterAbruptKill` | 子进程 `BatchSize=1` 摄入 12,000 行，30ms 后 SIGKILL，父进程重开续跑 | WAL 自动恢复；续跑后恰好 12,000 行；`COUNT(DISTINCT source,line_offset)=12000`（无重复无丢失）；所有 raw 行仍可解码 |

为什么要 SIGKILL：`Sync` 每个 batch 在同一个 SQLite 事务里写 events +
ingest_state。进程被强杀时事务要么已提交、要么回滚；重跑依靠持久化 offset
做幂等续传。测试正是验证“半途崩溃 → 重开 → 恰好一次”。

运行：

```bash
go test ./bridge -run 'TestOpenConcurrentWAL|TestLongRunningIncrementalSync|TestSyncRecoversAfterAbruptKill' -count=1
go test -race ./bridge -run 'TestOpenConcurrentWAL|TestLongRunningIncrementalSync|TestSyncRecoversAfterAbruptKill' -count=1
```

## 3. Go/Python SDK 与 CLI 契约

### 3.1 Go 侧 `contract_test.go`

| 用例 | 内容 |
| --- | --- |
| `TestCLIVersionMatchesSDKs` | CLI `version`、`tracekit.Version`、Python `VERSION`、`pyproject.toml` 四处一致 |
| `TestWireSchemaSharedBySDKs` | Go 与 Python 写出的每一行都含相同的 9 个顶层字段；`v=1`；`ts` 可解析 RFC3339Nano；`trace/span/parent` 为 `0` 或 `0x...` |
| `TestCLIConsumesPythonSDKEvents` | Python fixture → CLI 的 logfmt、`kv dur>=1ms`、`--agg avg`、`stats --json`、jsonl 全链路 |
| `TestCLIConsumesGoSDKEvents` | Go SDK 事件 → CLI 输出与进程内 `tracekit.Query` 顺序/时间戳一致；`sum/avg/p95` 与期望值一致；`status>=502` 只命中一条；`stats --by event` 计数正确 |

### 3.2 Python 侧 `sdk/python/tests/test_cli_contract.py`

设置 `TRACEKIT_BIN` 后由 Python 直接调用 CLI：

- `version` 与 `tracekit_embed.VERSION` 一致；
- Python 写出的 `cli.job` 事件可被 `query --event/--kv/--agg` 读取，
  `avg dur=2000000`；
- 非法 `--agg median` 返回非零并带可读错误；
- `stats --json` 能统计 Python 事件与 warn 级别。

未设置 `TRACEKIT_BIN` 时用例跳过；CI 的 `python-sdk` job 会构建并设置它。

运行：

```bash
go build -o /tmp/tracekit ./cmd/tracekit
PYTHONPATH=sdk/python TRACEKIT_BIN=/tmp/tracekit \
  python3 -m unittest discover -s sdk/python/tests -t sdk/python -v
```

## 4. 五项目接入文档

`docs/integration-guide-v2.md` 按五个项目 `wt-tracekit` 分支的实际代码重写：

- 每个项目给出实现文件、真实事件名、配置项、测试函数与排障命令；
- platoon 改为 Python SDK（vendored `tracekit_embed`），默认关闭；
- tun-cake 标注 `third_party/tracekit` 与 `KitObserver` 热路径；
- agent-runtime 标注 `AGENT_TRACE*` 前缀与 `replace ../tracekit`；
- fwdstack 明确“包级已接线、CLI 仍是 stub”；
- certwarden 列出 ACME/certrepo/backup/http middleware 事件；
- 新增“已知差异与后续”表：合并状态、默认目录、fwdstack CLI、依赖方式。

截至巡检（2026-12-12）：

| 项目 | wt-tracekit | 合并状态 |
| --- | --- | --- |
| platoon | `625ae7d` | 未合入 main |
| tun-cake | `9d36a3b` | 已合入 main |
| agent-runtime | `032d9ec` | 未合入 main |
| fwdstack | `de62409` | 已合入 main（CLI stub） |
| certwarden | `7e1e28a` | 已合入 main |

## 5. 验证

```bash
go build ./...
go vet ./...
go test ./... -count=1
go test -race ./... -count=1

go build -o /tmp/tracekit ./cmd/tracekit
PYTHONPATH=sdk/python TRACEKIT_BIN=/tmp/tracekit \
  python3 -m unittest discover -s sdk/python/tests -t sdk/python -v
```

结果见提交说明与会话【进度】报告。发布 tag 未改动，`main` 未推送。
