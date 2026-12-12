. "$PSScriptRoot/Common.ps1"
# Match the exact executable built by this checkout. Leave other Go and Java processes alone.
Get-Process -Name cloudguard -ErrorAction SilentlyContinue |
    Where-Object { $_.Path -eq "$Root\work\cloudguard.exe" } | Stop-Process
if (Test-Path -LiteralPath "$Root/work/compose.started") {
    docker compose -p cloudguard-local -f "$Root/compose.yaml" stop dynamodb
    Remove-Item -LiteralPath "$Root/work/compose.started"
}
