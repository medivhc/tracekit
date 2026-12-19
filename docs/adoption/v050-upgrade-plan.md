# 五项目升级到 tracekit v0.5.0 计划

> 目标版本：**v0.5.0**（tag `2b84863`，2026-12-14，[发布说明](../releases/v0.5.0.md)）
> 覆盖：platoon · tun-cake · agent-runtime · fwdstack · certwarden
> 适用对象：各项目维护者。每一步都给出可复制的命令、风险点和验收命令。
>
> 截至本文写作（P50，2026-12-14），五仓 `origin/main` 的依赖 pin 仍是旧版本：
> platoon vendored `0.2.0`、tun-cake vendored `0.3.0`、agent-runtime `v0.2.0`、
> fwdstack `v0.1.0`、certwarden `v0.1.0`。本文的步骤都在对应仓库的临时
> worktree 上做过 dry-run（不提交、不推送下游），结果见 §7。
>
> **T-45 回访（2026-12-19）**：agent-runtime 已升到 `v0.5.0` 并接上
> `process.stop`，fwdstack 的 `cmd/fwdstack` daemon 模式已接 `trace.New`；
> 其余三个项目仍未升级。本文保留 P50 的升级步骤与历史 dry-run 记录，当前
> 逐项状态见 [`../t45-adoption-parity.md`](../t45-adoption-parity.md)。

## 0. 升级前先确认三件事

1. **确认 tag 与版本源一致**：

   ```bash
   tk=/path/to/tracekit
   git -C "$tk" fetch --tags
   git -C "$tk" rev-parse v0.5.0        # 2b84863672e6506101ecdc40b175b30f8fccb9f3
   cat "$tk/sdk/VERSION"                # 0.5.0
   grep 'Version = ' "$tk/version.go"   # 0.5.0
   ```

2. **确认从 GitHub 能取到模块**（Go 三个项目的 `replace` 都指向 GitHub）：

   ```bash
   go mod download github.com/medivhc/tracekit@v0.5.0
   ```

   tracekit 的模块路径是 `medivhc/tracekit`，第一段没有点，`go get
   medivhc/tracekit` 会报 malformed module path。三份 Go 项目的 `go.mod` 必须
   保留 `replace medivhc/tracekit => github.com/medivhc/tracekit v0.5.0`。

3. **确认兼容性预期**：

   - NDJSON schema 仍是 `v:1`，读侧（`query`/`stats`/`tail`/`Reader`）不用改；
   - v0.5.0 相对 v0.1–v0.4 的 Go/Python 公开 API **只增不减**；
   - 新增能力（段级索引、流式导出、字段预算、`tracekitx` 包装）都是可选的，
     升级依赖不会改变现有事件名、默认目录或关闭语义；
   - 唯一可见的字段级变化是 `EmitError` 在 160B 截断时追加
     `trunc_error=true`（短错误不新增字段），属加法。

## <a id="platoon"></a>1. platoon（Python，vendored fallback）

**现状**：`src/platoon/_vendor/tracekit_embed/` 是 v0.2.0 的源码副本（3 个
`.py`）；`platoon.tracing` 优先 `import tracekit_embed`，失败才回退 vendored。
生产通常用 `PLATOON_TRACE_DIR` / `PLATOON_TRACE=on` 开启。

**步骤**

1. 整目录替换 vendored 副本（v0.5.0 是 8 个模块，不能只换 `__init__.py`）：

   ```bash
   tk=/path/to/tracekit
   dst=src/platoon/_vendor/tracekit_embed
   find "$dst" -maxdepth 1 -name '*.py' -delete
   rm -rf "$dst/__pycache__"
   cp "$tk"/sdk/python/tracekit_embed/*.py "$dst"/
   cp "$tk"/sdk/python/tracekit_embed/py.typed "$dst"/
   ```

2. 更新 `VENDORED.md` 的版本与上游提交（保留文件用途说明）：

   ```text
   - 版本：`0.5.0`（上游提交 `2b84863`，2026-12-14）
   ```

3. （可选，推荐）改为安装版本化 SDK，逐步移除 vendored fallback：

   ```bash
   .venv/bin/pip install \
     "git+https://github.com/medivhc/tracekit@v0.5.0#subdirectory=sdk/python"
   ```

**风险**

