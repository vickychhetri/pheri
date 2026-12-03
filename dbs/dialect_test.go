package dbs

import "testing"

func TestParseEngineAndDefaults(t *testing.T) {
	if got := ParseEngine(""); got != EngineMySQL {
		t.Errorf("empty engine = %q, want mysql", got)
	}
	if got := ParseEngine("PostgreSQL"); got != EnginePostgres {
		t.Errorf("PostgreSQL = %q, want postgres", got)
	}
	if got := ParseEngine("pg"); got != EnginePostgres {
		t.Errorf("pg = %q, want postgres", got)
	}

	if EngineMySQL.DefaultPort() != "3306" || EnginePostgres.DefaultPort() != "5432" {
		t.Errorf("unexpected default ports: mysql=%s pg=%s", EngineMySQL.DefaultPort(), EnginePostgres.DefaultPort())
	}
	if EngineMySQL.DefaultUser() != "root" || EnginePostgres.DefaultUser() != "postgres" {
		t.Errorf("unexpected default users: mysql=%s pg=%s", EngineMySQL.DefaultUser(), EnginePostgres.DefaultUser())
	}
	if EngineMySQL.DefaultDatabase() != "" || EnginePostgres.DefaultDatabase() != "postgres" {
		t.Errorf("unexpected default databases: mysql=%q pg=%q", EngineMySQL.DefaultDatabase(), EnginePostgres.DefaultDatabase())
	}
	if !EngineMySQL.SupportsLimitInDML() || EnginePostgres.SupportsLimitInDML() {
		t.Errorf("unexpected SupportsLimitInDML values")
	}
}

func TestDialectQuotingPlaceholdersAndLiterals(t *testing.T) {
	if got := EngineMySQL.QuoteIdentifier("a`b"); got != "`a``b`" {
		t.Errorf("MySQL QuoteIdentifier = %q", got)
	}
	if got := EnginePostgres.QuoteIdentifier(`a"b`); got != `"a""b"` {
		t.Errorf("Postgres QuoteIdentifier = %q", got)
	}
	if got := EnginePostgres.QuoteQualified("public", "users"); got != `"public"."users"` {
		t.Errorf("Postgres QuoteQualified = %q", got)
	}

	if EngineMySQL.Placeholder(1) != "?" || EngineMySQL.Placeholder(3) != "?" {
		t.Errorf("MySQL placeholders should always be ?")
	}
	if EnginePostgres.Placeholder(1) != "$1" || EnginePostgres.Placeholder(3) != "$3" {
		t.Errorf("Postgres placeholders should be $1, $3")
	}

	// Postgres literal escaping does not double backslashes under standard_conforming_strings.
	if got := EnginePostgres.FormatStringLiteral(`C:\tmp\o'reilly`); got != `'C:\tmp\o''reilly'` {
		t.Errorf("Postgres FormatStringLiteral = %q", got)
	}
	if got := EngineMySQL.FormatStringLiteral(`C:\tmp\o'reilly`); got != `'C:\\tmp\\o''reilly'` {
		t.Errorf("MySQL FormatStringLiteral = %q", got)
	}
	if got := EnginePostgres.FormatStringLiteral("42"); got != "42" {
		t.Errorf("numeric literal = %q", got)
	}
}
