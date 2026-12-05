# PHERI-24: Deadlock & Engine Lock Inspector (`:deadlock`)

- **Task Code**: `PHERI-24`
- **Feature Name**: InnoDB Deadlock & Engine Inspector (`:deadlock`)
- **Category**: Diagnostics
- **Priority**: `P2 - Medium`
- **Status**: `Completed`
- **Target Files**: `ui/deadlock.go`, `ui/tools.go`, `ui/footer.go`, `ui/input_capture.go`, `ui/help.go`, `ui/deadlock_test.go`
- **GitHub Issue**: [#39](https://github.com/vickychhetri/pheri/issues/39)

---

## 1. Reason of Adding

Users diagnosing production lock contention or concurrency deadlocks previously had to run `SHOW ENGINE INNODB STATUS` (MySQL) or ad-hoc `pg_locks`/`pg_stat_activity` joins (PostgreSQL) manually outside Pheri and sift through noisy multi-kilobyte text.

### Operational Improvements:
1. **MySQL InnoDB Deadlock Parser**: Extracts `LATEST DETECTED DEADLOCK` timestamp, victim transaction (`WE ROLL BACK TRANSACTION`), per-transaction SQL statements, held & waiting record locks, live lock waits (`performance_schema.data_lock_waits`), and engine health counters (`History list length`, `Buffer pool hit rate`, `Active Lock-Waiting Trx`, `Row Operations`).
2. **PostgreSQL Lock & Blocker Inspector**: Uses `pg_catalog.pg_blocking_pids`, `pg_stat_activity`, and `pg_locks` to highlight active Waiter ↔ Blocker chains, long `idle in transaction` lock holders, `pg_stat_database.deadlocks`/`conflicts`, lock GUCs (`deadlock_timeout`, `lock_timeout`, `log_lock_waits`), and a full `pg_locks` lock matrix.
3. **Graceful Privilege Fallback**: On MySQL accounts missing `PROCESS` privilege (`Error 1227`), degrades gracefully to `SHOW GLOBAL STATUS LIKE 'Innodb_%'` counters with clear remediation hints.

---

## 2. Technical Architecture & Implementation Details

### 1. Core Parser & Extractors (`ui/deadlock.go`)
- `ParseInnoDBStatus(raw)`: Pure parser for `SHOW ENGINE INNODB STATUS` that isolates named sections and extracts structured `DeadlockTransaction` and `EngineCounter` slices.
- `fetchDeadlockReport(ctx, db)`: Branches on `activeEngine()` (`dbs.EnginePostgres` vs `dbs.EngineMySQL`).
- `RenderDeadlockReport(report, colorize)`: Formats the parsed report with `tview.Escape` safety when `colorize == true` and clean plain text for clipboard export.

### 2. Modal & Keybinding Wiring (`ui/tools.go`, `ui/footer.go`, `ui/input_capture.go`, `ui/help.go`)
- `showDeadlockInspectorModal(app, db)`: Runs `fetchDeadlockReport` asynchronously with a 5-second timeout and updates UI via `app.QueueUpdateDraw`.
- Entry points: `:deadlock`, `:locks`, `:innodb`, `:engine` commands and `Ctrl+L` outside text inputs.
- Modal keys: `w` toggle Parsed Report vs Raw Engine Output / `pg_locks` Matrix, `c` copy to clipboard, `r` refresh, `p` jump to Process Manager (`ShowProcessListModal`), `Esc`/`q`/`Enter` close.

---

## 3. Verification & Automated Testing

### Unit Tests (`ui/deadlock_test.go`):
- `TestParseInnoDBStatus_WithDeadlock`: Verifies victim identification, multi-line SQL extraction, held/waited locks, and engine counters.
- `TestParseInnoDBStatus_NoDeadlock`: Verifies clean status handling when no deadlock section exists.
- `TestFetchDeadlockReport_MySQL`: Verifies `SHOW ENGINE INNODB STATUS`, `data_lock_waits`, and `Error 1227` privilege fallback.
- `TestFetchDeadlockReport_Postgres`: Verifies `pg_stat_database`, GUC timeouts, `pg_blocking_pids` blocker/waiter chains, long `idle in transaction` detection, and `pg_locks` matrix formatting.
- `TestRenderDeadlockReport_EscapingAndPlain`: Verifies `tview.Escape` dynamic-color protection and plain clipboard formatting.
- `TestShowDeadlockModalAndCommands`: Verifies nil-DB guard and `:deadlock` / `:locks` / `:innodb` / `:engine` command routing.
