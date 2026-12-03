param(
    [string]$BaseUrl = 'http://127.0.0.1:8080',
    [switch]$Pause
)

$ErrorActionPreference = 'Stop'
$session = New-Object Microsoft.PowerShell.Commands.WebRequestSession
$headers = @{ 'X-CSRF-Protection' = '1' }

function Send-Api {
    param([string]$Method, [string]$Path, [hashtable]$Data, [string]$PaymentKey)
    $requestHeaders = $headers.Clone()
    $request = @{
        Uri = $BaseUrl.TrimEnd('/') + $Path
        Method = $Method
        WebSession = $session
        Headers = $requestHeaders
        TimeoutSec = 10
        UseBasicParsing = $true
    }
    if ($PaymentKey) { $requestHeaders['Idempotency-Key'] = $PaymentKey }
    if ($null -ne $Data) {
        $request.ContentType = 'application/json; charset=utf-8'
        $request.Body = [Text.Encoding]::UTF8.GetBytes(($Data | ConvertTo-Json -Compress))
    }
    $response = Invoke-RestMethod @request
    return $response
}

function Show-Result {
    param([string]$Title, $Result)
    Write-Host "`n$Title" -ForegroundColor Cyan
    ConvertTo-Json -InputObject $Result -Depth 4 | Write-Host
    if ($Pause) { Read-Host 'Нажмите Enter для следующего шага' | Out-Null }
}

function Check-Obligation {
    param($Item, [string]$Status, [long]$Balance)
    if ($Item.status -ne $Status -or $Item.balance_minor -ne $Balance) {
        throw "Ожидались статус $Status и остаток $Balance коп."
    }
}

# Даты берём относительно сегодняшнего дня в часовом поясе демонстрации.
try { $zone = [TimeZoneInfo]::FindSystemTimeZoneById('Russian Standard Time') }
catch { $zone = [TimeZoneInfo]::FindSystemTimeZoneById('Europe/Moscow') }
$today = [TimeZoneInfo]::ConvertTime([DateTimeOffset]::UtcNow, $zone).Date
$health = Send-Api GET '/health'
if ($health.status -ne 'ok') { throw 'API или база данных недоступны.' }

# Новый вымышленный аккаунт позволяет повторять показ на той же базе.
$suffix = [guid]::NewGuid().ToString('N').Substring(0, 12)
$account = Send-Api POST '/api/auth/register' @{ email = "demo.$suffix@example.test"; password = [guid]::NewGuid().ToString('N') }
Show-Result '1. Зарегистрировали демо-аккаунт' $account

$client = Send-Api POST '/api/clients' @{ name = 'Студия Север'; contacts = 'demo@example.test' }
$item = Send-Api POST '/api/obligations' @{
    client_id = $client.id
    title = 'Дизайн лендинга'
    amount_minor = 3000000
    due_date = $today.AddDays(1).ToString('yyyy-MM-dd')
}
$path = "/api/obligations/$($item.id)"
Check-Obligation $item expected 3000000
Show-Result '2. Добавили клиента и обязательство на 30 000 рублей' $item

Send-Api POST "$path/payments" @{ amount_minor = 1000000 } 'demo-initial' | Out-Null
$item = Send-Api GET $path
Check-Obligation $item expected 2000000
Show-Result '3. Получили 10 000 рублей. Осталось 20 000' $item

# Для показа переносим срок на вчера, чтобы сразу увидеть работу правила просрочки.
$item = Send-Api PATCH $path @{ due_date = $today.AddDays(-1).ToString('yyyy-MM-dd') }
Check-Obligation $item overdue 2000000
$dashboard = Send-Api GET '/api/dashboard'
if ($dashboard.overdue_minor -ne 2000000 -or $dashboard.received_minor -ne 1000000) { throw 'Суммы на панели отличаются от ожидаемых.' }
Show-Result '4. Перенесли срок на вчера. На панели появились 20 000 рублей просрочки' $dashboard

Send-Api PATCH '/api/me' @{ reminders_enabled = $true } | Out-Null
Write-Host "`nОжидаем тестовое напоминание…"
$reminder = $null
for ($i = 0; $i -lt 40 -and -not $reminder; $i++) {
    $reminder = @(Send-Api GET '/api/reminders' | Where-Object { $_.obligation_id -eq $item.id -and $_.status -eq 'sent' }) | Select-Object -First 1
    if (-not $reminder) { Start-Sleep -Seconds 2 }
}
if (-not $reminder -or $reminder.delivery_mode -ne 'log') { throw 'Ожидалось напоминание в тестовом режиме. Проверьте MAIL_MODE=log.' }
Show-Result '5. Планировщик записал тестовое напоминание' $reminder

Send-Api POST "$path/payments" @{ amount_minor = 2000000 } 'demo-final' | Out-Null
$item = Send-Api GET $path
Check-Obligation $item paid 0
Show-Result '6. Получили остаток. Обязательство оплачено' $item

$dashboard = Send-Api GET '/api/dashboard'
if ($dashboard.overdue_minor -ne 0 -or $dashboard.received_minor -ne 3000000) { throw 'Итоговая сводка отличается от ожидаемой.' }
Show-Result '7. На панели 30 000 рублей получено, просрочка равна нулю' $dashboard
Send-Api POST '/api/auth/logout' | Out-Null
