// ui/export.go
package ui

import (
	"bufio"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"mysql-tui/dbs"
	"mysql-tui/ui/schemaddl"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type ExportItem struct {
	Schema   string
	Name     string
	Type     string // "TABLE", "VIEW", "MATVIEW", "PROCEDURE", "FUNCTION", "TRIGGER", "EVENT"
	Selected bool
}

func (e ExportItem) DisplayName() string {
	if e.Schema != "" {
		return e.Schema + "." + e.Name
	}
	return e.Name
}

func listExportItems(db *sql.DB, dbName string) []ExportItem {
	if db == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	objs, err := listSchemaObjects(ctx, db, dbName)
	if err != nil {
		return nil
	}
	items := make([]ExportItem, 0, len(objs))
	for _, o := range objs {
		items = append(items, ExportItem{
			Schema:   o.Schema,
			Name:     o.Name,
			Type:     o.Type,
			Selected: true,
		})
	}
	return items
}

func dumpScriptHeader(eng dbs.Engine, dbName, modeLabel string) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("-- Pheri %s %s\n-- Database: %s\n-- Timestamp: %s\n\n",
		eng.DisplayName(), modeLabel, dbName, time.Now().Format(time.RFC3339)))
	if dbs.ParseEngine(string(eng)) == dbs.EnginePostgres {
		b.WriteString("BEGIN;\nSET standard_conforming_strings = on;\nSET client_min_messages = warning;\n\n")
	} else {
		b.WriteString("SET FOREIGN_KEY_CHECKS=0;\nSET SQL_MODE=\"NO_AUTO_VALUE_ON_ZERO\";\n\n")
	}
	return b.String()
}

func dumpScriptFooter(eng dbs.Engine) string {
	if dbs.ParseEngine(string(eng)) == dbs.EnginePostgres {
		return "COMMIT;\n"
	}
	return "SET FOREIGN_KEY_CHECKS=1;\n"
}

func formatExportCellLiteral(eng dbs.Engine, val interface{}) string {
	if val == nil {
		return "NULL"
	}
	isPG := dbs.ParseEngine(string(eng)) == dbs.EnginePostgres
	switch v := val.(type) {
	case []byte:
		if v == nil {
			return "NULL"
		}
		isBinary := false
		for _, b := range v {
			if b < 32 && b != 9 && b != 10 && b != 13 {
				isBinary = true
				break
			}
		}
		if isBinary {
			if isPG {
				return fmt.Sprintf("'\\x%s'::bytea", hex.EncodeToString(v))
			}
			return fmt.Sprintf("0x%s", hex.EncodeToString(v))
		}
		if isPG {
			return "'" + strings.ReplaceAll(string(v), "'", "''") + "'"
		}
		return "'" + schemaddl.EscapeString(string(v)) + "'"
	case string:
		if isPG {
			return "'" + strings.ReplaceAll(v, "'", "''") + "'"
		}
		return "'" + schemaddl.EscapeString(v) + "'"
	case bool:
		if isPG {
			if v {
				return "TRUE"
			}
			return "FALSE"
		}
		if v {
			return "1"
		}
		return "0"
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return fmt.Sprintf("%v", v)
	case time.Time:
		if v.Nanosecond() != 0 {
			return "'" + v.Format("2006-01-02 15:04:05.999999") + "'"
		}
		return "'" + v.Format("2006-01-02 15:04:05") + "'"
	case [16]byte:
		return fmt.Sprintf("'%08x-%04x-%04x-%04x-%012x'", v[0:4], v[4:6], v[6:8], v[8:10], v[10:16])
	default:
		s := fmt.Sprintf("%v", v)
		if isPG {
			return "'" + strings.ReplaceAll(s, "'", "''") + "'"
		}
		return "'" + schemaddl.EscapeString(s) + "'"
	}
}

