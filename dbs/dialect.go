package dbs

import (
	"fmt"
	"strconv"
	"strings"
)

// Engine identifies a supported SQL database backend.
type Engine string

const (
	EngineMySQL    Engine = "mysql"
	EnginePostgres Engine = "postgres"
)

// Engines lists all supported database engines in UI display order.
var Engines = []Engine{EngineMySQL, EnginePostgres}

// ParseEngine normalizes user/profile engine text to a supported Engine.
// Empty or unrecognized values default to EngineMySQL for backward compatibility.
func ParseEngine(s string) Engine {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "postgres", "postgresql", "pg":
		return EnginePostgres
	case "mysql", "":
		return EngineMySQL
	default:
		return EngineMySQL
	}
}

// DisplayName returns the human-readable product name for UI headers and dropdowns.
func (e Engine) DisplayName() string {
	switch ParseEngine(string(e)) {
	case EnginePostgres:
		return "PostgreSQL"
	default:
		return "MySQL"
	}
}

// Badge returns a short bracket-free label used in saved profile lists.
func (e Engine) Badge() string {
	switch ParseEngine(string(e)) {
	case EnginePostgres:
		return "PG"
	default:
		return "MY"
	}
}

// DefaultPort returns the standard TCP port for the engine.
func (e Engine) DefaultPort() string {
	switch ParseEngine(string(e)) {
	case EnginePostgres:
		return "5432"
	default:
		return "3306"
	}
}

// DefaultUser returns the conventional administrative username for the engine.
func (e Engine) DefaultUser() string {
	switch ParseEngine(string(e)) {
	case EnginePostgres:
		return "postgres"
	default:
		return "root"
	}
}

// DefaultDatabase returns the initial database name used when connecting without an explicit target.
func (e Engine) DefaultDatabase() string {
	switch ParseEngine(string(e)) {
	case EnginePostgres:
		return "postgres"
	default:
		return ""
	}
}

// QuoteIdentifier safely quotes an identifier (database, schema, table, or column) for this engine.
func (e Engine) QuoteIdentifier(name string) string {
	if ParseEngine(string(e)) == EnginePostgres {
		return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
	}
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

// QuoteQualified formats an optional schema/database qualifier and object name.
func (e Engine) QuoteQualified(qualifier, name string) string {
	if qualifier == "" {
		return e.QuoteIdentifier(name)
	}
	return e.QuoteIdentifier(qualifier) + "." + e.QuoteIdentifier(name)
}

// Placeholder returns the positional parameter placeholder (1-based) for prepared queries.
func (e Engine) Placeholder(pos int) string {
	if ParseEngine(string(e)) == EnginePostgres {
		if pos < 1 {
			pos = 1
		}
		return fmt.Sprintf("$%d", pos)
	}
	return "?"
}

// FormatStringLiteral formats a scalar value as an inline SQL literal for preview/export scripts.
// Clean integers without leading zeros remain unquoted.
func (e Engine) FormatStringLiteral(val string) string {
	if val != "" && !(len(val) > 1 && val[0] == '0') && !strings.HasPrefix(val, "-0") {
		if _, err := strconv.ParseInt(val, 10, 64); err == nil {
			return val
		}
	}
	if ParseEngine(string(e)) == EnginePostgres {
		return "'" + strings.ReplaceAll(val, `'`, `''`) + "'"
	}
	escaped := strings.ReplaceAll(val, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `'`, `''`)
	return "'" + escaped + "'"
}

// SupportsLimitInDML reports whether the engine allows LIMIT on UPDATE/DELETE statements directly.
func (e Engine) SupportsLimitInDML() bool {
	return ParseEngine(string(e)) != EnginePostgres
}