- **只复制部分文件**：v0.5.0 新增 `_read.py`、`_index.py`、`_export.py`、
  `_errors.py`、`_budget.py`，缺任何一个都会 `ImportError`；必须整目录替换。
- **安装版遮蔽 vendored**：`platoon.tracing` 优先用已安装的 `tracekit_embed`。
  升级后确认实际加载路径（`python -c 'import tracekit_embed; print(
  tracekit_embed.__file__)'`），否则改的是副本、跑的是旧包。
- **陈旧 `__pycache__`**：删除后再跑测试，避免旧 `.pyc` 干扰。
- API 无删除；`Config.from_env(prefix, service=...)` 签名保持兼容。platoon
  要求 Python 3.11+，SDK 要求 3.8+，不冲突。

**验证**

```bash
PYTHONPATH=src .venv/bin/python -m pytest tests/e2e/test_tracing.py -q
PYTHONPATH=src .venv/bin/python -m pytest -q          # 全量
```

dry-run：tracing e2e **6 passed**（`origin/main@2451ffd`）。

## <a id="tun-cake"></a>2. tun-cake（Go，vendored 源码副本）

**现状**：`third_party/tracekit/` 是 v0.3.0 的 library-only 快照，带 `VERSION`
与 `UPSTREAM`（v0.3.0 当时未打 tag，副本来自 `main@ca49cef`）；
`tests/contract/tracekit_vendored_version_test.go` 校验 `tracekit.Version`、
`VERSION`、`go.mod` 的本地 replace 和 README；`scripts/check-vendored-tracekit.sh`
逐字节比对副本与上游。

**步骤**

1. 复制 v0.5.0 的根包非测试文件、`internal/tkwire` 和 **`internal/tktext`**：

   ```bash
   tk=/path/to/tracekit
   dst=third_party/tracekit
   for f in "$tk"/*.go; do
     case "$f" in *_test.go) ;; *) cp "$f" "$dst"/ ;; esac
   done
   mkdir -p "$dst/internal/tkwire" "$dst/internal/tktext"
   cp "$tk"/internal/tkwire/*.go "$dst/internal/tkwire"/
   cp "$tk"/internal/tktext/*.go "$dst/internal/tktext"/
   rm -f "$dst"/internal/*/*_test.go
   ```

2. 更新版本指针与 README：

   ```bash
   printf '0.5.0\n' > "$dst/VERSION"
   git -C "$tk" rev-parse v0.5.0 > "$dst/UPSTREAM"
   # README.tun-cake.md：v0.3.0 → v0.5.0，并把“tag 未发布、回退到 commit”
   # 改为“v0.5.0 是已发布 tag”
   ```

3. **保留 vendored 的最小 `go.mod`**（`module medivhc/tracekit` + `go 1.22`）。
   上游根 `go.mod` 的 `modernc.org/sqlite` 只被 CLI 使用，复制进来会把无关依赖
   带进 tun-cake。

4. 建议同步加固 `scripts/check-vendored-tracekit.sh`：它的“上游有、副本缺”
   检查目前只覆盖根包与 `internal/tkwire`，**发现不了 `internal/tktext`**。改成
   扫描所有 `internal/**/*.go`，或在列表里显式加上 `internal/tktext/*.go`，
   否则会出现“脚本 OK、编译失败”。

**风险**

- **`internal/tktext` 漏拷是最容易踩的坑**：v0.5.0 的 `export.go` 引入
  `medivhc/tracekit/internal/tktext`，只按旧脚本的范围复制会在
  `third_party/tracekit/export.go` 编译失败。
- **新增文件**：`export.go`、`index.go` 是 v0.5.0 新增的根包文件，必须一起拷；
  v0.3.0 的根包文件没有被删除。
- **tag 语义变化**：v0.3.0 没有 tag，脚本走 `UPSTREAM` 回退；v0.5.0 有 tag，
  脚本会优先用 tag。`UPSTREAM` 仍要写完整 40 位 SHA，作为无 tag 环境的兜底。
- **离线构建**：保留 vendored 是 tun-cake 的刻意选择；若改成
  `require v0.5.0 + replace`，离线 CI 必须有模块缓存。两种方式不要混用。

**验证**

