// ui/modals.go
package ui

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"mysql-tui/util"
	"time"
)

func showErrorModal(app *tview.Application, layout tview.Primitive, message string) {
	modal := tview.NewModal().
		SetText(message).
		AddButtons([]string{"OK"}).
		SetDoneFunc(func(buttonIndex int, buttonLabel string) {
			if layout == mainFlex || layout == nil {
				restoreWorkspaceView(app, dataTable)
				if dataTable != nil && (activeSQLEditor == nil || !activeSQLEditor.IsFullscreen) {
					util.SetFocusWithBorder(app, dataTable)
				}
				return
			}
			app.SetRoot(layout, true)
			if dataTable != nil {
				util.SetFocusWithBorder(app, dataTable)
			}
		})
	app.SetRoot(modal, true)
}

func showSchemaInspectorModal(app *tview.Application, db *sql.DB, dbName, tableName string) {
	displayTarget := quoteActiveTable(dbName, activeGridSchema, tableName)
	colTable := tview.NewTable().SetBorders(true)
	StyleModalBox(colTable.Box, fmt.Sprintf("Columns of %s", displayTarget))
	StyleTable(colTable)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	colMetas, err := fetchTableColumnsForEngine(ctx, db, dbName, activeGridSchema, tableName)
	if err != nil {
		showErrorModal(app, mainFlex, "Failed to inspect columns: "+err.Error())
		return
	}

	headers := []string{"Field", "Type", "Null", "Key", "Default", "Extra"}
	for i, h := range headers {
		colTable.SetCell(0, i, tview.NewTableCell(" "+h+" ").
			SetTextColor(CurrentTheme.HeaderFg).
			SetBackgroundColor(CurrentTheme.HeaderBg).
			SetAlign(tview.AlignCenter))
	}

	for idx, cm := range colMetas {
		rIdx := idx + 1
		nullStr := "NO"
		if cm.IsNullable {
			nullStr = "YES"
		}
		defStr := ""
		if cm.HasDefault {
			defStr = cm.DefaultValue
		}
		colType := cm.ColumnType
		if colType == "" {
			colType = cm.DataType
		}
		colTable.SetCell(rIdx, 0, tview.NewTableCell(" "+cm.Name+" ").SetTextColor(CurrentTheme.AccentSuccess))
		colTable.SetCell(rIdx, 1, tview.NewTableCell(" "+colType+" ").SetTextColor(CurrentTheme.TextPrimary))
		colTable.SetCell(rIdx, 2, tview.NewTableCell(" "+nullStr+" ").SetTextColor(CurrentTheme.TextSecondary))
		colTable.SetCell(rIdx, 3, tview.NewTableCell(" "+cm.Key+" ").SetTextColor(CurrentTheme.AccentPrimary))
		colTable.SetCell(rIdx, 4, tview.NewTableCell(" "+defStr+" ").SetTextColor(CurrentTheme.TextSecondary))
		colTable.SetCell(rIdx, 5, tview.NewTableCell(" "+cm.Extra+" ").SetTextColor(CurrentTheme.TextSecondary))
	}

	idxTable := tview.NewTable().SetBorders(true)
	StyleModalBox(idxTable.Box, fmt.Sprintf("Indexes of %s", displayTarget))
	StyleTable(idxTable)

	if idxRows, err := fetchTableIndexes(ctx, db, dbName, activeGridSchema, tableName); err == nil {
		idxHeaders := []string{"Key_name", "Column_name", "Non_unique", "Index_type"}
		for i, h := range idxHeaders {
			idxTable.SetCell(0, i, tview.NewTableCell(" "+h+" ").
				SetTextColor(CurrentTheme.HeaderFg).
				SetBackgroundColor(CurrentTheme.HeaderBg).
				SetAlign(tview.AlignCenter))
		}
		for i, row := range idxRows {
			irIdx := i + 1
			idxTable.SetCell(irIdx, 0, tview.NewTableCell(" "+row[0]+" ").SetTextColor(CurrentTheme.AccentPrimary))
			idxTable.SetCell(irIdx, 1, tview.NewTableCell(" "+row[1]+" ").SetTextColor(CurrentTheme.AccentSuccess))
			idxTable.SetCell(irIdx, 2, tview.NewTableCell(" "+row[2]+" ").SetTextColor(CurrentTheme.TextPrimary))
			idxTable.SetCell(irIdx, 3, tview.NewTableCell(" "+row[3]+" ").SetTextColor(CurrentTheme.TextSecondary))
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
			restoreWorkspaceView(app, tableList)
			if dataTable != nil && (activeSQLEditor == nil || !activeSQLEditor.IsFullscreen) {
				util.SetFocusWithBorder(app, dataTable)
			}
			return nil
		}
		return event
	})

	app.SetRoot(layout, true).SetFocus(colTable)
}
