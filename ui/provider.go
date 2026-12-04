package ui

import (
	"context"
	"database/sql"
	"fmt"
	"mysql-tui/dbs"
	"mysql-tui/ui/schemaddl"
	"mysql-tui/util"
	"strings"
	"time"
)

func activeEngine() dbs.Engine {
	return dbs.ParseEngine(string(ActiveEngine))
}

func quoteIdent(name string) string {
	return activeEngine().QuoteIdentifier(name)
}

func quoteQualified(qualifier, name string) string {
	return activeEngine().QuoteQualified(qualifier, name)
}

func activeTableQualifier(dbName, schemaName string) string {
	if activeEngine() == dbs.EnginePostgres {
		if strings.TrimSpace(schemaName) != "" {
			return schemaName
		}
		return "public"
	}
	return dbName
}

func quoteActiveTable(dbName, schemaName, tableName string) string {
	return quoteQualified(activeTableQualifier(dbName, schemaName), tableName)
}

func placeholder(pos int) string {
	return activeEngine().Placeholder(pos)
}

func formatSQLLiteral(val string) string {
	return activeEngine().FormatStringLiteral(val)
}

// listDatabases returns all accessible databases on the active connection.
func listDatabases(ctx context.Context, db *sql.DB) ([]string, error) {
	if db == nil {
		return nil, fmt.Errorf("database connection is nil")
	}
	query := "SHOW DATABASES;"
	if activeEngine() == dbs.EnginePostgres {
		query = "SELECT datname FROM pg_catalog.pg_database WHERE datistemplate = false AND datallowconn = true ORDER BY datname;"
	}
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err == nil {
			names = append(names, name)
		}
	}
	return names, rows.Err()
}

// listSchemas returns accessible user schemas on PostgreSQL (public first).
func listSchemas(ctx context.Context, db *sql.DB) ([]string, error) {
	if db == nil || activeEngine() != dbs.EnginePostgres {
		return nil, nil
	}
	query := `
		SELECT nspname
		FROM pg_catalog.pg_namespace
		WHERE nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast')
		  AND nspname NOT LIKE 'pg_temp_%'
		  AND nspname NOT LIKE 'pg_toast_temp_%'
		ORDER BY (nspname = 'public') DESC, nspname;`
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var schemas []string
	for rows.Next() {
		var name string
		if rows.Scan(&name) == nil {
			schemas = append(schemas, name)
		}
	}
	return schemas, rows.Err()
}

