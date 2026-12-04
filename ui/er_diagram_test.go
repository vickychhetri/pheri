package ui

import (
	"context"
	"database/sql/driver"
	"errors"
	"mysql-tui/dbs"
	"strings"
	"testing"

	"github.com/rivo/tview"
)

func TestFetchERGraphData_MySQL(t *testing.T) {
	prevEngine := ActiveEngine
	t.Cleanup(func() { ActiveEngine = prevEngine })
	ActiveEngine = dbs.EngineMySQL

	db := newFakeSQLDB(t,
		fakeQueryResult{
			match: "INFORMATION_SCHEMA.COLUMNS c",
			cols:  []string{"TABLE_NAME", "COLUMN_NAME", "COLUMN_TYPE", "IS_NULLABLE", "COLUMN_KEY"},
			rows: [][]driver.Value{
				{"audit_logs", "id", "bigint", "NO", "PRI"},
				{"audit_logs", "payload", "text", "YES", ""},
				{"order_items", "order_id", "bigint", "NO", "PRI"},
				{"order_items", "line_no", "int", "NO", "PRI"},
				{"orders", "id", "bigint", "NO", "PRI"},
				{"orders", "user_id", "bigint", "NO", "MUL"},
				{"user_profiles", "user_id", "bigint", "NO", "PRI"},
				{"user_profiles", "bio", "varchar(255)", "YES", ""},
				{"users", "id", "bigint", "NO", "PRI"},
				{"users", "email", "varchar(255)", "NO", "UNI"},
			},
		},
		fakeQueryResult{
			match: "INFORMATION_SCHEMA.STATISTICS",
			cols:  []string{"TABLE_NAME", "COLUMN_NAME"},
			rows: [][]driver.Value{
				{"audit_logs", "id"},
				{"orders", "id"},
				{"user_profiles", "user_id"},
				{"users", "id"},
				{"users", "email"},
			},
		},
		fakeQueryResult{
			match: "INFORMATION_SCHEMA.KEY_COLUMN_USAGE",
			cols:  []string{"CONSTRAINT_NAME", "TABLE_NAME", "COLUMN_NAME", "REFERENCED_TABLE_SCHEMA", "REFERENCED_TABLE_NAME", "REFERENCED_COLUMN_NAME"},
			rows: [][]driver.Value{
				{"fk_orders_user", "orders", "user_id", "shop", "users", "id"},
				{"fk_profile_user", "user_profiles", "user_id", "shop", "users", "id"},
				{"fk_composite_item", "order_items", "order_id", "shop", "orders", "id"},
				{"fk_composite_item", "order_items", "line_no", "other_db", "line_defs", "seq"},
			},
		},
	)

	graph, err := fetchERGraphData(context.Background(), db, "shop", "")
	if err != nil {
		t.Fatalf("fetchERGraphData failed: %v", err)
	}
	if graph.Engine != dbs.EngineMySQL || graph.Database != "shop" {
		t.Fatalf("unexpected graph metadata: %+v", graph)
	}
	if len(graph.Relations) != 4 {
		t.Fatalf("expected 4 relations, got %d", len(graph.Relations))
	}

	findRel := func(fromTbl, fromCol string) ERRelation {
		for _, r := range graph.Relations {
			if r.FromTable == fromTbl && r.FromColumn == fromCol {
				return r
			}
		}
		t.Fatalf("missing relation %s.%s", fromTbl, fromCol)
		return ERRelation{}
	}

	if r := findRel("user_profiles", "user_id"); r.Cardinality != "1:1" {
		t.Fatalf("expected 1:1 cardinality for user_profiles.user_id, got %s", r.Cardinality)
	}
	if r := findRel("orders", "user_id"); r.Cardinality != "N:1" {
		t.Fatalf("expected N:1 cardinality for orders.user_id, got %s", r.Cardinality)
	}
	if r := findRel("order_items", "order_id"); r.Cardinality != "N:1" {
		t.Fatalf("expected composite FK edge to remain N:1, got %s", r.Cardinality)
	}
	if r := findRel("order_items", "line_no"); r.ToSchema != "other_db" || r.ToQualified() != "other_db.line_defs" {
		t.Fatalf("expected cross-db schema qualification other_db.line_defs, got %q", r.ToQualified())
	}
}

