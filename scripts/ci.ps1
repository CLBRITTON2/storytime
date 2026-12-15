#Requires -Version 7.3
<#
.SYNOPSIS
  Build storytime and run every test suite: the Windows driver's, the web driver's and the Go tests.

.DESCRIPTION
  Runs the same on a developer machine and on the GitHub runner. Node 26 and ffmpeg are downloaded into the temp
  folder when the PATH lacks them, since the windows-latest image has neither. Go reads go.mod and downloads the
  toolchain it names. Stops at the first step that fails. Tests that need the session shown on the screen skip
  outside it.
#>
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true

$repo = Split-Path -Parent $PSScriptRoot
$windowsDriver = Join-Path $repo 'drivers/windows'
$webDriver = Join-Path $repo 'drivers/web'
$tools = Join-Path ([IO.Path]::GetTempPath()) 'storytime-ci'

function Expand-VerifiedZip([string] $Url, [string] $Sha256, [string] $Destination) {
    if (Test-Path -Path $Destination) { Remove-Item -Path $Destination -Recurse -Force }
    $folder = (New-Item -ItemType Directory -Path $Destination).FullName
    $zip = Join-Path $folder (Split-Path -Path $Url -Leaf)
    Invoke-WebRequest -Uri $Url -OutFile $zip
    $actual = (Get-FileHash -Path $zip -Algorithm SHA256).Hash
    if ($actual -ne $Sha256) { throw "$Url has SHA-256 $actual, not $Sha256" }
    Expand-Archive -Path $zip -DestinationPath $folder
    return $folder
}

$nodeOnPath = Get-Command -Name node -ErrorAction SilentlyContinue
if (-not $nodeOnPath -or [int]((node --version) -replace '^v(\d+)\..*$', '$1') -lt 26) {
    $node = Expand-VerifiedZip -Destination (Join-Path $tools 'node') `
        -Url 'https://nodejs.org/dist/v26.15.0/node-v26.15.0-win-x64.zip' `
        -Sha256 '879421a4c4fc4c77a55c8e12ac1e1dadb3c4d4a52292d89d86a853468ba97f53'
    $env:PATH = "$(Join-Path $node 'node-v26.15.0-win-x64');$env:PATH"
}
$ffmpegAndFfprobeOnPath = @(Get-Command -Name ffmpeg, ffprobe -ErrorAction SilentlyContinue).Count -eq 2
if (-not $ffmpegAndFfprobeOnPath) {
    $ffmpeg = Expand-VerifiedZip -Destination (Join-Path $tools 'ffmpeg') `
        -Url 'https://github.com/GyanD/codexffmpeg/releases/download/9.1/ffmpeg-9.1-essentials_build.zip' `
        -Sha256 'b9bbbb3acece000cbeec994f856649354e52c773807841e78908374b24d658fd'
    $env:PATH = "$(Join-Path $ffmpeg 'ffmpeg-9.1-essentials_build/bin');$env:PATH"
}

go -C $repo build ./...
dotnet publish (Join-Path $windowsDriver 'driver') -o (Join-Path $windowsDriver 'bin')
dotnet test (Join-Path $windowsDriver 'tests')
npm --prefix $webDriver install
npm --prefix $webDriver exec -- playwright install firefox
npm --prefix $webDriver test
go -C $repo test -count=1 -v ./...
