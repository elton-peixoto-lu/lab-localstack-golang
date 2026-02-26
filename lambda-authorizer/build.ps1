# Build da Lambda Authorizer (Go) no Windows - gera dist/function.zip
# Requer: Go instalado, e zip (ou Compress-Archive para o zip)

$ErrorActionPreference = "Stop"
$env:GOOS = "linux"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"

if (-not (Test-Path "dist")) { New-Item -ItemType Directory -Path "dist" | Out-Null }

Write-Host "Building bootstrap for Linux/amd64..."
go build -o dist/bootstrap main.go
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Write-Host "Creating function.zip..."
Push-Location dist
if (Get-Command zip -ErrorAction SilentlyContinue) {
    zip -q function.zip bootstrap
} else {
    Compress-Archive -Path bootstrap -DestinationPath function.zip -Force
}
Pop-Location
Write-Host "Done: dist/function.zip"
