// ui/explain.go
package ui

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"mysql-tui/dbs"
	"mysql-tui/util"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type pgExplainEnvelope struct {
	Plan          pgPlanNode `json:"Plan"`
	PlanningTime  *float64   `json:"Planning Time"`
	ExecutionTime *float64   `json:"Execution Time"`
}

type pgPlanNode struct {
	NodeType          string       `json:"Node Type"`
	RelationName      string       `json:"Relation Name"`
	Alias             string       `json:"Alias"`
	Schema            string       `json:"Schema"`
	IndexName         string       `json:"Index Name"`
	StartupCost       float64      `json:"Startup Cost"`
	TotalCost         float64      `json:"Total Cost"`
	PlanRows          float64      `json:"Plan Rows"`
	PlanWidth         int          `json:"Plan Width"`
	ActualTotalTime   *float64     `json:"Actual Total Time"`
	ActualRows        *float64     `json:"Actual Rows"`
	ActualLoops       *float64     `json:"Actual Loops"`
	SharedHitBlocks   *int64       `json:"Shared Hit Blocks"`
	SharedReadBlocks  *int64       `json:"Shared Read Blocks"`
	TempWrittenBlocks *int64       `json:"Temp Written Blocks"`
	SortSpaceType     string       `json:"Sort Space Type"`
	SortMethod        string       `json:"Sort Method"`
	Filter            string       `json:"Filter"`
	IndexCond         string       `json:"Index Cond"`
	Plans             []pgPlanNode `json:"Plans"`
}

type pgExplainRow struct {
	Node      string
	Relation  string
	Index     string
	Cost      string
	Rows      string
	Condition string
	IsSeqScan bool
	IsDisk    bool
}

type pgExplainSummary struct {
	Rows            []pgExplainRow
	ScannedTables   []string
	UsedIndexes     []string
	TotalPlanRows   int64
	MaxTotalCost    float64
	HasLargeSeqScan bool
	HasDiskSpill    bool
	HasHighCostSort bool
}

func buildExplainSubQueries(eng dbs.Engine, cleanQ string) (primary, treeQ, analyzeQ, jsonQ string) {
	if dbs.ParseEngine(string(eng)) == dbs.EnginePostgres {
		return "EXPLAIN (FORMAT JSON) " + cleanQ,
			"EXPLAIN (VERBOSE) " + cleanQ,
			"EXPLAIN (ANALYZE, BUFFERS) " + cleanQ,
			"EXPLAIN (FORMAT JSON) " + cleanQ
	}
	return "EXPLAIN " + cleanQ,
		"EXPLAIN FORMAT=TREE " + cleanQ,
		"EXPLAIN ANALYZE " + cleanQ,
		"EXPLAIN FORMAT=JSON " + cleanQ
}

func parsePostgresExplainJSON(rawJSON string) (pgExplainSummary, error) {
	var envelopes []pgExplainEnvelope
	if err := json.Unmarshal([]byte(rawJSON), &envelopes); err != nil {
		return pgExplainSummary{}, err
	}
	if len(envelopes) == 0 || envelopes[0].Plan.NodeType == "" {
		return pgExplainSummary{}, fmt.Errorf("empty PostgreSQL EXPLAIN JSON payload")
	}

	var sum pgExplainSummary
	sum.MaxTotalCost = envelopes[0].Plan.TotalCost
	seenTables := map[string]bool{}
	seenIndexes := map[string]bool{}

	var walk func(n pgPlanNode, depth int)
	walk = func(n pgPlanNode, depth int) {
		indent := strings.Repeat("  ", depth)
		prefix := ""
		if depth > 0 {
			prefix = "-> "
		}
		rel := n.RelationName
		if n.Schema != "" && rel != "" {
			rel = n.Schema + "." + rel
		}
		if rel != "" && !seenTables[rel] {
			seenTables[rel] = true
			sum.ScannedTables = append(sum.ScannedTables, rel)
		}
		if n.IndexName != "" && !seenIndexes[n.IndexName] {
			seenIndexes[n.IndexName] = true
			sum.UsedIndexes = append(sum.UsedIndexes, n.IndexName)
		}

		isSeq := strings.EqualFold(n.NodeType, "Seq Scan")
		if isSeq && n.PlanRows >= 500 {
			sum.HasLargeSeqScan = true
		}
		if isSeq || strings.Contains(n.NodeType, "Scan") {
			sum.TotalPlanRows += int64(n.PlanRows)
		}

		isDisk := false
		if n.TempWrittenBlocks != nil && *n.TempWrittenBlocks > 0 {
			sum.HasDiskSpill = true
			isDisk = true
		}
		if strings.EqualFold(n.SortSpaceType, "Disk") {
			sum.HasDiskSpill = true
			sum.HasHighCostSort = true
			isDisk = true
		} else if strings.EqualFold(n.NodeType, "Sort") && n.TotalCost > 1000 {
			sum.HasHighCostSort = true
		}

		cond := n.IndexCond
		if cond == "" {
			cond = n.Filter
		}
		if n.SortMethod != "" {
			if cond != "" {
				cond += " | "
			}
			cond += fmt.Sprintf("Sort: %s (%s)", n.SortMethod, n.SortSpaceType)
		}
		if n.ActualTotalTime != nil && n.ActualRows != nil {
			if cond != "" {
				cond += " | "
			}
			cond += fmt.Sprintf("actual=%.2fms rows=%.0f", *n.ActualTotalTime, *n.ActualRows)
		}

		sum.Rows = append(sum.Rows, pgExplainRow{
			Node:      indent + prefix + n.NodeType,
			Relation:  rel,
			Index:     n.IndexName,
			Cost:      fmt.Sprintf("%.2f..%.2f", n.StartupCost, n.TotalCost),
			Rows:      fmt.Sprintf("%.0f", n.PlanRows),
			Condition: cond,
			IsSeqScan: isSeq,
			IsDisk:    isDisk,
		})
		for _, child := range n.Plans {
			walk(child, depth+1)
		}
	}

	walk(envelopes[0].Plan, 0)
	return sum, nil
}

