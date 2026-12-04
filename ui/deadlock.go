package ui

import (
	"context"
	"database/sql"
	"fmt"
	"mysql-tui/dbs"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rivo/tview"
)

// DeadlockTransaction describes one participant in an InnoDB deadlock graph.
type DeadlockTransaction struct {
	Number       string
	TrxID        string
	ActiveSecs   string
	StateSummary string
	ThreadInfo   string
	SQL          string
	HoldsLocks   []string
	WaitingLocks []string
	IsVictim     bool
}

// LiveLockWait describes an active blocking relationship between two database sessions.
type LiveLockWait struct {
	WaiterPID     string
	WaiterUser    string
	WaiterState   string
	WaitDuration  string
	WaiterSQL     string
	BlockerPID    string
	BlockerUser   string
	BlockerState  string
	BlockerSQL    string
	LockTarget    string
	RequestedMode string
	HeldMode      string
}

// EngineCounter holds an engine concurrency, deadlock, or buffer counter metric.
type EngineCounter struct {
	Section string
	Name    string
	Value   string
	Status  string // "OK", "WARN", "ALERT"
}

// DeadlockReport normalizes MySQL InnoDB and PostgreSQL deadlock/lock inspection data.
type DeadlockReport struct {
	Engine          dbs.Engine
	CapturedAt      time.Time
	InnoDBTimestamp string
	VictimTrxNumber string
	DeadlockTxs     []DeadlockTransaction
	LiveWaits       []LiveLockWait
	IdleInTxHolders []string
	Counters        []EngineCounter
	Notices         []string
	RawDetail       string
	PrivilegeError  bool
}

var (
	reInnoDBTxHeader = regexp.MustCompile(`^\*\*\*\s+\((\d+)\)\s+TRANSACTION:\s*$`)
	reInnoDBVictim   = regexp.MustCompile(`^\*\*\*\s+WE ROLL BACK TRANSACTION\s+\((\d+)\)`)
	reInnoDBHolds    = regexp.MustCompile(`^\*\*\*\s+\((\d+)\)\s+HOLDS THE LOCK\(S\):`)
	reInnoDBWaiting  = regexp.MustCompile(`^\*\*\*\s+\((\d+)\)\s+WAITING FOR THIS LOCK TO BE GRANTED:`)
)

// isInnoDBDivider checks whether a line is a '---' or '===' InnoDB banner rule.
func isInnoDBDivider(line string) bool {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < 5 {
		return false
	}
	return strings.Trim(trimmed, "-") == "" || strings.Trim(trimmed, "=") == ""
}

// splitInnoDBSections extracts named uppercase sections from SHOW ENGINE INNODB STATUS output.
func splitInnoDBSections(raw string) map[string]string {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	knownHeaders := map[string]bool{
		"BACKGROUND THREAD":                       true,
		"SEMAPHORES":                              true,
		"LATEST DETECTED DEADLOCK":                true,
		"LATEST FOREIGN KEY ERROR":                true,
		"TRANSACTIONS":                            true,
		"FILE I/O":                                true,
		"INSERT BUFFER AND ADAPTIVE HASH INDEX":   true,
		"LOG":                                     true,
		"BUFFER POOL AND MEMORY":                  true,
		"INDIVIDUAL BUFFER POOL INFO":             true,
		"ROW OPERATIONS":                          true,
		"END OF INNODB MONITOR OUTPUT":            true,
	}

	sections := make(map[string]string)
	current := ""
	var buf []string

	flush := func() {
		if current != "" {
			sections[current] = strings.Join(buf, "\n")
		}
		buf = nil
	}

	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if knownHeaders[trimmed] {
			flush()
			current = trimmed
			continue
		}
		if current != "" {
			buf = append(buf, lines[i])
		}
	}
	flush()
	return sections
}

// ParseInnoDBStatus parses SHOW ENGINE INNODB STATUS output into a structured DeadlockReport.
func ParseInnoDBStatus(raw string) *DeadlockReport {
	report := &DeadlockReport{
		Engine:     dbs.EngineMySQL,
		CapturedAt: time.Now(),
		RawDetail:  raw,
	}
	if strings.TrimSpace(raw) == "" {
		report.Notices = append(report.Notices, "Empty engine status output returned by MySQL.")
		return report
	}

	sections := splitInnoDBSections(raw)
	if dlSection, ok := sections["LATEST DETECTED DEADLOCK"]; ok && strings.TrimSpace(dlSection) != "" {
		parseInnoDBDeadlockSection(dlSection, report)
	}
	if len(report.DeadlockTxs) == 0 {
		report.Notices = append(report.Notices, "No recent InnoDB deadlocks recorded in SHOW ENGINE INNODB STATUS.")
	}

	parseInnoDBEngineCounters(sections, report)
	return report
}

