package ui

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// GetLaymanHelpGuide returns the complete, plain-English reference guide for Pheri.
func GetLaymanHelpGuide() string {
	var b strings.Builder

	b.WriteString(" [yellow::b]PHERI DATABASE MANAGER - USER GUIDE & COMMAND REFERENCE[-::-]\n")
	b.WriteString(" [gray]A fast, keyboard-driven MySQL client designed entirely for your terminal.[-::-]\n\n")

	b.WriteString(" [aqua::b]1. CONNECTION & LOGIN SCREEN (SPLIT-PANE WORKSPACE)[-::-]\n")
	b.WriteString("   [white::b]Left Panel (Saved Profiles)[-::-]\n")
	b.WriteString("     Browse and manage your saved database connections with environment badges:\n")
	b.WriteString("     [yellow]↑ / ↓[-]            Highlight saved profile (instantly loads into right form)\n")
	b.WriteString("     [yellow]Enter[-]            Quick connect immediately using highlighted profile\n")
	b.WriteString("     [yellow]n / N[-]            Create clean blank profile (+ New Connection)\n")
	b.WriteString("     [yellow]d / D[-]            Delete selected profile from encrypted storage\n")
	b.WriteString("     [yellow]t / T[-]            Test connection ping and latency in real time\n")
	b.WriteString("     [yellow]Tab / Right[-]      Switch focus to the Connection Details Form\n")
	b.WriteString("   [white::b]Right Panel (Connection Details & Authentication)[-::-]\n")
	b.WriteString("     Configure Host, Port, User, Password, Environment Tag, and Security flags.\n")
	b.WriteString("     [yellow]SSL / TLS Mode[-]   Encrypt the connection to the database (see 1c below)\n")
	b.WriteString("     [yellow]Use Unix Socket[-]  Connect through a local socket file instead of Host/Port (see 1d below)\n")
	b.WriteString("     [yellow]Use SSH Tunnel[-]   Tick this if your database is behind a gateway server (see 1b below)\n")
	b.WriteString("     [yellow]Test Connection[-]  Ping server, measure latency, and verify MySQL version\n")
	b.WriteString("     [yellow]Save Profile[-]     Save credentials with custom name into encrypted storage\n")
	b.WriteString("     [yellow]Shift+Tab[-]        Return focus to the Saved Profiles list\n\n")

	b.WriteString(" [aqua::b]1b. CONNECTING THROUGH A GATEWAY SERVER (SSH TUNNEL)[-::-]\n")
	b.WriteString("   [white]When do I need this?[-]\n")
	b.WriteString("     Some databases (for example Amazon RDS, or a company database) are hidden inside a\n")
	b.WriteString("     private network and cannot be reached from your computer directly. Instead you first\n")
	b.WriteString("     log in to a [yellow]gateway server[-] (also called a [yellow]bastion[-] or [yellow]jump host[-]), and that\n")
	b.WriteString("     server talks to the database for you. Pheri does this for you automatically.\n")
	b.WriteString("     [gray]Your computer  ──SSH──▶  Gateway server  ──▶  Database[-]\n")
	b.WriteString("     [gray]If someone gave you an 'ssh -L ...' command to run before connecting, this replaces it.[-]\n")
	b.WriteString("   [white]Step by step:[-]\n")
	b.WriteString("     [lime]1.[-] Fill [yellow]Host / IP[-], [yellow]Port[-], [yellow]User[-], [yellow]Password[-] with the DATABASE details,\n")
	b.WriteString("        exactly as they were given to you (e.g. mydb.abc123.us-east-1.rds.amazonaws.com, 3306).\n")
	b.WriteString("     [lime]2.[-] Move down and tick [yellow]Use SSH Tunnel (Bastion)[-] (press Space or Enter).\n")
	b.WriteString("        Six new boxes appear below it.\n")
	b.WriteString("     [lime]3.[-] Fill in the GATEWAY details:\n")
	b.WriteString("        [yellow]SSH Host[-]        Gateway server address (e.g. bastion.mycompany.com or 3.120.45.10)\n")
	b.WriteString("        [yellow]SSH Port[-]        Usually 22 - leave it as is unless told otherwise\n")
	b.WriteString("        [yellow]SSH User[-]        Your login name on the gateway (e.g. ec2-user, ubuntu, your name)\n")
	b.WriteString("        [yellow]SSH Password[-]    Fill this ONLY if you log in to the gateway with a password\n")
	b.WriteString("        [yellow]SSH Key File[-]    Fill this ONLY if you were given a key file (.pem / id_rsa / id_ed25519)\n")
	b.WriteString("                        Type the full path, e.g. C:\\Users\\me\\Downloads\\mykey.pem or ~/.ssh/id_ed25519\n")
	b.WriteString("        [yellow]Key Passphrase[-]  Only if your key file is protected by its own password\n")
	b.WriteString("        [gray]You need a password OR a key file (or both) - not necessarily both.[-]\n")
	b.WriteString("     [lime]4.[-] Press [yellow]Test Ping[-] to check it works, then [yellow]Save Profile[-] and [yellow]Connect[-].\n")
	b.WriteString("        Next time just pick the saved profile (marked [yellow]⇄ via ...[-]) and press Enter.\n")
	b.WriteString("   [white]If something goes wrong:[-]\n")
	b.WriteString("     [red]Bastion Unreachable[-]        Wrong SSH Host/Port, or you need VPN / office network first.\n")
	b.WriteString("     [red]SSH Authentication Failed[-]  Wrong SSH User, SSH Password or key file for the gateway.\n")
	b.WriteString("     [red]SSH Key Error[-]              Key file path is wrong, or the key needs a Key Passphrase.\n")
	b.WriteString("     [red]SSH Host Key Mismatch[-]      The gateway's identity changed. STOP and ask your admin -\n")
	b.WriteString("                                this can mean someone is intercepting the connection. If the\n")
	b.WriteString("                                server was simply rebuilt, run: [yellow]ssh-keygen -R <ssh host>[-] and retry.\n")
	b.WriteString("     [red]Database Unreachable From Bastion[-]  Gateway login worked, but it can't reach the DATABASE\n")
	b.WriteString("                                Host/Port from step 1 (or a firewall blocks it).\n")
	b.WriteString("     [red]Authentication Failed[-]      Gateway is fine - the DATABASE User/Password (step 1) is wrong.\n")
	b.WriteString("   [gray]Safety: the first time you connect, the gateway's identity is remembered in ~/.ssh/known_hosts.\n")
	b.WriteString("   SSH passwords and passphrases are saved encrypted, just like database passwords.[-]\n\n")

	b.WriteString(" [aqua::b]1c. ENCRYPTING THE CONNECTION (SSL / TLS)[-::-]\n")
	b.WriteString("   [white]When do I need this?[-]\n")
	b.WriteString("     Normally everything you send to MySQL (including your password and data) travels as\n")
	b.WriteString("     plain text. SSL / TLS scrambles it so nobody on the network can read it. Turn it on\n")
	b.WriteString("     for any database reached over the internet, and whenever your provider says\n")
	b.WriteString("     [yellow]SSL required[-] (Amazon RDS, Azure, Google Cloud SQL, PlanetScale, DigitalOcean...).\n")
	b.WriteString("   [white]Pick a mode (the [yellow]SSL / TLS Mode[white] dropdown):[-]\n")
	b.WriteString("     [lime]Disable[-]      No encryption (the default, same as before).\n")
	b.WriteString("     [lime]Require[-]      Encrypted, but Pheri does not check WHO the server is. Easiest option;\n")
	b.WriteString("                  protects against snooping, not against an impostor server.\n")
	b.WriteString("     [lime]Verify-CA[-]    Encrypted, and the server's certificate must be signed by your CA File.\n")
	b.WriteString("                  The server's name is not checked (useful when connecting by IP address).\n")
	b.WriteString("     [lime]Verify-Full[-]  Encrypted, certificate signed by your CA File AND issued for the exact\n")
	b.WriteString("                  Host / IP you typed. The safest choice - use it when you can.\n")
	b.WriteString("   [white]Step by step:[-]\n")
	b.WriteString("     [lime]1.[-] Fill [yellow]Host / IP[-], [yellow]Port[-], [yellow]User[-], [yellow]Password[-] as usual.\n")
	b.WriteString("     [lime]2.[-] Move to [yellow]SSL / TLS Mode[-], press Enter and choose a mode. For anything other than\n")
	b.WriteString("        Disable, three new boxes appear:\n")
	b.WriteString("        [yellow]CA File[-]      The certificate authority file from your provider (e.g. AWS\n")
	b.WriteString("                     global-bundle.pem). Leave blank to trust your computer's built-in list.\n")
	b.WriteString("        [yellow]Client Cert[-]  ONLY if your admin gave you a personal certificate (client-cert.pem)\n")
	b.WriteString("        [yellow]Client Key[-]   The matching key file (client-key.pem). It must not have a password.\n")
	b.WriteString("        [gray]Paths can be full (C:\\certs\\ca.pem) or start with ~ (~/certs/ca.pem).[-]\n")
	b.WriteString("     [lime]3.[-] Press [yellow]Test Ping[-], then [yellow]Save Profile[-] and [yellow]Connect[-]. The mode and file paths\n")
	b.WriteString("        are saved with the profile. Works together with the SSH tunnel (1b).\n")
	b.WriteString("   [white]If something goes wrong:[-]\n")
	b.WriteString("     [red]Server Requires SSL / TLS[-]          You picked Disable - choose Require or stricter.\n")
	b.WriteString("     [red]Server Does Not Support SSL / TLS[-]  SSL is off on the server - choose Disable or ask your admin.\n")
	b.WriteString("     [red]Untrusted Server Certificate[-]       Set CA File to your provider's CA bundle.\n")
	b.WriteString("     [red]Certificate Hostname Mismatch[-]      Type the host name shown in the certificate, or use Verify-CA.\n")
	b.WriteString("     [red]Server Certificate Expired[-]         The server's certificate is out of date - tell your admin\n")
	b.WriteString("                                         (or check your computer's clock).\n")
	b.WriteString("     [red]CA Certificate Error[-]               The CA File path is wrong or the file is not a certificate.\n")
	b.WriteString("     [red]Client Certificate Error[-]           Client Cert / Key missing, mismatched, or the key has a password.\n")
	b.WriteString("     [red]SSL / TLS Handshake Failed[-]         Often: the server wants a Client Cert and Client Key.\n")
	b.WriteString("   [gray]Export and import use the same encryption as your main connection.[-]\n\n")

	b.WriteString(" [aqua::b]1d. CONNECTING THROUGH A UNIX SOCKET (LOCAL)[-::-]\n")
	b.WriteString("   [white]When do I need this?[-]\n")
	b.WriteString("     When MySQL runs on the SAME machine as Pheri (Linux or macOS), it also listens on a\n")
	b.WriteString("     [yellow]socket file[-] instead of the network. Connecting through it is slightly faster and\n")
	b.WriteString("     keeps working when the server has networking turned off ([yellow]skip-networking[-]).\n")
	b.WriteString("     Use it if you get [red]Connection Refused[-] on 127.0.0.1:3306 but the 'mysql' command\n")
	b.WriteString("     works fine in your terminal, or if your admin gave you a path ending in [yellow].sock[-].\n")
	b.WriteString("     [gray]Note: MySQL on Windows uses 'named pipes', which Pheri cannot use. On Windows connect\n")
	b.WriteString("     over TCP (127.0.0.1) instead.[-]\n")
	b.WriteString("   [white]Step by step:[-]\n")
	b.WriteString("     [lime]1.[-] Fill in [yellow]User[-] and [yellow]Password[-] as usual. [yellow]Host / IP[-] and [yellow]Port[-] are IGNORED.\n")
	b.WriteString("     [lime]2.[-] Tick [yellow]Use Unix Socket (Local)[-] (press Space or Enter). One new box appears.\n")
	b.WriteString("     [lime]3.[-] Type the full path into [yellow]Socket Path[-]. The usual locations are:\n")
	b.WriteString("        [yellow]/var/run/mysqld/mysqld.sock[-]       Debian, Ubuntu\n")
	b.WriteString("        [yellow]/var/lib/mysql/mysql.sock[-]         RHEL, Fedora, CentOS\n")
	b.WriteString("        [yellow]/tmp/mysql.sock[-]                   MySQL tarball installs, some Docker images\n")
	b.WriteString("        [yellow]/opt/homebrew/var/run/mysql.sock[-]  macOS (Homebrew)\n")
	b.WriteString("        [gray]Not sure? Run: mysqladmin variables | grep '^| socket' on the server.[-]\n")
	b.WriteString("     [lime]4.[-] Press [yellow]Test Ping[-], then [yellow]Save Profile[-] and [yellow]Connect[-].\n")
	b.WriteString("   [white]If something goes wrong:[-]\n")
	b.WriteString("     [red]Socket File Not Found[-]      The path is wrong, or the server is not running. Check the\n")
	b.WriteString("                              list above, and that it is the machine running MySQL.\n")
	b.WriteString("     [red]Not a Socket File[-]          The path points at a normal file or folder, not a socket.\n")
	b.WriteString("     [red]Socket Permission Denied[-]   The socket exists but your user cannot use it. Ask your\n")
	b.WriteString("                              admin to add you to the socket's group (often 'mysql').\n")
	b.WriteString("   [gray]Combining with 1b: with the SSH tunnel ticked too, the Socket Path is the socket on the\n")
	b.WriteString("   GATEWAY machine, not on your computer. Export and import use the same socket.[-]\n\n")

	b.WriteString(" [aqua::b]2. UNDERSTANDING THE SCREEN (THE THREE WORKSPACES)[-::-]\n")
	b.WriteString("   [white::b]Left Sidebar[-::-]\n")
	b.WriteString("     Lists all your databases and their objects (tables, views, stored procedures,\n")
	b.WriteString("     functions, and triggers). Browse, filter, or select objects to inspect.\n")
	b.WriteString("   [white::b]Top Panel (SQL Editor)[-::-]\n")
	b.WriteString("     Your workspace to write, edit, and run SQL queries. Features table name\n")
	b.WriteString("     autocomplete, code snippets, and instant query cancellation.\n")
	b.WriteString("   [white::b]Bottom Panel (Results Data Grid)[-::-]\n")
	b.WriteString("     Spreadsheet-like table displaying query results. Supports cell editing, row\n")
	b.WriteString("     pagination, large text / JSON inspection, and selective data export.\n")
	b.WriteString("   [white::b]Bottom Footer Bar[-::-]\n")
	b.WriteString("     Shows active environment ([DEV], [STAGING], [PROD]), live query execution\n")
	b.WriteString("     timer, quick shortcut reminders, and the ':' command launcher.\n\n")

	b.WriteString(" [aqua::b]2. GETTING AROUND (NAVIGATION & WINDOW CONTROLS)[-::-]\n")
	b.WriteString("   [lime::b]Mouse Click[-::-]        Full Mouse Support: Click directly on sidebar objects, editor,\n")
	b.WriteString("                             action buttons ([Run], [Commit], [Rollback]), or cells to focus & select\n")
	b.WriteString("   [lime::b]Tab / Shift+Tab[-::-]    Two-Way Focus Cycling: Forward (Tab) & Backward (Shift+Tab) between\n")
	b.WriteString("                             Sidebar, Query Editor, Action Toolbar Buttons, and Results Grid\n")
	b.WriteString("   [lime::b]Right Arrow[-::-]        Jump directly from Sidebar into the Results Grid\n")
	b.WriteString("   [lime::b]e[-::-]                  Quick jump straight to the SQL Editor from anywhere\n")
	b.WriteString("   [lime::b]F1 / ?[-::-]             Open this Help Guide & Command Reference\n")
	b.WriteString("   [lime::b]: (colon)[-::-]          Open interactive Command Launcher (:command palette)\n")
	b.WriteString("   [lime::b]Ctrl+B[-::-]             Toggle Sidebar (collapse for full-width editor, expand back)\n")
	b.WriteString("   [lime::b]Ctrl+G[-::-]             Toggle SQL Editor Expanded (60% height) / Default size\n")
	b.WriteString("   [lime::b]F11[-::-]                Toggle Fullscreen View (press F11 or Esc to restore)\n")
	b.WriteString("   [lime::b]F12[-::-]                Switch Theme (Nordic, Tokyo, Catppuccin, Slate, Dark, Light, Developer, Hacker, Classic, Gen-Z)\n")
	b.WriteString("   [lime::b]Esc[-::-]                Close any active modal dialog or cancel active query\n\n")

	b.WriteString(" [aqua::b]3. BROWSING & SEARCHING DATABASE OBJECTS (SIDEBAR)[-::-]\n")
	b.WriteString("   [lime::b]Up / Down + Enter[-::-]  Select and switch your active database\n")
	b.WriteString("   [lime::b]Enter on Table[-::-]     Instantly load rows into the Results Grid (auto-cancels prior queries)\n")
	b.WriteString("   [lime::b]Enter on View/Proc[-::-] Load definition (CREATE statement) into the SQL Editor\n")
	b.WriteString("   [lime::b]Filter Search Box[-::-]  Type to search objects by name. Prefix filters supported:\n")
	b.WriteString("     [yellow]table:name[-]     Search tables only (e.g. table:users)\n")
	b.WriteString("     [yellow]view:name[-]      Search views only (e.g. view:order_summary)\n")
	b.WriteString("     [yellow]proc:name[-]      Search stored procedures only (e.g. proc:calculate)\n")
	b.WriteString("     [yellow]func:name[-]      Search functions only (e.g. func:total)\n")
	b.WriteString("     [yellow]trig:name[-]      Search triggers only (e.g. trig:audit_log)\n")
	b.WriteString("     [yellow]db:name[-]        Search database names\n")
	b.WriteString("   [lime::b]F3 / Ctrl+K[-::-]        Table Schema Inspector (view columns, types, keys & indexes)\n")
	b.WriteString("   [lime::b]Ctrl+X[-::-]             Copy Table DDL and INSERT data asynchronously to system clipboard\n\n")

	b.WriteString(" [aqua::b]4. WRITING & RUNNING SQL QUERIES (SQL EDITOR)[-::-]\n")
	b.WriteString("   [lime::b]Line Numbers Margin[-::-]   Synchronized gutter (1 │, 2 │, ...) tracks active line & Ln/Col telemetry\n")
	b.WriteString("   [lime::b]Ctrl+R / Ctrl+Enter[-::-] Execute selected SQL, single query, or multi-statement ';' batch\n")
	b.WriteString("   [lime::b]Alt+Enter[-::-]           Execute only the single SQL statement under cursor\n")
	b.WriteString("   [lime::b]Ctrl+C / Esc[-::-]        Cancel Query: Safely abort running query if stuck or slow\n")
	b.WriteString("   [lime::b]Ctrl+T[-::-]              Table Autocomplete: Search and insert table names at cursor\n")
	b.WriteString("   [lime::b]Ctrl+S[-::-]              SQL Snippets: Insert common SQL clauses (JOIN, WHERE, etc.)\n")
	b.WriteString("   [lime::b]F2 / :autocommit[-::-]    Auto-Commit Toggle: Toggle between Auto-Commit ON and manual transactions\n")
	b.WriteString("   [lime::b]F10 / :commit[-::-]       Commit Transaction: Commit all pending mutations to the database\n")
	b.WriteString("   [lime::b]Shift+F10 / :rollback[-::-] Rollback Transaction: Discard pending mutations and refresh grid\n")
	b.WriteString("   [lime::b]:review / :tx[-::-]       Transaction Review: Inspect audit trail of all pending mutations\n")
	b.WriteString("   [lime::b]Ctrl+H / :history[-::-]   Query History: Search and reload previous queries into editor\n")
	b.WriteString("   [white]How Transactions Work in Pheri (Knowledge Transfer):[-]\n")
	b.WriteString("     [gray]1. Press [lime]F2[-] or click [lime]F2 AutoCommit[-] on the footer to turn Auto-Commit OFF. Status turns to [yellow]TX: READY[-].\n")
	b.WriteString("     [gray]2. Run your UPDATE / DELETE queries or edit cells. Toolbar shows [lime]Commit (N)[-] & [red]Rollback (N)[-].\n")
	b.WriteString("     [gray]3. Type [yellow]:review[-] to see the exact statements and timestamps before committing.\n")
	b.WriteString("     [gray]4. Press [lime]F10[-] to Commit permanently, or [red]Shift+F10[-] to Rollback safely.\n")
	b.WriteString("     [gray]5. If you press or click [lime]F2[-] while having uncommitted mutations, a confirmation dialog lets you Commit & Proceed, Rollback & Discard, or Cancel (Esc) without losing context.[-]\n")
	b.WriteString("   [lime::b]Alt+F / [ Format ] / :format[-::-] Auto-Format SQL with indentation, line breaks & uppercase keywords\n")
	b.WriteString("   [lime::b]:clear / :cls[-::-]       Clear SQL Editor text\n")
	b.WriteString("   [lime::b]Ctrl+C / Ctrl+P[-::-]     Copy selected text (or entire query) / Paste from clipboard\n\n")

	b.WriteString(" [aqua::b]5. VIEWING & EDITING DATA (RESULTS DATA GRID)[-::-]\n")
	b.WriteString("   [lime::b]Arrow Keys[-::-]          Move cell cursor (Up, Down, Left, Right)\n")
	b.WriteString("   [lime::b]s / Header Enter[-::-]    Sort Column: Cycle Unsorted -> ASC (▲) -> DESC (▼) -> Unsorted\n")
	b.WriteString("   [lime::b]f / Ctrl+J[-::-]          Follow Foreign Key (↗): Jump directly to referenced parent row\n")
	b.WriteString("   [lime::b]Backspace[-::-]           Return from Foreign Key jump back to previous table & cell\n")
	b.WriteString("   [lime::b]+ / a[-::-]               Insert New Row: Dynamic column form with NULL/DEFAULT support\n")
	b.WriteString("   [lime::b]d / Delete[-::-]          Delete Selected Row: Confirm and delete via WHERE ... LIMIT 1\n")
	b.WriteString("   [lime::b]Enter (Data Cell)[-::-]   In-Place Cell Editor: Modify cell value and save to database\n")
	b.WriteString("   [lime::b]e / E[-::-]               Jump from Results Grid straight to SQL Query Editor\n")
	b.WriteString("   [lime::b]Ctrl+R[-::-]              Re-execute active SQL query\n")
	b.WriteString("   [lime::b]Ctrl+Shift+C / c / y[-::-] Quick Copy Row (or All Rows [5-8] as JSON, TSV, CSV, SQL INSERT)\n")
	b.WriteString("   [lime::b]Ctrl+A[-::-]              Quick Copy All Visible Rows (JSON Array, TSV, CSV, SQL INSERTs)\n")
	b.WriteString("   [lime::b]v[-::-]                   Cell Content Inspector: View large text or pretty-printed JSON\n")
	b.WriteString("     [gray]Inside Inspector: Press [lime]c[-] to copy content to system clipboard[-]\n")
	b.WriteString("   [lime::b]Ctrl+N[-::-]              Next Page: Load the next 100 rows\n")
	b.WriteString("   [lime::b]Ctrl+P[-::-]              Previous Page: Load the previous 100 rows\n")
	b.WriteString("   [lime::b]Ctrl+E[-::-]              Export Wizard: Save table or query results to CSV, JSON, or SQL\n")
	b.WriteString("   [lime::b][ / ] / Alt+←/→[-::-]     Switch between tabbed result grids & Summary in batch execution\n\n")

	b.WriteString(" [aqua::b]6. DEVOPS & DATABASE HEALTH DIAGNOSTICS (IN PLAIN ENGLISH)[-::-]\n")
	b.WriteString("   [lime::b]F4 / :process / :top[-::-] Live Process Manager & Query Killer\n")
	b.WriteString("     [white]What it does:[-] Like Task Manager for your database. Shows connected clients\n")
	b.WriteString("     and running queries. Select any slow or stuck query and press [yellow]k[-] to kill it.\n")
	b.WriteString("   [lime::b]F5 / :explain[-::-]        Query Execution Plan Analyzer\n")
	b.WriteString("     [white]What it does:[-] Asks MySQL how it will execute your query before running it.\n")
	b.WriteString("     Shows index lookups, row estimates, and execution tree to fix slow queries.\n")
	b.WriteString("   [lime::b]F6 / :health[-::-]         Real-Time Server Health Dashboard\n")
	b.WriteString("     [white]What it does:[-] Live dashboard showing server uptime, Queries Per Second (QPS),\n")
	b.WriteString("     active connections, InnoDB buffer pool hit ratio, and slow query counts.\n")
	b.WriteString("   [lime::b]F7 / :diff[-::-]           Schema Diff & Migration Generator\n")
	b.WriteString("     [white]What it does:[-] Compares two databases (e.g. dev vs production) to detect\n")
	b.WriteString("     missing tables, altered columns, or missing indexes, and writes migration SQL.\n")
	b.WriteString("   [lime::b]Ctrl+D / :er[-::-]       Terminal ER Relationship Diagram\n")
	b.WriteString("     [white]What it does:[-] Renders ASCII/Unicode entity boxes, FK lines (1:1 / N:1),\n")
	b.WriteString("     neighborhood focus (:er <table>), filters, and Mermaid erDiagram clipboard export.\n")
	b.WriteString("   [lime::b]Ctrl+L / :deadlock[-::-] Deadlock & Engine Lock Inspector\n")
	b.WriteString("     [white]What it does:[-] Inspects InnoDB deadlocks & engine stats (MySQL) or live blocking\n")
	b.WriteString("     lock chains, pg_locks matrix, and deadlock counters (PostgreSQL).\n")
	b.WriteString("   [lime::b]Ctrl+Y[-::-]               Direct Full Database Backup (Gzip)\n")
	b.WriteString("     [white]What it does:[-] One-key full database dump. Backs up and compresses all tables,\n")
	b.WriteString("     views, procedures, functions, and triggers into .sql.gz with a live progress log.\n")
	b.WriteString("   [lime::b]Ctrl+W / F8[-::-]          Parallel High-Speed Database Export\n")
	b.WriteString("     [white]What it does:[-] Multi-threaded database exporter that dumps tables concurrently\n")
	b.WriteString("     into a compressed .sql.gz archive for maximum backup speed.\n")
	b.WriteString("   [lime::b]F9 / :import[-::-]         Database Import Wizard\n")
	b.WriteString("     [white]What it does:[-] Restores database dumps (.sql or .sql.gz) with safety checks.\n\n")

	b.WriteString(" [aqua::b]7. FOOTER COMMAND LAUNCHER (:commands)[-::-]\n")
	b.WriteString("   Type [yellow]:[-] anywhere or focus the bottom command bar to run quick commands:\n")
	b.WriteString("   [yellow]:help, :h[-]         Open this comprehensive Help Guide\n")
	b.WriteString("   [yellow]:about, :info[-]     Display version, author, and project information\n")
	b.WriteString("   [yellow]:process, :top[-]    Open Live Process Manager & Query Killer\n")
	b.WriteString("   [yellow]:explain, :plan[-]   Analyze SQL Execution Plan\n")
	b.WriteString("   [yellow]:health, :stats[-]   Open Server Health Dashboard\n")
	b.WriteString("   [yellow]:diff, :migrate[-]   Open Schema Diff & Migration Generator\n")
	b.WriteString("   [yellow]:er, :diagram [t][-] Open ER Relationship Diagram (optional focus table)\n")
	b.WriteString("   [yellow]:deadlock, :locks[-] Open Deadlock & Engine Lock Inspector (Ctrl+L)\n")
	b.WriteString("   [yellow]:history, :hist[-]   Open Searchable Query History\n")
	b.WriteString("   [yellow]:autocommit, :tx[-]  Toggle Auto-Commit Mode (F2)\n")
	b.WriteString("   [yellow]:commit, :c[-]       Commit active transaction (F10)\n")
	b.WriteString("   [yellow]:rollback, :rb[-]    Rollback active transaction (Shift+F10)\n")
	b.WriteString("   [yellow]:review, :audit[-]   Open Transaction Review & Audit Modal\n")
	b.WriteString("   [yellow]:export, :exp[-]     Open Selective Database Export Wizard\n")
	b.WriteString("   [yellow]:import, :imp[-]     Open Database Import Wizard\n")
	b.WriteString("   [yellow]:format, :fmt[-]     Auto-format SQL in Query Editor\n")
	b.WriteString("   [yellow]:clear, :cls[-]      Clear SQL in Query Editor\n")
	b.WriteString("   [yellow]:expand[-]           Toggle SQL Editor Expanded / Default size\n")
	b.WriteString("   [yellow]:fullscreen, :full[-] Toggle SQL Editor Full-Screen mode\n")
	b.WriteString("   [yellow]:default, :compact[-] Restore SQL Editor to default size\n")
	b.WriteString("   [yellow]:theme, :colors[-]   Open Color Theme Picker\n")
	b.WriteString("   [yellow]:disconnect, :connect[-] Return to Connection & Login Screen\n")
	b.WriteString("   [yellow]:quit, :q, :exit[-]  Exit Pheri safely\n")

	return b.String()
}