func buildPostgresSequenceResetSQL(db *sql.DB, schemaName, tableName string) string {
	if db == nil {
		return ""
	}
	schema := strings.TrimSpace(schemaName)
	if schema == "" {
		schema = "public"
	}
	target := dbs.EnginePostgres.QuoteQualified(schema, tableName)
	rows, err := db.Query(`
		SELECT a.attname, pg_get_serial_sequence($1, a.attname)
		FROM pg_catalog.pg_attribute a
		JOIN pg_catalog.pg_class c ON c.oid = a.attrelid
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = $2 AND c.relname = $3
		  AND a.attnum > 0 AND NOT a.attisdropped`, target, schema, tableName)
	if err != nil {
		return ""
	}
	defer rows.Close()

	var sb strings.Builder
	for rows.Next() {
		var col string
		var seq sql.NullString
		if rows.Scan(&col, &seq) == nil && seq.Valid && seq.String != "" {
			qCol := dbs.EnginePostgres.QuoteIdentifier(col)
			sb.WriteString(fmt.Sprintf("SELECT pg_catalog.setval(%s, COALESCE((SELECT MAX(%s) FROM %s), 1), (SELECT MAX(%s) IS NOT NULL FROM %s));\n",
				dbs.EnginePostgres.FormatStringLiteral(seq.String), qCol, target, qCol, target))
		}
	}
	return sb.String()
}

type InteractiveExportOptions struct {
	SelectedItems []ExportItem
	IncludeSchema bool
	IncludeData   bool
	Format        string // "SQL", "JSON", "CSV"
	OutputPath    string
}

func ShowExportWizardModal(app *tview.Application, db *sql.DB, dbName string) {
	items := listExportItems(db, dbName)
	showItemSelector(app, db, dbName, items)
}

// FormatExportItemLabel generates a high-contrast, theme-aware label for export items.
func FormatExportItemLabel(item ExportItem) string {
	badge := FormatSchemaObjectBadge(item.Type)
	var raw string
	if item.Selected {
		raw = fmt.Sprintf(" %s %s  [white::b]%s[-::-]",
			fmt.Sprintf("[lime::b]%s[-::-]", tview.Escape("[X]")),
			badge,
			item.DisplayName(),
		)
	} else {
		raw = fmt.Sprintf(" %s [gray::d]%-5s[-::-]  [gray]%s[-::-]",
			fmt.Sprintf("[gray::d]%s[-::-]", tview.Escape("[ ]")),
			item.Type,
			item.DisplayName(),
		)
	}
	return FormatThemeMarkup(raw)
}

// filterExportItems filters items by case-insensitive name match or prefix (table:, view:, proc:, func:, trig:, event:).
func filterExportItems(items []ExportItem, query string) []int {
	query = strings.TrimSpace(strings.ToLower(query))
	if query == "" {
		indices := make([]int, len(items))
		for i := range items {
			indices[i] = i
		}
		return indices
	}

	var typeFilter string
	nameFilter := query
	if strings.HasPrefix(query, "table:") {
		typeFilter = "TABLE"
		nameFilter = strings.TrimSpace(strings.TrimPrefix(query, "table:"))
	} else if strings.HasPrefix(query, "view:") {
		typeFilter = "VIEW"
		nameFilter = strings.TrimSpace(strings.TrimPrefix(query, "view:"))
	} else if strings.HasPrefix(query, "proc:") || strings.HasPrefix(query, "procedure:") {
		typeFilter = "PROCEDURE"
		nameFilter = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(query, "procedure:"), "proc:"))
	} else if strings.HasPrefix(query, "func:") || strings.HasPrefix(query, "function:") {
		typeFilter = "FUNCTION"
		nameFilter = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(query, "function:"), "func:"))
	} else if strings.HasPrefix(query, "trig:") || strings.HasPrefix(query, "trigger:") {
		typeFilter = "TRIGGER"
		nameFilter = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(query, "trigger:"), "trig:"))
	} else if strings.HasPrefix(query, "matview:") || strings.HasPrefix(query, "mview:") {
		typeFilter = "MATVIEW"
		nameFilter = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(query, "matview:"), "mview:"))
	} else if strings.HasPrefix(query, "event:") {
		typeFilter = "EVENT"
		nameFilter = strings.TrimSpace(strings.TrimPrefix(query, "event:"))
	}

	var indices []int
	for i, it := range items {
		if typeFilter != "" && !strings.EqualFold(it.Type, typeFilter) {
			continue
		}
		if nameFilter == "" || strings.Contains(strings.ToLower(it.DisplayName()), nameFilter) {
			indices = append(indices, i)
		}
	}
	return indices
}

