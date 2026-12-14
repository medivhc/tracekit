# P50 · v0.5.0 发布产物与接入示例复核

> 任务：cl-w12 / P-50；分支：`p50-release-verify`
> 基线：`v0.5.0` tag（提交 `2b84863`）
> 复核对象：`origin/main@c058c11`（P49 文档回访之后的 main）
> 执行环境：Go 1.23.1 · Python 3.8.10 · Linux amd64 · 2026-12-14

本轮以已推送的 `v0.5.0` tag 为基线，核对版本源、CHANGELOG、README 与
文档站首页是否仍指向同一个版本，并按[五项目接入指南](adoption/README.md)
复跑 Go/Python SDK 的端到端示例，最后执行发布与文档门禁。

**结论：版本面、发布说明、README、docsite 首页四处一致；五项目接入示例
5/5 通过；`go build/vet/test`、六平台打包、Python SDK 与文档站门禁全部通过。
另有 1 个发布流程观察项：远端 `v0.5.0` 实际是轻量 tag，而 P48 文档要求
annotated tag；内容与版本没有差异，详见 §3。**

## 1. 基线与差异

| 项目 | 值 |
| --- | --- |
| 发布 tag | `v0.5.0` |
| tag 指向提交 | `2b84863672e6506101ecdc40b175b30f8fccb9f3` |
| tag 提交标题 | `W-48/P-48: release: finalize v0.5.0 and prepare semantic tag (p48-v05-final)` |
| 复核分支 | `p50-release-verify`（从 `origin/main` 新建） |
| `origin/main` | `c058c11`（P49 接入指南回访） |
| tag 之后到 main 的差异 | 仅 `docs/adoption/*`、`docs/integration-guide-v2.md`、`docs/wt-adoption-kit-v2.md`、`docs_adoption_consistency_test.go` 与 `example/adoption/agent-runtime/main.go`；未触碰任何版本源 |

`git diff --quiet v0.5.0 HEAD` 对 `sdk/VERSION`、`version.go`、
`sdk/python/pyproject.toml`、`sdk/python/tracekit_embed/_tracer.py`、
`README.md`、`CHANGELOG.md`、`docs/index.md`、`docs/releases/v0.5.0.md`
与 `mkdocs.yml` 均无差异，说明当前 main 仍与发布 tag 保持同一版本面。

## 2. 版本号与发布产物一致性

### 2.1 版本源

| 面 | 文件 / 命令 | 实测 | 结果 |
| --- | --- | --- | --- |
| 唯一版本源 | `sdk/VERSION` | `0.5.0` | ✅ |
| Go 核心 | `version.go` → `tracekit.Version` | `0.5.0` | ✅ |
| Go SDK | `sdk/go/tracekitx/version.go` | `const Version = tracekit.Version`（解析为 `0.5.0`） | ✅ |
| Python 包 | `tracekit_embed/_tracer.py` → `VERSION` | `0.5.0` | ✅ |
| Python 分发元数据 | `sdk/python/pyproject.toml` → `[project].version` | `0.5.0` | ✅ |
| Python 导入 | `python3 -c 'import tracekit_embed; print(tracekit_embed.__version__)'` | `0.5.0` | ✅ |
| CLI | `tracekit version` | `tracekit 0.5.0` | ✅ |
| Go module 声明 | `go.mod` | `module medivhc/tracekit`；Go module 不含版本字段，版本由 `v0.5.0` tag 提供 | ✅（无字段可漂移） |

### 2.2 CHANGELOG、README 与 docsite 首页

