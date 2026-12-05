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

const sampleInnoDBWithDeadlock = `
=====================================
2026-12-04 14:22:10 0x7f8b1c002700 INNODB MONITOR OUTPUT
=====================================
Per second averages calculated from the last 10 seconds
----------
SEMAPHORES
----------
OS WAIT ARRAY INFO: reservation count 14
--Thread 140231 has waited at row0lock.cc line 123 for 0.00 seconds
Mutex spin waits 5, rounds 15, OS waits 1
------------------------
LATEST DETECTED DEADLOCK
------------------------
2026-12-04 14:21:58 0x7f8b1c002700
*** (1) TRANSACTION:
TRANSACTION 42159, ACTIVE 3 sec starting index read
mysql tables in use 1, locked 1
LOCK WAIT 2 lock struct(s), heap size 1136, 1 row lock(s)
MySQL thread id 18, OS thread handle 140235, query id 991 localhost root updating
UPDATE accounts
SET balance = balance - 100
WHERE id = 2
*** (1) HOLDS THE LOCK(S):
RECORD LOCKS space id 12 page no 4 n bits 72 index PRIMARY of table ` + "`bank`.`accounts`" + ` trx id 42159 lock_mode X locks rec but not gap
*** (1) WAITING FOR THIS LOCK TO BE GRANTED:
RECORD LOCKS space id 12 page no 4 n bits 72 index PRIMARY of table ` + "`bank`.`accounts`" + ` trx id 42159 lock_mode X locks rec but not gap waiting

*** (2) TRANSACTION:
TRANSACTION 42160, ACTIVE 2 sec starting index read
mysql tables in use 1, locked 1
3 lock struct(s), heap size 1136, 2 row lock(s), undo log entries 1
MySQL thread id 19, OS thread handle 140236, query id 995 localhost root updating
UPDATE accounts SET balance = balance + 50 WHERE id = 1
*** (2) HOLDS THE LOCK(S):
RECORD LOCKS space id 12 page no 4 n bits 72 index PRIMARY of table ` + "`bank`.`accounts`" + ` trx id 42160 lock_mode X locks rec but not gap
*** (2) WAITING FOR THIS LOCK TO BE GRANTED:
RECORD LOCKS space id 12 page no 4 n bits 72 index PRIMARY of table ` + "`bank`.`accounts`" + ` trx id 42160 lock_mode X locks rec but not gap waiting
*** WE ROLL BACK TRANSACTION (2)
------------
TRANSACTIONS
------------
Trx id counter 42165
Purge done for trx's n:o < 42150 undo n:o < 0 state: running but idle
History list length 14
---TRX HAS BEEN WAITING 4 SEC FOR THIS LOCK TO BE GRANTED:
--------
FILE I/O
--------
Pending normal aio reads: [0, 0, 0, 0]
----------------------
BUFFER POOL AND MEMORY
----------------------
Total large memory allocated 137428992
Buffer pool size   8192
Free buffers       6120
Database pages     2048
Modified db pages  12
Buffer pool hit rate 998 / 1000, young-making rate 0 / 1000 not 0 / 1000
--------------
ROW OPERATIONS
--------------
2 queries inside InnoDB, 0 queries in queue
1 read views open inside InnoDB
0.00 inserts/s, 1.50 updates/s, 0.00 deletes/s, 12.00 reads/s
----------------------------
END OF INNODB MONITOR OUTPUT
============================
`

const sampleInnoDBClean = `
=====================================
2026-12-04 14:25:00 0x7f8b1c002700 INNODB MONITOR OUTPUT
=====================================
------------
TRANSACTIONS
------------
History list length 2
----------------------
BUFFER POOL AND MEMORY
----------------------
Free buffers       8000
Modified db pages  0
Buffer pool hit rate 1000 / 1000
--------------
ROW OPERATIONS
--------------
0 queries inside InnoDB, 0 queries in queue
----------------------------
END OF INNODB MONITOR OUTPUT
============================
`

