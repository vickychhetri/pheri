package ui

import (
	"context"
	"database/sql/driver"
	"mysql-tui/dbs"
	"strings"
	"testing"
	"time"

	"github.com/rivo/tview"
)

func buildGridTable(cols []string, rows [][]string) *tview.Table {
	t := tview.NewTable()
	for c, col := range cols {
		hdr := NewGridCellString(col, col)
		hdr.IsHeader = true
		cell := tview.NewTableCell(" " + col + " ").SetReference(hdr)
		t.SetCell(0, c, cell)
	}
	for r, row := range rows {
		for c, val := range row {
			var gc *GridCell
			if val == "__NULL__" {
				gc = NewGridCellNull(cols[c])
			} else {
				gc = NewGridCellString(cols[c], val)
			}
			t.SetCell(r+1, c, tview.NewTableCell(val).SetReference(gc))
		}
	}
	return t
}

func TestProviderDialectHelpers_PostgresAndMySQL(t *testing.T) {
	saveUIGlobals(t)

	// MySQL defaults
	ActiveEngine = dbs.EngineMySQL
	activeGridSchema = ""
	if got := quoteIdent(`my"tbl`); got != "`my\"tbl`" {
		t.Errorf("MySQL quoteIdent = %q", got)
	}
	if got := activeTableQualifier("sakila", "public"); got != "sakila" {
		t.Errorf("MySQL activeTableQualifier = %q, want sakila", got)
	}
	if got := placeholder(2); got != "?" {
		t.Errorf("MySQL placeholder(2) = %q, want ?", got)
	}
	if got := formatSQLLiteral("a'b\\c"); got != `'a''b\\c'` {
		t.Errorf("MySQL formatSQLLiteral = %q", got)
	}

	// Postgres mode
	ActiveEngine = dbs.EnginePostgres
	activeGridSchema = "analytics"
	if got := quoteIdent(`my"tbl`); got != `"my""tbl"` {
		t.Errorf("Postgres quoteIdent = %q", got)
	}
	if got := activeTableQualifier("mydb", ""); got != "public" {
		t.Errorf("Postgres default activeTableQualifier = %q, want public", got)
	}
	if got := activeTableQualifier("mydb", "analytics"); got != "analytics" {
		t.Errorf("Postgres activeTableQualifier = %q, want analytics", got)
	}
	if got := quoteActiveTable("mydb", "analytics", "events"); got != `"analytics"."events"` {
		t.Errorf("Postgres quoteActiveTable = %q", got)
	}
	if got := placeholder(3); got != "$3" {
		t.Errorf("Postgres placeholder(3) = %q, want $3", got)
	}
	if got := formatSQLLiteral("O'Reilly\\path"); got != `'O''Reilly\path'` {
		t.Errorf("Postgres formatSQLLiteral = %q", got)
	}
}

func TestDBObjectDisplayName(t *testing.T) {
	if got := (DBObject{Name: "users", Type: "TABLE"}).DisplayName(); got != "users" {
		t.Errorf("DisplayName without schema = %q, want users", got)
	}
	if got := (DBObject{Schema: "public", Name: "users", Type: "TABLE"}).DisplayName(); got != "public.users" {
		t.Errorf("DisplayName with schema = %q, want public.users", got)
	}
}

func TestFormatScannedCell(t *testing.T) {
	ts := time.Date(2026, 3, 15, 10, 20, 30, 0, time.UTC)
	tsMicro := time.Date(2026, 3, 15, 10, 20, 30, 123456000, time.UTC)
	uuidBytes := [16]byte{0x12, 0x34, 0x56, 0x78, 0x9a, 0xbc, 0xde, 0xf0, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88}

	tests := []struct {
		name     string
		in       interface{}
		wantVal  string
		wantNull bool
	}{
		{"nil", nil, "", true},
		{"nil byte slice", []byte(nil), "", true},
		{"bytes", []byte("hello"), "hello", false},
		{"empty bytes", []byte(""), "", false},
		{"string", "world", "world", false},
		{"bool true", true, "true", false},
		{"int64", int64(42), "42", false},
		{"time sec", ts, "2026-03-15 10:20:30", false},
		{"time micro", tsMicro, "2026-03-15 10:20:30.123456", false},
		{"uuid 16 bytes", uuidBytes, "12345678-9abc-def0-1122-334455667788", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			val, isNull := formatScannedCell(tc.in)
			if val != tc.wantVal || isNull != tc.wantNull {
				t.Errorf("formatScannedCell(%v) = (%q, %v), want (%q, %v)", tc.in, val, isNull, tc.wantVal, tc.wantNull)
			}
		})
	}
}