| 面 | 检查点 | 实测 | 结果 |
| --- | --- | --- | --- |
| CHANGELOG | 顶层已发布日期条目 | `## [0.5.0] - 2026-12-14` | ✅ |
| CHANGELOG | 当前版本链接 | `[Unreleased]` 对比 `v0.5.0...HEAD`，`[0.5.0]` 对比 `v0.4.0...v0.5.0` | ✅ |
| README | 徽章 | `version-0.5.0-blue.svg`，链接 `releases/tag/v0.5.0` | ✅ |
| README | 当前版本横幅 | `当前版本：**v0.5.0**` | ✅ |
| README | 安装片段 | Go `require/replace v0.5.0`、Python `@v0.5.0#subdirectory=sdk/python`、`go install ...@v0.5.0` | ✅ |
| docsite 首页 | 当前版本横幅 | `当前版本：**v0.5.0**`（并注明 `sdk/VERSION` 是唯一版本源） | ✅ |
| docsite 首页 | 发布说明链接 | `releases/v0.5.0.md` | ✅ |
| 发布说明 | `docs/releases/v0.5.0.md` | 存在，标题 `# tracekit v0.5.0` | ✅ |

### 2.3 打包产物

`./scripts/verify-release.sh --out /tmp/p50-release` 按 tag 工作流构建了六个
目标，并生成、校验 `SHA256SUMS`：

```text
tracekit_0.5.0_linux_amd64
tracekit_0.5.0_linux_arm64
tracekit_0.5.0_darwin_amd64
tracekit_0.5.0_darwin_arm64
tracekit_0.5.0_windows_amd64.exe
tracekit_0.5.0_windows_arm64.exe
verify-release: OK (v0.5.0, 6 target(s), /tmp/p50-release)
```

主机产物自报版本与 `sdk/VERSION` 一致：`tracekit 0.5.0`。

### 2.4 自动化元数据门禁

```bash
go test . -run 'TestReleaseMetadata|TestV04ReleaseArtifacts|TestDocsIndex|TestMkdocs' -count=1 -v
```

`TestReleaseMetadata`（版本源、SDK 文档、docsite 首页、CHANGELOG、README、
release notes、安装片段、workflows、releasing assets）、
`TestV04ReleaseArtifacts`、`TestDocsIndexCoversAllDocs`、
`TestMkdocsSiteConfig` 全部 PASS。

## 3. Tag 观察项

`v0.5.0` 已在远端存在且指向 `2b84863`，但对象类型是 **commit（轻量 tag）**：

```text
git ls-remote --tags origin 'v0.5.0*'
2b84863672e6506101ecdc40b175b30f8fccb9f3  refs/tags/v0.5.0

git cat-file -t v0.5.0
commit
```

远端没有 `refs/tags/v0.5.0^{}` peel 行，确认不是 annotated tag。这与
[`docs/p48-v05-final.md`](p48-v05-final.md) 发布清单中的
`git cat-file -t v0.5.0 # 必须输出 tag` 不一致。

- 影响：**不影响**版本内容、产物字节或 GitHub Release 指向；六平台资产与
  CLI 自报版本均正确。
- 建议：是否把已发布 tag 重打为 annotated 由发布负责人决定；移动已推送
  tag 会影响下游校验与缓存，不建议在普通迭代中自动处理。若后续发布流程
  强制 annotated，可在 `scripts/verify-release.sh` 增加对象类型断言，把问题
  拦截在推送前。
- **P51 已落地**：新增 [`scripts/verify-tag.sh`](../scripts/verify-tag.sh) 与
  `scripts/verify-release.sh --tag-check`，拒绝轻量 tag、版本不匹配、空注解
  和不在 HEAD 历史内的 tag；已发布 `v0.5.0` 保持不动。见
  [P51 tag 门禁](p51-tag-gate.md)。

## 4. 接入方指南端到端复跑

按 [`docs/adoption/README.md`](adoption/README.md) 的“自验”路径执行：

```bash
go test ./example/adoption/... -count=1 -v
```

结果：

| 检查 | 结果 |
| --- | --- |
| `TestGuidesEmbedRunnableCode`（5 份指南片段 == 可运行源码） | 5/5 PASS |
| `TestDocumentedCommands`（tun-cake / agent-runtime / fwdstack / certwarden） | 4/4 PASS |
| `TestPlatoonGuidePython`（Python SDK 写 NDJSON，Go query 读回） | PASS |
| 各 `example/adoption/<project>` 包内指南测试 | 全部 PASS |