func TestParseInnoDBStatus_WithDeadlock(t *testing.T) {
	rep := ParseInnoDBStatus(sampleInnoDBWithDeadlock)
	if rep.InnoDBTimestamp != "2026-12-04 14:21:58 0x7f8b1c002700" {
		t.Fatalf("unexpected deadlock timestamp: %q", rep.InnoDBTimestamp)
	}
	if rep.VictimTrxNumber != "2" {
		t.Fatalf("expected victim tx 2, got %q", rep.VictimTrxNumber)
	}
	if len(rep.DeadlockTxs) != 2 {
		t.Fatalf("expected 2 deadlock transactions, got %d", len(rep.DeadlockTxs))
	}

	tx1, tx2 := rep.DeadlockTxs[0], rep.DeadlockTxs[1]
	if tx1.IsVictim || !tx2.IsVictim {
		t.Fatalf("victim flag mismatch: tx1=%v tx2=%v", tx1.IsVictim, tx2.IsVictim)
	}
	if tx1.TrxID != "42159" || tx2.TrxID != "42160" {
		t.Fatalf("unexpected trx IDs: %q, %q", tx1.TrxID, tx2.TrxID)
	}
	if !strings.Contains(tx1.SQL, "SET balance = balance - 100") {
		t.Fatalf("tx1 multi-line SQL not parsed: %q", tx1.SQL)
	}
	if !strings.Contains(tx2.SQL, "SET balance = balance + 50") {
		t.Fatalf("tx2 SQL not parsed: %q", tx2.SQL)
	}
	if len(tx1.HoldsLocks) != 1 || len(tx1.WaitingLocks) != 1 || len(tx2.WaitingLocks) != 1 {
		t.Fatalf("unexpected held/waiting lock counts: %+v / %+v", tx1, tx2)
	}

	foundHLL, foundHit, foundWait := false, false, false
	for _, c := range rep.Counters {
		if c.Name == "History List Length" && c.Value == "14" {
			foundHLL = true
		}
		if c.Name == "Hit Rate" && strings.Contains(c.Value, "998 / 1000") {
			foundHit = true
		}
		if c.Name == "Active Lock-Waiting Trx" && c.Value == "1" && c.Status == "WARN" {
			foundWait = true
		}
	}
	if !foundHLL || !foundHit || !foundWait {
		t.Fatalf("expected engine counters missing: %+v", rep.Counters)
	}
}

func TestParseInnoDBStatus_NoDeadlock(t *testing.T) {
	rep := ParseInnoDBStatus(sampleInnoDBClean)
	if len(rep.DeadlockTxs) != 0 {
		t.Fatalf("expected 0 deadlock transactions, got %d", len(rep.DeadlockTxs))
	}
	if len(rep.Notices) == 0 || !strings.Contains(rep.Notices[0], "No recent InnoDB deadlocks") {
		t.Fatalf("expected clean deadlock notice, got: %+v", rep.Notices)
	}
}

func TestFetchDeadlockReport_MySQL(t *testing.T) {
	prevEngine := ActiveEngine
	t.Cleanup(func() { ActiveEngine = prevEngine })
	ActiveEngine = dbs.EngineMySQL

	db := newFakeSQLDB(t,
		fakeQueryResult{
			match: "SHOW ENGINE INNODB STATUS",
			cols:  []string{"Type", "Name", "Status"},
			rows:  [][]driver.Value{{"InnoDB", "", sampleInnoDBWithDeadlock}},
		},
		fakeQueryResult{
			match: "data_lock_waits",
			cols:  []string{"waiter_pid", "req_mode", "lock_target", "wait_secs", "waiter_sql", "blocker_pid", "held_mode", "blocker_sql"},
			rows: [][]driver.Value{
				{"31", "X,REC_NOT_GAP", "bank.accounts", "6", "UPDATE accounts SET balance = 0 WHERE id = 1", "19", "X,REC_NOT_GAP", "UPDATE accounts SET balance = 1 WHERE id = 1"},
			},
		},
	)

	rep, err := fetchDeadlockReport(context.Background(), db)
	if err != nil {
		t.Fatalf("fetchDeadlockReport failed: %v", err)
	}
	if len(rep.DeadlockTxs) != 2 || len(rep.LiveWaits) != 1 {
		t.Fatalf("expected 2 deadlock txs and 1 live wait, got txs=%d waits=%d", len(rep.DeadlockTxs), len(rep.LiveWaits))
	}
	if rep.LiveWaits[0].WaiterPID != "31" || rep.LiveWaits[0].BlockerPID != "19" {
		t.Fatalf("unexpected live lock wait row: %+v", rep.LiveWaits[0])
	}

	// Privilege error (1227) must gracefully fall back to SHOW GLOBAL STATUS
	privDB := newFakeSQLDB(t,
		fakeQueryResult{
			match: "SHOW ENGINE INNODB STATUS",
			err:   errors.New("Error 1227 (42000): Access denied; you need the PROCESS privilege"),
		},
		fakeQueryResult{
			match: "SHOW GLOBAL STATUS LIKE 'Innodb_%'",
			cols:  []string{"Variable_name", "Value"},
			rows: [][]driver.Value{
				{"Innodb_row_lock_current_waits", "2"},
				{"Innodb_deadlocks", "5"},
			},
		},
	)
	privRep, err := fetchDeadlockReport(context.Background(), privDB)
	if err != nil {
		t.Fatalf("expected privilege fallback without fatal error, got: %v", err)
	}
	if !privRep.PrivilegeError || len(privRep.Counters) != 2 {
		t.Fatalf("expected PrivilegeError=true and 2 fallback counters, got: %+v", privRep)
	}
}

