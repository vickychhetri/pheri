package phhistory

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// SQLite driver

var db *sql.DB

var user, host, port string

func SetUser(u string) {
	user = u
}

func SetHost(h string) {
	host = h
}

func SetPort(p string) {
	port = p
}

// InitPhHistory initializes the database for query logging
func InitPhHistory(dbPath string, userLocal, hostLocal, portLocal string) error {
	var err error
	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		return fmt.Errorf("failed to open history database: %w", err)
	}
	user = userLocal
	host = hostLocal
	port = portLocal

	// Create table if it does not exist
	_, err = db.Exec(`
        CREATE TABLE IF NOT EXISTS pheri_phhistory (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            query_text TEXT NOT NULL,
            host_ip VARCHAR(15) NOT NULL,    
            db_name VARCHAR(100) NOT NULL,     
			user VARCHAR(100) NOT NULL,  
			port VARCHAR(10) NOT NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
        );
    `)
	if err != nil {
		return fmt.Errorf("failed to create history table: %w", err)
	}

	return nil
}

// SaveQuery saves a query along with host IP and database name
func SaveQuery(query, dbName string) error {
	if db == nil {
		return fmt.Errorf("database not initialized, call InitPhHistory first")
	}

	_, err := db.Exec(`
		INSERT INTO pheri_phhistory (query_text, host_ip, db_name, user, port)
		VALUES (?, ?, ?, ?, ?)
	`, query, host, dbName, user, port)
	if err != nil {
		return fmt.Errorf("failed to save query: %w", err)
	}
	return nil
}

// Close closes the database connection (call this on app shutdown)
func Close() error {
	if db != nil {
		return db.Close()
	}
	return nil
}

func formatPreviewArg(arg interface{}) string {
	if arg == nil {
		return "NULL"
	}
	switch v := arg.(type) {
	case string:
		return "'" + strings.ReplaceAll(v, `'`, `''`) + "'"
	case int, int64, float64, bool:
		return fmt.Sprintf("%v", v)
	default:
		return fmt.Sprintf("%v", v)
	}
}

// ReplacePlaceholders substitutes positional ? and $1..$N placeholders with readable literal previews.
func ReplacePlaceholders(query string, args ...interface{}) string {
	var b strings.Builder
	argIndex := 0
	n := len(query)
	inSingle := false

	for i := 0; i < n; i++ {
		c := query[i]
		if c == '\'' {
			inSingle = !inSingle
			b.WriteByte(c)
			continue
		}
		if !inSingle && c == '?' && argIndex < len(args) {
			b.WriteString(formatPreviewArg(args[argIndex]))
			argIndex++
			continue
		}
		if !inSingle && c == '$' && i+1 < n && query[i+1] >= '1' && query[i+1] <= '9' {
			j := i + 1
			num := 0
			for j < n && query[j] >= '0' && query[j] <= '9' {
				num = num*10 + int(query[j]-'0')
				j++
			}
			if num >= 1 && num <= len(args) {
				b.WriteString(formatPreviewArg(args[num-1]))
				i = j - 1
				continue
			}
		}
		b.WriteByte(c)
	}
	return b.String()
}

func FetchHistory(days, months, years int, file string) error {

	if db == nil {
		return fmt.Errorf("database not initialized")
	}

	var condition string
	var args []interface{}

	now := time.Now()
	switch {
	case days > 0:
		from := now.AddDate(0, 0, -days)
		condition = "created_at >= ?"
		args = append(args, from.Format("2006-01-02"))
	case months > 0:
		from := now.AddDate(0, -months, 0)
		condition = "created_at >= ?"
		args = append(args, from.Format("2006-01-02"))
	case years > 0:
		from := now.AddDate(-years, 0, 0)
		condition = "created_at >= ?"
		args = append(args, from.Format("2006-01-02"))
	default:
		return fmt.Errorf("please provide -days, -month, or -year")
	}

	query := fmt.Sprintf(`
		SELECT id, query_text, host_ip, db_name, user, port, created_at
		FROM pheri_phhistory
		WHERE %s
		ORDER BY created_at DESC
	`, condition)

	rows, err := db.Query(query, args...)
	if err != nil {
		fmt.Println("Error executing query:", err)
		return fmt.Errorf("query error: %w", err)
	}
	defer rows.Close()

	output := ""
	for rows.Next() {
		var id int
		var queryText, hostIP, dbName, user, port string
		var createdAt time.Time

		if err := rows.Scan(&id, &queryText, &hostIP, &dbName, &user, &port, &createdAt); err != nil {
			return err
		}
		output += fmt.Sprintf("ID: %d\nQuery: %s\nHost: %s\nDB: %s\nUser: %s\nPort: %s\nDate: %s\n\n",
			id, queryText, hostIP, dbName, user, port, createdAt.Format(time.RFC3339))
	}

	if file != "" {
		return os.WriteFile(file, []byte(output), 0644)
	} else {
		fmt.Println(output)
	}
	return nil
}

type HistoryRecord struct {
	ID        int
	QueryText string
	DBName    string
	HostIP    string
	CreatedAt string
}

func GetRecentHistoryRecords(limit int) ([]HistoryRecord, error) {
	if db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if limit <= 0 {
		limit = 100
	}
	rows, err := db.Query(`
		SELECT id, query_text, db_name, host_ip, datetime(created_at, 'localtime')
		FROM pheri_phhistory
		ORDER BY id DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var records []HistoryRecord
	for rows.Next() {
		var rec HistoryRecord
		if err := rows.Scan(&rec.ID, &rec.QueryText, &rec.DBName, &rec.HostIP, &rec.CreatedAt); err == nil {
			records = append(records, rec)
		}
	}
	return records, nil
}
