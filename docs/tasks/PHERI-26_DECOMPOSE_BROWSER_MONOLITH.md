# PHERI-26: Decompose browser.go Monolith

- **Task Code**: `PHERI-26`
- **Feature Name**: Decompose browser.go Monolith
- **Category**: Architecture
- **Priority**: `P1 - High`
- **Status**: `In Progress`
- **Phase**: 1 of 2 delivered (file split + `ui/schemaddl`); phase 2 (`ui/grid`, `ui/sidebar`, `ui/state`) is blocked on PHERI-27
- **Target Files**: `ui/browser.go`, `ui/query_exec.go`, `ui/batch_results.go`, `ui/grid.go`, `ui/sidebar.go`, `ui/export_full.go`, `ui/explain.go`, `ui/modals.go`, `ui/input_capture.go`, `ui/schemaddl/`, `ui/export.go`
- **GitHub Issue**: [#41](https://github.com/vickychhetri/pheri/issues/41)

---

## 1. Reason of Adding

`ui/browser.go` had grown to **4,933 lines and 55 functions**. The roadmap figure of 3,621 lines was already out of date. The file mixed the query engine, batch execution, result grid, sidebar search, DDL extraction, export, the EXPLAIN analyzer and global key handling. That made reviews slow, merge conflicts frequent, and the code hard to unit-test.

### Operational Improvements:
1. **Focused Files**: `browser.go` is now 894 lines: the shared widgets/state plus the `UseDatabase` layout builder. Every other concern lives in its own file of 140–910 lines (§2).
2. **First Real Subpackage**: DDL extraction and `CREATE` builders moved to `ui/schemaddl`. This package has no UI dependencies and its own unit tests.
3. **No Behaviour Change in the Split**: The split moves whole declarations with their comments. No function body was edited, apart from qualifying calls to the moved `schemaddl` functions.
4. **Edge-Case Bugs Fixed** (found by the new tests; all predate this task):
   - `GetTriggerDDL` / `GetEventDDL` put names inside backticks without escaping them. A database, trigger or event name containing a backtick (legal in MySQL) produced broken SQL. Both now use `util.QuoteIdentifier`.
   - When `SHOW CREATE` returned a NULL definition (for example, when the account lacks privileges), the DDL viewer showed the literal text `<nil>`. It now returns `ErrNoDDL` with a readable message. The duplicated `getDDLFromShowCreate` (an exact copy of `GetDDL`) was removed, so the fix lives in one place.
   - `fileBrowser` (opened from the import screen) showed a `<..>` entry at a Windows drive root (`C:\`) that led back to the same directory. It now compares against the parent directory instead of `"/"`.
   - After a `.sql` file was picked in `fileBrowser`, the editor was focused and then `SetRoot` immediately took the focus away again. The root is now set first.
   - **Ctrl+H (History) never worked.** tcell reports Ctrl+H as `KeyBackspace` (both are 8), and the global handler's "never hijack Backspace" rule ran first. Ctrl+H is now checked before that rule, but only when tcell reports the Ctrl modifier and no text input is focused, so a plain Backspace still deletes. This works on Windows (classic console and Windows Terminal). On most Linux/macOS terminals Ctrl+H and Backspace send the identical byte and tcell reports it without Ctrl, so it stays a Backspace there; `:history` works everywhere. The equally unreachable **Alt+Backspace → rollback** condition was removed rather than enabled, because it was undocumented, is word-delete in editors, and would put discarding a transaction one keystroke away. Rollback remains on Shift+F10 / F22 / `:rollback`.
5. **Dead Code Removed** (about 300 lines with no callers; Go does not flag unused package-level functions):
   - `editor_suggest.go` (`getSQLSuggestions`, `showSuggestionBox`, `sqlKeywords`, `sqlTemplates`)
   - `listFilesWithExtensions` and `showExportResultsModal` (`export_full.go`)
   - `showHelpModal` and `stripFormatting` (`modals.go`)

   `showExportResultsModal` (result-set export to CSV/JSON/Markdown/INSERT) was only ever a fallback for Ctrl+E when no database was active, and lost even that caller in `94ce378`. `docs/05` §5 described it under Ctrl+E and has been corrected: Ctrl+E opens the Export Wizard.
6. **Guard Against Regression**: `TestNoUIDependencies` fails the build if `schemaddl` ever imports `tview`, `tcell` or `ui`.

### Why Phase 1 stops short of `ui/grid`, `ui/sidebar`, `ui/state`
The issue proposes moving the grid and sidebar into subpackages. Measurement showed this is blocked by shared package-level state. `browser.go` declares about 37 globals, and many are used across the `ui` package: `mainFlex` in 11 other files, `dataTable` in 4, `tableList` in 4, `activeGrid*` in 3. In the other direction, the grid code calls `updateFooterText`, `CurrentTheme`, `showErrorModal` and others that live in `ui`. A `ui/grid` package would therefore need to import `ui` while `ui` imports `ui/grid`, which Go does not allow.

Breaking that cycle means moving the shared state into an explicit, injectable struct, which is exactly **PHERI-27 (Centralized AppState Context)**. Phase 2 (`ui/state`, `ui/grid`, `ui/sidebar`) should follow PHERI-27. Doing it first would have required exporting dozens of globals and adding callback plumbing that PHERI-27 would then rewrite.

---

## 2. Technical Architecture & Implementation Details

### 1. File Split (`ui/`, same package)

| File | Lines | Contents |
| :--- | ---: | :--- |
| `browser.go` | 894 | Shared widgets/state (`mainFlex`, `dataTable`, `tableList`, `allTables`, …), `DBObject`, `setEditorText`, `UseDatabase` |
| `query_exec.go` | 394 | `ExecuteQuery`, `ExecuteQueryAsync`, `CancelActiveQuery`, `IsQueryInterruptedError`, `QueryResult`, `scanRowsToQueryResult` |
| `batch_results.go` | 434 | `executeBatchAsync`, `executeBatchChunk`, `finishBatchExecution`, result tab bar rendering and switching |
| `grid.go` | 912 | `renderQueryResult`, paging state, `triggerColumnSort`, FK jump/back, `setupTableInputCapture`, `EnableCellEditing`, primary key cache |
| `sidebar.go` | 174 | `filterTableList`, search state, `toggleSidebarVisibility` |
| `export_full.go` | 761 | `exportAllObjects`, `startFullDatabaseExport`, `exportTableDDLAndDataAsync`, `fileBrowser` |
| `explain.go` | 400 | `showExplainModal`, `getExplainQueryOutput`, `buildIndexRecommendationText` |
| `modals.go` | 142 | `showErrorModal`, `showSchemaInspectorModal` |
| `input_capture.go` | 233 | `isInputFocused`, `setupGlobalInputCapture` |

The split initially produced ten files. `editor_suggest.go` was then deleted as dead code (item 5 above), leaving nine.

- The split was done with a throwaway `go/ast` tool, not by hand. Each top-level declaration was moved together with the comments preceding it, each file's imports were computed from the identifiers it actually uses, and the output was run through `go/format`.
- **Byte check**: the tool verified that every byte of the original file after the import block was written to exactly one output file. Nothing was dropped or duplicated.

### 2. `ui/schemaddl` subpackage
- Contains `ExeQueryToData`, `GetDDL`, `GetTriggerDDL`, `GetEventDDL`, `MapSQLType`, `EscapeString`, `ErrNoDDL`, plus the internal `buildCreateFunctionSQL` and `buildCreateProcedureSQL`, and the `RoutineMetadata` / `Parameter` types.
- It was identified as dependency-free by compiling each split file on its own as a separate package. `schema_ddl.go` was the only file with zero references to `ui` state.
- Callers in `browser.go`, `sidebar.go`, `export.go` and `export_full.go` now call `schemaddl.X(...)`.
- The package is named `schemaddl` rather than `ddl` because `ddl` is used as a local variable 48 times in `ui`.

### 3. Documentation
- `docs/01_ARCHITECTURE_AND_DESIGN.md`: updated the directory tree, the UI-layer diagram and the `ui/` responsibilities.
- `docs/05_DATA_GRID_AND_CELL_EDITING.md` and `docs/PHERI_COMPLETE_GUIDE.md`: updated references to where the grid lives. `docs/05` §5 now describes what Ctrl+E actually opens.
- `docs/09_KEYBOARD_SHORTCUTS_AND_COMMANDS.md`: noted that Ctrl+H depends on the terminal reporting Ctrl, and that `:history` always works.

---

## 3. Verification & Automated Testing

### Unit Tests Added:
- `ui/schemaddl/schemaddl_test.go`:
  - `TestEscapeString`: empty input, quotes, backslash before a quote, newline/CR/tab, NUL, Ctrl+Z, multibyte text, and an injection-shaped input
  - `TestMapSQLType`: mixed case, unknown types, and untrimmed input
  - `TestBuildCreateProcedureSQL`: definer split (including a host containing `@`), default `IN` mode, trailing comma removal, no parameters
  - `TestNoUIDependencies`: enforces the no-UI rule for the package
- `ui/schemaddl/ddl_reader_test.go`: these run against an in-test `database/sql` driver that serves canned rows and records each query, so no MySQL server is needed.
  - `TestGetDDL_EdgeCases`: `[]byte` / string / non-string / **NULL** / empty DDL, too few columns, no rows, query error
  - `TestGetTriggerAndEventDDL_QuoteIdentifiers`: exact SQL sent, including names with **backticks**, spaces and dots
  - `TestExeQueryToData_EdgeCases`: procedure with NULL parameter name/mode, routine not found, unsupported routine type, metadata query failure, parameter query failure
- Tests for the newly split files (`ui/fakedb_test.go` is a small in-test SQL driver):
  - `sidebar_test.go`: `filterTableList` with every type prefix, spacing, case, unknown prefixes, `db:` filtering, and an empty object list; `toggleSidebarVisibility` with and without the workspace
  - `input_capture_test.go`: `isInputFocused`; the global key handler's editing keys, idle/editor/running-query Ctrl+C and Esc, rune shortcuts while typing, Ctrl+B, the table shortcuts with nothing open, unhandled keys, and Ctrl+H (opens History only with Ctrl held outside inputs; a plain key 8 still deletes; Alt+Backspace passes through)
  - `explain_test.go`: index advisor for an optimal plan, a single problem, all problems, and no table names; `getExplainQueryOutput` with rows, NULLs, no rows, and a query error
  - `export_full_test.go`: `fileBrowser` ordering and filtering, loading a file, navigating into and out of a directory, the filesystem root, and an unreadable directory
  - `browser_test.go`: `setEditorText` with no editor, one editor, both editors, and empty text
  - The `ui` suite passes when run repeatedly with `-shuffle=on`, so these tests don't leak global state into each other.
- The full existing `ui` suite (query async, batch execution, grid cells, export, connect, help, …) passes unchanged. This is the main evidence that the split changed no behaviour.

### Commands Executed:
```powershell
go build ./...
go vet ./ui/...
go test ./...
go build -ldflags="-s -w" -o pheri.exe .
```
`go vet` reports only the existing warning in `ui/query_async_test.go`, which this change does not touch.

### Reviewing the Diff:
Most of the diff is moved code. To make moved lines show up distinctly from changed ones:
```powershell
git diff --color-moved=dimmed-zebra main -- ui/
```

### Manual End-to-End Check:
1. Connect, open a table, page with `Ctrl+N` / `Ctrl+P`, and sort a column.
2. Run a multi-statement script and switch result tabs.
3. Edit a cell, jump through a foreign key and back.
4. Filter the sidebar with `table:` and `db:`, and collapse it with `Ctrl+B`.
5. Export a database (`Ctrl+W`), open EXPLAIN (`F5`), and check the trigger/event DDL viewer.