func showItemSelector(app *tview.Application, db *sql.DB, dbName string, items []ExportItem) {
	filterInput := tview.NewInputField().
		SetLabel(" [aqua::b]Search:[-::-] ").
		SetPlaceholder("Type object name or filter (table:, view:, proc:, func:, trig:)...").
		SetFieldBackgroundColor(CurrentTheme.FieldBg).
		SetFieldTextColor(CurrentTheme.TextPrimary).
		SetPlaceholderTextColor(CurrentTheme.TextSecondary)
	filterInput.SetLabelColor(CurrentTheme.BorderFocused)

	list := tview.NewList().ShowSecondaryText(false)
	StyleList(list)

	listWrapper := tview.NewFlex().SetDirection(tview.FlexRow)
	listWrapper.SetBorder(true)
	listWrapper.SetBorderColor(CurrentTheme.BorderFocused)
	listWrapper.SetTitleColor(CurrentTheme.TitleFocused)
	listWrapper.SetTitleAlign(tview.AlignCenter)

	currentFilter := ""
	filteredIndices := filterExportItems(items, currentFilter)

	updateHeaderTitle := func() {
		selCount := 0
		for _, it := range items {
			if it.Selected {
				selCount++
			}
		}
		if currentFilter == "" {
			listWrapper.SetTitle(fmt.Sprintf(" [ Database Object Export Picker: %s (%d/%d selected) ] ", dbName, selCount, len(items)))
		} else {
			listWrapper.SetTitle(fmt.Sprintf(" [ Database Object Export Picker: %s (%d/%d selected | %d matching '%s') ] ", dbName, selCount, len(items), len(filteredIndices), currentFilter))
		}
	}

	var renderList func()
	renderList = func() {
		list.Clear()
		if len(filteredIndices) == 0 {
			list.AddItem(" [gray]No database objects match the current filter[-]", "", 0, nil)
		} else {
			for _, origIdx := range filteredIndices {
				idx := origIdx
				item := items[idx]
				label := FormatExportItemLabel(item)
				list.AddItem(label, "", 0, func() {
					items[idx].Selected = !items[idx].Selected
					cur := list.GetCurrentItem()
					renderList()
					if cur >= 0 && cur < list.GetItemCount() {
						list.SetCurrentItem(cur)
					}
				})
			}
		}
		updateHeaderTitle()
	}

	filterInput.SetChangedFunc(func(text string) {
		currentFilter = text
		filteredIndices = filterExportItems(items, currentFilter)
		renderList()
		if list.GetItemCount() > 0 {
			list.SetCurrentItem(0)
		}
	})

	toggleCurrentItem := func() {
		cur := list.GetCurrentItem()
		if cur >= 0 && cur < len(filteredIndices) {
			origIdx := filteredIndices[cur]
			items[origIdx].Selected = !items[origIdx].Selected
			renderList()
			list.SetCurrentItem(cur)
		}
	}

	proceedToSettings := func() {
		selCount := 0
		for _, it := range items {
			if it.Selected {
				selCount++
			}
		}
		if selCount == 0 {
			updateFooterText("Please select at least one database object to export")
			return
		}
		showExportSettingsForm(app, db, dbName, items)
	}

	filterInput.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyEnter, tcell.KeyDown:
			if list.GetItemCount() > 0 {
				app.SetFocus(list)
			}
			return nil
		case tcell.KeyTab:
			app.SetFocus(list)
			return nil
		case tcell.KeyEscape:
			layout := CreateLayoutWithFooter(app, mainFlex)
			app.SetRoot(layout, true)
			return nil
		}
		return event
	})

	list.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyRune {
			switch event.Rune() {
			case ' ':
				toggleCurrentItem()
				return nil
			case 'a', 'A':
				for _, origIdx := range filteredIndices {
					items[origIdx].Selected = true
				}
				cur := list.GetCurrentItem()
				renderList()
				list.SetCurrentItem(cur)
				return nil
			case 'n', 'N':
				for _, origIdx := range filteredIndices {
					items[origIdx].Selected = false
				}
				cur := list.GetCurrentItem()
				renderList()
				list.SetCurrentItem(cur)
				return nil
			case 'i', 'I':
				for _, origIdx := range filteredIndices {
					items[origIdx].Selected = !items[origIdx].Selected
				}
				cur := list.GetCurrentItem()
				renderList()
				list.SetCurrentItem(cur)
				return nil
			case '/', 's', 'S':
				app.SetFocus(filterInput)
				return nil
			}
		}

		switch event.Key() {
		case tcell.KeyEnter:
			proceedToSettings()
			return nil
		case tcell.KeyTab:
			app.SetFocus(filterInput)
			return nil
		case tcell.KeyUp:
			if list.GetCurrentItem() == 0 {
				app.SetFocus(filterInput)
				return nil
			}
		case tcell.KeyEscape:
			if currentFilter != "" {
				filterInput.SetText("")
				currentFilter = ""
				filteredIndices = filterExportItems(items, currentFilter)
				renderList()
				return nil
			}
			layout := CreateLayoutWithFooter(app, mainFlex)
			app.SetRoot(layout, true)
			return nil
		}
		return event
	})

	renderList()

	hint := tview.NewTextView().
		SetDynamicColors(true).
		SetTextAlign(tview.AlignCenter).
		SetText(FormatThemeMarkup(" [yellow::b]SPACE[-::-] Toggle  [gray]│[-] [lime::b]a[-::-] Select All  [gray]│[-] [lime::b]n[-::-] Deselect All  [gray]│[-] [lime::b]i[-::-] Invert  [gray]│[-] [aqua::b]/ or Tab[-::-] Search  [gray]│[-] [aqua::b]ENTER[-::-] Continue  [gray]│[-] [white::b]ESC[-::-] Cancel "))
	hint.SetBackgroundColor(CurrentTheme.HeaderBg)

	filterBar := tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(filterInput, 0, 1, true)
	filterBar.SetBackgroundColor(CurrentTheme.SurfaceBg)

	listWrapper.
		AddItem(filterBar, 1, 0, false).
		AddItem(list, 0, 1, true)

	outerFlex := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(listWrapper, 0, 1, true).
		AddItem(hint, 1, 0, false)

	layout := CreateLayoutWithFooter(app, outerFlex)
	app.SetRoot(layout, true).SetFocus(list)
}

