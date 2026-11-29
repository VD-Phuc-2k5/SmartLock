<#
.SYNOPSIS
  Run idf.py for the SmartLock firmware with ESP-IDF 5.5.2 on Windows.

.DESCRIPTION
  ESP-IDF builds on Windows fail when source, toolchain or object paths exceed 260
  characters (e.g. "bits/c++config.h: No such file or directory"). The repository,
  ESP-IDF and its tools directory are therefore mapped to short drive letters with
  `subst` (S:, I:, T: by default) and the build directory is S:\build.
  ESP-IDF is taken from $env:IDF_PATH / $env:IDF_TOOLS_PATH unless -IdfPath /
  -ToolsPath are passed.

.EXAMPLE
  ./tools/idf.ps1 build
  ./tools/idf.ps1 -p COM5 flash
  ./tools/idf.ps1 menuconfig
#>
[CmdletBinding(PositionalBinding = $false)]
param(
    [string]$IdfPath = $env:IDF_PATH,
    [string]$ToolsPath = $env:IDF_TOOLS_PATH,
    [string]$Drive = 'S:',
    [string]$IdfDrive = 'I:',
    [string]$ToolsDrive = 'T:',
    [Parameter(ValueFromRemainingArguments = $true)][string[]]$IdfArgs
)
$ErrorActionPreference = 'Stop'

function Mount-ShortPath([string]$Letter, [string]$Target) {
    $Target = (Resolve-Path $Target).Path.TrimEnd('\')
    $current = @(subst) | Where-Object { $_ -match "^$([regex]::Escape($Letter))\\: => (.*)$" } | Select-Object -First 1
    if (-not $current) {
        if (Test-Path "$Letter\") { throw "$Letter is in use; pass a free drive letter." }
        subst $Letter $Target
    } elseif (($current -replace '^.*=> ', '').TrimEnd('\') -ne $Target) {
        throw "$Letter is already mapped elsewhere: $current. Pass a free drive letter."
    }
    return "$Letter\"
}

if (-not $IdfPath -or -not (Test-Path (Join-Path $IdfPath 'tools/idf.py'))) {
    throw 'ESP-IDF v5.5.2 not found. Set IDF_PATH (and IDF_TOOLS_PATH) or pass -IdfPath/-ToolsPath.'
}
if (-not $ToolsPath) { $ToolsPath = Join-Path $env:USERPROFILE '.espressif' }

$repoRoot = Mount-ShortPath $Drive (Split-Path -Parent $PSScriptRoot)
$env:IDF_PATH = (Mount-ShortPath $IdfDrive $IdfPath).TrimEnd('\')
$env:IDF_TOOLS_PATH = (Mount-ShortPath $ToolsDrive $ToolsPath).TrimEnd('\')

$python = Get-ChildItem (Join-Path $env:IDF_TOOLS_PATH 'python_env') -Filter 'idf5.5*_env' -Directory |
    ForEach-Object { Join-Path $_.FullName 'Scripts/python.exe' } | Where-Object { Test-Path $_ } | Select-Object -First 1
if (-not $python) { throw "No idf5.5 Python environment under $env:IDF_TOOLS_PATH\python_env" }

& $python (Join-Path $env:IDF_PATH 'tools/idf_tools.py') export --format key-value | ForEach-Object {
    if ($_ -match '^([^=]+)=(.*)$') {
        [Environment]::SetEnvironmentVariable($Matches[1], $Matches[2].Replace('%PATH%', $env:PATH), 'Process')
    }
}
& $python (Join-Path $env:IDF_PATH 'tools/idf.py') -C $repoRoot -B (Join-Path $repoRoot 'build') @IdfArgs
exit $LASTEXITCODE
