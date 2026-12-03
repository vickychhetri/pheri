package dbs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
)

const DefaultPostgresPort = "5432"

// BuildPostgresConnConfig constructs a pgx.ConnConfig wired with timeouts, SSL/TLS,
// Unix socket, and SSH tunnel dialing without relying on global driver registries.
func BuildPostgresConnConfig(cfg ConnectConfig) (*pgx.ConnConfig, error) {
	pgxCfg, err := pgx.ParseConfig("")
	if err != nil {
		return nil, err
	}

	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		host = DefaultHost
	}

	portStr := strings.TrimSpace(cfg.Port)
	if portStr == "" {
		portStr = DefaultPostgresPort
	}
	portNum, err := strconv.ParseUint(portStr, 10, 16)
	if err != nil || portNum == 0 {
		return nil, fmt.Errorf("invalid PostgreSQL port %q", portStr)
	}

	dbName := strings.TrimSpace(cfg.Database)
	if dbName == "" {
		dbName = EnginePostgres.DefaultDatabase()
	}

	pgxCfg.Host = host
	pgxCfg.Port = uint16(portNum)
	pgxCfg.Database = dbName
	pgxCfg.User = cfg.User
	pgxCfg.Password = cfg.Pass

	if cfg.DialTimeout > 0 {
		pgxCfg.ConnectTimeout = cfg.DialTimeout
	} else {
		pgxCfg.ConnectTimeout = DefaultDialTimeout
	}

	if pgxCfg.RuntimeParams == nil {
		pgxCfg.RuntimeParams = map[string]string{}
	}
	pgxCfg.RuntimeParams["application_name"] = "pheri"

	// Explicitly control SSL/TLS without pgx auto-downgrade fallbacks.
	pgxCfg.Fallbacks = nil
	if cfg.TLS.Enabled() {
		tc, tlsErr := BuildTLSConfig(*cfg.TLS, host)
		if tlsErr != nil {
			return nil, tlsErr
		}
		pgxCfg.TLSConfig = tc
	} else {
		pgxCfg.TLSConfig = nil
	}

	socket := NormalizeSocketPath(cfg.SocketPath)
	if cfg.sshTunnel != nil {
		tunnel := cfg.sshTunnel
		targetAddr := net.JoinHostPort(host, portStr)
		if socket != "" {
			targetAddr = socket
		}
		pgxCfg.DialFunc = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return tunnel.DialContext(ctx, targetAddr)
		}
		// Prevent local DNS lookups for private hosts reachable only from the bastion.
		pgxCfg.LookupFunc = func(ctx context.Context, h string) ([]string, error) {
			return []string{h}, nil
		}
	} else if socket != "" {
		if info, statErr := os.Stat(socket); statErr == nil && info.IsDir() {
			pgxCfg.Host = socket
		} else {
			pgxCfg.Host = socket
			pgxCfg.DialFunc = func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", socket)
			}
		}
	}

	return pgxCfg, nil
}

func openPostgresWithConfig(cfg ConnectConfig) (*sql.DB, error) {
	pgxCfg, err := BuildPostgresConnConfig(cfg)
	if err != nil {
		return nil, err
	}
	db := stdlib.OpenDB(*pgxCfg)
	ConfigurePoolLimits(db, cfg.MaxOpenConns, cfg.MaxIdleConns, cfg.ConnMaxLifetime, cfg.ConnMaxIdleTime)
	return db, nil
}

func categorizePostgresError(err error, info ConnectionErrorInfo) (ConnectionErrorInfo, bool) {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return info, false
	}

	switch pgErr.Code {
	case "28P01", "28000":
		info.Category = ErrCategoryAuth
		info.Title = "Authentication Failed"
		info.Message = "PostgreSQL rejected the username, password, or pg_hba.conf authentication method."
		info.Hint = "Verify the PostgreSQL role name, password, and pg_hba.conf host/SSL rules."
	case "3D000":
		info.Category = ErrCategoryDatabase
		info.Title = "Database Not Found"
		info.Message = fmt.Sprintf("The specified PostgreSQL database does not exist: %s", pgErr.Message)
		info.Hint = "Verify the Database name (default is 'postgres') or create the database first."
	case "53300":
		info.Category = ErrCategoryDatabase
		info.Title = "Too Many Connections"
		info.Message = pgErr.Message
		info.Hint = "PostgreSQL has reached max_connections. Close idle sessions or connect via PgBouncer."
	default:
		info.Category = ErrCategoryUnknown
		info.Title = fmt.Sprintf("PostgreSQL Error (%s)", pgErr.Code)
		info.Message = pgErr.Message
		if pgErr.Hint != "" {
			info.Hint = pgErr.Hint
		} else {
			info.Hint = "Consult PostgreSQL server logs or check role permissions."
		}
	}
	return info, true
}