func showExportSettingsForm(app *tview.Application, db *sql.DB, dbName string, items []ExportItem) {
	defaultFileName := fmt.Sprintf("./export/pheri_%s_%s.sql.gz", dbName, time.Now().Format("20060102_150405"))

	selectedCount := 0
	for _, it := range items {
		if it.Selected {
			selectedCount++
		}
	}

	form := tview.NewForm()
	form.SetBorder(true).
		SetTitle(fmt.Sprintf(" [ Export Settings (%d of %d objects selected) ] ", selectedCount, len(items))).
		SetTitleAlign(tview.AlignCenter).
		SetBorderColor(CurrentTheme.BorderFocused).
		SetTitleColor(CurrentTheme.TitleFocused).
		SetBorderPadding(1, 1, 3, 3)

	form.AddCheckbox("Include Table & Object DDL Schema", true, nil)
	form.AddCheckbox("Include Table Data Rows (INSERT statements)", true, nil)
	form.AddDropDown("Export Format", []string{"SQL Script Compressed (.sql.gz)", "SQL Script Plain (.sql)", "JSON (.json)", "CSV Folder (.csv)"}, 0, nil)
	form.AddInputField("Output Target File/Path", defaultFileName, 50, nil, nil)

	form.AddButton(" Start Export ", func() {
		opts := InteractiveExportOptions{
			SelectedItems: items,
			IncludeSchema: form.GetFormItem(0).(*tview.Checkbox).IsChecked(),
			IncludeData:   form.GetFormItem(1).(*tview.Checkbox).IsChecked(),
		}

		_, formatStr := form.GetFormItem(2).(*tview.DropDown).GetCurrentOption()
		if strings.Contains(formatStr, "JSON") {
			opts.Format = "JSON"
		} else if strings.Contains(formatStr, "CSV") {
			opts.Format = "CSV"
		} else {
			opts.Format = "SQL"
		}

		opts.OutputPath = form.GetFormItem(3).(*tview.InputField).GetText()
		if (strings.Contains(formatStr, "Compressed") || strings.HasSuffix(strings.ToLower(opts.OutputPath), ".gz")) && !strings.HasSuffix(strings.ToLower(opts.OutputPath), ".gz") {
			opts.OutputPath += ".gz"
		}

		executeInteractiveExport(app, db, dbName, opts)
	})

	form.AddButton(" Back to Objects ", func() {
		showItemSelector(app, db, dbName, items)
	})

	form.AddButton(" Cancel ", func() {
		layout := CreateLayoutWithFooter(app, mainFlex)
		app.SetRoot(layout, true)
	})

	form.SetBackgroundColor(CurrentTheme.SurfaceBg)
	form.SetFieldBackgroundColor(CurrentTheme.FieldBg)
	form.SetFieldTextColor(CurrentTheme.TextPrimary)
	form.SetLabelColor(CurrentTheme.TextPrimary)
	form.SetButtonBackgroundColor(CurrentTheme.SelectedBg)
	form.SetButtonTextColor(CurrentTheme.SelectedFg)

	layout := tview.NewFlex().
		SetDirection(tview.FlexRow).
		AddItem(nil, 0, 1, false).
		AddItem(tview.NewFlex().
			SetDirection(tview.FlexColumn).
			AddItem(nil, 0, 1, false).
			AddItem(form, 64, 1, true).
			AddItem(nil, 0, 1, false), 16, 1, true).
		AddItem(nil, 0, 1, false)

	app.SetRoot(CreateLayoutWithFooter(app, layout), true).SetFocus(form)
}