// listSchemaObjects loads tables, views, materialized views, routines, triggers, and events
// for the active database using engine-appropriate system catalogs.
func listSchemaObjects(ctx context.Context, db *sql.DB, dbName string) ([]DBObject, error) {
	if db == nil {
		return nil, fmt.Errorf("database connection is nil")
	}
	if activeEngine() == dbs.EnginePostgres {
		query := `
			SELECT schema_name, obj_name, obj_type FROM (
				SELECT n.nspname AS schema_name, c.relname AS obj_name,
					CASE c.relkind
						WHEN 'v' THEN 'VIEW'
						WHEN 'm' THEN 'MATVIEW'
						ELSE 'TABLE'
					END AS obj_type
				FROM pg_catalog.pg_class c
				JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
				WHERE n.nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast')
				  AND n.nspname NOT LIKE 'pg_temp_%'
				  AND n.nspname NOT LIKE 'pg_toast_temp_%'
				  AND c.relkind IN ('r', 'p', 'v', 'm')

				UNION ALL

				SELECT n.nspname AS schema_name, p.proname AS obj_name,
					CASE WHEN p.prokind = 'p' THEN 'PROCEDURE' ELSE 'FUNCTION' END AS obj_type
				FROM pg_catalog.pg_proc p
				JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
				WHERE n.nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast')
				  AND n.nspname NOT LIKE 'pg_temp_%'
				  AND n.nspname NOT LIKE 'pg_toast_temp_%'
				  AND p.prokind IN ('f', 'p')

				UNION ALL

				SELECT n.nspname AS schema_name, t.tgname AS obj_name, 'TRIGGER' AS obj_type
				FROM pg_catalog.pg_trigger t
				JOIN pg_catalog.pg_class c ON c.oid = t.tgrelid
				JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
				WHERE n.nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast')
				  AND n.nspname NOT LIKE 'pg_temp_%'
				  AND n.nspname NOT LIKE 'pg_toast_temp_%'
				  AND NOT t.tgisinternal
			) AS catalog_objects
			ORDER BY (schema_name = 'public') DESC, schema_name, obj_type, obj_name;
		`
		rows, err := db.QueryContext(ctx, query)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		var objs []DBObject
		for rows.Next() {
			var schema, name, objType string
			if err := rows.Scan(&schema, &name, &objType); err == nil {
				objs = append(objs, DBObject{Schema: schema, Name: name, Type: objType})
			}
		}
		return objs, rows.Err()
	}

	// MySQL catalog query
	query := `
		SELECT table_name AS name, 'TABLE' AS type
		FROM information_schema.tables
		WHERE table_schema = ? AND table_type = 'BASE TABLE'

		UNION ALL

		SELECT table_name AS name, 'VIEW' AS type
		FROM information_schema.tables
		WHERE table_schema = ? AND table_type = 'VIEW'

		UNION ALL

		SELECT routine_name AS name, 'PROCEDURE' AS type
		FROM information_schema.routines
		WHERE routine_schema = ? AND routine_type = 'PROCEDURE'

		UNION ALL

		SELECT routine_name AS name, 'FUNCTION' AS type
		FROM information_schema.routines
		WHERE routine_schema = ? AND routine_type = 'FUNCTION'

		UNION ALL

		SELECT trigger_name AS name, 'TRIGGER' AS type
		FROM information_schema.triggers
		WHERE trigger_schema = ?

		UNION ALL

		SELECT event_name AS name, 'EVENT' AS type
		FROM information_schema.events
		WHERE event_schema = ?;`

	rows, err := db.QueryContext(ctx, query, dbName, dbName, dbName, dbName, dbName, dbName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var objs []DBObject
	for rows.Next() {
		var name, objType string
		if err := rows.Scan(&name, &objType); err == nil {
			objs = append(objs, DBObject{Name: name, Type: objType})
		}
	}
	return objs, rows.Err()
}

// switchActiveDatabase switches the active database cleanly: MySQL runs USE <db> in place,
// whereas PostgreSQL opens and verifies a pool to targetDB before replacing the prior pool.
func switchActiveDatabase(db *sql.DB, targetDB string) (*sql.DB, error) {
	if activeEngine() == dbs.EnginePostgres {
		if db != nil && strings.EqualFold(ActiveDatabase, targetDB) && ActiveDatabase != "" {
			if err := db.Ping(); err == nil {
				return db, nil
			}
		}
		nextDB, err := openSessionPool(targetDB)
		if err != nil {
			return db, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := nextDB.PingContext(ctx); err != nil {
			_ = nextDB.Close()
			return db, err
		}
		if db != nil && db != nextDB {
			_ = db.Close()
		}
		ActiveDatabase = targetDB
		ActiveConnectConfig.Database = targetDB
		return nextDB, nil
	}

	if db == nil {
		return nil, fmt.Errorf("database connection is nil")
	}
	if _, err := db.Exec("USE " + dbs.EngineMySQL.QuoteIdentifier(targetDB)); err != nil {
		return db, err
	}
	ActiveDatabase = targetDB
	return db, nil
}

// fetchObjectDDL retrieves the CREATE DDL for a view, materialized view, routine, trigger, or event.
func fetchObjectDDL(db *sql.DB, dbName string, obj DBObject) (string, error) {
	if activeEngine() == dbs.EnginePostgres {
		schema := activeTableQualifier(dbName, obj.Schema)
		switch obj.Type {
		case "VIEW":
			return schemaddl.GetPostgresViewDDL(db, schema, obj.Name, false)
		case "MATVIEW":
			return schemaddl.GetPostgresViewDDL(db, schema, obj.Name, true)
		case "PROCEDURE", "FUNCTION":
			return schemaddl.GetPostgresRoutineDDL(db, schema, obj.Name)
		case "TRIGGER":
			return schemaddl.GetPostgresTriggerDDL(db, schema, obj.Name)
		case "TABLE":
			return schemaddl.GetPostgresTableDDL(db, schema, obj.Name)
		default:
			return "", fmt.Errorf("DDL inspection not supported for %s", obj.Type)
		}
	}

	switch obj.Type {
	case "TABLE":
		query := fmt.Sprintf("SHOW CREATE TABLE %s", dbs.EngineMySQL.QuoteQualified(dbName, obj.Name))
		var tblName, ddl sql.NullString
		if err := db.QueryRow(query).Scan(&tblName, &ddl); err != nil {
			return "", err
		}
		if !ddl.Valid || strings.TrimSpace(ddl.String) == "" {
			return "", schemaddl.ErrNoDDL
		}
		return ddl.String, nil
	case "VIEW":
		query := fmt.Sprintf("SHOW CREATE VIEW %s", dbs.EngineMySQL.QuoteQualified(dbName, obj.Name))
		var viewName, ddl, charset, collation sql.NullString
		if err := db.QueryRow(query).Scan(&viewName, &ddl, &charset, &collation); err != nil {
			return "", err
		}
		if !ddl.Valid || strings.TrimSpace(ddl.String) == "" {
			return "", schemaddl.ErrNoDDL
		}
		return ddl.String, nil
	case "PROCEDURE":
		query := fmt.Sprintf(`SELECT routine_name, data_type, is_deterministic, security_type, definer, routine_definition
			FROM INFORMATION_SCHEMA.ROUTINES
			WHERE ROUTINE_NAME = '%s' AND ROUTINE_SCHEMA = '%s' AND ROUTINE_TYPE = 'PROCEDURE';`,
			strings.ReplaceAll(obj.Name, "'", "''"), strings.ReplaceAll(dbName, "'", "''"))
		return schemaddl.ExeQueryToData(db, obj.Name, query, dbName, "PROCEDURE")
	case "FUNCTION":
		query := fmt.Sprintf(`SELECT routine_name, data_type, is_deterministic, security_type, definer, routine_definition
			FROM INFORMATION_SCHEMA.ROUTINES
			WHERE ROUTINE_NAME = '%s' AND ROUTINE_SCHEMA = '%s' AND ROUTINE_TYPE = 'FUNCTION';`,
			strings.ReplaceAll(obj.Name, "'", "''"), strings.ReplaceAll(dbName, "'", "''"))
		return schemaddl.ExeQueryToData(db, obj.Name, query, dbName, "FUNCTION")
	case "TRIGGER":
		return schemaddl.GetTriggerDDL(db, dbName, obj.Name)
	case "EVENT":
		return schemaddl.GetEventDDL(db, dbName, obj.Name)
	default:
		return "", fmt.Errorf("DDL inspection not supported for %s", obj.Type)
	}
}

func querySessionPID(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...interface{}) *sql.Row
}) uint64 {
	if q == nil {
		return 0
	}
	query := "SELECT CONNECTION_ID()"
	if activeEngine() == dbs.EnginePostgres {
		query = "SELECT pg_backend_pid()"
	}
	var pid uint64
	if err := q.QueryRowContext(ctx, query).Scan(&pid); err == nil {
		return pid
	}
	return 0
}