func TestFetchERGraphData_Postgres(t *testing.T) {
	prevEngine := ActiveEngine
	t.Cleanup(func() { ActiveEngine = prevEngine })
	ActiveEngine = dbs.EnginePostgres

	db := newFakeSQLDB(t,
		fakeQueryResult{
			match: "pg_catalog.pg_class c",
			cols:  []string{"nspname", "relname", "attname", "format_type", "is_nullable", "is_pk", "is_single_unique"},
			rows: [][]driver.Value{
				{"public", "users", "id", "bigint", false, true, true},
				{"public", "users", "email", "text", false, false, true},
				{"billing", "invoices", "id", "bigint", false, true, true},
				{"billing", "invoices", "user_id", "bigint", false, false, false},
				{"billing", "profiles", "user_id", "bigint", false, true, true},
			},
		},
		fakeQueryResult{
			match: "pg_catalog.pg_constraint con",
			cols:  []string{"conname", "src_ns", "src_cls", "src_att", "ref_ns", "ref_cls", "ref_att", "confdeltype", "confupdtype"},
			rows: [][]driver.Value{
				{"invoices_user_fk", "billing", "invoices", "user_id", "public", "users", "id", "c", "r"},
				{"profiles_user_fk", "billing", "profiles", "user_id", "public", "users", "id", "n", "a"},
			},
		},
	)

	graph, err := fetchERGraphData(context.Background(), db, "appdb", "billing")
	if err != nil {
		t.Fatalf("postgres fetchERGraphData failed: %v", err)
	}
	if graph.Engine != dbs.EnginePostgres || graph.SchemaFilter != "billing" {
		t.Fatalf("unexpected graph metadata: %+v", graph)
	}
	if len(graph.Tables) != 3 {
		t.Fatalf("expected 3 tables, got %d", len(graph.Tables))
	}
	if len(graph.Relations) != 2 {
		t.Fatalf("expected 2 relations, got %d", len(graph.Relations))
	}
	if r := graph.Relations[0]; r.OnDelete != "CASCADE" || r.OnUpdate != "RESTRICT" || r.Cardinality != "N:1" {
		t.Fatalf("unexpected postgres FK details: %+v", r)
	}
	if r := graph.Relations[1]; r.OnDelete != "SET NULL" || r.OnUpdate != "" || r.Cardinality != "1:1" {
		t.Fatalf("unexpected 1:1 postgres FK details: %+v", r)
	}
}

func TestFetchERGraphData_ErrorsAndNil(t *testing.T) {
	if _, err := fetchERGraphData(context.Background(), nil, "shop", ""); err == nil {
		t.Fatal("expected error for nil database connection")
	}

	prevEngine := ActiveEngine
	t.Cleanup(func() { ActiveEngine = prevEngine })
	ActiveEngine = dbs.EngineMySQL

	db := newFakeSQLDB(t, fakeQueryResult{
		match: "INFORMATION_SCHEMA.COLUMNS c",
		err:   errors.New("catalog unavailable"),
	})
	if _, err := fetchERGraphData(context.Background(), db, "shop", ""); err == nil || !strings.Contains(err.Error(), "catalog unavailable") {
		t.Fatalf("expected catalog error propagation, got: %v", err)
	}
}

