# Gateway (HTTP + WebSocket) test script
# Usage: .\test-gateway.ps1

$ErrorActionPreference = "Stop"

Write-Host "`n=== Gateway tests (HTTP + WebSocket) ===" -ForegroundColor Cyan
Write-Host "Gateway: http://localhost:8090" -ForegroundColor Gray
Write-Host "Keycloak: http://localhost:8080" -ForegroundColor Gray
Write-Host ""

# 1. Get token from Keycloak
Write-Host "1. Getting token from Keycloak..." -ForegroundColor Yellow
try {
    $tokenResponse = Invoke-RestMethod -Uri "http://localhost:8080/realms/lab-realm/protocol/openid-connect/token" `
        -Method POST `
        -Body @{
            grant_type = "password"
            client_id = "lab-api-client"
            username = "dev"
            password = "dev123"
        } `
        -ContentType "application/x-www-form-urlencoded"

    $TOKEN = $tokenResponse.access_token
    Write-Host "   Token obtained." -ForegroundColor Green
    Write-Host "   Token (first 50 chars): $($TOKEN.Substring(0, [Math]::Min(50, $TOKEN.Length)))..." -ForegroundColor Gray
} catch {
    Write-Host "   ERROR getting token: $_" -ForegroundColor Red
    Write-Host "   Ensure Keycloak is running and realm 'lab-realm' exists." -ForegroundColor Yellow
    exit 1
}

Write-Host ""

# 2. Valid token request
Write-Host "2. Request with valid token..." -ForegroundColor Yellow
try {
    $headers = @{ "Authorization" = "Bearer $TOKEN" }
    $response = Invoke-RestMethod -Uri "http://localhost:8090/" -Headers $headers -Method GET
    Write-Host "   Status: 200 OK" -ForegroundColor Green
    Write-Host "   Response: $($response | ConvertTo-Json -Compress)" -ForegroundColor Gray
} catch {
    $status = $_.Exception.Response.StatusCode.value__
    Write-Host "   Status: $status" -ForegroundColor $(if ($status -eq 401) { "Red" } else { "Yellow" })
    if ($_.Exception.Response) {
        $reader = New-Object System.IO.StreamReader($_.Exception.Response.GetResponseStream())
        $body = $reader.ReadToEnd()
        $reader.Close()
        Write-Host "   Body: $body" -ForegroundColor Gray
    }
}

Write-Host ""

# 3. Invalid token request
Write-Host "3. Request with invalid token (expected: 401)..." -ForegroundColor Yellow
try {
    $headers = @{ "Authorization" = "Bearer token-invalid-fake" }
    $response = Invoke-RestMethod -Uri "http://localhost:8090/" -Headers $headers -Method GET
    Write-Host "   FAIL: Expected 401, got 200." -ForegroundColor Red
    Write-Host "   Response: $($response | ConvertTo-Json -Compress)" -ForegroundColor Gray
} catch {
    $status = $_.Exception.Response.StatusCode.value__
    if ($status -eq 401) {
        Write-Host "   Status: $status Unauthorized (OK)" -ForegroundColor Green
        $reader = New-Object System.IO.StreamReader($_.Exception.Response.GetResponseStream())
        $body = $reader.ReadToEnd()
        $reader.Close()
        Write-Host "   Body: $body" -ForegroundColor Gray
    } else {
        Write-Host "   Status: $status (expected: 401)" -ForegroundColor Yellow
    }
}

Write-Host ""

# 4. Request without token
Write-Host "4. Request without token (expected: 401)..." -ForegroundColor Yellow
try {
    $response = Invoke-RestMethod -Uri "http://localhost:8090/" -Method GET
    Write-Host "   FAIL: Expected 401, got 200." -ForegroundColor Red
    Write-Host "   Response: $($response | ConvertTo-Json -Compress)" -ForegroundColor Gray
} catch {
    $status = $_.Exception.Response.StatusCode.value__
    if ($status -eq 401) {
        Write-Host "   Status: $status Unauthorized (OK)" -ForegroundColor Green
        $reader = New-Object System.IO.StreamReader($_.Exception.Response.GetResponseStream())
        $body = $reader.ReadToEnd()
        $reader.Close()
        Write-Host "   Body: $body" -ForegroundColor Gray
    } else {
        Write-Host "   Status: $status (expected: 401)" -ForegroundColor Yellow
    }
}

Write-Host ""

# 5. WebSocket with valid token (Go client in cmd/client)
Write-Host "5. WebSocket /ws with valid token..." -ForegroundColor Yellow
$clientDir = Join-Path $PSScriptRoot "cmd\client"
$clientExe = Join-Path $clientDir "client.exe"
if (Test-Path (Join-Path $clientDir "main.go")) {
    Push-Location $clientDir
    try {
        if (-not (Test-Path $clientExe)) {
            $env:GOOS = "windows"; $env:GOARCH = "amd64"; & go build -o client.exe . 2>&1 | Out-Null
        }
        if (Test-Path $clientExe) {
            $wsOut = & .\client.exe ws gateway "ws://localhost:8090/ws" 2>&1
            if ($LASTEXITCODE -eq 0) {
                Write-Host "   WebSocket: connected, echo OK" -ForegroundColor Green
                $wsOut | Where-Object { $_ -match "Resposta:|Response:" } | ForEach-Object { Write-Host "   $_" -ForegroundColor Gray }
            } else {
                Write-Host "   WebSocket: failed (exit $LASTEXITCODE)" -ForegroundColor Red
                $wsOut | Select-Object -First 8 | ForEach-Object { Write-Host "   $_" -ForegroundColor Gray }
            }
        } else {
            Write-Host "   (Client build failed; run manually: cd cmd/client && go run . ws gateway ws://localhost:8090/ws)" -ForegroundColor Gray
        }
    } finally {
        Pop-Location
    }
} else {
    Write-Host "   (Go client not found; test manually: ws://localhost:8090/ws with Authorization: Bearer <token>)" -ForegroundColor Gray
}

Write-Host ""

# 6. WebSocket /ws without token (expected: 401)
Write-Host "6. WebSocket /ws without token (expected: 401)..." -ForegroundColor Yellow
try {
    $null = Invoke-WebRequest -Uri "http://localhost:8090/ws" -Method GET -UseBasicParsing
    Write-Host "   FAIL: Expected 401." -ForegroundColor Red
} catch {
    $status = $_.Exception.Response.StatusCode.value__
    if ($status -eq 401) {
        Write-Host "   Status: $status Unauthorized (OK)" -ForegroundColor Green
    } else {
        Write-Host "   Status: $status (expected: 401)" -ForegroundColor Yellow
    }
}

Write-Host "`n=== Tests completed ===" -ForegroundColor Cyan