func parseInnoDBDeadlockSection(section string, report *DeadlockReport) {
	lines := strings.Split(section, "\n")
	txIndex := make(map[string]int)
	currentTx := ""
	subMode := "" // "meta", "sql", "holds", "waiting"
	var sqlBuf []string

	flushSQL := func() {
		if currentTx == "" || len(sqlBuf) == 0 {
			sqlBuf = nil
			return
		}
		if idx, ok := txIndex[currentTx]; ok {
			joined := strings.TrimSpace(strings.Join(sqlBuf, "\n"))
			if joined != "" {
				if report.DeadlockTxs[idx].SQL != "" {
					report.DeadlockTxs[idx].SQL += "\n" + joined
				} else {
					report.DeadlockTxs[idx].SQL = joined
				}
			}
		}
		sqlBuf = nil
	}

	ensureTx := func(num string) int {
		if idx, ok := txIndex[num]; ok {
			return idx
		}
		txIndex[num] = len(report.DeadlockTxs)
		report.DeadlockTxs = append(report.DeadlockTxs, DeadlockTransaction{Number: num})
		return txIndex[num]
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || isInnoDBDivider(trimmed) {
			continue
		}

		if m := reInnoDBVictim.FindStringSubmatch(trimmed); m != nil {
			flushSQL()
			currentTx = ""
			subMode = ""
			report.VictimTrxNumber = m[1]
			idx := ensureTx(m[1])
			report.DeadlockTxs[idx].IsVictim = true
			continue
		}

		if m := reInnoDBTxHeader.FindStringSubmatch(trimmed); m != nil {
			flushSQL()
			currentTx = m[1]
			subMode = "meta"
			ensureTx(currentTx)
			continue
		}

		if m := reInnoDBHolds.FindStringSubmatch(trimmed); m != nil {
			flushSQL()
			currentTx = m[1]
			subMode = "holds"
			ensureTx(currentTx)
			continue
		}

		if m := reInnoDBWaiting.FindStringSubmatch(trimmed); m != nil {
			flushSQL()
			currentTx = m[1]
			subMode = "waiting"
			ensureTx(currentTx)
			continue
		}

		if currentTx == "" {
			if report.InnoDBTimestamp == "" && !strings.HasPrefix(trimmed, "***") {
				report.InnoDBTimestamp = trimmed
			}
			continue
		}

		idx := txIndex[currentTx]
		switch subMode {
		case "meta":
			if strings.HasPrefix(trimmed, "TRANSACTION ") {
				parseInnoDBTrxMetaLine(trimmed, &report.DeadlockTxs[idx])
			} else if strings.HasPrefix(trimmed, "mysql tables in use") || strings.HasPrefix(trimmed, "LOCK WAIT") || strings.HasPrefix(trimmed, "Trx read view") {
				if report.DeadlockTxs[idx].StateSummary != "" {
					report.DeadlockTxs[idx].StateSummary += " | " + trimmed
				} else {
					report.DeadlockTxs[idx].StateSummary = trimmed
				}
			} else if strings.HasPrefix(trimmed, "MySQL thread id") {
				report.DeadlockTxs[idx].ThreadInfo = trimmed
				subMode = "sql"
			} else {
				sqlBuf = append(sqlBuf, trimmed)
				subMode = "sql"
			}
		case "sql":
			sqlBuf = append(sqlBuf, line)
		case "holds":
			report.DeadlockTxs[idx].HoldsLocks = append(report.DeadlockTxs[idx].HoldsLocks, trimmed)
		case "waiting":
			report.DeadlockTxs[idx].WaitingLocks = append(report.DeadlockTxs[idx].WaitingLocks, trimmed)
		}
	}
	flushSQL()

	if report.VictimTrxNumber != "" {
		if idx, ok := txIndex[report.VictimTrxNumber]; ok {
			report.DeadlockTxs[idx].IsVictim = true
		}
	}
}

