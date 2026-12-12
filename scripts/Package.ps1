. "$PSScriptRoot/Common.ps1"
$previous = @($env:GOOS,$env:GOARCH,$env:CGO_ENABLED)
try {
    $env:GOOS='linux'
    $env:GOARCH='arm64'
    $env:CGO_ENABLED='0'
    go -C backend build -trimpath '-ldflags=-s -w' -o ../work/lambda/bootstrap ./cmd/lambda
} finally {
    $env:GOOS,$env:GOARCH,$env:CGO_ENABLED=$previous
}
go -C backend run ./cmd/pack
npm run synth
npm run infra
