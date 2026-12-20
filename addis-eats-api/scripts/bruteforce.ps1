param(
    [string]$BaseUrl = "http://localhost:8080",
    [int]$Attempts = 200
)

$served = 0
$limited = 0
$hasRetryAfter = $false
$body = '{"phone":"0911223344","password":"wrong-password"}'

for ($i = 1; $i -le $Attempts; $i++) {
    try {
        $resp = Invoke-WebRequest -Uri "$BaseUrl/v1/auth/login" -Method POST -ContentType "application/json" -Body $body -UseBasicParsing -ErrorAction Stop
        $served++
    } catch {
        $r = $_.Exception.Response
        if ($null -eq $r) {
            Write-Output "ERROR: connection failed on attempt $i"
            exit 1
        }
        $code = [int]$r.StatusCode
        if ($code -eq 429) {
            $limited++
            if ($r.Headers["Retry-After"]) {
                $hasRetryAfter = $true
            }
        } else {
            $served++
        }
    }
}

$status = if ($limited -gt 0 -and $served -le 10 -and $hasRetryAfter) { "PASS" } else { "FAIL" }
Write-Output ("Check 1 [Brute-force login ($Attempts attempts)]: served=$served, 429_limited=$limited, retry_after=$hasRetryAfter | PASS_IF: served<=10 and 429 with Retry-After => $status")