func parseInnoDBTrxMetaLine(line string, tx *DeadlockTransaction) {
	// Example: "TRANSACTION 42159, ACTIVE 3 sec starting index read"
	rest := strings.TrimPrefix(line, "TRANSACTION ")
	comma := strings.IndexByte(rest, ',')
	if comma > 0 {
		tx.TrxID = strings.TrimSpace(rest[:comma])
		after := strings.TrimSpace(rest[comma+1:])
		tx.StateSummary = after
		if strings.HasPrefix(after, "ACTIVE ") {
			parts := strings.Fields(after)
			if len(parts) >= 2 {
				tx.ActiveSecs = parts[1] + "s"
			}
		}
		return
	}
	tx.TrxID = strings.TrimSpace(rest)
}

func parseInnoDBEngineCounters(sections map[string]string, report *DeadlockReport) {
	if txSec := sections["TRANSACTIONS"]; txSec != "" {
		activeWaits := strings.Count(txSec, "---TRX HAS BEEN WAITING")
		waitStatus := "OK"
		if activeWaits > 0 {
			waitStatus = "WARN"
		}
		report.Counters = append(report.Counters, EngineCounter{
			Section: "Transactions",
			Name:    "Active Lock-Waiting Trx",
			Value:   strconv.Itoa(activeWaits),
			Status:  waitStatus,
		})
		for _, line := range strings.Split(txSec, "\n") {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "History list length ") {
				val := strings.TrimSpace(strings.TrimPrefix(t, "History list length "))
				status := "OK"
				if n, err := strconv.ParseInt(strings.Fields(val)[0], 10, 64); err == nil && n > 100000 {
					status = "WARN"
				}
				report.Counters = append(report.Counters, EngineCounter{
					Section: "Transactions",
					Name:    "History List Length",
					Value:   val,
					Status:  status,
				})
				break
			}
		}
	}

	if bpSec := sections["BUFFER POOL AND MEMORY"]; bpSec != "" {
		for _, line := range strings.Split(bpSec, "\n") {
			t := strings.TrimSpace(line)
			switch {
			case strings.HasPrefix(t, "Buffer pool hit rate "):
				val := strings.TrimSpace(strings.TrimPrefix(t, "Buffer pool hit rate "))
				report.Counters = append(report.Counters, EngineCounter{
					Section: "Buffer Pool",
					Name:    "Hit Rate",
					Value:   val,
					Status:  "OK",
				})
			case strings.HasPrefix(t, "Modified db pages "):
				val := strings.TrimSpace(strings.TrimPrefix(t, "Modified db pages "))
				report.Counters = append(report.Counters, EngineCounter{
					Section: "Buffer Pool",
					Name:    "Modified DB Pages",
					Value:   val,
					Status:  "OK",
				})
			case strings.HasPrefix(t, "Free buffers "):
				val := strings.TrimSpace(strings.TrimPrefix(t, "Free buffers "))
				report.Counters = append(report.Counters, EngineCounter{
					Section: "Buffer Pool",
					Name:    "Free Buffers",
					Value:   val,
					Status:  "OK",
				})
			}
		}
	}

	if rowSec := sections["ROW OPERATIONS"]; rowSec != "" {
		for _, line := range strings.Split(rowSec, "\n") {
			t := strings.TrimSpace(line)
			if strings.Contains(t, "queries inside InnoDB") {
				report.Counters = append(report.Counters, EngineCounter{
					Section: "Row Operations",
					Name:    "InnoDB Queue",
					Value:   t,
					Status:  "OK",
				})
			} else if strings.Contains(t, "inserts/s") && strings.Contains(t, "reads/s") {
				report.Counters = append(report.Counters, EngineCounter{
					Section: "Row Operations",
					Name:    "Throughput",
					Value:   t,
					Status:  "OK",
				})
			}
		}
	}

	if semSec := sections["SEMAPHORES"]; semSec != "" {
		waits := strings.Count(semSec, "--Thread ")
		if waits > 0 {
			report.Counters = append(report.Counters, EngineCounter{
				Section: "Semaphores",
				Name:    "OS Wait Array Threads",
				Value:   strconv.Itoa(waits),
				Status:  "WARN",
			})
		}
	}
}

func fetchDeadlockReport(ctx context.Context, db *sql.DB) (*DeadlockReport, error) {
	if db == nil {
		return nil, fmt.Errorf("database connection is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if activeEngine() == dbs.EnginePostgres {
		return fetchPostgresDeadlockReport(ctx, db)
	}
	return fetchMySQLDeadlockReport(ctx, db)
}

func isMySQLPrivilegeError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "1227") ||
		strings.Contains(msg, "access denied") ||
		strings.Contains(msg, "process privilege")
}

