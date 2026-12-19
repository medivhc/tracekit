# 平台支持：Linux / macOS / Windows / Android

> 本文是 tracekit 的跨平台交付说明，对应 issue
> [#3 W-40](https://github.com/medivhc/tracekit/issues/3)。Linux、macOS、Windows
> 构成桌面/服务器的三平台原生矩阵，Android 通过同一份源码以 Termux 与 emulator
> 交付；四个平台使用同一份 Go 源码、同一套 NDJSON 格式、同一套 CLI/查询语义。
> 平台只影响路径、信号、权限和运行时限制，不影响事件模型。

## 支持矩阵

| 平台 | 架构 | 库/SDK | CLI | 测试 | ring 基准 | CI 作业 |
| --- | --- | --- | --- | --- | --- | --- |
| Linux | amd64 / arm64 | ✅ | ✅ | ✅ 原生全量 + race | ✅ 原生 | `native (linux)`、`python-sdk (linux)` |
| macOS | amd64 / arm64 | ✅ | ✅ | ✅ 原生全量 | ✅ 原生 | `native (macos)`、`python-sdk (macos)` |
| Windows | amd64 / arm64 | ✅ | ✅ | ✅ 原生（amd64 runner） | ✅ 原生 | `native (windows)`、`python-sdk (windows)` |
| Android | arm64 | ✅ | ✅（Termux） | ✅ arm64 交叉编译 + emulator 核心用例 | ✅ emulator / Termux | `android-cross`、`android-emulator` |

CI 作业（`.github/workflows/ci.yml`）：

- `native`：`ubuntu-latest` + `macos-latest` + `windows-latest` 三平台矩阵，执行
  build、vet、全量 test、ring/SDK bench 和 `TestEmitHotPathBudget`
  （`Emit < 200ns`、0 alloc）；Windows 运行 `scripts/windows-smoke.ps1 -SkipBench`，
  macOS 运行 `scripts/macos-smoke.sh --skip-bench`。
- `python-sdk`：Linux/macOS/Windows 三平台矩阵。每个平台上先构建本机 CLI
  （Windows 为 `tracekit.exe`），再执行 Python SDK + CLI 契约 unittest、
  `scripts/verify-python-sdk.sh` 与 `scripts/verify-quickstart.sh`，保证
  SDK/CLI 契约在三平台都实际跑过而不是只在 Linux 上通过。
- `android-cross`：`CGO_ENABLED=0 GOOS=android GOARCH=arm64`，build、vet，并用
  `scripts/crosscheck.sh` 编译全部测试/基准二进制。
- `android-emulator`：在 x86_64 Android emulator 上运行核心平台用例并输出
  `BenchmarkEmit`；emulator 测试二进制用 NDK/cgo 链接，仅为测试 harness，
  交付物仍是纯 Go。
- `bench-gate`、`wt-audit` 等 Linux 作业保持不变。

## 安装

### macOS

从 Release 下载 `tracekit_<version>_darwin_amd64` 或
`tracekit_<version>_darwin_arm64`，赋予执行权限后运行；也可以从源码构建：

```bash
chmod +x ./tracekit_<version>_darwin_arm64
./tracekit_<version>_darwin_arm64 version

export CGO_ENABLED=0
go build -o ./bin/tracekit ./cmd/tracekit
./bin/tracekit version
```

macOS 冒烟脚本（构建 CLI、写事件、查询、跑 fleet 示例；脚本位于 `$TMPDIR`
下的临时目录，结束后自动清理）：

```bash
./scripts/macos-smoke.sh --skip-bench
# 同时运行一个小型 ring benchmark
./scripts/macos-smoke.sh
```

`scripts/macos-smoke.sh` 也可在 Linux 上运行，覆盖 `version`、`sdk-minimal`、
`query --event 'job.*'`、`fleet-integration -once -fail`、`stats --json` 与
可选的 `BenchmarkEmit`。

### Windows

从 Release 下载 `tracekit_<version>_windows_amd64.exe`（或 `_windows_arm64.exe`），
或从源码构建：

```powershell
$env:CGO_ENABLED = "0"
go build -o .\bin\tracekit.exe .\cmd\tracekit
.\bin\tracekit.exe version
```

作为库使用（`go.mod`）：

```text
require medivhc/tracekit v0.5.0
```

Windows 冒烟脚本（构建 CLI、写事件、查询、跑 fleet 示例）：

```powershell
.\scripts\windows-smoke.ps1
# 只跑构建/查询，跳过 ring bench
.\scripts\windows-smoke.ps1 -SkipBench
```

脚本使用 `%TEMP%` 作为工作目录，覆盖 CLI 构建、`version`、SDK 落盘、`query`、
`stats` 和 `fleet-integration -once`，结束后自动清理。

### Android（Termux）

Android 没有独立的桌面安装器；推荐通过 Termux 使用 CLI 和 Go SDK：

```bash
pkg install golang git
git clone https://github.com/medivhc/tracekit.git
cd tracekit

export CGO_ENABLED=0
go build -o "$PREFIX/bin/tracekit" ./cmd/tracekit
tracekit version
```

沿同一路径运行完整冒烟（临时目录固定在 `$TMPDIR`，不依赖 `/tmp`）：

```bash
scripts/termux-smoke.sh
```

作为库使用（`go.mod`）：

```text
require medivhc/tracekit v0.5.0
```

在 Android App（非 Termux）中集成时，进程当前目录通常是 `/`，不可写；**必须**
把 `tracekit.Config.Dir` / `tracekitx.Config.Dir` 指到应用私有目录，例如
`context.FilesDir + "/traces"`，不要依赖默认的 `./out`。临时文件同理，需设置
`TMPDIR` 或使用应用缓存目录。

## 平台差异

### 1. cgo

- 库、CLI、Go SDK、`bridge`（SQLite 通过 `modernc.org/sqlite`）全部**纯 Go**。
  发布/交叉编译固定 `CGO_ENABLED=0`；Release 为 Linux/macOS/Windows 的
  amd64/arm64 六种目标产出二进制。
- 例外仅限 CI 的 Android emulator 测试 harness：`android/amd64` 的 Go 测试
  二进制需要 NDK external linking；`scripts/android-ci.sh` 显式设置
  `CGO_ENABLED=1`。交付的 `android/arm64` 构建仍为 `CGO_ENABLED=0`。
- emulator 用例只覆盖平台核心路径，不改变库的构建约束。

### 2. 路径

- 落盘文件名统一用 `filepath.Join`，不再拼接 `"/"`。因此：
  - Windows 盘符（`C:\...`）、UNC（`\\server\share\...`）、空格和中文目录可用；
  - macOS 的 `$TMPDIR`（`/var/folders/...`，解析到 `/private/var/folders/...`）、
    `~/Library/Application Support` 空格目录和中文目录可用；
  - Android/Termux 的 `$HOME`、`$PREFIX/tmp` 可用；
  - Linux 行为不变。
- `Config.Dir` 可以是绝对或相对路径；查询用 `filepath.Glob` 发现
  `*.ndjson`，排序按文件名字典序，不依赖分隔符。
- 默认目录 `./out` 只适合“当前目录可写”的场景（Linux 服务、macOS 终端、
  Windows 控制台、Termux）。Android App 必须显式传入应用私有目录。
- 验收用例：`TestPersistUsesPlatformPaths`（全平台）、
  `TestPersistWindowsDrivePath`（Windows）、`TestPersistDarwinPlatformPaths`
  （macOS）、`TestAndroidPlatformSmoke`（Android）。

### 3. 信号

| 场景 | Linux / macOS / Android | Windows |
| --- | --- | --- |
| Ctrl+C | `os.Interrupt` | `os.Interrupt`（Go 映射 Ctrl+C / Ctrl+Break） |
| 服务停止 | `SIGTERM`（systemd / 容器 / launchd / Termux） | 无 Unix `SIGTERM`；由服务管理器发 console interrupt 或应用自有控制通道 |
| CLI `tail` / `bridge sync --watch` | 两者都触发 graceful stop | Ctrl+C 触发 graceful stop |

实现位于 `internal/platform`：Unix/macOS/Android 返回 `[Interrupt, SIGTERM]`，
Windows 只返回 `[Interrupt]`。CLI 和示例统一调用 `platform.Signals()`，避免把
`syscall.SIGTERM` 硬编码进 Windows 构建。

### 4. 权限

- 目录默认 `0755`，分段文件默认 `0644`。POSIX 平台（Linux/macOS/Android）
  由 umask 进一步收敛。
- macOS 上 POSIX mode 与 ACL 同时生效；需要限制其他用户访问时，按 macOS 的
  ACL/文件共享惯例配置。
- Windows 忽略 POSIX mode 位，实际访问由 ACL 决定；tracekit 不依赖 mode 做
  安全边界。需要限制访问时，请用 NTFS ACL 或专用服务账号。
- Android App 受 sandbox 限制，只能写自己的私有目录/缓存目录；Termux 用户只能
  写 `$HOME`、`$PREFIX` 和获授权的共享存储。没有 root 时不要写
  `/data/local/tmp`（CI emulator 例外，因为 adb shell 有权限）。
- Android 上 SQLite/WAL 需要可写的同一目录；把 `--db` 放在应用私有目录即可。
  部分共享存储/FUSE 文件系统不支持 POSIX 锁，此时 WAL 可能退化，请改用私有目录。

### 5. 时钟与基准

- 事件时间使用 `time.Now().UnixNano()`（墙钟）；NDJSON 的 `ts_ns` 不包含
  单调时钟。系统校时/NTP 回拨会反映在事件时间上，跨机器排序仍按 `ts_ns`。
- ring hot path 的平台门槛一致：`Emit < 200ns`、`0 allocs/op`。
  `TestEmitHotPathBudget` 在 Linux、macOS 与 Windows 原生 CI 中作为断言执行；
  Android emulator 与 Termux 脚本输出 `BenchmarkEmit` 数值，用于确认同一数量级。
  虚拟化、CPU 频率和 Go 版本差异会带来绝对 ns/op 抖动，因此 CI 固定的是
  “200ns + 0 alloc”这个产品门槛，而不是某台机器的精确值。
- `bench/cli` 在 Linux/Android 上直接使用 `wait4` 提供的 KiB `ru_maxrss`；
  Darwin 的 `ru_maxrss` 以字节返回，由 `bench/cli/rss_units.go` 归一化为 KiB，
  所以 macOS 与 Linux 的峰值 RSS 列单位一致。Windows 不暴露 peak RSS，显示
  `n/a`。

本机 Linux 复测（2026-12-12，Go 1.23.1，i7-12700，`-benchtime=300ms -count=3`）：

| 基准 | ns/op | B/op | allocs/op |
| --- | --- | --- | --- |
| `BenchmarkEmit` | 121.8–126.9 | 0 | 0 |
| `BenchmarkEmitSpan` | 127.2–129.3 | 0 | 0 |
| `BenchmarkEmitParallel` | 73.49–75.11 | 0 | 0 |
| `BenchmarkEmitAfterClose` | 12.74–12.85 | 0 | 0 |
| `BenchmarkSDKEmit` | 113.8–115.9 | 0 | 0 |
| `BenchmarkSDKEmitError` | 152.6–162.2 | 0 | 0 |

macOS、Windows 与 Android 的对应数值由 CI 作业 `native (macos)`、
`native (windows)` 和 `android-emulator` 的日志给出（同一条 `go test -bench`
命令）；本地 Linux 复现命令：

```bash
# Linux / macOS（bash 均可）
go test -run '^$' \
  -bench 'Benchmark(Emit|EmitSpan|EmitParallel|EmitAfterClose)$' \
  -benchmem -benchtime=300ms -count=3 .
go test -run '^$' -bench 'BenchmarkSDK' -benchmem -benchtime=300ms -count=3 ./sdk/go/tracekitx

# 门槛测试（Linux/macOS/Windows CI 断言）
go test -run '^TestEmitHotPathBudget$' -count=1 -v .

# Android / Termux
scripts/termux-smoke.sh

# Android emulator（CI）
ANDROID_NDK_HOME=... scripts/android-ci.sh
```

### 6. macOS 特性与限制

- 发布产物：`tracekit_<version>_darwin_amd64` /
  `tracekit_<version>_darwin_arm64`（与 Linux/Windows 一起由 Release workflow
  构建并写入 `SHA256SUMS`）。macOS 默认没有 `sha256sum`，
  `scripts/verify-release.sh` 会自动回退到 `shasum -a 256`。
- 文件系统：APFS 默认大小写不敏感。tracekit 生成的分段文件名固定为小写 ASCII
  的 `tracekit-<ts>-<seq>.ndjson`，排序稳定；不要把仅大小写不同的 `--file`
  路径当作两份独立数据。
- 信号：macOS 与 Linux/Android 共用 `internal/platform` 的 Unix 分支，
  `launchd` 停止服务时发送的 `SIGTERM` 会让 `tail` 与 `bridge sync --watch`
  正常收尾退出。
- Python SDK：纯 stdlib，要求 Python 3.8+；CI 的 `python-sdk (macos)` 会构建
  本机 CLI 并运行 Python unittest、CLI 契约、`verify-python-sdk.sh` 与
  `verify-quickstart.sh`。`verify-python-sdk.sh` / `verify-quickstart.sh` 也
  兼容 Windows Git Bash（自动处理 `.exe` 与 `cygpath` 原生路径）。

## 示例在各平台的验证

| 示例 | macOS | Windows | Android/Termux |
| --- | --- | --- | --- |
| `example/sdk-minimal` | `macos-smoke.sh` 调用 | `windows-smoke.ps1` 调用 | `termux-smoke.sh` 调用 |
| `example/fleet-integration -once` | `macos-smoke.sh` 调用 | `windows-smoke.ps1` 调用 | 可手动 `go run ./example/fleet-integration -once -dir "$PWD/out"` |
| `example/sdk-workers` | `go run ./example/sdk-workers -json` | `go run ./example/sdk-workers -json` | 同上（内存 ring，不依赖磁盘） |
| `example/demo` | `go run ./example/demo -addr :8080 -dir ./traces` | `go run ./example/demo -addr :8080 -dir .\traces` | `go run ./example/demo -addr :8080 -dir ./traces` |

## 已知限制

- Windows 只有 `os.Interrupt` 一种可移植的 console 信号；没有 Unix
  `SIGTERM`/`SIGHUP` 语义。Windows Service 请通过服务控制通道或 console
  interrupt 触发退出。
- Windows 下 `ProcessState` 不暴露 peak RSS，`bench/cli` 的峰值 RSS 列显示
  `n/a`；墙钟时间与事件数仍可用。macOS 的 Darwin `ru_maxrss` 字节值已在
  `bench/cli` 内换算为 KiB。
- macOS 默认大小写不敏感文件系统不会合并或重命名 tracekit 分段（文件名由时间戳
  与序号生成），但用户自行提供的仅大小写不同的路径会指向同一文件。
- Android App 没有通用“当前目录”，必须显式配置可写目录；`tail --follow` 使用
  轮询而不是 inotify，Android 休眠时轮询会被系统冻结，恢复后按文件大小续读。
- Android 的 shared storage / FUSE 可能不支持 WAL 所需的锁语义；SQLite bridge
  请把数据库放在应用私有目录或 Termux `$HOME`。
- 跨平台不改变 NDJSON schema（`v:1`），因此同一份分段文件可在各平台之间复制
  后用 CLI/Python Reader 读取。

## 验收命令

```bash
# Linux 原生
go build ./... && go vet ./... && go test -count=1 ./...

# macOS 原生
go build ./... && go vet ./... && go test -count=1 ./...
./scripts/macos-smoke.sh --skip-bench

# Windows 原生（PowerShell）
go build ./...; go vet ./...; go test -count=1 ./...
.\scripts\windows-smoke.ps1

# Python SDK/CLI 契约（在 Linux、macOS、Windows 各跑一遍）
./scripts/verify-python-sdk.sh
./scripts/verify-quickstart.sh

# 交叉编译（无需 cgo）
scripts/crosscheck.sh darwin arm64 /tmp/tracekit-darwin-arm64
scripts/crosscheck.sh windows amd64 /tmp/tracekit-windows-amd64
scripts/crosscheck.sh android arm64 /tmp/tracekit-android-arm64

# Android Termux / emulator
scripts/termux-smoke.sh
scripts/android-ci.sh
```
