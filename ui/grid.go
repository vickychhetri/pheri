// ui/grid.go
package ui

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mysql-tui/dbs"
	"mysql-tui/phhistory"
	"mysql-tui/util"
	"strings"
	"sync"
	"time"
)

var isEditingEnabled bool = false

var currentGridPage int = 0
var gridPageSize int = 100
var activeGridQuery string = ""
var activeGridObject string = ""
var activeGridObjectType string = ""
var activeGridDBName string = ""
var activeGridDB *sql.DB = nil

var (
	pkCache      = make(map[string][]string)
	pkCacheMutex sync.RWMutex
)

// ClearPrimaryKeyCache clears cached primary key metadata (called on DB switch or tests).
func ClearPrimaryKeyCache() {
	pkCacheMutex.Lock()
	pkCache = make(map[string][]string)
	pkCacheMutex.Unlock()
}

// GetPrimaryKeyColumns dynamically fetches and caches primary key column names
func GetPrimaryKeyColumns(db *sql.DB, dbName, tableName string) ([]string, error) {
	if db == nil || dbName == "" || tableName == "" {
		return nil, nil
	}

	cacheKey := string(activeEngine()) + ":" + dbName + "." + activeTableQualifier(dbName, activeGridSchema) + "." + tableName
	pkCacheMutex.RLock()
	if cols, ok := pkCache[cacheKey]; ok {
		pkCacheMutex.RUnlock()
		return cols, nil
	}
	pkCacheMutex.RUnlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	var cols []string
	var err error
	if activeEngine() == dbs.EnginePostgres {
		cols, err = fetchPrimaryKeyColumns(ctx, db, dbName, activeGridSchema, tableName)
		if err != nil {
			return nil, err
		}
	} else {
		query := `
		SELECT COLUMN_NAME
		FROM INFORMATION_SCHEMA.COLUMNS
		WHERE TABLE_SCHEMA = ?
		  AND TABLE_NAME = ?
		  AND COLUMN_KEY = 'PRI'
		ORDER BY ORDINAL_POSITION
		`
		rows, qErr := db.QueryContext(ctx, query, dbName, tableName)
		if qErr != nil {
			return nil, qErr
		}
		defer rows.Close()

		for rows.Next() {
			var col string
			if err := rows.Scan(&col); err == nil {
				cols = append(cols, col)
			}
		}
	}

	pkCacheMutex.Lock()
	pkCache[cacheKey] = cols
	pkCacheMutex.Unlock()

	return cols, nil
}

func GetPrimaryKeyColumn(db *sql.DB, dbName, tableName string) (string, error) {
	cols, err := GetPrimaryKeyColumns(db, dbName, tableName)
	if err != nil || len(cols) == 0 {
		return "", err
	}
	return cols[0], nil
}

// openTableOrView initializes browse/sort state for a selected table or view and loads page 0.
func openTableOrView(app *tview.Application, db *sql.DB, queryBox *tview.TextArea, dataTable *tview.Table, dbName, objName, objType string) {
	clearBatchResultTabs()
	activeGridObject = objName
	activeGridObjectType = objType
	activeGridDBName = dbName
	currentGridPage = 0

	query := BuildBrowseQuery(dbName, objName, "", SortNone, gridPageSize, 0)
	activeGridSort.Reset(query, true)
	ClearNavHistory()
	setEditorText(queryBox, query)
	util.SaveLog(objType + ": " + query)
	phhistory.SaveQuery(query, dbName)

	err := ExecuteQuery(app, db, query, dataTable)
	if err != nil {
		showErrorModal(app, mainFlex, "Executing Fail: "+err.Error())
	}

	if objType == "TABLE" {
		isEditingEnabled = true
		_ = EnableCellEditing(app, dataTable, db, dbName, objName)
	} else {
		isEditingEnabled = false
	}
	if app != nil {
		app.SetFocus(dataTable)
	}
}

