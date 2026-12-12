param([switch]$Memory,[switch]$ExistingDatabase,[switch]$Empty,[switch]$Fresh)
. "$PSScriptRoot/Common.ps1"
if ($ExistingDatabase -and $Memory) {throw 'Choose only one storage mode'}
if (!(Test-Path web/dist/index.html) -or !(Test-Path work/cloudguard.exe)) { & "$PSScriptRoot/Setup.ps1" }
$serverArgs = @()
if ($Memory) {$serverArgs += '-memory'}
elseif (!$ExistingDatabase) {Start-CloudGuardDatabase}
if (!$Empty) {$serverArgs += '-seed'}
if ($Fresh) {$serverArgs += @('-prefix',('CloudGuardDemo'+[DateTime]::UtcNow.Ticks))}
try {
    & "$Root/work/cloudguard.exe" @serverArgs
} catch [System.Management.Automation.NativeCommandExitException] {
    if ($LASTEXITCODE -ne -1) {throw}
    Write-Host 'CloudGuard stopped.'
}
