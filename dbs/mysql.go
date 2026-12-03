// dbs/mysql.go
package dbs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

// Default connection settings for network safeguards and connection pooling.
const (
	DefaultDialTimeout     = 5 * time.Second
	DefaultReadTimeout     = 60 * time.Second
	DefaultWriteTimeout    = 60 * time.Second
	DefaultMaxOpenConns    = 25
	DefaultMaxIdleConns    = 5
	DefaultConnMaxLifetime = 5 * time.Minute
	DefaultConnMaxIdleTime = 3 * time.Minute
	DefaultCollation       = "utf8mb4_general_ci"
	DefaultPort            = "3306"
	DefaultHost            = "127.0.0.1"
)

// ConnectConfig defines connection parameters, timeouts, and pooling limits.
type ConnectConfig struct {
	Engine          Engine
	User            string
	Pass            string
	Host            string
	Port            string
	Database        string
	DialTimeout     time.Duration
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
	Collation       string
	// Network overrides the driver network ("tcp" by default), e.g. an SSH tunnel network name.
	Network string
	// SocketPath, when set, connects over a Unix domain socket instead of Host:Port.
	// With SSH enabled the path is resolved on the bastion, not locally.
	SocketPath string
	// SSH, when non-nil and Enabled, routes the connection through a bastion host.
	SSH *SSHConfig
	// TLS, when non-nil and not Disable, encrypts the connection.
	TLS *TLSConfig
	// tlsName is the registered driver TLS config name, set by openTLSFor.
	tlsName string
	// sshTunnel holds the opened bastion tunnel so PostgreSQL DialFunc can dial through it.
	sshTunnel *SSHTunnel
}

// DefaultConnectConfig returns a ConnectConfig with safe default timeouts and pool settings.
func DefaultConnectConfig(user, pass, host, port string) ConnectConfig {
	return DefaultConnectConfigForEngine(EngineMySQL, user, pass, host, port)
}

// DefaultConnectConfigForEngine returns a ConnectConfig initialized for the given SQL engine.
func DefaultConnectConfigForEngine(engine Engine, user, pass, host, port string) ConnectConfig {
	eng := ParseEngine(string(engine))
	if strings.TrimSpace(port) == "" {
		port = eng.DefaultPort()
	}
	return ConnectConfig{
		Engine:          eng,
		User:            user,
		Pass:            pass,
		Host:            host,
		Port:            port,
		Database:        eng.DefaultDatabase(),
		DialTimeout:     DefaultDialTimeout,
		ReadTimeout:     DefaultReadTimeout,
		WriteTimeout:    DefaultWriteTimeout,
		MaxOpenConns:    DefaultMaxOpenConns,
		MaxIdleConns:    DefaultMaxIdleConns,
		ConnMaxLifetime: DefaultConnMaxLifetime,
		ConnMaxIdleTime: DefaultConnMaxIdleTime,
		Collation:       DefaultCollation,
	}
}

// BuildDSN constructs a formatted MySQL DSN with timeouts and encoding parameters.
func BuildDSN(cfg ConnectConfig) string {
	mysqlCfg := mysql.NewConfig()
	mysqlCfg.User = cfg.User
	mysqlCfg.Passwd = cfg.Pass
	mysqlCfg.Net = "tcp"

	if socket := NormalizeSocketPath(cfg.SocketPath); socket != "" {
		mysqlCfg.Net = "unix"
		mysqlCfg.Addr = socket
	} else {
		host := cfg.Host
		if host == "" {
			host = DefaultHost
		}
		port := cfg.Port
		if port == "" {
			port = DefaultPort
		}
		mysqlCfg.Addr = net.JoinHostPort(host, port)
	}

	// An SSH tunnel replaces the network but keeps the address, so a socket path is
	// handed to the tunnel dialer and resolved on the bastion.
	if cfg.Network != "" {
		mysqlCfg.Net = cfg.Network
	}
	mysqlCfg.DBName = cfg.Database

	// Timeouts
	if cfg.DialTimeout > 0 {
		mysqlCfg.Timeout = cfg.DialTimeout
	} else {
		mysqlCfg.Timeout = DefaultDialTimeout
	}

	if cfg.ReadTimeout > 0 {
		mysqlCfg.ReadTimeout = cfg.ReadTimeout
	} else {
		mysqlCfg.ReadTimeout = DefaultReadTimeout
	}

	if cfg.WriteTimeout > 0 {
		mysqlCfg.WriteTimeout = cfg.WriteTimeout
	} else {
		mysqlCfg.WriteTimeout = DefaultWriteTimeout
	}

	// Encoding & Time
	if cfg.Collation != "" {
		mysqlCfg.Collation = cfg.Collation
	} else {
		mysqlCfg.Collation = DefaultCollation
	}

	mysqlCfg.ParseTime = true
	mysqlCfg.Loc = time.Local
	mysqlCfg.MultiStatements = true
	mysqlCfg.AllowNativePasswords = true
	if cfg.tlsName != "" {
		mysqlCfg.TLSConfig = cfg.tlsName
	}

	return mysqlCfg.FormatDSN()
}