func executeInteractiveExport(app *tview.Application, db *sql.DB, dbName string, opts InteractiveExportOptions) {
	logView := tview.NewTextView().
		SetDynamicColors(true).
		SetScrollable(true).
		SetChangedFunc(func() {
			app.Draw()
		})

	StyleBox(logView.Box, "Exporting Database: "+dbName, true)

	app.SetRoot(logView, true)

	go func() {
		logView.SetText("[cyan::b]Starting interactive export...\n\n")

		dir := filepath.Dir(opts.OutputPath)
		if dir != "." && dir != "" {
			_ = os.MkdirAll(dir, 0755)
		}

		eng := activeEngine()
		var summary strings.Builder
		summary.WriteString(dumpScriptHeader(eng, dbName, "Export Dump"))

		exportedCounts := map[string]int{}

		for _, item := range opts.SelectedItems {
			if !item.Selected {
				continue
			}

			res := processParallelExportItem(db, dbName, item, opts)
			if res.Err == nil && res.Content != "" {
				appendLog(logView, fmt.Sprintf("  [green]• Exporting %s: [white]%s", item.Type, item.DisplayName()))
				summary.WriteString(res.Content)
				switch item.Type {
				case "TABLE":
					exportedCounts["Tables"]++
					exportedCounts["Rows"] += res.RowCount
				case "VIEW", "MATVIEW":
					exportedCounts["Views"]++
				case "PROCEDURE":
					exportedCounts["Procedures"]++
				case "FUNCTION":
					exportedCounts["Functions"]++
				case "TRIGGER":
					exportedCounts["Triggers"]++
				case "EVENT":
					exportedCounts["Events"]++
				}
			} else if res.Err != nil {
				appendLog(logView, fmt.Sprintf("  [yellow]Skipped %s %s: %v", item.Type, item.DisplayName(), res.Err))
			}
		}

		summary.WriteString(dumpScriptFooter(eng))

		err := writeExportFile(opts.OutputPath, []byte(summary.String()))
		if err != nil {
			appendLog(logView, fmt.Sprintf("\n[red::b]Export Error: %v", err))
		} else {
			appendLog(logView, fmt.Sprintf("\n[lime::b]Export Complete!\n[white]Saved to: [cyan]%s\n[white]Exported: %d Tables (%d Rows), %d Views, %d Procedures, %d Functions, %d Triggers, %d Events",
				opts.OutputPath, exportedCounts["Tables"], exportedCounts["Rows"], exportedCounts["Views"],
				exportedCounts["Procedures"], exportedCounts["Functions"], exportedCounts["Triggers"], exportedCounts["Events"]))
		}

		appendLog(logView, "\n[yellow]Press ENTER or ESC to return to workspace.")

		logView.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
			if event.Key() == tcell.KeyEnter || event.Key() == tcell.KeyEscape {
				layout := CreateLayoutWithFooter(app, mainFlex)
				app.SetRoot(layout, true)
				return nil
			}
			return event
		})
	}()
}

