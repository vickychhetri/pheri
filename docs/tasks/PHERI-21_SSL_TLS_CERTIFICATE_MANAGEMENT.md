# PHERI-21: SSL / TLS Certificate Management

- **Task Code**: `PHERI-21`
- **Feature Name**: SSL / TLS Certificate Management
- **Category**: Security
- **Priority**: `P2 - Medium`
- **Status**: `Completed`
- **Target Files**: `dbs/tls.go`, `dbs/mysql.go`, `phhistory/connections.go`, `ui/connect.go`, `ui/help.go`, `main.go`
- **GitHub Issue**: [#36](https://github.com/vickychhetri/pheri/issues/36)

---

## 1. Reason of Adding

Before this change every Pheri connection was plaintext TCP. `BuildDSN` never set the driver's `tls` parameter, so passwords and query results crossed the network unencrypted. Cloud databases that enforce SSL (`require_secure_transport=ON`) could not be used at all, and failed with a generic error.

### Operational Improvements:
1. **Four TLS Modes**: The connection form has a **SSL / TLS Mode** dropdown with `Disable`, `Require`, `Verify-CA` and `Verify-Full`. The default is `Disable`, so existing profiles behave exactly as before.
2. **Custom CA and Mutual TLS**: A CA file (for example the AWS RDS `global-bundle.pem`) plus an optional client certificate and key. If the CA path is left blank, the operating system's trust store is used.
3. **Real Verify-CA Semantics**: The certificate chain is verified against the CA without a hostname check, for servers reached by IP address or alias. Go's `tls.Config` has no switch for this, so it is implemented explicitly (see §2.1).
4. **Plain-English Errors**: Untrusted, expired and hostname-mismatched certificates, along with server-requires-TLS (MySQL error 3159) and server-has-no-TLS failures, each have their own title and fix-it hint. Before, they fell through to the generic *Connection Error*.
5. **Consistent Everywhere**: TLS covers Test Ping, Connect, and the secondary export/import pools. It also works together with the PHERI-20 SSH tunnel.

---

## 2. Technical Architecture & Implementation Details

### 1. TLS Engine (`dbs/tls.go`)
- `TLSMode` (`Disable` / `Require` / `Verify-CA` / `Verify-Full`), `TLSModes`, and `ParseTLSMode` (case-insensitive, also accepts `verify_ca`; unknown values become `Disable`).
- `TLSConfig{Mode, CAPath, CertPath, KeyPath}` and `Enabled()`, which is safe on nil.
- `BuildTLSConfig(cfg, serverName)` builds a `*tls.Config` with `MinVersion: TLS 1.2`:
  - **Require**: `InsecureSkipVerify: true`. The CA file is ignored.
  - **Verify-CA**: `InsecureSkipVerify: true` plus a `VerifyConnection` callback. The callback verifies the leaf certificate against the CA pool, with the peer's intermediates, and with **no** `DNSName`.
  - **Verify-Full**: `RootCAs` plus `ServerName` set to the database Host. This is standard Go verification.
  - Client certificate via `tls.LoadX509KeyPair`. Setting only one of cert/key is an error.
  - `~` paths are expanded with the existing `expandHome` (shared with the SSH tunnel).
- `RegisterTLS(cfg, serverName)` registers the config with the driver as `pheri-tls-<n>`, using `mysql.RegisterTLSConfig`. `TLSRegistration.Close()` calls `mysql.DeregisterTLSConfig`. It is idempotent and safe on nil, mirroring `SSHTunnel`.
- `TLSConfigError{Stage}` tags failures as `config`, `ca` or `cert`. `categorizeTLSError` maps these errors, `x509.HostnameError`, `x509.UnknownAuthorityError`, `x509.CertificateInvalidError` (expired), `mysql.ErrNoTLS` and `tls:` handshake alerts to user-facing titles.
- **Not supported:** password-protected client keys. Go has no secure PEM decryption, and `x509.DecryptPEMBlock` is deprecated. The error hint and the docs explain how to strip the password with `openssl pkey`.

### 2. Connection Layer (`dbs/mysql.go`)
- `ConnectConfig` gains `TLS *TLSConfig` and an internal `tlsName`. `BuildDSN` sets `mysqlCfg.TLSConfig` when a registration exists.
- `openTLSFor(cfg)` is the TLS counterpart of `openTunnelFor`. `openTransport(cfg)` opens both, and if TLS registration fails it closes the tunnel.
- `ConnectWithTunnel` now returns `*ConnResources{Tunnel, TLS}` in place of a bare `*SSHTunnel`. `ConnResources.Close()` releases both, and on a failed connect everything is released.
- `TestConnectionWithConfig` registers TLS for the ping and deregisters it before returning.
- `CategorizeConnectionError`: new `TLS` category, checked right after the SSH errors. MySQL error **3159** (insecure transport prohibited) maps to *Server Requires SSL / TLS*.

### 3. Profiles (`phhistory/connections.go`)
- New `omitempty` fields: `tls_mode`, `tls_ca_path`, `tls_cert_path`, `tls_key_path`. Older profile files load as `Disable`.
- Only file **paths** are stored, and none of them are secrets, so `secretFields()` is unchanged. `ProfileID` is also unchanged, so TLS does not create duplicate profiles.

### 4. UI (`ui/connect.go`, `main.go`)
- New fixed form item 8: an **SSL / TLS Mode** dropdown. Choosing any mode other than Disable shows **CA File**, **Client Cert** and **Client Key** inputs with placeholders. Values are kept while the inputs are hidden.
- **Form refactor:** with two collapsible groups (TLS and SSH), positional indices no longer work for anything after item 8. `layoutDynamicFields` rebuilds the whole dynamic tail (`[TLS fields] + SSH toggle + [SSH fields]`). It moves the existing SSH checkbox rather than recreating it, so its callback survives. Dynamic inputs are now read by label (`GetFormItemIndex`). Fixed items 0–8 remain positional. `setSSHFieldsVisible` and `setTLSFieldsVisible` are thin wrappers that keep the other group intact.
- Session state is renamed from `ActiveTunnel`/`CloseActiveTunnel` to `ActiveTransport`/`CloseActiveTransport`, which also resets the new `ActiveTLSName`.
- `activeDSN()` appends `tls=<name>`, so the export and import pools are encrypted too.
- Changing the mode updates the status line with a one-line explanation of that mode, and points to F1.

### 5. Beginner Help (`ui/help.go`, `docs/`)
- New in-app help section **1c. Encrypting the Connection (SSL / TLS)**. It covers when you need it, the four modes in plain language, what goes in each box, and every error title.
- Beginner guide in `docs/02_INSTALLATION_AND_CONFIG.md` §4c, with a mode picker, cloud provider table, troubleshooting table, safety notes and a profile JSON snippet. It is linked from `README.md` (Key Features §11), `docs/README.md` and `PHERI_COMPLETE_GUIDE.md`.
- The README also gained the missing Key Features entry for the PHERI-20 SSH tunnel (§10). Both features were removed from the README roadmap list.

---

## 3. Verification & Automated Testing

### Unit Tests Added:
- `dbs/tls_test.go`: these generate an in-memory CA, server, client and expired certificates, and run real TLS handshakes over loopback TCP. No MySQL server is needed.
  - `TestParseTLSMode`
  - `TestBuildTLSConfig_DisableReturnsNil`
  - `TestTLSModes_ServerVerification`: Verify-Full ok / wrong name / unknown CA / expired; Verify-CA ignores the name / unknown CA / expired; Require accepts everything
  - `TestTLS_MutualClientCertificate`
  - `TestBuildTLSConfig_FileErrors`
  - `TestOpenTLSFor_DSNAndDeregister`: checks that the DSN references the registered name, that `mysql.ParseDSN` accepts it, and that it fails after `Close()`
  - `TestCategorizeConnectionError_ServerSideTLS`
- `phhistory/connections_test.go`: `TestTLSProfile_Roundtrip`, plus TLS assertions in `TestLegacyProfileWithoutSSHFields`
- `ui/connect_test.go`:
  - `TestTLSMode_ShowsCertFieldsAndKeepsSSH`
  - `TestActiveDSN_UsesActiveNetwork` (TLS cases)
  - `TestCloseActiveTransport_NilSafeAndResets`
  - SSH tests updated for label-based lookup
- `ui/help_test.go`: checks for the `ENCRYPTING THE CONNECTION (SSL / TLS)` section and its error titles

### Commands Executed:
```powershell
go vet ./dbs ./phhistory .
go test ./...
go build -ldflags="-s -w" -o pheri.exe .
```
`go vet ./...` also reports a warning in `ui/query_async_test.go` (unused `cancel`). That file was not touched by this change.

### Manual End-to-End Check:
Not yet run against a live server, because Docker/MySQL was not available on the development machine. To verify:
1. Run MySQL 8 with `--require_secure_transport=ON` (for example `docker run -e MYSQL_ROOT_PASSWORD=pw -p 3306:3306 mysql:8 --require_secure_transport=ON`), and copy `/var/lib/mysql/ca.pem` out of the container.
2. Mode **Disable** should show *Server Requires SSL / TLS*.
3. Mode **Require** should connect, and `SHOW STATUS LIKE 'Ssl_cipher'` should be non-empty.
4. Mode **Verify-CA** with CA File set to `ca.pem` and host `127.0.0.1` should connect.
5. Mode **Verify-Full** with the same settings should show *Certificate Hostname Mismatch*, because MySQL's auto-generated certificate is not issued for `127.0.0.1`.
6. Save the profile, restart Pheri and reload it: the mode and paths should be restored. Run an export and check `Ssl_cipher` on that connection in the process list.