func TestBuildBrowseAndSortQueries_Postgres(t *testing.T) {
	saveUIGlobals(t)
	ActiveEngine = dbs.EnginePostgres
	activeGridSchema = "public"

	q := BuildBrowseQuery("appdb", "users", "created_at", SortDesc, 100, 200)
	want := `SELECT * FROM "public"."users" ORDER BY "created_at" DESC LIMIT 100 OFFSET 200`
	if q != want {
		t.Errorf("BuildBrowseQuery = %q, want %q", q, want)
	}

	sorted, ok := ApplySortToSQLQuery(`SELECT id, name FROM "public"."users" WHERE active = true LIMIT 50`, "name", SortAsc)
	if !ok {
		t.Fatalf("expected ApplySortToSQLQuery to succeed")
	}
	wantSorted := `SELECT id, name FROM "public"."users" WHERE active = true ORDER BY "name" ASC LIMIT 50`
	if sorted != wantSorted {
		t.Errorf("ApplySortToSQLQuery = %q, want %q", sorted, wantSorted)
	}
}

func TestBuildParameterizedDeleteQuery_Postgres(t *testing.T) {
	saveUIGlobals(t)
	ActiveEngine = dbs.EnginePostgres
	activeGridSchema = "public"

	tbl := buildGridTable([]string{"id", "email", "deleted_at"}, [][]string{{"7", "a@b.com", "__NULL__"}})

	// With primary key: no LIMIT 1, $1 placeholder
	qPK, argsPK, previewPK, err := BuildParameterizedDeleteQuery("appdb", "users", tbl, 1, []string{"id"})
	if err != nil {
		t.Fatalf("unexpected error with PK: %v", err)
	}
	wantPK := `DELETE FROM "public"."users" WHERE "id" = $1`
	if qPK != wantPK {
		t.Errorf("PK delete query = %q, want %q", qPK, wantPK)
	}
	if len(argsPK) != 1 || argsPK[0] != "7" {
		t.Errorf("PK delete args = %v, want [7]", argsPK)
	}
	if previewPK != `DELETE FROM "public"."users" WHERE "id" = '7'` {
		t.Errorf("PK delete preview = %q", previewPK)
	}

	// Without primary key: uses ctid subquery instead of LIMIT 1
	qNoPK, argsNoPK, _, err := BuildParameterizedDeleteQuery("appdb", "users", tbl, 1, nil)
	if err != nil {
		t.Fatalf("unexpected error without PK: %v", err)
	}
	wantNoPK := `DELETE FROM "public"."users" WHERE ctid = (SELECT ctid FROM "public"."users" WHERE "id" = $1 AND "email" = $2 AND "deleted_at" IS NULL LIMIT 1)`
	if qNoPK != wantNoPK {
		t.Errorf("keyless delete query = %q, want %q", qNoPK, wantNoPK)
	}
	if len(argsNoPK) != 2 || argsNoPK[0] != "7" || argsNoPK[1] != "a@b.com" {
		t.Errorf("keyless delete args = %v", argsNoPK)
	}
}

func TestBuildParameterizedInsertQuery_Postgres(t *testing.T) {
	saveUIGlobals(t)
	ActiveEngine = dbs.EnginePostgres
	activeGridSchema = "billing"

	cols := []TableColumnMeta{
		{Name: "id", DataType: "integer", HasDefault: true, DefaultValue: "nextval('invoices_id_seq'::regclass)"},
		{Name: "ext_id", DataType: "integer", Extra: "IDENTITY"},
		{Name: "amount", DataType: "numeric"},
		{Name: "note", DataType: "text", IsNullable: true},
	}

	if !cols[0].IsAutoGenerated() || !cols[1].IsAutoGenerated() {
		t.Errorf("expected nextval and IDENTITY columns to report IsAutoGenerated() == true")
	}

	vals := map[string]InsertFieldValue{
		"amount": {Text: "99.50"},
		"note":   {IsNull: true},
	}
	q, args, preview, err := BuildParameterizedInsertQuery("appdb", "invoices", cols, vals)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantQ := `INSERT INTO "billing"."invoices" ("amount", "note") VALUES ($1, $2)`
	if q != wantQ {
		t.Errorf("insert query = %q, want %q", q, wantQ)
	}
	if len(args) != 2 || args[0] != "99.50" || args[1] != nil {
		t.Errorf("insert args = %#v", args)
	}
	if !strings.Contains(preview, `VALUES ('99.50', NULL)`) {
		t.Errorf("insert preview = %q", preview)
	}

	// All defaults (0 columns inserted) uses DEFAULT VALUES on Postgres
	colsAutoOnly := []TableColumnMeta{
		{Name: "id", DataType: "integer", HasDefault: true, DefaultValue: "nextval('seq'::regclass)"},
	}
	qDef, argsDef, _, err := BuildParameterizedInsertQuery("appdb", "invoices", colsAutoOnly, map[string]InsertFieldValue{})
	if err != nil {
		t.Fatalf("unexpected error for DEFAULT VALUES: %v", err)
	}
	if qDef != `INSERT INTO "billing"."invoices" DEFAULT VALUES` {
		t.Errorf("default values query = %q", qDef)
	}
	if len(argsDef) != 0 {
		t.Errorf("expected 0 args for DEFAULT VALUES, got %v", argsDef)
	}
}