func cancelSessionPID(ctx context.Context, db *sql.DB, pid uint64) {
	if db == nil || pid == 0 {
		return
	}
	if activeEngine() == dbs.EnginePostgres {
		_, _ = db.ExecContext(ctx, "SELECT pg_cancel_backend($1)", pid)
		return
	}
	_, _ = db.ExecContext(ctx, fmt.Sprintf("KILL QUERY %d", pid))
}

func fetchPrimaryKeyColumns(ctx context.Context, db *sql.DB, dbName, schemaName, tableName string) ([]string, error) {
	if db == nil || tableName == "" {
		return nil, nil
	}
	if activeEngine() == dbs.EnginePostgres {
		schema := activeTableQualifier(dbName, schemaName)
		query := `
			SELECT a.attname
			FROM pg_catalog.pg_index i
			JOIN pg_catalog.pg_class c ON c.oid = i.indrelid
			JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
			JOIN LATERAL unnest(i.indkey) WITH ORDINALITY AS k(attnum, ord) ON true
			JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid AND a.attnum = k.attnum
			WHERE n.nspname = $1
			  AND c.relname = $2
			  AND i.indisprimary
			ORDER BY k.ord
		`
		rows, err := db.QueryContext(ctx, query, schema, tableName)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var cols []string
		for rows.Next() {
			var col string
			if rows.Scan(&col) == nil {
				cols = append(cols, col)
			}
		}
		return cols, rows.Err()
	}
	return GetPrimaryKeyColumns(db, dbName, tableName)
}

