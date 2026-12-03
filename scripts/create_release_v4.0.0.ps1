param(
    [string]$TagName = "v4.0.0",
    [string]$ReleaseName = "Pheri v4.0.0 - SSH Tunneling, SSL/TLS Encryption, Full Grid CRUD & Multi-Statement Scripts",
    [string]$Repo = "vickychhetri/pheri"
)

$ErrorActionPreference = "Stop"

# 0. Safety checks: only publish from an up-to-date, clean main that has not been tagged yet
git fetch origin --tags --quiet
$branch = (git rev-parse --abbrev-ref HEAD).Trim()
if ($branch -ne "main") { Write-Error "Run this from the main branch (currently on '$branch')."; exit 1 }
if ((git rev-parse HEAD).Trim() -ne (git rev-parse origin/main).Trim()) { Write-Error "Local main differs from origin/main. Run 'git pull' first."; exit 1 }
if (git status --porcelain --untracked-files=no) { Write-Error "Working tree has uncommitted changes to tracked files."; exit 1 }
if (git tag --list $TagName) { Write-Error "Tag $TagName already exists."; exit 1 }

# 1. Obtain GitHub token from Git Credential Manager
# Windows PowerShell mangles stdin piped to git, so let Git for Windows' sh do the piping.
$gitSh = Join-Path (Split-Path (Split-Path (Get-Command git).Source)) "bin\sh.exe"
$cred = & $gitSh -c "printf 'protocol=https\nhost=github.com\n\n' | git credential fill"
$token = ($cred | Where-Object { $_ -match '^password=(.+)$' } | ForEach-Object { $Matches[1].Trim() })

if (-not $token) {
    Write-Error "Failed to retrieve GitHub authentication token from Git Credential Manager."
    exit 1
}

$headers = @{
    "Authorization" = "Bearer $token"
    "Accept"        = "application/vnd.github+json"
    "User-Agent"    = "PowerShell-Pheri-Release-Publisher"
}

# 2. Release Notes Body
$releaseBody = @'
# Pheri v4.0.0

Pheri v4.0.0 is the biggest release yet. Reach databases behind a bastion with built-in SSH tunneling, encrypt every connection with SSL/TLS, insert, delete, sort, follow foreign keys and copy rows straight from the data grid, and run whole SQL scripts with a tabbed result per statement. It also adds a Windows installer and a safety barrier that stops uncommitted transactions from being silently dropped.

Existing saved profiles and command-line flags keep working unchanged.

---

## Highlights

### Built-In SSH Bastion Tunneling (PHERI-20)
- Tick **Use SSH Tunnel (Bastion)** on the connection form to reach databases in private networks (AWS RDS in a VPC, company networks). No separate `ssh -L` command needed.
- Log in to the gateway with a password, a private key file (including passphrase-protected keys), or both.
- The gateway's identity is checked against `~/.ssh/known_hosts`: trusted on first connect, and the connection is refused with a clear warning if it ever changes.
- SSH passwords and key passphrases are stored encrypted (AES-256-GCM) like database passwords. Export and import travel through the same tunnel.
- Pure Go, with nothing extra to install on Windows, Linux or macOS.

### SSL / TLS Encrypted Connections (PHERI-21)
- New **SSL / TLS Mode** on the connection form:
  - `Disable`: the default, same behaviour as before
  - `Require`: encrypted, server certificate not checked
  - `Verify-CA`: certificate must be signed by your CA file
  - `Verify-Full`: certificate must also match the host name (recommended)
