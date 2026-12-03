// ui/tools_test.go
package ui

import (
	"database/sql/driver"
	"mysql-tui/dbs"
	"strings"
	"testing"

	"github.com/rivo/tview"
)

func TestShowHealthDashboardModal_NilDB(t *testing.T) {
	app := tview.NewApplication()
	// Must not panic on nil db
	showHealthDashboardModal(app, nil)
}

func TestShowHealthDashboardModal_ConfiguredDB(t *testing.T) {
	cfg := dbs.DefaultConnectConfig("root", "test", "127.0.0.1", "3306")
	db, err := dbs.OpenWithConfig(cfg)
	if err != nil {
		t.Fatalf("failed to open db with config: %v", err)
	}
	defer db.Close()

	app := tview.NewApplication()
	// Must initialize table with client pool metrics without panicking
	showHealthDashboardModal(app, db)
}

func TestCollectHealthMetrics_Postgres(t *testing.T) {
	db := newFakeSQLDB(t,
		fakeQueryResult{match: "SELECT COALESCE(version()", cols: []string{"version"}, rows: [][]driver.Value{{"PostgreSQL 16.4"}}},
		fakeQueryResult{match: "pg_postmaster_start_time", cols: []string{"uptime"}, rows: [][]driver.Value{{"3600"}}},
		fakeQueryResult{match: "SHOW max_connections", cols: []string{"max_connections"}, rows: [][]driver.Value{{"200"}}},
		fakeQueryResult{match: "SHOW shared_buffers", cols: []string{"shared_buffers"}, rows: [][]driver.Value{{"256MB"}}},
		fakeQueryResult{match: "pg_stat_database", cols: []string{"tx", "hit", "read", "deadlocks"}, rows: [][]driver.Value{{int64(1500), int64(990), int64(10), int64(0)}}},
		fakeQueryResult{match: "pg_stat_activity", cols: []string{"total", "active", "idle"}, rows: [][]driver.Value{{int64(12), int64(3), int64(9)}}},
	)

	rows, summary := collectHealthMetrics(db, dbs.EnginePostgres)
	if len(rows) < 8 {
		t.Fatalf("expected >=8 metric rows, got %d", len(rows))
	}
	for _, want := range []string{"PostgreSQL 16.4", "12 / 200", "active=3, idle=9", "99.0%"} {
		if !strings.Contains(summary, want) {
			t.Errorf("expected summary to contain %q, got:\n%s", want, summary)
		}
	}
	if len(rows) < 5 || rows[4][2] != "3 active, 9 idle" {
		t.Errorf("unexpected active/idle row: %#v", rows)
	}
}

func TestBuildSchemaDiffReport_Postgres(t *testing.T) {
	saveUIGlobals(t)
	ActiveEngine = dbs.EnginePostgres
	db := newFakeSQLDB(t,
		fakeQueryResult{
			match: "pg_catalog.pg_class",
			cols:  []string{"nspname", "relname", "kind"},
			rows: [][]driver.Value{
				{"public", "orders", "TABLE"},
				{"analytics", "raw_logs", "TABLE"},
			},
		},
		fakeQueryResult{match: "pg_catalog.pg_proc", cols: []string{"nsp", "name", "kind"}, rows: nil},
		fakeQueryResult{match: "pg_catalog.pg_trigger", cols: []string{"nsp", "name"}, rows: nil},
		fakeQueryResult{
			match: "pg_catalog.pg_indexes",
			cols:  []string{"indexname", "indexdef"},
			rows: [][]driver.Value{
				{"orders_pkey", "CREATE UNIQUE INDEX orders_pkey ON public.orders USING btree (id)"},
			},
		},
		fakeQueryResult{
			match: "information_schema.columns",
			cols:  []string{"column_name", "data_type", "udt_name", "is_nullable", "column_default", "is_identity"},
			rows: [][]driver.Value{
				{"id", "integer", "int4", "NO", nil, "YES"},
			},
		},
	)

	report, err := buildSchemaDiffReport(db, dbs.EnginePostgres, "appdb")
	if err != nil {
		t.Fatalf("buildSchemaDiffReport failed: %v", err)
	}
	for _, want := range []string{
		"PostgreSQL",
		"Found [lime::b]2[-] tables",
		"public.orders",
		"analytics.raw_logs",
		"pg_total_relation_size",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("expected report to contain %q, got:\n%s", want, report)
		}
	}
}