func renderQueryResult(app *tview.Application, res *QueryResult, table *tview.Table) {
	if table == nil {
		return
	}
	table.Clear()
	table.SetBorders(false)

	if res.IsCanceled {
		titleStr := fmt.Sprintf(" [ Query Result: Aborted (%s) ] ", res.Duration.Round(time.Millisecond))
		table.SetTitle(titleStr).SetTitleAlign(tview.AlignLeft).SetBorder(true)
		var threadInfo string
		if res.ServerThread > 0 {
			threadInfo = fmt.Sprintf(" [gray](%s PID/Thread %d canceled on server)[-]", activeEngine().DisplayName(), res.ServerThread)
		}
		table.SetCell(0, 0, tview.NewTableCell(fmt.Sprintf("[yellow::b]Query execution canceled by user (Ctrl+C / Esc) [white](aborted after %s)[-::-]%s", res.Duration.Round(time.Millisecond), threadInfo)).
			SetAlign(tview.AlignCenter).
			SetSelectable(false))
		updateFooterText(fmt.Sprintf("Query canceled after %s%s", res.Duration.Round(time.Millisecond), strings.TrimPrefix(threadInfo, " ")))
		setupTableInputCapture(app, table)
		return
	}

	if res.ErrorMessage != "" {
		titleStr := " [ Query Result: Error ] "
		table.SetTitle(titleStr).SetTitleAlign(tview.AlignLeft).SetBorder(true)
		table.SetCell(0, 0, tview.NewTableCell("[red::b]Error: "+res.ErrorMessage).
			SetAlign(tview.AlignLeft).
			SetSelectable(false))
		updateFooterText("Query failed: " + res.ErrorMessage)
		setupTableInputCapture(app, table)
		return
	}

	if res.IsMutation {
		titleType := res.StatementType
		if titleType == "" {
			titleType = "Mutation"
		}
		titleStr := fmt.Sprintf(" [ %s: %d rows affected (%s) ] ",
			titleType, res.RowsAffected, res.Duration.Round(time.Microsecond))
		table.SetTitle(titleStr).SetTitleAlign(tview.AlignLeft).SetBorder(true)

		insertInfo := ""
		if res.LastInsertID > 0 {
			insertInfo = fmt.Sprintf("  [gray]│[-]  Last Insert ID: [aqua::b]%d[-::-]", res.LastInsertID)
		}
		table.SetCell(0, 0, tview.NewTableCell(fmt.Sprintf("[lime::b]Query OK, %d row(s) affected [white](Execution time: %s)[-::-]%s",
			res.RowsAffected, res.Duration.Round(time.Microsecond), insertInfo)).
			SetAlign(tview.AlignCenter).
			SetSelectable(false))

		footerInsertInfo := ""
		if res.LastInsertID > 0 {
			footerInsertInfo = fmt.Sprintf(", Last Insert ID: %d", res.LastInsertID)
		}
		updateFooterText(fmt.Sprintf("Query OK, %d row(s) affected (%s)%s",
			res.RowsAffected, res.Duration.Round(time.Microsecond), footerInsertInfo))
		setupTableInputCapture(app, table)
		return
	}

	// Cache original unsorted result for fallback in-memory sorting (e.g. SHOW, DESCRIBE)
	activeGridSort.mu.Lock()
	if activeGridSort.Direction == SortNone {
		activeGridSort.OriginalResult = cloneQueryResultForSort(res)
	}
	sortCol := activeGridSort.Column
	sortDir := activeGridSort.Direction
	restoreRow := activeGridSort.PendingRestoreRow
	restoreCol := activeGridSort.PendingRestoreCol
	activeGridSort.PendingRestoreRow = -1
	activeGridSort.PendingRestoreCol = -1
	activeGridSort.mu.Unlock()

	if res.ForeignKeys != nil {
		activeGridForeignKeys = res.ForeignKeys
	} else {
		activeGridForeignKeys = nil
	}

	fkNavMutex.Lock()
	navRestoreRow := pendingNavRestoreRow
	navRestoreCol := pendingNavRestoreCol
	pendingNavRestoreRow = -1
	pendingNavRestoreCol = -1
	fkNavMutex.Unlock()

	// Set column headers with professional styling, sort & FK indicators
	headerStyle := tcell.StyleDefault.
		Background(CurrentTheme.HeaderBg).
		Foreground(CurrentTheme.HeaderFg).
		Bold(true)
	sortedHeaderStyle := tcell.StyleDefault.
		Background(CurrentTheme.HeaderBg).
		Foreground(CurrentTheme.AccentPrimary).
		Bold(true)
	fkHeaderStyle := tcell.StyleDefault.
		Background(CurrentTheme.HeaderBg).
		Foreground(CurrentTheme.AccentInfo).
		Bold(true)

	for i, col := range res.Columns {
		_, isFK := activeGridForeignKeys[col]
		label := " " + col + " "
		style := headerStyle
		if isFK {
			label = fmt.Sprintf(" %s ↗ ", col)
			style = fkHeaderStyle
		}
		if sortCol != "" && col == sortCol && sortDir != SortNone {
			if isFK {
				label = fmt.Sprintf(" %s ↗ %s ", col, sortDir.Indicator())
			} else {
				label = fmt.Sprintf(" %s %s ", col, sortDir.Indicator())
			}
			style = sortedHeaderStyle
		}
		table.SetCell(0, i,
			tview.NewTableCell(label).
				SetStyle(style).
				SetAlign(tview.AlignCenter).
				SetSelectable(true).
				SetReference(col))
	}

	// Set rows with clean theme colors & FK reference highlights
	for rIdx, row := range res.Rows {
		for cIdx, val := range row {
			cellStyle := tcell.StyleDefault.
				Foreground(CurrentTheme.TextPrimary).
				Background(CurrentTheme.SurfaceBg)
			if (rIdx+1)%2 == 0 {
				if CurrentTheme.IsLight {
					cellStyle = cellStyle.Background(tcell.NewRGBColor(241, 245, 249)).
						Foreground(CurrentTheme.TextPrimary)
				} else {
					cellStyle = cellStyle.Foreground(CurrentTheme.TextSecondary)
				}
			}

			var rawVal *string
			if rIdx < len(res.RawRows) && cIdx < len(res.RawRows[rIdx]) {
				rawVal = res.RawRows[rIdx][cIdx]
			}
			colName := ""
			if cIdx < len(res.Columns) {
				colName = res.Columns[cIdx]
			}

			_, isFKCol := activeGridForeignKeys[colName]
			isCellNull := (rIdx < len(res.RawRows) && cIdx < len(res.RawRows[rIdx]) && rawVal == nil) ||
				(rIdx >= len(res.RawRows) && val == "[gray::i]NULL[-::-]")

			displayText := " " + val + " "
			if isFKCol && !isCellNull {
				displayText = " " + val + " ↗ "
				cellStyle = cellStyle.Foreground(CurrentTheme.AccentInfo)
			}

			cell := tview.NewTableCell(displayText).
				SetStyle(cellStyle).
				SetAlign(tview.AlignLeft)

			cell.SetReference(NewGridCell(colName, rawVal))
			table.SetCell(rIdx+1, cIdx, cell)
		}
	}

	table.SetSelectable(true, true)
	if !isEditingEnabled {
		table.SetSelectedFunc(func(row int, column int) {
			if row == 0 {
				triggerColumnSort(app, table, column)
			}
		})
	}

	// Restore selection after FK navigation return or column sort
	if navRestoreCol >= 0 && navRestoreRow >= 0 && navRestoreCol < len(res.Columns) {
		restoreRow = navRestoreRow
		restoreCol = navRestoreCol
	}
	if restoreCol >= 0 && restoreCol < len(res.Columns) {
		maxRow := table.GetRowCount() - 1
		if restoreRow < 0 {
			restoreRow = 0
		} else if restoreRow > maxRow {
			restoreRow = maxRow
		}
		table.Select(restoreRow, restoreCol)
	}

	sortBadge := ""
	if sortCol != "" && sortDir != SortNone {
		sortBadge = fmt.Sprintf(" | Sort: %s %s", sortCol, sortDir.Indicator())
	}
	navBadge := ""
	if depth := NavHistoryDepth(); depth > 0 {
		navBadge = fmt.Sprintf(" | Backspace: Return (%d)", depth)
	}
	titleStr := fmt.Sprintf(" [ Query Results: %d rows | %s | Page %d%s%s ] ",
		res.RowCount, res.Duration.Round(time.Microsecond), currentGridPage+1, sortBadge, navBadge)
	table.SetTitle(titleStr).SetTitleAlign(tview.AlignLeft).SetBorder(true)

	footerMsg := fmt.Sprintf("Fetched %d row(s) in %s", res.RowCount, res.Duration.Round(time.Microsecond))
	if sortCol != "" && sortDir != SortNone {
		footerMsg += fmt.Sprintf(" │ Sorted by %s (%s) — 's'/Enter on header", sortCol, sortDir.SQLKeyword())
	}
	if len(activeGridForeignKeys) > 0 {
		footerMsg += " │ FK '↗': f/Ctrl+J Jump"
	}
	if NavHistoryDepth() > 0 {
		footerMsg += " │ Backspace: Return"
	}
	updateFooterText(footerMsg)
	setupTableInputCapture(app, table)
}

