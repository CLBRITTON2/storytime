#Requires -Version 7
# Starts the release example's lab on 127.0.0.1: Gitea with the checkout repo, the checkout service, Prometheus and
# Grafana. Downloads stay in .lab, run data in .lab\run, which teardown.ps1 deletes.
$ErrorActionPreference = 'Stop'
$lab = Join-Path $PSScriptRoot '.lab'
$run = Join-Path $lab 'run'
$gitea = Join-Path $lab 'gitea-28.4.0.exe'
$prometheus = Join-Path $lab 'prometheus-3.17.0.windows-amd64'
$grafana = Join-Path $lab 'grafana-13.4.0'
$downloads = @(
    @{ Path = $gitea; Sha256 = 'f67cfc9179dbcf43d730622df5006ee2fa64f626422c734cea89af50f7ad7cc3'
        Url = 'https://github.com/go-gitea/gitea/releases/download/v28.4.0/gitea-28.4.0-windows-amd64.exe' }
    @{ Path = $prometheus; Sha256 = '855e5b8faef5b332da9ee49dd18cb14eaa8e215cdccf0a7e54c3f24cec39f3d9'
        Url = 'https://github.com/prometheus/prometheus/releases/download/v3.17.0/prometheus-3.17.0.windows-amd64.zip' }
    @{ Path = $grafana; Sha256 = '9e2d038a17208050b07ad6650a6fbb05f226c559417cd219d913ced206aa1be1'
        Url = 'https://dl.grafana.com/oss/release/grafana-13.4.0.windows-amd64.zip' }
)
$ports = 8641, 8642, 8643, 8644

function Test-Listening([int]$port) {
    [bool](Get-NetTCPConnection -State Listen -LocalPort $port -ErrorAction SilentlyContinue)
}

function Wait-Until([scriptblock]$condition, [string]$failure) {
    $deadline = (Get-Date).AddMinutes(2)
    while (-not (& $condition)) {
        if ((Get-Date) -gt $deadline) { throw "$failure within 2 minutes" }
        Start-Sleep -Milliseconds 500
    }
}

function Start-SavedProcess([string]$name, [string]$program, [string[]]$arguments) {
    $process = Start-Process $program -ArgumentList $arguments -WindowStyle Hidden -PassThru `
        -RedirectStandardOutput "$run\$name.out.log" -RedirectStandardError "$run\$name.err.log"
    Set-Content "$run\$name.pid" $process.Id
}

function Invoke-Gitea([string]$user, [string]$method, [string]$path, [hashtable]$body) {
    $password = ConvertTo-SecureString (Get-Content "$run\$user.password") -AsPlainText -Force
    $credential = [pscredential]::new($user, $password)
    $null = Invoke-RestMethod "http://127.0.0.1:8641/api/v1$path" -Method $method -Body ($body | ConvertTo-Json) `
        -ContentType 'application/json' -Authentication Basic -Credential $credential -AllowUnencryptedAuthentication
}

if (Test-Path $run) { throw "$run is left from an earlier run: run teardown.ps1 first" }
foreach ($port in $ports) {
    if (Test-Listening $port) { throw "port $port is in use" }
}
$null = New-Item -ItemType Directory "$run\gitea", "$run\grafana"
foreach ($download in $downloads) {
    if (Test-Path $download.Path) { continue }
    $file = Join-Path $lab (Split-Path $download.Url -Leaf)
    Invoke-WebRequest $download.Url -OutFile $file
    $sha256 = (Get-FileHash $file -Algorithm SHA256).Hash
    if ($sha256 -ne $download.Sha256) { throw "$($download.Url) has SHA-256 $sha256, not $($download.Sha256)" }
    if ($file.EndsWith('.zip')) {
        Expand-Archive $file $lab
        Remove-Item $file
    } else {
        Move-Item $file $download.Path
    }
}
foreach ($user in 'alex', 'maya') {
    Set-Content "$run\$user.password" ([Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(16)))
}

# Gitea writes its generated secrets into the app.ini it runs with, so it runs with a copy.
Copy-Item "$PSScriptRoot\gitea\app.ini" "$run\gitea\app.ini"
$giteaArguments = '--config', "$run\gitea\app.ini", '--work-path', "$run\gitea"
Start-SavedProcess gitea $gitea (@('web') + $giteaArguments)
Wait-Until { (Test-Listening 8641) -and (Invoke-WebRequest http://127.0.0.1:8641/api/healthz -SkipHttpErrorCheck).StatusCode -eq 200 } `
    'Gitea did not answer its health check'
foreach ($user in 'alex', 'maya') {
    $output = & $gitea admin user create @giteaArguments --username $user --email "$user@example.com" `
        --password (Get-Content "$run\$user.password") --must-change-password=false --admin=$($user -eq 'alex') 2>&1
    if ($LASTEXITCODE -ne 0) { throw "gitea admin user create $user exited $LASTEXITCODE`n$output" }
}
Invoke-Gitea alex POST /user/repos @{ name = 'checkout'; default_branch = 'main' }
# Indented and ended as Gitea's web editor writes it, so story 2's fix there gives back the same file.
$config = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes("{`n    `"timeout_ms`": 2000`n}"))
Invoke-Gitea alex POST /repos/alex/checkout/contents/config.json @{ content = $config; message = 'Wait 2 s for the payment provider' }
Invoke-Gitea alex PUT /repos/alex/checkout/collaborators/maya @{ permission = 'write' }

Start-SavedProcess service node "$PSScriptRoot\service.mts", 8644, `
    'http://127.0.0.1:8641/alex/checkout/raw/branch/main/config.json', "$run\service.log"
Start-SavedProcess prometheus "$prometheus\prometheus.exe" "--config.file=$PSScriptRoot\prometheus\prometheus.yml", `
    "--storage.tsdb.path=$run\prometheus", '--web.listen-address=127.0.0.1:8642'

$env:GF_PATHS_DATA = "$run\grafana"
$env:GF_PATHS_LOGS = "$run\grafana"
$env:GF_PATHS_PROVISIONING = "$PSScriptRoot\grafana"
$env:GF_SERVER_HTTP_ADDR = '127.0.0.1'
$env:GF_SERVER_HTTP_PORT = '8643'
$env:GF_SECURITY_ADMIN_USER = 'alex'
$env:GF_SECURITY_ADMIN_PASSWORD = Get-Content "$run\alex.password"
$env:GF_PLUGINS_PREINSTALL_DISABLED = 'true'
$env:GF_ANALYTICS_REPORTING_ENABLED = 'false'
$env:GF_ANALYTICS_CHECK_FOR_UPDATES = 'false'
$env:GF_ANALYTICS_CHECK_FOR_PLUGIN_UPDATES = 'false'
$env:GF_NEWS_NEWS_FEED_ENABLED = 'false'
Start-SavedProcess grafana "$grafana\bin\grafana.exe" server, '--homepath', $grafana
foreach ($port in $ports) { Wait-Until { Test-Listening $port } "nothing listened on port $port" }
Wait-Until { (Invoke-WebRequest http://127.0.0.1:8643/api/health -SkipHttpErrorCheck).StatusCode -eq 200 } `
    'Grafana did not answer its health check'
