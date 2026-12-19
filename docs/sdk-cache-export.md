# SDK 段级索引缓存与流式批量导出

> 适用版本：v0.5.0 起（索引格式 `version: 1`，NDJSON 线格式仍为 `v:1`）
> 对应迭代：[T-27 路线图](ROADMAP.md) 的 WS1/WS2/WS3
> 范围：Go SDK、Python SDK 与 CLI 均已落地。Go/CLI 入口见本页；Python 的
> `Reader.build_index`/`load_index`、`SegmentIndex.save` 与
> `Reader.export`/`export_file` 见
> [Python SDK：段级索引缓存与流式批量导出](python-sdk/cache-export.md)

本页说明两件读侧能力：

1. **段级索引缓存**：为已写完的 NDJSON 分段记录时间范围、事件名和级别计数，
   重复查询时可以跳过明显无关的文件。
2. **流式批量导出**：把查询结果直接写成 `jsonl` / `json-array` / `csv`，
   不先把整个结果集放进内存。

两者都不改变线格式、不改变已有 API 的默认语义。索引是**纯优化**：缺文件、
条目过期或格式损坏时自动回退全量扫描，删除索引不会改变任何查询结果。

## 1. 段级索引

### 1.1 索引里存什么

每个分段一条记录，键是分段绝对路径：

| 字段 | 含义 |
| --- | --- |
| `path` | 分段绝对路径，同时作为索引键 |
| `size` / `mtime_ns` | 失效判据；任一变化即视为过期 |
| `bytes` | 文件字节数 |
| `lines` | 可解码的完整事件行数 |
| `bad_lines` | 损坏或超长的完整行数；末尾未换行的半行不计入 |
| `min_ts` / `max_ts` | 事件时间戳范围（纳秒） |
| `schema` | 该分段出现的最大 `Event.Version` |
| `events` | 事件名 → 数量 |
| `levels` | 级别 → 数量 |

索引文件默认名为 `.tracekit-index.json`，**刻意不以 `.ndjson` 结尾**，
因此不会被分段发现逻辑当成数据读取。

### 1.2 用 CLI 构建与使用

```bash
# 为整个目录构建索引，默认写到 <dir>/.tracekit-index.json
tracekit index --dir ./out

# 指定输出位置，并打印索引 JSON
tracekit index --dir ./out --out /var/cache/tracekit/out.index.json --json

# 重复查询时复用缓存；auto 表示读取 <dir>/.tracekit-index.json
tracekit query --dir ./out --index auto --last 10m --level warn

# stats 也复用同一缓存跳过无关分段，输出与不带索引时一致
tracekit stats --dir ./out --index auto --by event --top 10
```

重复执行 `tracekit index` 会刷新已有的 tracekit 索引；如果 `--out` 指向一个
不是索引的文件，默认报错，需加 `--force` 才会覆盖。

`--index` 也可以直接指向一个具体路径。索引缺失或版本不匹配会直接报错，
避免拼写错误悄悄退化成全量扫描；日常查询不传 `--index` 时行为完全不变。

索引的跳过逻辑只使用能证明“文件不可能命中”的信息：

- `--since` 晚于该分段 `max_ts`：整段跳过。
- `--until` 早于该分段 `min_ts`：整段跳过。
- `--event` 是精确名或 glob，而 `events` 中没有匹配项：整段跳过。
- `--level` / `--levels` 与该分段 `levels` 无交集：整段跳过。
- 分段含坏行且未开启 `--skip-bad`：**不跳过**，保证错误行为与无索引一致。
- 分段为空，或坏行在 `--skip-bad` 下被忽略：没有可匹配事件，可跳过。

任何一项无法确认都回退到扫描该文件。

### 1.3 用 Go SDK 构建与查询

```go
package main

import (
	"fmt"
	"log"

	"medivhc/tracekit"
	"medivhc/tracekit/sdk/go/tracekitx"
)

func main() {
	rt, err := tracekitx.Init(tracekitx.Config{Dir: "./out", Service: "demo"})
	if err != nil {
		log.Fatal(err)
	}
	defer rt.Close()

	// 构建索引。BuildIndex 只读取分段，不写文件。
	idx, err := rt.BuildIndex(tracekit.QueryFilter{})
	if err != nil {
		log.Fatal(err)
	}
	path := tracekitx.DefaultSegmentIndexPath(rt.Dir())
	if err := idx.Save(path); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("indexed %d segment(s) -> %s\n", len(idx.Segments), path)

	// 读取索引并附加到查询过滤器。Index 为空时行为与原先完全一致。
	loaded, err := rt.LoadIndex(path)
	if err != nil {
		log.Fatal(err)
	}
	events, err := rt.Query(tracekit.QueryFilter{
		Event: "http.*",
		Index: loaded,
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("matched:", len(events))
}
```

