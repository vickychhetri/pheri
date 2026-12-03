package ui

import (
	"database/sql/driver"
	"mysql-tui/dbs"
	"testing"
)

func TestBuildTerminateProcessSQL(t *testing.T) {
	q, args, err := buildTerminateProcessSQL(dbs.EnginePostgres, "12345", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if q != "SELECT pg_catalog.pg_cancel_backend($1)" || len(args) != 1 || args[0] != int64(12345) {
		t.Errorf("pg cancel = (%q, %#v)", q, args)
	}

	qTerm, argsTerm, err := buildTerminateProcessSQL(dbs.EnginePostgres, "12345", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if qTerm != "SELECT pg_catalog.pg_terminate_backend($1)" || len(argsTerm) != 1 || argsTerm[0] != int64(12345) {
		t.Errorf("pg terminate = (%q, %#v)", qTerm, argsTerm)
	}

	qMy, argsMy, err := buildTerminateProcessSQL(dbs.EngineMySQL, "99", false)
	if err != nil || qMy != "KILL 99" || len(argsMy) != 0 {
		t.Errorf("mysql terminate = (%q, %#v, %v)", qMy, argsMy, err)
	}

	if _, _, err := buildTerminateProcessSQL(dbs.EnginePostgres, "not-a-pid", true); err == nil {
		t.Errorf("expected error for invalid PID")
	}
}

func TestLoadProcessListData_Postgres(t *testing.T) {
	saveUIGlobals(t)
	ActiveEngine = dbs.EnginePostgres

	db := newFakeSQLDB(t, fakeQueryResult{
		match: "pg_stat_activity",
		cols:  []string{"pid", "usename", "host", "datname", "command", "time", "state", "query"},
		rows: [][]driver.Value{
			{"101", "postgres", "10.0.0.5", "appdb", "active", "7", "IO:DataFileRead", "SELECT * FROM orders"},
			{"102", "appuser", "local", "appdb", "idle", "0", "", ""},
		},
	})

	items, err := loadProcessListData(db)
	if err != nil {
		t.Fatalf("loadProcessListData failed: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 processes, got %d", len(items))
	}
	if items[0].ID != "101" || !isProcessActive(items[0].Command) || items[0].State != "IO:DataFileRead" {
		t.Errorf("unexpected active process item: %#v", items[0])
	}
	if !isProcessIdle(items[1].Command) || items[1].Host != "local" {
		t.Errorf("unexpected idle process item: %#v", items[1])
	}
}
