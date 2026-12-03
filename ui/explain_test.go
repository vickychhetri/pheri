package ui

import (
	"database/sql/driver"
	"errors"
	"mysql-tui/dbs"
	"strings"
	"testing"
)

func TestBuildIndexRecommendationText(t *testing.T) {
	t.Run("optimal plan", func(t *testing.T) {
		got := buildIndexRecommendationText([]string{"orders"}, false, false, false, 3, []string{"PRIMARY", "idx_status"})
		for _, want := range []string{"optimal", "PRIMARY, idx_status", "(3 rows)"} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %q in:\n%s", want, got)
			}
		}
		if strings.Contains(got, "CREATE INDEX") {
			t.Errorf("optimal plan must not recommend an index:\n%s", got)
		}
	})

	t.Run("full scan only", func(t *testing.T) {
		got := buildIndexRecommendationText([]string{"orders"}, true, false, false, 1500000, nil)
		if !strings.Contains(got, "Full Table Scan") || !strings.Contains(got, "CREATE INDEX idx_orders_filter ON orders") {
			t.Errorf("expected full-scan advice for orders:\n%s", got)
		}
		if strings.Contains(got, "Filesort") || strings.Contains(got, "Temporary Table") {
			t.Errorf("only the full-scan warning should appear:\n%s", got)
		}
	})

	t.Run("all problems", func(t *testing.T) {
		got := buildIndexRecommendationText([]string{"orders", "items"}, true, true, true, 10, nil)
		for _, want := range []string{"1. ", "Full Table Scan", "2. ", "Filesort", "idx_orders_sort", "3. ", "Temporary Table"} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %q in:\n%s", want, got)
			}
		}
	})

	t.Run("no table names falls back to placeholder", func(t *testing.T) {
		got := buildIndexRecommendationText(nil, false, true, false, 0, nil)
		if !strings.Contains(got, "ON target_table") {
			t.Errorf("expected placeholder table name:\n%s", got)
		}
	})
}

func TestGetExplainQueryOutput(t *testing.T) {
	cols := []string{"EXPLAIN"}
	tests := []struct {
		name   string
		result fakeQueryResult
		want   []string
	}{
		{"rows are printed one value per line", fakeQueryResult{cols: cols, rows: [][]driver.Value{{"-> Table scan on orders"}, {[]byte("-> Filter")}}},
			[]string{"-> Table scan on orders\n", "-> Filter\n"}},
		{"NULL values", fakeQueryResult{cols: []string{"a", "b"}, rows: [][]driver.Value{{nil, "x"}}},
			[]string{"NULL\n", "x\n"}},
		{"no rows", fakeQueryResult{cols: cols}, []string{"No output generated"}},
		{"query error", fakeQueryResult{err: errors.New("syntax error near FROM")}, []string{"[red]Failed to execute query", "syntax error near FROM"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.result.match = "EXPLAIN"
			db := newFakeSQLDB(t, tt.result)
			got := getExplainQueryOutput(db, "EXPLAIN FORMAT=TREE SELECT * FROM orders")
			for _, want := range tt.want {
				if !strings.Contains(got, want) {
					t.Errorf("missing %q in %q", want, got)
				}
			}
		})
	}
}

func TestBuildExplainSubQueries(t *testing.T) {
	p, tr, an, js := buildExplainSubQueries(dbs.EnginePostgres, "SELECT * FROM users")
	if p != "EXPLAIN (FORMAT JSON) SELECT * FROM users" ||
		tr != "EXPLAIN (VERBOSE) SELECT * FROM users" ||
		an != "EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM users" ||
		js != "EXPLAIN (FORMAT JSON) SELECT * FROM users" {
		t.Errorf("Postgres subqueries mismatch: p=%q tr=%q an=%q js=%q", p, tr, an, js)
	}

	mp, mtr, man, mjs := buildExplainSubQueries(dbs.EngineMySQL, "SELECT * FROM users")
	if mp != "EXPLAIN SELECT * FROM users" ||
		mtr != "EXPLAIN FORMAT=TREE SELECT * FROM users" ||
		man != "EXPLAIN ANALYZE SELECT * FROM users" ||
		mjs != "EXPLAIN FORMAT=JSON SELECT * FROM users" {
		t.Errorf("MySQL subqueries mismatch: p=%q tr=%q an=%q js=%q", mp, mtr, man, mjs)
	}
}

func TestParsePostgresExplainJSON(t *testing.T) {
	payload := `[{
		"Plan": {
			"Node Type": "Sort",
			"Startup Cost": 1200.50,
			"Total Cost": 1450.25,
			"Plan Rows": 2500,
			"Sort Method": "external merge",
			"Sort Space Type": "Disk",
			"Temp Written Blocks": 42,
			"Plans": [{
				"Node Type": "Hash Join",
				"Startup Cost": 50.0,
				"Total Cost": 800.0,
				"Plan Rows": 2500,
				"Plans": [
					{
						"Node Type": "Seq Scan",
						"Schema": "public",
						"Relation Name": "orders",
						"Startup Cost": 0.0,
						"Total Cost": 500.0,
						"Plan Rows": 5000,
						"Actual Total Time": 12.34,
						"Actual Rows": 4980
					},
					{
						"Node Type": "Index Scan",
						"Schema": "public",
						"Relation Name": "customers",
						"Index Name": "customers_pkey",
						"Startup Cost": 0.29,
						"Total Cost": 120.0,
						"Plan Rows": 100
					}
				]
			}]
		}
	}]`

	sum, err := parsePostgresExplainJSON(payload)
	if err != nil {
		t.Fatalf("parsePostgresExplainJSON failed: %v", err)
	}
	if len(sum.Rows) != 4 {
		t.Fatalf("expected 4 flattened plan nodes, got %d", len(sum.Rows))
	}
	if !sum.HasLargeSeqScan {
		t.Errorf("expected HasLargeSeqScan to be true for 5000-row Seq Scan")
	}
	if !sum.HasDiskSpill || !sum.HasHighCostSort {
		t.Errorf("expected HasDiskSpill=true and HasHighCostSort=true, got %v / %v", sum.HasDiskSpill, sum.HasHighCostSort)
	}
	if len(sum.UsedIndexes) != 1 || sum.UsedIndexes[0] != "customers_pkey" {
		t.Errorf("UsedIndexes = %v, want [customers_pkey]", sum.UsedIndexes)
	}
	if len(sum.ScannedTables) != 2 || sum.ScannedTables[0] != "public.orders" {
		t.Errorf("ScannedTables = %v", sum.ScannedTables)
	}
	if sum.TotalPlanRows != 5100 {
		t.Errorf("TotalPlanRows = %d, want 5100", sum.TotalPlanRows)
	}
}