func TestRenderERDiagram_ModesAndFilters(t *testing.T) {
	graph := buildERGraph(dbs.EnginePostgres, "appdb", "",
		[]erRawColumn{
			{Schema: "public", Table: "users", Name: "id", DataType: "bigint", IsPK: true, IsSingleUnique: true},
			{Schema: "public", Table: "users", Name: "email", DataType: "text", IsSingleUnique: true},
			{Schema: "public", Table: "users", Name: "note", DataType: "text", IsNullable: true},
			{Schema: "public", Table: "orders", Name: "id", DataType: "bigint", IsPK: true, IsSingleUnique: true},
			{Schema: "public", Table: "orders", Name: "user_id", DataType: "bigint"},
			{Schema: "public", Table: "profiles", Name: "user_id", DataType: "bigint", IsPK: true, IsSingleUnique: true},
			{Schema: "public", Table: "categories", Name: "id", DataType: "int", IsPK: true, IsSingleUnique: true},
			{Schema: "public", Table: "categories", Name: "parent_id", DataType: "int", IsNullable: true},
			{Schema: "public", Table: "audit_logs", Name: "id", DataType: "bigint", IsPK: true, IsSingleUnique: true},
		},
		[]erRawFK{
			{ConstraintName: "fk_orders_user", FromSchema: "public", FromTable: "orders", FromColumn: "user_id", ToSchema: "public", ToTable: "users", ToColumn: "id", OnDelete: "CASCADE"},
			{ConstraintName: "fk_profiles_user", FromSchema: "public", FromTable: "profiles", FromColumn: "user_id", ToSchema: "public", ToTable: "users", ToColumn: "id"},
			{ConstraintName: "fk_categories_self", FromSchema: "public", FromTable: "categories", FromColumn: "parent_id", ToSchema: "public", ToTable: "categories", ToColumn: "id"},
		},
	)

	unicodeOut := RenderERDiagram(graph, ERRenderOptions{ShowOrphans: true})
	for _, want := range []string{"┌", "──[1]─────<[N]──", "──[1]──────[1]──", "[PK  ]", "[FK  ]", "[PKFK]", "public.audit_logs", "public.categories.parent_id", "[ON DELETE CASCADE]"} {
		if !strings.Contains(unicodeOut, want) {
			t.Fatalf("unicode diagram missing %q:\n%s", want, unicodeOut)
		}
	}

	asciiOut := RenderERDiagram(graph, ERRenderOptions{ASCII: true, ShowOrphans: false, CompactColumns: true})
	for _, want := range []string{"+---", "--[1]-----<[N]--", "--[1]------[1]--", "email"} {
		if !strings.Contains(asciiOut, want) {
			t.Fatalf("ascii diagram missing %q:\n%s", want, asciiOut)
		}
	}
	if strings.Contains(asciiOut, "audit_logs") {
		t.Fatalf("expected ShowOrphans=false to omit audit_logs:\n%s", asciiOut)
	}
	if strings.Contains(asciiOut, "note ") {
		t.Fatalf("expected CompactColumns=true to omit plain column 'note':\n%s", asciiOut)
	}

	focusOut := RenderERDiagram(graph, ERRenderOptions{FocusTable: "orders", ShowOrphans: true})
	if !strings.Contains(focusOut, "public.orders") || !strings.Contains(focusOut, "public.users") {
		t.Fatalf("focus view missing orders/users neighborhood:\n%s", focusOut)
	}
	if strings.Contains(focusOut, "public.categories") || strings.Contains(focusOut, "public.audit_logs") {
		t.Fatalf("focus view leaked unrelated tables:\n%s", focusOut)
	}

	filterOut := RenderERDiagram(graph, ERRenderOptions{FilterText: "audit"})
	if !strings.Contains(filterOut, "public.audit_logs") || strings.Contains(filterOut, "public.categories") {
		t.Fatalf("filter output mismatch:\n%s", filterOut)
	}

	colorOut := RenderERDiagram(graph, ERRenderOptions{Colorize: true, ShowOrphans: true})
	if !strings.Contains(colorOut, tview.Escape("[PK  ]")) {
		t.Fatalf("expected tview-escaped [PK  ] badge when Colorize=true:\n%s", colorOut)
	}

	emptyGraph := buildERGraph(dbs.EngineMySQL, "empty_db", "", nil, nil)
	if emptyOut := RenderERDiagram(emptyGraph, ERRenderOptions{}); !strings.Contains(emptyOut, "No base tables found in this scope.") {
		t.Fatalf("unexpected empty graph message: %s", emptyOut)
	}

	noFKGraph := buildERGraph(dbs.EngineMySQL, "flat_db", "", []erRawColumn{
		{Table: "notes", Name: "id", DataType: "int", IsPK: true, IsSingleUnique: true},
	}, nil)
	if noFKOut := RenderERDiagram(noFKGraph, ERRenderOptions{ShowOrphans: true}); !strings.Contains(noFKOut, "(No foreign key relationships in current view)") || !strings.Contains(noFKOut, "notes") {
		t.Fatalf("unexpected no-FK graph render:\n%s", noFKOut)
	}
}