func TestFetchDeadlockReport_Postgres(t *testing.T) {
	prevEngine := ActiveEngine
	t.Cleanup(func() { ActiveEngine = prevEngine })
	ActiveEngine = dbs.EnginePostgres

	db := newFakeSQLDB(t,
		fakeQueryResult{
			match: "pg_stat_database",
			cols:  []string{"deadlocks", "conflicts", "rollbacks", "temp_files", "stats_reset"},
			rows:  [][]driver.Value{{int64(3), int64(1), int64(14), int64(2), "2026-12-01 00:00:00+00"}},
		},
		fakeQueryResult{match: "SHOW deadlock_timeout", cols: []string{"deadlock_timeout"}, rows: [][]driver.Value{{"1s"}}},
		fakeQueryResult{match: "SHOW lock_timeout", cols: []string{"lock_timeout"}, rows: [][]driver.Value{{"0"}}},
		fakeQueryResult{match: "SHOW log_lock_waits", cols: []string{"log_lock_waits"}, rows: [][]driver.Value{{"on"}}},
		fakeQueryResult{
			match: "pg_blocking_pids",
			cols:  []string{"w_pid", "w_user", "w_state", "w_dur", "w_sql", "b_pid", "b_user", "b_state", "b_sql", "target", "req_mode", "held_mode"},
			rows: [][]driver.Value{
				{"204", "app", "active", "12", "UPDATE public.orders SET status='paid' WHERE id=9", "188", "admin", "idle in transaction", "SELECT * FROM public.orders WHERE id=9 FOR UPDATE", "public.orders", "ExclusiveLock", "RowShareLock"},
			},
		},
		fakeQueryResult{
			match: "state LIKE 'idle in transaction%'",
			cols:  []string{"pid", "user", "state", "dur", "query"},
			rows: [][]driver.Value{
				{"188", "admin", "idle in transaction", "25", "BEGIN; UPDATE orders SET total = 10 WHERE id = 9"},
			},
		},
		fakeQueryResult{
			match: "FROM pg_catalog.pg_locks l",
			cols:  []string{"pid", "user", "locktype", "relation", "mode", "granted", "state"},
			rows: [][]driver.Value{
				{"204", "app", "tuple", "public.orders", "ExclusiveLock", false, "active"},
				{"188", "admin", "relation", "public.orders", "RowShareLock", true, "idle in transaction"},
			},
		},
	)

	rep, err := fetchDeadlockReport(context.Background(), db)
	if err != nil {
		t.Fatalf("postgres fetchDeadlockReport failed: %v", err)
	}
	if rep.Engine != dbs.EnginePostgres {
		t.Fatalf("expected postgres engine, got %s", rep.Engine)
	}
	if len(rep.LiveWaits) != 1 || rep.LiveWaits[0].LockTarget != "public.orders" {
		t.Fatalf("unexpected live waits: %+v", rep.LiveWaits)
	}
	if len(rep.IdleInTxHolders) != 1 || !strings.Contains(rep.IdleInTxHolders[0], "PID 188") {
		t.Fatalf("unexpected idle-in-tx holders: %+v", rep.IdleInTxHolders)
	}
	if !strings.Contains(rep.RawDetail, "WAITING") || !strings.Contains(rep.RawDetail, "public.orders") {
		t.Fatalf("expected pg_locks matrix with WAITING row, got:\n%s", rep.RawDetail)
	}
}

func TestRenderDeadlockReport_EscapingAndPlain(t *testing.T) {
	rep := ParseInnoDBStatus(sampleInnoDBWithDeadlock)
	plain := RenderDeadlockReport(rep, false)
	for _, want := range []string{
		"ENGINE LOCK & DEADLOCK INSPECTOR (MySQL)",
		"LATEST DETECTED INNODB DEADLOCK",
		"WE ROLL BACK TRANSACTION (2)",
		"TRANSACTION (2) [TrxID: 42160] — ROLLED BACK VICTIM",
		"History List Length",
	} {
		if !strings.Contains(plain, want) {
			t.Fatalf("plain report missing %q:\n%s", want, plain)
		}
	}

	colored := RenderDeadlockReport(rep, true)
	if !strings.Contains(colored, tview.Escape("[TrxID: 42160]")) {
		t.Fatalf("expected tview-escaped brackets in colored report:\n%s", colored)
	}
}

func TestShowDeadlockModalAndCommands(t *testing.T) {
	prevDB := activeGridDB
	prevFooter := footerBar
	t.Cleanup(func() {
		activeGridDB = prevDB
		footerBar = prevFooter
	})

	footerBar = tview.NewTextView()
	activeGridDB = nil

	showDeadlockInspectorModal(nil, nil)
	if got := footerBar.GetText(true); !strings.Contains(got, "No active database connection for deadlock inspection") {
		t.Fatalf("expected footer warning for nil DB, got %q", got)
	}

	for _, cmd := range []string{"deadlock", "locks", "innodb", "engine"} {
		footerBar.SetText("")
		handleGlobalCommand(nil, cmd)
		if got := footerBar.GetText(true); !strings.Contains(got, "No active database connection for deadlock inspection") {
			t.Fatalf("command %q did not hit deadlock handler cleanly; footer=%q", cmd, got)
		}
	}
}