### 4.1 手工命令与事件计数

在同一临时根目录下按指南默认命令逐个运行，退出码均为 0；随后用同一个
`tracekit stats --dir <dir> --by event` 读取落地事件：

| 项目 | 命令 | 事件数 | 关键事件（计数） |
| --- | --- | ---: | --- |
| tun-cake（Go） | `go run ./example/adoption/tun-cake -dir <dir>` | 41 | `queue.enqueue=16`、`queue.dequeue=12`、`queue.drop=4`、`trace.start/stop` |
| agent-runtime（Go） | `go run ./example/adoption/agent-runtime -dir <dir>` | 15 | `tool.result=1`、`provider.response=1`、`session.create=1`、`trace.start/stop` |
| fwdstack（Go） | `go run ./example/adoption/fwdstack -path <dir>/trace.ndjson` | 10 | `udp.deliver=1`、`route.add=1`、`route.lookup_miss=1`、`trace.start/stop` |
| certwarden（Go） | `go run ./example/adoption/certwarden -dir <dir>` | 29 | `acme.issue.done=2`、`http.request.end=2`、`process.stop=1` |
| platoon（Python） | `PYTHONPATH=sdk/python python3 example/adoption/platoon/main.py --dir <dir>` | 12 | `acceptance.result=2`、`pipeline.stage.end=2`、`task.dispatch=1`、`lifecycle.stop=1` |

Go 与 Python 示例共用同一套 NDJSON 查询路径；上表的计数由仓库内构建的
`tracekit stats` 读取，说明两端写出的分段都能被 CLI 正常解析。

### 4.2 错误与降级路径

指南中的失败命令由示例包测试覆盖并通过：

- `agent-runtime`：`TestGuideErrorPath`（错误路径事件）。
- `certwarden`：502 证书签发失败与 HTTP 事件断言。
- `fwdstack`：`TestGuideDegradesWhenStorageIsUnavailable`（存储不可用时降级）。
- `tun-cake`：`-fail` 参数触发的队列失败事件。
- `platoon`：`pipeline.stage.end` 的 `dur` 必须是非负纳秒数值，且
  `lifecycle.start/stop`、`task.dispatch`、`acceptance.result` 均落盘。

## 5. 门禁结果

| 门禁 | 命令 | 结果 |
| --- | --- | --- |
| Go 编译 | `go build ./...` | ✅ |
| Go 静态检查 | `go vet ./...` | ✅ |
| Go 全量测试 | `go test -count=1 ./...` | ✅ 全部包通过 |
| 接入示例 | `go test ./example/adoption/... -count=1 -v` | ✅ 5 份指南 + 4 个 Go 命令 + Python platoon |
| 六平台打包 | `./scripts/verify-release.sh --out /tmp/p50-release` | ✅ 6 target + SHA256SUMS |
| Python SDK | `./scripts/verify-python-sdk.sh` | ✅ 315 tests OK（1 skipped），CLI stats/tail、导出字节对齐、异常路径与采样 smoke 均通过 |
| 文档链接/导航 | `./scripts/verify-docs.sh` | ✅ |
| 文档站构建 | `PYTHON=/tmp/t40-docsite-venv/bin/python ./scripts/verify-docsite.sh` | ✅ |

## 6. 结论

1. `v0.5.0` 的版本源、CHANGELOG、README 与 docsite 首页四处一致，当前
   `origin/main` 未在 tag 之后改动任何版本元数据。
2. 按接入方指南复跑的 Go（4 个项目）与 Python（platoon）端到端示例全部
   成功，关键事件可用 CLI 读回，失败/降级路径由示例包测试覆盖。
3. 发布门禁全绿；唯一观察项是 `v0.5.0` 实际为轻量 tag，与 P48 文档的
   annotated 要求不一致，建议由发布负责人决定是否在后续发布流程中收紧，
   本轮不移动已推送 tag。