// getHeaderColumnName resolves the underlying SQL column identifier from a header TableCell,
// ignoring directional sort indicators (▲ / ▼), FK markers (↗), and tview formatting tags.
func getHeaderColumnName(headerCell *tview.TableCell) string {
	if headerCell == nil {
		return ""
	}
	if ref, ok := headerCell.GetReference().(string); ok && ref != "" {
		return ref
	}
	clean := strings.TrimSpace(util.StripFormatting(headerCell.Text))
	for _, suffix := range []string{" ▲", " ▼", "▲", "▼", " ↗", "↗"} {
		clean = strings.TrimSuffix(clean, suffix)
	}
	return strings.TrimSpace(clean)
}

// triggerForeignKeyJump follows the foreign key relationship of the currently selected Data Grid cell.
// Returns true if the selected column is an FK column (even if NULL/blocked), or false if not an FK column.
func triggerForeignKeyJump(app *tview.Application, table *tview.Table) bool {
	if table == nil || len(activeGridForeignKeys) == 0 {
		return false
	}
	r, c := table.GetSelection()
	if r <= 0 || c < 0 {
		return false
	}
	colName := getHeaderColumnName(table.GetCell(0, c))
	ref, isFK := activeGridForeignKeys[colName]
	if !isFK {
		return false
	}

	if isQueryRunning.Load() {
		updateFooterText("A query is currently running. Cancel it before following foreign key.")
		return true
	}

	cell := table.GetCell(r, c)
	gc := GetGridCellFromTableCell(cell, colName)
	if gc.IsNull() {
		updateFooterText(fmt.Sprintf("Cannot follow NULL foreign key in column '%s'.", colName))
		return true
	}

	if activeGridDB == nil {
		updateFooterText("Database connection is not active.")
		return true
	}

	sortCol, sortDir, _, _ := activeGridSort.Snapshot()
	PushNavBreadcrumb(NavBreadcrumb{
		DBName:        activeGridDBName,
		SchemaName:    activeGridSchema,
		TableName:     activeGridObject,
		ObjectType:    activeGridObjectType,
		Query:         activeGridQuery,
		Page:          currentGridPage,
		CursorRow:     r,
		CursorCol:     c,
		EditingActive: isEditingEnabled,
		SortColumn:    sortCol,
		SortDir:       sortDir,
	})

	targetQuery := util.BuildForeignKeyTargetQueryWithQuote(ref, gc.Value(), quoteIdent, formatSQLLiteral)
	if activeEngine() == dbs.EnginePostgres {
		if ref.ReferencedSchema != "" {
			activeGridSchema = ref.ReferencedSchema
		}
	} else {
		targetDB := ref.ReferencedSchema
		if targetDB == "" {
			targetDB = activeGridDBName
		}
		activeGridDBName = targetDB
	}
	activeGridObject = ref.ReferencedTable
	activeGridObjectType = "TABLE"
	currentGridPage = 0
	activeGridSort.Reset(targetQuery, false)

	if activeSQLEditor != nil {
		activeSQLEditor.SetText(targetQuery)
	}

	isEditingEnabled = true
	_ = EnableCellEditing(app, table, activeGridDB, activeGridDBName, activeGridObject)

	ExecuteQueryAsync(app, activeGridDB, targetQuery, table, func(res *QueryResult) {
		if app != nil {
			app.SetFocus(table)
		}
	})
	return true
}

