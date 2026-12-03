# 02 - Installation & Configuration Guide

This guide covers all methods for installing Pheri, terminal compatibility, command-line arguments, saved connection profiles, and environment protection features.

---

## 1. System Requirements & Compatibility

### Supported Platforms
- **Linux**: Ubuntu/Debian, Fedora/RHEL, Arch, Alpine, openSUSE, etc. (x86_64, arm64).
- **macOS**: macOS 10.15+ (Intel and Apple Silicon M-series).
- **Windows**: Windows 10/11, Windows Server (x86_64, arm64).
- **Mobile/Embedded**: Android via Termux, Raspberry Pi OS.

### Supported Terminals
Pheri utilizes ANSI 256-color and true-color escape sequences. It is fully supported and tested on:
- **Windows**: Windows Terminal (recommended), PowerShell 7+, Command Prompt, WSL/WSL2.
- **macOS**: iTerm2, macOS Terminal.app, Kitty, Alacritty, WezTerm.
- **Linux**: GNOME Terminal, Konsole, Alacritty, Kitty, XFCE Terminal, standard Linux TTY console.
- **Multiplexers**: `tmux`, `screen`, `zellij`.

---

## 2. Installation Methods

### Method 1: Pre-Built Binaries (Recommended)

Download the compiled binary for your architecture from the [GitHub Releases](https://github.com/vickychhetri/pheri/releases) page:

#### Linux (AMD64 / ARM64)
```bash
# Download and extract Linux AMD64 binary
curl -LO https://github.com/vickychhetri/pheri/releases/latest/download/pheri-linux-amd64.tar.gz
tar -xzvf pheri-linux-amd64.tar.gz
sudo mv pheri /usr/local/bin/
pheri --help
```

#### Debian / Ubuntu (.deb)
```bash
# Install Debian package directly
curl -LO https://github.com/vickychhetri/pheri/releases/latest/download/pheri_1.0.0_amd64.deb
sudo dpkg -i pheri_1.0.0_amd64.deb
```

#### Snap Package
```bash
sudo snap install pheri
```

#### Windows (AMD64 / ARM64)
1. Download `pheri-windows-amd64.zip` from GitHub Releases.
2. Unzip `pheri.exe` to a folder in your `PATH` (e.g., `C:\Program Files\Pheri` or `C:\Users\<user>\bin`).
3. Open Windows Terminal or PowerShell and run `pheri.exe`.

---

### Method 2: Install via Go CLI

If you have Go (1.18 or higher) installed on your system:

```bash
go install github.com/vickychhetri/pheri@latest
```

This compiles and places the `pheri` binary inside `$GOPATH/bin` (or `~/go/bin`). Ensure that directory is in your system's `PATH`.

---

### Method 3: Build from Source

To compile Pheri with custom modifications or for development:

```bash
# Clone the repository
git clone https://github.com/vickychhetri/pheri.git
cd pheri

# Download module dependencies
go mod download

# Compile binary
go build -o pheri main.go

# Run Pheri
./pheri
```

#### Multi-Platform Build Script (`build.sh`)
The repository includes a helper script `build.sh` for cross-compiling release binaries across platforms:
```bash
chmod +x build.sh
./build.sh
```
This builds packages into the `build/` directory for Linux (amd64, arm64), Windows (amd64, arm64), and Debian packages.

---

## 3. Command Line Flags & Options

You can launch Pheri interactively (which displays the connection form) or pass command-line flags to connect directly:

```bash
pheri -u <user> -p <password> -host <host> -port <port> -db <database> -env <DEV|STAGING|PROD> [-readonly]
```

### Complete Flags Reference

| Flag | Type | Default | Description |
| :--- | :---: | :---: | :--- |
| `-u` | `string` | `""` | MySQL / MariaDB username (e.g. `root`). |
| `-p` | `string` | `""` | MySQL user password. If omitted, prompts interactively. |
| `-host` | `string` | `localhost` | Database server hostname or IP address (e.g. `127.0.0.1` or `db.internal`). |
| `-port` | `string` | `3306` | MySQL port number. |
| `-db` | `string` | `""` | Target database name to auto-select upon connection. |
| `-env` | `string` | `DEV` | Environment tag: `DEV`, `STAGING`, or `PROD`. |
| `-readonly` | `bool` | `false` | Enables read-only protection. Blocks mutations and imports. |
| `-history` | `bool` | `false` | Prints query history to terminal stdout and exits without launching the TUI. |
| `-days` | `int` | `30` | Number of days of history to fetch when using `-history`. |
| `-months` | `int` | `12` | Number of months of history to fetch when using `-history`. |
| `-years` | `int` | `1` | Number of years of history to fetch when using `-history`. |
| `-history_file`| `string` | `""` | Import or export target file for query history. |

### CLI Launch Examples

#### Connect to Localhost Development Database:
```bash
pheri -u root -p secret -host 127.0.0.1 -port 3306 -db my_app -env DEV
```

#### Connect to Production Database in Read-Only Mode:
```bash
pheri -u dba_reader -p securepass -host prod-db.company.internal -port 3306 -db analytics -env PROD -readonly
```

#### Inspect Past Query History from Terminal CLI:
```bash
pheri -history -days 7
```

---

## 4. Saved Connection Profiles

When connecting through the interactive TUI connection form, checking **"Remember Credentials"** saves the connection profile locally.

### Profile Storage Location
Profiles are stored in JSON format at:
```
~/.pheri_connections.json
```
On Unix/Linux/macOS systems, this file is created with restricted read/write permissions (`0600`) so that only your user account can read stored passwords.

### Profile JSON Structure
```json
[
  {
    "id": "root@127.0.0.1:3306",
    "name": "root@127.0.0.1:3306",
    "host": "127.0.0.1",
    "port": "3306",
    "user": "root",
    "pass": "mypassword",
    "environment": "DEV",
    "read_only": false,
    "last_used": "2026-11-18T22:30:00Z"
  }
]
```

### Profile Switching in TUI
In the connection form, use the **Quick Saved Profile** dropdown at the top. Selecting a saved profile instantly populates Host, Port, User, Password, Environment Tag, and Read-Only settings.

## 4b. Connecting Through a Gateway Server (SSH Tunnel)

> **In one sentence:** if your database can only be reached "through another server", tick **Use SSH Tunnel (Bastion)**, type in that other server's login, and Pheri connects for you.

### Do I need this?
You need it if **any** of these are true:
- Someone told you the database is "in a private network", "in a VPC", or "behind a bastion / jump host".
- You were given **two** sets of details: one for a server (often with a `.pem` key file) and one for the database.
- You were told to run a command like `ssh -L 3306:mydb...:3306 user@server` before connecting. **Pheri replaces that command**, so you don't need to run it any more.
- Connecting directly gives **Connection Timed Out**, but it works for colleagues who use a "tunnel".

If you connect to a database on your own computer (`127.0.0.1` / `localhost`), you **don't** need this.

### How it works (the simple picture)
```
  Your computer  ──(secure SSH login)──▶  Gateway server  ──▶  Database
     (Pheri)                              ("bastion")           (private)
```
Your computer can't see the database, but the gateway server can. Pheri logs in to the gateway securely and asks it to pass your database traffic along. Everything else in Pheri works exactly the same.

### Step-by-step

**Step 1: Fill in the DATABASE details (top of the form), exactly as you were given them.**

| Box | What to type | Example |
| :--- | :--- | :--- |
| Profile Name | Any name you like | `Production RDS` |
| Host / IP | The **database** address | `mydb.abc123.us-east-1.rds.amazonaws.com` |
| Port | The **database** port | `3306` |
| User / Password | Your **database** login | `app_user` / `••••` |

> Type the database address as you were given it, even if it's a private address like `10.0.3.25`. It only has to make sense to the gateway server, not to your computer.

**Step 2: Tick `Use SSH Tunnel (Bastion)`.** Move down to it with ↓ or Tab, then press **Space** or **Enter**. Six new boxes appear below it.

**Step 3: Fill in the GATEWAY details.**

| Box | What to type | Example |
| :--- | :--- | :--- |
| SSH Host | The **gateway server** address | `bastion.mycompany.com` or `3.120.45.10` |
| SSH Port | Almost always `22` (already filled in) | `22` |
| SSH User | Your login name **on the gateway** | `ec2-user`, `ubuntu`, or your own name |
| SSH Password | *Only* if you log in to the gateway with a password | |
| SSH Key File | *Only* if you were given a key file. Type its full location. | `C:\Users\me\Downloads\mykey.pem` or `~/.ssh/id_ed25519` |
| Key Passphrase | *Only* if the key file has its own password | |

You need **either** an SSH Password **or** an SSH Key File (or both, if your admin said so).

**Step 4: Test, save, connect.**
1. Press **Test Ping**. A green **Connection Successful!** message means everything is right.
2. Press **Save Profile** so you never have to type it again.
3. Press **Connect**.

Next time, just select the saved profile on the left and press **Enter**. Tunnelled profiles are marked **`⇄ via user@gateway`**.

> 💡 Press **F1** on the login screen at any time for the same step-by-step guide inside Pheri.

### Common cloud examples

| Setup | SSH Host | SSH User | SSH Key File | Host / IP (database) |
| :--- | :--- | :--- | :--- | :--- |
| AWS RDS via EC2 (Amazon Linux) | EC2 public IP or DNS | `ec2-user` | the `.pem` file you downloaded | the RDS **endpoint** |
| AWS RDS via EC2 (Ubuntu) | EC2 public IP or DNS | `ubuntu` | the `.pem` file | the RDS endpoint |
| Google Cloud / Azure VM | VM's public IP | your VM username | your private key | database private IP |
| Company server | as given by IT | your company login | as given by IT | as given by IT |

### Something went wrong? Read the message title

| Message you see | What it means | What to do |
| :--- | :--- | :--- |
| **Bastion Unreachable** | Pheri can't reach the gateway at all. | Check SSH Host and SSH Port. You may need to turn on your VPN or be on the office network. On AWS, check the security group allows SSH from your IP. |
| **SSH Authentication Failed** | The gateway refused your login. | Check SSH User (e.g. `ec2-user` vs `ubuntu`), SSH Password, and that you picked the right key file. |
| **SSH Key Error** | The key file couldn't be used. | Check the file path is correct and the file exists. If the key is password-protected, fill in **Key Passphrase**. |
| **SSH Configuration Error** | Something required is empty. | Fill in SSH Host, SSH User, and either SSH Password or SSH Key File. |
| **SSH Host Key Mismatch** | The gateway's identity is different from last time. | ⚠️ **Stop and ask your admin.** This can mean someone is intercepting your connection. Only if the admin confirms the server was rebuilt, run `ssh-keygen -R <SSH Host>` in a terminal and try again. |
| **Database Unreachable From Bastion** | The gateway login **worked**, but the gateway can't reach the database. | Check the database Host / IP and Port from Step 1. On AWS, check the database's security group allows the gateway server. |
| **Authentication Failed** (Access denied) / **Database Not Found** | The gateway and the database are both reachable, but the database login is wrong. | Re-check the database User and Password from Step 1. |

### Is it safe?
- **Yes. All traffic goes through an encrypted SSH connection.** It's the same technology system admins use every day.
- **Gateway identity check:** the first time you connect, Pheri remembers the gateway's identity in `~/.ssh/known_hosts`, the same file the normal `ssh` command uses. If that identity ever changes, Pheri refuses to connect (see *SSH Host Key Mismatch* above).
- **Saved secrets are encrypted:** the SSH password and key passphrase are encrypted (AES-256-GCM) in `~/.pheri_connections.json`, just like database passwords. Pheri saves only the **path** to your key file, never the key itself.
- **Nothing else to install:** Pheri has SSH built in. You don't need PuTTY, OpenSSH, or any other tool, on Windows, macOS or Linux.
- **Cleans up after itself:** the tunnel closes automatically when you go **Back to Login** or quit Pheri.

### For admins: what's stored in the profile
```json
{
  "id": "app@mydb.internal:3306 via ec2-user@bastion.example.com",
  "host": "mydb.internal",
  "port": "3306",
  "ssh_enabled": true,
  "ssh_host": "bastion.example.com",
  "ssh_port": "22",
  "ssh_user": "ec2-user",
  "ssh_key_path": "~/.ssh/id_ed25519",
  "ssh_key_passphrase": "enc:v1:aes-gcm:..."
}
```
Profiles saved by older Pheri versions (without these fields) keep working unchanged.

---

## 4c. Encrypting the Connection (SSL / TLS)

> **In one sentence:** pick a mode in **SSL / TLS Mode**, point **CA File** at your provider's certificate file, and everything between Pheri and MySQL is encrypted.

### Do I need this?
You need it if **any** of these are true:
- Your database is reached **over the internet** (any cloud database: AWS RDS / Aurora, Azure Database for MySQL, Google Cloud SQL, PlanetScale, DigitalOcean, TiDB Cloud…).
- Connecting with **Disable** shows **Server Requires SSL / TLS**.
- Your admin gave you files such as `ca.pem`, `client-cert.pem`, `client-key.pem`.
- Company or compliance rules say database traffic must be encrypted.

For a database on your own computer (`127.0.0.1` / `localhost`) you usually **don't** need it.

### How it works (the simple picture)
```
  Without TLS:  Pheri  ──── password + data in plain text ────▶  MySQL
  With TLS:     Pheri  ════ scrambled, readable only by both ═══▶  MySQL
                           (+ optional check: "is this really my server?")
```
The **mode** decides how hard Pheri checks the server's identity. The **CA File** is what Pheri checks it against.

### Which mode should I choose?

| Mode | Encrypted? | Checks the server is genuine? | Checks the server name? | Use it when |
| :--- | :---: | :---: | :---: | :--- |
| **Disable** | No | No | No | Local databases. This is the default, so existing profiles behave exactly as before. |
| **Require** | Yes | No | No | You just need encryption and have no CA file (quick start, self-signed test servers). |
| **Verify-CA** | Yes | Yes | No | You have the CA file but connect by **IP address** or a name not in the certificate. |
| **Verify-Full** | Yes | Yes | Yes | **Recommended for production.** You have the CA file and connect by the official host name. |

> **Require** stops anyone *reading* your traffic, but not an impostor server pretending to be yours. Use **Verify-Full** wherever you can.

### Step-by-step

**Step 1: Fill in the database details as usual** (Host / IP, Port, User, Password).

**Step 2: Choose the mode.** Move to **SSL / TLS Mode**, press **Enter**, pick a mode, and press **Enter** again. For any mode except Disable, three new boxes appear below it. The status line under the form explains the mode you picked.

**Step 3: Fill in the certificate boxes.**

| Box | What to type | Example |
| :--- | :--- | :--- |
| CA File | The certificate authority file from your provider or admin. **Leave blank** to use your computer's built-in trusted list. Ignored in Require mode. | `~/certs/global-bundle.pem` or `C:\certs\ca.pem` |
| Client Cert | *Only* if your admin gave you a personal certificate (mutual TLS). | `~/certs/client-cert.pem` |
| Client Key | *Only* together with Client Cert: the matching key file. It must **not** be password-protected. | `~/certs/client-key.pem` |

Paths can be full paths or start with `~` (your home folder). Files must be in PEM format (text files that start with `-----BEGIN`).

**Step 4: Test, save, connect.**
1. Press **Test Ping**. **Connection Successful!** means the encrypted connection works.
2. Press **Save Profile**. The mode and file paths are saved with the profile.
3. Press **Connect**.

SSL / TLS works **together with the SSH tunnel** (section 4b): tick both and the database connection is encrypted end-to-end inside the tunnel. With an SSH tunnel and **Verify-Full**, Pheri checks the certificate against the database **Host / IP**, not the gateway.

> 💡 Press **F1** on the login screen at any time for the same guide inside Pheri.

### Common cloud examples

| Provider | Mode | CA File | Host / IP |
| :--- | :--- | :--- | :--- |
| AWS RDS / Aurora | Verify-Full | `global-bundle.pem` downloaded from AWS ("Using SSL/TLS to encrypt a connection to a DB instance") | the RDS **endpoint** |
| Azure Database for MySQL | Verify-Full | the CA certificate linked from your server's **Networking** page in the Azure portal | `yourserver.mysql.database.azure.com` |
| Google Cloud SQL | Verify-CA (its certificate isn't issued for the IP address) | `server-ca.pem` from the instance's **Connections → Security** page; add Client Cert/Key if the instance requires client certificates | the instance IP |
| PlanetScale / TiDB Cloud / DigitalOcean | Verify-Full | blank (they use public CAs your computer already trusts), unless the dashboard gives you a CA file | the host from the dashboard |
| Self-signed / test server | Require | — | as usual |

### Something went wrong? Read the message title

| Message you see | What it means | What to do |
| :--- | :--- | :--- |
| **Server Requires SSL / TLS** | The server refuses unencrypted connections. | Change SSL / TLS Mode from Disable to Require or stricter. |
| **Server Does Not Support SSL / TLS** | You asked for encryption, but SSL is off on the server. | Use Disable, or ask your admin to enable SSL on MySQL. |
| **Untrusted Server Certificate** | The server's certificate isn't signed by your CA File (or, with CA File blank, by any CA your computer trusts). | Set CA File to your provider's CA bundle. Check you downloaded the right one for your region. |
| **Certificate Hostname Mismatch** | The certificate is genuine but was issued for a different name than the Host / IP you typed. | Type the host name exactly as your provider shows it (not an IP or alias), or switch to **Verify-CA**. |
| **Server Certificate Expired** | The server's certificate is out of date. | Tell your admin, who needs to renew it. Also check your computer's date and time. |
| **CA Certificate Error** | The CA File can't be read or isn't a certificate. | Check the path and that the file starts with `-----BEGIN CERTIFICATE-----`. |
| **Client Certificate Error** | Client Cert / Client Key problem. | Fill **both** boxes, make sure they belong together, and use a key without a password. |
| **SSL / TLS Handshake Failed** | The server rejected the secure connection. | Most often the server requires a client certificate: fill Client Cert and Client Key. Otherwise re-check CA File and mode. |

### Is it safe?
- **Yes, with Verify-CA or Verify-Full.** The connection uses TLS 1.2 or newer, the same encryption as HTTPS. **Require** encrypts but can't detect an impostor server.
- **Nothing secret is stored for TLS.** Pheri saves only the **paths** to your certificate files, never the files themselves. Keep `client-key.pem` private (on macOS/Linux, `chmod 600`).
- **Export and import are encrypted too.** Background connections used for export and import use the same TLS settings as your main session.
- **Password-protected client keys aren't supported.** Remove the password with `openssl pkey -in client-key.pem -out client-key-nopass.pem`, store the result somewhere private, and point Client Key at it.

### For admins: what's stored in the profile
```json
{
  "id": "app@mydb.abc123.us-east-1.rds.amazonaws.com:3306",
  "host": "mydb.abc123.us-east-1.rds.amazonaws.com",
  "port": "3306",
  "tls_mode": "Verify-Full",
  "tls_ca_path": "~/certs/global-bundle.pem",
  "tls_cert_path": "~/certs/client-cert.pem",
  "tls_key_path": "~/certs/client-key.pem"
}
```
`tls_mode` is one of `Disable`, `Require`, `Verify-CA`, `Verify-Full`. Profiles without these fields (older Pheri versions) load as **Disable** and keep working unchanged.

---

## 4d. Connecting Through a Unix Socket (Local)

> **In one sentence:** if MySQL runs on the same Linux or macOS machine as Pheri, tick **Use Unix Socket (Local)** and type the path to its `.sock` file instead of using Host and Port.

### Do I need this?
You need it if **any** of these are true:
- MySQL runs on the **same machine** as Pheri and you want the fastest, lowest-overhead connection.
- Connecting to `127.0.0.1:3306` gives **Connection Refused**, but typing `mysql -u root -p` in the same terminal works. That usually means the server has networking disabled (`skip-networking`) and only listens on its socket.
- Your administrator gave you a path ending in `.sock` rather than a host and port.
- You are connecting to a MySQL container that shares its socket through a mounted volume.

You **don't** need it for any remote database, and it is **not available on Windows**: MySQL for Windows uses *named pipes*, which Pheri cannot use. On Windows, connect over TCP to `127.0.0.1`.

### How it works (the simple picture)
```
  Over the network:  Pheri  ──TCP──▶  127.0.0.1:3306  ──▶  MySQL
  Over the socket:   Pheri  ──────▶  /var/run/mysqld/mysqld.sock  ──▶  MySQL
                              (no network involved at all)
```
A socket is a special file that programs on the same machine use to talk to each other. Because nothing goes through the network stack, there is no port, no firewall and no TLS to configure.

### Step-by-step

**Step 1: Fill in the login details.** Only **User** and **Password** matter. **Host / IP** and **Port** are ignored once the socket is enabled, so you can leave them at their defaults.

**Step 2: Tick `Use Unix Socket (Local)`.** Move down to it with ↓ or Tab, then press **Space** or **Enter**. One new box appears.

**Step 3: Enter the socket path.**

| Box | What to type | Example |
| :--- | :--- | :--- |
| Socket Path | The full path to the server's socket file | `/var/run/mysqld/mysqld.sock` |

**Step 4: Test, save, connect.** Press **Test Ping**, then **Save Profile**, then **Connect**.

### Where is my socket file?

| System | Usual path |
| :--- | :--- |
| Debian, Ubuntu | `/var/run/mysqld/mysqld.sock` |
| RHEL, Fedora, CentOS, Rocky | `/var/lib/mysql/mysql.sock` |
| MySQL tarball installs, some Docker images | `/tmp/mysql.sock` |
| macOS (Homebrew) | `/opt/homebrew/var/run/mysql.sock` |
| MariaDB (varies) | `/var/run/mysqld/mysqld.sock` or `/var/lib/mysql/mysql.sock` |

Not sure? Ask the server:
```bash
mysqladmin variables | grep '^| socket'
# or, inside the mysql client:
#   SHOW VARIABLES LIKE 'socket';
```

> 💡 Press **F1** on the login screen at any time for the same guide inside Pheri.

### Something went wrong? Read the message title

| Message you see | What it means | What to do |
| :--- | :--- | :--- |
| **Socket File Not Found** | There is no file at that path. | Check the table above, and make sure MySQL is actually running on **this** machine (`systemctl status mysql`). On Windows, use TCP instead. |
| **Not a Socket File** | The path points at a normal file or a directory. | You may have typed a config file (`my.cnf`) or a directory. Use the full path to the `.sock` file itself. |
| **Socket Permission Denied** | The socket exists but your user may not use it. | Ask your administrator to add your user to the group that owns the socket (often `mysql`), or connect over TCP. |
| **Authentication Failed** (Access denied) | The socket works; the login is wrong. | MySQL treats socket logins as coming from `localhost`, which can have different grants than a network login. Check the User and Password. |

### Using a socket together with an SSH tunnel
You can tick both. When the SSH tunnel is on, the **Socket Path is resolved on the gateway machine**, not on your computer. That is a neat way to reach a database that listens only on its socket on a remote server, without opening any port for it.

### Is it safe?
- **Yes.** The connection never leaves the machine, so there is nothing on the network to intercept. That is also why SSL/TLS is unnecessary here, though Pheri will not stop you combining them.
- **Nothing extra is stored.** Only the socket path is saved in your profile; it is not a secret.
- **Export and import use the same socket** as your main session.

### For admins: what's stored in the profile
```json
{
  "id": "root@unix(/var/run/mysqld/mysqld.sock)",
  "host": "127.0.0.1",
  "port": "3306",
  "user": "root",
  "socket_enabled": true,
  "socket_path": "/var/run/mysqld/mysqld.sock"
}
```
The profile `id` is built from the socket path rather than Host/Port, so a socket profile and a TCP profile for the same user and host do not overwrite each other. Profiles without these fields (older Pheri versions) load with the socket off.

---

## 5. Environment Tags & Read-Only Safeguards

Pheri provides visual and functional safeguards to prevent operational mistakes when working with critical databases:

### Environment Tags
You can designate connections as:
- **`DEV` (Development)**: Default mode. Green/Cyan accents. Relaxed prompts.
- **`STAGING` (Test/Staging)**: Yellow borders and headers indicating pre-production environments.
- **`PROD` (Production)**: High-visibility Red warning headers, bold badge indicators on all panels, and strict confirmation prompts.

### Read-Only Guard Mode
When **Read-Only Mode** is active (either via `-readonly` CLI flag or the checkbox in the connection form):
1. **Query Mutation Interception**: Any SQL statement starting with or containing mutating keywords is blocked:
   - `INSERT`
   - `UPDATE`
   - `DELETE`
   - `DROP`
   - `ALTER`
   - `TRUNCATE`
   - `RENAME`
   - `REPLACE`
2. **Grid Cell Editing Blocked**: The interactive cell editor in the results table is disabled; attempting to edit a cell raises an immediate warning modal.
3. **Database Imports Blocked**: The Import Wizard (`F9` / `:import`) refuses to execute dump scripts, protecting production schemas from being overwritten.
