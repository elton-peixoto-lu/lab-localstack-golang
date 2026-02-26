# Invalid request test (without Go client)
# Usage: .\test-invalid.ps1 [API_ID]
#        .\test-invalid.ps1 [API_ID] -NoHeader   (omit Authorization)

param(
    [string]$ApiId = "7tybcww4q8",
    [switch]$NoHeader
)

$base = "http://localhost:4566/_aws/execute-api/$ApiId/dev/"
$headers = @{}
if (-not $NoHeader) {
    $headers["Authorization"] = "Bearer token-invalid-fake"
}

Write-Host "=== Invalid request (GET /) ===" -ForegroundColor Cyan
if ($NoHeader) { Write-Host "No Authorization header" } else { Write-Host "With Authorization: Bearer token-invalid-fake" }

try {
    $response = Invoke-WebRequest -Uri $base -Method GET -Headers $headers -UseBasicParsing
    Write-Host "Status: $($response.StatusCode) (expected: 403)"
    Write-Host "Body: $($response.Content)"
} catch {
    $status = $_.Exception.Response.StatusCode.value__
    $reader = New-Object System.IO.StreamReader($_.Exception.Response.GetResponseStream())
    $body = $reader.ReadToEnd()
    $reader.Close()
    Write-Host "Status: $status (expected: 403)"
    Write-Host "Body: $body"
}