func showExplainModal(app *tview.Application, db *sql.DB, query string) {
	if db == nil || strings.TrimSpace(query) == "" {
		showErrorModal(app, mainFlex, "No active database connection or query available to explain.")
		return
	}

	eng := activeEngine()
	cleanQ := strings.TrimRight(strings.TrimSpace(query), ";")
	explainQuery, treeQuery, analyzeQuery, jsonQuery := buildExplainSubQueries(eng, cleanQ)

	rows, err := db.Query(explainQuery)
	if err != nil {
		showErrorModal(app, mainFlex, "EXPLAIN execution failed: "+err.Error())
		return
	}
	defer rows.Close()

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

	var warnings []string
	hasFullTableScan := false
	hasFilesort := false
	hasTempTable := false
	usedKeys := []string{}
	scannedTables := []string{}
	totalScannedRows := int64(0)
	rIdx := 1

	if eng == dbs.EnginePostgres {
		var jsonPayload strings.Builder
		for rows.Next() {
			var chunk interface{}
			if scanErr := rows.Scan(&chunk); scanErr == nil {
				txt, isNull := formatScannedCell(chunk)
				if !isNull {
					jsonPayload.WriteString(txt)
				}
			}
		}

		pgSum, parseErr := parsePostgresExplainJSON(jsonPayload.String())
		if parseErr != nil {
			showErrorModal(app, mainFlex, "Failed to parse PostgreSQL EXPLAIN JSON: "+parseErr.Error())
			return
		}

		headers := []string{"Node Type", "Relation", "Index", "Cost", "Plan Rows", "Details / Filter"}
		for i, col := range headers {
			table.SetCell(0, i, tview.NewTableCell(" "+col+" ").SetStyle(headerStyle).SetSelectable(false))
		}

		for _, pr := range pgSum.Rows {
			nodeStyle := tcell.StyleDefault.Foreground(tcell.ColorWhite)
			if pr.IsSeqScan {
				nodeStyle = nodeStyle.Foreground(tcell.ColorYellow).Bold(true)
			} else if strings.Contains(pr.Node, "Index") {
				nodeStyle = nodeStyle.Foreground(tcell.ColorLime).Bold(true)
			}
			if pr.IsDisk {
				nodeStyle = nodeStyle.Foreground(tcell.ColorRed).Bold(true)
			}

			vals := []string{pr.Node, pr.Relation, pr.Index, pr.Cost, pr.Rows, pr.Condition}
			for c, v := range vals {
				st := tcell.StyleDefault.Foreground(tcell.ColorWhite)
				if c == 0 {
					st = nodeStyle
				} else if c == 2 && v != "" {
					st = tcell.StyleDefault.Foreground(tcell.ColorAqua).Bold(true)
				}
				if v == "" {
					v = "-"
				}
				table.SetCell(rIdx, c, tview.NewTableCell(" "+v+" ").SetStyle(st))
			}
			rIdx++
		}

		hasFullTableScan = pgSum.HasLargeSeqScan
		hasFilesort = pgSum.HasHighCostSort
		hasTempTable = pgSum.HasDiskSpill
		usedKeys = pgSum.UsedIndexes
		scannedTables = pgSum.ScannedTables
		totalScannedRows = pgSum.TotalPlanRows
	} else {
		columns, colErr := rows.Columns()
		if colErr != nil {
			showErrorModal(app, mainFlex, "Failed to fetch EXPLAIN column metadata: "+colErr.Error())
			return
		}
		for i, col := range columns {
			table.SetCell(0, i, tview.NewTableCell(" "+col+" ").SetStyle(headerStyle).SetSelectable(false))
		}

		scanVals := make([]interface{}, len(columns))
		rawVals := make([]sql.RawBytes, len(columns))
		for i := range rawVals {
			scanVals[i] = &rawVals[i]
		}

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
	}

	// Performance Score Calculation
	healthScore := 100
	if hasFullTableScan {
		healthScore -= 50
		if eng == dbs.EnginePostgres {
			warnings = append(warnings, "[red::b][CRITICAL] LARGE SEQ SCAN[-]")
		} else {
			warnings = append(warnings, "[red::b][CRITICAL] FULL TABLE SCAN (type=ALL)[-]")
		}
	}
	if hasFilesort {
		healthScore -= 20
		if eng == dbs.EnginePostgres {
			warnings = append(warnings, "[yellow::b][WARNING] EXPENSIVE SORT[-] ")
		} else {
			warnings = append(warnings, "[yellow::b][WARNING] FILESORT[-] ")
		}
	}
	if hasTempTable {
		healthScore -= 20
		if eng == dbs.EnginePostgres {
			warnings = append(warnings, "[yellow::b][WARNING] DISK TEMP SPILL[-] ")
		} else {
			warnings = append(warnings, "[yellow::b][WARNING] TEMPORARY TABLE[-] ")
		}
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

	summaryText := fmt.Sprintf(" Health: %s | Est. Rows: [white::b]%s[-] | Indexes Used: [cyan::b]%s[-]",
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

	openSubPlanModal := func(title, queryToRun string, darkBg bool) {
		view := tview.NewTextView().
			SetDynamicColors(true).
			SetScrollable(true)
		if darkBg {
			view.SetBackgroundColor(tcell.ColorBlack)
			view.SetBorder(true).SetTitle(title).SetTitleColor(tcell.ColorLime)
		} else {
			view.SetBackgroundColor(CurrentTheme.SurfaceBg)
			StyleModalBox(view.Box, title)
		}

		output := getExplainQueryOutput(db, queryToRun)
		view.SetText(output)

		subLayout := tview.NewFlex().SetDirection(tview.FlexRow).
			AddItem(view, 0, 1, true).
			AddItem(tview.NewTextView().SetText("[yellow]ESC / ENTER[-] Return  |  [lime]C[-] Copy Output").SetTextAlign(tview.AlignCenter).SetDynamicColors(true), 1, 0, false)

		view.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
			if e.Key() == tcell.KeyEscape || e.Key() == tcell.KeyEnter {
				fullL := CreateLayoutWithFooter(app, layout)
				app.SetRoot(fullL, true)
				app.SetFocus(table)
				return nil
			}
			if e.Key() == tcell.KeyRune && (e.Rune() == 'c' || e.Rune() == 'C') {
				util.SetClipboardText(output)
			}
			return e
		})

		app.SetRoot(CreateLayoutWithFooter(app, subLayout), true).SetFocus(view)
	}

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
			openSubPlanModal(" Operator Execution Plan ", treeQuery, true)
			return nil
		}
		if event.Key() == tcell.KeyRune && (event.Rune() == 'a' || event.Rune() == 'A') {
			openSubPlanModal("EXPLAIN ANALYZE (Execution Times & Costs)", analyzeQuery, false)
			return nil
		}
		if event.Key() == tcell.KeyRune && (event.Rune() == 'j' || event.Rune() == 'J') {
			openSubPlanModal("EXPLAIN JSON Output", jsonQuery, false)
			return nil
		}
		if event.Key() == tcell.KeyRune && (event.Rune() == 'i' || event.Rune() == 'I') {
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

	rawAny := make([]interface{}, len(cols))
	scanVals := make([]interface{}, len(cols))
	for i := range rawAny {
		scanVals[i] = &rawAny[i]
	}

	for rows.Next() {
		if err := rows.Scan(scanVals...); err == nil {
			for _, raw := range rawAny {
				txt, isNull := formatScannedCell(raw)
				if isNull {
					sb.WriteString("NULL")
				} else {
					sb.WriteString(txt)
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
		sb.WriteString("   Database is sorting rows in memory/disk instead of using an ordered index.\n")
		sb.WriteString("   [lime::b]Recommended Index Fix:[-::-]\n")
		sb.WriteString(fmt.Sprintf("   [cyan::b]CREATE INDEX idx_%s_sort ON %s (created_at DESC);[-::-]\n\n", tblName, tblName))
	}

	if tempTable {
		sb.WriteString("3. [yellow::b]WARNING: Using Temporary Table[-::-]\n")
		sb.WriteString("   Intermediate result sets are being written to temporary disk storage.\n")
	}

	return sb.String()
}
