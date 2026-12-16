<#
.SYNOPSIS
  Smoke-tests a release build, like runSmoke in desktop/scripts/package.mjs.

.DESCRIPTION
  Starts icode_dive_desktop.exe with ICODE_DIVE_SMOKE=1 and a throwaway profile
  (--user-data-dir). The app checks that the sidecar answers, that the Dive Bar
  exists and renders, and that whisper.cpp is bundled; it saves a PNG of the
  Dive Bar and exits with 0 (ICODE_DIVE_SMOKE_OK) or 1 (ICODE_DIVE_SMOKE_FAILED).

  Build first:  flutter build windows --release
  Bundle whisper with:  node sidecar/scripts/fetch-whisper.mjs --platform win32-x64 --model base
  (before the build), or point ICODE_DIVE_WHISPER_BIN/_MODEL at an install.

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File tool/smoke.ps1
#>
param(
  [string]$Exe = (Join-Path $PSScriptRoot '..\build\windows\x64\runner\Release\icode_dive_desktop.exe'),
  [int]$TimeoutSeconds = 60
)

$ErrorActionPreference = 'Stop'

if (-not (Test-Path $Exe)) {
  throw "Release build not found at $Exe. Run 'flutter build windows --release' first."
}
$exePath = (Resolve-Path $Exe).Path
$bundle = Split-Path $exePath
$sidecar = Join-Path $bundle 'sidecar\icode-dive-sidecar.exe'
if (-not (Test-Path $sidecar)) {
  throw "The sidecar is not bundled ($sidecar). Build it (go build in sidecar/) and rebuild the app."
}

$outDir = Join-Path (Split-Path $bundle) 'smoke'
$profileDir = Join-Path $outDir 'smoke-profile'
$screenshot = Join-Path $outDir 'smoke-bar.png'
$stdoutLog = Join-Path $outDir 'smoke-stdout.log'
$stderrLog = Join-Path $outDir 'smoke-stderr.log'
New-Item -ItemType Directory -Force $outDir | Out-Null
Remove-Item -Recurse -Force $profileDir -ErrorAction SilentlyContinue
Remove-Item -Force $screenshot, $stdoutLog, $stderrLog -ErrorAction SilentlyContinue

# Same switches as the Electron smoke run. Model settings come from the fresh
# profile (mock provider, review policy).
$smokeEnv = @{
  ICODE_DIVE_SMOKE            = '1'
  ICODE_DIVE_SMOKE_SCREENSHOT = $screenshot
  ICODE_DIVE_BRIDGE           = 'mock'
  ICODE_DIVE_PTT              = 'off'
  ICODE_DIVE_STT_PROVIDER     = 'mock'
}
$saved = @{}
foreach ($name in $smokeEnv.Keys) {
  $saved[$name] = [Environment]::GetEnvironmentVariable($name, 'Process')
  [Environment]::SetEnvironmentVariable($name, $smokeEnv[$name], 'Process')
}

try {
  $process = Start-Process -FilePath $exePath -ArgumentList "--user-data-dir=`"$profileDir`"" `
    -WorkingDirectory $bundle -RedirectStandardOutput $stdoutLog -RedirectStandardError $stderrLog -PassThru
  # Without an open handle, ExitCode stays empty once the process is gone.
  $null = $process.Handle
  if (-not $process.WaitForExit($TimeoutSeconds * 1000)) {
    # Only the process this script started.
    Stop-Process -Id $process.Id -Force -ErrorAction SilentlyContinue
    throw "Smoke run did not finish within $TimeoutSeconds s."
  }
  $process.WaitForExit()
  $code = $process.ExitCode
} finally {
  foreach ($name in $smokeEnv.Keys) {
    [Environment]::SetEnvironmentVariable($name, $saved[$name], 'Process')
  }
}

$output = @(Get-Content $stdoutLog, $stderrLog -ErrorAction SilentlyContinue) -join [Environment]::NewLine
if ($output) { Write-Host $output }
if ($code -ne 0) {
  throw "Smoke run exited with code $code."
}
if (-not (Test-Path $screenshot) -or (Get-Item $screenshot).Length -eq 0) {
  throw "Smoke run did not save the Dive Bar screenshot ($screenshot)."
}
Write-Host "SMOKE_OK $screenshot"