func fetchMySQLDeadlockReport(ctx context.Context, db *sql.DB) (*DeadlockReport, error) {
	var engType, engName, engStatus sql.NullString
	err := db.QueryRowContext(ctx, "SHOW ENGINE INNODB STATUS").Scan(&engType, &engName, &engStatus)
	var report *DeadlockReport

	if err != nil {
		if !isMySQLPrivilegeError(err) {
			return nil, err
		}
		report = &DeadlockReport{
			Engine:         dbs.EngineMySQL,
			CapturedAt:     time.Now(),
			PrivilegeError: true,
			RawDetail:      err.Error(),
		}
		report.Notices = append(report.Notices,
			"Insufficient privileges for SHOW ENGINE INNODB STATUS (requires PROCESS privilege). Showing fallback InnoDB metrics.")
		appendMySQLFallbackCounters(ctx, db, report)
	} else {
		report = ParseInnoDBStatus(engStatus.String)
	}

	// Best-effort live lock waits (MySQL 8+ performance_schema); silently skipped on MySQL 5.7 or restricted setups.
	appendMySQLLiveLockWaits(ctx, db, report)
	return report, nil
}

func appendMySQLFallbackCounters(ctx context.Context, db *sql.DB, report *DeadlockReport) {
	rows, err := db.QueryContext(ctx, "SHOW GLOBAL STATUS LIKE 'Innodb_%'")
	if err != nil {
		return
	}
	defer rows.Close()

	wanted := map[string]string{
		"Innodb_row_lock_current_waits": "Current Row Lock Waits",
		"Innodb_row_lock_waits":         "Total Row Lock Waits",
		"Innodb_row_lock_time_avg":      "Avg Row Lock Wait (ms)",
		"Innodb_deadlocks":              "InnoDB Deadlocks",
	}
	for rows.Next() {
		var name, val sql.NullString
		if rows.Scan(&name, &val) == nil {
			if label, ok := wanted[name.String]; ok {
				status := "OK"
				if n, pErr := strconv.ParseInt(val.String, 10, 64); pErr == nil && n > 0 && (name.String == "Innodb_row_lock_current_waits" || name.String == "Innodb_deadlocks") {
					status = "ALERT"
				}
				report.Counters = append(report.Counters, EngineCounter{
					Section: "InnoDB Global Status",
					Name:    label,
					Value:   val.String,
					Status:  status,
				})
			}
		}
	}
}

func appendMySQLLiveLockWaits(ctx context.Context, db *sql.DB, report *DeadlockReport) {
	query := `
		SELECT
			CAST(r.trx_mysql_thread_id AS CHAR) AS waiter_pid,
			COALESCE(w.LOCK_MODE, '') AS req_mode,
			COALESCE(CONCAT(COALESCE(w.OBJECT_SCHEMA, ''), '.', COALESCE(w.OBJECT_NAME, '')), '') AS lock_target,
			CAST(GREATEST(TIMESTAMPDIFF(SECOND, COALESCE(r.trx_wait_started, r.trx_started), NOW()), 0) AS CHAR) AS wait_secs,
			COALESCE(r.trx_query, '') AS waiter_sql,
			CAST(b_trx.trx_mysql_thread_id AS CHAR) AS blocker_pid,
			COALESCE(b.LOCK_MODE, '') AS held_mode,
			COALESCE(b_trx.trx_query, '') AS blocker_sql
		FROM performance_schema.data_lock_waits dlw
		JOIN performance_schema.data_locks w ON w.ENGINE_LOCK_ID = dlw.REQUESTING_ENGINE_LOCK_ID
		JOIN performance_schema.data_locks b ON b.ENGINE_LOCK_ID = dlw.BLOCKING_ENGINE_LOCK_ID
		JOIN information_schema.INNODB_TRX r ON r.trx_id = dlw.REQUESTING_ENGINE_TRANSACTION_ID
		JOIN information_schema.INNODB_TRX b_trx ON b_trx.trx_id = dlw.BLOCKING_ENGINE_TRANSACTION_ID
		LIMIT 50
	`
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return
	}
	defer rows.Close()

	for rows.Next() {
		var waitPID, reqMode, target, waitSecs, waitSQL, blockPID, heldMode, blockSQL sql.NullString
		if rows.Scan(&waitPID, &reqMode, &target, &waitSecs, &waitSQL, &blockPID, &heldMode, &blockSQL) == nil {
			report.LiveWaits = append(report.LiveWaits, LiveLockWait{
				WaiterPID:     waitPID.String,
				WaitDuration:  waitSecs.String + "s",
				WaiterSQL:     strings.TrimSpace(waitSQL.String),
				BlockerPID:    blockPID.String,
				BlockerSQL:    strings.TrimSpace(blockSQL.String),
				LockTarget:    strings.Trim(target.String, "."),
				RequestedMode: reqMode.String,
				HeldMode:      heldMode.String,
			})
		}
	}
}

