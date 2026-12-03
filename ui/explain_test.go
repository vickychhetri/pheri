package ui

import (
	"database/sql/driver"
	"errors"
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