// ConfigurePoolLimits sets connection pool constraints and lifecycle rotation limits on a *sql.DB instance.
func ConfigurePoolLimits(db *sql.DB, maxOpen, maxIdle int, maxLifetime, maxIdleTime time.Duration) {
	if db == nil {
		return
	}
	if maxOpen <= 0 {
		maxOpen = DefaultMaxOpenConns
	}
	if maxIdle <= 0 {
		maxIdle = DefaultMaxIdleConns
	}
	if maxLifetime <= 0 {
		maxLifetime = DefaultConnMaxLifetime
	}
	if maxIdleTime <= 0 {
		maxIdleTime = DefaultConnMaxIdleTime
	}

	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(maxIdle)
	db.SetConnMaxLifetime(maxLifetime)
	db.SetConnMaxIdleTime(maxIdleTime)
}

// PoolStatsSummary captures real-time driver connection pool telemetry.
type PoolStatsSummary struct {
	MaxOpenConnections int
	OpenConnections    int
	InUse              int
	Idle               int
	WaitCount          int64
	WaitDuration       time.Duration
	MaxLifetimeClosed  int64
	MaxIdleTimeClosed  int64
}

// GetPoolStats extracts structured pool statistics from *sql.DB.
func GetPoolStats(db *sql.DB) PoolStatsSummary {
	if db == nil {
		return PoolStatsSummary{}
	}
	stats := db.Stats()
	return PoolStatsSummary{
		MaxOpenConnections: stats.MaxOpenConnections,
		OpenConnections:    stats.OpenConnections,
		InUse:              stats.InUse,
		Idle:               stats.Idle,
		WaitCount:          stats.WaitCount,
		WaitDuration:       stats.WaitDuration,
		MaxLifetimeClosed:  stats.MaxLifetimeClosed,
		MaxIdleTimeClosed:  stats.MaxIdleTimeClosed,
	}
}

// OpenWithConfig creates a *sql.DB connection pool with configured limits, without executing Ping.
func OpenWithConfig(cfg ConnectConfig) (*sql.DB, error) {
	if ParseEngine(string(cfg.Engine)) == EnginePostgres {
		return openPostgresWithConfig(cfg)
	}
	dsn := BuildDSN(cfg)
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}

	ConfigurePoolLimits(db, cfg.MaxOpenConns, cfg.MaxIdleConns, cfg.ConnMaxLifetime, cfg.ConnMaxIdleTime)

	return db, nil
}