func fetchForeignKeysForEngine(ctx context.Context, db *sql.DB, dbName, schemaName, tableName string) (map[string]util.ForeignKeyRef, error) {
	if db == nil || tableName == "" {
		return nil, nil
	}
	if activeEngine() == dbs.EnginePostgres {
		schema := activeTableQualifier(dbName, schemaName)
		query := `
			SELECT
				con.conname,
				src_att.attname,
				ref_ns.nspname,
				ref_cls.relname,
				ref_att.attname
			FROM pg_catalog.pg_constraint con
			JOIN pg_catalog.pg_class src_cls ON src_cls.oid = con.conrelid
			JOIN pg_catalog.pg_namespace src_ns ON src_ns.oid = src_cls.relnamespace
			JOIN pg_catalog.pg_class ref_cls ON ref_cls.oid = con.confrelid
			JOIN pg_catalog.pg_namespace ref_ns ON ref_ns.oid = ref_cls.relnamespace
			JOIN LATERAL unnest(con.conkey, con.confkey) WITH ORDINALITY AS cols(src_attnum, ref_attnum, ord) ON true
			JOIN pg_catalog.pg_attribute src_att ON src_att.attrelid = con.conrelid AND src_att.attnum = cols.src_attnum
			JOIN pg_catalog.pg_attribute ref_att ON ref_att.attrelid = con.confrelid AND ref_att.attnum = cols.ref_attnum
			WHERE con.contype = 'f'
			  AND src_ns.nspname = $1
			  AND src_cls.relname = $2
			ORDER BY con.conname, cols.ord
		`
		rows, err := db.QueryContext(ctx, query, schema, tableName)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		fks := make(map[string]util.ForeignKeyRef)
		for rows.Next() {
			var ref util.ForeignKeyRef
			if rows.Scan(&ref.ConstraintName, &ref.ColumnName, &ref.ReferencedSchema, &ref.ReferencedTable, &ref.ReferencedColumn) == nil {
				if _, exists := fks[ref.ColumnName]; !exists {
					fks[ref.ColumnName] = ref
				}
			}
		}
		return fks, rows.Err()
	}
	return util.GetTableForeignKeys(ctx, db, dbName, tableName)
}