```bash
TRACEKIT_SRC=$tk bash scripts/check-vendored-tracekit.sh
go build ./... && go vet ./...
go test ./tests/contract/ -run Vendored -count=1
go test ./internal/trace/... ./internal/engine/... -count=1
go test ./... -count=1                              # 全量
```

dry-run：首次按旧范围复制时 `go build` 因 `internal/tktext` 失败；补拷后
`check-vendored-tracekit.sh` **OK**，`go build`、契约测试、
`internal/trace` + `internal/engine` 全通过（`origin/main@334124c`）。

## <a id="agent-runtime"></a>3. agent-runtime（Go，`require` + `replace`）

**现状**：`go.mod` 是 `medivhc/tracekit v0.2.0` +
`replace ... => github.com/medivhc/tracekit v0.2.0`；`internal/tracing` 封装
`FromEnv`/`Init`/`Close`，入口只写 `process.start`（`process.stop` 仍未接线）。

**步骤**

```bash
go mod edit -require=medivhc/tracekit@v0.5.0
go mod edit -replace=medivhc/tracekit=github.com/medivhc/tracekit@v0.5.0
go mod download medivhc/tracekit      # 补 go.sum，避免手工改
go build ./... && go vet ./...
go test ./... -count=1
```

**风险**

- `replace` 不能删：模块路径没有点，删掉后 `go` 无法解析 `medivhc/tracekit`。
- 不建议直接 `go mod tidy` 全量整理；它可能顺带改动无关间接依赖。用
  `go mod download` 补 `go.sum` 即可保持最小 diff。
- `process.stop` 缺失是项目自身缺口，与版本无关；升级后按
  [`agent-runtime.md`](agent-runtime.md) §10 补接线，另开工作项。
- 环境变量前缀仍只有 `AGENT_TRACE*`，没有 `AGENT_RUNTIME_TRACE*`。

**验证**

```bash
go list -m medivhc/tracekit            # v0.5.0 (replaced by github.com/...)
go test ./internal/tracing/ ./internal/api/ -count=1
```

dry-run：`go build` OK，`go test ./...` **20 个包 ok**（`origin/main@2fa59ce`）。

## <a id="fwdstack"></a>4. fwdstack（Go，`require` + `replace`）

**现状**：`go.mod` 是 `v0.1.0` + `replace` 到 GitHub `v0.1.0`；
`internal/trace` 封装存储探测与降级（`trace.degraded`），route/udp/icmp 已接线。

**步骤**

```bash
go mod edit -require=medivhc/tracekit@v0.5.0
go mod edit -replace=medivhc/tracekit=github.com/medivhc/tracekit@v0.5.0
go mod download medivhc/tracekit
go build ./... && go vet ./...
go test ./... -count=1
```

**风险**

- 这是跨度最大的一次升级（v0.1.0 → v0.5.0），但公开 API 只增不减；完整
  build + test 是最低门槛。
- 存储探测/降级路径的语义未变：盘不可写仍降级到内存 ring 并发
  `trace.degraded`。
- CLI 仍是配置校验工具（不初始化 tracer），升级依赖不会自动补上进程级埋点；
  那是项目侧 P0，需单独接线。
- 与 agent-runtime 相同，保留 `replace`，只做 `go mod download` 补 `go.sum`。

**验证**

```bash
go test ./internal/trace/... ./internal/route/... ./internal/udp/... \
  ./internal/icmp/... -count=1
go run ./cmd/fwdstack -check-config -config <示例配置>   # CLI 仍可运行
```

dry-run：`go build` OK，`go test ./...` **21 个包 ok**（`origin/main@8180fe7`）。

## <a id="certwarden"></a>5. certwarden（Go，`require` + `replace`）

**现状**：`go.mod` 是 `v0.1.0` + `replace` 到 GitHub `v0.1.0`；
`internal/tracing` 提供 `InitFromEnv`、`Middleware`（`X-Trace-ID`）与
`acme.*`/`cert.*`/`http.request.*` 事件。

**步骤**

```bash
go mod edit -require=medivhc/tracekit@v0.5.0
go mod edit -replace=medivhc/tracekit=github.com/medivhc/tracekit@v0.5.0
go mod download medivhc/tracekit
go build ./... && go vet ./...
go test ./... -count=1
```

**风险**