// ConnectWithConfig establishes a database connection pool and pings the server to verify connectivity.
func ConnectWithConfig(cfg ConnectConfig) (*sql.DB, error) {
	db, err := OpenWithConfig(cfg)
	if err != nil {
		return nil, err
	}

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// Connect establishes a connection using safe default timeouts and pool limits.
func Connect(user, pass, host, port string) (*sql.DB, error) {
	cfg := DefaultConnectConfig(user, pass, host, port)
	return ConnectWithConfig(cfg)
}

// ConnResources holds the per-session transport resources. Either field may be nil.
// Close it after the *sql.DB is closed.
type ConnResources struct {
	Tunnel *SSHTunnel
	TLS    *TLSRegistration
}

// Close releases the TLS registration and the tunnel. Safe on nil.
func (r *ConnResources) Close() error {
	if r == nil {
		return nil
	}
	_ = r.TLS.Close()
	return r.Tunnel.Close()
}

// AttachTransport binds an already-open session transport (SSH tunnel and/or TLS registration)
// onto cfg so secondary pools (export/import/DB switching) share the same transport.
func AttachTransport(cfg *ConnectConfig, res *ConnResources) {
	if cfg == nil || res == nil {
		return
	}
	if res.Tunnel != nil {
		cfg.Network = res.Tunnel.Network()
		cfg.sshTunnel = res.Tunnel
	}
	if res.TLS != nil {
		cfg.tlsName = res.TLS.Name()
	}
}

// ConnectWithTunnel opens an SSH tunnel and registers TLS when configured, then connects
// and pings. On failure everything opened is released before returning.
func ConnectWithTunnel(cfg ConnectConfig) (*sql.DB, *ConnResources, error) {
	res, err := openTransport(&cfg)
	if err != nil {
		return nil, nil, err
	}
	db, err := ConnectWithConfig(cfg)
	if err != nil {
		_ = res.Close()
		return nil, nil, err
	}
	return db, res, nil
}

// openTransport opens the SSH tunnel and TLS registration (if configured) for cfg.
func openTransport(cfg *ConnectConfig) (*ConnResources, error) {
	// Only a local socket can be checked here; with SSH the path lives on the bastion.
	if cfg.SocketPath != "" && (cfg.SSH == nil || !cfg.SSH.Enabled) {
		if err := ValidateSocketPath(cfg.SocketPath); err != nil {
			return nil, err
		}
	}

	tunnel, err := openTunnelFor(cfg)
	if err != nil {
		return nil, err
	}
	reg, err := openTLSFor(cfg)
	if err != nil {
		_ = tunnel.Close()
		return nil, err
	}
	return &ConnResources{Tunnel: tunnel, TLS: reg}, nil
}

// openTLSFor registers the configured TLS settings (if any) and points cfg at them.
func openTLSFor(cfg *ConnectConfig) (*TLSRegistration, error) {
	if !cfg.TLS.Enabled() {
		return nil, nil
	}
	// PostgreSQL passes *tls.Config directly on pgx.ConnConfig without a driver registry.
	if ParseEngine(string(cfg.Engine)) == EnginePostgres {
		return nil, nil
	}
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		host = DefaultHost
	}
	reg, err := RegisterTLS(*cfg.TLS, host)
	if err != nil {
		return nil, err
	}
	cfg.tlsName = reg.Name()
	return reg, nil
}

// openTunnelFor opens the configured SSH tunnel (if any) and points cfg.Network at it.
func openTunnelFor(cfg *ConnectConfig) (*SSHTunnel, error) {
	if cfg.SSH == nil || !cfg.SSH.Enabled {
		return nil, nil
	}
	tunnel, err := OpenSSHTunnel(context.Background(), *cfg.SSH, DefaultSSHTimeout)
	if err != nil {
		return nil, err
	}
	cfg.Network = tunnel.Network()
	cfg.sshTunnel = tunnel
	return tunnel, nil
}

// TestConnection checks connectivity, latency, and retrieves server version with a 3-second timeout.
func TestConnection(user, pass, host, port string) (time.Duration, string, error) {
	return TestConnectionWithConfig(DefaultConnectConfig(user, pass, host, port))
}

// TestConnectionWithConfig checks connectivity (through an SSH tunnel if configured),
// latency, and server version. Any tunnel opened for the test is closed before returning.
func TestConnectionWithConfig(cfg ConnectConfig) (time.Duration, string, error) {
	start := time.Now()
	cfg.DialTimeout = 3 * time.Second
	cfg.MaxOpenConns = 1
	cfg.MaxIdleConns = 1

	res, err := openTransport(&cfg)
	if err != nil {
		return 0, "", err
	}
	defer res.Close()

	db, err := OpenWithConfig(cfg)
	if err != nil {
		return 0, "", err
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		return 0, "", err
	}
	latency := time.Since(start)

	var version string
	versionQuery := "SELECT VERSION()"
	if ParseEngine(string(cfg.Engine)) == EnginePostgres {
		versionQuery = "SELECT version()"
	}
	_ = db.QueryRowContext(ctx, versionQuery).Scan(&version)

	return latency, version, nil
}