// --- NEW SEPARATE PARALLEL WORKER EXPORT FEATURE ---

type ParallelExportResult struct {
	Item     ExportItem
	Content  string
	RowCount int
	Err      error
}

func processParallelExportItem(db *sql.DB, dbName string, item ExportItem, opts InteractiveExportOptions) ParallelExportResult {
	eng := activeEngine()
	isPG := eng == dbs.EnginePostgres
	target := exportObjectTarget(eng, dbName, item)
	var sb strings.Builder
	rowCount := 0

	switch item.Type {
	case "TABLE":
		if opts.IncludeSchema {
			ddl, err := fetchObjectDDL(db, dbName, DBObject{Schema: item.Schema, Name: item.Name, Type: "TABLE"})
			if err != nil {
				return ParallelExportResult{Item: item, Err: err}
			}
			sb.WriteString(fmt.Sprintf("-- Table structure for %s\nDROP TABLE IF EXISTS %s", item.DisplayName(), target))
			if isPG {
				sb.WriteString(" CASCADE;\n")
			} else {
				sb.WriteString(";\n")
			}
			sb.WriteString(strings.TrimRight(ddl, "; \n") + ";\n\n")
		}
		if opts.IncludeData {
			dataSQL, count := getTableDataSQLWithSchema(db, dbName, item.Schema, item.Name)
			sb.WriteString(dataSQL + "\n")
			if isPG {
				if seqSQL := buildPostgresSequenceResetSQL(db, item.Schema, item.Name); seqSQL != "" {
					sb.WriteString(seqSQL + "\n")
				}
			}
			rowCount = count
		}

	case "VIEW", "MATVIEW":
		if opts.IncludeSchema {
			ddl, err := fetchObjectDDL(db, dbName, DBObject{Schema: item.Schema, Name: item.Name, Type: item.Type})
			if err != nil {
				return ParallelExportResult{Item: item, Err: err}
			}
			dropKW := "VIEW"
			if item.Type == "MATVIEW" {
				dropKW = "MATERIALIZED VIEW"
			}
			sb.WriteString(fmt.Sprintf("-- %s structure for %s\nDROP %s IF EXISTS %s;\n%s;\n\n",
				item.Type, item.DisplayName(), dropKW, target, strings.TrimRight(ddl, "; \n")))
		}

	case "PROCEDURE", "FUNCTION", "TRIGGER", "EVENT":
		ddl, err := fetchObjectDDL(db, dbName, DBObject{Schema: item.Schema, Name: item.Name, Type: item.Type})
		if err != nil {
			return ParallelExportResult{Item: item, Err: err}
		}
		sb.WriteString(fmt.Sprintf("-- %s %s\n", item.Type, item.DisplayName()))
		if isPG {
			sb.WriteString(strings.TrimRight(ddl, "; \n") + ";\n\n")
		} else {
			sb.WriteString(fmt.Sprintf("DROP %s IF EXISTS %s;\nDELIMITER $$\n%s $$\nDELIMITER ;\n\n",
				item.Type, target, strings.TrimRight(ddl, "; \n")))
		}
	}

	return ParallelExportResult{
		Item:     item,
		Content:  sb.String(),
		RowCount: rowCount,
	}
}

