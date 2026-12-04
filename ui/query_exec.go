// ui/query_exec.go
package ui

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/rivo/tview"
	"mysql-tui/util"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	isQueryRunning    atomic.Bool
	activeQueryCancel context.CancelFunc
	activeQueryConnID atomic.Uint64
	activeQueryDB     *sql.DB
	activeQueryMutex  sync.Mutex
)

type QueryResult struct {
	Columns       []string
	Rows          [][]string
	RawRows       [][]*string
	ForeignKeys   map[string]util.ForeignKeyRef
	Duration      time.Duration
	RowCount      int
	RowsAffected  int64
	LastInsertID  int64
	IsMutation    bool
	StatementType string
	ErrorMessage  string
	IsCanceled    bool
	ServerThread  uint64
}

func CancelActiveQuery() {
	activeQueryMutex.Lock()
	cancel := activeQueryCancel
	connID := activeQueryConnID.Swap(0)
	db := activeQueryDB
	activeQueryCancel = nil
	activeQueryDB = nil
	isQueryRunning.Store(false)
	activeQueryMutex.Unlock()

	if cancel != nil {
		cancel()
	}

	if connID > 0 && db != nil {
		go func(targetID uint64, targetDB *sql.DB) {
			ctxKill, cancelKill := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancelKill()
			cancelSessionPID(ctxKill, targetDB, targetID)
		}(connID, db)
	}
}

// IsQueryInterruptedError determines whether an error indicates that the query was canceled or interrupted
func IsQueryInterruptedError(err error, ctx context.Context) bool {
	if ctx != nil && ctx.Err() == context.Canceled {
		return true
	}
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return true
	}
	errLower := strings.ToLower(err.Error())
	return strings.Contains(errLower, "interrupted") ||
		strings.Contains(errLower, "1317") ||
		strings.Contains(errLower, "57014") ||
		strings.Contains(errLower, "canceling statement due to user request") ||
		strings.Contains(errLower, "operation was canceled") ||
		strings.Contains(errLower, "query execution was interrupted")
}

func IsQueryRunning() bool {
	return isQueryRunning.Load()
}

func GetActiveQueryConnectionID() uint64 {
	return activeQueryConnID.Load()
}

// Fetch data and show in table asynchronously with cancellation, live timing, and pagination
func ExecuteQuery(app *tview.Application, db *sql.DB, query string, table *tview.Table) error {
	ExecuteQueryAsync(app, db, query, table, nil)
	return nil
}

var activeQuerySequence uint64