// ErrorCategory categorizes database connection errors for user presentation.
type ErrorCategory string

const (
	ErrCategoryTimeout      ErrorCategory = "TIMEOUT"
	ErrCategoryRefused      ErrorCategory = "REFUSED"
	ErrCategoryAuth         ErrorCategory = "AUTH"
	ErrCategoryDNS          ErrorCategory = "DNS"
	ErrCategoryDatabase     ErrorCategory = "DATABASE"
	ErrCategoryNetworkOther ErrorCategory = "NETWORK"
	ErrCategorySSH          ErrorCategory = "SSH"
	ErrCategoryTLS          ErrorCategory = "TLS"
	ErrCategorySocket       ErrorCategory = "SOCKET"
	ErrCategoryUnknown      ErrorCategory = "UNKNOWN"
)

// ConnectionErrorInfo contains structured diagnostic details for connection errors.
type ConnectionErrorInfo struct {
	Category ErrorCategory
	Title    string
	Message  string
	Hint     string
	RawErr   error
}

// CategorizeConnectionError inspects a connection error and returns user-friendly diagnostics.
func CategorizeConnectionError(err error) ConnectionErrorInfo {
	if err == nil {
		return ConnectionErrorInfo{}
	}

	info := ConnectionErrorInfo{
		RawErr: err,
	}

	// 0. SSH tunnel (bastion) errors take precedence
	var tunnelErr *SSHTunnelError
	if errors.As(err, &tunnelErr) {
		return categorizeSSHError(tunnelErr, info)
	}
	// The bastion accepted our login but could not open a connection to the database host.
	if strings.Contains(err.Error(), "ssh: rejected") {
		info.Category = ErrCategorySSH
		info.Title = "Database Unreachable From Bastion"
		info.Message = "The SSH gateway is working, but it could not reach the database at the Host / IP and Port you entered."
		info.Hint = "Check the database Host / IP and Port, and that the gateway server is allowed to reach the database (e.g. AWS security group)."
		return info
	}

	var socketErr *SocketError
	if errors.As(err, &socketErr) {
		return categorizeSocketError(socketErr, info)
	}

	if tlsInfo, ok := categorizeTLSError(err, info); ok {
		return tlsInfo
	}

	// 1. Check for typed MySQL driver errors
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) {
		switch mysqlErr.Number {
		case 1045, 1044:
			info.Category = ErrCategoryAuth
			info.Title = "Authentication Failed"
			info.Message = "Access denied for user. Please check your username and password."
			info.Hint = "Verify that the database username exists and the password is correct for this host."
			return info
		case 3159:
			info.Category = ErrCategoryTLS
			info.Title = "Server Requires SSL / TLS"
			info.Message = "This MySQL server only accepts encrypted connections."
			info.Hint = "Set SSL / TLS Mode to Require (or Verify-CA / Verify-Full) and connect again."
			return info
		case 1049:
			info.Category = ErrCategoryDatabase
			info.Title = "Database Not Found"
			info.Message = fmt.Sprintf("The specified database does not exist: %s", mysqlErr.Message)
			info.Hint = "Verify the database name or connect without a specific database selected."
			return info
		default:
			info.Category = ErrCategoryUnknown
			info.Title = fmt.Sprintf("MySQL Server Error (%d)", mysqlErr.Number)
			info.Message = mysqlErr.Message
			info.Hint = "Consult MySQL server logs or check user permissions."
			return info
		}
	}

	// 1b. Check for typed PostgreSQL driver errors
	if pgInfo, ok := categorizePostgresError(err, info); ok {
		return pgInfo
	}

	// 2. Check for typed DNS errors
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		info.Category = ErrCategoryDNS
		info.Title = "DNS Resolution Failed"
		info.Message = fmt.Sprintf("Unable to resolve host: %s", dnsErr.Name)
		info.Hint = "Verify that the hostname is spelled correctly and network DNS is functioning."
		return info
	}

	// 3. Check for timeout errors
	var netErr net.Error
	errLower := strings.ToLower(err.Error())
	if (errors.As(err, &netErr) && netErr.Timeout()) ||
		errors.Is(err, context.DeadlineExceeded) ||
		strings.Contains(errLower, "timeout") ||
		strings.Contains(errLower, "deadline exceeded") {
		info.Category = ErrCategoryTimeout
		info.Title = "Connection Timed Out"
		info.Message = "Connection attempt timed out before the server responded."
		info.Hint = "The host may be offline, unreachable, or blocked by a firewall. Verify host, port, and network route."
		return info
	}

	// 4. Check for connection refused / host actively rejecting
	if strings.Contains(errLower, "refused") ||
		strings.Contains(errLower, "actively refused") ||
		strings.Contains(errLower, "no connection could be made") ||
		strings.Contains(errLower, "connectex") {
		info.Category = ErrCategoryRefused
		info.Title = "Connection Refused"
		info.Message = "The host actively refused or rejected the connection attempt."
		info.Hint = "Verify that the database service is actively running and listening on the specified port."
		return info
	}

	// 5. String-based DNS fallback
	if strings.Contains(errLower, "no such host") || strings.Contains(errLower, "getaddrinfo") {
		info.Category = ErrCategoryDNS
		info.Title = "Host Not Found"
		info.Message = "The specified database host could not be resolved."
		info.Hint = "Check host address spelling and ensure your network DNS is operational."
		return info
	}

	// 6. String-based Auth fallback
	if strings.Contains(errLower, "access denied") || strings.Contains(errLower, "password authentication failed") {
		info.Category = ErrCategoryAuth
		info.Title = "Authentication Failed"
		info.Message = "Authentication rejected by the database server."
		info.Hint = "Verify database username, password, and host access permissions."
		return info
	}

	// 7. Generic fallback
	info.Category = ErrCategoryNetworkOther
	info.Title = "Connection Error"
	info.Message = err.Error()
	info.Hint = "Verify network connectivity and database server status."
	return info
}