func fetchPostgresDeadlockReport(ctx context.Context, db *sql.DB) (*DeadlockReport, error) {
	report := &DeadlockReport{
		Engine:     dbs.EnginePostgres,
		CapturedAt: time.Now(),
	}

	// 1. Database deadlock & conflict telemetry (pg_stat_database)
	var deadlocks, conflicts, rollbacks, tempFiles int64
	var statsReset sql.NullString
	statErr := db.QueryRowContext(ctx, `
		SELECT
			COALESCE(deadlocks, 0),
			COALESCE(conflicts, 0),
			COALESCE(xact_rollback, 0),
			COALESCE(temp_files, 0),
			COALESCE(stats_reset::text, '')
		FROM pg_catalog.pg_stat_database
		WHERE datname = current_database()
	`).Scan(&deadlocks, &conflicts, &rollbacks, &tempFiles, &statsReset)
	if statErr != nil {
		return nil, statErr
	}

	dlStatus := "OK"
	if deadlocks > 0 {
		dlStatus = "ALERT"
	}
	confStatus := "OK"
	if conflicts > 0 {
		confStatus = "WARN"
	}

	report.Counters = append(report.Counters,
		EngineCounter{Section: "Database Counters", Name: "Deadlocks (current DB)", Value: strconv.FormatInt(deadlocks, 10), Status: dlStatus},
		EngineCounter{Section: "Database Counters", Name: "Recovery Conflicts", Value: strconv.FormatInt(conflicts, 10), Status: confStatus},
		EngineCounter{Section: "Database Counters", Name: "Rolled Back Xacts", Value: strconv.FormatInt(rollbacks, 10), Status: "OK"},
		EngineCounter{Section: "Database Counters", Name: "Temp Files Created", Value: strconv.FormatInt(tempFiles, 10), Status: "OK"},
	)
	if statsReset.String != "" {
		report.Counters = append(report.Counters, EngineCounter{
			Section: "Database Counters", Name: "Stats Reset At", Value: statsReset.String, Status: "OK",
		})
	}

	// 2. Best-effort PostgreSQL lock timeout / deadlock GUC settings
	for _, guc := range []struct {
		setting string
		label   string
	}{
		{"deadlock_timeout", "deadlock_timeout"},
		{"lock_timeout", "lock_timeout"},
		{"log_lock_waits", "log_lock_waits"},
	} {
		var val sql.NullString
		if db.QueryRowContext(ctx, fmt.Sprintf("SHOW %s", guc.setting)).Scan(&val) == nil && val.String != "" {
			report.Counters = append(report.Counters, EngineCounter{
				Section: "Lock Settings",
				Name:    guc.label,
				Value:   val.String,
				Status:  "OK",
			})
		}
	}

	// 3. Live blocking chains (pg_blocking_pids + pg_stat_activity + pg_locks)
	blockQuery := `
		SELECT
			w.pid::text,
			COALESCE(w.usename, ''),
			COALESCE(w.state, ''),
			COALESCE(GREATEST(EXTRACT(EPOCH FROM (now() - COALESCE(w.query_start, w.xact_start)))::int, 0), 0)::text,
			COALESCE(w.query, ''),
			b.pid::text,
			COALESCE(b.usename, ''),
			COALESCE(b.state, ''),
			COALESCE(b.query, ''),
			COALESCE(wl.target, COALESCE(w.wait_event_type || ':' || w.wait_event, 'lock')),
			COALESCE(wl.mode, ''),
			COALESCE(bl.mode, '')
		FROM pg_catalog.pg_stat_activity w
		JOIN LATERAL unnest(pg_catalog.pg_blocking_pids(w.pid)) AS blocker(pid) ON true
		LEFT JOIN pg_catalog.pg_stat_activity b ON b.pid = blocker.pid
		LEFT JOIN LATERAL (
			SELECT
				CASE WHEN l.relation IS NOT NULL THEN l.relation::regclass::text ELSE l.locktype END AS target,
				l.mode
			FROM pg_catalog.pg_locks l
			WHERE l.pid = w.pid AND NOT l.granted
			ORDER BY (l.relation IS NOT NULL) DESC
			LIMIT 1
		) wl ON true
		LEFT JOIN LATERAL (
			SELECT l.mode
			FROM pg_catalog.pg_locks l
			WHERE l.pid = b.pid AND l.granted
			LIMIT 1
		) bl ON true
		WHERE w.pid <> pg_backend_pid()
		ORDER BY w.query_start ASC NULLS LAST
		LIMIT 50
	`
	if bRows, bErr := db.QueryContext(ctx, blockQuery); bErr == nil {
		defer bRows.Close()
		for bRows.Next() {
			var wPID, wUser, wState, wDur, wSQL, bPID, bUser, bState, bSQL, target, reqMode, heldMode sql.NullString
			if bRows.Scan(&wPID, &wUser, &wState, &wDur, &wSQL, &bPID, &bUser, &bState, &bSQL, &target, &reqMode, &heldMode) == nil {
				report.LiveWaits = append(report.LiveWaits, LiveLockWait{
					WaiterPID:     wPID.String,
					WaiterUser:    wUser.String,
					WaiterState:   wState.String,
					WaitDuration:  wDur.String + "s",
					WaiterSQL:     strings.TrimSpace(wSQL.String),
					BlockerPID:    bPID.String,
					BlockerUser:   bUser.String,
					BlockerState:  bState.String,
					BlockerSQL:    strings.TrimSpace(bSQL.String),
					LockTarget:    target.String,
					RequestedMode: reqMode.String,
					HeldMode:      heldMode.String,
				})
			}
		}
	}

	// 4. Long idle-in-transaction lock holders (> 5s)
	idleQuery := `
		SELECT
			pid::text,
			COALESCE(usename, ''),
			COALESCE(state, ''),
			COALESCE(GREATEST(EXTRACT(EPOCH FROM (now() - COALESCE(state_change, xact_start)))::int, 0), 0)::text,
			COALESCE(query, '')
		FROM pg_catalog.pg_stat_activity
		WHERE pid <> pg_backend_pid()
		  AND state LIKE 'idle in transaction%'
		  AND EXTRACT(EPOCH FROM (now() - COALESCE(state_change, xact_start))) >= 5
		ORDER BY xact_start ASC NULLS LAST
		LIMIT 20
	`
	if iRows, iErr := db.QueryContext(ctx, idleQuery); iErr == nil {
		defer iRows.Close()
		for iRows.Next() {
			var pid, user, state, dur, sqlText sql.NullString
			if iRows.Scan(&pid, &user, &state, &dur, &sqlText) == nil {
				qPreview := oneLineSQL(sqlText.String, 90)
				report.IdleInTxHolders = append(report.IdleInTxHolders,
					fmt.Sprintf("PID %s (%s, %s for %ss) — last SQL: %s", pid.String, user.String, state.String, dur.String, qPreview))
			}
		}
	}

	// 5. Full pg_locks matrix (RawDetail)
	report.RawDetail = fetchPostgresLockMatrix(ctx, db)

	// Clear explanatory note about PG historical trace architecture
	report.Notices = append(report.Notices,
		"PostgreSQL writes historical deadlock cycle traces to server logs after deadlock_timeout (pg_stat_database.deadlocks tracks the total count); active blocking chains and lock holders appear live above.")

	return report, nil
}