func exportObjectTarget(eng dbs.Engine, dbName string, item ExportItem) string {
	if dbs.ParseEngine(string(eng)) == dbs.EnginePostgres {
		schema := item.Schema
		if strings.TrimSpace(schema) == "" {
			schema = "public"
		}
		return eng.QuoteQualified(schema, item.Name)
	}
	return eng.QuoteIdentifier(item.Name)
}

// ShowParallelWorkerExportModal launches the separate concurrent worker pool export feature (Ctrl+W)
func ShowParallelWorkerExportModal(app *tview.Application, db *sql.DB, dbName string) {
	logView := tview.NewTextView().
		SetDynamicColors(true).
		SetScrollable(true).
		SetChangedFunc(func() {
			app.Draw()
		})

	StyleBox(logView.Box, "Parallel Worker Export: "+dbName, true)

	app.SetRoot(logView, true)

	go func() {
		appendLog(logView, "[cyan::b]Launching Parallel Go Goroutine Worker Pool Export...\n\n")

		items := listExportItems(db, dbName)
		if len(items) == 0 {
			appendLog(logView, "[red]No exportable objects found in database.")
			return
		}

		opts := InteractiveExportOptions{
			SelectedItems: items,
			IncludeSchema: true,
			IncludeData:   true,
			OutputPath:    fmt.Sprintf("./export/parallel_%s_%s.sql.gz", dbName, time.Now().Format("20060102_150405")),
		}

		dir := filepath.Dir(opts.OutputPath)
		if dir != "." && dir != "" {
			_ = os.MkdirAll(dir, 0755)
		}

		numWorkers := runtime.NumCPU() * 2
		if numWorkers > 16 {
			numWorkers = 16
		}
		if numWorkers > len(items) {
			numWorkers = len(items)
		}

		appendLog(logView, fmt.Sprintf("  [white]Spawning [lime]%d parallel worker goroutines[white]...\n\n", numWorkers))

		jobs := make(chan ExportItem, len(items))
		results := make(chan ParallelExportResult, len(items))

		var wg sync.WaitGroup

		for w := 1; w <= numWorkers; w++ {
			wg.Add(1)
			go func(workerID int) {
				defer wg.Done()
				for item := range jobs {
					res := processParallelExportItem(db, dbName, item, opts)
					results <- res
				}
			}(w)
		}

		for _, item := range items {
			jobs <- item
		}
		close(jobs)

		go func() {
			wg.Wait()
			close(results)
		}()

		eng := activeEngine()
		var summary strings.Builder
		summary.WriteString(dumpScriptHeader(eng, dbName, "Parallel Export Dump"))

		exportedCounts := map[string]int{}

		for res := range results {
			if res.Err != nil {
				appendLog(logView, fmt.Sprintf("  [red]Failed [%s] %s: %v", res.Item.Type, res.Item.DisplayName(), res.Err))
				continue
			}

			appendLog(logView, fmt.Sprintf("  [green]• Parallel Exported [%s]: [white]%s", res.Item.Type, res.Item.DisplayName()))
			summary.WriteString(res.Content + "\n")

			switch res.Item.Type {
			case "TABLE":
				exportedCounts["Tables"]++
				exportedCounts["Rows"] += res.RowCount
			case "VIEW", "MATVIEW":
				exportedCounts["Views"]++
			case "PROCEDURE":
				exportedCounts["Procedures"]++
			case "FUNCTION":
				exportedCounts["Functions"]++
			case "TRIGGER":
				exportedCounts["Triggers"]++
			case "EVENT":
				exportedCounts["Events"]++
			}
		}

		summary.WriteString(dumpScriptFooter(eng))

		err := writeExportFile(opts.OutputPath, []byte(summary.String()))
		if err != nil {
			appendLog(logView, fmt.Sprintf("\n[red::b]Parallel Export Error: %v", err))
		} else {
			appendLog(logView, fmt.Sprintf("\n[lime::b]Parallel Export Complete!\n[white]Saved to: [cyan]%s\n[white]Exported: %d Tables (%d Rows), %d Views, %d Procedures, %d Functions, %d Triggers, %d Events",
				opts.OutputPath, exportedCounts["Tables"], exportedCounts["Rows"], exportedCounts["Views"],
				exportedCounts["Procedures"], exportedCounts["Functions"], exportedCounts["Triggers"], exportedCounts["Events"]))
		}

		appendLog(logView, "\n[yellow]Press ENTER or ESC to return to workspace.")

		logView.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
			if event.Key() == tcell.KeyEnter || event.Key() == tcell.KeyEscape {
				layout := CreateLayoutWithFooter(app, mainFlex)
				app.SetRoot(layout, true)
				return nil
			}
			return event
		})
	}()
}