// categorizeSSHError maps an SSH tunnel failure to user-facing diagnostics.
func categorizeSSHError(tErr *SSHTunnelError, info ConnectionErrorInfo) ConnectionErrorInfo {
	info.Category = ErrCategorySSH
	switch tErr.Stage {
	case SSHStageAuth:
		info.Title = "SSH Authentication Failed"
		info.Message = "The bastion host rejected the SSH credentials."
		info.Hint = "Check the SSH user, password, private key file, and that the public key is in the bastion's authorized_keys."
	case SSHStageHostKey:
		var mismatch *HostKeyMismatchError
		if errors.As(tErr, &mismatch) {
			info.Title = "SSH Host Key Mismatch"
			info.Message = fmt.Sprintf("The host key for %s has CHANGED since it was first trusted. This may indicate a man-in-the-middle attack.", mismatch.Host)
			info.Hint = fmt.Sprintf("If the bastion was legitimately rebuilt, remove line %d of %s (or run: ssh-keygen -R <host>) and reconnect.", mismatch.Line, mismatch.KnownHostsPath)
		} else {
			info.Title = "SSH Host Key Error"
			info.Message = tErr.Err.Error()
			info.Hint = "Verify that your known_hosts file is readable and writable."
		}
	case SSHStageConfig:
		info.Title = "SSH Configuration Error"
		if strings.Contains(strings.ToLower(tErr.Err.Error()), "private key") {
			info.Title = "SSH Key Error"
		}
		info.Message = tErr.Err.Error()
		info.Hint = "Check the SSH host, user, private key path and passphrase in the connection profile."
	default:
		info.Title = "Bastion Unreachable"
		info.Message = fmt.Sprintf("Could not establish an SSH session with the bastion host: %v", tErr.Err)
		info.Hint = "Verify the SSH host and port, and that the bastion is reachable from this machine (VPN, security groups, firewall)."
	}
	return info
}
