# 发布流程

> 适用：tracekit module + Go/Python SDK + CLI。版本遵循
> [Semantic Versioning](https://semver.org/spec/v2.0.0.html)，变更记录遵循
> [Keep a Changelog](https://keepachangelog.com/en/1.1.0/)。
> 事件 schema 版本（`Event.Version` / JSON `v`）独立演进，当前仍为 `1`。

## 1. 版本来源

一次发版必须同步以下位置；`TestReleaseMetadata` 会读取并校验它们：

| 位置 | 字段 |
| --- | --- |
| `version.go` | `tracekit.Version`（唯一事实来源） |
| `sdk/go/tracekitx/version.go` | `tracekitx.Version`（别名，必须相等） |
| `sdk/python/tracekit_embed/_tracer.py` | `VERSION` |
| `sdk/python/pyproject.toml` | `[project].version` |
| `CHANGELOG.md` | 最上方 `## [X.Y.Z] - YYYY-MM-DD` |
| `README.md` | `当前版本：**vX.Y.Z**`、版本徽章与安装片段 |
| `docs/sdk-api-vX.Y.md` | 当前 minor 契约 `当前 Version = "X.Y.Z"` |
| `docs/api-reference.md` + `docs/api-reference/*.md` | 当前版本、当前契约链接与 API 面 |
| `docs/releases/vX.Y.Z.md` | 本版本发布说明 |

`TestReleaseMetadata` 覆盖上表的版本字段；`TestV04ReleaseArtifacts` 另外把
README 的 shields.io 版本徽章、发布链接、Go `require`/`replace`、Python
`pip install` 与 `go install` 片段逐条对齐 `sdk/VERSION`。发版时如果只改了
其中一处，这两个测试会直接指出漂移的位置。

Go module 路径是 `medivhc/tracekit`，仓库 URL 是
`github.com/medivhc/tracekit`。下游通过 `replace` 消费：

```go
require medivhc/tracekit vX.Y.Z
replace medivhc/tracekit => github.com/medivhc/tracekit vX.Y.Z
```

因此发布说明必须写清这一点，不能建议直接 `go install ...@vX.Y.Z`。

## 2. 发版前检查

1. 从最新 `main` 建分支：`git switch -c t10-release-vX.Y.Z origin/main`。
2. 更新上表所有版本位置，并把 `CHANGELOG.md` 的 `[Unreleased]`（如有）
   收口为带日期的版本小节；API 参考页的“当前版本”和当前契约链接必须指向
   新 minor。
3. 新增 `docs/releases/vX.Y.Z.md`，至少包含亮点、安装、升级影响、验证命令。
4. 跑完整校验：

   ```bash
   go build ./...
   go vet ./...
   go test -count=1 ./...
   go test -race -count=1 ./...

   go test . -run 'TestReleaseMetadata|TestDocs' -count=1 -v

   go build -o /tmp/tracekit ./cmd/tracekit
   PYTHONPATH=sdk/python TRACEKIT_BIN=/tmp/tracekit \
     python3 -m unittest discover -s sdk/python/tests -t sdk/python -v

   # 或一条命令完成 Python import/核心调用/CLI 冒烟 + 上述套件
   ./scripts/verify-python-sdk.sh

   # 文档：链接/索引/mkdocs 导航 + 站点构建
   pip install -r requirements-docs.txt
   ./scripts/verify-docs.sh
   ./scripts/verify-docsite.sh

   # 性能：Go 热路径与 Python SDK 关键路径劣化 >10% 即失败
   ./scripts/bench-gate.sh

   # 打包：六平台二进制 + SHA256SUMS + host version 校验
   ./scripts/verify-release.sh

   # 接入面改动（SDK/事件/版本）：复核五个下游项目的 tracing 契约
   WT_ROOT=/path/to/repos ./scripts/wt-acceptance.sh --latest
   ```

   设置 `TRACEKIT_BIN` 后，Python 套件会额外运行 Go/Python/CLI 契约用例；
   未设置时这些用例跳过。CI 的 `bench-gate` 与 `Docs` job 是合并门禁，
   分支保护里应把它们设为 required check；`bench-gate` 失败时先复跑确认，
   不要通过改阈值绕过（见 [`bench/README.md`](../bench/README.md)）。

   把 `wt-acceptance.sh` 的结果写进
   [`adoption/wt-acceptance-v04.md`](adoption/wt-acceptance-v04.md)（下一版
   另建页面），并同步 `testdata/wt-acceptance-v04.json`；这样升级 pin 的 PR
   能同时留下行为与版本证据。

5. 从干净目录做一次消费者冒烟（不要依赖本地 `replace` 缓存）：

   ```bash
   tmp=$(mktemp -d)
   cd "$tmp"
   go mod init smoke
   go mod edit -require=medivhc/tracekit@vX.Y.Z
   go mod edit -replace=medivhc/tracekit=github.com/medivhc/tracekit@vX.Y.Z
   cat > main.go <<'EOF'
   package main
   import (
       "fmt"
       "medivhc/tracekit"
   )
   func main() { fmt.Println(tracekit.Version) }
   EOF
   go mod tidy && go run .
   ```

6. 确认 Release 说明里的命令可复制执行，且没有引用未发布的分支/临时路径。

## 3. 打 tag 与推送

只在待发布的提交上打一次 annotated tag；**不要移动或复用已推送的版本 tag**。

```bash
git tag -a vX.Y.Z -m "tracekit vX.Y.Z"
./scripts/verify-tag.sh                  # annotated、与 sdk/VERSION 一致、在 HEAD 历史内
git push origin t10-release-vX.Y.Z
git push origin vX.Y.Z
```

tag 必须是 `vX.Y.Z` 格式。`verify-tag.sh` 会拒绝轻量 tag（`git tag vX.Y.Z`
而不是 `git tag -a`）、版本不匹配、空注解和不在 HEAD 历史内的提交；
`scripts/verify-release.sh --tag-check` 也会在打包前调用同一检查。`.github/workflows/release.yml` 在 tag 推送后：

- 再跑一次 build/vet/test 和 Python SDK/CLI 契约测试；
- 校验 tag 与 `tracekit version` 输出一致，并重跑 `TestReleaseMetadata`；
- 交叉编译 Linux/macOS/Windows（amd64/arm64）；
- 生成 `SHA256SUMS`；
- 用 `docs/releases/vX.Y.Z.md` 创建 GitHub Release。

## 4. 发布后验证

```bash
git ls-remote --tags origin 'vX.Y.Z'

tmp=$(mktemp -d)
cd "$tmp"
go mod init verify
go mod edit -require=medivhc/tracekit@vX.Y.Z
go mod edit -replace=medivhc/tracekit=github.com/medivhc/tracekit@vX.Y.Z
go mod download medivhc/tracekit

# Python
python3 -m venv .venv
.venv/bin/pip install "git+https://github.com/medivhc/tracekit@vX.Y.Z#subdirectory=sdk/python"
.venv/bin/python -c 'import tracekit_embed; print(tracekit_embed.__version__)'
```

再检查 GitHub Release 的 6 个平台资产（Linux/macOS/Windows × amd64/arm64）
与 `SHA256SUMS` 均存在，且 Release 正文来自 `docs/releases/vX.Y.Z.md`。

## 5. 回滚与补丁

- 已推送的 tag 不删除、不重打；发现问题时发布下一个 patch（`vX.Y.(Z+1)`）。
- 若 Release 资产构建失败，修 CI/文档后用新 patch tag 重发；不要用
  `git tag -f` 覆盖已被下游引用的版本。
- 破坏性 Go API 变更必须进入下一个 minor，并按
  `docs/sdk-api-vX.Y.md` 的弃用策略保留至少一个 minor。
- NDJSON 字段或语义变更必须提升事件 schema `v`，不能静默修改。