`QueryFilter.Index` 对 `Query`、`Scan`、`Aggregate`、`AggregateGroups`
和 `Export` 同时生效，因为它们在内部都走同一条扫描路径。

### 1.4 失效与并发

- `size` 或 `mtime_ns` 与索引不一致：该分段重新读取。
- 追加写、轮转、截断都表现为大小/时间变化，按新文件处理。
- 构建时只统计已完整换行的行；正在写入的尾部半行被忽略。
- `SegmentIndex.Save` 使用同目录临时文件 + `rename`，读者不会看到半写索引。
- 读取端只信索引做“跳过”，从不把索引当成事件来源，所以缓存永远不是事实来源。

### 1.5 索引健康检查

缓存过期不会改变查询结果（会自动回退全量扫描），但会悄悄失去加速效果。
`SegmentIndex.Check` 只读地比较缓存与磁盘上的分段，返回四类条目：

| 状态 | 含义 |
| --- | --- |
| `fresh` | `size` 与 `mtime_ns` 都与缓存一致 |
| `stale` | 分段在索引构建后被追加、截断或改写 |
| `missing` | 缓存里有、磁盘上已不存在（轮转/删除） |
| `untracked` | 磁盘上有、缓存里还没有（新建分段） |

```bash
# 只检查，不重建；任一条目非 fresh 时退出码非 0，可直接当 CI/巡检门禁
tracekit index --dir ./out --check
tracekit index --dir ./out --check --json

# 指定缓存位置（默认 <dir>/.tracekit-index.json）
tracekit index --dir ./out --check --index /var/cache/tracekit/out.index.json
```

```go
idx, err := rt.LoadIndex(tracekitx.DefaultSegmentIndexPath(rt.Dir()))
if err != nil {
    return err
}
check, err := rt.CheckIndex(idx, tracekit.QueryFilter{})
if err != nil {
    return err
}
if !check.OK() {
    log.Printf("index needs rebuild: %d stale, %d missing, %d untracked",
        check.Stale, check.Missing, check.Untracked)
}
```

```python
from tracekit_embed import Reader, load_segment_index

reader = Reader("./out")
check = reader.check_index(load_segment_index("./out/.tracekit-index.json"))
print(check.ok, check.fresh, check.stale, check.missing, check.untracked)
```

`check` 只检查所选目录内的分段，不会把覆盖其他目录的缓存误报为 `missing`；
`ScanWithStats` / `QueryWithStats` 的 `IndexSkipped`（Python 为 `index_skipped`，
入口为 `query_with_stats`/`scan_with_stats`）同时给出本次查询实际被索引跳过的
分段数，`Files + IndexSkipped` 等于发现的全部分段。

## 2. 流式批量导出

### 2.1 格式与语义

| 格式 | 说明 |
| --- | --- |
| `jsonl`（默认） | 每行一个 `Event` JSON，和 `tracekit query --format jsonl` 逐字节一致 |
| `json-array` | 一个 JSON 数组，元素顺序与扫描顺序一致，末尾带换行 |
| `csv` | 固定列 `ts,ts_ns,level,event,trace,span,parent,kv`，`kv` 为紧凑 JSON |

CSV 表头与列顺序由核心包 `tracekit.EventCSVHeader` 统一定义，CLI 和 SDK
复用同一编码器；时间、ID、`kv` 的格式化不会因入口不同而漂移。

### 2.2 Go SDK：写流与写文件

