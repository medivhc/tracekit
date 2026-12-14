# P51 · 发布 tag 对象类型门禁

> 日期：2026-12-14
> 基线：`origin/main@0098f79`（P50 发布产物核验已合入）
> 分支：`p51-tag-gate`
> 任务来源：P50 §3 的发布流程观察项
> 关联：[P50 v0.5.0 发布产物核验](p50-release-verify.md)、
> [P48 v0.5.0 定稿](p48-v05-final.md)、
> [发布流程](releasing.md)

P50 在核验已发布的 `v0.5.0` 时发现：远端 tag 实际是**轻量 tag**，而 P48
发布清单要求 annotated tag。版本内容、六平台资产与 GitHub Release 指向都
没有差异，但对象类型不一致说明“打 tag”这一步没有自动门禁。本轮把该观察项
落成一个可执行的预推送检查。

## 1. 问题

```text
git cat-file -t v0.5.0
commit          # 轻量 tag；annotated tag 应返回 "tag"
```

轻量 tag 只记录提交指针，不包含 tagger、日期与发布说明；发布流程要求
`git tag -a`。一旦推送，再补 annotation 只能删除并重建同名 tag，会影响
下游校验与缓存，因此不能在本轮自动修复已发布的 `v0.5.0`。

## 2. 改动

### 2.1 `scripts/verify-tag.sh`

新增独立检查脚本，默认检查 `v$(cat sdk/VERSION)`：

```bash
./scripts/verify-tag.sh            # 检查当前版本 tag
./scripts/verify-tag.sh v0.5.0     # 检查显式 tag
```

它逐项拒绝：

| 检查 | 失败信息 |
| --- | --- |
| tag 名必须是 `vX.Y.Z` | `tag must look like vX.Y.Z` |
| tag 与 `sdk/VERSION` 一致 | `does not match sdk/VERSION` |
| tag 必须存在 | `does not exist` |
| 对象类型必须是 annotated tag | `is a commit object, not an annotated tag` |
| 注解不能为空 | `has an empty annotation` |
| tag 提交必须在 `HEAD` 历史内 | `is not an ancestor of HEAD` |

`TRACEKIT_TAG_REPO` 可把检查指向其他仓库目录，测试用它构造临时 Git 仓库。

### 2.2 `scripts/verify-release.sh --tag-check`

`verify-release.sh` 新增可选开关：

```bash
./scripts/verify-release.sh --tag-check   # 先验 tag，再构建六平台资产
```

它在读取 `sdk/VERSION` 与 release notes 之后、交叉编译之前调用
`verify-tag.sh`，这样本地预发布流程可以在推送前同时完成 tag 与打包检查；
不加 `--tag-check` 时行为不变，仍可用于尚未打 tag 的预打包。

### 2.3 发布流程

[`docs/releasing.md`](releasing.md) §3 的推荐顺序改为：

```bash
git tag -a vX.Y.Z -m "tracekit vX.Y.Z"
./scripts/verify-tag.sh
git push origin tXX-release-vX.Y.Z
git push origin vX.Y.Z
```

## 3. 测试

新增 `tag_gate_test.go`，在临时 Git 仓库中覆盖：

| 用例 | 期望 |
| --- | --- |
| annotated tag | 通过，输出 `annotated at <sha>` |
| 轻量 tag | 失败，提示 `not an annotated tag` |
| tag 不存在 | 失败，提示 `does not exist` |
| tag 与 `sdk/VERSION` 不一致 | 失败，提示 `does not match sdk/VERSION` |
| tag 提交不在 `HEAD` 历史 | 失败，提示 `not an ancestor of HEAD` |

`TestReleasePackagingScript` 同时断言 `verify-release.sh` 仍包含
`--tag-check` 与 `scripts/verify-tag.sh`，避免后续重构把开关删掉。

## 4. 已发布 `v0.5.0` 的处理

- **不移动、不重建**已推送的 `v0.5.0`；它指向 `2b84863`，版本源、资产与
  Release 正文都与 annotated tag 场景一致。
- 新门禁只影响后续发布：本地 `git tag -a` 之后先跑 `verify-tag.sh`，
  轻量 tag 会在推送前失败。
- 若发布负责人决定统一对象类型，应在下一个 patch/minor 发布时按新流程
  执行，而不是改写历史 tag。

## 5. 门禁

```bash
go build ./...
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...

./scripts/verify-docs.sh
./scripts/test-wt-audit.sh
python3 scripts/verify-wt-coverage.py --strict-head
python3 scripts/verify-wt-regression.py --ref origin/main --strict-main
./scripts/verify-release.sh
```

结果：

- `go build`/`go vet` 通过；`go test -count=1 ./...` 与
  `go test -race -count=1 ./...` 全绿。
- 新增的 5 个 tag 门禁用例与 `TestReleasePackagingScript` 通过。
- `verify-docs.sh`、`test-wt-audit.sh` 与 W-T 双 strict 门禁通过。
- `verify-release.sh` 六平台打包与 `SHA256SUMS` 通过；`--tag-check` 在当前
  仓库会对轻量 `v0.5.0` 按预期失败，这是门禁生效的证据。

## 6. 结论

- P50 的 tag 对象类型观察项已转为自动门禁：annotated、版本匹配、注解非空、
  提交在历史内四项都在推送前检查。
- 已发布 `v0.5.0` 保持不动，后续 tag 不再需要人工执行 `git cat-file -t`
  才能发现类型问题。
