// ui/sidebar.go
package ui

import (
	"database/sql"
	"fmt"
	"github.com/rivo/tview"
	"mysql-tui/dbs"
	"strings"
)

var searchFiltertext string
var IsSearchStateEnabled = false

func filterTableList(
	search string,
	allTable []DBObject,
	list *tview.List,
	queryBox *tview.TextArea,
	dataTable *tview.Table,
	app *tview.Application,
	db *sql.DB,
	dbName string,
) {
	list.Clear()
	search = strings.ToLower(search)

	var typeFilter string
	if strings.Contains(search, ":") {
		parts := strings.SplitN(search, ":", 2)
		typeFilter = strings.TrimSpace(parts[0])
		search = strings.TrimSpace(parts[1])
	}

	if typeFilter == "db" {
		if dataBaseList != nil {
			dataBaseList.Clear()
		}
		for _, filterDbName := range allDatabases {
			// if strings.ToLower(filterDbName)

			if strings.Contains(strings.ToLower(filterDbName), search) {
				dataBaseList.AddItem("  "+filterDbName, "Press Enter to open database", 0, func() {
					IsSearchStateEnabled = false
					UseDatabase(app, db, filterDbName)
				})
			}

		}

	} else {
		isPG := activeEngine() == dbs.EnginePostgres
		for _, obj := range allTable {
			if isPG && activeSchemaFilter != "" && typeFilter != "schema" {
				if obj.Schema != activeSchemaFilter {
					continue
				}
			}

			// Match type filter if present (supports schema, proc, func, trig, view, matview, table)
			if typeFilter != "" {
				tf := strings.ToLower(typeFilter)
				ot := strings.ToLower(obj.Type)
				if tf == "schema" {
					if !strings.Contains(strings.ToLower(obj.Schema), search) {
						continue
					}
					curObj := obj
					cleanName := fmt.Sprintf(" %s %s", FormatSchemaObjectBadge(curObj.Type), obj.DisplayName())
					list.AddItem(cleanName, "Press Enter to use", 0, func() {
						activateSchemaObject(app, db, queryBox, dataTable, dbName, curObj)
					})
					continue
				}
				match := (ot == tf) ||
					(tf == "proc" && ot == "procedure") ||
					(tf == "func" && ot == "function") ||
					(tf == "trig" && ot == "trigger") ||
					(tf == "view" && ot == "view") ||
					((tf == "matview" || tf == "mview") && ot == "matview") ||
					(tf == "table" && ot == "table")
				if !match {
					continue
				}
			}

			displayName := obj.DisplayName()
			if isPG && activeSchemaFilter != "" {
				displayName = obj.Name
			}
			if search == "" || strings.Contains(strings.ToLower(displayName), search) || strings.Contains(strings.ToLower(obj.DisplayName()), search) {
				curObj := obj
				cleanName := fmt.Sprintf(" %s %s", FormatSchemaObjectBadge(curObj.Type), displayName)
				list.AddItem(cleanName, "Press Enter to use", 0, func() {
					activateSchemaObject(app, db, queryBox, dataTable, dbName, curObj)
				})
			}
		}
	}
}

var isSidebarCollapsed bool
var mainLeftPanel *tview.Flex
var mainCenterPanel *tview.Flex

func toggleSidebarVisibility(app *tview.Application) {
	if mainFlex == nil || mainLeftPanel == nil || mainCenterPanel == nil {
		return
	}
	isSidebarCollapsed = !isSidebarCollapsed
	mainFlex.Clear()
	if isSidebarCollapsed {
		mainFlex.AddItem(mainCenterPanel, 0, 1, true)
		if activeSQLEditor != nil && activeSQLEditor.ViewMode == EditorModeFullscreen {
			updateFooterText("Sidebar collapsed (applies when exiting Full-Screen).")
		} else {
			updateFooterText("Sidebar collapsed (Full width view). Press Ctrl+B to restore.")
		}
	} else {
		mainFlex.AddItem(mainLeftPanel, 32, 0, false).
			AddItem(mainCenterPanel, 0, 1, true)
		if activeSQLEditor != nil && activeSQLEditor.ViewMode == EditorModeFullscreen {
			updateFooterText("Sidebar restored (applies when exiting Full-Screen).")
		} else {
			updateFooterText("Sidebar restored.")
		}
	}
}
