param(
    [ValidateSet("all", "lint", "test", "wasm")]
    [string]$Target = "all",
    [string]$Version = "0.1.0"
)

$ErrorActionPreference = "Stop"

function Invoke-Lint {
    Write-Host "==> go fix -diff ./..."
    $diff = go fix -diff ./...
    if ($LASTEXITCODE -ne 0) { throw "go fix failed" }
    if ($diff) {
        Write-Host $diff
        throw "go fix reported suggested changes"
    }
    Write-Host "==> go vet ./..."
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw "go vet failed" }
    if (Get-Command golangci-lint-v2 -ErrorAction SilentlyContinue) {
        Write-Host "==> golangci-lint-v2 run ./..."
        golangci-lint-v2 run ./...
        if ($LASTEXITCODE -ne 0) { throw "golangci-lint-v2 failed" }
    }
}

function Invoke-Test {
    Write-Host "==> go test -count=1 -v ./..."
    go test -count=1 -v ./...
    if ($LASTEXITCODE -ne 0) { throw "go test failed" }
}

function Invoke-WasmBuild {
    New-Item -ItemType Directory -Force -Path "build\bin" | Out-Null
    $ldflags = "-s -w -X github.com/mrpoundsign/PoundControl-NvidiaBroadcast/internal/broadcast.PluginVersion=$Version"

    Write-Host "==> Building build/bin/poundcontrol-nvidiabroadcast.wasm (wasip1/wasm reactor)"
    $prevGOOS = $env:GOOS
    $prevGOARCH = $env:GOARCH
    try {
        $env:GOOS = "wasip1"
        $env:GOARCH = "wasm"
        go build -buildmode=c-shared -ldflags $ldflags -o "build\bin\poundcontrol-nvidiabroadcast.wasm" .
        if ($LASTEXITCODE -ne 0) { throw "wasm build failed" }
    } finally {
        $env:GOOS = $prevGOOS
        $env:GOARCH = $prevGOARCH
    }
    $item = Get-Item "build\bin\poundcontrol-nvidiabroadcast.wasm"
    Write-Host ("Built {0} ({1:N0} bytes)" -f $item.FullName, $item.Length)
}

switch ($Target) {
    "lint" { Invoke-Lint }
    "test" { Invoke-Test }
    "wasm" { Invoke-WasmBuild }
    "all"  {
        Invoke-Lint
        Invoke-Test
        Invoke-WasmBuild
    }
}