// navigateBackFromFK pops the top FK navigation breadcrumb and restores the prior table, query, and cursor cell.
func navigateBackFromFK(app *tview.Application, table *tview.Table) bool {
	crumb, ok := PopNavBreadcrumb()
	if !ok {
		return false
	}
	if isQueryRunning.Load() {
		CancelActiveQuery()
	}

	activeGridDBName = crumb.DBName
	activeGridSchema = crumb.SchemaName
	activeGridObject = crumb.TableName
	activeGridObjectType = crumb.ObjectType
	currentGridPage = crumb.Page

	isBrowse := crumb.ObjectType == "TABLE" || crumb.ObjectType == "VIEW"
	activeGridSort.mu.Lock()
	activeGridSort.Column = crumb.SortColumn
	activeGridSort.Direction = crumb.SortDir
	activeGridSort.BaseQuery = crumb.Query
	activeGridSort.IsTableBrowse = isBrowse
	activeGridSort.OriginalResult = nil
	activeGridSort.mu.Unlock()

	fkNavMutex.Lock()
	pendingNavRestoreRow = crumb.CursorRow
	pendingNavRestoreCol = crumb.CursorCol
	fkNavMutex.Unlock()

	if activeSQLEditor != nil {
		activeSQLEditor.SetText(crumb.Query)
	}

	isEditingEnabled = crumb.EditingActive
	if crumb.EditingActive && activeGridDB != nil {
		_ = EnableCellEditing(app, table, activeGridDB, activeGridDBName, activeGridObject)
	}

	if activeGridDB != nil && crumb.Query != "" {
		ExecuteQueryAsync(app, activeGridDB, crumb.Query, table, func(res *QueryResult) {
			if app != nil {
				app.SetFocus(table)
			}
		})
	}
	return true
}

