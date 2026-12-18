param()

$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Net.Http

$baseUrl = $env:OC_BASE_URL
if ([string]::IsNullOrWhiteSpace($baseUrl)) {
    $baseUrl = 'http://localhost:19200'
}

$target = [Uri]$baseUrl
if ($target.Host -notin @('localhost', '127.0.0.1', '::1') -or $target.Port -ne 19200) {
    throw 'Refusing to upload: OC_BASE_URL must target the isolated stack at localhost:19200'
}

$user = $env:OC_USER
if ([string]::IsNullOrWhiteSpace($user)) {
    $user = 'admin'
}

$password = $env:OC_PASSWORD
if ([string]::IsNullOrWhiteSpace($password)) {
    $password = $env:FAULT_TEST_ADMIN_PASSWORD
}
if ([string]::IsNullOrWhiteSpace($password)) {
    $password = 'admin'
}

$uploadSizeBytes = 4MB
if ($env:FAULT_TEST_UPLOAD_SIZE_BYTES) {
    $parsedSize = 0
    if (-not [int]::TryParse($env:FAULT_TEST_UPLOAD_SIZE_BYTES, [ref]$parsedSize) -or $parsedSize -le 0) {
        throw 'FAULT_TEST_UPLOAD_SIZE_BYTES must be a positive integer'
    }
    $uploadSizeBytes = $parsedSize
}

$maxUploads = 128
if ($env:FAULT_TEST_MAX_UPLOADS) {
    $parsedMax = 0
    if (-not [int]::TryParse($env:FAULT_TEST_MAX_UPLOADS, [ref]$parsedMax) -or $parsedMax -le 0) {
        throw 'FAULT_TEST_MAX_UPLOADS must be a positive integer'
    }
    $maxUploads = $parsedMax
}

$runId = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds().ToString('x')
$payloadPath = Join-Path $env:TEMP "fault-fill-$runId.bin"
$random = [System.Security.Cryptography.RandomNumberGenerator]::Create()
$payload = New-Object byte[] $uploadSizeBytes
$random.GetBytes($payload)
[System.IO.File]::WriteAllBytes($payloadPath, $payload)
$random.Dispose()
$sha256 = [System.Security.Cryptography.SHA256]::Create()
$payloadHash = [Convert]::ToBase64String($sha256.ComputeHash($payload))

$handler = [System.Net.Http.HttpClientHandler]::new()
$client = [System.Net.Http.HttpClient]::new($handler)
$client.Timeout = [TimeSpan]::FromSeconds(60)
$credentialBytes = [System.Text.Encoding]::UTF8.GetBytes("${user}:$password")
$credential = [Convert]::ToBase64String($credentialBytes)
$client.DefaultRequestHeaders.Authorization =
    [System.Net.Http.Headers.AuthenticationHeaderValue]::new('Basic', $credential)

try {
    $root = [Uri]::new("$($baseUrl.TrimEnd('/'))/")
    $uploaded = 0

    for ($index = 1; $index -le $maxUploads; $index++) {
        $name = "e2e-$runId-fault-fill-{0:D3}.bin" -f $index
        $escapedUser = [Uri]::EscapeDataString($user)
        $escapedName = [Uri]::EscapeDataString($name)
        $url = [Uri]::new($root, "remote.php/dav/files/$escapedUser/$escapedName")

        $stream = [System.IO.File]::OpenRead($payloadPath)
        $content = [System.Net.Http.StreamContent]::new($stream)
        $content.Headers.ContentType =
            [System.Net.Http.Headers.MediaTypeHeaderValue]::new('application/octet-stream')

        try {
            $response = $client.PutAsync($url, $content).GetAwaiter().GetResult()
            $status = [int]$response.StatusCode

            if ($status -in @(200, 201, 204)) {
                $response.Dispose()
                $verification = $client.GetAsync($url).GetAwaiter().GetResult()
                try {
                    $verificationStatus = [int]$verification.StatusCode
                    if ($verificationStatus -ne 200) {
                        throw "PUT $name returned HTTP $status, but read-back returned HTTP $verificationStatus; stopping because the upload was not persisted."
                    }

                    $storedPayload = $verification.Content.ReadAsByteArrayAsync().GetAwaiter().GetResult()
                    $storedHash = [Convert]::ToBase64String($sha256.ComputeHash($storedPayload))
                    if ($storedPayload.Length -ne $uploadSizeBytes -or $storedHash -ne $payloadHash) {
                        throw "PUT $name returned HTTP $status, but read-back content did not match the uploaded file."
                    }
                }
                finally {
                    $verification.Dispose()
                }

                $uploaded++
                Write-Output ('Uploaded {0}/{1}: {2} ({3} bytes)' -f $uploaded, $maxUploads, $name, $uploadSizeBytes)
                continue
            }

            $responseBody = $response.Content.ReadAsStringAsync().GetAwaiter().GetResult()
            $response.Dispose()

            if ($status -eq 507) {
                Write-Output "Storage returned HTTP 507 after $uploaded successful uploads."
                return
            }

            throw "PUT $name returned HTTP ${status}: $responseBody"
        }
        finally {
            $content.Dispose()
        }
    }

    throw "Reached FAULT_TEST_MAX_UPLOADS=$maxUploads without receiving HTTP 507."
}
finally {
    $client.Dispose()
    $sha256.Dispose()
    Remove-Item -LiteralPath $payloadPath -Force
}
