package schemaddl

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// fakeResult is the canned answer for any query containing match.
type fakeResult struct {
	match string
	cols  []string
	rows  [][]driver.Value
	err   error
}

// fakeDriver is a minimal database/sql driver so the DDL readers can be tested without MySQL.
type fakeDriver struct {
	mu      sync.Mutex
	results []fakeResult
	queries []string
}

var fakeDriverSeq int64

func newFakeDB(t *testing.T, results ...fakeResult) (*sql.DB, *fakeDriver) {
	t.Helper()
	d := &fakeDriver{results: results}
	name := fmt.Sprintf("schemaddl-fake-%d", atomic.AddInt64(&fakeDriverSeq, 1))
	sql.Register(name, d)
	db, err := sql.Open(name, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, d
}

func (d *fakeDriver) Open(string) (driver.Conn, error) { return &fakeConn{d}, nil }

type fakeConn struct{ d *fakeDriver }

func (c *fakeConn) Prepare(q string) (driver.Stmt, error) { return &fakeStmt{c.d, q}, nil }
func (c *fakeConn) Close() error                          { return nil }
func (c *fakeConn) Begin() (driver.Tx, error)             { return nil, errors.New("no transactions") }

type fakeStmt struct {
	d *fakeDriver
	q string
}

func (s *fakeStmt) Close() error  { return nil }
func (s *fakeStmt) NumInput() int { return -1 }
func (s *fakeStmt) Exec([]driver.Value) (driver.Result, error) {
	return nil, errors.New("exec not supported")
}
func (s *fakeStmt) Query([]driver.Value) (driver.Rows, error) {
	s.d.mu.Lock()
	s.d.queries = append(s.d.queries, s.q)
	s.d.mu.Unlock()
	for _, r := range s.d.results {
		if strings.Contains(s.q, r.match) {
			if r.err != nil {
				return nil, r.err
			}
			return &fakeRows{cols: r.cols, rows: r.rows}, nil
		}
	}
	return nil, fmt.Errorf("fake driver: no canned result for %q", s.q)
}

type fakeRows struct {
	cols []string
	rows [][]driver.Value
	i    int
}

func (r *fakeRows) Columns() []string { return r.cols }
func (r *fakeRows) Close() error      { return nil }
func (r *fakeRows) Next(dest []driver.Value) error {
	if r.i >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.i])
	r.i++
	return nil
}

var showCreateCols = []string{"Trigger", "sql_mode", "SQL Original Statement", "character_set_client"}

func TestGetDDL_EdgeCases(t *testing.T) {
	queryErr := errors.New("Error 1142: SHOW command denied")
	tests := []struct {
		name    string
		result  fakeResult
		want    string
		wantErr string
	}{
		{"bytes DDL", fakeResult{cols: showCreateCols, rows: [][]driver.Value{{"t", "", []byte("CREATE TRIGGER t ..."), "utf8mb4"}}}, "CREATE TRIGGER t ...", ""},
		{"string DDL", fakeResult{cols: showCreateCols, rows: [][]driver.Value{{"t", "", "CREATE EVENT e ...", "utf8mb4"}}}, "CREATE EVENT e ...", ""},
		{"non-string DDL", fakeResult{cols: showCreateCols, rows: [][]driver.Value{{"t", "", int64(42), "utf8mb4"}}}, "42", ""},
		{"NULL DDL", fakeResult{cols: showCreateCols, rows: [][]driver.Value{{"t", "", nil, "utf8mb4"}}}, "", ErrNoDDL.Error()},
		{"empty DDL", fakeResult{cols: showCreateCols, rows: [][]driver.Value{{"t", "", "", "utf8mb4"}}}, "", ""},
		{"too few columns", fakeResult{cols: []string{"a", "b"}, rows: [][]driver.Value{{"x", "y"}}}, "", "unexpected result format"},
		{"no rows", fakeResult{cols: showCreateCols}, "", "no result found"},
		{"query error", fakeResult{err: queryErr}, "", "SHOW command denied"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.result.match = "SHOW CREATE"
			db, _ := newFakeDB(t, tt.result)
			got, err := GetDDL(db, "SHOW CREATE TRIGGER `s`.`t`")
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("want error containing %q, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("got %q, %v; want %q", got, err, tt.want)
			}
		})
	}
	if !errors.Is(func() error {
		db, _ := newFakeDB(t, fakeResult{match: "SHOW", cols: showCreateCols, rows: [][]driver.Value{{"t", "", nil, ""}}})
		_, err := GetDDL(db, "SHOW CREATE TRIGGER x")
		return err
	}(), ErrNoDDL) {
		t.Error("NULL DDL must be detectable with errors.Is(err, ErrNoDDL)")
	}
}