// triggerColumnSort cycles sorting (Unsorted -> ASC -> DESC -> Unsorted) for the specified column
// and re-executes the active query or performs a safe in-memory fallback sort for non-SELECT outputs.
func triggerColumnSort(app *tview.Application, table *tview.Table, col int) {
	if table == nil || col < 0 {
		return
	}
	if isQueryRunning.Load() {
		updateFooterText("A query is currently running. Cancel it before sorting.")
		return
	}
	headerCell := table.GetCell(0, col)
	colName := getHeaderColumnName(headerCell)
	if colName == "" {
		return
	}

	curRow, _ := table.GetSelection()
	activeGridSort.mu.Lock()
	activeGridSort.PendingRestoreRow = curRow
	activeGridSort.PendingRestoreCol = col
	activeGridSort.mu.Unlock()

	newCol, newDir := activeGridSort.Toggle(colName)
	_, _, baseQuery, isBrowse := activeGridSort.Snapshot()

	if isBrowse && activeGridDB != nil && activeGridDBName != "" && activeGridObject != "" {
		currentGridPage = 0
		sortedQuery := BuildBrowseQuery(activeGridDBName, activeGridObject, newCol, newDir, gridPageSize, 0)
		if activeSQLEditor != nil {
			activeSQLEditor.SetText(sortedQuery)
		}
		ExecuteQueryAsync(app, activeGridDB, sortedQuery, table, func(res *QueryResult) {
			if app != nil {
				app.SetFocus(table)
			}
		})
		return
	}

	if rewritten, ok := ApplySortToSQLQuery(baseQuery, newCol, newDir); ok && activeGridDB != nil {
		if activeSQLEditor != nil {
			activeSQLEditor.SetText(rewritten)
		}
		ExecuteQueryAsync(app, activeGridDB, rewritten, table, func(res *QueryResult) {
			if app != nil {
				app.SetFocus(table)
			}
		})
		return
	}

	// Fallback in-memory sort for non-SELECT results (e.g. SHOW, DESCRIBE, EXPLAIN) or offline test tables
	activeGridSort.mu.Lock()
	origRes := activeGridSort.OriginalResult
	activeGridSort.mu.Unlock()
	if origRes != nil {
		sortedRes := SortQueryResultInMemory(origRes, col, newDir)
		renderQueryResult(app, sortedRes, table)
	}
}

