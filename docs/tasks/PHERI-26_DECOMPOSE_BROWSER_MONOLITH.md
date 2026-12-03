# PHERI-26: Decompose browser.go Monolith

- **Task Code**: `PHERI-26`
- **Feature Name**: Decompose browser.go Monolith
- **Category**: Architecture
- **Priority**: `P1 - High`
- **Status**: `Completed (Phase 1 of 2)`
- **Target Files**: `ui/browser.go`, `ui/query_exec.go`, `ui/batch_results.go`, `ui/grid.go`, `ui/sidebar.go`, `ui/export_full.go`, `ui/editor_suggest.go`, `ui/explain.go`, `ui/modals.go`, `ui/input_capture.go`, `ui/schemaddl/`, `ui/export.go`
- **GitHub Issue**: [#41](https://github.com/vickychhetri/pheri/issues/41)

---

## 1. Reason of Adding

`ui/browser.go` had grown to **4,933 lines and 55 functions**. The roadmap figure of 3,621 lines was already out of date. The file mixed the query engine, batch execution, result grid, sidebar search, DDL extraction, export, the EXPLAIN analyzer and global key handling. That made reviews slow, merge conflicts frequent, and the code hard to unit-test.

### Operational Improvements:
1. **Focused Files**: `browser.go` is now 894 lines: the shared widgets/state plus the `UseDatabase` layout builder. Every other concern lives in its own file of 150–910 lines (§2).
2. **First Real Subpackage**: DDL extraction and `CREATE` builders moved to `ui/schemaddl`. This package has no UI dependencies and its own unit tests.
3. **No Behaviour Change in the Split**: The split moves whole declarations with their comments. No function body was edited, apart from qualifying calls to the moved `schemaddl` functions.
4. **Two Edge-Case Bugs Fixed** (found while testing `schemaddl`; both predate this task):
   - `GetTriggerDDL` / `GetEventDDL` put names inside backticks without escaping them. A database, trigger or event name containing a backtick (legal in MySQL) produced broken SQL. Both now use `util.QuoteIdentifier`.
   - When `SHOW CREATE` returned a NULL definition (for example, when the account lacks privileges), the DDL viewer showed the literal text `<nil>`. It now returns `ErrNoDDL` with a readable message. The duplicated `getDDLFromShowCreate` (an exact copy of `GetDDL`) was removed, so the fix lives in one place.
5. **Guard Against Regression**: `TestNoUIDependencies` fails the build if `schemaddl` ever imports `tview`, `tcell` or `ui`.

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
| `export_full.go` | 894 | `exportAllObjects`, `startFullDatabaseExport`, `exportTableDDLAndDataAsync`, `showExportResultsModal`, `fileBrowser` |
| `editor_suggest.go` | 166 | SQL templates, keywords, `getSQLSuggestions`, `showSuggestionBox` |
| `explain.go` | 400 | `showExplainModal`, `getExplainQueryOutput`, `buildIndexRecommendationText` |
| `modals.go` | 154 | `showErrorModal`, `showSchemaInspectorModal`, `showHelpModal`, `stripFormatting` |
| `input_capture.go` | 232 | `isInputFocused`, `setupGlobalInputCapture` |

- The split was done with a throwaway `go/ast` tool, not by hand. Each top-level declaration was moved together with the comments preceding it, each file's imports were computed from the identifiers it actually uses, and the output was run through `go/format`.
- **Byte check**: the tool verified that every byte of the original file after the import block was written to exactly one output file. Nothing was dropped or duplicated.

### 2. `ui/schemaddl` subpackage
- Contains `ExeQueryToData`, `GetDDL`, `GetTriggerDDL`, `GetEventDDL`, `MapSQLType`, `EscapeString`, `ErrNoDDL`, plus the internal `buildCreateFunctionSQL` and `buildCreateProcedureSQL`, and the `RoutineMetadata` / `Parameter` types.
- It was identified as dependency-free by compiling each split file on its own as a separate package. `schema_ddl.go` was the only file with zero references to `ui` state.
- Callers in `browser.go`, `sidebar.go`, `export.go` and `export_full.go` now call `schemaddl.X(...)`.
- The package is named `schemaddl` rather than `ddl` because `ddl` is used as a local variable 48 times in `ui`.

### 3. Documentation
- `docs/01_ARCHITECTURE_AND_DESIGN.md`: updated the directory tree, the UI-layer diagram and the `ui/` responsibilities.
- `docs/05_DATA_GRID_AND_CELL_EDITING.md` and `docs/PHERI_COMPLETE_GUIDE.md`: updated references to where the grid lives.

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
