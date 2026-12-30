# Локальная разработка одной командой: база, API и frontend вместе.
#
#   npm run dev          (из корня репозитория)
#   или: powershell -ExecutionPolicy Bypass -File dev.ps1
#
# Ключи 2GIS, ADMIN_LOGIN/ADMIN_PASSWORD, JWT_SECRET и прочее берутся из deploy\.env.local
# (в git не попадает; список переменных — deploy\.env.example).
# Frontend слушает все адреса (--host), поэтому открывается и с телефона в той же Wi-Fi.
# Остановка — Ctrl+C: API и frontend закрываются, база в Docker остаётся.

$ErrorActionPreference = 'Stop'
$root = $PSScriptRoot
$envFile = Join-Path $root 'deploy\.env.local'
$apiPort = 8080
$webPort = 5173

if (-not (Test-Path $envFile)) {
    throw "Нет $envFile. Создайте его по образцу deploy\.env.example."
}

# Читаем KEY=VALUE, пропуская комментарии и пустые значения. Значения не выводим.
$vars = @{}
foreach ($line in Get-Content $envFile -Encoding utf8) {
    if ($line -match '^\s*([A-Z0-9_]+)\s*=\s*(.*?)\s*$' -and $Matches[2] -ne '') {
        $vars[$Matches[1]] = $Matches[2].Trim('"', "'")
    }
}
$missing = @('DGIS_API_KEY', 'DGIS_MAPGL_KEY', 'ADMIN_LOGIN', 'ADMIN_PASSWORD') | Where-Object { -not $vars.ContainsKey($_) }
if ($missing) { Write-Warning "В $envFile не заполнено: $($missing -join ', ') — часть функций работать не будет." }

foreach ($p in @($apiPort, $webPort)) {
    if (Get-NetTCPConnection -State Listen -LocalPort $p -ErrorAction SilentlyContinue) {
        throw "Порт $p уже занят (возможно, сервис уже запущен в другом окне)."
    }
}

# Адрес ПК в локальной сети — для ссылки с телефона и ссылок отслеживания в уведомлениях.
# Сначала физические адаптеры (Wi-Fi, Ethernet) со шлюзом, виртуальные (VPN, WSL) — в последнюю очередь.
$lanIp = Get-NetIPConfiguration -ErrorAction SilentlyContinue |
    Where-Object { $_.IPv4Address -and $_.NetAdapter.Status -eq 'Up' } |
    Sort-Object { [int][bool]$_.NetAdapter.Virtual }, { [int](-not $_.IPv4DefaultGateway) } |
    ForEach-Object { @($_.IPv4Address)[0].IPAddress } | Select-Object -First 1

# cmd /c: в PowerShell 5.1 перенаправленный stderr внешней программы при 'Stop' становится исключением.
function Test-Docker { cmd /c 'docker info >nul 2>&1'; return $LASTEXITCODE -eq 0 }

Write-Host '1/3 База данных (docker compose)...' -ForegroundColor Cyan
if (-not (Test-Docker)) {
    # Docker Desktop ставится в Program Files или в профиль пользователя; docker.exe лежит в его resources\bin.
    $candidates = @(
        (Join-Path $env:ProgramFiles 'Docker\Docker\Docker Desktop.exe'),
        (Join-Path $env:LOCALAPPDATA 'Programs\DockerDesktop\Docker Desktop.exe')
    )
    $cli = Get-Command docker -ErrorAction SilentlyContinue
    if ($cli) { $candidates += Join-Path (Split-Path (Split-Path (Split-Path $cli.Source))) 'Docker Desktop.exe' }
    $desktop = $candidates | Where-Object { Test-Path $_ } | Select-Object -First 1
    if (-not $desktop) { throw 'Docker не запущен. Запустите Docker Desktop и повторите.' }
    Write-Host '  Docker не запущен — запускаю Docker Desktop (до 2 минут)...'
    Start-Process $desktop
    for ($i = 0; $i -lt 60; $i++) {
        Start-Sleep -Seconds 2
        if (Test-Docker) { break }
    }
    if (-not (Test-Docker)) { throw 'Docker Desktop не запустился за 2 минуты.' }
}
Push-Location $root
try { docker compose up -d --wait; if ($LASTEXITCODE) { throw 'docker compose не запустился' } } finally { Pop-Location }

