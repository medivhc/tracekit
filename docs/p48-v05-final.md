# P48 · v0.5.0 定稿与语义化 tag 准备

> 日期：2026-12-14
> 基线：`origin/main@ba43397`（`t44-sdk-contract` 已合入）
> 分支：`p48-v05-final`
> 版本：`0.5.0`；NDJSON schema 仍为 `v:1`
> 关联：[v0.5.0 发布说明](releases/v0.5.0.md)、
> [T-43 发布终检](t43-release-final.md)、
> [W-T 事件覆盖审计](wt-coverage-audit.md)、
> [跨语言线格式契约](contract-matrix.md)、
> [发布流程](releasing.md)

P48 是 v0.5.0 的**定稿轮**：在 `t44-sdk-contract` 合并后的主线上再跑一次
五项目接入验收与全量门禁，把 release notes 收口为终稿，并把 `v0.5.0`
annotated tag 的创建/推送步骤整理成可执行清单。

> 本轮只做只读验证、文档定稿与 tag 准备；**不创建、不推送 tag，也不改
> `main`**。tag 由协调者在合并本分支后执行。

## 1. 本轮改动

| 范围 | 内容 |
| --- | --- |
| release notes | 状态改为终稿，基线更新到 `ba43397`；新增 T-44 跨语言 parity 亮点；W-T 条目补“tracing 合同 5/5”与审计 §14 |
| 五项目审计 | `testdata/wt-coverage.json` 的 `main_head` 刷新到本轮五仓 `origin/main`；[`wt-coverage-audit.md`](wt-coverage-audit.md) 新增 §14 |
| 接入回访 | [`adoption/README.md`](adoption/README.md) 状态表与 [`wt-adoption-kit-v2.md`](wt-adoption-kit-v2.md) 下游现状同步到本轮 heads |
| tag 准备 | 本文第 4 节给出 annotated tag 的前置条件、命令、校验与禁止项 |
| CHANGELOG | 增加 P48 定稿与 T-44 parity 条目 |

## 2. 五项目接入验收复跑

五仓保持只读；用 `git archive origin/main` 导出到临时目录，再以临时
`go.work`/`PYTHONPATH` 指向本仓库 `sdk/` 复跑，不触碰下游工作区。

| 项目 | `origin/main` | 类别（A–E） | 目录命中 | tracing 合同 |
| --- | --- | --- | ---: | --- |
| platoon | `c906eb6` | A/B/E | 7/7 | `tests/e2e/test_tracing.py` 6 passed |
| tun-cake | `d09da8e` | A/C/E | 7/7 | `tests/contract` ok |
| agent-runtime | `a1bf0f6` | A/B/C/D/E | 6/6 | `internal/api` ok |
| fwdstack | `90c8f61` | A/B/D/E | 7/7 | `internal/{icmp,udp,route}` 3 包 ok |
| certwarden | `712f9c1` | A/B/D/E | 7/7 | tracing/alerts/backup 与 `internal/api` 全部 ok |

- `verify-wt-coverage.py --strict-head`：5/5 PASS，五个 `wt-tracekit`
  分支 tip 未变。
- `verify-wt-regression.py --ref origin/main --strict-main`：刷新
  `main_head` 后 5/5 PASS。
- certwarden 上一轮（tk-next-release）记录的 `internal/certutil` 重复声明
  与 `internal/api/admin.go` 未定义变量均已修复，本轮 `internal/api` 重新
  通过；这是 tracekit 侧首次在本轮快照上得到五仓 tracing 合同 5/5。
- agent-runtime 仍有 `process.stop`、`provider.first_delta`、`session.end`
  三个旧事件名 warning，不影响事件类别与目录命中判定。
- 依赖形态未变：platoon vendored Python SDK `0.2.0`、tun-cake vendored
  `third_party/tracekit` `0.3.0`、agent-runtime `v0.2.0`、fwdstack/certwarden
  `v0.1.0`；fwdstack CLI 仍未接数据面。

逐项证据与矩阵 diff 见 [`wt-coverage-audit.md` §14](wt-coverage-audit.md)。

## 3. release notes 终稿

[`docs/releases/v0.5.0.md`](releases/v0.5.0.md) 本轮收口内容：

1. 状态由“定稿（`4bfcada`）”更新为“终稿（`ba43397`）”，明确本文件即
   GitHub Release body，tag 动作留给协调者。
2. Highlights 增加 **跨语言 parity 契约（T-44）**：`testdata/sdk-parity.json`
   与 `TestSDKCrossLanguageParity` 直接比较 Go/Python 两端实际输出，
   而不是各自对照声明的期望值。
3. W-T 条目更新为：五仓事件覆盖 5/5、tracing 合同 5/5，并链接审计 §14。
4. Validation 清单与 [`releasing.md`](releasing.md) 的门禁命令保持一致。

版本事实来源未变：`sdk/VERSION`、`version.go`、`tracekitx.Version`、Python
`VERSION`/`pyproject.toml`、CHANGELOG 顶层与 README 徽章均为 `0.5.0`；
`TestReleaseMetadata`/`TestV04ReleaseArtifacts` 继续守住这些字段。

## 4. 语义化 tag 准备

### 4.1 命名与语义

