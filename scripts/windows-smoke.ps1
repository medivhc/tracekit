#Requires -Version 5.1
<#
.SYNOPSIS
  Build tracekit and exercise the Windows runtime paths end to end.

.DESCRIPTION
  This is the smoke test used by the Windows CI matrix entry. It builds the
  CLI, writes real NDJSON through the Go SDK, queries it through the CLI and
  runs the fleet example in its one-shot mode. Everything lives under %TEMP%
  and is removed afterwards unless TRACEKIT_KEEP_SMOKE=1 is set.

.PARAMETER SkipBench
  Skip the small ring benchmark (CI runs it in a separate step).
#>
[CmdletBinding()]
param(
    [switch]$SkipBench
)

$ErrorActionPreference = "Stop"

function Assert-LastExit {
    param([string]$What)
    if ($LASTEXITCODE -ne 0) {
        throw "$What failed (exit $LASTEXITCODE)"
    }
}

$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
$work = $null
try {
    $work = Join-Path ([System.IO.Path]::GetTempPath()) ("tracekit-smoke-" + [guid]::NewGuid().ToString("N"))
    New-Item -ItemType Directory -Path $work | Out-Null
    $bin = Join-Path $work "tracekit.exe"

    Write-Host "windows-smoke: building CLI"
    go build -o $bin ./cmd/tracekit
    Assert-LastExit "go build"

    $version = (& $bin version | Out-String).Trim()
    Assert-LastExit "tracekit version"
    if ($version -notmatch '^tracekit \d+\.\d+\.\d+$') {
        throw "unexpected version output: $version"
    }

    $out = Join-Path $work "out"
    Write-Host "windows-smoke: emitting sdk-minimal events"
    go run ./example/sdk-minimal -dir $out
    Assert-LastExit "sdk-minimal"

    $jobLines = @(& $bin query --dir $out --event 'job.*' --format jsonl)
    Assert-LastExit "tracekit query"
    if ($jobLines.Count -lt 1) {
        throw "query produced no job.* events"
    }

    $fleet = Join-Path $work "fleet"
    Write-Host "windows-smoke: running fleet-integration -once"
    go run ./example/fleet-integration -once -dir $fleet -fail
    Assert-LastExit "fleet-integration"

    $stats = (& $bin stats --dir $fleet --by event --json | Out-String).Trim()
    Assert-LastExit "tracekit stats"
    if ($stats -notmatch '"events"') {
        throw "unexpected stats output: $stats"
    }

    if (-not $SkipBench) {
        Write-Host "windows-smoke: ring benchmark"
        go test -run '^$' -bench '^BenchmarkEmit$' -benchmem -benchtime=100ms .
        Assert-LastExit "benchmark"
    }

    Write-Host "windows-smoke: OK ($version)"
}
finally {
    Pop-Location
    if ($work -and (Test-Path $work) -and -not $env:TRACEKIT_KEEP_SMOKE) {
        Remove-Item -Recurse -Force $work
    }
}
