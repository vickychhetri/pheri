// ui/row_copy.go
package ui

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"mysql-tui/util"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// RowCopyData holds a clean, indicator-free snapshot of a highlighted Data Grid row.
type RowCopyData struct {
	Columns   []string
	Cells     []*GridCell
	DBName    string
	TableName string
}

func extractHeaderColumns(table *tview.Table) ([]string, error) {
	if table == nil {
		return nil, fmt.Errorf("table is nil")
	}
	colCount := table.GetColumnCount()
	if colCount == 0 {
		return nil, fmt.Errorf("table has no columns")
	}
	cols := make([]string, colCount)
	for c := 0; c < colCount; c++ {
		colName := getHeaderColumnName(table.GetCell(0, c))
		if colName == "" {
			colName = fmt.Sprintf("col_%d", c+1)
		}
		cols[c] = colName
	}
	return cols, nil
}

func extractRowWithColumns(table *tview.Table, row int, cols []string, dbName, tableName string) *RowCopyData {
	cells := make([]*GridCell, len(cols))
	for c, colName := range cols {
		cells[c] = GetGridCellFromTableCell(table.GetCell(row, c), colName)
	}
	return &RowCopyData{
		Columns:   cols,
		Cells:     cells,
		DBName:    dbName,
		TableName: tableName,
	}
}

// ExtractRowCopyData reads raw cell values and stripped header column names for the target row.
func ExtractRowCopyData(table *tview.Table, row int, dbName, tableName string) (*RowCopyData, error) {
	if table == nil {
		return nil, fmt.Errorf("table is nil")
	}
	if row <= 0 || row >= table.GetRowCount() {
		return nil, fmt.Errorf("select a valid data row (row %d out of range)", row)
	}
	cols, err := extractHeaderColumns(table)
	if err != nil {
		return nil, err
	}
	return extractRowWithColumns(table, row, cols, dbName, tableName), nil
}

// ExtractAllRowsCopyData reads all visible data rows (rows 1..N-1) from the table.
func ExtractAllRowsCopyData(table *tview.Table, dbName, tableName string) ([]*RowCopyData, error) {
	if table == nil {
		return nil, fmt.Errorf("table is nil")
	}
	rowCount := table.GetRowCount()
	if rowCount <= 1 {
		return nil, fmt.Errorf("no data rows available to copy")
	}
	cols, err := extractHeaderColumns(table)
	if err != nil {
		return nil, err
	}
	rows := make([]*RowCopyData, 0, rowCount-1)
	for r := 1; r < rowCount; r++ {
		rows = append(rows, extractRowWithColumns(table, r, cols, dbName, tableName))
	}
	return rows, nil
}

// toJSONScalar converts a GridCell into an appropriate Go scalar for JSON marshaling,
// preserving NULL as nil, unpadded integers/finite floats as numbers, and strings verbatim.
func toJSONScalar(gc *GridCell) interface{} {
	if gc == nil || gc.IsNull() {
		return nil
	}
	val := gc.Value()
	trimmed := strings.TrimSpace(val)
	if trimmed != "" && trimmed == val {
		hasLeadingZeroInt := len(trimmed) > 1 && trimmed[0] == '0' && trimmed[1] != '.'
		hasNegLeadingZero := strings.HasPrefix(trimmed, "-0") && len(trimmed) > 2 && trimmed[2] != '.'
		if !hasLeadingZeroInt && !hasNegLeadingZero {
			if intVal, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
				return intVal
			}
			if floatVal, err := strconv.ParseFloat(trimmed, 64); err == nil && !math.IsNaN(floatVal) && !math.IsInf(floatVal, 0) {
				if strings.Contains(trimmed, ".") {
					return floatVal
				}
			}
		}
	}
	return val
}

