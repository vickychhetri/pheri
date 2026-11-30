param(
    [string]$Title = "feat(security): encrypt connection profile passwords using AES-256-GCM (PHERI-07)",
    [string]$Head = "22-pheri-07-encrypted-connection-profile-passwords",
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
Closes #22

## Summary of Changes

This Pull Request implements **[PHERI-07] Encrypted Connection Profile Passwords**.

Previously, saved connection profiles in `~/.pheri_connections.json` stored database passwords in clear, unencrypted plaintext. This posed critical security risks:
1. **Plaintext Credential Exposure**: Any user or process with read access to the local home directory could extract production or staging passwords in clear text.
2. **Snapshot & Backup Exfiltration**: Backups or filesystem snapshots could expose database credentials without cryptographic defense.
3. **Compliance Violations**: Storing plaintext credentials breaches security standards (SOC 2, ISO 27001, PCI-DSS).

---

## Key Improvements

### 1. Authenticated Encryption via AES-256-GCM (`phhistory/connections.go`)
- Stored password fields in `~/.pheri_connections.json` are encrypted using AES-256-GCM with 96-bit (12-byte) random nonces and authenticated associated data (`"pheri-connection-profile-v1"`).
- Ciphertext serialization format: `enc:v1:aes-gcm:<base64-payload>`, preventing cross-context ciphertext reuse and enabling future cipher agility.
- Blank passwords remain blank without unnecessary encryption overhead.

### 2. Machine-Bound Key Derivation
- Automatically derives a 32-byte AES key by combining:
  - Machine identity factors (hostname, user home directory).
  - A 32-byte high-entropy CSPRNG random seed stored in `~/.pheri_key` with restrictive permissions (`0600`).
- If a saved `~/.pheri_connections.json` file is transferred to another machine, decryption fails due to the missing seed and machine identity mismatch.
- Supports explicit override via `PHERI_MASTER_KEY` environment variable for enterprise, headless, or cross-machine profile synchronization.

### 3. Transparent Backward Compatibility & Automatic Migration
- **Decryption Compatibility**: Any profile passwords lacking the `enc:v1:aes-gcm:` prefix are treated as legacy plaintext and returned without error.
- **Zero-Downtime Auto-Migration**: Upon the first call to `LoadSavedConnections()`, any plaintext passwords found on disk are automatically decrypted, upgraded to `enc:v1:aes-gcm:...`, and re-saved to disk.

---

## Verification & Test Results

- `phhistory/connections_test.go`:
  - `TestEncryptDecryptPassword_Roundtrip`: Validates roundtrip for standard, complex, whitespace, unicode (`密码_🔐`), and long strings.
  - `TestBlankPasswordHandling`: Validates that empty strings remain empty and unencrypted.
  - `TestLegacyPlaintextCompatibility`: Validates that legacy unencrypted passwords without prefixes are read seamlessly.
  - `TestEncryptPassword_Idempotent`: Validates that calling `EncryptPassword` on an already-encrypted string does not double-encrypt.
  - `TestDecryptPassword_TamperedCiphertext`: Validates that corrupt base64, truncated payloads, or modified authentication tags fail with clean errors.
  - `TestMasterKey_EnvOverride`: Validates explicit `PHERI_MASTER_KEY` override and verifies decryption failure when a mismatched key is supplied.
  - `TestFilePersistenceAndAutoMigration`: Validates full lifecycle: writing legacy plaintext profiles to disk, verifying automatic migration to encrypted format on load, and testing subsequent `SaveConnectionProfile` and `DeleteConnectionProfile` operations.
- Full test suite passing across all packages (`go test -v ./...`).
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
