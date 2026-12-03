package dbs

import (
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestBuildPostgresConnConfig_DefaultsAndValidation(t *testing.T) {
	cfg := DefaultConnectConfigForEngine(EnginePostgres, "postgres", "secret", "", "")
	pgxCfg, err := BuildPostgresConnConfig(cfg)
	if err != nil {
		t.Fatalf("BuildPostgresConnConfig failed: %v", err)
	}
	if pgxCfg.Host != DefaultHost || pgxCfg.Port != 5432 || pgxCfg.Database != "postgres" || pgxCfg.User != "postgres" {
		t.Errorf("unexpected pgx config: host=%q port=%d db=%q user=%q", pgxCfg.Host, pgxCfg.Port, pgxCfg.Database, pgxCfg.User)
	}
	if pgxCfg.TLSConfig != nil || pgxCfg.Fallbacks != nil {
		t.Errorf("expected nil TLSConfig and Fallbacks when TLS is Disable")
	}

	// Custom DB and TLS Require
	cfg.Host = "pg.internal"
	cfg.Port = "5433"
	cfg.Database = "analytics"
	cfg.TLS = &TLSConfig{Mode: TLSRequire}
	pgxCfg, err = BuildPostgresConnConfig(cfg)
	if err != nil {
		t.Fatalf("BuildPostgresConnConfig with TLS Require failed: %v", err)
	}
	if pgxCfg.Port != 5433 || pgxCfg.Database != "analytics" || pgxCfg.TLSConfig == nil || !pgxCfg.TLSConfig.InsecureSkipVerify {
		t.Errorf("unexpected TLS/custom pgx config: %+v", pgxCfg)
	}

	// Invalid port fails cleanly
	cfg.Port = "notaport"
	if _, err := BuildPostgresConnConfig(cfg); err == nil {
		t.Errorf("expected invalid port error")
	}
}

func TestBuildPostgresConnConfig_SocketAndTunnel(t *testing.T) {
	cfg := DefaultConnectConfigForEngine(EnginePostgres, "pg", "pw", "db.private", "5432")
	cfg.SocketPath = "/var/run/postgresql/.s.PGSQL.5432"
	pgxCfg, err := BuildPostgresConnConfig(cfg)
	if err != nil {
		t.Fatalf("socket BuildPostgresConnConfig failed: %v", err)
	}
	if pgxCfg.DialFunc == nil {
		t.Errorf("expected DialFunc for socket file")
	}

	// SSH tunnel overrides DialFunc and LookupFunc
	cfg.SocketPath = ""
	cfg.sshTunnel = &SSHTunnel{}
	pgxCfg, err = BuildPostgresConnConfig(cfg)
	if err != nil {
		t.Fatalf("tunnel BuildPostgresConnConfig failed: %v", err)
	}
	if pgxCfg.DialFunc == nil || pgxCfg.LookupFunc == nil {
		t.Errorf("expected DialFunc and LookupFunc when sshTunnel is attached")
	}
}

func TestCategorizePostgresErrors(t *testing.T) {
	authInfo := CategorizeConnectionError(&pgconn.PgError{Code: "28P01", Message: "password authentication failed"})
	if authInfo.Category != ErrCategoryAuth || authInfo.Title != "Authentication Failed" {
		t.Errorf("unexpected 28P01 categorization: %+v", authInfo)
	}

	dbInfo := CategorizeConnectionError(&pgconn.PgError{Code: "3D000", Message: `database "missing" does not exist`})
	if dbInfo.Category != ErrCategoryDatabase || dbInfo.Title != "Database Not Found" {
		t.Errorf("unexpected 3D000 categorization: %+v", dbInfo)
	}

	connLimitInfo := CategorizeConnectionError(&pgconn.PgError{Code: "53300", Message: "too many clients already"})
	if connLimitInfo.Category != ErrCategoryDatabase || connLimitInfo.Title != "Too Many Connections" {
		t.Errorf("unexpected 53300 categorization: %+v", connLimitInfo)
	}
}
