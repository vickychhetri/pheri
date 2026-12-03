// Package schemaddl reads table, view, routine, trigger and event DDL from MySQL
// and builds CREATE statements. It has no UI dependencies.
package schemaddl

import (
	"database/sql"
	"errors"
	"fmt"
	"mysql-tui/util"
	"strings"
)

type RoutineMetadata struct {
	Definer           string
	RoutineName       string
	ReturnType        string
	RoutineDefinition string
	IsDeterministic   string
	SecurityType      string
}

type Parameter struct {
	Name     string
	DataType string
	Mode     string
}

func ExeQueryToData(db *sql.DB, objName string, query string, dbName string, routineType string) (string, error) {
	// Execute the query to fetch routine metadata
	rows, err := db.Query(query)
	if err != nil {
		util.SaveLog("1.) Error executing query: " + err.Error())
		return "", err
	}
	defer rows.Close()

	var metadata RoutineMetadata
	var params []Parameter

	// Fetch routine metadata from information_schema.routines
	if rows.Next() {
		err := rows.Scan(
			&metadata.RoutineName,
			&metadata.ReturnType,
			&metadata.IsDeterministic,
			&metadata.SecurityType,
			&metadata.Definer,
			&metadata.RoutineDefinition,
		)
		if err != nil {
			util.SaveLog("2.) Error executing query: " + err.Error())
			return "", err
		}
	} else {
		util.SaveLog("3.) No routine found")
		return "", fmt.Errorf("no routine found")
	}

	// Fetch parameters from information_schema.parameters
	paramsQuery := `
			SELECT 
				parameter_name, 
				CONCAT(
					data_type,
					CASE 
						WHEN data_type IN ('char', 'varchar', 'binary', 'varbinary') 
							THEN CONCAT('(', character_maximum_length, ')')
						WHEN data_type IN ('decimal', 'numeric', 'float', 'double') 
							THEN CONCAT('(', numeric_precision, ',', numeric_scale, ')')
						ELSE ''
					END
				) AS data_type,
				parameter_mode
			FROM 
				information_schema.parameters
			WHERE 	
				specific_name = ? 
				AND specific_schema = ? 
				AND routine_type = ?
			ORDER BY 
				ordinal_position;
		`

	paramRows, err := db.Query(paramsQuery, objName, dbName, routineType)
	if err != nil {
		util.SaveLog(paramsQuery)
		util.SaveLog("3.) Error executing query: " + err.Error())
		return "", err
	}
	defer paramRows.Close()

	// Scan all parameters
	for paramRows.Next() {
		var param Parameter
		var paramName sql.NullString
		var paramMode sql.NullString // NEW
		err := paramRows.Scan(&paramName, &param.DataType, &paramMode)
		util.SaveLog("paramName: " + paramName.String)
		util.SaveLog("paramMode: " + paramMode.String)

		if err != nil {
			return "", err
		}
		if paramName.Valid {
			param.Name = paramName.String
		}
		if paramMode.Valid {
			param.Mode = paramMode.String
		}
		params = append(params, param)
	}

	util.SaveLog("Routine Name: " + metadata.RoutineName)
	// Construct the CREATE FUNCTION SQL statement
	if routineType == "FUNCTION" {
		util.SaveLog("Function Routine Name: " + metadata.RoutineName)
		return buildCreateFunctionSQL(metadata, params, db, dbName), nil
	} else if routineType == "PROCEDURE" {
		util.SaveLog("Procedure Routine Name: " + metadata.RoutineName)
		return buildCreateProcedureSQL(metadata, params, db), nil
	} else {
		util.SaveLog("4.) Unsupported routine type: " + routineType)
		return "", fmt.Errorf("unsupported routine type: %s", routineType)
	}

}

func buildCreateFunctionSQL(metadata RoutineMetadata, params []Parameter, db *sql.DB, dbName string) string {
	// Split the Definer into user and host

	definerParts := strings.SplitN(metadata.Definer, "@", 2)
	user := definerParts[0]
	host := ""
	if len(definerParts) > 1 {
		host = definerParts[1]
	}
	sqlStmt := fmt.Sprintf("CREATE DEFINER=`%s`@`%s` FUNCTION `%s` (\n", user, host, metadata.RoutineName)

	// Add parameters
	for _, param := range params {
		if param.Mode != "" {
			sqlStmt += fmt.Sprintf("    `%s` %s,\n", param.Name, param.DataType)
		}
	}
	// Remove the last comma and newline
	if len(params) > 0 {
		sqlStmt = sqlStmt[:len(sqlStmt)-2] + "\n"
	}
	return_type, err := util.GetFullReturnType(db, metadata.RoutineName, dbName)

	if err != nil {
		return fmt.Sprintf("Error fetching return type: %v", err)
	}

	// Add return type, language, deterministic, security, and comment
	sqlStmt += fmt.Sprintf(") RETURNS %s\n", return_type) +
		"LANGUAGE SQL\n" +
		"DETERMINISTIC\n" +
		"CONTAINS SQL\n" +
		fmt.Sprintf("SQL SECURITY %s\n", metadata.SecurityType) +
		"COMMENT ''\n" +
		metadata.RoutineDefinition + "\n"
	return sqlStmt
}