func TestFormatRowAsSQLInsert_Postgres(t *testing.T) {
	saveUIGlobals(t)
	ActiveEngine = dbs.EnginePostgres
	activeGridSchema = "public"

	data := &RowCopyData{
		Columns:   []string{"id", "title", "deleted_at"},
		DBName:    "appdb",
		TableName: "posts",
		Cells: []*GridCell{
			NewGridCellString("id", "1"),
			NewGridCellString("title", "O'Reilly"),
			NewGridCellNull("deleted_at"),
		},
	}
	got := FormatRowAsSQLInsert(data)
	want := `INSERT INTO "public"."posts" ("id", "title", "deleted_at") VALUES (1, 'O''Reilly', NULL);`
	if got != want {
		t.Errorf("FormatRowAsSQLInsert = %q, want %q", got, want)
	}
}

func TestValidateInsertValue_PostgresNumericTypes(t *testing.T) {
	if err := ValidateInsertValue(TableColumnMeta{Name: "cnt", DataType: "int4", ColumnType: "integer"}, InsertFieldValue{Text: "42"}); err != nil {
		t.Errorf("valid int4 rejected: %v", err)
	}
	if err := ValidateInsertValue(TableColumnMeta{Name: "cnt", DataType: "int8", ColumnType: "bigint"}, InsertFieldValue{Text: "abc"}); err == nil {
		t.Errorf("invalid int8 should fail validation")
	}
	if err := ValidateInsertValue(TableColumnMeta{Name: "ratio", DataType: "double precision", ColumnType: "double precision"}, InsertFieldValue{Text: "3.14"}); err != nil {
		t.Errorf("valid double precision rejected: %v", err)
	}
	if err := ValidateInsertValue(TableColumnMeta{Name: "ratio", DataType: "float8", ColumnType: "double precision"}, InsertFieldValue{ExplicitEmpty: true}); err == nil {
		t.Errorf("empty float8 should fail validation")
	}
}

func TestListSchemasAndObjects_PostgresSQLSafety(t *testing.T) {
	saveUIGlobals(t)
	ActiveEngine = dbs.EnginePostgres

	db := newFakeSQLDB(t,
		fakeQueryResult{
			match: "FROM pg_catalog.pg_namespace",
			cols:  []string{"nspname"},
			rows:  [][]driver.Value{{"public"}, {"analytics"}, {"billing"}},
		},
		fakeQueryResult{
			match: "AS catalog_objects",
			cols:  []string{"schema_name", "obj_name", "obj_type"},
			rows: [][]driver.Value{
				{"public", "users", "TABLE"},
				{"analytics", "mv_daily", "MATVIEW"},
			},
		},
		fakeQueryResult{
			match: "JOIN LATERAL unnest(i.indkey) WITH ORDINALITY",
			cols:  []string{"attname"},
			rows:  [][]driver.Value{{"tenant_id"}, {"id"}},
		},
	)

	schemas, err := listSchemas(context.Background(), db)
	if err != nil {
		t.Fatalf("listSchemas failed: %v", err)
	}
	if len(schemas) != 3 || schemas[0] != "public" || schemas[1] != "analytics" {
		t.Errorf("unexpected schemas: %v", schemas)
	}

	objs, err := listSchemaObjects(context.Background(), db, "appdb")
	if err != nil {
		t.Fatalf("listSchemaObjects failed: %v", err)
	}
	if len(objs) != 2 || objs[0].Schema != "public" || objs[1].Type != "MATVIEW" {
		t.Errorf("unexpected objects: %#v", objs)
	}

	pks, err := fetchPrimaryKeyColumns(context.Background(), db, "appdb", "public", "orders")
	if err != nil {
		t.Fatalf("fetchPrimaryKeyColumns failed: %v", err)
	}
	if len(pks) != 2 || pks[0] != "tenant_id" || pks[1] != "id" {
		t.Errorf("unexpected composite PK order: %v", pks)
	}
}

