. "$PSScriptRoot/Common.ps1"
go -C backend mod download
npm ci --no-fund --no-audit
npm run build
Build-CloudGuardLocal
Write-Host 'Run ./scripts/Start.ps1 or ./scripts/Start.ps1 -Memory'
