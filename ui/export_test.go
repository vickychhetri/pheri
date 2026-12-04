package ui

import (
	"database/sql"
	"database/sql/driver"
	"mysql-tui/dbs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rivo/tview"
)

func TestWriteExportFileAndReadGzippedFile(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "pheri_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	sampleSQL := "CREATE TABLE `test` (`id` INT PRIMARY KEY, `name` VARCHAR(50));\nINSERT INTO `test` VALUES (1, 'antigravity');\n"
	gzPath := filepath.Join(tempDir, "test_dump.sql.gz")

	// Test 1: Write compressed file
	err = writeExportFile(gzPath, []byte(sampleSQL))
	if err != nil {
		t.Fatalf("writeExportFile failed for .sql.gz: %v", err)
	}

	fi, err := os.Stat(gzPath)
	if err != nil {
		t.Fatalf("failed to stat written file: %v", err)
	}
	if fi.Size() == 0 {
		t.Fatalf("written gzipped file size is 0")
	}

	// Test 2: Read gzipped file transparently
	readContent, err := readGzippedFile(gzPath)
	if err != nil {
		t.Fatalf("readGzippedFile failed to read .sql.gz: %v", err)
	}
	if readContent != sampleSQL {
		t.Errorf("read content mismatch. Expected %q, got %q", sampleSQL, readContent)
	}

	// Test 3: Plain text file reading transparently
	plainPath := filepath.Join(tempDir, "test_dump.sql")
	err = os.WriteFile(plainPath, []byte(sampleSQL), 0644)
	if err != nil {
		t.Fatalf("failed to write plain sql file: %v", err)
	}

	plainReadContent, err := readGzippedFile(plainPath)
	if err != nil {
		t.Fatalf("readGzippedFile failed to read plain .sql: %v", err)
	}
	if plainReadContent != sampleSQL {
		t.Errorf("plain read content mismatch. Expected %q, got %q", sampleSQL, plainReadContent)
	}
}

func TestImportReadOnlyFlag(t *testing.T) {
	// Verify ActiveReadOnly state
	ActiveReadOnly = true
	if !ActiveReadOnly {
		t.Errorf("expected ActiveReadOnly to be true")
	}
	ActiveReadOnly = false
}

func TestFormatExportItemLabel(t *testing.T) {
	itemSel := ExportItem{Name: "actor", Type: "TABLE", Selected: true}
	itemUnsel := ExportItem{Name: "actor", Type: "TABLE", Selected: false}

	labelSel := FormatExportItemLabel(itemSel)
	labelUnsel := FormatExportItemLabel(itemUnsel)

	if labelSel == labelUnsel {
		t.Fatalf("expected selected and unselected labels to differ")
	}

	// Verify check indicator presence via tview.Escape or escaped form
	if !strings.Contains(labelSel, tview.Escape("[X]")) {
		t.Errorf("expected labelSel to contain escaped [X], got: %s", labelSel)
	}
	if !strings.Contains(labelUnsel, tview.Escape("[ ]")) {
		t.Errorf("expected labelUnsel to contain escaped [ ], got: %s", labelUnsel)
	}

	// Verify badges
	if !strings.Contains(labelSel, "TABLE") {
		t.Errorf("expected labelSel to contain TABLE badge, got: %s", labelSel)
	}
}

func TestFilterExportItems(t *testing.T) {
	items := []ExportItem{
		{Name: "actor", Type: "TABLE", Selected: true},
		{Name: "actor_info", Type: "VIEW", Selected: true},
		{Name: "film", Type: "TABLE", Selected: true},
		{Name: "film_in_stock", Type: "PROCEDURE", Selected: true},
		{Name: "inventory_held_by_customer", Type: "FUNCTION", Selected: true},
		{Name: "ins_film", Type: "TRIGGER", Selected: true},
	}

	// 1. Empty filter returns all
	all := filterExportItems(items, "")
	if len(all) != len(items) {
		t.Errorf("expected %d items for empty query, got %d", len(items), len(all))
	}

	// 2. Substring filter
	films := filterExportItems(items, "film")
	if len(films) != 3 { // film, film_in_stock, ins_film
		t.Errorf("expected 3 items for 'film', got %d", len(films))
	}

	// 3. Prefix table:
	tables := filterExportItems(items, "table:")
	if len(tables) != 2 {
		t.Errorf("expected 2 tables, got %d", len(tables))
	}

	// 4. Prefix view:
	views := filterExportItems(items, "view:")
	if len(views) != 1 || items[views[0]].Name != "actor_info" {
		t.Errorf("expected 1 view 'actor_info', got %v", views)
	}

	// 5. Prefix proc:
	procs := filterExportItems(items, "proc:film")
	if len(procs) != 1 || items[procs[0]].Name != "film_in_stock" {
		t.Errorf("expected 1 proc 'film_in_stock', got %v", procs)
	}

	// 6. Prefix func:
	funcs := filterExportItems(items, "func:inventory")
	if len(funcs) != 1 {
		t.Errorf("expected 1 function, got %d", len(funcs))
	}

	// 7. Prefix trig:
	trigs := filterExportItems(items, "trig:ins")
	if len(trigs) != 1 {
		t.Errorf("expected 1 trigger, got %d", len(trigs))
	}
}

