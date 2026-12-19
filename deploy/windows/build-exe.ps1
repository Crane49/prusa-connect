# Builds prusa-connect.exe for Windows with the drivers deploy/windows/build.yaml
# names, stamped the way release.yml stamps the official binary.
#
#   ./deploy/windows/build-exe.ps1 -Version 0.1.0 -Output build/prusa-connect.exe
#
# GOOS and GOARCH are read from the environment, so the release workflow's
# arm64 leg cross-compiles. The two go commands that run on this machine, the
# composer and `go mod tidy`, run with them cleared: a composer built for arm64
# does not start on an x64 runner.
#
# -LdFlags carries the -X stamps. The caller passes them because the version
# and the release keys come from the workflow.
param(
    [Parameter(Mandatory)] [string] $Version,
    [Parameter(Mandatory)] [string] $Output,
    [string] $LdFlags = '',
    [string] $Tags = 'full diagnostics observability postgres',
    [switch] $TrimPath
)

$ErrorActionPreference = 'Stop'

$root = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$work = Join-Path $root 'build\composed'
$output = [System.IO.Path]::GetFullPath((Join-Path $root $Output))

if (Test-Path $work) { Remove-Item -Recurse -Force $work }

$target = @{ GOOS = $env:GOOS; GOARCH = $env:GOARCH }
$env:GOOS = ''
$env:GOARCH = ''

Push-Location $root
try {
    go run ./cmd/compose-build --config deploy/windows/build.yaml --print --work $work
    if ($LASTEXITCODE -ne 0) { throw "compose-build exited with $LASTEXITCODE" }
} finally {
    Pop-Location
}

Push-Location $work
try {
    go mod tidy
    if ($LASTEXITCODE -ne 0) { throw "go mod tidy exited with $LASTEXITCODE" }

    $env:GOOS = $target.GOOS
    $env:GOARCH = $target.GOARCH

    $arguments = @('build')
    if ($TrimPath) { $arguments += '-trimpath' }
    $arguments += @('-tags', $Tags, '-ldflags', $LdFlags, '-o', $output, '.')

    go @arguments
    if ($LASTEXITCODE -ne 0) { throw "go build exited with $LASTEXITCODE" }
} finally {
    Pop-Location
    $env:GOOS = $target.GOOS
    $env:GOARCH = $target.GOARCH
}

# The driver is in the binary only if Go recorded its module in it.
$modules = go version -m $output | Out-String
if ($LASTEXITCODE -ne 0) { throw "go version -m exited with $LASTEXITCODE" }
foreach ($module in 'github.com/crane49/prusa-driver-formlabs') {
    if ($modules -notmatch [regex]::Escape($module)) { throw "$output does not carry $module" }
}

Write-Host "Wrote $output for version $Version"
