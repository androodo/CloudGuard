. "$PSScriptRoot/Common.ps1"
foreach ($key in 'demo-reviewer','demo-west') {
    Invoke-RestMethod -Method Post -Uri 'http://127.0.0.1:8787/api/seed' -Headers @{Authorization="Bearer $key"}
}
