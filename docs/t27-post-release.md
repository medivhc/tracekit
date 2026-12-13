# T-27 · v0.4.0 发布后回归

> 分支：`t27-post-release`（基于 `origin/main@b6cdf6d`）
> 日期：2026-12-13　环境：Linux amd64，Go 1.23.1，Python 3.8.10
> 目标：v0.4.0 发布后的基准 JSON 契约、文档站实际构建、跨端测试与打包产物
> 回归；不修改 `main`，不重打/移动已有 tag。
> 下一迭代规划见 [v0.4 之后的路线图](ROADMAP.md)。

## 1. 发布物核验

| 检查 | 结果 |
| --- | --- |
| `sdk/VERSION` | `0.4.0` |
| `version.go` / `tracekitx.Version` | `0.4.0`（别名一致） |
| Python `_tracer.VERSION` / `pyproject.toml` | `0.4.0` |
| 发布说明 | [`docs/releases/v0.4.0.md`](releases/v0.4.0.md) 存在且含 T-23/T-24/T-25/T-26 |
| CHANGELOG | 顶部为 `## [0.4.0] - 2026-12-13` |
| 远端 tag | **缺失**：`git ls-remote --tags origin` 只有 `v0.1.0`、`v0.2.0` |
| 本地 tag | 只有 `v0.1.0`、`v0.2.0`；`v0.4.0` 未创建 |

**结论**：版本源、CHANGELOG、README 与发布说明已一致到 `0.4.0`，但
`v0.4.0` tag 尚未出现在远端，因此 `.github/workflows/release.yml`（由 `v*`
tag 触发）不会被激活，GitHub Release 与六平台资产不会自动产出。tag 的创建与
推送属于发布责任人动作，本次回归只记录、不代打。

## 2. 基准 JSON 契约（`bench --json`）

```bash
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_smoke.py --quick --json \
  > /tmp/t27-bench.json 2> /tmp/t27-bench.err
```

| 检查 | 结果 |
| --- | --- |
| 退出码 | `0` |
| stdout | 单个 JSON 文档，可直接 `json.loads`；无进度/`ok` 文本 |
| stderr | 进度与 `bench_smoke: ok` |
| `ok` | `true`；`quick=true`；Python `3.8.10` |
| 数值 | 全部有限，无 `NaN`/`Infinity` |
| corpus sha256 | `5ca0906c340b4768…`（2000 事件，418825 B） |

本次 quick 运行的趋势值（不是 CI 阈值）：

| 场景 | 指标 |
| --- | --- |
| `emit.memory` | 60,652 events/s，16.49 µs/event |
| `emit.persist` | 95,740 events/s，10.45 µs/event，`write_errors=0` |
| `scan-all` | 71,445 events/s（2000 hits） |
| `query-filtered` | 69,021 events/s（200 hits） |
| `query-limit100` | 652 queries/s |
| `agg-p95-dur` | 54,378 events/s（1200 hits） |
| `stats.empty` / `stats.full` | 1.84 µs / 15.52 µs per call |

契约测试 `sdk/python/tests/test_bench_json_contract.py` 同时覆盖
stdout 单文档、stderr 进度、summary/emit/query/stats 键形状与有限数值。

## 3. 文档站实际构建与死链

```bash
./scripts/verify-docs.sh
pip install -r requirements-docs.txt      # 本机原先没有 mkdocs
./scripts/verify-docsite.sh
```

| 检查 | 结果 |
| --- | --- |
| `verify-docs.sh` | 通过：无断链、`docs/` 全部页面可从首页到达、mkdocs nav 合法 |
| nav 目标 | 76 页（新增 ROADMAP 与本文后），全部存在 |
| 实际构建 | `mkdocs build --strict --clean` 成功，耗时 3.2 s，生成 `site/index.html` |
| Material 提示 | 仅打印 MkDocs 2.0 上游弃用提示，不影响 `--strict` 构建 |

**注意**：`scripts/verify-docsite.sh` 在未安装 mkdocs 时会跳过构建，只校验
nav。本次为真正构建，因此在隔离虚拟环境中安装了 `requirements-docs.txt`
（`mkdocs>=1.6,<2` + `mkdocs-material>=9.5,<10`）。CI 的 Docs workflow 会先
安装依赖，因此线上仍会实际构建。

## 4. 跨端回归

```bash
go build ./...
go vet ./...
go test -count=1 ./...
go build -o /tmp/tracekit-t27 ./cmd/tracekit
PYTHONPATH=sdk/python TRACEKIT_BIN=/tmp/tracekit-t27 \
  python3 -m unittest discover -s sdk/python/tests -t sdk/python
./scripts/verify-release.sh --quick
```

| 检查 | 结果 |
| --- | --- |
| `go build` / `go vet` | 通过 |
| `go test ./...` | 全绿 |
| Python 套件 | 214 用例通过（1 skip） |
| `verify-release.sh --quick` | host 二进制 + `SHA256SUMS` 校验通过 |
| 版本输出 | `tracekit version` → `tracekit 0.4.0` |

## 5. 发现与后续

| 优先级 | 发现 | 建议 |
| --- | --- | --- |
| P0 | 远端没有 `v0.4.0` tag，release workflow 未触发 | 由发布责任人确认 `main` 提交后创建并推送 annotated tag `v0.4.0` |
| P2 | 本地默认环境没有 mkdocs，`verify-docsite.sh` 会静默跳过构建 | 本地回归前先 `pip install -r requirements-docs.txt`；CI 已覆盖实际构建 |
| P2 | SDK 读侧每次查询都重新扫描/解码，且没有流式批量导出 API | 纳入 [T-27 路线图](ROADMAP.md) WS1/WS2，目标 v0.5.0 |
| P3 | 五项目升级证据仍停留在 v0.4 规划页 | 下一次接入回访时更新 `adoption/wt-acceptance-v04.md` |

## 6. 复现命令

```bash
# 基准 JSON
PYTHONPATH=sdk/python python3 sdk/python/bench/bench_smoke.py --quick --json

# 文档链接与站点
./scripts/verify-docs.sh
python3 -m venv /tmp/tracekit-docs && /tmp/tracekit-docs/bin/pip install -r requirements-docs.txt
PYTHON=/tmp/tracekit-docs/bin/python ./scripts/verify-docsite.sh

# 跨端测试
go test -count=1 ./...
PYTHONPATH=sdk/python python3 -m unittest discover -s sdk/python/tests -t sdk/python
./scripts/verify-release.sh --quick
```
