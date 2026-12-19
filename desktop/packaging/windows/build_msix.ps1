# Packages the Windows exe into an (unsigned) MSIX. The Store signs it on ingestion.
# Required env: MSIX_IDENTITY_NAME, MSIX_PUBLISHER, MSIX_PUBLISHER_DISPLAY_NAME
param(
  [Parameter(Mandatory = $true)][string]$Version,   # e.g. 26.1219.7.0
  [Parameter(Mandatory = $true)][string]$Exe,       # path to built exe
  [Parameter(Mandatory = $true)][string]$AssetsDir, # dir with the PNG logos
  [Parameter(Mandatory = $true)][string]$Out        # output .msix path
)
$ErrorActionPreference = 'Stop'

foreach ($name in 'MSIX_IDENTITY_NAME', 'MSIX_PUBLISHER', 'MSIX_PUBLISHER_DISPLAY_NAME') {
  if (-not (Get-Item "env:$name" -ErrorAction SilentlyContinue)) { throw "Missing env var $name" }
}
if ($Version -notmatch '^\d+\.\d+\.\d+\.0$') { throw "Invalid MSIX version '$Version'" }

$staging = Join-Path $env:RUNNER_TEMP 'msix-staging'
Remove-Item $staging -Recurse -Force -ErrorAction SilentlyContinue
New-Item -ItemType Directory -Force -Path "$staging/Assets" | Out-Null

Copy-Item $Exe "$staging/Kvittoburken.exe"
Copy-Item "$AssetsDir/*.png" "$staging/Assets/"

$manifest = Get-Content "$PSScriptRoot/AppxManifest.xml.tmpl" -Raw
$esc = { param($s) [System.Security.SecurityElement]::Escape($s) }
$manifest = $manifest.Replace('__IDENTITY_NAME__', (& $esc $env:MSIX_IDENTITY_NAME)).
  Replace('__PUBLISHER__', (& $esc $env:MSIX_PUBLISHER)).
  Replace('__PUBLISHER_DISPLAY_NAME__', (& $esc $env:MSIX_PUBLISHER_DISPLAY_NAME)).
  Replace('__VERSION__', $Version)
Set-Content -Path "$staging/AppxManifest.xml" -Value $manifest -Encoding utf8

$makeappx = Get-ChildItem "${env:ProgramFiles(x86)}/Windows Kits/10/bin/*/x64/makeappx.exe" |
  Sort-Object FullName -Descending | Select-Object -First 1
if (-not $makeappx) { throw 'makeappx.exe not found' }

New-Item -ItemType Directory -Force -Path (Split-Path $Out) | Out-Null
& $makeappx.FullName pack /d $staging /p $Out /o
if ($LASTEXITCODE -ne 0) { throw 'makeappx failed' }