func fetchTableColumnsForEngine(ctx context.Context, db *sql.DB, dbName, schemaName, tableName string) ([]TableColumnMeta, error) {
	if db == nil {
		return nil, fmt.Errorf("database connection is nil")
	}
	if activeEngine() == dbs.EnginePostgres {
		schema := activeTableQualifier(dbName, schemaName)
		query := `
			SELECT
				a.attname,
				COALESCE(c.data_type, pg_catalog.format_type(a.atttypid, -1)),
				pg_catalog.format_type(a.atttypid, a.atttypmod),
				c.is_nullable,
				c.column_default,
				CASE
					WHEN a.attidentity::text IN ('a', 'd') THEN 'identity'
					WHEN a.attgenerated::text <> '' THEN 'generated'
					WHEN COALESCE(c.column_default, '') ILIKE 'nextval(%' THEN 'auto_increment'
					ELSE ''
				END AS extra,
				CASE WHEN pk.attnum IS NOT NULL THEN 'PRI' ELSE '' END AS col_key
			FROM pg_catalog.pg_attribute a
			JOIN pg_catalog.pg_class cls ON cls.oid = a.attrelid
			JOIN pg_catalog.pg_namespace ns ON ns.oid = cls.relnamespace
			LEFT JOIN information_schema.columns c
				ON c.table_schema = ns.nspname AND c.table_name = cls.relname AND c.column_name = a.attname
			LEFT JOIN (
				SELECT i.indrelid, unnest(i.indkey) AS attnum
				FROM pg_catalog.pg_index i
				WHERE i.indisprimary
			) pk ON pk.indrelid = cls.oid AND pk.attnum = a.attnum
			WHERE ns.nspname = $1
			  AND cls.relname = $2
			  AND a.attnum > 0
			  AND NOT a.attisdropped
			ORDER BY a.attnum
		`
		rows, err := db.QueryContext(ctx, query, schema, tableName)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		var cols []TableColumnMeta
		for rows.Next() {
			var name, dataType, colType, nullableStr, extra, key sql.NullString
			var defVal sql.NullString
			if scanErr := rows.Scan(&name, &dataType, &colType, &nullableStr, &defVal, &extra, &key); scanErr != nil {
				continue
			}
			cols = append(cols, TableColumnMeta{
				Name:         name.String,
				DataType:     dataType.String,
				ColumnType:   colType.String,
				IsNullable:   strings.EqualFold(nullableStr.String, "YES"),
				HasDefault:   defVal.Valid,
				DefaultValue: defVal.String,
				Extra:        extra.String,
				Key:          key.String,
			})
		}
		return cols, rows.Err()
	}

	if dbName == "" || tableName == "" {
		return nil, fmt.Errorf("database name and table name are required")
	}
	query := `
		SELECT
			COLUMN_NAME,
			DATA_TYPE,
			COLUMN_TYPE,
			IS_NULLABLE,
			COLUMN_DEFAULT,
			EXTRA,
			COLUMN_KEY
		FROM INFORMATION_SCHEMA.COLUMNS
		WHERE TABLE_SCHEMA = ?
		  AND TABLE_NAME = ?
		ORDER BY ORDINAL_POSITION
	`
	rows, err := db.QueryContext(ctx, query, dbName, tableName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var cols []TableColumnMeta
	for rows.Next() {
		var name, dataType, colType, nullableStr, extra, key sql.NullString
		var defVal sql.NullString
		if scanErr := rows.Scan(&name, &dataType, &colType, &nullableStr, &defVal, &extra, &key); scanErr != nil {
			continue
		}
		cols = append(cols, TableColumnMeta{
			Name:         name.String,
			DataType:     dataType.String,
			ColumnType:   colType.String,
			IsNullable:   strings.EqualFold(nullableStr.String, "YES"),
			HasDefault:   defVal.Valid,
			DefaultValue: defVal.String,
			Extra:        extra.String,
			Key:          key.String,
		})
	}
	return cols, rows.Err()
}

// fetchTableIndexes returns [IndexName, Columns, NonUnique, IndexType] rows for the schema inspector.
func fetchTableIndexes(ctx context.Context, db *sql.DB, dbName, schemaName, tableName string) ([][]string, error) {
	if db == nil {
		return nil, nil
	}
	if activeEngine() == dbs.EnginePostgres {
		schema := activeTableQualifier(dbName, schemaName)
		query := `
			SELECT
				ic.relname AS index_name,
				string_agg(a.attname, ', ' ORDER BY k.ord) AS columns,
				CASE WHEN ix.indisunique THEN '0' ELSE '1' END AS non_unique,
				am.amname AS index_type
			FROM pg_catalog.pg_index ix
			JOIN pg_catalog.pg_class tc ON tc.oid = ix.indrelid
			JOIN pg_catalog.pg_namespace ns ON ns.oid = tc.relnamespace
			JOIN pg_catalog.pg_class ic ON ic.oid = ix.indexrelid
			JOIN pg_catalog.pg_am am ON am.oid = ic.relam
			JOIN LATERAL unnest(ix.indkey) WITH ORDINALITY AS k(attnum, ord) ON true
			JOIN pg_catalog.pg_attribute a ON a.attrelid = tc.oid AND a.attnum = k.attnum
			WHERE ns.nspname = $1 AND tc.relname = $2
			GROUP BY ic.relname, ix.indisunique, am.amname
			ORDER BY ic.relname
		`
		rows, err := db.QueryContext(ctx, query, schema, tableName)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out [][]string
		for rows.Next() {
			var idxName, cols, nonUnique, idxType sql.NullString
			if rows.Scan(&idxName, &cols, &nonUnique, &idxType) == nil {
				out = append(out, []string{idxName.String, cols.String, nonUnique.String, idxType.String})
			}
		}
		return out, rows.Err()
	}

	idxQuery := fmt.Sprintf("SHOW INDEX FROM %s.%s", dbs.EngineMySQL.QuoteIdentifier(dbName), dbs.EngineMySQL.QuoteIdentifier(tableName))
	idxRows, err := db.QueryContext(ctx, idxQuery)
	if err != nil {
		return nil, err
	}
	defer idxRows.Close()
	var out [][]string
	for idxRows.Next() {
		cols, _ := idxRows.Columns()
		scanVals := make([]interface{}, len(cols))
		for i := range scanVals {
			scanVals[i] = new(sql.NullString)
		}
		if idxRows.Scan(scanVals...) == nil && len(scanVals) >= 11 {
			out = append(out, []string{
				scanVals[2].(*sql.NullString).String,
				scanVals[4].(*sql.NullString).String,
				scanVals[1].(*sql.NullString).String,
				scanVals[10].(*sql.NullString).String,
			})
		}
	}
	return out, idxRows.Err()
}

// fetchERGraphData collects tables, columns, key flags, and foreign key relationships
// across the active database (MySQL) or selected schema/all schemas (PostgreSQL).
func fetchERGraphData(ctx context.Context, db *sql.DB, dbName, schemaFilter string) (*ERGraph, error) {
	if db == nil {
		return nil, fmt.Errorf("database connection is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	eng := activeEngine()
	var rawCols []erRawColumn
	var rawFKs []erRawFK

	if eng == dbs.EnginePostgres {
		colQuery := `
			SELECT
				n.nspname,
				c.relname,
				a.attname,
				pg_catalog.format_type(a.atttypid, a.atttypmod),
				NOT a.attnotnull AS is_nullable,
				COALESCE(pk_any.attnum IS NOT NULL, false) AS is_pk,
				COALESCE(pk_single.attnum IS NOT NULL OR uk_single.attnum IS NOT NULL, false) AS is_single_unique
			FROM pg_catalog.pg_class c
			JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
			JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid
			LEFT JOIN (
				SELECT DISTINCT i.indrelid, k.attnum
				FROM pg_catalog.pg_index i
				JOIN LATERAL unnest(i.indkey) AS k(attnum) ON true
				WHERE i.indisprimary
			) pk_any ON pk_any.indrelid = c.oid AND pk_any.attnum = a.attnum
			LEFT JOIN (
				SELECT DISTINCT i.indrelid, MIN(k.attnum) AS attnum
				FROM pg_catalog.pg_index i
				JOIN LATERAL unnest(i.indkey) AS k(attnum) ON true
				WHERE i.indisprimary
				GROUP BY i.indexrelid, i.indrelid
				HAVING COUNT(*) = 1
			) pk_single ON pk_single.indrelid = c.oid AND pk_single.attnum = a.attnum
			LEFT JOIN (
				SELECT DISTINCT i.indrelid, MIN(k.attnum) AS attnum
				FROM pg_catalog.pg_index i
				JOIN LATERAL unnest(i.indkey) AS k(attnum) ON true
				WHERE i.indisunique
				GROUP BY i.indexrelid, i.indrelid
				HAVING COUNT(*) = 1
			) uk_single ON uk_single.indrelid = c.oid AND uk_single.attnum = a.attnum
			WHERE c.relkind IN ('r', 'p')
			  AND a.attnum > 0
			  AND NOT a.attisdropped
			  AND n.nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast')
			  AND n.nspname NOT LIKE 'pg_temp_%'
			  AND n.nspname NOT LIKE 'pg_toast_temp_%'
			  AND ($1 = '' OR n.nspname = $1)
			ORDER BY (n.nspname = 'public') DESC, n.nspname, c.relname, a.attnum
		`
		colRows, err := db.QueryContext(ctx, colQuery, schemaFilter)
		if err != nil {
			return nil, err
		}
		defer colRows.Close()

		for colRows.Next() {
			var r erRawColumn
			if scanErr := colRows.Scan(&r.Schema, &r.Table, &r.Name, &r.DataType, &r.IsNullable, &r.IsPK, &r.IsSingleUnique); scanErr == nil {
				rawCols = append(rawCols, r)
			}
		}
		if err := colRows.Err(); err != nil {
			return nil, err
		}

		fkQuery := `
			SELECT
				con.conname,
				src_ns.nspname,
				src_cls.relname,
				src_att.attname,
				ref_ns.nspname,
				ref_cls.relname,
				ref_att.attname,
				con.confdeltype::text,
				con.confupdtype::text
			FROM pg_catalog.pg_constraint con
			JOIN pg_catalog.pg_class src_cls ON src_cls.oid = con.conrelid
			JOIN pg_catalog.pg_namespace src_ns ON src_ns.oid = src_cls.relnamespace
			JOIN pg_catalog.pg_class ref_cls ON ref_cls.oid = con.confrelid
			JOIN pg_catalog.pg_namespace ref_ns ON ref_ns.oid = ref_cls.relnamespace
			JOIN LATERAL unnest(con.conkey, con.confkey) WITH ORDINALITY AS cols(src_attnum, ref_attnum, ord) ON true
			JOIN pg_catalog.pg_attribute src_att ON src_att.attrelid = con.conrelid AND src_att.attnum = cols.src_attnum
			JOIN pg_catalog.pg_attribute ref_att ON ref_att.attrelid = con.confrelid AND ref_att.attnum = cols.ref_attnum
			WHERE con.contype = 'f'
			  AND src_ns.nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast')
			  AND ($1 = '' OR src_ns.nspname = $1)
			ORDER BY src_ns.nspname, src_cls.relname, con.conname, cols.ord
		`
		fkRows, err := db.QueryContext(ctx, fkQuery, schemaFilter)
		if err != nil {
			return nil, err
		}
		defer fkRows.Close()

		for fkRows.Next() {
			var f erRawFK
			var delCode, updCode sql.NullString
			if scanErr := fkRows.Scan(&f.ConstraintName, &f.FromSchema, &f.FromTable, &f.FromColumn, &f.ToSchema, &f.ToTable, &f.ToColumn, &delCode, &updCode); scanErr == nil {
				f.OnDelete = decodePGFKAction(delCode.String)
				f.OnUpdate = decodePGFKAction(updCode.String)
				rawFKs = append(rawFKs, f)
			}
		}
		if err := fkRows.Err(); err != nil {
			return nil, err
		}

		return buildERGraph(eng, dbName, schemaFilter, rawCols, rawFKs), nil
	}

	// MySQL catalog queries
	colQuery := `
		SELECT
			c.TABLE_NAME,
			c.COLUMN_NAME,
			COALESCE(c.COLUMN_TYPE, c.DATA_TYPE),
			c.IS_NULLABLE,
			COALESCE(c.COLUMN_KEY, '')
		FROM INFORMATION_SCHEMA.COLUMNS c
		JOIN INFORMATION_SCHEMA.TABLES t
		  ON t.TABLE_SCHEMA = c.TABLE_SCHEMA AND t.TABLE_NAME = c.TABLE_NAME
		WHERE c.TABLE_SCHEMA = ?
		  AND t.TABLE_TYPE = 'BASE TABLE'
		ORDER BY c.TABLE_NAME, c.ORDINAL_POSITION
	`
	colRows, err := db.QueryContext(ctx, colQuery, dbName)
	if err != nil {
		return nil, err
	}
	defer colRows.Close()

	singleUniqueSet := map[string]bool{}
	statQuery := `
		SELECT TABLE_NAME, MAX(COLUMN_NAME)
		FROM INFORMATION_SCHEMA.STATISTICS
		WHERE TABLE_SCHEMA = ? AND NON_UNIQUE = 0
		GROUP BY TABLE_NAME, INDEX_NAME
		HAVING COUNT(*) = 1
	`
	if statRows, sErr := db.QueryContext(ctx, statQuery, dbName); sErr == nil {
		for statRows.Next() {
			var tbl, col sql.NullString
			if statRows.Scan(&tbl, &col) == nil && tbl.String != "" && col.String != "" {
				singleUniqueSet[tbl.String+"."+col.String] = true
			}
		}
		statRows.Close()
	}

	for colRows.Next() {
		var tbl, name, dataType, nullableStr, colKey sql.NullString
		if scanErr := colRows.Scan(&tbl, &name, &dataType, &nullableStr, &colKey); scanErr != nil {
			continue
		}
		upperKey := strings.ToUpper(colKey.String)
		isPK := upperKey == "PRI"
		isSingleUnique := upperKey == "UNI" || singleUniqueSet[tbl.String+"."+name.String]
		rawCols = append(rawCols, erRawColumn{
			Table:          tbl.String,
			Name:           name.String,
			DataType:       dataType.String,
			IsNullable:     strings.EqualFold(nullableStr.String, "YES"),
			IsPK:           isPK,
			IsSingleUnique: isSingleUnique,
		})
	}
	if err := colRows.Err(); err != nil {
		return nil, err
	}

	fkQuery := `
		SELECT
			CONSTRAINT_NAME,
			TABLE_NAME,
			COLUMN_NAME,
			REFERENCED_TABLE_SCHEMA,
			REFERENCED_TABLE_NAME,
			REFERENCED_COLUMN_NAME
		FROM INFORMATION_SCHEMA.KEY_COLUMN_USAGE
		WHERE TABLE_SCHEMA = ?
		  AND REFERENCED_TABLE_NAME IS NOT NULL
		ORDER BY TABLE_NAME, CONSTRAINT_NAME, ORDINAL_POSITION
	`
	fkRows, err := db.QueryContext(ctx, fkQuery, dbName)
	if err != nil {
		return nil, err
	}
	defer fkRows.Close()

	for fkRows.Next() {
		var f erRawFK
		var refSchema sql.NullString
		if scanErr := fkRows.Scan(&f.ConstraintName, &f.FromTable, &f.FromColumn, &refSchema, &f.ToTable, &f.ToColumn); scanErr == nil {
			if refSchema.Valid && refSchema.String != "" && !strings.EqualFold(refSchema.String, dbName) {
				f.ToSchema = refSchema.String
			}
			rawFKs = append(rawFKs, f)
		}
	}
	if err := fkRows.Err(); err != nil {
		return nil, err
	}

	return buildERGraph(eng, dbName, "", rawCols, rawFKs), nil
}

func decodePGFKAction(code string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "c":
		return "CASCADE"
	case "n":
		return "SET NULL"
	case "d":
		return "SET DEFAULT"
	case "r":
		return "RESTRICT"
	default:
		return ""
	}
}

