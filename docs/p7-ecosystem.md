# P7 · SDK 生态迭代

> 分支：`p7-ecosystem`（基于 `main` `9f391ad`）
> 日期：2026-12-12　环境：Linux amd64，Go 1.23.1，Python 3.8.10
> 目标：示例工程 + 各语言 SDK 版本号统一 + T-07 集成审计整改回访。

## 1. 交付

| 路径 | 内容 |
| --- | --- |
| [`sdk/VERSION`](../sdk/VERSION) | Go/Python/CLI 的唯一版本源 |
| [`release_test.go`](../release_test.go) | 校验 Go、Python、CLI、文档与 `sdk/VERSION` 一致 |
| [`sdk/python/tests/test_version_sync.py`](../sdk/python/tests/test_version_sync.py) | Python 运行时与 CLI 版本一致性 |
| [`sdk/go/tracekitx/tracekitx.go`](../sdk/go/tracekitx/tracekitx.go) | `trace.start` 写 `sdk=go`、`version` |
| [`sdk/python/tracekit_embed/_tracer.py`](../sdk/python/tracekit_embed/_tracer.py) | `trace.start` 写 `sdk=python`、`version` |
| [`example/ecosystem`](../example/ecosystem) | Go gateway + Python worker 双语言示例工程 |
| [`docs/integration-audit-followup.md`](integration-audit-followup.md) | T-07 审计整改回访 |

## 2. 各语言 SDK 版本号统一

### 2.1 唯一版本源

`sdk/VERSION` 是唯一的版本源（当前 `0.2.0`）。各语言只保留一个可执行常量，
其余位置由测试保证同步：

| 位置 | 公开值 | 校验 |
| --- | --- | --- |
| `sdk/VERSION` | `0.2.0` | 根目录 `TestReleaseMetadata` |
| Go | `tracekit.Version` / `tracekitx.Version` | `TestReleaseMetadata`、`TestVersionMatchesModule` |
| Python | `tracekit_embed.VERSION` / `__version__` | `TestReleaseMetadata/python`、`test_version_sync.py` |
| Python 包 | `sdk/python/pyproject.toml` `version` | `TestReleaseMetadata/python` |
| CLI | `tracekit version` | `test_version_sync.py`（CI 设置 `TRACEKIT_BIN`） |
| 文档 | `README.md`、`sdk/README.md`、`sdk/python/README.md`、`docs/t06-python-sdk.md`、`docs/sdk-api-v0.2.md` | `TestReleaseMetadata` |

发版时改 `sdk/VERSION`、`version.go`、`_tracer.py`、`pyproject.toml` 四处；
任何一处漏改都会让 `go test ./...` 或 Python 测试失败，而不是等到 tag 后才发现。

### 2.2 事件里也能看到 SDK 版本

`trace.start` 现在固定写入：

```json
{"v":1,"event":"trace.start","level":"info","kv":{
  "service":"gateway","dir":"./out/ecosystem/gateway","persist":true,
  "sdk":"go","version":"0.2.0"
}}
```

Python 写 `"sdk":"python"`。这样混合语言目录可以直接按 SDK 版本审计：

```bash
tracekit query --dir /var/log/tracekit --event 'trace.start' --kv 'sdk=python'
tracekit query --dir /var/log/tracekit --event 'trace.start' --kv 'version=0.2.0'
```

字段是**新增**的 kv，NDJSON schema 仍为 `v:1`，旧读取方会忽略未知字段。

## 3. 示例工程：`example/ecosystem`

```text
example/ecosystem/
├── main.go       # Go gateway：tracekitx，一次 checkout 请求
├── worker.py     # Python worker：tracekit_embed，一次 job 处理
├── main_test.go  # 双语言 e2e：schema、trace/span、sdk/version
└── README.md
```

运行：

```bash
go run ./example/ecosystem
go run ./example/ecosystem -no-python   # 只跑 Go 侧
```

它做四件事：

1. Go gateway 写 `<root>/gateway/*.ndjson`；
2. 把内嵌的 `worker.py` 写到 `<root>/worker.py`，用 `PYTHONPATH=sdk/python`
   运行，写 `<root>/worker/*.ndjson`；
3. 用 `tracekit.Query` 分别读回两个项目目录；
4. 断言 schema `v=1`、非零 trace/span、请求内 trace 关联，以及两个
   `trace.start` 的 `sdk`/`version` 分别为 `go`/`python` 和同一个版本号。

`worker.py` 也可以直接运行，便于复制到真实 Python 服务：

```bash
PYTHONPATH=sdk/python python3 example/ecosystem/worker.py --dir ./out/ecosystem/worker
```

## 4. 集成审计整改回访

原审计（[`integration-audit-t07.md`](integration-audit-t07.md)，基线 `2c54526`）的
P0/P1 整改项回访结果：

| 项目 | 原结论 | 回访结论 | 关键证据 |
| --- | --- | --- | --- |
| tracekit | P0 `v0.2.0` 未发布 | ✅ 已发布 | `v0.2.0` tag；`sdk/VERSION`；P7 版检 |
| platoon | ❌ 0/3 未接入 | ✅ 已接入 | `51fa587`；`src/platoon/tracing.py`；`tests/e2e/test_tracing.py` |
| tun-cake | ✅ 4/4 | ✅ 仍达标 | `1648f44`；全量 `go test ./...` 通过；仍 vendored |
| agent-runtime | ✅ 4/4 | ✅ main 已接线 | `92a7a17`；全量测试通过；仍 `replace ../tracekit` |
| fwdstack | ⚠️ 包内达标 | ⚠️ 仍部分 | `99af061`；CLI 仍是配置工具；v0.1.0 |
| certwarden | ✅ 6/6 | ✅ 仍达标 | `3b074e3`；tracing 相关测试通过；v0.1.0 |

完整证据、剩余缺口和复现命令见
[`integration-audit-followup.md`](integration-audit-followup.md)。

## 5. 验证

```bash
go build ./...                       # OK
go vet ./...                         # OK
go test ./... -count=1               # OK（含 example/ecosystem）
go test -race ./... -count=1         # OK

go build -o /tmp/tracekit ./cmd/tracekit
PYTHONPATH=sdk/python TRACEKIT_BIN=/tmp/tracekit \
  python3 -m unittest discover -s sdk/python/tests -t sdk/python -q
# Ran 55 tests ... OK
```

审计回访时额外跑了五项目：

```text
platoon       tests/e2e/test_tracing.py   2 passed
tun-cake      go test ./...               PASS
agent-runtime go test ./...               PASS
fwdstack      go test ./...               PASS
certwarden    tracing 相关包/命令          PASS
```

certwarden 全量测试有 3 个 `TestDoctor*` 失败，原因是回访环境 `/tmp` 可用空间
低于 512 MiB 的磁盘阈值，与 tracekit 无关；`internal/tracing`、`internal/api`、
`internal/acme`、`internal/certrepo`、`internal/backup`、`cmd/warden-server`
的 tracing 子集全部通过。

## 6. 复现

```bash
# 只跑双语言示例
go test ./example/ecosystem -count=1 -v

# 只校验版本统一
go test -run 'TestReleaseMetadata|TestVersionMatchesModule' -count=1 .
PYTHONPATH=sdk/python python3 -m unittest \
  discover -s sdk/python/tests -t sdk/python -p 'test_version_sync.py' -v
```