- tag：`v0.5.0`（annotated，`vMAJOR.MINOR.PATCH`，无预发布后缀）。
- minor 语义：相对 v0.4.0 的**兼容 minor**；只做加法，NDJSON 仍为 `v:1`。
- 当时状态：本地与远端都**没有** `v0.5.0` tag，不存在复用/移动风险。
- **P51 补充**：实际推送的 `v0.5.0` 是轻量 tag（P50 观察项），已发布 tag
  不移动；后续发布先跑 [`scripts/verify-tag.sh`](../scripts/verify-tag.sh)
  再推送，见 [P51 tag 门禁](p51-tag-gate.md)。

### 4.2 前置条件

在**合并 P48 后的 `main`** 上确认：

```bash
git switch main
git pull --ff-only
test "$(git rev-parse HEAD)" = "$(git rev-parse origin/main)"
test -z "$(git status --porcelain)"

grep -qx '0.5.0' sdk/VERSION
go test . -run 'TestReleaseMetadata|TestV04ReleaseArtifacts' -count=1

./scripts/verify-release.sh          # 六平台资产 + SHA256SUMS + host version
./scripts/verify-python-sdk.sh       # Python 导入/核心调用/CLI + 单测
python3 scripts/verify-wt-coverage.py --strict-head
python3 scripts/verify-wt-regression.py --ref origin/main --strict-main
```

全部通过、工作区干净、`HEAD == origin/main` 后再打 tag。

### 4.3 创建与推送

```bash
git tag -a v0.5.0 -m "tracekit v0.5.0"
./scripts/verify-tag.sh v0.5.0             # 必须输出 annotated 通过
git show --no-patch --format='%H %s' v0.5.0

git push origin v0.5.0
```

推送 tag 后 `.github/workflows/release.yml` 会再跑 build/vet/test、Python
SDK/CLI 契约、`TestReleaseMetadata`，交叉编译六个目标，生成 `SHA256SUMS`，
并用 [`docs/releases/v0.5.0.md`](releases/v0.5.0.md) 作为 release body。

### 4.4 发布后校验

```bash
git ls-remote --tags origin 'v0.5.0'

tmp=$(mktemp -d)
cd "$tmp"
go mod init verify
go mod edit -require=medivhc/tracekit@v0.5.0
go mod edit -replace=medivhc/tracekit=github.com/medivhc/tracekit@v0.5.0
go mod download medivhc/tracekit

sha256sum -c SHA256SUMS --ignore-missing      # 在下载的 assets 目录
./tracekit_0.5.0_linux_amd64 version         # tracekit 0.5.0
```

### 4.5 禁止项

- 不移动、不删除、不复用任何已推送的版本 tag。
- 不在 `p48-v05-final` 分支上打 tag；必须在合并后的 `main` 上打。
- 不在工作区有未提交改动、`HEAD` 落后 `origin/main` 或门禁未全绿时打 tag。
- tag 推送与 GitHub Release 创建由协调者执行；本轮不触发发布工作流。

## 5. 全量门禁

```bash
go build ./...
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...

./scripts/verify-python-sdk.sh
./scripts/verify-docs.sh
./scripts/test-wt-audit.sh
python3 scripts/verify-wt-coverage.py --strict-head
python3 scripts/verify-wt-regression.py --ref origin/main --strict-main
./scripts/verify-release.sh
```

结果：

- `go build`/`go vet` 通过；`go test -count=1 ./...` 与
  `go test -race -count=1 ./...` 全绿。宿主 load average 本轮为 10–12，
  `TestEmitHotPathBudget` 的 wall-clock 预算（200 ns）在默认调度下会假失败；
  固定到空闲核（`taskset -c 4`）后通过（未改预算、未改代码）。
- `verify-python-sdk.sh`：导入、核心调用、CLI `stats`/`tail`/`agg`、采样
  `--json` 冒烟与 Python 单测（315 例、1 skip）全部通过。
- `verify-docs.sh`：无坏链、所有页面可从首页到达、mkdocs nav 合法。
- `test-wt-audit.sh`：24 个库测试 + 矩阵 schema 通过。
- W-T `--strict-head` 与 `--strict-main`：5/5 PASS。
- `verify-release.sh`：六平台打包与 `SHA256SUMS` 通过，host 输出
  `tracekit 0.5.0`。
- `verify-docsite.sh` 在未安装 `mkdocs` 的机器上跳过站点构建，但 nav/页面
  数与配置校验通过；CI 安装 `requirements-docs.txt` 后会实际构建。
- `bench-gate.sh` 在本轮宿主负载下无法满足 10% 阈值（`EmitSpan`/`SDKEmit`
  固定在 4/11/13 核时仍为 138–204 ns，超过 131/122 ns 的限值）；同轮
  [benchmarks §30](benchmarks.md) 的中位/最好值与 0 分配、以及 P47 的
  on/off 对照都显示热路径没有形态变化，因此判定为共享主机噪声，不调整
  基线或阈值。CI 的空闲 runner 仍按原门禁执行。

## 6. 结论

- v0.5.0 的 release notes、五项目接入证据与版本元数据已在
  `origin/main@ba43397` 上对齐，没有悬空引用或漂移。
- 五仓事件覆盖与 tracing 合同本轮均为 5/5，certwarden 的下游合并事故已
  自行修复，tracekit 侧无需兼容改动。
- tag 命名、前置条件、推送与发布后校验已固化；确认全量门禁后即可由
  协调者执行 `git tag -a v0.5.0 -m "tracekit v0.5.0"` 并推送。
