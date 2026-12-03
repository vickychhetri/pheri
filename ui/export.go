// ui/export.go
package ui

import (
	"bufio"
	"compress/gzip"
	"database/sql"
	"fmt"
	"mysql-tui/ui/schemaddl"
	"mysql-tui/util"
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
	Name     string
	Type     string // "TABLE", "VIEW", "PROCEDURE", "FUNCTION", "TRIGGER", "EVENT"
	Selected bool
}

type InteractiveExportOptions struct {
	SelectedItems []ExportItem
	IncludeSchema bool
	IncludeData   bool
	Format        string // "SQL", "JSON", "CSV"
	OutputPath    string
}

func ShowExportWizardModal(app *tview.Application, db *sql.DB, dbName string) {
	// Fetch all objects from database
	var items []ExportItem

	// 1. Tables & Views
	tRows, err := db.Query("SELECT table_name, table_type FROM information_schema.tables WHERE table_schema = ?", dbName)
	if err == nil {
		defer tRows.Close()
		for tRows.Next() {
			var name, tType string
			if err := tRows.Scan(&name, &tType); err == nil {
				kind := "TABLE"
				if strings.Contains(tType, "VIEW") {
					kind = "VIEW"
				}
				items = append(items, ExportItem{Name: name, Type: kind, Selected: true})
			}
		}
	}

	// 2. Routines (Procedures & Functions)
	rRows, err := db.Query("SELECT routine_name, routine_type FROM information_schema.routines WHERE routine_schema = ?", dbName)
	if err == nil {
		defer rRows.Close()
		for rRows.Next() {
			var name, rType string
			if err := rRows.Scan(&name, &rType); err == nil {
				items = append(items, ExportItem{Name: name, Type: strings.ToUpper(rType), Selected: true})
			}
		}
	}

	// 3. Triggers
	trRows, err := db.Query("SELECT trigger_name FROM information_schema.triggers WHERE trigger_schema = ?", dbName)
	if err == nil {
		defer trRows.Close()
		for trRows.Next() {
			var name string
			if err := trRows.Scan(&name); err == nil {
				items = append(items, ExportItem{Name: name, Type: "TRIGGER", Selected: true})
			}
		}
	}

	// 4. Events
	evRows, err := db.Query("SELECT event_name FROM information_schema.events WHERE event_schema = ?", dbName)
	if err == nil {
		defer evRows.Close()
		for evRows.Next() {
			var name string
			if err := evRows.Scan(&name); err == nil {
				items = append(items, ExportItem{Name: name, Type: "EVENT", Selected: true})
			}
		}
	}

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
			item.Name,
		)
	} else {
		raw = fmt.Sprintf(" %s [gray::d]%-5s[-::-]  [gray]%s[-::-]",
			fmt.Sprintf("[gray::d]%s[-::-]", tview.Escape("[ ]")),
			item.Type,
			item.Name,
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
	} else if strings.HasPrefix(query, "event:") {
		typeFilter = "EVENT"
		nameFilter = strings.TrimSpace(strings.TrimPrefix(query, "event:"))
	}

	var indices []int
	for i, it := range items {
		if typeFilter != "" && !strings.EqualFold(it.Type, typeFilter) {
			continue
		}
		if nameFilter == "" || strings.Contains(strings.ToLower(it.Name), nameFilter) {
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

		var summary strings.Builder
		summary.WriteString(fmt.Sprintf("-- Pheri MySQL Export Dump\n-- Database: %s\n-- Timestamp: %s\n\n",
			dbName, time.Now().Format(time.RFC3339)))
		summary.WriteString("SET FOREIGN_KEY_CHECKS=0;\nSET SQL_MODE=\"NO_AUTO_VALUE_ON_ZERO\";\n\n")

		exportedCounts := map[string]int{}

		for _, item := range opts.SelectedItems {
			if !item.Selected {
				continue
			}

			switch item.Type {
			case "TABLE":
				appendLog(logView, "  [green]• Exporting Table: [white]"+item.Name)
				if opts.IncludeSchema {
					ddl, err := getTableDDL(db, dbName, item.Name)
					if err == nil {
						summary.WriteString(fmt.Sprintf("-- Table structure for `%s`\nDROP TABLE IF EXISTS `%s`;\n%s;\n\n", item.Name, item.Name, ddl))
					}
				}
				if opts.IncludeData {
					dataSQL, count := getTableDataSQL(db, dbName, item.Name)
					summary.WriteString(dataSQL + "\n\n")
					exportedCounts["Rows"] += count
				}
				exportedCounts["Tables"]++

			case "VIEW":
				appendLog(logView, "  [green]• Exporting View: [white]"+item.Name)
				if opts.IncludeSchema {
					ddl, err := getViewDDL(db, dbName, item.Name)
					if err == nil {
						summary.WriteString(fmt.Sprintf("-- View structure for `%s`\nDROP VIEW IF EXISTS `%s`;\n%s;\n\n", item.Name, item.Name, ddl))
						exportedCounts["Views"]++
					}
				}

			case "PROCEDURE":
				appendLog(logView, "  [green]• Exporting Procedure: [white]"+item.Name)
				ddl, err := GetProcedureDDL(db, dbName, item.Name)
				if err == nil {
					summary.WriteString(fmt.Sprintf("-- Procedure `%s`\nDROP PROCEDURE IF EXISTS `%s`;\nDELIMITER $$\n%s $$\nDELIMITER ;\n\n", item.Name, item.Name, ddl))
					exportedCounts["Procedures"]++
				}

			case "FUNCTION":
				appendLog(logView, "  [green]• Exporting Function: [white]"+item.Name)
				ddl, err := GetFunctionDDL(db, dbName, item.Name)
				if err == nil {
					summary.WriteString(fmt.Sprintf("-- Function `%s`\nDROP FUNCTION IF EXISTS `%s`;\nDELIMITER $$\n%s $$\nDELIMITER ;\n\n", item.Name, item.Name, ddl))
					exportedCounts["Functions"]++
				}

			case "TRIGGER":
				appendLog(logView, "  [green]• Exporting Trigger: [white]"+item.Name)
				ddl, err := schemaddl.GetTriggerDDL(db, dbName, item.Name)
				if err == nil {
					summary.WriteString(fmt.Sprintf("-- Trigger `%s`\nDROP TRIGGER IF EXISTS `%s`;\nDELIMITER $$\n%s $$\nDELIMITER ;\n\n", item.Name, item.Name, ddl))
					exportedCounts["Triggers"]++
				}

			case "EVENT":
				appendLog(logView, "  [green]• Exporting Event: [white]"+item.Name)
				ddl, err := schemaddl.GetEventDDL(db, dbName, item.Name)
				if err == nil {
					summary.WriteString(fmt.Sprintf("-- Event `%s`\nDROP EVENT IF EXISTS `%s`;\nDELIMITER $$\n%s $$\nDELIMITER ;\n\n", item.Name, item.Name, ddl))
					exportedCounts["Events"]++
				}
			}
		}

		summary.WriteString("SET FOREIGN_KEY_CHECKS=1;\n")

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
	var sb strings.Builder
	rowCount := 0

	switch item.Type {
	case "TABLE":
		if opts.IncludeSchema {
			ddl, err := getTableDDL(db, dbName, item.Name)
			if err != nil {
				return ParallelExportResult{Item: item, Err: err}
			}
			sb.WriteString(fmt.Sprintf("-- Table structure for `%s`\nDROP TABLE IF EXISTS `%s`;\n%s;\n\n", item.Name, item.Name, ddl))
		}
		if opts.IncludeData {
			dataSQL, count := getTableDataSQL(db, dbName, item.Name)
			sb.WriteString(dataSQL + "\n\n")
			rowCount = count
		}

	case "VIEW":
		if opts.IncludeSchema {
			ddl, err := getViewDDL(db, dbName, item.Name)
			if err != nil {
				return ParallelExportResult{Item: item, Err: err}
			}
			sb.WriteString(fmt.Sprintf("-- View structure for `%s`\nDROP VIEW IF EXISTS `%s`;\n%s;\n\n", item.Name, item.Name, ddl))
		}

	case "PROCEDURE":
		ddl, err := GetProcedureDDL(db, dbName, item.Name)
		if err != nil {
			return ParallelExportResult{Item: item, Err: err}
		}
		sb.WriteString(fmt.Sprintf("-- Procedure `%s`\nDROP PROCEDURE IF EXISTS `%s`;\nDELIMITER $$\n%s $$\nDELIMITER ;\n\n", item.Name, item.Name, ddl))

	case "FUNCTION":
		ddl, err := GetFunctionDDL(db, dbName, item.Name)
		if err != nil {
			return ParallelExportResult{Item: item, Err: err}
		}
		sb.WriteString(fmt.Sprintf("-- Function `%s`\nDROP FUNCTION IF EXISTS `%s`;\nDELIMITER $$\n%s $$\nDELIMITER ;\n\n", item.Name, item.Name, ddl))

	case "TRIGGER":
		ddl, err := schemaddl.GetTriggerDDL(db, dbName, item.Name)
		if err != nil {
			return ParallelExportResult{Item: item, Err: err}
		}
		sb.WriteString(fmt.Sprintf("-- Trigger `%s`\nDROP TRIGGER IF EXISTS `%s`;\nDELIMITER $$\n%s $$\nDELIMITER ;\n\n", item.Name, item.Name, ddl))

	case "EVENT":
		ddl, err := schemaddl.GetEventDDL(db, dbName, item.Name)
		if err != nil {
			return ParallelExportResult{Item: item, Err: err}
		}
		sb.WriteString(fmt.Sprintf("-- Event `%s`\nDROP EVENT IF EXISTS `%s`;\nDELIMITER $$\n%s $$\nDELIMITER ;\n\n", item.Name, item.Name, ddl))
	}

	return ParallelExportResult{
		Item:     item,
		Content:  sb.String(),
		RowCount: rowCount,
	}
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

		// 1. Fetch items to export
		var items []ExportItem

		tRows, err := db.Query("SELECT table_name, table_type FROM information_schema.tables WHERE table_schema = ?", dbName)
		if err == nil {
			defer tRows.Close()
			for tRows.Next() {
				var name, tType string
				if err := tRows.Scan(&name, &tType); err == nil {
					kind := "TABLE"
					if strings.Contains(tType, "VIEW") {
						kind = "VIEW"
					}
					items = append(items, ExportItem{Name: name, Type: kind, Selected: true})
				}
			}
		}

		rRows, err := db.Query("SELECT routine_name, routine_type FROM information_schema.routines WHERE routine_schema = ?", dbName)
		if err == nil {
			defer rRows.Close()
			for rRows.Next() {
				var name, rType string
				if err := rRows.Scan(&name, &rType); err == nil {
					items = append(items, ExportItem{Name: name, Type: strings.ToUpper(rType), Selected: true})
				}
			}
		}

		trRows, err := db.Query("SELECT trigger_name FROM information_schema.triggers WHERE trigger_schema = ?", dbName)
		if err == nil {
			defer trRows.Close()
			for trRows.Next() {
				var name string
				if err := trRows.Scan(&name); err == nil {
					items = append(items, ExportItem{Name: name, Type: "TRIGGER", Selected: true})
				}
			}
		}

		evRows, err := db.Query("SELECT event_name FROM information_schema.events WHERE event_schema = ?", dbName)
		if err == nil {
			defer evRows.Close()
			for evRows.Next() {
				var name string
				if err := evRows.Scan(&name); err == nil {
					items = append(items, ExportItem{Name: name, Type: "EVENT", Selected: true})
				}
			}
		}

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

		var summary strings.Builder
		summary.WriteString(fmt.Sprintf("-- Pheri MySQL Parallel Export Dump\n-- Database: %s\n-- Timestamp: %s\n\n",
			dbName, time.Now().Format(time.RFC3339)))
		summary.WriteString("SET FOREIGN_KEY_CHECKS=0;\nSET SQL_MODE=\"NO_AUTO_VALUE_ON_ZERO\";\n\n")

		exportedCounts := map[string]int{}

		for res := range results {
			if res.Err != nil {
				appendLog(logView, fmt.Sprintf("  [red]Failed [%s] %s: %v", res.Item.Type, res.Item.Name, res.Err))
				continue
			}

			appendLog(logView, fmt.Sprintf("  [green]• Parallel Exported [%s]: [white]%s", res.Item.Type, res.Item.Name))
			summary.WriteString(res.Content + "\n\n")

			switch res.Item.Type {
			case "TABLE":
				exportedCounts["Tables"]++
				exportedCounts["Rows"] += res.RowCount
			case "VIEW":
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

		summary.WriteString("SET FOREIGN_KEY_CHECKS=1;\n")

		err = writeExportFile(opts.OutputPath, []byte(summary.String()))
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
	query := fmt.Sprintf("SHOW CREATE TABLE `%s`.`%s`", dbName, tableName)
	row := db.QueryRow(query)
	var name, ddl string
	err := row.Scan(&name, &ddl)
	return ddl, err
}

func getViewDDL(db *sql.DB, dbName, viewName string) (string, error) {
	query := fmt.Sprintf("SHOW CREATE VIEW `%s`.`%s`", dbName, viewName)
	row := db.QueryRow(query)
	var name, ddl, charset, collation string
	err := row.Scan(&name, &ddl, &charset, &collation)
	return ddl, err
}

func getTableDataSQL(db *sql.DB, dbName, tableName string) (string, int) {
	query := fmt.Sprintf("SELECT * FROM `%s`.`%s`", dbName, tableName)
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
	sb.WriteString(fmt.Sprintf("-- Data for `%s`\n", tableName))

	quotedCols := make([]string, len(cols))
	for i, c := range cols {
		quotedCols[i] = util.QuoteIdentifier(c)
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
			if val == nil {
				valStrs[i] = "NULL"
			} else {
				switch v := val.(type) {
				case []byte:
					valStrs[i] = fmt.Sprintf("'%s'", strings.ReplaceAll(string(v), "'", "''"))
				case string:
					valStrs[i] = fmt.Sprintf("'%s'", strings.ReplaceAll(v, "'", "''"))
				default:
					valStrs[i] = fmt.Sprintf("'%v'", v)
				}
			}
		}

		sb.WriteString(fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s);\n",
			util.QuoteIdentifier(tableName),
			strings.Join(quotedCols, ", "),
			strings.Join(valStrs, ", ")))
	}

	return sb.String(), rowCount
}

func GetProcedureDDL(db *sql.DB, dbName, procName string) (string, error) {
	query := fmt.Sprintf("SHOW CREATE PROCEDURE `%s`.`%s`", dbName, procName)
	row := db.QueryRow(query)
	var proc, sqlMode, createStmt, charset, collation string
	err := row.Scan(&proc, &sqlMode, &createStmt, &charset, &collation)
	return createStmt, err
}

func GetFunctionDDL(db *sql.DB, dbName, funcName string) (string, error) {
	query := fmt.Sprintf("SHOW CREATE FUNCTION `%s`.`%s`", dbName, funcName)
	row := db.QueryRow(query)
	var fn, sqlMode, createStmt, charset, collation string
	err := row.Scan(&fn, &sqlMode, &createStmt, &charset, &collation)
	return createStmt, err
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