func setupTableInputCapture(app *tview.Application, table *tview.Table) {
	table.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if isQueryRunning.Load() {
			if event.Key() == tcell.KeyCtrlC || event.Key() == tcell.KeyEscape {
				CancelActiveQuery()
				return nil
			}
		}

		switch event.Key() {
		case tcell.KeyTab, tcell.KeyEscape:
			if tableList != nil {
				app.SetFocus(tableList)
			}
			return nil

		case tcell.KeyBacktab:
			if activeSQLEditor != nil && activeSQLEditor.Editor != nil {
				app.SetFocus(activeSQLEditor.Editor)
			}
			return nil

		case tcell.KeyCtrlB:
			toggleSidebarVisibility(app)
			return nil

		case tcell.KeyCtrlE:
			if activeGridDB != nil && activeGridDBName != "" {
				ShowExportWizardModal(app, activeGridDB, activeGridDBName)
			}
			return nil

		case tcell.KeyF11:
			app.SetRoot(table, true)
			return nil

		case tcell.KeyCtrlN:
			// Next Page (preserving active sort order)
			if activeGridObjectType == "TABLE" || activeGridObjectType == "VIEW" {
				currentGridPage++
				offset := currentGridPage * gridPageSize
				sortCol, sortDir, _, _ := activeGridSort.Snapshot()
				pageQuery := BuildBrowseQuery(activeGridDBName, activeGridObject, sortCol, sortDir, gridPageSize, offset)
				ExecuteQuery(app, activeGridDB, pageQuery, table)
			}
			return nil

		case tcell.KeyCtrlP:
			// Previous Page (preserving active sort order)
			if currentGridPage > 0 && (activeGridObjectType == "TABLE" || activeGridObjectType == "VIEW") {
				currentGridPage--
				offset := currentGridPage * gridPageSize
				sortCol, sortDir, _, _ := activeGridSort.Snapshot()
				pageQuery := BuildBrowseQuery(activeGridDBName, activeGridObject, sortCol, sortDir, gridPageSize, offset)
				ExecuteQuery(app, activeGridDB, pageQuery, table)
			}
			return nil
		}

		// Cycle sort on active column with 's' or 'S'
		if event.Key() == tcell.KeyRune && (event.Rune() == 's' || event.Rune() == 'S') {
			_, c := table.GetSelection()
			triggerColumnSort(app, table, c)
			return nil
		}

		// Follow Foreign Key relationship with 'f' or 'F'
		if event.Key() == tcell.KeyRune && (event.Rune() == 'f' || event.Rune() == 'F') {
			if !triggerForeignKeyJump(app, table) {
				r, c := table.GetSelection()
				if r <= 0 {
					updateFooterText("Select a non-NULL data cell to follow foreign key.")
				} else {
					colName := getHeaderColumnName(table.GetCell(0, c))
					updateFooterText(fmt.Sprintf("Column '%s' is not a foreign key.", colName))
				}
			}
			return nil
		}

		// Return from FK traversal with Backspace
		if event.Key() == tcell.KeyBackspace || event.Key() == tcell.KeyBackspace2 {
			if navigateBackFromFK(app, table) {
				return nil
			}
		}

		// Insert new row modal with '+' or 'a' / 'A'
		if event.Key() == tcell.KeyRune && (event.Rune() == '+' || event.Rune() == 'a' || event.Rune() == 'A') {
			if ActiveReadOnly {
				showErrorModal(app, mainFlex, "Action Blocked: Active Connection is in READ-ONLY Mode. Row insertion is disabled.")
				return nil
			}
			if activeGridDB == nil || activeGridDBName == "" || activeGridObject == "" || activeGridObjectType != "TABLE" {
				updateFooterText("Select a base TABLE in the sidebar before inserting a new row.")
				return nil
			}
			ShowInsertRowModal(app, activeGridDB, activeGridDBName, activeGridObject, table)
			return nil
		}

		// Delete highlighted row with 'd', 'D', or Delete key
		if event.Key() == tcell.KeyDelete || (event.Key() == tcell.KeyRune && (event.Rune() == 'd' || event.Rune() == 'D')) {
			if ActiveReadOnly {
				showErrorModal(app, mainFlex, "Action Blocked: Active Connection is in READ-ONLY Mode. Row deletion is disabled.")
				return nil
			}
			if activeGridDB == nil || activeGridDBName == "" || activeGridObject == "" || activeGridObjectType != "TABLE" {
				updateFooterText("Select a base TABLE in the sidebar before deleting a row.")
				return nil
			}
			r, _ := table.GetSelection()
			TriggerRowDeleteFlow(app, activeGridDB, activeGridDBName, activeGridObject, table, r)
			return nil
		}

		// Quick Copy All Visible Rows menu (Ctrl+A)
		if event.Key() == tcell.KeyCtrlA {
			if table.GetRowCount() <= 1 {
				updateFooterText("No data rows available to copy.")
				return nil
			}
			ShowCopyAllRowsMenuModal(app, table, activeGridDBName, activeGridObject)
			return nil
		}

		// Quick Copy Row menu (Ctrl+Shift+C, 'c'/'C', or 'y'/'Y')
		isCtrlShiftC := event.Key() == tcell.KeyCtrlC && (event.Modifiers()&tcell.ModShift != 0)
		isCopyRowKey := event.Key() == tcell.KeyRune && (event.Rune() == 'c' || event.Rune() == 'C' || event.Rune() == 'y' || event.Rune() == 'Y')
		if isCtrlShiftC || isCopyRowKey {
			r, _ := table.GetSelection()
			if r <= 0 || r >= table.GetRowCount() {
				updateFooterText("Select a data row to copy.")
				return nil
			}
			ShowCopyRowMenuModal(app, table, activeGridDBName, activeGridObject, r)
			return nil
		}

		// Inspect cell with 'v' or 'V'
		if event.Key() == tcell.KeyRune && (event.Rune() == 'v' || event.Rune() == 'V') {
			r, c := table.GetSelection()
			cell := table.GetCell(r, c)
			if cell != nil {
				colName := getHeaderColumnName(table.GetCell(0, c))
				gc := GetGridCellFromTableCell(cell, colName)
				inspectText := gc.Value()
				if gc.IsNull() {
					inspectText = "(NULL)"
				}
				ShowCellInspectorModal(app, inspectText)
				return nil
			}
		}

		// Jump straight to SQL Editor: 'e', 'E', 'i', 'I'
		if event.Key() == tcell.KeyRune && (event.Rune() == 'e' || event.Rune() == 'E' || event.Rune() == 'i' || event.Rune() == 'I') {
			if activeSQLEditor != nil && activeSQLEditor.Editor != nil {
				app.SetFocus(activeSQLEditor.Editor)
				return nil
			}
		}

		// Ctrl+J on an FK cell follows FK; otherwise Ctrl+Enter / Ctrl+J commits active transaction if pending
		if event.Key() == tcell.KeyCtrlJ {
			if triggerForeignKeyJump(app, table) {
				return nil
			}
		}
		if (event.Key() == tcell.KeyEnter && (event.Modifiers()&tcell.ModCtrl != 0)) || event.Key() == tcell.KeyCtrlJ {
			if GetUncommittedTxCount() > 0 {
				if count, err := CommitActiveTx(app); err == nil && count > 0 {
					updateFooterText(fmt.Sprintf("Committed %d mutation(s) to database.", count))
				}
				return nil
			}
		}

		// Jump to Result Tabs in multi-statement batch mode ('[' / ']', Alt+Left / Alt+Right)
		if event.Key() == tcell.KeyRune && event.Rune() == '[' {
			if cycleBatchResultTab(app, table, -1) {
				return nil
			}
		}
		if event.Key() == tcell.KeyRune && event.Rune() == ']' {
			if cycleBatchResultTab(app, table, 1) {
				return nil
			}
		}
		if event.Key() == tcell.KeyLeft && (event.Modifiers()&tcell.ModAlt != 0) {
			if cycleBatchResultTab(app, table, -1) {
				return nil
			}
		}
		if event.Key() == tcell.KeyRight && (event.Modifiers()&tcell.ModAlt != 0) {
			if cycleBatchResultTab(app, table, 1) {
				return nil
			}
		}

		// Allow all other keys (F1-F12, Ctrl+R, Ctrl+B, Ctrl+E, Ctrl+H, Ctrl+Q, ':', arrows, Enter) to pass through
		return event
	})
}