func TestFetchObjectDDL_MySQLTableAndView(t *testing.T) {
	saveUIGlobals(t)
	ActiveEngine = dbs.EngineMySQL

	db := newFakeSQLDB(t,
		fakeQueryResult{
			match: "SHOW CREATE TABLE",
			cols:  []string{"Table", "Create Table"},
			rows:  [][]driver.Value{{"actor", "CREATE TABLE `actor` (`actor_id` smallint unsigned NOT NULL)"}},
		},
		fakeQueryResult{
			match: "SHOW CREATE VIEW",
			cols:  []string{"View", "Create View", "character_set_client", "collation_connection"},
			rows:  [][]driver.Value{{"actor_info", "CREATE VIEW `actor_info` AS SELECT 1", "utf8mb4", "utf8mb4_0900_ai_ci"}},
		},
	)

	tblDDL, err := fetchObjectDDL(db, "sakila", DBObject{Name: "actor", Type: "TABLE"})
	if err != nil {
		t.Fatalf("fetchObjectDDL TABLE failed: %v", err)
	}
	if !strings.Contains(tblDDL, "CREATE TABLE `actor`") {
		t.Errorf("unexpected table DDL: %q", tblDDL)
	}

	viewDDL, err := fetchObjectDDL(db, "sakila", DBObject{Name: "actor_info", Type: "VIEW"})
	if err != nil {
		t.Fatalf("fetchObjectDDL VIEW failed: %v", err)
	}
	if !strings.Contains(viewDDL, "CREATE VIEW `actor_info`") {
		t.Errorf("unexpected view DDL: %q", viewDDL)
	}
}

func TestApplySortToSQLQuery_PostgresReturningNeverReexecutesMutation(t *testing.T) {
	saveUIGlobals(t)
	ActiveEngine = dbs.EnginePostgres

	for _, mutSQL := range []string{
		`INSERT INTO "public"."users" ("name") VALUES ('Ada') RETURNING id`,
		`UPDATE "public"."users" SET "active" = true WHERE "id" = 1 RETURNING *`,
		`WITH ins AS (SELECT 1) INSERT INTO "public"."t" SELECT * FROM ins RETURNING *`,
	} {
		if rewritten, ok := ApplySortToSQLQuery(mutSQL, "id", SortAsc); ok || rewritten != "" {
			t.Errorf("mutation with RETURNING must sort in-memory (ok=false), got ok=%v sql=%q", ok, rewritten)
		}
	}

	cteSelect, ok := ApplySortToSQLQuery(`WITH active_u AS (SELECT id, name FROM "public"."users" WHERE active) SELECT * FROM active_u LIMIT 25`, "name", SortDesc)
	if !ok || !strings.Contains(cteSelect, `ORDER BY "name" DESC LIMIT 25`) {
		t.Errorf("expected CTE SELECT to rewrite ORDER BY cleanly, got ok=%v sql=%q", ok, cteSelect)
	}
}

func TestPKCache_IsolationAcrossPostgresDatabases(t *testing.T) {
	saveUIGlobals(t)
	ActiveEngine = dbs.EnginePostgres
	activeGridSchema = "public"
	ClearPrimaryKeyCache()

	db1 := newFakeSQLDB(t, fakeQueryResult{
		match: "JOIN LATERAL unnest(i.indkey)",
		cols:  []string{"attname"},
		rows:  [][]driver.Value{{"db1_id"}},
	})
	db2 := newFakeSQLDB(t, fakeQueryResult{
		match: "JOIN LATERAL unnest(i.indkey)",
		cols:  []string{"attname"},
		rows:  [][]driver.Value{{"db2_uuid"}},
	})

	pk1, err := GetPrimaryKeyColumns(db1, "alpha_db", "users")
	if err != nil || len(pk1) != 1 || pk1[0] != "db1_id" {
		t.Fatalf("db1 PK = %v, err=%v", pk1, err)
	}
	pk2, err := GetPrimaryKeyColumns(db2, "beta_db", "users")
	if err != nil || len(pk2) != 1 || pk2[0] != "db2_uuid" {
		t.Fatalf("expected separate PK cache per Postgres database, got %v err=%v", pk2, err)
	}
}




