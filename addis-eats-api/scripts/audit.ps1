param(
    [string]$BaseUrl = "http://localhost:8080"
)

function Invoke-Api {
    param([string]$Method, [string]$Path, [string]$Body = "", [hashtable]$Headers = @{})
    $params = @{
        Uri = "$BaseUrl$Path"
        Method = $Method
        UseBasicParsing = $true
        Headers = $Headers
    }
    if ($Body -ne "") {
        $params.ContentType = "application/json"
        $params.Body = $Body
    }
    try {
        $r = Invoke-WebRequest @params -ErrorAction Stop
        return @{ Code = [int]$r.StatusCode; Headers = $r.Headers; Body = $r.Content }
    } catch {
        $resp = $_.Exception.Response
        $content = ""
        if ($null -ne $resp) {
            $sr = New-Object System.IO.StreamReader($resp.GetResponseStream())
            $content = $sr.ReadToEnd()
            return @{ Code = [int]$resp.StatusCode; Headers = $resp.Headers; Body = $content }
        }
        return @{ Code = 0; Headers = @{}; Body = $_.Exception.Message }
    }
}

# Log in as Almaz and Kategna to run authenticated checks (tokens are never printed)
$almazResp = Invoke-Api -Method "POST" -Path "/v1/auth/login" -Body '{"phone":"0911223344","password":"almaz-password-1"}'
$almazTok = (($almazResp.Body | ConvertFrom-Json).data.access_token)
$kategnaResp = Invoke-Api -Method "POST" -Path "/v1/auth/login" -Body '{"phone":"0922334455","password":"kategna-password-1"}'
$kategnaTok = (($kategnaResp.Body | ConvertFrom-Json).data.access_token)

# Check 1: Brute-force login
& "$PSScriptRoot\bruteforce.ps1" -BaseUrl $BaseUrl -Attempts 200

# Check 2: Global rate limit burst (35 rapid requests)
$g429 = 0
$gRetry = $false
for ($i = 1; $i -le 35; $i++) {
    $r = Invoke-Api -Method "GET" -Path "/v1/dishes"
    if ($r.Code -eq 429) {
        $g429++
        if ($r.Headers["Retry-After"]) { $gRetry = $true }
    }
}
$c2 = if ($g429 -gt 0 -and $gRetry) { "PASS" } else { "FAIL" }
Write-Output ("Check 2 [Global rate limit (35 burst GET /v1/dishes)]: 429_count=$g429, retry_after=$gRetry | PASS_IF: 429_count>0 and Retry-After present => $c2")

# Wait briefly for global bucket refill if needed
Start-Sleep -Seconds 2

# Check 3: Mass assignment on PATCH /v1/orders/{id}
$orderCreate = Invoke-Api -Method "POST" -Path "/v1/orders" -Body '{"area":"Bole","dish_ids":["d1"]}' -Headers @{ Authorization = "Bearer $almazTok" }
$oid = (($orderCreate.Body | ConvertFrom-Json).data.id)
$origTotal = (($orderCreate.Body | ConvertFrom-Json).data.total_santim)
$massOrder = Invoke-Api -Method "PATCH" -Path "/v1/orders/$oid" -Body '{"status":"cancelled","total_santim":1}' -Headers @{ Authorization = "Bearer $almazTok" }
$orderAfter = Invoke-Api -Method "GET" -Path "/v1/orders/$oid" -Headers @{ Authorization = "Bearer $almazTok" }
$afterTotal = (($orderAfter.Body | ConvertFrom-Json).data.total_santim)
$c3 = if ($massOrder.Code -eq 400 -and $afterTotal -eq $origTotal) { "PASS" } else { "FAIL" }
Write-Output ("Check 3 [Mass assignment PATCH /v1/orders/{id} with total_santim]: status=$($massOrder.Code), total_unchanged=$($afterTotal -eq $origTotal) | PASS_IF: 400 and total unchanged => $c3")

# Check 4: Mass assignment on PATCH /v1/dishes/{id}
$massDish = Invoke-Api -Method "PATCH" -Path "/v1/dishes/d1" -Body '{"price_santim":12000,"restaurant_id":"u-attacker"}' -Headers @{ Authorization = "Bearer $kategnaTok" }
$c4 = if ($massDish.Code -eq 400) { "PASS" } else { "FAIL" }
Write-Output ("Check 4 [Mass assignment PATCH /v1/dishes/{id} with restaurant_id]: status=$($massDish.Code) | PASS_IF: 400 => $c4")

# Check 5: MaxBytesReader (>1 MB body)
$bigPad = "a" * 1100000
$bigBody = "{`"area`":`"Bole`",`"dish_ids`":[`"$bigPad`"]}"
$bigResp = Invoke-Api -Method "POST" -Path "/v1/orders" -Body $bigBody -Headers @{ Authorization = "Bearer $almazTok" }
$c5 = if ($bigResp.Code -eq 400) { "PASS" } else { "FAIL" }
Write-Output ("Check 5 [MaxBytesReader >1MB POST /v1/orders]: status=$($bigResp.Code) | PASS_IF: 400 => $c5")

# Check 6: Limit clamp on collections
$dishClamp = Invoke-Api -Method "GET" -Path "/v1/dishes?limit=9999"
$dishLimit = (($dishClamp.Body | ConvertFrom-Json).meta.limit)
$ordClamp = Invoke-Api -Method "GET" -Path "/v1/orders?limit=9999" -Headers @{ Authorization = "Bearer $almazTok" }
$ordLimit = (($ordClamp.Body | ConvertFrom-Json).meta.limit)
$c6 = if ($dishLimit -eq 100 -and $ordLimit -eq 100) { "PASS" } else { "FAIL" }
Write-Output ("Check 6 [Pagination limit clamp ?limit=9999]: dishes_limit=$dishLimit, orders_limit=$ordLimit | PASS_IF: both 100 => $c6")

# Check 7: CORS exact-match
$corsBad = Invoke-Api -Method "GET" -Path "/v1/dishes" -Headers @{ Origin = "http://localhost:3000.evil.com" }
$allowOrig = $corsBad.Headers["Access-Control-Allow-Origin"]
$c7 = if ([string]::IsNullOrEmpty($allowOrig)) { "PASS" } else { "FAIL" }
Write-Output ("Check 7 [CORS exact-match unlisted origin]: allow_origin='$allowOrig' | PASS_IF: empty => $c7")

# Check 8: Security headers
$sec = Invoke-Api -Method "GET" -Path "/v1/dishes"
$nosniff = $sec.Headers["X-Content-Type-Options"]
$frame = $sec.Headers["X-Frame-Options"]
$refpol = $sec.Headers["Referrer-Policy"]
$c8 = if ($nosniff -eq "nosniff" -and $frame -eq "DENY" -and $refpol -eq "no-referrer") { "PASS" } else { "FAIL" }
Write-Output ("Check 8 [Security headers]: nosniff=$nosniff, frame=$frame, referrer=$refpol | PASS_IF: all present => $c8")

# Check 9: No stack traces or internal details in error responses
$badJson = Invoke-Api -Method "POST" -Path "/v1/orders" -Body "{bad" -Headers @{ Authorization = "Bearer $almazTok" }
$hasTrace = ($badJson.Body -match "goroutine|\.go:")
$c9 = if ($badJson.Code -eq 400 -and -not $hasTrace) { "PASS" } else { "FAIL" }
Write-Output ("Check 9 [No stack traces in error body]: status=$($badJson.Code), has_trace=$hasTrace | PASS_IF: 400 and no trace => $c9")
