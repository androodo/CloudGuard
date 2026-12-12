#requires -Version 7.3
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$Root = Split-Path -Parent $PSScriptRoot
Set-Location -LiteralPath $Root
New-Item -ItemType Directory -Path work -Force | Out-Null
function Start-CloudGuardDatabase {
    docker compose -p cloudguard-local -f "$Root/compose.yaml" up -d dynamodb
    Set-Content -LiteralPath "$Root/work/compose.started" -Value cloudguard-local
    for ($i=0; $i -lt 40; $i++) {
        try {
            $client = [Net.Sockets.TcpClient]::new('127.0.0.1',18743)
            $client.Dispose()
            Start-Sleep -Seconds 2
            return
        } catch { Start-Sleep -Milliseconds 750 }
    }
    throw 'CloudGuard database did not start'
}
function Build-CloudGuardLocal {
    go -C backend build -trimpath -o ../work/cloudguard.exe ./cmd/local
}