func TestShowItemSelectorNonCrashing(t *testing.T) {
	app := tview.NewApplication()
	items := []ExportItem{
		{Name: "actor", Type: "TABLE", Selected: true},
		{Name: "actor_info", Type: "VIEW", Selected: false},
	}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("showItemSelector panicked: %v", r)
		}
	}()

	showItemSelector(app, nil, "sakila", items)
}

func TestPostgresExportAndImportHelpers(t *testing.T) {
	// 1. Headers & footers
	pgHdr := dumpScriptHeader(dbs.EnginePostgres, "appdb", "Export Dump")
	if !strings.Contains(pgHdr, "BEGIN;") || strings.Contains(pgHdr, "FOREIGN_KEY_CHECKS") {
		t.Errorf("unexpected Postgres dump header:\n%s", pgHdr)
	}
	if got := dumpScriptFooter(dbs.EnginePostgres); got != "COMMIT;\n" {
		t.Errorf("Postgres footer = %q", got)
	}

	myHdr := dumpScriptHeader(dbs.EngineMySQL, "appdb", "Export Dump")
	if !strings.Contains(myHdr, "SET FOREIGN_KEY_CHECKS=0;") {
		t.Errorf("unexpected MySQL dump header:\n%s", myHdr)
	}

	// 2. Cell literal formatting
	ts := time.Date(2026, 5, 1, 8, 30, 0, 0, time.UTC)
	uuidVal := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	if got := formatExportCellLiteral(dbs.EnginePostgres, true); got != "TRUE" {
		t.Errorf("pg bool = %q, want TRUE", got)
	}
	if got := formatExportCellLiteral(dbs.EngineMySQL, true); got != "1" {
		t.Errorf("mysql bool = %q, want 1", got)
	}
	if got := formatExportCellLiteral(dbs.EnginePostgres, []byte{0x00, 0x01, 0xff}); got != `'\x0001ff'::bytea` {
		t.Errorf("pg binary = %q", got)
	}
	if got := formatExportCellLiteral(dbs.EngineMySQL, []byte{0x00, 0x01, 0xff}); got != "0x0001ff" {
		t.Errorf("mysql binary = %q", got)
	}
	if got := formatExportCellLiteral(dbs.EnginePostgres, "O'Reilly"); got != "'O''Reilly'" {
		t.Errorf("pg string = %q", got)
	}
	if got := formatExportCellLiteral(dbs.EnginePostgres, ts); got != "'2026-05-01 08:30:00'" {
		t.Errorf("pg time = %q", got)
	}
	if got := formatExportCellLiteral(dbs.EnginePostgres, uuidVal); got != "'01020304-0506-0708-090a-0b0c0d0e0f10'" {
		t.Errorf("pg uuid = %q", got)
	}

	// 3. Schema-qualified target & matview filter
	mv := ExportItem{Schema: "analytics", Name: "daily_kpis", Type: "MATVIEW", Selected: true}
	if got := exportObjectTarget(dbs.EnginePostgres, "appdb", mv); got != `"analytics"."daily_kpis"` {
		t.Errorf("exportObjectTarget = %q", got)
	}
	filtered := filterExportItems([]ExportItem{mv, {Schema: "public", Name: "users", Type: "TABLE"}}, "matview:daily")
	if len(filtered) != 1 || filtered[0] != 0 {
		t.Errorf("matview filter mismatch: %v", filtered)
	}

	// 4. Import statement filtering & dollar-quoted split
	if !shouldSkipImportStatement(dbs.EnginePostgres, "SET FOREIGN_KEY_CHECKS=0") {
		t.Errorf("expected MySQL SET FOREIGN_KEY_CHECKS to be skipped on Postgres")
	}
	if !shouldSkipImportStatement(dbs.EnginePostgres, "DELIMITER $$") {
		t.Errorf("expected DELIMITER to be skipped on Postgres")
	}
	if shouldSkipImportStatement(dbs.EnginePostgres, `INSERT INTO "public"."t" VALUES (1)`) {
		t.Errorf("expected Postgres INSERT not to be skipped")
	}
	if shouldSkipImportStatement(dbs.EngineMySQL, "SET FOREIGN_KEY_CHECKS=0") {
		t.Errorf("expected SET FOREIGN_KEY_CHECKS to execute on MySQL")
	}

	stmts := splitSQLStatements("DO $$ BEGIN PERFORM 1; END $$; INSERT INTO \"public\".\"t\" VALUES ('ok');")
	if len(stmts) != 2 || !strings.Contains(stmts[0], "PERFORM 1;") {
		t.Errorf("splitSQLStatements dollar quote mismatch: %#v", stmts)
	}
}

