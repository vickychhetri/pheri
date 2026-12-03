// ui/sidebar.go
package ui

import (
	"database/sql"
	"fmt"
	"github.com/rivo/tview"
	"mysql-tui/ui/schemaddl"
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
		for _, obj := range allTable {
			// Match type filter if present (supports proc, func, trig, view, table)
			if typeFilter != "" {
				tf := strings.ToLower(typeFilter)
				ot := strings.ToLower(obj.Type)
				match := (ot == tf) ||
					(tf == "proc" && ot == "procedure") ||
					(tf == "func" && ot == "function") ||
					(tf == "trig" && ot == "trigger") ||
					(tf == "view" && ot == "view") ||
					(tf == "table" && ot == "table")
				if !match {
					continue
				}
			}

			// Match name
			if strings.Contains(strings.ToLower(obj.Name), search) {
				objName := obj.Name
				objType := obj.Type

				cleanName := fmt.Sprintf(" %s %s", FormatSchemaObjectBadge(obj.Type), obj.Name)
				list.AddItem(cleanName, "Press Enter to use", 0, func() {
					if isQueryRunning.Load() {
						CancelActiveQuery()
					}
					activeGridObject = objName
					activeGridObjectType = objType
					activeGridDBName = dbName
					currentGridPage = 0

					switch objType {
					case "TABLE", "VIEW":
						openTableOrView(app, db, queryBox, dataTable, dbName, objName, objType)

					case "PROCEDURE":
						query := `SELECT routine_name, data_type, is_deterministic, security_type, definer, routine_definition 
					FROM INFORMATION_SCHEMA.ROUTINES
					WHERE ROUTINE_NAME = '` + objName + `'
					AND ROUTINE_SCHEMA = '` + dbName + `' AND ROUTINE_TYPE = 'PROCEDURE';`

						routineDefinition, err := schemaddl.ExeQueryToData(db, objName, query, dbName, "PROCEDURE")
						if err != nil {
							showErrorModal(app, mainFlex, "Failed to execute query: "+err.Error())
							return
						}

						setEditorText(queryBox, routineDefinition)
						if activeSQLEditor != nil {
							app.SetFocus(activeSQLEditor.Editor)
						} else {
							app.SetFocus(queryBox)
						}

					case "FUNCTION":
						query := `SELECT routine_name, data_type, is_deterministic, security_type, definer, routine_definition 
					FROM INFORMATION_SCHEMA.ROUTINES
					WHERE ROUTINE_NAME = '` + objName + `'
					AND ROUTINE_SCHEMA = '` + dbName + `' AND ROUTINE_TYPE = 'FUNCTION';`
						routineDefinition, err := schemaddl.ExeQueryToData(db, objName, query, dbName, "FUNCTION")
						if err != nil {
							showErrorModal(app, mainFlex, "Failed to execute query: "+err.Error())
							return
						}

						setEditorText(queryBox, routineDefinition)
						if activeSQLEditor != nil {
							app.SetFocus(activeSQLEditor.Editor)
						} else {
							app.SetFocus(queryBox)
						}

					case "TRIGGER":
						definition, err := schemaddl.GetTriggerDDL(db, dbName, objName)
						if err != nil {
							showErrorModal(app, mainFlex, "Failed to fetch trigger: "+err.Error())
							return
						}
						setEditorText(queryBox, definition)
						if activeSQLEditor != nil {
							app.SetFocus(activeSQLEditor.Editor)
						} else {
							app.SetFocus(queryBox)
						}

					case "EVENT":
						definition, err := schemaddl.GetEventDDL(db, dbName, objName)
						if err != nil {
							showErrorModal(app, mainFlex, "Failed to fetch event: "+err.Error())
							return
						}
						setEditorText(queryBox, definition)
						if activeSQLEditor != nil {
							app.SetFocus(activeSQLEditor.Editor)
						} else {
							app.SetFocus(queryBox)
						}
					}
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
