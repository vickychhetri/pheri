// ui/explain.go
package ui

import (
	"database/sql"
	"fmt"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mysql-tui/util"
	"strings"
)

func showExplainModal(app *tview.Application, db *sql.DB, query string) {
	if db == nil || strings.TrimSpace(query) == "" {
		showErrorModal(app, mainFlex, "No active database connection or query available to explain.")
		return
	}

	cleanQ := strings.TrimRight(strings.TrimSpace(query), ";")
	explainQuery := "EXPLAIN " + cleanQ

	rows, err := db.Query(explainQuery)
	if err != nil {
		showErrorModal(app, mainFlex, "EXPLAIN execution failed: "+err.Error())
		return
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		showErrorModal(app, mainFlex, "Failed to fetch EXPLAIN column metadata: "+err.Error())
		return
	}

	summaryBar := tview.NewTextView().
		SetDynamicColors(true).
		SetTextAlign(tview.AlignCenter)

	table := tview.NewTable().SetBorders(true).SetSelectable(true, false)
	StyleTable(table)
	StyleModalBox(table.Box, "EXPLAIN Execution Plan & Performance Analyzer")
	table.SetBackgroundColor(CurrentTheme.SurfaceBg)

	headerStyle := tcell.StyleDefault.
		Foreground(CurrentTheme.HeaderFg).
		Background(CurrentTheme.HeaderBg).
		Bold(true)

	for i, col := range columns {
		table.SetCell(0, i, tview.NewTableCell(" "+col+" ").SetStyle(headerStyle).SetSelectable(false))
	}

	scanVals := make([]interface{}, len(columns))
	rawVals := make([]sql.RawBytes, len(columns))
	for i := range rawVals {
		scanVals[i] = &rawVals[i]
	}

	var warnings []string
	hasFullTableScan := false
	hasFilesort := false
	hasTempTable := false
	usedKeys := []string{}
	scannedTables := []string{}
	totalScannedRows := int64(0)

	rIdx := 1
	for rows.Next() {
		if err := rows.Scan(scanVals...); err == nil {
			for c, rByte := range rawVals {
				valStr := string(rByte)
				if rByte == nil {
					valStr = "NULL"
				}

				colName := strings.ToLower(columns[c])
				if colName == "table" && valStr != "NULL" {
					scannedTables = append(scannedTables, valStr)
				}
				if colName == "type" && strings.EqualFold(valStr, "ALL") {
					hasFullTableScan = true
				}
				if colName == "extra" {
					lowerExtra := strings.ToLower(valStr)
					if strings.Contains(lowerExtra, "using filesort") {
						hasFilesort = true
					}
					if strings.Contains(lowerExtra, "using temporary") {
						hasTempTable = true
					}
				}
				if colName == "key" && valStr != "NULL" && valStr != "" {
					usedKeys = append(usedKeys, valStr)
				}
				if colName == "rows" && valStr != "NULL" {
					var rCount int64
					fmt.Sscanf(valStr, "%d", &rCount)
					totalScannedRows += rCount
				}

				// Rich Color Cell Styling
				cellStyle := tcell.StyleDefault.Foreground(tcell.ColorWhite)
				if colName == "type" {
					if strings.EqualFold(valStr, "ALL") {
						cellStyle = cellStyle.Foreground(tcell.ColorRed).Bold(true)
					} else if strings.EqualFold(valStr, "index") || strings.EqualFold(valStr, "range") {
						cellStyle = cellStyle.Foreground(tcell.ColorYellow).Bold(true)
					} else if strings.EqualFold(valStr, "ref") || strings.EqualFold(valStr, "eq_ref") || strings.EqualFold(valStr, "const") || strings.EqualFold(valStr, "system") {
						cellStyle = cellStyle.Foreground(tcell.ColorLime).Bold(true)
					}
				} else if colName == "key" {
					if valStr == "NULL" {
						cellStyle = cellStyle.Foreground(tcell.ColorRed)
					} else {
						cellStyle = cellStyle.Foreground(tcell.ColorAqua).Bold(true)
					}
				} else if colName == "rows" {
					var rc int64
					fmt.Sscanf(valStr, "%d", &rc)
					if rc > 10000 {
						cellStyle = cellStyle.Foreground(tcell.ColorRed).Bold(true)
					} else if rc > 1000 {
						cellStyle = cellStyle.Foreground(tcell.ColorYellow)
					} else {
						cellStyle = cellStyle.Foreground(tcell.ColorLime)
					}
				}

				table.SetCell(rIdx, c, tview.NewTableCell(" "+valStr+" ").SetStyle(cellStyle))
			}
			rIdx++
		}
	}

	// Performance Score Calculation
	healthScore := 100
	if hasFullTableScan {
		healthScore -= 50
		warnings = append(warnings, "[red::b][CRITICAL] FULL TABLE SCAN (type=ALL)[-]")
	}
	if hasFilesort {
		healthScore -= 20
		warnings = append(warnings, "[yellow::b][WARNING] FILESORT[-] ")
	}
	if hasTempTable {
		healthScore -= 20
		warnings = append(warnings, "[yellow::b][WARNING] TEMPORARY TABLE[-] ")
	}
	if healthScore < 0 {
		healthScore = 0
	}

	scoreBadge := fmt.Sprintf("[lime::b]OPTIMAL (%d%%)[-]", healthScore)
	bgColor := tcell.ColorDarkGreen
	if healthScore <= 50 {
		scoreBadge = fmt.Sprintf("[red::b]CRITICAL BOTTLENECK (%d%%)[-]", healthScore)
		bgColor = tcell.ColorDarkRed
	} else if healthScore <= 80 {
		scoreBadge = fmt.Sprintf("[yellow::b]SUBOPTIMAL (%d%%)[-]", healthScore)
		bgColor = tcell.ColorDarkCyan
	}

	summaryText := fmt.Sprintf(" Health: %s | Scanned Rows: [white::b]%s[-] | Keys Used: [cyan::b]%s[-]",
		scoreBadge, formatSize(totalScannedRows), strings.Join(usedKeys, ", "))
	if len(warnings) > 0 {
		summaryText += " | " + strings.Join(warnings, " ")
	}
	summaryBar.SetText(summaryText).SetBackgroundColor(bgColor)

	if rIdx == 1 {
		table.SetCell(1, 0, tview.NewTableCell(" No execution plan returned ").SetTextColor(tcell.ColorYellow))
	} else {
		table.Select(1, 0)
	}

	statusBar := tview.NewTextView().
		SetText("[yellow]ESC/F5[-] Close  |  [lime]t[-] EXPLAIN TREE  |  [cyan]a[-] ANALYZE Time  |  [magenta]j[-] JSON View  |  [aqua]i[-] AI Index Advisor  |  [white]c[-] Copy").
		SetTextAlign(tview.AlignCenter).
		SetDynamicColors(true).
		SetBackgroundColor(tcell.ColorBlack)

	layout := tview.NewFlex().
		SetDirection(tview.FlexRow).
		AddItem(summaryBar, 1, 0, false).
		AddItem(table, 0, 1, true).
		AddItem(statusBar, 1, 0, false)

	table.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEscape || event.Key() == tcell.KeyEnter || event.Key() == tcell.KeyF5 {
			orig := CreateLayoutWithFooter(app, mainFlex)
			app.SetRoot(orig, true)
			if tableList != nil {
				util.SetFocusWithBorder(app, tableList)
			}
			return nil
		}
		if event.Key() == tcell.KeyRune && (event.Rune() == 'c' || event.Rune() == 'C') {
			util.SetClipboardText(explainQuery)
			updateFooterText("EXPLAIN query copied to clipboard!")
			return nil
		}
		if event.Key() == tcell.KeyRune && (event.Rune() == 't' || event.Rune() == 'T') {
			// EXPLAIN FORMAT=TREE
			treeView := tview.NewTextView().
				SetDynamicColors(true).
				SetScrollable(true)
			treeView.SetBackgroundColor(tcell.ColorBlack)
			treeView.SetBorder(true).
				SetTitle(" 🌳 EXPLAIN FORMAT=TREE (Operator Execution Graph) ").
				SetTitleColor(tcell.ColorLime)

			treeOutput := getExplainQueryOutput(db, "EXPLAIN FORMAT=TREE "+cleanQ)
			treeView.SetText(treeOutput)

			treeLayout := tview.NewFlex().SetDirection(tview.FlexRow).
				AddItem(treeView, 0, 1, true).
				AddItem(tview.NewTextView().SetText("[yellow]ESC / ENTER[-] Return  |  [lime]C[-] Copy Tree Output").SetTextAlign(tview.AlignCenter).SetDynamicColors(true), 1, 0, false)

			treeView.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
				if e.Key() == tcell.KeyEscape || e.Key() == tcell.KeyEnter {
					fullL := CreateLayoutWithFooter(app, layout)
					app.SetRoot(fullL, true)
					app.SetFocus(table)
					return nil
				}
				if e.Key() == tcell.KeyRune && (e.Rune() == 'c' || e.Rune() == 'C') {
					util.SetClipboardText(treeOutput)
				}
				return e
			})

			app.SetRoot(CreateLayoutWithFooter(app, treeLayout), true).SetFocus(treeView)
			return nil
		}
		if event.Key() == tcell.KeyRune && (event.Rune() == 'a' || event.Rune() == 'A') {
			// EXPLAIN ANALYZE
			analyzeView := tview.NewTextView().
				SetDynamicColors(true).
				SetScrollable(true)
			analyzeView.SetBackgroundColor(CurrentTheme.SurfaceBg)
			StyleModalBox(analyzeView.Box, "EXPLAIN ANALYZE (Execution Times & Costs)")

			analyzeOutput := getExplainQueryOutput(db, "EXPLAIN ANALYZE "+cleanQ)
			analyzeView.SetText(analyzeOutput)

			analyzeLayout := tview.NewFlex().SetDirection(tview.FlexRow).
				AddItem(analyzeView, 0, 1, true).
				AddItem(tview.NewTextView().SetText("[yellow]ESC / ENTER[-] Return  |  [lime]C[-] Copy Output").SetTextAlign(tview.AlignCenter).SetDynamicColors(true), 1, 0, false)

			analyzeView.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
				if e.Key() == tcell.KeyEscape || e.Key() == tcell.KeyEnter {
					fullL := CreateLayoutWithFooter(app, layout)
					app.SetRoot(fullL, true)
					app.SetFocus(table)
					return nil
				}
				if e.Key() == tcell.KeyRune && (e.Rune() == 'c' || e.Rune() == 'C') {
					util.SetClipboardText(analyzeOutput)
				}
				return e
			})

			app.SetRoot(CreateLayoutWithFooter(app, analyzeLayout), true).SetFocus(analyzeView)
			return nil
		}
		if event.Key() == tcell.KeyRune && (event.Rune() == 'j' || event.Rune() == 'J') {
			// EXPLAIN FORMAT=JSON
			jsonView := tview.NewTextView().
				SetDynamicColors(true).
				SetScrollable(true)
			jsonView.SetBackgroundColor(CurrentTheme.SurfaceBg)
			StyleModalBox(jsonView.Box, "EXPLAIN FORMAT=JSON Output")

			jsonOutput := getExplainQueryOutput(db, "EXPLAIN FORMAT=JSON "+cleanQ)
			jsonView.SetText(jsonOutput)

			jsonLayout := tview.NewFlex().SetDirection(tview.FlexRow).
				AddItem(jsonView, 0, 1, true).
				AddItem(tview.NewTextView().SetText("[yellow]ESC / ENTER[-] Return  |  [lime]C[-] Copy JSON").SetTextAlign(tview.AlignCenter).SetDynamicColors(true), 1, 0, false)

			jsonView.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
				if e.Key() == tcell.KeyEscape || e.Key() == tcell.KeyEnter {
					fullL := CreateLayoutWithFooter(app, layout)
					app.SetRoot(fullL, true)
					app.SetFocus(table)
					return nil
				}
				if e.Key() == tcell.KeyRune && (e.Rune() == 'c' || e.Rune() == 'C') {
					util.SetClipboardText(jsonOutput)
				}
				return e
			})

			app.SetRoot(CreateLayoutWithFooter(app, jsonLayout), true).SetFocus(jsonView)
			return nil
		}
		if event.Key() == tcell.KeyRune && (event.Rune() == 'i' || event.Rune() == 'I') {
			// AI Index & Performance Advisor
			advisorText := buildIndexRecommendationText(scannedTables, hasFullTableScan, hasFilesort, hasTempTable, totalScannedRows, usedKeys)

			advisorModal := tview.NewModal().
				SetText(advisorText).
				AddButtons([]string{"[lime::b] Copy Recommendation ", "[white::b] Back to EXPLAIN "}).
				SetDoneFunc(func(buttonIndex int, buttonLabel string) {
					if strings.Contains(buttonLabel, "Copy") {
						util.SetClipboardText(advisorText)
					}
					fullL := CreateLayoutWithFooter(app, layout)
					app.SetRoot(fullL, true)
					app.SetFocus(table)
				})

			app.SetRoot(advisorModal, true)
			return nil
		}
		return event
	})

	fullLayout := CreateLayoutWithFooter(app, layout)
	app.SetRoot(fullLayout, true)
	app.SetFocus(table)
}