func formatRowJSONObject(data *RowCopyData, indent string) (string, error) {
	if data == nil || len(data.Columns) == 0 {
		return "{}", fmt.Errorf("no row data to format")
	}

	var b strings.Builder
	b.WriteString(indent)
	b.WriteString("{\n")
	fieldIndent := indent + "  "
	for i, col := range data.Columns {
		keyBytes, err := json.Marshal(col)
		if err != nil {
			return "", err
		}
		var scalar interface{}
		if i < len(data.Cells) {
			scalar = toJSONScalar(data.Cells[i])
		}
		valBytes, err := json.Marshal(scalar)
		if err != nil {
			return "", err
		}

		b.WriteString(fieldIndent)
		b.Write(keyBytes)
		b.WriteString(": ")
		b.Write(valBytes)
		if i < len(data.Columns)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteString(indent)
	b.WriteByte('}')
	return b.String(), nil
}

// FormatRowAsJSON formats a Data Grid row as a pretty-printed JSON object preserving column order.
func FormatRowAsJSON(data *RowCopyData) (string, error) {
	return formatRowJSONObject(data, "")
}

// FormatRowsAsJSON formats multiple Data Grid rows as a pretty-printed JSON array preserving column order.
func FormatRowsAsJSON(rows []*RowCopyData) (string, error) {
	if len(rows) == 0 {
		return "[]", fmt.Errorf("no row data to format")
	}
	var b strings.Builder
	b.WriteString("[\n")
	for i, row := range rows {
		obj, err := formatRowJSONObject(row, "  ")
		if err != nil {
			return "", err
		}
		b.WriteString(obj)
		if i < len(rows)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteByte(']')
	return b.String(), nil
}

var tsvSanitizer = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ")

func writeTSVHeader(b *strings.Builder, cols []string) {
	for i, col := range cols {
		if i > 0 {
			b.WriteByte('\t')
		}
		b.WriteString(tsvSanitizer.Replace(col))
	}
}

func writeTSVValues(b *strings.Builder, data *RowCopyData) {
	for i := range data.Columns {
		if i > 0 {
			b.WriteByte('\t')
		}
		if i < len(data.Cells) {
			if data.Cells[i] == nil || data.Cells[i].IsNull() {
				b.WriteString("NULL")
			} else {
				b.WriteString(tsvSanitizer.Replace(data.Cells[i].Value()))
			}
		}
	}
}

// FormatRowAsTSV formats a Data Grid row as tab-separated values, optionally prefixed with column headers.
func FormatRowAsTSV(data *RowCopyData, includeHeader bool) string {
	if data == nil || len(data.Columns) == 0 {
		return ""
	}
	var b strings.Builder
	if includeHeader {
		writeTSVHeader(&b, data.Columns)
		b.WriteByte('\n')
	}
	writeTSVValues(&b, data)
	return b.String()
}

// FormatRowsAsTSV formats multiple Data Grid rows as tab-separated values, optionally prefixed with column headers.
func FormatRowsAsTSV(rows []*RowCopyData, includeHeader bool) string {
	if len(rows) == 0 || len(rows[0].Columns) == 0 {
		return ""
	}
	var b strings.Builder
	if includeHeader {
		writeTSVHeader(&b, rows[0].Columns)
		b.WriteByte('\n')
	}
	for i, row := range rows {
		if i > 0 {
			b.WriteByte('\n')
		}
		writeTSVValues(&b, row)
	}
	return b.String()
}

// FormatRowsAsCSV formats multiple Data Grid rows as RFC-4180 CSV, optionally prefixed with column headers.
func FormatRowsAsCSV(rows []*RowCopyData, includeHeader bool) (string, error) {
	if len(rows) == 0 || len(rows[0].Columns) == 0 {
		return "", fmt.Errorf("no row data to format")
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if includeHeader {
		if err := w.Write(rows[0].Columns); err != nil {
			return "", err
		}
	}
	record := make([]string, len(rows[0].Columns))
	for _, row := range rows {
		for i := range row.Columns {
			if i < len(row.Cells) && row.Cells[i] != nil && !row.Cells[i].IsNull() {
				record[i] = row.Cells[i].Value()
			} else {
				record[i] = "NULL"
			}
		}
		if err := w.Write(record); err != nil {
			return "", err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

// FormatRowsAsSQLInserts formats multiple Data Grid rows as newline-separated SQL INSERT statements.
func FormatRowsAsSQLInserts(rows []*RowCopyData) string {
	if len(rows) == 0 {
		return ""
	}
	stmts := make([]string, 0, len(rows))
	for _, row := range rows {
		if sql := FormatRowAsSQLInsert(row); sql != "" {
			stmts = append(stmts, sql)
		}
	}
	return strings.Join(stmts, "\n")
}

// FormatRowAsSQLInsert formats a Data Grid row as a complete SQL INSERT INTO statement.
func FormatRowAsSQLInsert(data *RowCopyData) string {
	if data == nil || len(data.Columns) == 0 {
		return ""
	}

	tblName := data.TableName
	if tblName == "" {
		tblName = "target_table"
	}
	target := util.QuoteIdentifier(tblName)
	if data.DBName != "" && data.TableName != "" {
		target = fmt.Sprintf("%s.%s", util.QuoteIdentifier(data.DBName), util.QuoteIdentifier(tblName))
	}

	quotedCols := make([]string, len(data.Columns))
	valLiterals := make([]string, len(data.Columns))
	for i, col := range data.Columns {
		quotedCols[i] = util.QuoteIdentifier(col)
		if i < len(data.Cells) && data.Cells[i] != nil && !data.Cells[i].IsNull() {
			valLiterals[i] = util.FormatSQLValueLiteral(data.Cells[i].Value())
		} else {
			valLiterals[i] = "NULL"
		}
	}

	return fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s);",
		target,
		strings.Join(quotedCols, ", "),
		strings.Join(valLiterals, ", "),
	)
}

// ShowCopyRowMenuModal extracts the selected row (and all visible rows) and displays the Quick Copy menu.
func ShowCopyRowMenuModal(app *tview.Application, table *tview.Table, dbName, tableName string, row int) {
	data, err := ExtractRowCopyData(table, row, dbName, tableName)
	if err != nil {
		updateFooterText(err.Error())
		return
	}
	allRows, _ := ExtractAllRowsCopyData(table, dbName, tableName)
	modal := buildCopyModalUI(app, table, data, allRows, row, false)
	if app != nil && modal != nil {
		app.SetRoot(modal, true)
	}
}

// ShowCopyAllRowsMenuModal extracts all visible rows and opens the Quick Copy menu focused on All Rows.
func ShowCopyAllRowsMenuModal(app *tview.Application, table *tview.Table, dbName, tableName string) {
	allRows, err := ExtractAllRowsCopyData(table, dbName, tableName)
	if err != nil {
		updateFooterText(err.Error())
		return
	}
	row := 1
	if table != nil {
		if selRow, _ := table.GetSelection(); selRow > 0 && selRow < table.GetRowCount() {
			row = selRow
		}
	}
	var rowData *RowCopyData
	if row-1 >= 0 && row-1 < len(allRows) {
		rowData = allRows[row-1]
	}
	modal := buildCopyModalUI(app, table, rowData, allRows, row, true)
	if app != nil && modal != nil {
		app.SetRoot(modal, true)
	}
}

type copyFormatOption struct {
	Label      string
	Detail     string
	Shortcut   rune
	FormatName string
	Content    string
	StatusMsg  string
}

// buildCopyRowModalUI constructs the interactive Quick Copy Row menu paired with a live preview pane.
func buildCopyRowModalUI(app *tview.Application, table *tview.Table, data *RowCopyData, row int) *tview.Flex {
	var allRows []*RowCopyData
	if data != nil {
		allRows, _ = ExtractAllRowsCopyData(table, data.DBName, data.TableName)
		if len(allRows) == 0 {
			allRows = []*RowCopyData{data}
		}
	}
	return buildCopyModalUI(app, table, data, allRows, row, false)
}

func buildCopyModalUI(app *tview.Application, table *tview.Table, data *RowCopyData, allRows []*RowCopyData, row int, focusAll bool) *tview.Flex {
	var options []copyFormatOption

	if data != nil {
		jsonText, _ := FormatRowAsJSON(data)
		tsvRowText := FormatRowAsTSV(data, false)
		tsvHeaderText := FormatRowAsTSV(data, true)
		sqlText := FormatRowAsSQLInsert(data)
		options = append(options,
			copyFormatOption{
				Label:      "  [1] JSON Object",
				Detail:     "Pretty-printed JSON object preserving column order & types",
				Shortcut:   '1',
				FormatName: "JSON",
				Content:    jsonText,
				StatusMsg:  fmt.Sprintf("Copied row #%d as JSON to clipboard!", row),
			},
			copyFormatOption{
				Label:      "  [2] TSV Row (Values Only)",
				Detail:     "Tab-separated row ready for Excel / Google Sheets",
				Shortcut:   '2',
				FormatName: "TSV Row",
				Content:    tsvRowText,
				StatusMsg:  fmt.Sprintf("Copied row #%d as TSV Row to clipboard!", row),
			},
			copyFormatOption{
				Label:      "  [3] TSV with Header Row",
				Detail:     "Column headers + tab-separated values for bug reports",
				Shortcut:   '3',
				FormatName: "TSV with Headers",
				Content:    tsvHeaderText,
				StatusMsg:  fmt.Sprintf("Copied row #%d as TSV with Headers to clipboard!", row),
			},
			copyFormatOption{
				Label:      "  [4] SQL INSERT Statement",
				Detail:     "Parameterized-escaped INSERT INTO ... VALUES (...);",
				Shortcut:   '4',
				FormatName: "SQL INSERT",
				Content:    sqlText,
				StatusMsg:  fmt.Sprintf("Copied row #%d as SQL INSERT to clipboard!", row),
			},
		)
	}

	firstAllIdx := len(options)
	if total := len(allRows); total > 0 {
		allJSON, _ := FormatRowsAsJSON(allRows)
		allTSV := FormatRowsAsTSV(allRows, true)
		allCSV, _ := FormatRowsAsCSV(allRows, true)
		allSQL := FormatRowsAsSQLInserts(allRows)
		options = append(options,
			copyFormatOption{
				Label:      fmt.Sprintf("  [5] All Rows (%d) — JSON Array", total),
				Detail:     "Pretty-printed JSON array of all visible grid rows",
				Shortcut:   '5',
				FormatName: "JSON Array",
				Content:    allJSON,
				StatusMsg:  fmt.Sprintf("Copied all %d rows as JSON Array to clipboard!", total),
			},
			copyFormatOption{
				Label:      fmt.Sprintf("  [6] All Rows (%d) — TSV with Headers", total),
				Detail:     "Header + all visible rows (paste directly into Excel / Sheets)",
				Shortcut:   '6',
				FormatName: "TSV",
				Content:    allTSV,
				StatusMsg:  fmt.Sprintf("Copied all %d rows as TSV to clipboard!", total),
			},
			copyFormatOption{
				Label:      fmt.Sprintf("  [7] All Rows (%d) — CSV with Headers", total),
				Detail:     "RFC-4180 CSV with headers for all visible rows",
				Shortcut:   '7',
				FormatName: "CSV",
				Content:    allCSV,
				StatusMsg:  fmt.Sprintf("Copied all %d rows as CSV to clipboard!", total),
			},
			copyFormatOption{
				Label:      fmt.Sprintf("  [8] All Rows (%d) — SQL INSERTs", total),
				Detail:     "INSERT INTO ... statements for all visible rows",
				Shortcut:   '8',
				FormatName: "SQL INSERTs",
				Content:    allSQL,
				StatusMsg:  fmt.Sprintf("Copied all %d rows as SQL INSERTs to clipboard!", total),
			},
		)
	}

	previewView := tview.NewTextView().
		SetDynamicColors(false).
		SetScrollable(true).
		SetWrap(true)
	previewView.SetBackgroundColor(CurrentTheme.SurfaceBg)
	previewView.SetTextColor(CurrentTheme.TextPrimary)
	StyleBox(previewView.Box, "Live Clipboard Preview", false)

	initialIdx := 0
	if focusAll && firstAllIdx < len(options) {
		initialIdx = firstAllIdx
	}
	if len(options) > 0 {
		previewView.SetText(options[initialIdx].Content)
	}

	closeModal := func() {
		if app == nil {
			return
		}
		restoreWorkspaceView(app, table)
		if table != nil && (activeSQLEditor == nil || !activeSQLEditor.IsFullscreen) {
			util.SetFocusWithBorder(app, table)
		}
	}

	copyAndClose := func(opt copyFormatOption) {
		if err := util.SetClipboardText(opt.Content); err != nil {
			closeModal()
			updateFooterText(fmt.Sprintf("Clipboard copy failed: %v", err))
			return
		}
		closeModal()
		updateFooterText(opt.StatusMsg)
	}

	modalTitle := fmt.Sprintf("Quick Copy Row #%d / All (%d)", row, len(allRows))
	if focusAll {
		modalTitle = fmt.Sprintf("Quick Copy All %d Visible Rows", len(allRows))
	}

	list := tview.NewList().ShowSecondaryText(true)
	list.SetBackgroundColor(CurrentTheme.SurfaceBg)
	StyleList(list)
	StyleModalBox(list.Box, modalTitle)

	for _, opt := range options {
		selectedOpt := opt
		list.AddItem(selectedOpt.Label, "    "+selectedOpt.Detail, selectedOpt.Shortcut, func() {
			copyAndClose(selectedOpt)
		})
	}
	list.AddItem("  [Esc] Cancel", "    Close menu and return to Data Grid", 0, func() {
		closeModal()
		updateFooterText("Row copy cancelled.")
	})
	if initialIdx > 0 && initialIdx < list.GetItemCount() {
		list.SetCurrentItem(initialIdx)
	}

	list.SetChangedFunc(func(index int, mainText, secondaryText string, shortcut rune) {
		if index >= 0 && index < len(options) {
			previewView.SetText(options[index].Content)
			previewView.ScrollToBeginning()
		} else {
			previewView.SetText("(Press Enter or Esc to return to Data Grid)")
		}
	})

	list.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEscape {
			closeModal()
			updateFooterText("Row copy cancelled.")
			return nil
		}
		return event
	})

	statusBar := tview.NewTextView().
		SetDynamicColors(true).
		SetTextAlign(tview.AlignCenter).
		SetText(FormatThemeMarkup(" [lime::b]1-8 / Enter[-::-] Copy to Clipboard  [gray]│[-] [aqua::b]↑ / ↓[-::-] Preview Format  [gray]│[-] [yellow::b]Esc[-::-] Cancel"))
	statusBar.SetBackgroundColor(CurrentTheme.HeaderBg)

	contentFlex := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(list, 0, 3, true).
		AddItem(previewView, 0, 2, false).
		AddItem(statusBar, 1, 0, false)

	modalFlex := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(nil, 2, 0, false).
		AddItem(tview.NewFlex().SetDirection(tview.FlexColumn).
			AddItem(nil, 4, 0, false).
			AddItem(contentFlex, 0, 1, true).
			AddItem(nil, 4, 0, false),
			0, 1, true).
		AddItem(nil, 2, 0, false)

	return modalFlex
}
