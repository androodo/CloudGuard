param([switch]$ExistingDatabase)
. "$PSScriptRoot/Common.ps1"
if (!$ExistingDatabase) {Start-CloudGuardDatabase}
$env:CG_DDB_PORT='18743'
go -C backend vet ./...
go -C backend test -count=1 -v ./...
$cc=Get-Command gcc -ErrorAction SilentlyContinue
if ($cc -and (gcc -dumpmachine) -match 'x86_64') {
    $env:CGO_ENABLED='1'
    go -C backend test -count=1 -race ./...
} else {
    Write-Warning 'Race test skipped. Supply x86_64 MinGW-w64 GCC on PATH. CI also runs the race detector.'
}
Build-CloudGuardLocal
npm run build
& "$PSScriptRoot/Package.ps1"
npm run e2e
npm audit --audit-level=high
go -C backend run ./cmd/bench -rounds 20 -ddb 18743 > work/reproduced.jsonl
Get-Content work/reproduced.jsonl -Tail 1
