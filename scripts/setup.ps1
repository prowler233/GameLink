$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
$envPath = Join-Path $projectRoot '.env'
if (Test-Path -LiteralPath $envPath) { Write-Host '.env already exists; preserved.'; exit 0 }
function New-Secret {
    $buffer = New-Object byte[] 32
    $rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    try { $rng.GetBytes($buffer) } finally { $rng.Dispose() }
    return ([BitConverter]::ToString($buffer)).Replace('-', '').ToLowerInvariant()
}
$content = @"
MYSQL_ROOT_PASSWORD=$(New-Secret)
MYSQL_PASSWORD=$(New-Secret)
REDIS_PASSWORD=$(New-Secret)
JWT_SECRET=$(New-Secret)
ADMIN_EMAIL=admin@gamelink.local
ADMIN_PASSWORD=$(New-Secret)
APP_ORIGIN=http://localhost:8088
COOKIE_SECURE=false
"@
[System.IO.File]::WriteAllText($envPath, $content, [System.Text.UTF8Encoding]::new($false))
Write-Host 'Created .env with random credentials. Read ADMIN_PASSWORD locally to sign in as admin.'
