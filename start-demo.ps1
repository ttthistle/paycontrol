param(
    [string]$PostgresBin,
    [switch]$StopDatabase,
    [switch]$Test
)

$ErrorActionPreference = 'Stop'

# Find the PostgreSQL binaries from a standard Windows installation.
if ([string]::IsNullOrWhiteSpace($PostgresBin)) {
    $postgresRoot = Join-Path $env:ProgramFiles 'PostgreSQL'
    $installed = Get-ChildItem -LiteralPath $postgresRoot -Directory -ErrorAction SilentlyContinue |
        Where-Object { $_.Name -match '^\d+$' -and (Test-Path (Join-Path $_.FullName 'bin\pg_ctl.exe')) } |
        Sort-Object { [int]$_.Name } -Descending | Select-Object -First 1
    if (-not $installed) { throw 'PostgreSQL tools were not found. Pass -PostgresBin with the full bin folder path.' }
    $PostgresBin = Join-Path $installed.FullName 'bin'
}

$pgCtl = Join-Path $PostgresBin 'pg_ctl.exe'
$root = Join-Path $env:LOCALAPPDATA 'PayControlDemo'
$data = Join-Path $root 'postgres'
$dbLog = Join-Path $root 'postgres.log'
$passwordFile = Join-Path $root 'local-password.txt'
$marker = Join-Path $data 'PG_VERSION'
$preferredPorts = 15432, 25432, 35432

if ($StopDatabase) {
    if (Test-Path -LiteralPath $marker) {
        & $pgCtl status -D $data | Out-Null
        if ($LASTEXITCODE -eq 0) {
            & $pgCtl stop -D $data -m fast -w
            if ($LASTEXITCODE -ne 0) { throw 'Could not stop the PayControl demo database.' }
        }
    }
    return
}

Get-Command go -ErrorAction Stop | Out-Null
New-Item -ItemType Directory -Path $root -Force | Out-Null

# Initialize a private, loopback-only database. The installed PostgreSQL service is untouched.
if (-not (Test-Path -LiteralPath $marker)) {
    $password = [guid]::NewGuid().ToString('N')
    Set-Content -LiteralPath $passwordFile -Value $password -Encoding Ascii
    & (Join-Path $PostgresBin 'initdb.exe') -D $data -U paycontrol --encoding=UTF8 --locale=C --auth=scram-sha-256 --pwfile=$passwordFile
    if ($LASTEXITCODE -ne 0) { throw 'Could not initialize PostgreSQL.' }
    Add-Content -LiteralPath (Join-Path $data 'postgresql.conf') -Encoding Ascii -Value @('', "listen_addresses = '127.0.0.1'", "port = $($preferredPorts[0])")
}
$password = (Get-Content -LiteralPath $passwordFile -Raw).Trim()
& $pgCtl status -D $data | Out-Null
if ($LASTEXITCODE -ne 0) {
    # Check which loopback ports Windows lets us use before starting PostgreSQL.
    $port = $null
    foreach ($candidate in $preferredPorts) {
        $listener = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, $candidate)
        try {
            $listener.ExclusiveAddressUse = $true
            $listener.Start()
            $port = $candidate
            break
        } catch [Net.Sockets.SocketException] {
            Write-Host "Demo PostgreSQL port $candidate is unavailable. Trying the next port."
        } finally {
            $listener.Stop()
        }
    }
    if ($null -eq $port) { throw "No available demo PostgreSQL port. Tried $($preferredPorts -join ', ')." }
    & $pgCtl start -D $data -l $dbLog -w -t 30 -o "-h 127.0.0.1 -p $port"
    if ($LASTEXITCODE -ne 0) { throw "Could not start PostgreSQL. Check $dbLog." }
} else {
    # PostgreSQL records the actual port on line four while the database is running.
    $runningInstance = Get-Content -LiteralPath (Join-Path $data 'postmaster.pid') -TotalCount 4
    $port = [int]$runningInstance[3]
    if ($port -lt 1 -or $port -gt 65535) { throw 'Could not read the running demo database port.' }
}
Write-Host "Demo PostgreSQL: 127.0.0.1:$port"

Push-Location -LiteralPath $PSScriptRoot
try {
    $env:DATABASE_URL = "postgres://paycontrol:${password}@127.0.0.1:${port}/postgres?sslmode=disable"
    $env:APP_ADDR = '127.0.0.1:8080'
    $env:APP_TIMEZONE = 'Europe/Moscow'
    $env:COOKIE_SECURE = 'false'
    $env:MAIL_MODE = 'log'
    $env:REMINDER_INTERVAL = '2s'
    if ($Test) {
        $env:PAYCONTROL_TEST_DATABASE_URL = $env:DATABASE_URL
        go test -count=1 -v ./...
        if ($LASTEXITCODE -ne 0) { throw 'PayControl tests failed.' }
    } else {
        Write-Host 'PayControl API: http://127.0.0.1:8080/health'
        Write-Host 'Open another PowerShell window to run demo.ps1. Press Ctrl+C here to stop the API.'
        go run .
        if ($LASTEXITCODE -ne 0) { throw 'PayControl API stopped with an error.' }
    }
} finally {
    Pop-Location
}