// Enable editing and database update with support for composite keys and keyless tables
func EnableCellEditing(app *tview.Application, table *tview.Table, db *sql.DB, dbName, tableName string) error {
	table.SetSelectable(true, true)
	table.SetSelectedStyle(tcell.StyleDefault.
		Background(tcell.ColorWhite).
		Foreground(tcell.ColorBlack))

	table.SetSelectedFunc(func(row int, column int) {
		if row == 0 {
			triggerColumnSort(app, table, column)
			return
		}
		if !isEditingEnabled {
			return
		}

		if ActiveReadOnly {
			showErrorModal(app, mainFlex, "Action Blocked: Active Connection is in READ-ONLY Mode. Inline cell editing is disabled.")
			return
		}

		cell := table.GetCell(row, column)
		columnName := getHeaderColumnName(table.GetCell(0, column))
		gridCell := GetGridCellFromTableCell(cell, columnName)

		isNULL := gridCell.IsNull()
		cachedText := ""
		if !isNULL {
			cachedText = gridCell.Value()
		}

		statusView := tview.NewTextView().
			SetDynamicColors(true).
			SetTextAlign(tview.AlignLeft)

		updateStatusText := func() {
			if isNULL {
				statusView.SetText(" Mode: [yellow::b][X] SQL NULL (Will save as NULL)[-::-]  │  [aqua]Ctrl+N[-]: Value Mode  │  [aqua]Ctrl+E[-]: Empty \"\"  │  [lime]Enter[-]: Save  │  [white]Esc[-]: Cancel")
			} else if cachedText == "" {
				statusView.SetText(" Mode: [cyan::b][ ] Empty String (\"\")[-::-]  │  [aqua]Ctrl+N[-]: Set to NULL  │  [lime]Enter[-]: Save  │  [white]Esc[-]: Cancel")
			} else {
				statusView.SetText(" Mode: [lime::b][ ] Literal Value[-::-]  │  [aqua]Ctrl+N[-]: Set to NULL  │  [aqua]Ctrl+E[-]: Empty \"\"  │  [lime]Enter[-]: Save  │  [white]Esc[-]: Cancel")
			}
		}
		updateStatusText()

		textArea := tview.NewTextArea()
		textArea.SetBorder(true)
		StyleBox(textArea.Box, fmt.Sprintf("Edit Cell: %s.%s", tableName, columnName), true)
		if isNULL {
			textArea.SetPlaceholder("SQL NULL (Press Ctrl+N or start typing to enter literal value)")
			textArea.SetText("", false)
		} else {
			textArea.SetText(cachedText, true)
		}

		textArea.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
			switch event.Key() {
			case tcell.KeyCtrlN:
				isNULL = !isNULL
				if isNULL {
					cachedText = textArea.GetText()
					textArea.SetText("", false)
					textArea.SetPlaceholder("SQL NULL (Press Ctrl+N or start typing to enter literal value)")
				} else {
					textArea.SetText(cachedText, true)
				}
				updateStatusText()
				return nil

			case tcell.KeyCtrlE:
				isNULL = false
				cachedText = ""
				textArea.SetText("", false)
				updateStatusText()
				return nil

			case tcell.KeyEnter:
				if !isEditingEnabled {
					modal := tview.NewModal().
						SetText("Not allowed to update in Run Query mode").
						AddButtons([]string{"OK"}).
						SetDoneFunc(func(buttonIndex int, buttonLabel string) {
							layout := CreateLayoutWithFooter(app, mainFlex)
							app.SetRoot(layout, true)
							util.SetFocusWithBorder(app, table)
						})
					app.SetRoot(modal, false)
					return nil
				}

				var valToSave *string
				if !isNULL {
					text := textArea.GetText()
					valToSave = &text
				}

				var updateQuery string
				var queryArgs []interface{}
				if valToSave == nil {
					queryArgs = append(queryArgs, nil)
				} else {
					queryArgs = append(queryArgs, *valToSave)
				}

				pkCols, _ := GetPrimaryKeyColumns(db, dbName, tableName)
				whereSQL, whereArgs, usedPK, whereErr := buildRowWhereClauseWithMeta(table, row, pkCols, activeEngine(), 2)
				if whereErr != nil {
					showErrorModal(app, mainFlex, "Cannot update row: "+whereErr.Error())
					return nil
				}
				queryArgs = append(queryArgs, whereArgs...)

				targetTable := quoteActiveTable(dbName, activeGridSchema, tableName)
				if activeEngine().SupportsLimitInDML() {
					updateQuery = fmt.Sprintf("UPDATE %s SET %s = %s WHERE %s LIMIT 1",
						targetTable,
						quoteIdent(columnName),
						placeholder(1),
						whereSQL)
				} else if usedPK {
					updateQuery = fmt.Sprintf("UPDATE %s SET %s = %s WHERE %s",
						targetTable,
						quoteIdent(columnName),
						placeholder(1),
						whereSQL)
				} else {
					updateQuery = fmt.Sprintf("UPDATE %s SET %s = %s WHERE ctid = (SELECT ctid FROM %s WHERE %s LIMIT 1)",
						targetTable,
						quoteIdent(columnName),
						placeholder(1),
						targetTable,
						whereSQL)
				}

				ctxExec, cancelExec := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancelExec()

				if !IsAutoCommitMode() {
					tx, txErr := EnsureActiveTx(ctxExec, db)
					if txErr != nil {
						util.SaveLog("Tx error: " + txErr.Error())
						showErrorModal(app, mainFlex, "Transaction failed: "+txErr.Error())
						return nil
					}
					_, execErr := tx.ExecContext(ctxExec, updateQuery, queryArgs...)
					if execErr != nil {
						util.SaveLog("Update error: " + execErr.Error())
						showErrorModal(app, mainFlex, "Update failed: "+execErr.Error())
						return nil
					}
					RecordMutationInTx(updateQuery, "Grid Cell Edit")
				} else {
					_, execErr := db.ExecContext(ctxExec, updateQuery, queryArgs...)
					if execErr != nil {
						util.SaveLog("Update error: " + execErr.Error())
						showErrorModal(app, mainFlex, "Update failed: "+execErr.Error())
						return nil
					}
				}

				gridCell.RawValue = valToSave
				cell.SetText(" " + gridCell.DisplayText() + " ")
				cell.SetReference(gridCell)

				fullQuery := phhistory.ReplacePlaceholders(updateQuery, queryArgs...)
				phhistory.SaveQuery(fullQuery, dbName)
				util.SaveLog(fullQuery)

				layout := CreateLayoutWithFooter(app, mainFlex)
				app.SetRoot(layout, true)
				util.SetFocusWithBorder(app, table)
				updateFooterText(fmt.Sprintf("Cell updated successfully in %s.%s.", tableName, columnName))
				return nil

			case tcell.KeyEscape:
				layout := CreateLayoutWithFooter(app, mainFlex)
				app.SetRoot(layout, true)
				util.SetFocusWithBorder(app, table)
				return nil

			default:
				if event.Key() == tcell.KeyRune && isNULL {
					isNULL = false
					updateStatusText()
				}
			}
			return event
		})

		modal := tview.NewFlex().
			SetDirection(tview.FlexRow).
			AddItem(statusView, 1, 0, false).
			AddItem(textArea, 0, 1, true)

		app.SetRoot(modal, true).SetFocus(textArea)
	})

	return nil
}
