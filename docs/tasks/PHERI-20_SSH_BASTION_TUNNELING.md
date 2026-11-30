# PHERI-20: Native Pure-Go SSH Bastion Tunneling

- **Task Code**: `PHERI-20`
- **Feature Name**: Native Pure-Go SSH Bastion Tunneling
- **Category**: Connectivity
- **Priority**: `P1 - High`
- **Status**: `Completed`
- **Target Files**: `dbs/ssh_tunnel.go`, `dbs/mysql.go`, `phhistory/connections.go`, `ui/connect.go`, `ui/browser.go`, `ui/import.go`, `ui/help.go`, `main.go`
- **GitHub Issue**: [#35](https://github.com/vickychhetri/pheri/issues/35)

---

## 1. Reason of Adding

Databases inside private VPCs (AWS RDS, corporate networks) can only be reached through a bastion host. Before this change, operators had to start an external `ssh -L` tunnel by hand before launching Pheri, and keep it running.

### Operational Improvements:
1. **One-Click Tunnelled Connections**: An SSH bastion is now part of the connection profile. Connect and Test Ping open the tunnel on their own, without blocking the UI.
2. **Pure Go**: Uses `golang.org/x/crypto/ssh`. No `ssh` binary or external process is needed, and it works the same on Windows, Linux and macOS.
3. **Key File and/or Password Auth**: Supports OpenSSH/PEM private keys (including encrypted keys with a passphrase) and SSH password authentication.
4. **Safe Host Key Policy**: `accept-new` checking against `~/.ssh/known_hosts`. Unknown hosts are trusted and recorded the first time. A changed host key blocks the connection with a clear warning about a possible man-in-the-middle attack.
5. **Encrypted at Rest**: The SSH password and key passphrase are stored with the same AES-256-GCM scheme as database passwords (PHERI-07).

---

## 2. Technical Architecture & Implementation Details

### 1. Tunnel Engine (`dbs/ssh_tunnel.go`)
- `SSHConfig`: bastion host/port/user, password, key path and passphrase, and an optional `known_hosts` path override.
- `OpenSSHTunnel(ctx, cfg, timeout)`:
  - dials the bastion with a bounded deadline and performs the SSH handshake
  - registers a unique MySQL network name (`pheri-ssh-<n>`) through `mysql.RegisterDialContext`
  - the registered dialer calls `ssh.Client.DialContext`, so the database address is resolved and dialled **from the bastion**
  - starts a `keepalive@openssh.com` goroutine
- `SSHTunnel.Close()`: calls `mysql.DeregisterDialContext`, stops the keepalive and closes the SSH client. It is idempotent and safe on a nil tunnel.
- `SSHTunnelError{Stage}`: tags failures as `config`, `dial`, `auth` or `hostkey`. `HostKeyMismatchError` reports which `known_hosts` file and line the stale entry is on.

### 2. Connection Layer (`dbs/mysql.go`)
- `ConnectConfig` gains `Network` and `SSH`. `BuildDSN` uses `Network` instead of `tcp` when it is set.
- `ConnectWithTunnel(cfg)`: opens the tunnel, then connects and pings through it. If the connect fails, the tunnel is closed.
- `TestConnectionWithConfig(cfg)`: tunnel-aware ping and version check that cleans up after itself. `TestConnection` is now a thin wrapper around it.
- `CategorizeConnectionError`: new `SSH` category with the titles *SSH Authentication Failed*, *SSH Host Key Mismatch*, *Bastion Unreachable* and *SSH Key Error / Configuration Error*.

### 3. Profiles (`phhistory/connections.go`)
- New `omitempty` fields `ssh_enabled`, `ssh_host`, `ssh_port`, `ssh_user`, `ssh_pass`, `ssh_key_path` and `ssh_key_passphrase`. Older profile files load unchanged.
- All secret fields (`Pass`, `SSHPass`, `SSHKeyPassphrase`) are encrypted on write and decrypted on load. Plaintext values are migrated automatically.
- `SaveProfile(ConnectionProfile)`: full-profile upsert. `SaveNamedConnectionProfile` delegates to it.
- `ProfileID`: tunnelled profiles get the suffix ` via sshUser@sshHost`, so the same database reached through different bastions does not collide.

### 4. UI (`ui/connect.go`, `ui/browser.go`, `ui/import.go`, `main.go`)
- A **Use SSH Tunnel (Bastion)** checkbox (form item 8) shows or hides six SSH inputs (items 9–14). Values are kept while the inputs are hidden. Existing item indices 0–7 are unchanged.
- `readConnectionForm` returns a `connectionFormData` snapshot, with `connectConfig()` and `profile()` converters. This replaces the field-by-field reads that were repeated in Connect, Test Ping and Save Profile.
- Session state: `ActiveTunnel` and `ActiveNetwork`. `CloseActiveTunnel()` runs on Back to Login, on any return to the login screen, and when the app exits.
- `activeDSN()`: the export and import pools now route through the active tunnel instead of using hard-coded `tcp(...)` DSNs.
- Saved profiles show `⇄ via user@bastion` in the profile list.
- Ticking the SSH box shows a plain-language hint in the status line that points to F1.

### 5. Beginner Help (`ui/help.go`, `docs/02_INSTALLATION_AND_CONFIG.md`)
- New in-app help section **1b. Connecting Through a Gateway Server (SSH Tunnel)**. It covers when you need it, a step-by-step guide, what goes in each box, and what each error means.
- Fixed an existing bug: pressing F1 on the login screen opened help, but Esc/Enter could not close it (`mainFlex` was nil), or after a logout it jumped back to the old workspace. Help opened from the login screen now returns to the login form, keeping typed values and focus.
- New error title **Database Unreachable From Bastion** for the case where the gateway login succeeds but the gateway can't reach the database (`ssh: rejected`).
- Beginner guide in `docs/02_INSTALLATION_AND_CONFIG.md` §4b, with a cloud examples table and a troubleshooting table. It is linked from `PHERI_COMPLETE_GUIDE.md` and `docs/README.md`.

---

## 3. Verification & Automated Testing

### Unit Tests Added:
- `dbs/ssh_tunnel_test.go`: these run against an in-process SSH server that forwards `direct-tcpip` channels.
  - `TestSSHTunnel_PasswordAuthForwardsTraffic`
  - `TestSSHTunnel_RegistersAndDeregistersMySQLDialer`
  - `TestSSHTunnel_EncryptedKeyFileAuth`
  - `TestSSHTunnel_UnencryptedKeyFileAuth`
  - `TestSSHTunnel_WrongPasswordIsAuthError`
  - `TestSSHTunnel_KnownHostsAcceptNewThenMismatch`
  - `TestSSHTunnel_UnreachableBastion`
  - `TestSSHTunnel_ConfigValidation`
  - `TestSSHTunnel_NilCloseIsSafe`
  - `TestBuildDSN_UsesCustomNetwork`
  - `TestSSHConfig_AddrDefaultsPort`
  - `TestSSHTunnel_DatabaseUnreachableFromBastion`
- `ui/help_test.go`: `TestHelpGuide_FromLoginScreenReturnsToLogin`, plus an `SSH TUNNEL` section check
- `phhistory/connections_test.go`:
  - `TestSSHProfile_RoundtripAndEncryptedAtRest`
  - `TestSSHProfile_DisabledClearsSSHFieldsAndKeepsPlainID`
  - `TestLegacyProfileWithoutSSHFields`
- `ui/connect_test.go`:
  - `TestSSHToggle_AddsAndRemovesFields`
  - `TestReadConnectionForm_MapsSSHConfig`
  - `TestActiveDSN_UsesActiveNetwork`
  - `TestCloseActiveTunnel_NilSafeAndResetsNetwork`

### Commands Executed:
```powershell
go get golang.org/x/crypto@latest
go mod tidy
go vet ./...
go test ./...
go build -ldflags="-s -w" -o pheri.exe .
```

### Manual End-to-End Check:
1. Run a MySQL container with no published port, and an `sshd` container on the same Docker network.
2. Create a profile whose DB host is the MySQL container's name, with SSH enabled and pointing at the published `sshd` port.
3. Test Ping should report latency and version. Connect should list databases. Export and Import should work.
4. Back to Login should close the tunnel.
5. Changing the bastion's `known_hosts` line should produce an **SSH Host Key Mismatch** error.
