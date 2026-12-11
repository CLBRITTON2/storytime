#Requires -Version 7
# Stops every process setup.ps1 started, checks that their ports are free, and deletes .lab\run. The downloads stay.
$ErrorActionPreference = 'Stop'
$run = Join-Path $PSScriptRoot '.lab\run'
if (-not (Test-Path $run)) { return }

foreach ($pidFile in Get-ChildItem $run -Filter *.pid) {
    $processId = [int](Get-Content $pidFile)
    if (Get-Process | Where-Object Id -eq $processId) {
        # /T stops the children too: Gitea's git processes and Grafana's plugins.
        $output = taskkill /PID $processId /T /F 2>&1
        if ($LASTEXITCODE -ne 0) { throw "taskkill /PID $processId ($($pidFile.BaseName)) exited $LASTEXITCODE`n$output" }
    }
}
$deadline = (Get-Date).AddSeconds(30)
foreach ($port in 8641, 8642, 8643, 8644) {
    while (Get-NetTCPConnection -State Listen -LocalPort $port -ErrorAction SilentlyContinue) {
        if ((Get-Date) -gt $deadline) { throw "port $port is still in use 30 s after teardown stopped the lab" }
        Start-Sleep -Milliseconds 500
    }
}
Remove-Item -Recurse -Force $run