func fetchPostgresLockMatrix(ctx context.Context, db *sql.DB) string {
	rows, err := db.QueryContext(ctx, `
		SELECT
			l.pid::text,
			COALESCE(a.usename, ''),
			COALESCE(l.locktype, ''),
			COALESCE(CASE WHEN l.relation IS NOT NULL THEN l.relation::regclass::text ELSE '-' END, '-'),
			COALESCE(l.mode, ''),
			l.granted,
			COALESCE(a.state, '')
		FROM pg_catalog.pg_locks l
		LEFT JOIN pg_catalog.pg_stat_activity a ON a.pid = l.pid
		WHERE l.pid <> pg_backend_pid()
		ORDER BY l.granted ASC, l.pid ASC, l.locktype ASC
		LIMIT 150
	`)
	if err != nil {
		return "Failed to inspect pg_catalog.pg_locks: " + err.Error()
	}
	defer rows.Close()

	var sb strings.Builder
	sb.WriteString("POSTGRESQL PG_LOCKS MATRIX (Waiting Locks First)\n")
	sb.WriteString(fmt.Sprintf("%-8s %-14s %-15s %-28s %-24s %-8s %s\n", "PID", "USER", "LOCK_TYPE", "RELATION", "MODE", "GRANTED", "SESSION_STATE"))
	sb.WriteString(strings.Repeat("-", 112) + "\n")

	count := 0
	for rows.Next() {
		var pid, user, ltype, rel, mode, state sql.NullString
		var granted bool
		if rows.Scan(&pid, &user, &ltype, &rel, &mode, &granted, &state) == nil {
			count++
			grantLabel := "YES"
			if !granted {
				grantLabel = "WAITING"
			}
			sb.WriteString(fmt.Sprintf("%-8s %-14s %-15s %-28s %-24s %-8s %s\n",
				truncateCell(pid.String, 8),
				truncateCell(user.String, 14),
				truncateCell(ltype.String, 15),
				truncateCell(rel.String, 28),
				truncateCell(mode.String, 24),
				grantLabel,
				state.String,
			))
		}
	}
	if count == 0 {
		sb.WriteString("(No active locks held by other backend sessions)\n")
	}
	return sb.String()
}

