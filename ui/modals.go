// ui/modals.go
package ui

import (
	"database/sql"
	"fmt"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mysql-tui/util"
	"strings"
)

func showErrorModal(app *tview.Application, layout tview.Primitive, message string) {
	modal := tview.NewModal().
		SetText(message).
		AddButtons([]string{"OK"}).
		SetDoneFunc(func(buttonIndex int, buttonLabel string) {
			if layout == mainFlex || layout == nil {
				layout = CreateLayoutWithFooter(app, mainFlex)
			}
			app.SetRoot(layout, true)
			if dataTable != nil {
				util.SetFocusWithBorder(app, dataTable)
			}
		})
	app.SetRoot(modal, true)
}

func showSchemaInspectorModal(app *tview.Application, db *sql.DB, dbName, tableName string) {
	colTable := tview.NewTable().SetBorders(true)
	StyleModalBox(colTable.Box, fmt.Sprintf("Columns of `%s`", tableName))
	StyleTable(colTable)

	colQuery := fmt.Sprintf("SHOW COLUMNS FROM %s.%s", util.QuoteIdentifier(dbName), util.QuoteIdentifier(tableName))
	rows, err := db.Query(colQuery)
	if err != nil {
		showErrorModal(app, mainFlex, "Failed to inspect columns: "+err.Error())
		return
	}
	defer rows.Close()

	headers := []string{"Field", "Type", "Null", "Key", "Default", "Extra"}
	for i, h := range headers {
		colTable.SetCell(0, i, tview.NewTableCell(" "+h+" ").
			SetTextColor(CurrentTheme.HeaderFg).
			SetBackgroundColor(CurrentTheme.HeaderBg).
			SetAlign(tview.AlignCenter))
	}

	rIdx := 1
	for rows.Next() {
		var field, typ, nullStr, keyStr, extraStr sql.NullString
		var defStr sql.NullString
		if err := rows.Scan(&field, &typ, &nullStr, &keyStr, &defStr, &extraStr); err == nil {
			colTable.SetCell(rIdx, 0, tview.NewTableCell(" "+field.String+" ").SetTextColor(CurrentTheme.AccentSuccess))
			colTable.SetCell(rIdx, 1, tview.NewTableCell(" "+typ.String+" ").SetTextColor(CurrentTheme.TextPrimary))
			colTable.SetCell(rIdx, 2, tview.NewTableCell(" "+nullStr.String+" ").SetTextColor(CurrentTheme.TextSecondary))
			colTable.SetCell(rIdx, 3, tview.NewTableCell(" "+keyStr.String+" ").SetTextColor(CurrentTheme.AccentPrimary))
			colTable.SetCell(rIdx, 4, tview.NewTableCell(" "+defStr.String+" ").SetTextColor(CurrentTheme.TextSecondary))
			colTable.SetCell(rIdx, 5, tview.NewTableCell(" "+extraStr.String+" ").SetTextColor(CurrentTheme.TextSecondary))
			rIdx++
		}
	}

	idxTable := tview.NewTable().SetBorders(true)
	StyleModalBox(idxTable.Box, fmt.Sprintf("Indexes of `%s`", tableName))
	StyleTable(idxTable)

	idxQuery := fmt.Sprintf("SHOW INDEX FROM %s.%s", util.QuoteIdentifier(dbName), util.QuoteIdentifier(tableName))
	idxRows, err := db.Query(idxQuery)
	if err == nil {
		defer idxRows.Close()
		idxHeaders := []string{"Key_name", "Column_name", "Non_unique", "Index_type"}
		for i, h := range idxHeaders {
			idxTable.SetCell(0, i, tview.NewTableCell(" "+h+" ").
				SetTextColor(CurrentTheme.HeaderFg).
				SetBackgroundColor(CurrentTheme.HeaderBg).
				SetAlign(tview.AlignCenter))
		}
		irIdx := 1
		for idxRows.Next() {
			cols, _ := idxRows.Columns()
			scanVals := make([]interface{}, len(cols))
			for i := range scanVals {
				scanVals[i] = new(sql.NullString)
			}
			if scanErr := idxRows.Scan(scanVals...); scanErr == nil {
				kName := scanVals[2].(*sql.NullString).String
				cName := scanVals[4].(*sql.NullString).String
				nuName := scanVals[1].(*sql.NullString).String
				iType := scanVals[10].(*sql.NullString).String

				idxTable.SetCell(irIdx, 0, tview.NewTableCell(" "+kName+" ").SetTextColor(CurrentTheme.AccentPrimary))
				idxTable.SetCell(irIdx, 1, tview.NewTableCell(" "+cName+" ").SetTextColor(CurrentTheme.AccentSuccess))
				idxTable.SetCell(irIdx, 2, tview.NewTableCell(" "+nuName+" ").SetTextColor(CurrentTheme.TextPrimary))
				idxTable.SetCell(irIdx, 3, tview.NewTableCell(" "+iType+" ").SetTextColor(CurrentTheme.TextSecondary))
				irIdx++
			}
		}
	}

	colTable.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyTab {
			app.SetFocus(idxTable)
			return nil
		}
		return event
	})

	idxTable.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyTab {
			app.SetFocus(colTable)
			return nil
		}
		return event
	})

	hintView := tview.NewTextView().
		SetDynamicColors(true).
		SetTextAlign(tview.AlignCenter).
		SetText("[yellow]Press [white::b]ESC[::-][yellow] or [white::b]ENTER[::-][yellow] to close inspector | [white::b]TAB[::-][yellow] to switch between Columns & Indexes")

	layout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(colTable, 0, 2, true).
		AddItem(idxTable, 0, 1, false).
		AddItem(hintView, 1, 0, false)

	layout.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEscape || event.Key() == tcell.KeyEnter {
			fullL := CreateLayoutWithFooter(app, mainFlex)
			app.SetRoot(fullL, true)
			if dataTable != nil {
				util.SetFocusWithBorder(app, dataTable)
			} else {
				app.SetFocus(tableList)
			}
			return nil
		}
		return event
	})

	app.SetRoot(layout, true).SetFocus(colTable)
}

func showHelpModal(app *tview.Application) {
	ShowComprehensiveHelpModal(app)
}

// Remove formatting codes like [::b]
func stripFormatting(s string) string {
	s = strings.ReplaceAll(s, "[::b]", "")
	s = strings.ReplaceAll(s, "[::u]", "")
	return s
}