// ExecuteQueryAsync executes a database query off the UI thread with context cancellation
func ExecuteQueryAsync(app *tview.Application, db *sql.DB, query string, table *tview.Table, onComplete func(res *QueryResult)) {
	if table == nil {
		table = dataTable
	}
	if isQueryRunning.Load() {
		updateFooterText("A query is already executing. Press Ctrl+C or Esc to cancel it first.")
		return
	}
	thisSeq := atomic.AddUint64(&activeQuerySequence, 1)

	if db == nil {
		updateFooterText("Database connection is not initialized.")
		if onComplete != nil {
			onComplete(&QueryResult{ErrorMessage: "database connection is not initialized"})
		}
		return
	}

	cleanQuery := strings.TrimSpace(query)
	if cleanQuery == "" {
		updateFooterText("SQL query is empty. Type a query to execute.")
		if onComplete != nil {
			onComplete(&QueryResult{ErrorMessage: "empty query"})
		}
		return
	}

	chunks := SplitSQLStatements(cleanQuery)
	if len(chunks) == 0 {
		updateFooterText("SQL query is empty (comments only). Type a SQL statement to execute.")
		if onComplete != nil {
			onComplete(&QueryResult{ErrorMessage: "empty query"})
		}
		return
	}

	if len(chunks) > 1 {
		executeBatchAsync(app, db, cleanQuery, chunks, table, onComplete)
		return
	}

	clearBatchResultTabs()
	singleSQL := chunks[0].SQL

	activeGridQuery = query
	activeGridDB = db

	isMutation, stmtType := ClassifySQLStatement(singleSQL)

	if isMutation && ActiveReadOnly {
		showErrorModal(app, mainFlex, fmt.Sprintf("Action Blocked: %s statement not allowed in READ-ONLY Mode.", stmtType))
		if onComplete != nil {
			onComplete(&QueryResult{ErrorMessage: "read-only mode enabled", IsMutation: true, StatementType: stmtType})
		}
		return
	}

	activeQueryMutex.Lock()
	ctx, cancel := context.WithCancel(context.Background())
	activeQueryCancel = cancel
	activeQueryDB = db
	isQueryRunning.Store(true)
	activeQueryMutex.Unlock()

	if table != nil {
		table.Clear()
		table.SetBorders(false)
		table.SetCell(0, 0, tview.NewTableCell("[yellow::b]Executing query in background... [aqua](Ctrl+C / Esc: Cancel)[-::-]").
			SetAlign(tview.AlignCenter).
			SetSelectable(false))
	}
	UpdateFooterRunningQuery(0)

	startTime := time.Now()
	fkTargetDB := activeGridDBName
	fkTargetTable := activeGridObject

	// Live progress ticker
	tickerDone := make(chan struct{})
	go func() {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-tickerDone:
				return
			case t := <-ticker.C:
				elapsed := t.Sub(startTime)
				app.QueueUpdateDraw(func() {
					if isQueryRunning.Load() {
						UpdateFooterRunningQuery(elapsed)
						if table != nil {
							table.SetCell(0, 0, tview.NewTableCell(fmt.Sprintf("[yellow::b]Executing query... (%0.1fs) [aqua::b](Ctrl+C / Esc: Cancel)[-::-]", elapsed.Seconds())).
								SetAlign(tview.AlignCenter).
								SetSelectable(false))
						}
					}
				})
			}
		}
	}()

	// Background worker
	go func() {
		defer func() {
			if r := recover(); r != nil {
				util.SaveLog(fmt.Sprintf("Query execution panic recovered: %v", r))
			}
			close(tickerDone)
			activeQueryMutex.Lock()
			if thisSeq == atomic.LoadUint64(&activeQuerySequence) {
				activeQueryCancel = nil
				activeQueryDB = nil
				isQueryRunning.Store(false)
			}
			activeQueryMutex.Unlock()
			activeQueryConnID.Store(0)
		}()

		result := &QueryResult{
			IsMutation:    isMutation,
			StatementType: stmtType,
		}

		var tx *sql.Tx
		var conn *sql.Conn
		if !IsAutoCommitMode() {
			var errTx error
			tx, errTx = EnsureActiveTx(ctx, db)
			if errTx != nil {
				result.Duration = time.Since(startTime)
				result.ErrorMessage = "Failed to acquire active transaction: " + errTx.Error()
				app.QueueUpdateDraw(func() {
					renderQueryResult(app, result, table)
					if onComplete != nil {
						onComplete(result)
					}
				})
				return
			}
			if threadID := querySessionPID(ctx, tx); threadID > 0 {
				activeQueryConnID.Store(threadID)
				result.ServerThread = threadID
			}
		} else {
			var errConn error
			conn, errConn = db.Conn(ctx)
			if errConn != nil {
				result.Duration = time.Since(startTime)
				if IsQueryInterruptedError(errConn, ctx) {
					result.IsCanceled = true
				} else {
					result.ErrorMessage = "Failed to acquire database connection: " + errConn.Error()
				}
				app.QueueUpdateDraw(func() {
					renderQueryResult(app, result, table)
					if onComplete != nil {
						onComplete(result)
					}
				})
				return
			}
			defer conn.Close()

			if threadID := querySessionPID(ctx, conn); threadID > 0 {
				activeQueryConnID.Store(threadID)
				result.ServerThread = threadID
			}
		}

		useQueryRows := !isMutation || HasReturningClause(singleSQL)
		if !useQueryRows {
			var execRes sql.Result
			var err error
			if tx != nil {
				execRes, err = tx.ExecContext(ctx, singleSQL)
				if err == nil {
					RecordMutationInTx(singleSQL, "SQL Editor")
				}
			} else {
				execRes, err = conn.ExecContext(ctx, singleSQL)
			}
			duration := time.Since(startTime)
			result.Duration = duration

			if err != nil {
				if IsQueryInterruptedError(err, ctx) {
					result.IsCanceled = true
				} else {
					result.ErrorMessage = err.Error()
				}
			} else {
				if rowsAff, errAff := execRes.RowsAffected(); errAff == nil {
					result.RowsAffected = rowsAff
				}
				if lastID, errID := execRes.LastInsertId(); errID == nil && lastID > 0 {
					result.LastInsertID = lastID
				}
			}
		} else {
			var rows *sql.Rows
			var err error
			if tx != nil {
				rows, err = tx.QueryContext(ctx, singleSQL)
				if err == nil && isMutation {
					RecordMutationInTx(singleSQL, "SQL Editor")
				}
			} else {
				rows, err = conn.QueryContext(ctx, singleSQL)
			}
			duration := time.Since(startTime)
			result.Duration = duration

			if err != nil {
				if IsQueryInterruptedError(err, ctx) {
					result.IsCanceled = true
				} else {
					result.ErrorMessage = err.Error()
				}
			} else {
				defer rows.Close()
				scanRowsToQueryResult(ctx, rows, result)
				if fkTargetDB != "" && fkTargetTable != "" && !result.IsCanceled && result.ErrorMessage == "" {
					result.ForeignKeys = GetCachedForeignKeys(ctx, db, fkTargetDB, fkTargetTable)
				}
			}
		}

		// Update UI on main thread safely
		app.QueueUpdateDraw(func() {
			if thisSeq != atomic.LoadUint64(&activeQuerySequence) {
				return
			}
			renderQueryResult(app, result, table)
			if onComplete != nil {
				onComplete(result)
			}
		})
	}()
}

