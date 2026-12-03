package ui

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeQueryResult is the canned answer for any query containing match.
type fakeQueryResult struct {
	match string
	cols  []string
	rows  [][]driver.Value
	err   error
}

// fakeSQLDriver is a minimal database/sql driver so UI helpers that read from a *sql.DB
// can be tested without MySQL.
type fakeSQLDriver struct{ results []fakeQueryResult }

var fakeSQLDriverSeq int64

func newFakeSQLDB(t *testing.T, results ...fakeQueryResult) *sql.DB {
	t.Helper()
	name := fmt.Sprintf("ui-fake-%d", atomic.AddInt64(&fakeSQLDriverSeq, 1))
	sql.Register(name, &fakeSQLDriver{results: results})
	db, err := sql.Open(name, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func (d *fakeSQLDriver) Open(string) (driver.Conn, error) { return &fakeSQLConn{d}, nil }

type fakeSQLConn struct{ d *fakeSQLDriver }

func (c *fakeSQLConn) Prepare(q string) (driver.Stmt, error) { return &fakeSQLStmt{c.d, q}, nil }
func (c *fakeSQLConn) Close() error                          { return nil }
func (c *fakeSQLConn) Begin() (driver.Tx, error)             { return nil, errors.New("no transactions") }

type fakeSQLStmt struct {
	d *fakeSQLDriver
	q string
}

func (s *fakeSQLStmt) Close() error  { return nil }
func (s *fakeSQLStmt) NumInput() int { return -1 }
func (s *fakeSQLStmt) Exec([]driver.Value) (driver.Result, error) {
	return nil, errors.New("exec not supported")
}
func (s *fakeSQLStmt) Query([]driver.Value) (driver.Rows, error) {
	for _, r := range s.d.results {
		if strings.Contains(s.q, r.match) {
			if r.err != nil {
				return nil, r.err
			}
			return &fakeSQLRows{cols: r.cols, rows: r.rows}, nil
		}
	}
	return nil, fmt.Errorf("fake driver: no canned result for %q", s.q)
}

type fakeSQLRows struct {
	cols []string
	rows [][]driver.Value
	i    int
}

func (r *fakeSQLRows) Columns() []string { return r.cols }
func (r *fakeSQLRows) Close() error      { return nil }
func (r *fakeSQLRows) Next(dest []driver.Value) error {
	if r.i >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.i])
	r.i++
	return nil
}