func appendLog(view *tview.TextView, msg string) {
	curr := view.GetText(false)
	view.SetText(curr + msg + "\n")
}

func getTableDDL(db *sql.DB, dbName, tableName string) (string, error) {
	return fetchObjectDDL(db, dbName, DBObject{Schema: activeGridSchema, Name: tableName, Type: "TABLE"})
}

func getViewDDL(db *sql.DB, dbName, viewName string) (string, error) {
	return fetchObjectDDL(db, dbName, DBObject{Schema: activeGridSchema, Name: viewName, Type: "VIEW"})
}

func getTableDataSQL(db *sql.DB, dbName, tableName string) (string, int) {
	return getTableDataSQLWithSchema(db, dbName, activeGridSchema, tableName)
}

func getTableDataSQLWithSchema(db *sql.DB, dbName, schemaName, tableName string) (string, int) {
	eng := activeEngine()
	targetSelect := quoteActiveTable(dbName, schemaName, tableName)
	targetInsert := eng.QuoteIdentifier(tableName)
	if eng == dbs.EnginePostgres {
		targetInsert = targetSelect
	}

	query := fmt.Sprintf("SELECT * FROM %s", targetSelect)
	rows, err := db.Query(query)
	if err != nil {
		return "", 0
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil || len(cols) == 0 {
		return "", 0
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("-- Data for %s\n", targetInsert))

	quotedCols := make([]string, len(cols))
	for i, c := range cols {
		quotedCols[i] = eng.QuoteIdentifier(c)
	}

	rowCount := 0
	for rows.Next() {
		rowCount++
		values := make([]interface{}, len(cols))
		pointers := make([]interface{}, len(cols))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			continue
		}

		valStrs := make([]string, len(cols))
		for i, val := range values {
			valStrs[i] = formatExportCellLiteral(eng, val)
		}

		sb.WriteString(fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s);\n",
			targetInsert,
			strings.Join(quotedCols, ", "),
			strings.Join(valStrs, ", ")))
	}

	return sb.String(), rowCount
}

func GetProcedureDDL(db *sql.DB, dbName, procName string) (string, error) {
	return fetchObjectDDL(db, dbName, DBObject{Schema: activeGridSchema, Name: procName, Type: "PROCEDURE"})
}

func GetFunctionDDL(db *sql.DB, dbName, funcName string) (string, error) {
	return fetchObjectDDL(db, dbName, DBObject{Schema: activeGridSchema, Name: funcName, Type: "FUNCTION"})
}

// writeExportFile writes content to outputPath. If outputPath ends with ".gz", it compresses the content using gzip.
func writeExportFile(outputPath string, content []byte) error {
	dir := filepath.Dir(outputPath)
	if dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}

	isGzip := strings.HasSuffix(strings.ToLower(outputPath), ".gz")

	f, err := os.Create(outputPath)
	if err != nil {
		return err
	}
	defer f.Close()

	if isGzip {
		gz, err := gzip.NewWriterLevel(f, gzip.BestCompression)
		if err != nil {
			return err
		}

		baseName := filepath.Base(outputPath)
		if strings.HasSuffix(strings.ToLower(baseName), ".gz") {
			baseName = baseName[:len(baseName)-3]
		}
		gz.Header.Name = baseName
		gz.Header.ModTime = time.Now()

		buf := bufio.NewWriter(gz)
		if _, err := buf.Write(content); err != nil {
			_ = gz.Close()
			return err
		}
		if err := buf.Flush(); err != nil {
			_ = gz.Close()
			return err
		}
		return gz.Close()
	}

	buf := bufio.NewWriter(f)
	if _, err := buf.Write(content); err != nil {
		return err
	}
	return buf.Flush()
}