- `go.mod` 声明 `go 1.26.0` + `toolchain go1.26.12`。升级本身不要求更高的
  Go（tracekit 是 `go 1.22`），但 CI/离线构建要能拿到 1.26.12 工具链，否则
  第一次 build 会卡在 toolchain 下载。
- `EmitError` 的 `trunc_error=true` 是新增字段；现有 `jq`/看板若断言字段集合
  需允许它。
- HTTP middleware 的 `X-Trace-ID`、4xx/5xx 分级和 panic 事件语义未变。
- 保留 `replace`；只补 `go.sum`，不要顺手 tidy 掉间接依赖。

**验证**

```bash
go list -m medivhc/tracekit
go test ./internal/tracing/ ./internal/api/ ./internal/alerts/ \
  ./internal/backup/ -count=1
```

dry-run：`go build` OK（自动使用 go1.26.12），`go test ./...`
**30 个包 ok**（`origin/main@ca564da`）。

## 6. 公共风险、回滚与顺序

| 风险 | 说明 | 处理 |
| --- | --- | --- |
| 模块路径不可直接 `go get` | `medivhc/tracekit` 首段无点 | 始终保留 `replace ... => github.com/medivhc/tracekit v0.5.0` |
| `go.sum` 缺条目 | 只改 `go.mod` 后 build 报 `missing go.sum entry` | `go mod download medivhc/tracekit` |
| vendored 副本不完整 | 漏 `internal/tktext` / 新模块 | 按 §2 的清单整目录复制，并让脚本覆盖所有 internal 包 |
| 安装版遮蔽 vendored（platoon） | 实际加载的不是刚更新的副本 | 打印 `tracekit_embed.__file__` 确认 |
| 离线 CI | GitHub `replace` 需要模块缓存 | 先预热 cache；tun-cake 继续用 vendored |
| 工具链 | certwarden 需要 go1.26.12 | CI 预热或预装 |

**回滚**：三个 Go 项目都是 `go.mod` + `go.sum` 的局部改动，
`git checkout -- go.mod go.sum` 即回滚；platoon 与 tun-cake 的副本目录可
`git checkout -- <vendor dir>` 整体还原。

**推荐顺序**（互不依赖，可独立发布）：

1. agent-runtime（依赖替换 + 现有合同测试）
2. fwdstack（跨度最大，先跑全量）
3. certwarden（先确认工具链）
4. tun-cake（vendored 同步 + 契约/逐字节校验）
5. platoon（Python vendored + e2e）

每个项目升级后都跑一遍最小验收：

```bash
go list -m medivhc/tracekit        # 或 grep VENDORED.md / VERSION
tracekit query --dir ./out --event '*' --limit 1   # NDJSON 仍可读
```

## 7. dry-run 结果（2026-12-14）

五个仓库均使用 `git worktree` 检出各自的 `origin/main`，只在临时目录修改，
未提交、未推送。

| 项目 | dry-run 基线 | 改动 | 结果 |
| --- | --- | --- | --- |
| platoon | `2451ffd` | vendored 3 → 8 个 `.py`，更新 `VENDORED.md` | tracing e2e 6 passed |
| tun-cake | `334124c` | 副本升到 v0.5.0（含 `internal/tktext`），`VERSION`/`UPSTREAM`/README | check 脚本 OK；build、契约、trace/engine 测试通过 |
| agent-runtime | `2fa59ce` | `require` + `replace` → v0.5.0 | build OK；20 包 ok |
| fwdstack | `8180fe7` | `require` + `replace` → v0.5.0 | build OK；21 包 ok |
| certwarden | `ca564da` | `require` + `replace` → v0.5.0 | build OK；30 包 ok |

结论：五条路径都可行，没有发现需要改下游业务代码的阻塞项；唯一需要额外
处理的是 tun-cake 的 `internal/tktext`（脚本盲区）和 platoon 的 vendored
文件清单。

## 8. 相关文档

- 五项目接入指南：[`README.md`](README.md)
- 上一轮接入方视角走查：[`deepen-11-sweep.md`](deepen-11-sweep.md)
- v0.5.0 发布说明：[`../releases/v0.5.0.md`](../releases/v0.5.0.md)
- 索引缓存与批量导出（可选的后续收益）：[`../sdk-cache-export.md`](../sdk-cache-export.md)