func TestRenderERMermaid(t *testing.T) {
	graph := buildERGraph(dbs.EnginePostgres, "appdb", "billing",
		[]erRawColumn{
			{Schema: "billing", Table: "users", Name: "id", DataType: "bigint", IsPK: true, IsSingleUnique: true},
			{Schema: "billing", Table: "users", Name: "email", DataType: "varchar(120)", IsSingleUnique: true},
			{Schema: "billing", Table: "users", Name: "bio", DataType: "text"},
			{Schema: "billing", Table: "orders", Name: "id", DataType: "bigint", IsPK: true, IsSingleUnique: true},
			{Schema: "billing", Table: "orders", Name: "user_id", DataType: "bigint"},
			{Schema: "billing", Table: "profiles", Name: "user_id", DataType: "bigint", IsPK: true, IsSingleUnique: true},
		},
		[]erRawFK{
			{ConstraintName: "fk_orders_user", FromSchema: "billing", FromTable: "orders", FromColumn: "user_id", ToSchema: "billing", ToTable: "users", ToColumn: "id"},
			{ConstraintName: "fk_profiles_user", FromSchema: "billing", FromTable: "profiles", FromColumn: "user_id", ToSchema: "billing", ToTable: "users", ToColumn: "id"},
		},
	)

	mermaid := RenderERMermaid(graph, ERRenderOptions{CompactColumns: true, ShowOrphans: true})
	for _, want := range []string{
		"erDiagram",
		`billing_users ||--o{ billing_orders : "user_id -> id"`,
		`billing_users ||--|| billing_profiles : "user_id -> id"`,
		"bigint id PK",
		"bigint user_id FK",
	} {
		if !strings.Contains(mermaid, want) {
			t.Fatalf("mermaid output missing %q:\n%s", want, mermaid)
		}
	}
	if strings.Contains(mermaid, "text bio") {
		t.Fatalf("expected CompactColumns=true to exclude non-key column 'bio':\n%s", mermaid)
	}
}

func TestShowERDiagramModalAndCommands(t *testing.T) {
	prevDB := activeGridDB
	prevName := activeGridDBName
	prevFooter := footerBar
	t.Cleanup(func() {
		activeGridDB = prevDB
		activeGridDBName = prevName
		footerBar = prevFooter
	})

	footerBar = tview.NewTextView()
	activeGridDB = nil
	activeGridDBName = ""

	showERDiagramModal(nil, nil, "", "")
	if got := footerBar.GetText(true); !strings.Contains(got, "No active database selected for ER diagram") {
		t.Fatalf("expected footer warning for nil DB, got %q", got)
	}

	for _, cmd := range []string{"er", "diagram orders", "erd"} {
		footerBar.SetText("")
		handleGlobalCommand(nil, cmd)
		if got := footerBar.GetText(true); !strings.Contains(got, "No active database selected for ER diagram") {
			t.Fatalf("command %q did not hit ER handler cleanly; footer=%q", cmd, got)
		}
	}
}