func TestBuildPostgresSequenceResetSQL_EmptyTableSafe(t *testing.T) {
	db := newFakeSQLDB(t, fakeQueryResult{
		match: "pg_get_serial_sequence",
		cols:  []string{"attname", "pg_get_serial_sequence"},
		rows:  [][]driver.Value{{"id", "analytics.events_id_seq"}},
	})
	sqlOut := buildPostgresSequenceResetSQL(db, "analytics", "events")
	want := `SELECT pg_catalog.setval('analytics.events_id_seq', COALESCE((SELECT MAX("id") FROM "analytics"."events"), 1), (SELECT MAX("id") IS NOT NULL FROM "analytics"."events"));`
	if strings.TrimSpace(sqlOut) != want {
		t.Errorf("sequence reset SQL = %q\nwant: %q", strings.TrimSpace(sqlOut), want)
	}
}

type recordExecDriver struct {
	mu    *sync.Mutex
	execs *[]string
}

func (d *recordExecDriver) Open(string) (driver.Conn, error) { return &recordExecConn{d}, nil }

type recordExecConn struct{ d *recordExecDriver }

func (c *recordExecConn) Prepare(q string) (driver.Stmt, error) { return &recordExecStmt{c.d, q}, nil }
func (c *recordExecConn) Close() error                          { return nil }
func (c *recordExecConn) Begin() (driver.Tx, error)             { return nil, nil }

type recordExecStmt struct {
	d *recordExecDriver
	q string
}

func (s *recordExecStmt) Close() error  { return nil }
func (s *recordExecStmt) NumInput() int { return -1 }
func (s *recordExecStmt) Exec([]driver.Value) (driver.Result, error) {
	s.d.mu.Lock()
	*s.d.execs = append(*s.d.execs, s.q)
	s.d.mu.Unlock()
	return driver.RowsAffected(1), nil
}
func (s *recordExecStmt) Query([]driver.Value) (driver.Rows, error) {
	return &fakeSQLRows{}, nil
}

func TestProcessSQLFileStream_AndSessionVars_Postgres(t *testing.T) {
	saveUIGlobals(t)
	ActiveEngine = dbs.EnginePostgres

	var mu sync.Mutex
	var execs []string
	drvName := "record-exec-pg-import"
	sql.Register(drvName, &recordExecDriver{mu: &mu, execs: &execs})
	db, err := sql.Open(drvName, "")
	if err != nil {
		t.Fatalf("failed to open recording db: %v", err)
	}
	defer db.Close()

	// 1. Verify setImportSessionVariables never starts raw BEGIN (prevents 25P02 cascade on Postgres)
	if err := setImportSessionVariables(db); err != nil {
		t.Fatalf("setImportSessionVariables failed: %v", err)
	}
	for _, q := range execs {
		if strings.EqualFold(strings.TrimSpace(q), "BEGIN") {
			t.Fatalf("setImportSessionVariables must not execute raw BEGIN under Postgres")
		}
	}
	execs = nil

	// 2. Write gzipped mixed dump and verify dollar-quoted blocks stay intact while MySQL directives skip
	dump := strings.Join([]string{
		"-- MySQL / mixed directives that must be skipped under Postgres",
		"SET FOREIGN_KEY_CHECKS=0;",
		"/*!40101 SET SQL_MODE='NO_AUTO_VALUE_ON_ZERO' */;",
		"DO $$ BEGIN PERFORM 1; RAISE NOTICE 'hi;'; END $$;",
		"CREATE FUNCTION f() RETURNS int AS $fn$ BEGIN RETURN 42; END; $fn$ LANGUAGE plpgsql;",
		`INSERT INTO "public"."items" VALUES (1, 'O''Reilly');`,
	}, "\n")

	gzPath := filepath.Join(t.TempDir(), "pg_import_test.sql.gz")
	if err := writeExportFile(gzPath, []byte(dump)); err != nil {
		t.Fatalf("writeExportFile failed: %v", err)
	}

	succ, errs, err := processSQLFileStream(gzPath, nil, db, "dump")
	if err != nil {
		t.Fatalf("processSQLFileStream failed: %v", err)
	}
	if errs != 0 || succ != 3 {
		t.Fatalf("expected succ=3 errs=0, got succ=%d errs=%d (execs=%#v)", succ, errs, execs)
	}
	if !strings.Contains(execs[0], "DO $$") || !strings.Contains(execs[1], "$fn$") || !strings.Contains(execs[2], "O''Reilly") {
		t.Errorf("unexpected executed statements: %#v", execs)
	}
}


