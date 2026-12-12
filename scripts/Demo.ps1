. "$PSScriptRoot/Common.ps1"
$base='http://127.0.0.1:8787/api'
$headers=@{Authorization='Bearer demo-reviewer'}
function Get-CloudGuardDemoFinding {
    (Invoke-RestMethod "$base/findings?resource=stream-archive" -Headers $headers).items | Select-Object -First 1
}
& "$PSScriptRoot/Seed.ps1" | Out-Null
for ($i=0; $i -lt 40; $i++) {
    $m = Invoke-RestMethod "$base/metrics" -Headers $headers
    if ($m.queue.DeadLetters -ge 1 -and $m.queue.Duplicates -ge 1 -and $m.queue.Retries -ge 2) {break}
    Start-Sleep -Milliseconds 250
}
if ($i -eq 40) {throw 'Queue did not drain'}
$m | ConvertTo-Json -Depth 4
$f=Get-CloudGuardDemoFinding
if ($f.Status -ne 'OPEN') {throw 'Use a fresh demo session with Start.ps1 -Fresh -Empty'}
$path="$base/findings/$($f.ID)"
$review=Invoke-RestMethod "$path/review" -Headers $headers -Method Post
$body=@{digest=$review.Plan.Digest} | ConvertTo-Json
$denied=Invoke-WebRequest "$path/approve" -Method Post -Headers @{Authorization='Bearer demo-viewer'} -Body $body -ContentType application/json -SkipHttpErrorCheck
if ($denied.StatusCode -ne 403) {throw 'Expected viewer denial'}
Write-Host 'Viewer denied (403). Approving synthetic demo plan as reviewer.'
Invoke-RestMethod "$path/approve" -Method Post -Headers $headers -Body $body -ContentType application/json | Out-Null
for ($i=0;$i -lt 40;$i++) {
    $f=Get-CloudGuardDemoFinding
    if ($f.Status -eq 'RESOLVED') {break}
    Start-Sleep -Milliseconds 250
}
$history=Invoke-RestMethod "$path/history" -Headers $headers
$resource=Invoke-RestMethod "$base/resources?arn=$([uri]::EscapeDataString($f.Resource))" -Headers $headers
if ($f.Status -ne 'RESOLVED' -or $resource.checks.'S3-01' -ne 'pass' -or $resource.version -ne 2 -or $history.Count -ne 6) {throw 'Verification failed'}
$history | Select-Object Revision,To,Actor,Message | Format-Table -AutoSize
Write-Host 'Verified one synthetic resource change. Open http://127.0.0.1:8787 to inspect the history.'
