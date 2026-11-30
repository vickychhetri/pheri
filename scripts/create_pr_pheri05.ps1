param(
    [string]$Title = "feat(connection): add connection timeouts, pool limits, and network safeguards (PHERI-05)",
    [string]$Head = "20-pheri-05-connection-timeouts-network-safeguards",
    [string]$Base = "main",
    [string]$Repo = "vickychhetri/pheri"
)

# 1. Obtain GitHub token from Git Credential Manager
$cred = "protocol=https`nhost=github.com" | git credential fill
$token = ($cred | Where-Object { $_ -match '^password=(.+)$' } | ForEach-Object { $Matches[1] })

if (-not $token) {
    Write-Error "Failed to retrieve GitHub authentication token from Git Credential Manager."
    exit 1
}

$headers = @{
    "Authorization" = "Bearer $token"
    "Accept"        = "application/vnd.github+json"
    "User-Agent"    = "PowerShell-Pheri-PR-Creator"
}

# 2. Prepare Detailed Pull Request Body
$prBody = @'
Closes #20

## Summary of Changes

This Pull Request implements **[PHERI-05] Connection Timeouts & Network Safeguards**.

Previously, the MySQL connection string was built via simple string interpolation (`fmt.Sprintf("%s:%s@tcp(%s:%s)/", ...)`). This omitted dial timeouts, read/write timeouts, collation parameters, and connection pool bounds, causing:
1. **Indefinite Hangs on Offline / Firewalled Servers**: Without `timeout=...`, Go's TCP dialer blocked for 20 to 120 seconds during OS SYN retransmissions, freezing the TUI application without feedback.
2. **Silent Packet Drops & Mid-Stream Freezes**: Missing `readTimeout` and `writeTimeout` caused queries to freeze indefinitely on network stalls or stateful firewall drops.
3. **Unbounded Connection Creation**: Unbounded connection pooling on `*sql.DB` risked exhausting MySQL server `max_connections` or keeping dead connections open past NAT idle timeouts.
4. **Encoding & Temporal Scan Issues**: Missing `collation=utf8mb4_general_ci`, `parseTime=true`, and `loc=Local` prevented full UTF-8 support and temporal scanning into Go `time.Time`.
5. **Cryptic Error Messages**: Raw OS driver messages (such as `connectex: A connection attempt failed...`) provided no actionable diagnostic advice.

---

## Key Improvements

### 1. Structured Connection Configuration (`dbs/mysql.go`)
- **`ConnectConfig` Struct**: Encapsulates credentials, endpoints, and timeouts (`DialTimeout: 5s`, `ReadTimeout: 60s`, `WriteTimeout: 60s`, `MaxOpenConns: 25`, `MaxIdleConns: 5`, `ConnMaxLifetime: 10m`, `ConnMaxIdleTime: 3m`, `Collation: utf8mb4_general_ci`).
- **`BuildDSN`**: Formats URL-safe DSN strings using `github.com/go-sql-driver/mysql` `mysql.Config`, ensuring proper encoding and multi-statement support.
- **`OpenWithConfig` & `ConnectWithConfig`**: Configures connection pool limits on `*sql.DB` and verifies live connectivity with `db.Ping()`.
- **`Connect`**: Facade ensuring 100% backward compatibility for all existing callers.

### 2. Error Categorization & Friendly Diagnostics (`dbs/mysql.go`)
- **`CategorizeConnectionError`**: Inspects typed errors (`*mysql.MySQLError`, `*net.DNSError`, `net.Error`) and error strings into actionable diagnostic buckets:
  - `TIMEOUT`: Unreachable host, packet loss, or firewall block. Provides suggestions to check host and network firewall.
  - `REFUSED`: MySQL server is not running or listening on that port.
  - `AUTH`: Access denied (MySQL errors 1045, 1044). Prompts user to check credentials and host grants.
  - `DNS`: Hostname resolution failure.
  - `DATABASE`: Specified database does not exist (MySQL error 1049).
  - `NETWORK` / `UNKNOWN`: Fallback diagnostics with raw error detail.

### 3. UI Presentations & Screen Restoration Fix (`ui/connect.go`)
- Formatted diagnostic modal with problem title, plain English explanation, troubleshooting suggestion, and muted technical details.
- Fixed layout restoration: when the user chooses "Try Again", the full root `flex` container (ASCII logo banner, connection form, and status footer) is restored rather than replacing the root with only the inner `form`.

---

## Verification & Test Results

- `dbs/mysql_test.go`:
  - `TestDefaultConnectConfig`: Default values verified.
  - `TestBuildDSN_Defaults`: Standard DSN parameters verified.
  - `TestBuildDSN_CustomAndEscaping`: Password special characters and custom timeouts verified.
  - `TestBuildDSN_EmptyHostPortFallback`: Fallback to `127.0.0.1:3306` verified.
  - `TestOpenWithConfig_PoolSettings`: Connection pooling properties on `*sql.DB` verified.
  - `TestConnectionTimeoutEnforcement`: Timeout safeguard on non-routable host `192.0.2.1:3306` completes in under 2.5s.
  - `TestCategorizeConnectionError`: 14 distinct error scenarios verified.
- `ui/connect_test.go`:
  - `TestShowConnectionForm_Render`: Form initializes cleanly.
  - `TestConnectionErrorPresentationFormatting`: Error diagnostic formatting verified.
- Full test suite passing (`go test -v ./...`).
- Cross-platform binaries compiled successfully via `.\build.ps1`.
'@

$bodyObj = @{
    title = $Title
    head  = $Head
    base  = $Base
    body  = $prBody
}
$jsonPayload = $bodyObj | ConvertTo-Json -Depth 5

# 3. Submit Pull Request
$uri = "https://api.github.com/repos/$Repo/pulls"

try {
    $response = Invoke-RestMethod -Uri $uri -Method Post -Headers $headers -Body $jsonPayload
    Write-Host "Successfully created Pull Request!" -ForegroundColor Green
    Write-Host "PR Number: $($response.number)" -ForegroundColor Cyan
    Write-Host "PR URL: $($response.html_url)" -ForegroundColor Yellow
} catch {
    $errStream = $_.Exception.Response.GetResponseStream()
    if ($errStream) {
        $reader = New-Object System.IO.StreamReader($errStream)
        $errBody = $reader.ReadToEnd()
        Write-Error "GitHub API Error: $errBody"
    } else {
        Write-Error "Error: $_"
    }
    exit 1
}