```go
package main

import (
	"context"
	"fmt"
	"log"

	"medivhc/tracekit"
	"medivhc/tracekit/sdk/go/tracekitx"
)

func main() {
	rt, err := tracekitx.Init(tracekitx.Config{Dir: "./out", Service: "demo"})
	if err != nil {
		log.Fatal(err)
	}
	defer rt.Close()

	// 写文件：默认拒绝覆盖，成功后原子替换目标路径。
	stats, err := rt.ExportFile("/tmp/errors.jsonl", tracekit.QueryFilter{
		Event: "http.*",
		Levels: []tracekit.Level{tracekit.LevelWarn, tracekit.LevelError},
	}, tracekitx.ExportOptions{
		Format:    tracekitx.ExportJSONL,
		Gzip:      true,
		Overwrite: true,
		Context:   context.Background(),
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("matched=%d written=%d bytes=%d elapsed=%s\n",
		stats.Matched, stats.Written, stats.Bytes, stats.Elapsed)
}
```

写任意 `io.Writer` 用 `rt.Export(w, filter, opts)`，适合 HTTP 响应、管道或
自管缓冲。`ExportFile` 内部同样走流式实现，并在成功前不会创建最终文件。

### 2.3 导出选项

| 字段 | 默认 | 说明 |
| --- | --- | --- |
| `Format` | `jsonl` | `jsonl` / `json-array` / `csv` |
| `Gzip` | `false` | 包裹 gzip 流；`ExportFile` 不会自动改扩展名 |
| `Columns` | 固定 8 列 | CSV 自定义列；未知或重复列报错 |
| `Limit` | 过滤器值 | 正数时覆盖 `QueryFilter.Limit` |
| `Overwrite` | `false` | 允许 `ExportFile` 覆盖已存在路径 |
| `Context` | 后台 | 在事件之间检查取消，尽快停止 |
| `OnProgress` | 无 | 每写出一条事件回调一次，保持轻量 |

`ExportStats` 字段：`Matched`、`Written`、`Skipped`、`Bytes`、`Errors`、
`Elapsed`。`Skipped` 与 CLI 在 `SkipBad` 下跳过的坏行计数一致；`Bytes` 是
写到目标的字节数（开启 gzip 时为压缩后字节）。

### 2.4 内存与安全写入

- 导出按事件流式编码，内存只与编码器和调用方缓冲有关，不随结果集线性增长。
- `ExportFile` 在目标目录创建临时文件，成功后 `rename`；失败会清理临时文件。
- 未设置 `Overwrite` 时目标已存在直接报错，避免误覆盖。
- 单行仍受 8 MiB 上限保护；损坏行按 `SkipBad` 语义报错或计入 `Skipped`。
- gzip 用标准库输出，任何标准 gzip 解压器都可用。

### 2.5 CLI 与 SDK 输出一致

`tracekit query` 的 `--format jsonl|json-array|csv` 已改为调用同一个
`tracekit.EventEncoder`，因此：

```bash
tracekit query --dir ./out --event 'http.*' --format jsonl > cli.jsonl

# 用上面的 Runtime.Export 以相同过滤条件写出 sdk.jsonl 后：
cmp cli.jsonl sdk.jsonl   # 逐字节一致
```

`text` / `table` / `logfmt` 是 CLI 展示格式，不属于导出契约，保持原样。

### 2.6 Python SDK：流式导出

Python 的 `Reader.export(dest, format=..., ...)` 与 Go 使用同一套格式语义：
路径模式写临时文件后原子替换，传流则由调用方持有；`jsonl`、`json-array`、
`csv`、`gzip`、列裁剪、`limit`、`skip_bad` 和进度回调都可用。导出本身不会把
结果集放进 `list`。

```python
from tracekit_embed import Reader

reader = Reader("./out")
stats = reader.export(
    "./out/errors.csv",
    format="csv",
    columns=["ts", "level", "event", "kv"],
    event="http.*",
    min_level="warn",
    overwrite=True,
)
print(stats.matched, stats.written, stats.skipped, stats.bytes, stats.elapsed)
```

写可写流而不落临时文件：

```python
import io
from tracekit_embed import export

buffer = io.BytesIO()
stats = export("./out", buffer, format="json-array", event="http.*", gzip=True)
```

`ExportStats` 字段为 `matched`、`written`、`skipped`、`bytes`、`errors`、
`elapsed`；与 Go 的唯一差别是 Python 的 `elapsed` 单位是秒。`kv` 里的数字
保留原始 JSON 词法（`1e6` 仍是 `1e6`、`1000000.0` 仍是 `1000000.0`），
与 Go 的 `json.Number` 行为一致。默认
`overwrite=False`，重复写同一路径会抛 `FileExistsError`。Python 导出与
`tracekit query --format ...` 的字节一致性由
`sdk/python/tests/test_cli_contract.py::test_python_export_matches_cli_bytes`
固定。

