$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
Push-Location $projectRoot
try {
    & (Join-Path $PSScriptRoot 'setup.ps1')
    Get-Content -LiteralPath (Join-Path $projectRoot '.env') | ForEach-Object {
        if ($_ -match '^([A-Z_]+)=(.*)$') { [Environment]::SetEnvironmentVariable($matches[1], $matches[2], 'Process') }
    }
    docker compose -f compose.dev.yaml up -d --wait mysql redis
    if ($LASTEXITCODE -ne 0) { throw 'Database startup failed' }
    $env:MYSQL_DSN = "gamelink:$($env:MYSQL_PASSWORD)@tcp(127.0.0.1:13306)/gamelink?charset=utf8mb4&parseTime=true&loc=UTC"
    $env:REDIS_ADDR = '127.0.0.1:16379'
    $env:APP_ORIGIN = 'http://localhost:5173'
    go run ./cmd/server
    if ($LASTEXITCODE -ne 0) { throw 'API stopped with an error' }
} finally { Pop-Location }