func buildCreateProcedureSQL(metadata RoutineMetadata, params []Parameter, db *sql.DB) string {
	// Split the Definer into user and host
	definerParts := strings.SplitN(metadata.Definer, "@", 2)
	user := definerParts[0]
	host := ""
	if len(definerParts) > 1 {
		host = definerParts[1]
	}

	sqlStmt := fmt.Sprintf("CREATE DEFINER=`%s`@`%s` PROCEDURE `%s` (\n", user, host, metadata.RoutineName)

	// Add parameters
	for _, param := range params {
		// In procedures, parameters usually have a mode: IN, OUT, or INOUT
		// Assuming param.Mode is available. If not, default to IN.
		mode := param.Mode
		if mode == "" {
			mode = "IN"
		}
		sqlStmt += fmt.Sprintf("    %s `%s` %s,\n", mode, param.Name, param.DataType)
	}

	// Remove the last comma and newline
	if len(params) > 0 {
		sqlStmt = sqlStmt[:len(sqlStmt)-2] + "\n"
	}

	// Add characteristics and body
	sqlStmt += fmt.Sprintf(")\nLANGUAGE SQL\n") +
		"DETERMINISTIC\n" +
		"CONTAINS SQL\n" +
		fmt.Sprintf("SQL SECURITY %s\n", metadata.SecurityType) +
		"COMMENT ''\n" +
		metadata.RoutineDefinition + "\n"

	return sqlStmt
}

func GetDDL(db *sql.DB, query string) (string, error) {
	rows, err := db.Query(query)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return "", err
	}

	if !rows.Next() {
		return "", fmt.Errorf("no result found")
	}

	values := make([]interface{}, len(cols))
	valuePtrs := make([]interface{}, len(cols))

	for i := range values {
		valuePtrs[i] = &values[i]
	}

	if err := rows.Scan(valuePtrs...); err != nil {
		return "", err
	}

	// DDL always at index 2
	if len(values) < 3 {
		return "", fmt.Errorf("unexpected result format")
	}

	switch v := values[2].(type) {
	case nil:
		return "", ErrNoDDL
	case []byte:
		return string(v), nil
	case string:
		return v, nil
	default:
		return fmt.Sprintf("%v", v), nil
	}
}

// ErrNoDDL is returned when MySQL answers SHOW CREATE with a NULL definition,
// typically because the account lacks the privilege to see it.
var ErrNoDDL = errors.New("no DDL returned (the account may lack privileges to view it)")

func MapSQLType(mysqlType string) string {
	switch strings.ToUpper(mysqlType) {
	case "VARCHAR", "TEXT", "CHAR":
		return "VARCHAR(1)"
	case "INT", "INTEGER", "SMALLINT", "TINYINT", "MEDIUMINT", "BIGINT":
		return "INT(11)"
	case "DECIMAL", "NUMERIC", "FLOAT", "DOUBLE":
		return "DECIMAL(10,2)"
	case "DATE":
		return "DATE"
	case "DATETIME", "TIMESTAMP":
		return "DATETIME"
	case "BLOB", "LONGBLOB", "MEDIUMBLOB":
		return "BLOB"
	default:
		return "VARCHAR(1)"
	}
}

func EscapeString(str string) string {
	var buf strings.Builder
	for i := 0; i < len(str); i++ {
		switch str[i] {
		case '\'':
			buf.WriteString(`\'`) // Escape single quotes
		case '"':
			buf.WriteString(`\"`) // Escape double quotes
		case '\\':
			buf.WriteString(`\\`) // Escape backslashes
		case '\n':
			buf.WriteString(`\n`) // ESCAPE newlines, don't remove
		case '\r':
			buf.WriteString(`\r`) // ESCAPE carriage returns, don't remove
		case '\t':
			buf.WriteString(`\t`) // ESCAPE tabs, don't remove
		case '\b':
			buf.WriteString(`\b`) // Escape backspace
		case '\x00':
			buf.WriteString(`\0`) // Escape null bytes
		case '\x1a':
			buf.WriteString(`\Z`) // Escape Ctrl+Z (substitute)
		default:
			buf.WriteByte(str[i]) // Keep all other characters
		}
	}
	return buf.String()
}

// func GetTriggerDDL(db *sql.DB, dbName, triggerName string) (string, error) {
// 	query := "SHOW CREATE TRIGGER " + util.QuoteIdentifier(dbName) + "." + util.QuoteIdentifier(triggerName)

// 	row := db.QueryRow(query)

// 	var name, sqlMode, ddl, charset, collation, dbCollation string
// 	var created sql.NullString

// 	err := row.Scan(
// 		&name,
// 		&sqlMode,
// 		&ddl,
// 		&charset,
// 		&collation,
// 		&dbCollation,
// 		&created,
// 	)
// 	if err != nil {
// 		return "", err
// 	}

// 	return ddl, nil
// }

func GetTriggerDDL(db *sql.DB, dbName, triggerName string) (string, error) {
	query := "SHOW CREATE TRIGGER " + util.QuoteIdentifier(dbName) + "." + util.QuoteIdentifier(triggerName)
	return GetDDL(db, query)
}

// func GetEventDDL(db *sql.DB, dbName, eventName string) (string, error) {
// 	query := "SHOW CREATE EVENT " + util.QuoteIdentifier(dbName) + "." + util.QuoteIdentifier(eventName)

// 	row := db.QueryRow(query)

// 	var name, sqlMode, ddl, charset, collation, dbCollation string
// 	var created sql.NullString

// 	err := row.Scan(
// 		&name,
// 		&sqlMode,
// 		&ddl,
// 		&charset,
// 		&collation,
// 		&dbCollation,
// 		&created,
// 	)
// 	if err != nil {
// 		return "", err
// 	}

// 	return ddl, nil
// }

func GetEventDDL(db *sql.DB, dbName, eventName string) (string, error) {
	query := "SHOW CREATE EVENT " + util.QuoteIdentifier(dbName) + "." + util.QuoteIdentifier(eventName)
	return GetDDL(db, query)
}