func oneLineSQL(s string, maxLen int) string {
	compact := strings.Join(strings.Fields(s), " ")
	if maxLen > 3 && len(compact) > maxLen {
		return compact[:maxLen-3] + "..."
	}
	return compact
}

func truncateCell(s string, width int) string {
	if len(s) <= width {
		return s
	}
	if width <= 3 {
		return s[:width]
	}
	return s[:width-3] + "..."
}

func dlColor(colorize bool, tag, text string) string {
	if !colorize {
		return text
	}
	return "[" + tag + "]" + tview.Escape(text) + "[-]"
}

// RenderDeadlockReport formats a DeadlockReport for terminal inspection or plain clipboard copy.
func RenderDeadlockReport(report *DeadlockReport, colorize bool) string {
	if report == nil {
		return "No deadlock inspection data available.\n"
	}

	var sb strings.Builder
	engineName := dbs.ParseEngine(string(report.Engine)).DisplayName()
	title := fmt.Sprintf("ENGINE LOCK & DEADLOCK INSPECTOR (%s)", engineName)
	sb.WriteString(dlColor(colorize, "aqua::b", title))
	sb.WriteByte('\n')

	captured := "-"
	if !report.CapturedAt.IsZero() {
		captured = report.CapturedAt.Format("2006-01-02 15:04:05")
	}
	summary := fmt.Sprintf("Captured: %s | Live Blocking Chains: %d | Deadlock Transactions: %d",
		captured, len(report.LiveWaits), len(report.DeadlockTxs))
	sb.WriteString(dlColor(colorize, "gray", summary))
	sb.WriteString("\n\n")

	for _, note := range report.Notices {
		tag := "yellow"
		if report.PrivilegeError {
			tag = "red"
		}
		sb.WriteString("  " + dlColor(colorize, tag, "! "+note) + "\n")
	}
	if len(report.Notices) > 0 {
		sb.WriteByte('\n')
	}

	// Section 1: Live Lock Contention
	sb.WriteString(dlColor(colorize, "yellow::b", "1. LIVE LOCK CONTENTION (Waiter -> Blocker)"))
	sb.WriteByte('\n')
	if len(report.LiveWaits) == 0 {
		sb.WriteString("  " + dlColor(colorize, "lime", "No active blocking lock waits right now.") + "\n\n")
	} else {
		for i, w := range report.LiveWaits {
			header := fmt.Sprintf("  [%d] Waiter PID %s (%s, %s, waiting %s) <-- BLOCKED BY PID %s (%s, %s)",
				i+1, w.WaiterPID, nonEmptyDash(w.WaiterUser), nonEmptyDash(w.WaiterState), nonEmptyDash(w.WaitDuration),
				nonEmptyDash(w.BlockerPID), nonEmptyDash(w.BlockerUser), nonEmptyDash(w.BlockerState))
			sb.WriteString(dlColor(colorize, "red::b", header) + "\n")
			sb.WriteString(fmt.Sprintf("      Target: %s | Requested: %s | Held: %s\n",
				nonEmptyDash(w.LockTarget), nonEmptyDash(w.RequestedMode), nonEmptyDash(w.HeldMode)))
			if w.WaiterSQL != "" {
				sb.WriteString("      Waiting SQL : " + dlColor(colorize, "white", oneLineSQL(w.WaiterSQL, 140)) + "\n")
			}
			if w.BlockerSQL != "" {
				sb.WriteString("      Blocking SQL: " + dlColor(colorize, "aqua", oneLineSQL(w.BlockerSQL, 140)) + "\n")
			}
			sb.WriteByte('\n')
		}
	}

	// Section 2: Idle-in-Transaction risks (PostgreSQL) or Latest Detected Deadlock (MySQL)
	if len(report.IdleInTxHolders) > 0 {
		sb.WriteString(dlColor(colorize, "yellow::b", "2. LONG IDLE-IN-TRANSACTION LOCK HOLDERS (>= 5s)"))
		sb.WriteByte('\n')
		for _, item := range report.IdleInTxHolders {
			sb.WriteString("  " + dlColor(colorize, "yellow", "- "+item) + "\n")
		}
		sb.WriteByte('\n')
	}

	if dbs.ParseEngine(string(report.Engine)) == dbs.EngineMySQL {
		sb.WriteString(dlColor(colorize, "yellow::b", "2. LATEST DETECTED INNODB DEADLOCK"))
		sb.WriteByte('\n')
		if len(report.DeadlockTxs) == 0 {
			sb.WriteString("  " + dlColor(colorize, "gray", "(No deadlock block present in SHOW ENGINE INNODB STATUS)") + "\n\n")
		} else {
			if report.InnoDBTimestamp != "" {
				sb.WriteString("  Timestamp: " + dlColor(colorize, "white::b", report.InnoDBTimestamp) + "\n")
			}
			if report.VictimTrxNumber != "" {
				sb.WriteString("  Victim   : " + dlColor(colorize, "red::b", "WE ROLL BACK TRANSACTION ("+report.VictimTrxNumber+")") + "\n")
			}
			sb.WriteByte('\n')

			for _, tx := range report.DeadlockTxs {
				role := "SURVIVOR"
				roleTag := "lime::b"
				if tx.IsVictim {
					role = "ROLLED BACK VICTIM"
					roleTag = "red::b"
				}
				txTitle := fmt.Sprintf("  TRANSACTION (%s) [TrxID: %s] — %s", tx.Number, nonEmptyDash(tx.TrxID), role)
				sb.WriteString(dlColor(colorize, roleTag, txTitle) + "\n")
				if tx.StateSummary != "" {
					sb.WriteString("    State  : " + dlColor(colorize, "white", tx.StateSummary) + "\n")
				}
				if tx.ThreadInfo != "" {
					sb.WriteString("    Thread : " + dlColor(colorize, "gray", tx.ThreadInfo) + "\n")
				}
				if tx.SQL != "" {
					sb.WriteString("    SQL    : " + dlColor(colorize, "aqua", oneLineSQL(tx.SQL, 160)) + "\n")
				}
				for _, h := range tx.HoldsLocks {
					sb.WriteString("    Holds  : " + dlColor(colorize, "yellow", h) + "\n")
				}
				for _, w := range tx.WaitingLocks {
					sb.WriteString("    Waits  : " + dlColor(colorize, "red", w) + "\n")
				}
				sb.WriteByte('\n')
			}
		}
	}

	// Section 3: Engine Concurrency & Lock Counters
	secNum := "3"
	if dbs.ParseEngine(string(report.Engine)) == dbs.EnginePostgres && len(report.IdleInTxHolders) == 0 {
		secNum = "2"
	}
	sb.WriteString(dlColor(colorize, "yellow::b", secNum+". ENGINE CONCURRENCY & LOCK SUMMARY"))
	sb.WriteByte('\n')
	if len(report.Counters) == 0 {
		sb.WriteString("  " + dlColor(colorize, "gray", "(No engine counters reported)") + "\n")
	} else {
		for _, c := range report.Counters {
			statusTag := "lime"
			if c.Status == "WARN" {
				statusTag = "yellow::b"
			} else if c.Status == "ALERT" {
				statusTag = "red::b"
			}
			line := fmt.Sprintf("  %-22s | %-26s | %-34s | ", c.Section, c.Name, c.Value)
			sb.WriteString(line + dlColor(colorize, statusTag, c.Status) + "\n")
		}
	}

	return sb.String()
}

func nonEmptyDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}
