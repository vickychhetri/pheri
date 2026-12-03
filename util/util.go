package util

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/atotto/clipboard"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

var stripRegex = regexp.MustCompile(`\[[^\]]*\]`)

func StripFormatting(text string) string {
	return stripRegex.ReplaceAllString(text, "")
}

func GetClipboardText() string {
	text, _ := clipboard.ReadAll()
	return text
}

func SetClipboardText(text string) error {
	return clipboard.WriteAll(text)
}

// QuoteIdentifier safely wraps a MySQL identifier (database, table, or column name) in backticks
func QuoteIdentifier(name string) string {
	escaped := strings.ReplaceAll(name, "`", "``")
	return "`" + escaped + "`"
}

// ForeignKeyRef describes a foreign key relationship from a source column to a referenced parent column.
type ForeignKeyRef struct {
	ConstraintName   string
	ColumnName       string
	ReferencedSchema string
	ReferencedTable  string
	ReferencedColumn string
}

// GetTableForeignKeys fetches all foreign key constraints for a table from INFORMATION_SCHEMA.KEY_COLUMN_USAGE.
func GetTableForeignKeys(ctx context.Context, db *sql.DB, dbName, tableName string) (map[string]ForeignKeyRef, error) {
	if db == nil || dbName == "" || tableName == "" {
		return nil, nil
	}

	query := `
		SELECT
			CONSTRAINT_NAME,
			COLUMN_NAME,
			REFERENCED_TABLE_SCHEMA,
			REFERENCED_TABLE_NAME,
			REFERENCED_COLUMN_NAME
		FROM INFORMATION_SCHEMA.KEY_COLUMN_USAGE
		WHERE TABLE_SCHEMA = ?
		  AND TABLE_NAME = ?
		  AND REFERENCED_TABLE_NAME IS NOT NULL
		ORDER BY ORDINAL_POSITION
	`

	rows, err := db.QueryContext(ctx, query, dbName, tableName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	fks := make(map[string]ForeignKeyRef)
	for rows.Next() {
		var ref ForeignKeyRef
		var refSchema, refTable, refCol sql.NullString
		if scanErr := rows.Scan(&ref.ConstraintName, &ref.ColumnName, &refSchema, &refTable, &refCol); scanErr != nil {
			continue
		}
		if !refTable.Valid || !refCol.Valid || refTable.String == "" || refCol.String == "" {
			continue
		}
		ref.ReferencedSchema = refSchema.String
		if ref.ReferencedSchema == "" {
			ref.ReferencedSchema = dbName
		}
		ref.ReferencedTable = refTable.String
		ref.ReferencedColumn = refCol.String
		if _, exists := fks[ref.ColumnName]; !exists {
			fks[ref.ColumnName] = ref
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return fks, nil
}

// FormatSQLValueLiteral safely formats a scalar value for SQL equality predicates.
// Clean integers without leading zeros remain unquoted; strings are escaped and single-quoted.
func FormatSQLValueLiteral(val string) string {
	if val != "" && !(len(val) > 1 && val[0] == '0') && !strings.HasPrefix(val, "-0") {
		if _, err := strconv.ParseInt(val, 10, 64); err == nil {
			return val
		}
	}
	escaped := strings.ReplaceAll(val, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `'`, `''`)
	return "'" + escaped + "'"
}

// BuildForeignKeyTargetQuery constructs a SELECT query targeting the referenced row(s) of a foreign key.
func BuildForeignKeyTargetQuery(ref ForeignKeyRef, val string) string {
	return BuildForeignKeyTargetQueryWithQuote(ref, val, QuoteIdentifier, FormatSQLValueLiteral)
}

// BuildForeignKeyTargetQueryWithQuote builds a dialect-aware FK target query using custom quote/literal functions.
func BuildForeignKeyTargetQueryWithQuote(ref ForeignKeyRef, val string, quoteFn func(string) string, litFn func(string) string) string {
	if quoteFn == nil {
		quoteFn = QuoteIdentifier
	}
	if litFn == nil {
		litFn = FormatSQLValueLiteral
	}
	targetTable := quoteFn(ref.ReferencedTable)
	if ref.ReferencedSchema != "" {
		targetTable = quoteFn(ref.ReferencedSchema) + "." + targetTable
	}
	return fmt.Sprintf("SELECT * FROM %s WHERE %s = %s LIMIT 100",
		targetTable,
		quoteFn(ref.ReferencedColumn),
		litFn(val),
	)
}

func GetFullReturnType(db *sql.DB, objName string, dbName string) (string, error) {
	// First, find out whether it's a FUNCTION or PROCEDURE
	var routineType string
	typeQuery := `
		SELECT routine_type
		FROM information_schema.routines
		WHERE routine_name = ? 
		  AND routine_schema = ?
	`
	err := db.QueryRow(typeQuery, objName, dbName).Scan(&routineType)
	if err != nil {
		return "", fmt.Errorf("error fetching routine type: %v", err)
	}

	var query string
	if routineType == "FUNCTION" {
		// For functions, get return type from routines
		query = `
			SELECT data_type,
			       character_maximum_length,
			       numeric_precision,
			       numeric_scale
			FROM information_schema.routines
			WHERE routine_name = ? 
			  AND routine_schema = ?
		`
	} else if routineType == "PROCEDURE" {
		// For procedures, get OUT parameters
		query = `
			SELECT data_type,
			       character_maximum_length,
			       numeric_precision,
			       numeric_scale
			FROM information_schema.parameters
			WHERE specific_name = ? 
			  AND specific_schema = ?
			  AND parameter_mode = 'OUT'
			ORDER BY ordinal_position
			LIMIT 1
		`
	} else {
		return "", fmt.Errorf("unsupported routine type: %s", routineType)
	}

	rows, err := db.Query(query, objName, dbName)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	var dataType, fullType string
	var charLength sql.NullInt32
	var numPrecision, numScale sql.NullInt32

	if rows.Next() {
		err := rows.Scan(&dataType, &charLength, &numPrecision, &numScale)
		if err != nil {
			return "", err
		}

		// Build the full type
		switch dataType {
		case "varchar", "char":
			if charLength.Valid {
				fullType = fmt.Sprintf("%s(%d)", dataType, charLength.Int32)
			} else {
				fullType = dataType
			}
		case "decimal", "numeric":
			if numPrecision.Valid && numScale.Valid {
				fullType = fmt.Sprintf("%s(%d,%d)", dataType, numPrecision.Int32, numScale.Int32)
			} else {
				fullType = dataType
			}
		default:
			fullType = dataType
		}
	} else {
		return "", fmt.Errorf("no matching return type found")
	}

	return fullType, nil
}

// ANSI color wrapper (tview uses [color]...[-] for inline color)
func HighlightSQLWithANSI(sql string) string {
	sql = regexp.MustCompile(`--.*`).ReplaceAllStringFunc(sql, func(s string) string {
		return `[yellow]` + s + `[-]`
	})

	sql = regexp.MustCompile(`/\*[\s\S]*?\*/`).ReplaceAllStringFunc(sql, func(s string) string {
		return `[yellow]` + s + `[-]`
	})

	sql = regexp.MustCompile(`'[^']*'`).ReplaceAllStringFunc(sql, func(s string) string {
		return `[green]` + s + `[-]`
	})

	keywords := []string{
		"SELECT", "FROM", "WHERE", "INSERT", "UPDATE", "DELETE",
		"JOIN", "AND", "OR", "NOT", "NULL", "IN", "IS", "LIKE",
		"CREATE", "TABLE", "VALUES", "SET", "ORDER", "BY", "GROUP", "HAVING",
	}

	for _, kw := range keywords {
		re := regexp.MustCompile(`(?i)\b` + kw + `\b`)
		sql = re.ReplaceAllStringFunc(sql, func(s string) string {
			return `[cyan]` + s + `[-]`
		})
	}

	return sql
}

// func GetFullReturnType(db *sql.DB, objName string, dbName string) (string, error) {
// 	// Query to fetch the data type and size/precision for the return type
// 	query := `
// 		SELECT c.data_type,
//                c.character_maximum_length,
//                c.numeric_precision,
//                c.numeric_scale
//         FROM information_schema.columns c
//         JOIN information_schema.routines r ON c.table_name = r.routine_name
//         WHERE r.specific_name = ? AND r.routine_schema = ?`
// 	SaveLog(query)
// 	SaveLog(objName)
// 	SaveLog(dbName)

// 	rows, err := db.Query(query, objName, dbName)
// 	if err != nil {
// 		return "", err
// 	}
// 	defer rows.Close()

// 	var dataType, fullType string
// 	var charLength sql.NullInt32
// 	var numPrecision, numScale sql.NullInt32

// 	if rows.Next() {
// 		err := rows.Scan(&dataType, &charLength, &numPrecision, &numScale)
// 		if err != nil {
// 			return "", err
// 		}

// 		// Handle different types based on data_type
// 		switch dataType {
// 		case "varchar", "char":
// 			// For varchar/char, use the character_maximum_length
// 			if charLength.Valid {
// 				fullType = fmt.Sprintf("%s(%d)", dataType, charLength.Int32)
// 			} else {
// 				fullType = dataType // If no length, just return the type
// 			}

// 		case "decimal", "numeric":
// 			// For decimal/numeric, use numeric_precision and numeric_scale
// 			if numPrecision.Valid && numScale.Valid {
// 				fullType = fmt.Sprintf("%s(%d,%d)", dataType, numPrecision.Int32, numScale.Int32)
// 			} else {
// 				fullType = dataType // Default case if precision/scale is not available
// 			}

// 		case "int", "bigint", "smallint", "mediumint":
// 			// For integer types, return the type without size
// 			fullType = dataType

// 		case "datetime", "timestamp":
// 			// For datetime types, return just the type
// 			fullType = dataType

// 		default:
// 			// For other types, return just the data type
// 			fullType = dataType
// 		}

// 	} else {
// 		return "", fmt.Errorf("no matching function found")
// 	}

// 	return fullType, nil
// }

func SaveLog(message string) {
	f, err := os.OpenFile("query.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0666)
	if err != nil {
		log.Println("Error opening log file:", err)
		return
	}
	defer f.Close()

	logger := log.New(f, "", log.LstdFlags)
	logger.Println(message)
}

func SetFocusWithBorder(app *tview.Application, primitive tview.Primitive) {
	if app == nil || primitive == nil {
		return
	}
	val := reflect.ValueOf(primitive)
	if val.Kind() == reflect.Ptr && val.IsNil() {
		return
	}

	// Try to set green border if the primitive supports it
	if borderable, ok := primitive.(interface {
		SetBorder(bool) tview.Primitive
		SetBorderColor(tcell.Color) tview.Primitive
	}); ok {
		borderable.SetBorder(true)
		borderable.SetBorderColor(tcell.ColorGreen)
	}

	app.SetFocus(primitive)
}