if (-not (Test-Path (Join-Path $root 'frontend\node_modules'))) {
    Write-Host '  Устанавливаю зависимости frontend (npm install)...'
    Push-Location (Join-Path $root 'frontend')
    try { npm install; if ($LASTEXITCODE) { throw 'npm install не прошёл' } } finally { Pop-Location }
}

# Переменные окружения для дочерних процессов. Если скрипт запущен прямо в вашем окне PowerShell,
# в конце прежние значения возвращаются.
$saved = @{}
function Set-DevEnv([string]$name, [string]$value) {
    if (-not $saved.ContainsKey($name)) { $saved[$name] = [Environment]::GetEnvironmentVariable($name) }
    [Environment]::SetEnvironmentVariable($name, $value)
}
foreach ($k in $vars.Keys) { Set-DevEnv $k $vars[$k] }
Set-DevEnv 'HTTP_ADDR' "127.0.0.1:$apiPort"            # API наружу не смотрит: телефон ходит через прокси Vite
Set-DevEnv 'VITE_API_PROXY' "http://127.0.0.1:$apiPort"
if (-not $vars.ContainsKey('PUBLIC_URL')) {
    $host_ = if ($lanIp) { $lanIp } else { 'localhost' }
    Set-DevEnv 'PUBLIC_URL' "http://${host_}:$webPort"
}
# Настройки для туннеля/сервера, в разработке не нужны.
foreach ($k in @('STATIC_DIR', 'TRUST_PROXY')) { Set-DevEnv $k $null }

function Stop-Tree($proc) {
    if ($proc -and -not $proc.HasExited) { cmd /c "taskkill /T /F /PID $($proc.Id) >nul 2>&1" }
}

function Wait-Http([string]$url, $proc, [string]$name, [int]$seconds) {
    for ($i = 0; $i -lt $seconds; $i++) {
        if ($proc.HasExited) { throw "$name завершился с ошибкой (см. вывод выше)." }
        try { if ((Invoke-WebRequest $url -UseBasicParsing -TimeoutSec 2).StatusCode -eq 200) { return } } catch {}
        Start-Sleep -Seconds 1
    }
    throw "$name не ответил за $seconds с."
}

$api = $null
$web = $null
try {
    Write-Host '2/3 API (go run ./cmd/api)...' -ForegroundColor Cyan
    $api = Start-Process go -ArgumentList 'run', './cmd/api' -WorkingDirectory (Join-Path $root 'backend') -NoNewWindow -PassThru
    Wait-Http "http://127.0.0.1:$apiPort/health" $api 'API' 180

    Write-Host '3/3 Frontend (vite --host)...' -ForegroundColor Cyan
    $web = Start-Process npm.cmd -ArgumentList 'run', 'dev', '--', '--host', '--port', $webPort, '--strictPort' `
        -WorkingDirectory (Join-Path $root 'frontend') -NoNewWindow -PassThru
    Wait-Http "http://localhost:$webPort/" $web 'Frontend' 60

    Write-Host ''
    Write-Host 'Готово.' -ForegroundColor Green
    Write-Host "  На этом ПК:  http://localhost:$webPort"
    if ($lanIp) {
        Write-Host "  С телефона:  http://${lanIp}:$webPort  (та же Wi-Fi; не открывается — разрешите Node.js во входящих в брандмауэре Windows)"
    }
    Write-Host "  Диспетчер:   /login, логин $($vars['ADMIN_LOGIN']); курьер — /courier; клиент — /register"
    Write-Host '  Остановка — Ctrl+C.'

    while (-not $api.HasExited -and -not $web.HasExited) { Start-Sleep -Milliseconds 500 }
    if ($api.HasExited) { Write-Warning 'API остановился.' } else { Write-Warning 'Frontend остановился.' }
}
finally {
    Stop-Tree $web
    Stop-Tree $api
    foreach ($k in $saved.Keys) { [Environment]::SetEnvironmentVariable($k, $saved[$k]) }
    Write-Host 'API и frontend остановлены, база в Docker продолжает работать (docker compose stop — остановить).'
}
