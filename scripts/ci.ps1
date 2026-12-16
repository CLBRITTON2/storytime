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

# The display half of DEVMODEW: dmPosition to dmDisplayFixedOutput share their bytes with the printer fields.
Add-Type -Name Display -Namespace StorytimeCi -MemberDefinition @'
[StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
public struct DisplayMode {
    [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 32)] public string DeviceName;
    public short SpecVersion, DriverVersion, Size, DriverExtra;
    public int Fields, PositionX, PositionY, DisplayOrientation, DisplayFixedOutput;
    public short Color, Duplex, YResolution, TTOption, Collate;
    [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 32)] public string FormName;
    public short LogPixels;
    public int BitsPerPel, PelsWidth, PelsHeight, DisplayFlags, DisplayFrequency;
    public int IcmMethod, IcmIntent, MediaType, DitherType, Reserved1, Reserved2, PanningWidth, PanningHeight;
}
[DllImport("user32.dll", CharSet = CharSet.Unicode)]
public static extern bool EnumDisplaySettings(string device, int modeNumber, ref DisplayMode mode);
[DllImport("user32.dll", CharSet = CharSet.Unicode)]
public static extern int ChangeDisplaySettings(ref DisplayMode mode, int flags);
[DllImport("user32.dll", CharSet = CharSet.Unicode, EntryPoint = "ChangeDisplaySettingsW")]
public static extern int ChangeDisplaySettingsToRegistryMode(IntPtr noMode, int flags);
[DllImport("kernel32.dll")]
public static extern uint WTSGetActiveConsoleSessionId();
'@

function Get-DisplayMode([int] $ModeNumber) {
    $mode = New-Object StorytimeCi.Display+DisplayMode
    $mode.Size = [Runtime.InteropServices.Marshal]::SizeOf($mode)
    if (-not [StorytimeCi.Display]::EnumDisplaySettings([NullString]::Value, $ModeNumber, [ref] $mode)) { return $null }
    return $mode
}

# The web driver's --video tests place a 1280x800 page and its frame on the screen. The registry mode is left
# untouched, so the finally restores it.
$enumCurrentSettings = -1
$raiseScreen = $false
if ([StorytimeCi.Display]::WTSGetActiveConsoleSessionId() -eq (Get-Process -Id $PID).SessionId) {
    $current = Get-DisplayMode -ModeNumber $enumCurrentSettings
    if (-not $current) { throw "EnumDisplaySettings found no current mode for the console session's screen" }
    $raiseScreen = $current.PelsWidth -lt 1920 -or $current.PelsHeight -lt 1080
}
if ($raiseScreen) {
    $modes = @(for ($number = 0; $mode = Get-DisplayMode -ModeNumber $number; $number++) { $mode })
    $fullHd = $modes | Where-Object { $_.PelsWidth -eq 1920 -and $_.PelsHeight -eq 1080 } | Select-Object -First 1
    if (-not $fullHd) {
        $offered = ($modes | ForEach-Object { "$($_.PelsWidth)x$($_.PelsHeight)" } | Sort-Object -Unique) -join ', '
        throw "the screen is $($current.PelsWidth)x$($current.PelsHeight) and offers no 1920x1080 mode, only $offered"
    }
    $raiseResult = [StorytimeCi.Display]::ChangeDisplaySettings([ref] $fullHd, 0)
    if ($raiseResult -ne 0) { throw "ChangeDisplaySettings to 1920x1080 returned $raiseResult, the screen stays $($current.PelsWidth)x$($current.PelsHeight)" }
    Write-Output "Screen raised from $($current.PelsWidth)x$($current.PelsHeight) to 1920x1080 for the tests"
}
$restoreResult = 0
try {
    go -C $repo build ./...
    dotnet publish (Join-Path $windowsDriver 'driver') -o (Join-Path $windowsDriver 'bin')
    dotnet test (Join-Path $windowsDriver 'tests')
    npm --prefix $webDriver install
    npm --prefix $webDriver exec -- playwright install firefox
    npm --prefix $webDriver test
    go -C $repo test -count=1 -v ./...
} finally {
    # A throw here would replace a failing step's error, so the restore's failure is written now and thrown below.
    if ($raiseScreen) {
        $restoreResult = [StorytimeCi.Display]::ChangeDisplaySettingsToRegistryMode([IntPtr]::Zero, 0)
        if ($restoreResult -ne 0) { [Console]::Error.WriteLine("ChangeDisplaySettings back to the registry mode returned $restoreResult") }
    }
}
if ($restoreResult -ne 0) { throw "ChangeDisplaySettings back to the registry mode returned $restoreResult" }
