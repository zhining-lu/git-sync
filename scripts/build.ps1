# 构建 / 打包脚本：生成 dist\gitsync.exe，并在缺失时下载 MinGit
# 用法：powershell -ExecutionPolicy Bypass -File scripts\build.ps1

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$dist = Join-Path $root 'dist'
$version = '0.4.0'

New-Item -ItemType Directory -Force -Path $dist | Out-Null

Write-Host '[1/2] go build ...'
$env:GOFLAGS = '-mod=mod'
Push-Location $root
try {
    & go build -trimpath -ldflags "-s -w -X main.version=$version" -o (Join-Path $dist 'gitsync.exe') .
    if ($LASTEXITCODE -ne 0) { throw 'go build failed' }
} finally {
    Pop-Location
}

$gitExe = Join-Path $dist 'git\cmd\git.exe'
if (-not (Test-Path $gitExe)) {
    Write-Host '[2/2] downloading MinGit ...'
    $zip = Join-Path $dist 'mingit.zip'
    $url = 'https://github.com/git-for-windows/git/releases/download/v2.47.1.windows.1/MinGit-2.47.1-64-bit.zip'
    $ProgressPreference = 'SilentlyContinue'
    Invoke-WebRequest -Uri $url -OutFile $zip -UseBasicParsing
    Expand-Archive -Path $zip -DestinationPath (Join-Path $dist 'git') -Force
    Remove-Item $zip -Force
} else {
    Write-Host '[2/2] MinGit already present, skip download.'
}

Write-Host "OK -> $(Join-Path $dist 'gitsync.exe')"