// ShowComprehensiveHelpModal displays the complete layman help guide in a scrollable, theme-styled modal.
func ShowComprehensiveHelpModal(app *tview.Application) {
	showHelpGuide(app, nil)
}

// showHelpGuide renders the help guide. When onClose is non-nil (e.g. from the login screen,
// where no workspace exists yet) it is used to restore the previous screen and the guide is
// shown without the workspace footer; otherwise the main workspace is restored.
func showHelpGuide(app *tview.Application, onClose func()) {
	view := tview.NewTextView().
		SetDynamicColors(true).
		SetScrollable(true).
		SetWrap(true)
	view.SetBackgroundColor(CurrentTheme.SurfaceBg)
	view.SetTextColor(CurrentTheme.TextPrimary)
	StyleModalBox(view.Box, "Pheri User Guide & Command Reference")

	view.SetText(FormatThemeMarkup(GetLaymanHelpGuide()))

	statusBar := tview.NewTextView().
		SetDynamicColors(true).
		SetTextAlign(tview.AlignCenter).
		SetText(FormatThemeMarkup(" [yellow::b]ESC / ENTER[-::-] Close Guide  [gray]│[-] [aqua::b]↑ / ↓ / PgUp / PgDn[-::-] Scroll Guide  [gray]│[-] [white::b]:help[-::-] command "))
	statusBar.SetBackgroundColor(CurrentTheme.HeaderBg)

	contentFlex := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(view, 0, 1, true).
		AddItem(statusBar, 1, 0, false)

	outerFlex := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(nil, 1, 0, false).
		AddItem(tview.NewFlex().SetDirection(tview.FlexColumn).
			AddItem(nil, 2, 0, false).
			AddItem(contentFlex, 0, 1, true).
			AddItem(nil, 2, 0, false),
			0, 1, true).
		AddItem(nil, 1, 0, false)

	closeModal := func() {
		if onClose != nil {
			onClose()
			return
		}
		restoreWorkspaceView(app, nil)
	}

	view.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
		if e.Key() == tcell.KeyEscape || e.Key() == tcell.KeyEnter {
			closeModal()
			return nil
		}
		return e
	})

	outerFlex.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
		if e.Key() == tcell.KeyEscape || e.Key() == tcell.KeyEnter {
			closeModal()
			return nil
		}
		return e
	})

	if onClose != nil {
		app.SetRoot(outerFlex, true).SetFocus(view)
		return
	}
	app.SetRoot(CreateLayoutWithFooter(app, outerFlex), true).SetFocus(view)
}

// ShowHelpModal is an alias for ShowComprehensiveHelpModal for backwards compatibility.
func ShowHelpModal(app *tview.Application) {
	ShowComprehensiveHelpModal(app)
}
