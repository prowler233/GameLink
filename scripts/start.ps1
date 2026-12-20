$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
Push-Location $projectRoot
try {
    & (Join-Path $PSScriptRoot 'setup.ps1')
    docker compose up -d --build --wait
    if ($LASTEXITCODE -ne 0) { throw 'GameLink startup failed. Run docker compose logs --tail 100 app.' }
    Write-Host 'GameLink is ready: http://localhost:8088'
    Start-Process 'http://localhost:8088'
} finally { Pop-Location }
