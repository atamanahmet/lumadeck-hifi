<#
.SYNOPSIS
Builds lumadeckd and lumadeckctl for the Pi Zero (ARMv6) and copies them with scp.

.EXAMPLE
.\scripts\deploy.ps1 -Target user@pi-host
.\scripts\deploy.ps1 -BuildOnly
#>
param(
    [string]$Target,
    [string]$Version = "dev",
    [switch]$BuildOnly
)

$ErrorActionPreference = "Stop"
if (-not $BuildOnly -and -not $Target) {
    throw "Give -Target user@host, or use -BuildOnly."
}

$root = Split-Path -Parent $PSScriptRoot
$saved = @{ GOOS = $env:GOOS; GOARCH = $env:GOARCH; GOARM = $env:GOARM; CGO_ENABLED = $env:CGO_ENABLED }
try {
    $env:GOOS = "linux"; $env:GOARCH = "arm"; $env:GOARM = "6"; $env:CGO_ENABLED = "0"
    Push-Location $root
    go build -ldflags "-s -w -X main.version=$Version" -o bin/lumadeckd ./cmd/lumadeckd
    if ($LASTEXITCODE -ne 0) { throw "lumadeckd build failed" }
    go build -ldflags "-s -w" -o bin/lumadeckctl ./cmd/lumadeckctl
    if ($LASTEXITCODE -ne 0) { throw "lumadeckctl build failed" }
} finally {
    Pop-Location
    foreach ($k in $saved.Keys) { Set-Item "env:$k" $saved[$k] }
    foreach ($k in $saved.Keys) { if ($null -eq $saved[$k]) { Remove-Item "env:$k" -ErrorAction SilentlyContinue } }
}

Get-Item "$root/bin/lumadeckd", "$root/bin/lumadeckctl" | ForEach-Object { "{0}  {1:N1} MB" -f $_.Name, ($_.Length / 1MB) }
if ($BuildOnly) { return }

scp "$root/bin/lumadeckd" "$root/bin/lumadeckctl" "$root/scripts/lumadeckd.service" "${Target}:~/"
if ($LASTEXITCODE -ne 0) { throw "scp failed" }
"Copied. On the Pi: chmod +x ~/lumadeckd ~/lumadeckctl, then run ~/lumadeckd"
