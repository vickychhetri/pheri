param(
    [string]$Title = "feat(connection): configure connection pool sizing and lifecycle limits (PHERI-06)",
    [string]$Head = "21-pheri-06-connection-pool-sizing-lifecycle",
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
Closes #21

## Summary of Changes

This Pull Request implements **[PHERI-06] Connection Pool Sizing & Lifecycle**.

By default, Go's `database/sql` driver leaves connection pool limits unbounded (`MaxOpenConns = 0`) and never closes connections due to age (`ConnMaxLifetime = 0`). In real-world environments, this creates two major failure modes:
1. **Server Exhaustion (`Error 1040: Too many connections`)**: Heavy or parallel operations (e.g., parallel multi-table schema inspection, background query executions, live processlist polling, and parallel exports) can spawn tens or hundreds of simultaneous connections, overwhelming databases running with modest `max_connections` limits.
2. **Dead Connection Drops on Cloud / Stateful NAT Firewalls**: Cloud database instances (AWS Aurora/RDS, Azure MySQL, DigitalOcean) and network infrastructure (NAT gateways, Docker bridges) terminate idle TCP sessions after 300 to 350 seconds (approx 5 minutes). Without client-side rotation, subsequent queries fail with `driver: bad connection` or hang.

---

## Key Improvements

### 1. Connection Pool Sizing & Lifecycle Limits (`dbs/mysql.go`)
- **`DefaultMaxOpenConns = 25`**: Enforces an explicit ceiling of 25 simultaneous database connections across the client, preventing connection exhaustion on shared or small-tier instances.
- **`DefaultMaxIdleConns = 5`**: Retains up to 5 warm, authenticated connections in the pool, avoiding repeated TCP and TLS handshakes.
- **`DefaultConnMaxLifetime = 5 * time.Minute`**: Recycles connections older than 5 minutes to prevent `driver: bad connection` and hanging sockets caused by cloud managed databases or firewalls dropping idle TCP sockets after 300 seconds.
- **`DefaultConnMaxIdleTime = 3 * time.Minute`**: Recycles idle connections that remain unused for 3 minutes.

### 2. Centralized Pool Management & Telemetry API (`dbs/mysql.go`)
- **`ConfigurePoolLimits(db *sql.DB, maxOpen, maxIdle int, maxLifetime, maxIdleTime time.Duration)`**: Centralized helper for applying pool parameters to any `*sql.DB` instance across the codebase.
- **`PoolStatsSummary` Struct & `GetPoolStats(db *sql.DB) PoolStatsSummary`**: Extracts structured driver connection pool statistics (`MaxOpenConnections`, `OpenConnections`, `InUse`, `Idle`, `WaitCount`, `WaitDuration`, `MaxLifetimeClosed`, `MaxIdleTimeClosed`).

### 3. Real-Time Telemetry in Health Dashboard (`ui/tools.go`)
- Integrated client connection pool metrics into the **Real-Time Health & Performance Dashboard** (`F6` / `:health`):
  - Displays Max Open Limit (`25 connections`).
  - Displays Open / In-Use counters (`x open (y in-use, z idle)`).
  - Displays Auto-Recycle (`5m (300s)`) and Idle Eviction (`3m (180s)`) policies.
  - Included pool statistics in the clipboard summary (`c` key).

### 4. Codebase Standardization & Legacy Cleanup (`ui/browser.go`, `ui/import.go`)
- Replaced raw, hardcoded `db.SetMaxOpenConns(...)` calls in `exportAllObjects` and `importAllObjects` with `dbs.ConfigurePoolLimits(...)`.
- Removed dead legacy `createDbPool` code from `ui/browser.go`.

---

## Verification & Test Results

- `dbs/mysql_test.go`:
  - `TestDefaultConnectConfig`: Verified `ConnMaxLifetime == 5*time.Minute`, `ConnMaxIdleTime == 3*time.Minute`, `MaxOpenConns == 25`, `MaxIdleConns == 5`.
  - `TestConfigurePoolLimits`: Verified applying custom pool limits, fallback to defaults on non-positive values, and safe handling of nil `*sql.DB`.
  - `TestGetPoolStats`: Verified capturing driver stats and safe handling of nil `*sql.DB`.
- `ui/tools_test.go`:
  - `TestShowHealthDashboardModal_NilDB`: Verified health modal handles nil db safely without panic.
  - `TestShowHealthDashboardModal_ConfiguredDB`: Verified health modal initializes and populates client connection pool metrics.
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