func TestGetTriggerAndEventDDL_QuoteIdentifiers(t *testing.T) {
	row := fakeResult{match: "SHOW CREATE", cols: showCreateCols, rows: [][]driver.Value{{"x", "", "DDL", ""}}}
	tests := []struct {
		name      string
		call      func(db *sql.DB) (string, error)
		wantQuery string
	}{
		{"trigger", func(db *sql.DB) (string, error) { return GetTriggerDDL(db, "shop", "trg_orders") },
			"SHOW CREATE TRIGGER `shop`.`trg_orders`"},
		{"event", func(db *sql.DB) (string, error) { return GetEventDDL(db, "shop", "nightly") },
			"SHOW CREATE EVENT `shop`.`nightly`"},
		{"backtick in names", func(db *sql.DB) (string, error) { return GetTriggerDDL(db, "my`db", "we`ird") },
			"SHOW CREATE TRIGGER `my``db`.`we``ird`"},
		{"dots and spaces", func(db *sql.DB) (string, error) { return GetEventDDL(db, "sales db", "a.b") },
			"SHOW CREATE EVENT `sales db`.`a.b`"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, d := newFakeDB(t, row)
			if got, err := tt.call(db); err != nil || got != "DDL" {
				t.Fatalf("got %q, %v", got, err)
			}
			if len(d.queries) != 1 || d.queries[0] != tt.wantQuery {
				t.Errorf("query = %q, want %q", d.queries, tt.wantQuery)
			}
		})
	}
}

var routineCols = []string{"ROUTINE_NAME", "DATA_TYPE", "IS_DETERMINISTIC", "SECURITY_TYPE", "DEFINER", "ROUTINE_DEFINITION"}
var paramCols = []string{"parameter_name", "data_type", "parameter_mode"}

func TestExeQueryToData_EdgeCases(t *testing.T) {
	t.Chdir(t.TempDir()) // util.SaveLog writes query.log to the working directory

	routine := fakeResult{match: "information_schema.routines", cols: routineCols,
		rows: [][]driver.Value{{"add_order", "", "NO", "INVOKER", "app@localhost", "BEGIN END"}}}
	params := fakeResult{match: "information_schema.parameters", cols: paramCols,
		rows: [][]driver.Value{{"cust", "int", "IN"}, {nil, "int", nil}, {"out_id", "bigint", "OUT"}}}
	const routineQuery = "SELECT routine_name FROM information_schema.routines WHERE routine_name = 'add_order'"

	t.Run("procedure with NULL parameter name and mode", func(t *testing.T) {
		db, _ := newFakeDB(t, routine, params)
		got, err := ExeQueryToData(db, "add_order", routineQuery, "shop", "PROCEDURE")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"CREATE DEFINER=`app`@`localhost` PROCEDURE `add_order` (",
			"IN `cust` int,",
			"IN `` int,",
			"OUT `out_id` bigint\n)",
			"SQL SECURITY INVOKER",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %q in:\n%s", want, got)
			}
		}
	})

	t.Run("routine not found", func(t *testing.T) {
		db, _ := newFakeDB(t, fakeResult{match: "information_schema.routines", cols: routineCols})
		if _, err := ExeQueryToData(db, "missing", routineQuery, "shop", "PROCEDURE"); err == nil || err.Error() != "no routine found" {
			t.Fatalf("want 'no routine found', got %v", err)
		}
	})

	t.Run("unsupported routine type", func(t *testing.T) {
		db, _ := newFakeDB(t, routine, params)
		if _, err := ExeQueryToData(db, "add_order", routineQuery, "shop", "EVENT"); err == nil || !strings.Contains(err.Error(), "unsupported routine type") {
			t.Fatalf("want unsupported routine type error, got %v", err)
		}
	})

	t.Run("metadata query fails", func(t *testing.T) {
		db, _ := newFakeDB(t, fakeResult{match: "information_schema.routines", err: errors.New("access denied")})
		if _, err := ExeQueryToData(db, "add_order", routineQuery, "shop", "PROCEDURE"); err == nil || !strings.Contains(err.Error(), "access denied") {
			t.Fatalf("want access denied, got %v", err)
		}
	})

	t.Run("parameter query fails", func(t *testing.T) {
		db, _ := newFakeDB(t, routine, fakeResult{match: "information_schema.parameters", err: errors.New("timeout")})
		if _, err := ExeQueryToData(db, "add_order", routineQuery, "shop", "PROCEDURE"); err == nil || !strings.Contains(err.Error(), "timeout") {
			t.Fatalf("want timeout, got %v", err)
		}
	})
}

func TestGetPostgresViewDDL_ViewVsMatView(t *testing.T) {
	db, _ := newFakeDB(t, fakeResult{
		match: "pg_get_viewdef",
		cols:  []string{"pg_get_viewdef"},
		rows:  [][]driver.Value{{"SELECT id FROM public.orders"}},
	})

	viewDDL, err := GetPostgresViewDDL(db, "analytics", "active_orders", false)
	if err != nil {
		t.Fatalf("GetPostgresViewDDL view failed: %v", err)
	}
	if !strings.HasPrefix(viewDDL, `CREATE OR REPLACE VIEW "analytics"."active_orders" AS`) {
		t.Errorf("unexpected view DDL:\n%s", viewDDL)
	}

	matDDL, err := GetPostgresViewDDL(db, "analytics", "mv_orders", true)
	if err != nil {
		t.Fatalf("GetPostgresViewDDL matview failed: %v", err)
	}
	if !strings.HasPrefix(matDDL, `CREATE MATERIALIZED VIEW "analytics"."mv_orders" AS`) {
		t.Errorf("materialized view must use CREATE MATERIALIZED VIEW without OR REPLACE:\n%s", matDDL)
	}
}

