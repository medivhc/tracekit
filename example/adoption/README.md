# 下游接入示例（5 项目）

每个子目录是一份可直接复制到对应项目的 10 分钟接入片段，配套指南在
[`docs/adoption/`](../../docs/adoption/README.md)：

| 目录 | 项目 | 语言 | 关键事件 |
| --- | --- | --- | --- |
| `platoon/` | platoon | Python | `lifecycle.*`、`pipeline.stage.*`、`task.dispatch`、`acceptance.result` |
| `tun-cake/` | tun-cake | Go | `session.*`、`queue.*`、`flow.*` |
| `agent-runtime/` | agent-runtime | Go | `session.*`、`tool.*`、`provider.*` |
| `fwdstack/` | fwdstack | Go | `route.*`、`udp.*`、`icmp.*`、`trace.degraded` |
| `certwarden/` | certwarden | Go | `acme.*`、`cert.*`、`http.request.*` |

运行：

```bash
# 4 个 Go 片段（各自也会在 go test 中被调用）
go run ./example/adoption/tun-cake -dir ./out -packets 32 -fail
go run ./example/adoption/agent-runtime -dir ./out -fail
go run ./example/adoption/fwdstack -path ./out/trace.ndjson -fail
go run ./example/adoption/certwarden -dir ./out -fail

# Python 片段
PYTHONPATH=sdk/python python3 example/adoption/platoon/main.py --dir ./out
```

`guide_test.go` 会校验 `docs/adoption/*.md` 中嵌入的代码与这里的源码逐字一致，
并执行文档里印出的命令。任何一边改动而另一边没跟上，测试都会失败。