## 3. 排障

| 现象 | 原因 | 处理 |
| --- | --- | --- |
| `--index` 报 `no such file` | 还没构建索引或路径写错 | 先 `tracekit index --dir DIR`，或用 `--index auto` |
| `has version N, want 1` | 索引由更新/更旧版本写出 | 删除并重建索引 |
| 索引存在但查询仍慢 | 过滤器无法从元数据排除（如 `--kv`） | 正常回退；索引只加速时间/事件/级别 |
| 不确定索引是否还有效 | 分段已追加/轮转/删除 | `tracekit index --dir DIR --check`；非 fresh 时重建 |
| `exists (set Overwrite to replace it)` | 目标文件已存在 | 传 `Overwrite`，或换目标路径 |
| 导出中途取消留下临时文件 | 进程被强杀，来不及清理 | 临时文件以 `.目标名.tmp-*` 命名，可安全删除 |
| CLI 与 SDK 字节不同 | 过滤条件或格式不同 | 固定 `--format` 与同一过滤器后 `cmp` |

## 4. 验证

```bash
go build ./...
go vet ./...
go test -count=1 ./...
python3 -m unittest discover -s sdk/python/tests -t sdk/python
./scripts/verify-docs.sh
./scripts/verify-docsite.sh
```

回归测试覆盖：索引与无索引 `Query`/`Aggregate`/`AggregateGroups` 结果一致、
坏行与 `SkipBad` 行为一致、过期条目回退、索引不被当作分段、三种导出格式、
gzip 往返、原子写入与覆盖保护、取消清理，以及 CLI 与 Go/Python SDK 导出逐
字节一致。Python 侧另有 `sdk/python/tests/test_export.py` 覆盖路径/流、
gzip、列裁剪、覆盖保护与坏行统计。

## 5. T-58 追加：`text`/`table`/`logfmt` 纳入 SDK 导出契约

> 2026-12-20 追加；§1–§4 的编号与既有说明不变。§2.1 的格式表与 §2.5 中
> “展示格式不属于导出契约”的旧备注由本节取代。

核心 `tracekit.EventEncoder`/`Export`/`ExportFile` 与 Go SDK 现已支持六种
格式：`jsonl`（默认）、`json-array`、`csv`、`text`、`table`、`logfmt`；
新增常量 `ExportText`、`ExportTable`、`ExportLogfmt`（Go SDK 透传同名常量）。
`ExportOptions.Format` 仍默认 `jsonl`，`Gzip`/`Limit`/`Overwrite`/`Context`/
`OnProgress`、`Columns`（仅 CSV）与 `ExportStats` 语义不变。

| 格式 | 说明 | 空结果 |
| --- | --- | --- |
| `text` | 毫秒时间戳、`%-30s` 事件名、大写级别与缩进排序 kv（100 字节折行） | 空 |
| `table` | 固定宽度表头 `TIME LEVEL EVENT TRACE SPAN PARENT KV` + 固定列宽行 | 仅表头 |
| `logfmt` | 单行 `ts=` RFC3339Nano、小写级别、`BareOrQuoted` 事件名/键、`0x` id | 空 |

`tracekit query` 与 `bridge query` 的六种格式统一调用
`tracekit.NewEventEncoder`；因此 CLI 与 SDK 的 `text`/`table`/`logfmt` 逐字节
相同。`tail` 仍支持 `raw/jsonl/text/table/logfmt`，并在启动时输出一次表头。
Python 侧 `Reader.export`/`export`/`export_file`/`EventEncoder` 同步支持六种
格式与 `EXPORT_*` 常量；`_display.py` 对齐 Go 的排序、引号、ID、时间与
float 渲染。测试：`cmd/tracekit/export_display_test.go`（CLI 逐字节）、
`sdk/go/tracekitx/export_display_test.go`、`sdk/python/tests/test_export.py`、
`test_index_export.py`、`test_cli_contract.py` 与 `testdata/sdk-parity.json`
新增的 `text-all`/`table-warn`/`logfmt-http` 用例。
