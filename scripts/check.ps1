$ErrorActionPreference = "Stop"

$RepoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $RepoRoot
try {
    Write-Host "==> [1/5] gofmt" -ForegroundColor Cyan
    $unformatted = gofmt -l .
    if ($unformatted) {
        Write-Host "ERROR: Unformatted Go files:" -ForegroundColor Red
        $unformatted | ForEach-Object { Write-Host "  $_" -ForegroundColor Red }
        exit 1
    }

    Write-Host "==> [2/5] Boundary & no-os.Exit check" -ForegroundColor Cyan
    $internalGoFiles = @()
    if (Test-Path "internal") {
        $internalGoFiles = Get-ChildItem -Path "internal" -Recurse -Filter "*.go" -File |
            Where-Object { $_.Name -notlike "*_test.go" }
    }

    foreach ($file in $internalGoFiles) {
        $hit = Select-String -Path $file.FullName -Pattern '\bos\.Exit\s*\('
        if ($hit) {
            Write-Host "ERROR: os.Exit is forbidden inside internal/:" -ForegroundColor Red
            $hit | ForEach-Object { Write-Host "  $($_.Path):$($_.LineNumber): $($_.Line.Trim())" -ForegroundColor Red }
            exit 1
        }
    }

    $pureDirs = @("internal/syntax", "internal/matcher")
    $pureForbidden = '"\s*(os/exec|k8s\.io/|github\.com/bailicode/kf/internal/runner)'
    foreach ($dir in $pureDirs) {
        if (Test-Path $dir) {
            $files = Get-ChildItem -Path $dir -Recurse -Filter "*.go" -File |
                Where-Object { $_.Name -notlike "*_test.go" }
            foreach ($file in $files) {
                $hit = Select-String -Path $file.FullName -Pattern $pureForbidden
                if ($hit) {
                    Write-Host "ERROR: Pure package $dir must not import os/exec, k8s.io/, or internal/runner:" -ForegroundColor Red
                    $hit | ForEach-Object { Write-Host "  $($_.Path):$($_.LineNumber): $($_.Line.Trim())" -ForegroundColor Red }
                    exit 1
                }
            }
        }
    }

    if (Test-Path "internal/config") {
        $configForbidden = '"github\.com/bailicode/kf/internal/(runner|workflow)'
        $files = Get-ChildItem -Path "internal/config" -Recurse -Filter "*.go" -File |
            Where-Object { $_.Name -notlike "*_test.go" }
        foreach ($file in $files) {
            $hit = Select-String -Path $file.FullName -Pattern $configForbidden
            if ($hit) {
                Write-Host "ERROR: internal/config must not import internal/runner or internal/workflow:" -ForegroundColor Red
                $hit | ForEach-Object { Write-Host "  $($_.Path):$($_.LineNumber): $($_.Line.Trim())" -ForegroundColor Red }
                exit 1
            }
        }
    }

    Write-Host "==> [3/5] go vet" -ForegroundColor Cyan
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw "go vet failed" }

    Write-Host "==> [4/5] go test" -ForegroundColor Cyan
    go test -count=1 ./...
    if ($LASTEXITCODE -ne 0) { throw "go test failed" }

    Write-Host "==> [5/5] Static build" -ForegroundColor Cyan
    $tmpBin = Join-Path ([System.IO.Path]::GetTempPath()) "kf-check-$([System.Guid]::NewGuid().ToString('N')).exe"
    $prevCgo = $env:CGO_ENABLED
    try {
        $env:CGO_ENABLED = "0"
        go build -o $tmpBin ./cmd/kf
        if ($LASTEXITCODE -ne 0) { throw "static build failed" }
    } finally {
        $env:CGO_ENABLED = $prevCgo
        if (Test-Path $tmpBin) { Remove-Item -Force $tmpBin }
    }

    Write-Host "ALL CHECKS PASSED" -ForegroundColor Green
} finally {
    Pop-Location
}