- Optional **CA File** (for example the AWS RDS `global-bundle.pem`; blank uses your system's trusted CAs) and **Client Cert / Client Key** for mutual TLS.
- Works together with SSH tunneling, and covers Test Ping, Connect, export and import.
- Plain-English errors for untrusted, expired or hostname-mismatched certificates, for servers that require TLS, and for servers without TLS.
- Step-by-step guide in the F1 help (section 1c) and in `docs/02_INSTALLATION_AND_CONFIG.md` §4c.

---

## Data Grid

- **Column sorting (PHERI-11)**: press `s` on any cell, `Enter` on a header, or click a header to cycle Unsorted → ASC ▲ → DESC ▼. Sorting re-runs the query on the server; `SHOW` / `DESCRIBE` / `EXPLAIN` output is sorted in place.
- **Foreign key navigation (PHERI-12)**: foreign key cells are marked `↗`. Press `f` / `Ctrl+J` to jump to the referenced row, and `Backspace` to step back, with the page, sort and cursor restored.
- **Insert rows (PHERI-13)**: press `+` or `a` on a table for a form built from the table's columns, showing types, `[PK]` / `[FK]` markers and required fields, with explicit `NULL` / empty-string controls. Uses parameterized SQL.
- **Delete rows (PHERI-14)**: press `d` or `Delete` for a confirmation dialog that shows the exact `DELETE … LIMIT 1` statement. Cancel is the default button, and it is blocked in Read-Only mode.
- **Copy row (PHERI-15)**: `Ctrl+Shift+C` (or `c` / `y`) copies the highlighted row as JSON, a TSV row, TSV with headers, or an `INSERT` statement, with a live preview.
- Insert and delete take part in manual transactions (`F2`) like any other change.

## SQL Editor

- **Run whole scripts (PHERI-19)**: multi-statement scripts are split safely, respecting quotes, backticks, comments and `DELIMITER` blocks. Every statement is checked against Read-Only mode before anything runs, and execution stops at the first error. Each `SELECT` gets its own result tab (`[` / `]` or `Alt+←` / `Alt+→`), plus a **Summary** tab. `Alt+Enter` runs only the statement under the cursor; a selection runs just the selected text.
- **Line numbers (PHERI-17)**: a line-number gutter that scrolls with the editor and highlights the current line, plus live `Ln / Col` and line and character counts. Line numbers match the ones MySQL reports in errors.

## Transactions & Safety

- **Uncommitted transaction exit barrier (PHERI-10)**: with Auto-Commit off, going Back to Login, pressing `Esc` in the sidebar, switching database with `:use <db>`, or quitting now asks you to **Commit & Exit**, **Rollback & Exit** or **Cancel**, instead of silently dropping open transactions and their locks.

## Windows

- **New installer**: `pheri-setup-windows-amd64.exe` installs per-user and adds Pheri to your `PATH`.
- **Fixed a crash on startup** when Pheri was installed under `Program Files`, where the query-history database could not be created.

---

## Bug Fixes

- **Ctrl+H** now opens Query History on Windows. It previously did nothing, because terminals report Ctrl+H as Backspace. On most Linux/macOS terminals the two keys are still indistinguishable, so use `:history` there.
- Viewing a trigger or event whose database or object name contains a backtick no longer fails.
- When MySQL hides a definition (for example because of missing privileges), the DDL viewer now shows a clear message instead of the text `<nil>`.
- The import file browser no longer shows a `<..>` entry at a Windows drive root that led back to the same folder, and the SQL editor now keeps focus after you pick a `.sql` file.

## Under the Hood

- `ui/browser.go` was split from 4,933 lines into focused files (query engine, batch results, grid, sidebar, export, EXPLAIN, key handling). DDL extraction became its own UI-independent package, `ui/schemaddl`.
- New automated tests for TLS (real handshakes with generated certificates), SSH tunneling, the grid, the sidebar, keyboard handling and DDL extraction. The suite is stable when run in random order.
- About 300 lines of unreachable code were removed.

---

## Upgrade Notes

- **Saved profiles**: profiles from earlier versions load unchanged. SSL/TLS starts as `Disable` and SSH as off.
- **Password-protected TLS client keys** are not supported. Remove the password first with `openssl pkey -in client-key.pem -out client-key-nopass.pem`.
- **Alt+Backspace** never rolled back a transaction (the shortcut was unreachable), and that dead code path has been removed. Use `Shift+F10` or `:rollback`.

---

## Assets Included

- `pheri-setup-windows-amd64.exe`: Windows 64-bit installer (adds Pheri to `PATH`)
- `pheri-windows-amd64.exe`: Windows 64-bit standalone binary
- `pheri-windows-amd64.zip`: Windows 64-bit portable archive with the executable and README
- `pheri-windows-arm64.exe`: Windows ARM64 standalone binary
- `pheri-windows-arm64.zip`: Windows ARM64 portable archive
- `pheri-linux-amd64.tar.gz`: Linux 64-bit standalone archive
- `pheri-linux-arm64.tar.gz`: Linux ARM64 standalone archive

**Full changelog**: https://github.com/vickychhetri/pheri/compare/v3.3.0...v4.0.0
'@

# 3. Create Git Tag
Write-Host "Creating and pushing git tag $TagName..." -ForegroundColor Cyan
git tag -a $TagName -m "$ReleaseName"
git push origin $TagName

# 4. Create Release on GitHub
$payload = @{
    tag_name         = $TagName
    target_commitish = "main"
    name             = $ReleaseName
    body             = $releaseBody
    draft            = $false
    prerelease       = $false
} | ConvertTo-Json -Depth 5

Write-Host "Publishing release $TagName to GitHub..." -ForegroundColor Cyan
$release = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases" -Method Post -Headers $headers -Body ([System.Text.Encoding]::UTF8.GetBytes($payload)) -ContentType "application/json; charset=utf-8"
Write-Host "Successfully published release: $($release.name)" -ForegroundColor Green
Write-Host "Release URL: $($release.html_url)" -ForegroundColor Yellow

$releaseId = $release.id

# 5. Upload Release Assets
function Upload-Asset($filePath, $assetName, $contentType) {
    if (-not (Test-Path $filePath)) {
        Write-Warning "File not found, skipping: $filePath"
        return
    }

    $uploadUri = "https://uploads.github.com/repos/$Repo/releases/$releaseId/assets?name=$assetName"
    $sizeMB = [math]::Round((Get-Item $filePath).Length / 1MB, 2)
    Write-Host "Uploading asset: $assetName ($sizeMB MB)..." -ForegroundColor Cyan

    $uploadHeaders = @{
        "Authorization" = "Bearer $token"
        "Content-Type"  = $contentType
        "Accept"        = "application/vnd.github+json"
        "User-Agent"    = "PowerShell-Pheri-Release-Publisher"
    }

    $fileBytes = [System.IO.File]::ReadAllBytes((Resolve-Path $filePath).Path)
    $uploadResp = Invoke-RestMethod -Uri $uploadUri -Method Post -Headers $uploadHeaders -Body $fileBytes
    Write-Host "  -> Uploaded successfully: $($uploadResp.browser_download_url)" -ForegroundColor Green
}

Upload-Asset -filePath "installer/Output/pheri-setup-windows-amd64.exe" -assetName "pheri-setup-windows-amd64.exe" -contentType "application/vnd.microsoft.portable-executable"
Upload-Asset -filePath "build/pheri-windows-amd64.exe" -assetName "pheri-windows-amd64.exe" -contentType "application/vnd.microsoft.portable-executable"
Upload-Asset -filePath "build/pheri-windows-amd64.zip" -assetName "pheri-windows-amd64.zip" -contentType "application/zip"
Upload-Asset -filePath "build/pheri-windows-arm64.exe" -assetName "pheri-windows-arm64.exe" -contentType "application/vnd.microsoft.portable-executable"
Upload-Asset -filePath "build/pheri-windows-arm64.zip" -assetName "pheri-windows-arm64.zip" -contentType "application/zip"
Upload-Asset -filePath "build/pheri-linux-amd64.tar.gz" -assetName "pheri-linux-amd64.tar.gz" -contentType "application/gzip"
Upload-Asset -filePath "build/pheri-linux-arm64.tar.gz" -assetName "pheri-linux-arm64.tar.gz" -contentType "application/gzip"

Write-Host "`nRelease $TagName published!" -ForegroundColor Green