// formatScannedCell converts arbitrary driver-returned values (MySQL RawBytes or pgx Go types)
// into a display string and NULL indicator without dropping non-byte types like bool/time/UUID.
func formatScannedCell(v interface{}) (string, bool) {
	if v == nil {
		return "", true
	}
	switch val := v.(type) {
	case []byte:
		if val == nil {
			return "", true
		}
		return string(val), false
	case string:
		return val, false
	case time.Time:
		if val.Nanosecond() != 0 {
			return val.Format("2006-01-02 15:04:05.999999"), false
		}
		return val.Format("2006-01-02 15:04:05"), false
	case [16]byte:
		return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", val[0:4], val[4:6], val[6:8], val[8:10], val[10:16]), false
	default:
		return fmt.Sprintf("%v", val), false
	}
}

// scanRowsToQueryResult consumes sql.Rows into structured QueryResult cells, preserving NULL/EMPTY badges.
func scanRowsToQueryResult(ctx context.Context, rows *sql.Rows, result *QueryResult) {
	if rows == nil || result == nil {
		return
	}
	cols, err := rows.Columns()
	if err != nil {
		result.ErrorMessage = err.Error()
		return
	}
	result.Columns = cols
	if len(cols) == 0 {
		return
	}

	rawAny := make([]interface{}, len(cols))
	scanValues := make([]interface{}, len(cols))
	for i := range rawAny {
		scanValues[i] = &rawAny[i]
	}

	for rows.Next() {
		if ctx.Err() == context.Canceled {
			result.IsCanceled = true
			break
		}
		if scanErr := rows.Scan(scanValues...); scanErr != nil {
			if IsQueryInterruptedError(scanErr, ctx) {
				result.IsCanceled = true
				break
			}
			continue
		}

		rowStrings := make([]string, len(cols))
		rawRow := make([]*string, len(cols))
		for i := range rawAny {
			sVal, isNull := formatScannedCell(rawAny[i])
			if isNull {
				rawRow[i] = nil
				rowStrings[i] = "[gray::i]NULL[-::-]"
			} else {
				cp := sVal
				rawRow[i] = &cp
				if sVal == "" {
					rowStrings[i] = "[gray::i]EMPTY[-::-]"
				} else {
					rowStrings[i] = tview.Escape(sVal)
				}
			}
		}
		result.Rows = append(result.Rows, rowStrings)
		result.RawRows = append(result.RawRows, rawRow)
	}
	if rows.Err() != nil {
		if IsQueryInterruptedError(rows.Err(), ctx) {
			result.IsCanceled = true
		} else if result.ErrorMessage == "" {
			result.ErrorMessage = rows.Err().Error()
		}
	}
	result.RowCount = len(result.Rows)
}
