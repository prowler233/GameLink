param([switch]$Browser)
$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
Push-Location $projectRoot
try {
    docker compose -f compose.test.yaml run --build --rm test
    if ($LASTEXITCODE -ne 0) { throw 'Go race/integration tests failed' }
    Push-Location (Join-Path $projectRoot 'web')
    try {
        npm test
        if ($LASTEXITCODE -ne 0) { throw 'Frontend unit tests failed' }
        npm run build
        if ($LASTEXITCODE -ne 0) { throw 'TypeScript or production build failed' }
        if ($Browser) {
            npm run test:e2e
            if ($LASTEXITCODE -ne 0) { throw 'Browser tests failed' }
        }
    } finally { Pop-Location }
} finally { Pop-Location }
