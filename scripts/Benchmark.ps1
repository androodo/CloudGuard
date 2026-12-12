param([int]$Rounds=20)
. "$PSScriptRoot/Common.ps1"
go -C backend run ./cmd/bench -rounds $Rounds -ddb 18743 > work/reproduced.jsonl
Get-Content work/reproduced.jsonl -Tail 1
