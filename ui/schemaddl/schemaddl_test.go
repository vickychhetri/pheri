package schemaddl

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The package must stay free of UI dependencies so the ui package can import it without cycles.
func TestNoUIDependencies(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if strings.Contains(p, "rivo/tview") || strings.Contains(p, "gdamore/tcell") || p == "mysql-tui/ui" {
				t.Errorf("%s imports %s; schemaddl must not depend on the UI", name, p)
			}
		}
	}
}

func TestEscapeString(t *testing.T) {
	cases := map[string]string{
		"":                    "",
		"plain":               "plain",
		`\'`:                  `\\\'`,
		"O'Brien":             `O\'Brien`,
		`say "hi"`:            `say \"hi\"`,
		`C:\path`:             `C:\\path`,
		"line1\nline2\r\n":    `line1\nline2\r\n`,
		"tab\there":           `tab\there`,
		"nul\x00ctrlz\x1a":    `nul\0ctrlz\Z`,
		"backspace\b":         `backspace\b`,
		"'; DROP TABLE x; --": `\'; DROP TABLE x; --`,
		"unicode ✓ é":         "unicode ✓ é",
	}
	for in, want := range cases {
		if got := EscapeString(in); got != want {
			t.Errorf("EscapeString(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMapSQLType(t *testing.T) {
	cases := map[string]string{
		"varchar":   "VARCHAR(1)",
		"VarChar":   "VARCHAR(1)",
		"MediumInt": "INT(11)",
		" int":      "VARCHAR(1)", // not trimmed: falls through to the default
		"BIGINT":    "INT(11)",
		"decimal":   "DECIMAL(10,2)",
		"date":      "DATE",
		"timestamp": "DATETIME",
		"longblob":  "BLOB",
		"json":      "VARCHAR(1)",
		"":          "VARCHAR(1)",
	}
	for in, want := range cases {
		if got := MapSQLType(in); got != want {
			t.Errorf("MapSQLType(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildCreateProcedureSQL(t *testing.T) {
	meta := RoutineMetadata{
		RoutineName:       "add_order",
		Definer:           "app@%",
		SecurityType:      "DEFINER",
		RoutineDefinition: "BEGIN SELECT 1; END",
	}
	got := buildCreateProcedureSQL(meta, []Parameter{
		{Name: "customer_id", Mode: "IN", DataType: "int"},
		{Name: "total", Mode: "", DataType: "decimal(10,2)"},
		{Name: "new_id", Mode: "OUT", DataType: "bigint"},
	}, nil)

	for _, want := range []string{
		"CREATE DEFINER=`app`@`%` PROCEDURE `add_order` (\n",
		"    IN `customer_id` int,\n",
		"    IN `total` decimal(10,2),\n", // empty mode defaults to IN
		"    OUT `new_id` bigint\n)",      // trailing comma removed
		"SQL SECURITY DEFINER\n",
		"BEGIN SELECT 1; END\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}

	// Only the first '@' separates user from host.
	odd := buildCreateProcedureSQL(RoutineMetadata{RoutineName: "p", Definer: "svc@10.0.0.%@x"}, nil, nil)
	if !strings.HasPrefix(odd, "CREATE DEFINER=`svc`@`10.0.0.%@x` PROCEDURE") {
		t.Errorf("unexpected definer split:\n%s", odd)
	}

	noParams := buildCreateProcedureSQL(RoutineMetadata{RoutineName: "p", Definer: "root"}, nil, nil)
	if !strings.HasPrefix(noParams, "CREATE DEFINER=`root`@`` PROCEDURE `p` (\n)\n") {
		t.Errorf("unexpected output without params or definer host:\n%s", noParams)
	}
}

func TestMapPostgresType(t *testing.T) {
	tests := map[string]string{
		"varchar":          "TEXT",
		"int4":             "INTEGER",
		"int8":             "BIGINT",
		"numeric":          "NUMERIC(10,2)",
		"double precision": "DOUBLE PRECISION",
		"bool":             "BOOLEAN",
		"timestamptz":      "TIMESTAMP",
		"bytea":            "BYTEA",
		"uuid":             "UUID",
		"jsonb":            "JSONB",
	}
	for in, want := range tests {
		if got := MapPostgresType(in); got != want {
			t.Errorf("MapPostgresType(%q) = %q, want %q", in, got, want)
		}
	}
}