func getExplainQueryOutput(db *sql.DB, query string) string {
	rows, err := db.Query(query)
	if err != nil {
		return fmt.Sprintf("[red]Failed to execute query:\n%v[-]", err)
	}
	defer rows.Close()

	var sb strings.Builder
	cols, err := rows.Columns()
	if err != nil || len(cols) == 0 {
		return "[yellow]No output returned.[-]"
	}

	rawVals := make([]sql.RawBytes, len(cols))
	scanVals := make([]interface{}, len(cols))
	for i := range rawVals {
		scanVals[i] = &rawVals[i]
	}

	for rows.Next() {
		if err := rows.Scan(scanVals...); err == nil {
			for _, rByte := range rawVals {
				if rByte != nil {
					sb.WriteString(string(rByte))
				} else {
					sb.WriteString("NULL")
				}
				sb.WriteString("\n")
			}
		}
	}

	if sb.Len() == 0 {
		return "[yellow]No output generated.[-]"
	}
	return sb.String()
}

func buildIndexRecommendationText(tables []string, fullScan, filesort, tempTable bool, totalRows int64, usedKeys []string) string {
	var sb strings.Builder
	sb.WriteString("[aqua::b]PHERI PERFORMANCE & INDEX ADVISOR[-::-]\n\n")

	if !fullScan && !filesort && !tempTable {
		sb.WriteString("[lime::b]Query execution plan is optimal.[-::-]\n")
		sb.WriteString("• Using Index Key(s): " + strings.Join(usedKeys, ", ") + "\n")
		sb.WriteString("• Scanned row count is minimal (" + fmt.Sprintf("%d", totalRows) + " rows).\n")
		return sb.String()
	}

	sb.WriteString("[yellow::b]Found performance bottlenecks during EXPLAIN analysis:[-::-]\n\n")

	tblName := "target_table"
	if len(tables) > 0 {
		tblName = tables[0]
	}

	if fullScan {
		sb.WriteString("1. [red::b]CRITICAL: Full Table Scan Detected (type=ALL)[-::-]\n")
		sb.WriteString("   Scanned ~" + formatSize(totalRows) + " rows without using an index.\n")
		sb.WriteString("   [lime::b]Recommended Index Fix:[-::-]\n")
		sb.WriteString(fmt.Sprintf("   [cyan::b]CREATE INDEX idx_%s_filter ON %s (id);[-::-]\n\n", tblName, tblName))
	}

	if filesort {
		sb.WriteString("2. [yellow::b]WARNING: Using Filesort[-::-]\n")
		sb.WriteString("   MySQL is sorting rows in memory/disk instead of using an ordered index.\n")
		sb.WriteString("   [lime::b]Recommended Index Fix:[-::-]\n")
		sb.WriteString(fmt.Sprintf("   [cyan::b]CREATE INDEX idx_%s_sort ON %s (created_at DESC);[-::-]\n\n", tblName, tblName))
	}

	if tempTable {
		sb.WriteString("3. [yellow::b]WARNING: Using Temporary Table[-::-]\n")
		sb.WriteString("   Intermediate result sets are being written to temporary disk tables.\n")
	}

	return sb.String()
}
