# PHERI-22: Unix Domain Socket Connection Support

- **Task Code**: `PHERI-22`
- **Feature Name**: Unix Domain Socket Connection Support
- **Category**: Connectivity
- **Priority**: `P3 - Low`
- **Status**: `Completed`
- **Target Files**: `dbs/socket.go`, `dbs/mysql.go`, `dbs/ssh_tunnel.go`, `phhistory/connections.go`, `ui/connect.go`, `ui/help.go`
- **GitHub Issue**: [#37](https://github.com/vickychhetri/pheri/issues/37)

---

## 1. Reason of Adding

Pheri could only reach MySQL over TCP. `BuildDSN` always produced `tcp(host:port)` because it unconditionally called `net.JoinHostPort`, so there was no way to use a server's Unix domain socket. That blocked three ordinary cases on Linux and macOS:

- Servers started with `skip-networking`, which listen on their socket only. Pheri reported *Connection Refused* even though the `mysql` client worked in the same terminal.
- Local development, where a socket avoids the network stack entirely.
- Containers that publish their socket through a mounted volume rather than a port.

### Operational Improvements:
1. **Socket Connections From the Form**: A **Use Unix Socket (Local)** checkbox reveals a **Socket Path** input. When it is set, the DSN becomes `unix(/path/to/mysqld.sock)` and Host / Port are ignored.
2. **Pre-Flight Path Validation**: The path is checked before dialling, so a typo gives *Socket File Not Found*, *Not a Socket File* or *Socket Permission Denied* with the common socket locations listed, instead of a raw driver error.
3. **Sockets Through a Bastion**: With SSH tunneling also enabled, the path is resolved on the gateway, which reaches a remote database that listens only on its socket without exposing a port. The tunnel dialer now dials `unix` for absolute paths.
4. **Consistent Across the Session**: The export and import pools use the same socket as the main connection, so a socket session is not silently downgraded to TCP.
5. **Distinct Profile Identity**: A socket profile and a TCP profile for the same user and host no longer overwrite each other.

### Platform note
MySQL for Windows uses *named pipes*, which `go-sql-driver/mysql` does not support, so this feature is for Linux and macOS. The UI is not hidden on Windows: Windows 10+ does support `AF_UNIX`, the validation works there, and a wrong path produces a Windows-specific hint pointing back to TCP.

---

## 2. Technical Architecture & Implementation Details

### 1. Socket Engine (`dbs/socket.go`)
- `NormalizeSocketPath(path)` trims surrounding whitespace and expands a leading `~`, reusing `expandHome` from the SSH tunnel.
- `ValidateSocketPath(path)` rejects an empty path, a missing file, a directory, a non-socket file, and a permission failure, returning a typed `SocketError{Stage, Path, Err}` with stages `config`, `missing`, `type` and `permission`. The `os.ModeSocket` check runs on every platform because Windows 10+ reports it correctly (verified in `TestValidateSocketPath/real_socket_passes`).
- `CommonSocketPaths` lists the usual Debian, RHEL, tarball and Homebrew locations; it feeds both the error hints and the form placeholder, so the list lives in one place.
- `categorizeSocketError` maps each stage to a title, message and remediation hint, mirroring `categorizeSSHError` and `categorizeTLSError`.

### 2. Connection Layer (`dbs/mysql.go`)
- `ConnectConfig` gains `SocketPath`.
- `BuildDSN` sets `Net = "unix"` and `Addr = <socket path>` when a path is present, otherwise `Addr = net.JoinHostPort(host, port)` as before. The existing `Network` override is applied **after** that, so an SSH tunnel replaces the network while keeping the socket path as the address.
- `openTransport` validates the path, but **only when SSH is disabled**: with a tunnel the socket lives on the bastion and a local check would wrongly fail. This is asserted by `TestOpenTransport_ValidatesLocalSocketOnly`.
- New `ErrCategorySocket`, checked in `CategorizeConnectionError` ahead of the TLS cases.

### 3. Tunnel Dialer (`dbs/ssh_tunnel.go`)
- `SSHTunnel.DialContext` dials `unix` when the address starts with `/`, and `tcp` otherwise. `golang.org/x/crypto/ssh` supports `Dial("unix", …)` through `dialStreamLocal`, so no new dependency was needed. A TCP address is always `host:port` and can never start with `/`, so TCP tunneling is unaffected.

### 4. Profiles (`phhistory/connections.go`)
- New `omitempty` fields `socket_enabled` and `socket_path`. Older profile files load with the socket off.
- `ProfileID` uses `user@unix(/path)` for a socket profile, because Host and Port are not part of its identity. Without this, a socket profile would collide with the TCP profile for the same user and host.
- `SaveProfile` clears `SocketPath` when the toggle is off, mirroring how the SSH fields are cleared.

### 5. UI (`ui/connect.go`)
- **Third collapsible group.** `layoutDynamicFields` previously took four positional parameters for the TLS and SSH groups. It now takes a `dynamicFormState` struct and rebuilds the tail as `[TLS fields] + socket toggle + [socket path] + SSH toggle + [SSH fields]`. Adding a sixth and seventh parameter would have made the call sites unreadable, and `readDynamicState` lets each `set…Visible` helper change one group while preserving the others.
- The duplicated "sync a checkbox without firing its callback" logic became `setCheckboxSilently(cb, checked, guard)`, shared by both toggles.
- Fixed items 0–8 are unchanged, so `populateFormWithProfile` and `clearForm` keep their positional access to items 0–6.
- Session state gains `ActiveSocketPath`, cleared by `CloseActiveTransport`. `activeDSN` uses it so the export and import pools travel over the same socket, switching the network to `unix` unless a tunnel owns it.
- Ticking the box updates the status line to warn that Host / Port are now ignored and to point at `F1`.

### 6. Beginner Help (`ui/help.go`, `docs/`)
- In-app help section **1d. Connecting Through a Unix Socket (Local)**: when it is needed, the step-by-step, a table of socket locations per distribution, the `mysqladmin variables | grep '^| socket'` discovery command, every error title, and the SSH interaction.
- `docs/02_INSTALLATION_AND_CONFIG.md` §4d with the same material in guide form, plus a profile JSON snippet. Linked from `README.md` (Key Features §12), `docs/README.md` and `PHERI_COMPLETE_GUIDE.md`.
- Also removed three items from the README roadmap list (column sorting, foreign key traversal, insert/delete modals) that shipped in v4.0.0 but were still listed as upcoming.

---

## 3. Verification & Automated Testing

### Unit Tests Added:
- `dbs/socket_test.go`: these create a real `AF_UNIX` listener, so they verify behaviour rather than string formatting, and skip cleanly on an OS without socket support.
  - `TestConnectWithConfig_ReachesUnixSocket`: **end-to-end** — a fake listener stands in for `mysqld` and the test asserts the driver actually accepted a connection on the socket, proving `ConnectConfig` → `BuildDSN` → driver → `AF_UNIX` dial works
  - `TestValidateSocketPath`: real socket passes; empty, missing, directory and regular-file paths each map to the expected stage, title and hint
  - `TestBuildDSN_UnixSocket`: socket replaces host and port; blank and whitespace-only paths stay TCP; the path is trimmed; an SSH tunnel keeps the socket as the address
  - `TestOpenTransport_ValidatesLocalSocketOnly`: a bad local path is rejected before dialling, and a tunnelled path is *not* validated locally
  - `TestNormalizeSocketPath`, `TestSocketError_Unwrap`
- `ui/socket_form_test.go`:
  - `TestSocketToggle_ShowsPathAndKeepsOtherGroups`: the TLS and SSH groups and their typed values survive; the group order is asserted; the typed path survives hide and show
  - `TestReadConnectionForm_MapsSocket`: form → `ConnectConfig` → DSN, form → profile, `target()`, and that unticking drops the socket and restores a TCP DSN
  - `TestActiveDSN_UsesActiveSocketPath`: socket DSN, tunnelled socket DSN, and reset on disconnect
- `phhistory/connections_test.go`: `TestSocketProfile_RoundtripAndIdentity`, `TestSocketProfile_DisabledClearsPathAndKeepsPlainID`, `TestSocketProfile_SeparateIdentityFromTCP`, plus socket assertions in `TestLegacyProfileWithoutSSHFields`
- `ui/help_test.go`: checks for the new section and its error titles
- The existing SSH and TLS form tests were updated for the shifted toggle positions and still pass, which is the evidence that the three-group refactor did not change their behaviour.

### Commands Executed:
```powershell
go build ./...
go vet ./dbs ./phhistory .
go test ./...
go test -shuffle=on ./...
go build -ldflags="-s -w" -o pheri.exe .
```
`go vet ./...` still reports only the pre-existing warning in `ui/query_async_test.go`.

### Manual End-to-End Check:
Not run against a real MySQL server: the development machine is Windows, where MySQL uses named pipes. `TestConnectWithConfig_ReachesUnixSocket` covers the transport itself. To verify on Linux or macOS:
1. `mysqladmin variables | grep '^| socket'` to find the real path.
2. Tick **Use Unix Socket (Local)**, enter that path, press **Test Ping** — expect latency and a server version.
3. Connect, then run `SHOW VARIABLES LIKE 'socket';` and `\s` to confirm the session reports a socket rather than a TCP port.
4. Export a database and confirm it succeeds (proving `activeDSN` is wired).
5. Save the profile, restart, reload it, and confirm the toggle and path return, and that it is listed separately from the TCP profile for the same user.
6. Point the path at `/etc/my.cnf` and at a missing file to see *Not a Socket File* and *Socket File Not Found*.
7. With an SSH gateway, tick both and use the remote server's socket path.
