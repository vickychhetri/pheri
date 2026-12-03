// ui/browser.go
package ui

import (
	"database/sql"
	"fmt"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"log"
	"mysql-tui/phhistory"
	"mysql-tui/ui/schemaddl"
	"mysql-tui/util"
	"os"
	"strings"
)

var dataTable *tview.Table
var resultsContainer *tview.Flex
var resultTabBar *tview.TextView
var dataBaseList *tview.List
var tableList *tview.List
var allDatabases []string
var activeSQLEditor *SQLEditor

// var allTables []string
type DBObject struct {
	Name string
	Type string
}

var allTables []DBObject

var mainFlex *tview.Flex
var activeQueryPanel *tview.Flex
var editorExpandButton *tview.Button
var editorFullButton *tview.Button

// setEditorViewMode applies Default, Expanded (~60% height), or Fullscreen layout to the SQL editor.
func setEditorViewMode(app *tview.Application, mode EditorViewMode) {
	if activeSQLEditor == nil {
		return
	}
	wasFullscreen := activeSQLEditor.ViewMode == EditorModeFullscreen
	activeSQLEditor.SetViewMode(mode)

	if editorExpandButton != nil {
		if mode == EditorModeExpanded {
			editorExpandButton.SetLabel(" Default ")
		} else {
			editorExpandButton.SetLabel(" Expand ")
		}
	}
	if editorFullButton != nil {
		if mode == EditorModeFullscreen {
			editorFullButton.SetLabel(" Restore ")
		} else {
			editorFullButton.SetLabel(" Full ")
		}
	}

	if mainCenterPanel != nil && activeQueryPanel != nil {
		switch mode {
		case EditorModeDefault:
			mainCenterPanel.ResizeItem(activeQueryPanel, 9, 0)
			if resultsContainer != nil {
				mainCenterPanel.ResizeItem(resultsContainer, 0, 1)
			}
		case EditorModeExpanded:
			mainCenterPanel.ResizeItem(activeQueryPanel, 0, 3)
			if resultsContainer != nil {
				mainCenterPanel.ResizeItem(resultsContainer, 0, 2)
			}
		}
	}

	if mode == EditorModeFullscreen {
		if app != nil && activeQueryPanel != nil {
			app.SetRoot(CreateLayoutWithFooter(app, activeQueryPanel), true)
			if activeSQLEditor.Editor != nil {
				app.SetFocus(activeSQLEditor.Editor)
			}
		}
		updateFooterText("SQL Editor Full-Screen mode. Press F11 or Esc to restore.")
		return
	}

	if wasFullscreen && app != nil && mainFlex != nil {
		app.SetRoot(CreateLayoutWithFooter(app, mainFlex), true)
		if activeSQLEditor.Editor != nil {
			app.SetFocus(activeSQLEditor.Editor)
		}
	}
	if mode == EditorModeExpanded {
		updateFooterText("SQL Editor expanded (60% height). Press Ctrl+G for default or F11 for full-screen.")
	} else {
		updateFooterText("SQL Editor set to default size.")
	}
}

// toggleEditorExpand toggles between Default and Expanded SQL editor sizes.
func toggleEditorExpand(app *tview.Application) {
	if activeSQLEditor == nil {
		return
	}
	if activeSQLEditor.ViewMode == EditorModeExpanded {
		setEditorViewMode(app, EditorModeDefault)
	} else {
		setEditorViewMode(app, EditorModeExpanded)
	}
}

// toggleEditorFullscreen toggles Full-Screen SQL editor mode, restoring the prior split mode on exit.
func toggleEditorFullscreen(app *tview.Application) {
	if activeSQLEditor == nil {
		return
	}
	if activeSQLEditor.ViewMode == EditorModeFullscreen {
		target := activeSQLEditor.PrevNonFullscreenMode
		if target == EditorModeFullscreen {
			target = EditorModeDefault
		}
		setEditorViewMode(app, target)
	} else {
		setEditorViewMode(app, EditorModeFullscreen)
	}
}

func setEditorText(queryBox *tview.TextArea, text string) {
	if queryBox != nil {
		queryBox.SetText(text, true)
	}
	if activeSQLEditor != nil {
		activeSQLEditor.SetText(text)
	}
}

func UseDatabase(app *tview.Application, db *sql.DB, dbName string) {
	if app != nil {
		app.EnableMouse(true)
	}
	if GetUncommittedTxCount() > 0 {
		PromptUncommittedChangesModal(app, "switch databases",
			func() {
				if _, err := CommitActiveTx(app); err == nil && activeTx == nil {
					UseDatabase(app, db, dbName)
				}
			},
			func() {
				if _, err := RollbackActiveTx(app); err == nil && activeTx == nil {
					UseDatabase(app, db, dbName)
				}
			},
			func() {
				updateFooterText("Database switch cancelled.")
			},
		)
		return
	}

	runIcon := " Run "
	saveIcon := " Save "
	loadIcon := " Load "
	exitIcon := " Exit "

	// Use selected DB
	_, err := db.Exec("USE " + util.QuoteIdentifier(dbName))
	if err != nil {
		modal := tview.NewModal().
			SetText("Failed to use DB: " + err.Error()).
			AddButtons([]string{"Back"}).
			SetDoneFunc(func(i int, label string) {
				ShowDatabaseList(app, db)
			})
		app.SetRoot(modal, true)
		return
	}
	activeGridDB = db
	activeGridDBName = dbName
	ActiveLoginDB = db
	ActiveScreen = "browser"

	dataBaseList = tview.NewList()
	dataBaseList.ShowSecondaryText(false).SetHighlightFullLine(true)
	StyleList(dataBaseList)
	StyleBox(dataBaseList.Box, "Databases", false)

	dataBaseList.SetFocusFunc(func() {
		StyleBox(dataBaseList.Box, "Databases", true)
	})
	dataBaseList.SetBlurFunc(func() {
		StyleBox(dataBaseList.Box, "Databases", false)
	})

	queryAllDB := `SHOW DATABASES;`

	allDatabases = nil
	dbRows, err := db.Query(queryAllDB)
	if err != nil {
		dataBaseList.AddItem("  Error: "+err.Error(), "", 0, nil)
	} else {
		defer dbRows.Close()
		var dbNameli string
		for dbRows.Next() {
			if err := dbRows.Scan(&dbNameli); err != nil {
				log.Println("DB Fetch Error!")
				continue
			}
			allDatabases = append(allDatabases, dbNameli)
			currentDBName := dbNameli
			dbItemLabel := "  " + currentDBName
			if currentDBName == dbName {
				dbItemLabel = " [aqua::b]▶ " + currentDBName + "[-::-]"
			}
			dataBaseList.AddItem(dbItemLabel, "Press Enter to use", 0, func() {
				IsSearchStateEnabled = true
				UseDatabase(app, db, currentDBName)
			})
		}
	}

	// LEFT: Table list (using tview.List)
	tableList = tview.NewList()
	tableList.ShowSecondaryText(false).SetHighlightFullLine(true)
	StyleList(tableList)
	StyleBox(tableList.Box, "Schema Objects", false)

	tableList.SetFocusFunc(func() {
		StyleBox(tableList.Box, "Schema Objects", true)
	})
	tableList.SetBlurFunc(func() {
		StyleBox(tableList.Box, "Schema Objects", false)
	})

	queryAllStructure := `
						SELECT table_name AS name, 'TABLE' AS type 
						FROM information_schema.tables 
						WHERE table_schema = '` + dbName + `' AND table_type = 'BASE TABLE'

						UNION ALL

						SELECT table_name AS name, 'VIEW' AS type 
						FROM information_schema.tables 
						WHERE table_schema = '` + dbName + `' AND table_type = 'VIEW'

						UNION ALL

						SELECT routine_name AS name, 'PROCEDURE' AS type 
						FROM information_schema.routines 
						WHERE routine_schema = '` + dbName + `' AND routine_type = 'PROCEDURE'

						UNION ALL

						SELECT routine_name AS name, 'FUNCTION' AS type 
						FROM information_schema.routines 
						WHERE routine_schema = '` + dbName + `' AND routine_type = 'FUNCTION'

						UNION ALL

						SELECT trigger_name AS name, 'TRIGGER' AS type 
						FROM information_schema.triggers 
						WHERE trigger_schema = '` + dbName + `'

						UNION ALL

						SELECT event_name AS name, 'EVENT' AS type 
						FROM information_schema.events 
						WHERE event_schema = '` + dbName + `';`

	util.SaveLog("queryAllStructure: " + queryAllStructure)
	rows, err := db.Query(queryAllStructure)
	if err != nil {
		tableList.AddItem("Error: "+err.Error(), "", 0, nil)
	} else {
		defer rows.Close()
		// var tableName string
		// Define queryBox outside the callback functions so it is in the scope
		var queryBox *tview.TextArea

		var name, objectType string
		allTables = []DBObject{}
		for rows.Next() {
			// rows.Scan(&name, &objectType)
			if err := rows.Scan(&name, &objectType); err != nil {
				log.Println("Scan error:", err)
				continue
			}

			allTables = append(allTables, DBObject{Name: name, Type: objectType})
			//rows.Scan(&tableName)
			currentName := name
			currentobjectType := objectType
			tableLabel := fmt.Sprintf(" %s %s", FormatSchemaObjectBadge(objectType), name)
			tableList.AddItem(tableLabel, "Press Enter to use", 0, func() {
				if isQueryRunning.Load() {
					CancelActiveQuery()
				}
				activeGridObject = currentName
				activeGridObjectType = currentobjectType
				activeGridDBName = dbName
				currentGridPage = 0

				switch currentobjectType {
				case "PROCEDURE":
					query := `SELECT routine_name, data_type, is_deterministic, security_type, definer, routine_definition
					FROM INFORMATION_SCHEMA.ROUTINES
					WHERE ROUTINE_NAME = '` + currentName + `'
					AND ROUTINE_SCHEMA = '` + dbName + `' AND ROUTINE_TYPE = 'PROCEDURE';`
					routineDefinition, err := schemaddl.ExeQueryToData(db, currentName, query, dbName, "PROCEDURE")
					if err != nil {
						showErrorModal(app, mainFlex, "Failed to fetch procedure: "+err.Error())
						return
					}
					setEditorText(queryBox, routineDefinition)
					app.SetFocus(activeSQLEditor.Editor)

				case "FUNCTION":
					query := `SELECT routine_name, data_type, is_deterministic, security_type, definer, routine_definition
					FROM INFORMATION_SCHEMA.ROUTINES
					WHERE ROUTINE_NAME = '` + currentName + `'
					AND ROUTINE_SCHEMA = '` + dbName + `' AND ROUTINE_TYPE = 'FUNCTION';`
					routineDefinition, err := schemaddl.ExeQueryToData(db, currentName, query, dbName, "FUNCTION")
					if err != nil {
						showErrorModal(app, mainFlex, "Failed to fetch function: "+err.Error())
						return
					}
					setEditorText(queryBox, routineDefinition)
					app.SetFocus(activeSQLEditor.Editor)

				case "TRIGGER":
					definition, err := schemaddl.GetTriggerDDL(db, dbName, currentName)
					if err != nil {
						showErrorModal(app, mainFlex, "Failed to fetch trigger: "+err.Error())
						return
					}
					setEditorText(queryBox, definition)
					app.SetFocus(activeSQLEditor.Editor)

				case "EVENT":
					definition, err := schemaddl.GetEventDDL(db, dbName, currentName)
					if err != nil {
						showErrorModal(app, mainFlex, "Failed to fetch event: "+err.Error())
						return
					}
					setEditorText(queryBox, definition)
					app.SetFocus(activeSQLEditor.Editor)

				case "TABLE", "VIEW":
					openTableOrView(app, db, queryBox, dataTable, dbName, currentName, currentobjectType)
				}
			})
		}

		// Initialize queryBox and dataText outside of the callback scope
		runButton := tview.NewButton(runIcon).
			SetSelectedFunc(func() {
				query := ""
				if activeSQLEditor != nil {
					query = strings.TrimSpace(activeSQLEditor.GetExecutableText())
				} else if queryBox != nil {
					query = strings.TrimSpace(queryBox.GetText())
				}
				if query == "" {
					updateFooterText("SQL query is empty. Press 'e' or click in editor to type a query.")
					return
				}
				if activeSQLEditor != nil && activeSQLEditor.ViewMode == EditorModeFullscreen {
					setEditorViewMode(app, activeSQLEditor.PrevNonFullscreenMode)
				}
				isEditingEnabled = false
				activeGridObjectType = ""
				activeGridSort.Reset(query, false)
				ClearNavHistory()
				ExecuteQueryAsync(app, db, query, dataTable, func(res *QueryResult) {
					phhistory.SaveQuery(query, dbName)
					app.SetFocus(dataTable)
				})
			})

		queryBox = tview.NewTextArea()
		queryBox.SetPlaceholder("Enter SQL query here...")
		StyleBox(queryBox.Box, "SQL Query Editor", false)

		var exitButton *tview.Button
		activeSQLEditor = NewSQLEditor(app)
		activeSQLEditor.OnExecute = func(query string) {
			cleanQuery := strings.TrimSpace(query)
			if cleanQuery == "" {
				updateFooterText("SQL query is empty. Type a query to execute.")
				return
			}
			if activeSQLEditor.ViewMode == EditorModeFullscreen {
				setEditorViewMode(app, activeSQLEditor.PrevNonFullscreenMode)
			}
			isEditingEnabled = false
			activeGridObjectType = ""
			activeGridSort.Reset(cleanQuery, false)
			ClearNavHistory()
			ExecuteQueryAsync(app, db, cleanQuery, dataTable, func(res *QueryResult) {
				phhistory.SaveQuery(cleanQuery, dbName)
				app.SetFocus(dataTable)
			})
		}
		activeSQLEditor.OnNextFocus = func() {
			app.SetFocus(runButton)
		}
		activeSQLEditor.OnPrevFocus = func() {
			if activeSQLEditor.ViewMode == EditorModeFullscreen {
				app.SetFocus(exitButton)
				return
			}
			if tableList != nil {
				app.SetFocus(tableList)
			}
		}
		activeSQLEditor.OnExit = func() {
			if activeSQLEditor.ViewMode == EditorModeFullscreen {
				toggleEditorFullscreen(app)
				return
			}
			app.SetFocus(tableList)
		}
		activeSQLEditor.OnFullscreen = func() {
			toggleEditorFullscreen(app)
		}
		activeSQLEditor.OnToggleExpand = func() {
			toggleEditorExpand(app)
		}

		button1 := tview.NewButton(saveIcon)
		button1.
			SetSelectedFunc(func() {
				fileNameInput = tview.NewInputField().
					SetLabel("File Name: ").
					SetFieldWidth(20).
					SetFieldBackgroundColor(tcell.ColorBlack).
					SetFieldTextColor(tcell.ColorWhite).
					SetPlaceholder("query.sql").
					SetDoneFunc(func(key tcell.Key) {
						if key == tcell.KeyEnter {
							fileName := fileNameInput.GetText()
							query := activeSQLEditor.GetText()

							if fileName == "" {
								fileName = "query.sql"
							}
							err := os.WriteFile(fileName, []byte(query), 0644)
							if err != nil {
								modal := tview.NewModal().
									SetText("Failed to save file: " + err.Error()).
									AddButtons([]string{"OK"}).
									SetDoneFunc(func(buttonIndex int, buttonLabel string) {
										app.SetRoot(currentWorkspaceLayout(app), true)
										app.SetFocus(activeSQLEditor.Editor)
									})
								app.SetRoot(modal, true)
								return
							}
							modal := tview.NewModal().
								SetText("Query saved to " + fileName).
								AddButtons([]string{"OK"}).
								SetDoneFunc(func(buttonIndex int, buttonLabel string) {
									app.SetRoot(currentWorkspaceLayout(app), true)
									app.SetFocus(activeSQLEditor.Editor)
								})
							app.SetRoot(modal, true)
						}
					})

				flexSaveFilenName := tview.NewFlex().
					AddItem(fileNameInput, 0, 1, true)
				flexSaveFilenName.SetDirection(tview.FlexRow).
					SetTitle("Save Query").
					SetTitleAlign(tview.AlignLeft).
					SetBorder(true).
					SetBorderColor(tcell.ColorWhite)
				flexSaveFilenName.SetBorderPadding(0, 0, 1, 1)

				flexSaveFilenName.SetBorder(true).
					SetTitle("Save Query").
					SetTitleAlign(tview.AlignCenter).
					SetBorderColor(tcell.ColorWhite)

				app.SetRoot(flexSaveFilenName, true).SetFocus(fileNameInput)
			})

		button1.SetBorderPadding(0, 0, 1, 1)

		var button2 *tview.Button
		button2 = tview.NewButton(loadIcon).SetSelectedFunc(func() {
			startDir, err := os.Getwd()
			if err != nil {
				startDir = "."
			}
			fileBrowser(button2, startDir, app, queryBox, currentWorkspaceLayout(app))
		})
		button2.SetBorderPadding(0, 0, 1, 1)

		exitButton = tview.NewButton(exitIcon).SetSelectedFunc(func() {
			if GetUncommittedTxCount() > 0 {
				PromptUncommittedChangesModal(app, "exit Pheri",
					func() {
						_, _ = CommitActiveTx(app)
						app.Stop()
					},
					func() {
						_, _ = RollbackActiveTx(app)
						app.Stop()
					},
					func() {
						updateFooterText("Exit cancelled.")
					},
				)
				return
			}
			app.Stop()
		})
		exitButton.SetBorderPadding(0, 0, 2, 2)

		commitButton := tview.NewButton(" Commit ")
		commitButton.SetBorderPadding(0, 0, 1, 1)

		formatButton := tview.NewButton(" Format ").SetSelectedFunc(func() {
			if activeSQLEditor == nil {
				return
			}
			if activeSQLEditor.Format() {
				updateFooterText("SQL formatted and keywords normalized!")
			} else {
				updateFooterText("SQL query is empty. Nothing to format.")
			}
			if activeSQLEditor.Editor != nil {
				app.SetFocus(activeSQLEditor.Editor)
			}
		})
		formatButton.SetBorderPadding(0, 0, 1, 1)

		rollbackButton := tview.NewButton(" Rollback ")
		rollbackButton.SetBorderPadding(0, 0, 1, 1)

		updateTransactionToolbarButtons := func() {
			if IsAutoCommitMode() {
				commitButton.SetLabel(" Commit ")
				rollbackButton.SetLabel(" Rollback ")
				commitButton.SetBackgroundColor(tcell.ColorDarkGray)
				rollbackButton.SetBackgroundColor(tcell.ColorDarkGray)
			} else {
				count := GetUncommittedTxCount()
				if count == 0 {
					commitButton.SetLabel(" Commit (0) ")
					rollbackButton.SetLabel(" Rollback (0) ")
					commitButton.SetBackgroundColor(tcell.ColorDarkCyan)
					rollbackButton.SetBackgroundColor(tcell.ColorDarkCyan)
				} else {
					commitButton.SetLabel(fmt.Sprintf(" Commit (%d) ", count))
					rollbackButton.SetLabel(fmt.Sprintf(" Rollback (%d) ", count))
					commitButton.SetBackgroundColor(tcell.ColorDarkGreen)
					rollbackButton.SetBackgroundColor(tcell.ColorDarkRed)
				}
			}
		}

		updateTransactionToolbarButtons()

		SetOnTxStateChangedHook(func() {
			if app != nil {
				go func() {
					app.QueueUpdateDraw(func() {
						updateTransactionToolbarButtons()
					})
				}()
			}
		})

		commitButton.SetSelectedFunc(func() {
			if IsAutoCommitMode() {
				updateFooterText("Auto-Commit is ON. Press F2 or run :autocommit to enable manual transactions.")
				return
			}
			if GetUncommittedTxCount() == 0 {
				updateFooterText("No active uncommitted changes to commit.")
				return
			}
			if count, err := CommitActiveTx(app); err == nil && count > 0 {
				updateTransactionToolbarButtons()
			}
		})

		rollbackButton.SetSelectedFunc(func() {
			if IsAutoCommitMode() {
				updateFooterText("Auto-Commit is ON. Press F2 or run :autocommit to enable manual transactions.")
				return
			}
			if GetUncommittedTxCount() == 0 {
				updateFooterText("No active uncommitted changes to rollback.")
				return
			}
			if count, err := RollbackActiveTx(app); err == nil && count > 0 {
				updateTransactionToolbarButtons()
				if activeGridDB != nil && activeGridQuery != "" && dataTable != nil {
					ExecuteQueryAsync(app, activeGridDB, activeGridQuery, dataTable, nil)
				}
			}
		})

		editorExpandButton = tview.NewButton(" Expand ").SetSelectedFunc(func() {
			toggleEditorExpand(app)
		})
		editorExpandButton.SetBorderPadding(0, 0, 1, 1)

		editorFullButton = tview.NewButton(" Full ").SetSelectedFunc(func() {
			toggleEditorFullscreen(app)
		})
		editorFullButton.SetBorderPadding(0, 0, 1, 1)

		toolbarButtons := []*tview.Button{
			runButton, formatButton, commitButton, rollbackButton, button1, button2, editorExpandButton, editorFullButton, exitButton,
		}
		for i, btn := range toolbarButtons {
			idx := i
			btn.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
				if event.Key() == tcell.KeyRune && (event.Rune() == 'f' || event.Rune() == 'F') && (event.Modifiers()&tcell.ModAlt != 0) {
					if activeSQLEditor != nil && activeSQLEditor.Format() {
						updateFooterText("SQL formatted and keywords normalized!")
					} else {
						updateFooterText("SQL query is empty. Nothing to format.")
					}
					return nil
				}
				switch event.Key() {
				case tcell.KeyEscape:
					if activeSQLEditor != nil && activeSQLEditor.Editor != nil {
						app.SetFocus(activeSQLEditor.Editor)
					}
					return nil
				case tcell.KeyCtrlG:
					toggleEditorExpand(app)
					return nil
				case tcell.KeyF11:
					toggleEditorFullscreen(app)
					return nil
				case tcell.KeyBacktab:
					if idx == 0 {
						if activeSQLEditor != nil && activeSQLEditor.Editor != nil {
							app.SetFocus(activeSQLEditor.Editor)
						}
					} else {
						app.SetFocus(toolbarButtons[idx-1])
					}
					return nil
				case tcell.KeyTab:
					if idx == len(toolbarButtons)-1 {
						if activeSQLEditor != nil && activeSQLEditor.ViewMode == EditorModeFullscreen && activeSQLEditor.Editor != nil {
							app.SetFocus(activeSQLEditor.Editor)
						} else if dataTable != nil {
							app.SetFocus(dataTable)
						}
					} else {
						app.SetFocus(toolbarButtons[idx+1])
					}
					return nil
				}
				return event
			})
		}

		queryPanel := tview.NewFlex().SetDirection(tview.FlexRow).
			AddItem(activeSQLEditor.Container, 0, 1, true).
			AddItem(tview.NewFlex().SetDirection(tview.FlexColumn).
				AddItem(runButton, 9, 0, false).
				AddItem(nil, 1, 0, false).
				AddItem(formatButton, 10, 0, false).
				AddItem(nil, 1, 0, false).
				AddItem(commitButton, 12, 0, false).
				AddItem(nil, 1, 0, false).
				AddItem(rollbackButton, 13, 0, false).
				AddItem(nil, 1, 0, false).
				AddItem(button1, 9, 0, false).
				AddItem(nil, 1, 0, false).
				AddItem(button2, 9, 0, false).
				AddItem(nil, 1, 0, false).
				AddItem(editorExpandButton, 11, 0, false).
				AddItem(nil, 1, 0, false).
				AddItem(editorFullButton, 11, 0, false).
				AddItem(nil, 1, 0, false).
				AddItem(exitButton, 9, 0, false).
				AddItem(nil, 0, 1, false), 1, 0, false)
		activeQueryPanel = queryPanel

		dataTable = tview.NewTable()
		dataTable.
			SetBorders(true).
			SetSelectable(true, false).
			SetFixed(1, 0)
		StyleTable(dataTable)
		StyleBox(dataTable.Box, "Query Results", false)

		dataTable.SetFocusFunc(func() {
			StyleBox(dataTable.Box, "Query Results", true)
		})
		dataTable.SetBlurFunc(func() {
			StyleBox(dataTable.Box, "Query Results", false)
		})

		dataTable.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
			if event.Key() == tcell.KeyRune && (event.Rune() == 'e' || event.Rune() == 'E' || event.Rune() == 'i' || event.Rune() == 'I') {
				if activeSQLEditor != nil {
					app.SetFocus(activeSQLEditor.Editor)
					return nil
				}
			}
			if event.Key() == tcell.KeyCtrlQ || event.Key() == tcell.KeyCtrlI {
				if activeSQLEditor != nil {
					app.SetFocus(activeSQLEditor.Editor)
					return nil
				}
			}
			if event.Key() == tcell.KeyTab {
				app.SetFocus(tableList)
				return nil
			}
			if event.Key() == tcell.KeyEscape {
				app.SetFocus(tableList)
				layout := CreateLayoutWithFooter(app, mainFlex)
				app.SetRoot(layout, true)
				return nil
			}
			if event.Key() == tcell.KeyF11 {
				app.SetRoot(dataTable, true)
				return nil
			}
			if event.Key() == tcell.KeyCtrlE {
				ShowExportWizardModal(app, db, dbName)
				return nil
			}
			if event.Key() == tcell.KeyCtrlB {
				toggleSidebarVisibility(app)
				return nil
			}
			if event.Key() == tcell.KeyRune && (event.Rune() == 'v' || event.Rune() == 'V') {
				r, c := dataTable.GetSelection()
				cell := dataTable.GetCell(r, c)
				if cell != nil {
					headerCell := dataTable.GetCell(0, c)
					colName := ""
					if headerCell != nil {
						colName = util.StripFormatting(headerCell.Text)
					}
					gc := GetGridCellFromTableCell(cell, colName)
					inspectText := gc.Value()
					if gc.IsNull() {
						inspectText = "(NULL)"
					}
					ShowCellInspectorModal(app, inspectText)
					return nil
				}
			}
			return event
		})

		searchInput := tview.NewInputField()
		SchemaSearchInput = searchInput
		searchInput.SetFieldBackgroundColor(CurrentTheme.SurfaceBg).
			SetFieldTextColor(CurrentTheme.TextPrimary).
			SetLabel(" Filter: ").
			SetLabelColor(CurrentTheme.AccentPrimary).
			SetPlaceholder("Search objects...").
			SetPlaceholderTextColor(CurrentTheme.TextSecondary).
			SetFieldWidth(22)

		searchInput.SetFocusFunc(func() {
			searchInput.SetLabelColor(CurrentTheme.BorderFocused)
		})
		searchInput.SetBlurFunc(func() {
			searchInput.SetLabelColor(CurrentTheme.AccentPrimary)
		})
		searchInput.
			SetChangedFunc(func(text string) {
				searchFiltertext = text
				filterTableList(text, allTables, tableList, queryBox, dataTable, app, db, dbName)
			})

		if searchFiltertext != "" && IsSearchStateEnabled {
			searchInput.SetText(searchFiltertext)
			filterTableList(searchFiltertext, allTables, tableList, queryBox, dataTable, app, db, dbName)
			IsSearchStateEnabled = false
		}
		searchInput.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
			if event.Key() == tcell.KeyTab || event.Key() == tcell.KeyDown {
				if tableList != nil {
					app.SetFocus(tableList)
				}
				return nil
			}
			if event.Key() == tcell.KeyBacktab {
				if dataTable != nil {
					app.SetFocus(dataTable)
				}
				return nil
			}
			if event.Key() == tcell.KeyEscape {
				if GetUncommittedTxCount() > 0 {
					PromptUncommittedChangesModal(app, "return to database list",
						func() {
							_, _ = CommitActiveTx(app)
							ShowDatabaseList(app, db)
						},
						func() {
							_, _ = RollbackActiveTx(app)
							ShowDatabaseList(app, db)
						},
						func() {
							updateFooterText("Navigation to database list cancelled.")
							app.SetFocus(searchInput)
						},
					)
					return nil
				}
				ShowDatabaseList(app, db)
				return nil
			}
			return event
		})

		StyleList(tableList)
		StyleBox(tableList.Box, "Schema Objects", false)

		tableList.SetFocusFunc(func() {
			StyleBox(tableList.Box, "Schema Objects", true)
		})
		tableList.SetBlurFunc(func() {
			StyleBox(tableList.Box, "Schema Objects", false)
		})

		tableList.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
			if event.Key() == tcell.KeyRune && (event.Rune() == 'e' || event.Rune() == 'E') {
				if activeSQLEditor != nil && activeSQLEditor.Editor != nil {
					app.SetFocus(activeSQLEditor.Editor)
					return nil
				}
			}
			if event.Key() == tcell.KeyTab {
				if dataBaseList != nil {
					app.SetFocus(dataBaseList)
				}
				return nil
			}
			if event.Key() == tcell.KeyBacktab {
				if dataTable != nil {
					app.SetFocus(dataTable)
				}
				return nil
			}
			if event.Key() == tcell.KeyRight {
				if dataTable != nil {
					app.SetFocus(dataTable)
				}
				return nil
			}
			if event.Key() == tcell.KeyEscape {
				app.SetFocus(searchInput)
				return nil
			}
			return event
		})

		StyleList(dataBaseList)
		StyleBox(dataBaseList.Box, "Databases", false)

		dataBaseList.SetFocusFunc(func() {
			StyleBox(dataBaseList.Box, "Databases", true)
		})
		dataBaseList.SetBlurFunc(func() {
			StyleBox(dataBaseList.Box, "Databases", false)
		})

		dataBaseList.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
			if event.Key() == tcell.KeyRune && (event.Rune() == 'e' || event.Rune() == 'E') {
				if activeSQLEditor != nil && activeSQLEditor.Editor != nil {
					app.SetFocus(activeSQLEditor.Editor)
					return nil
				}
			}
			if event.Key() == tcell.KeyTab {
				if activeSQLEditor != nil && activeSQLEditor.Editor != nil {
					app.SetFocus(activeSQLEditor.Editor)
					return nil
				}
			}
			if event.Key() == tcell.KeyBacktab {
				if tableList != nil {
					app.SetFocus(tableList)
				}
				return nil
			}
			if event.Key() == tcell.KeyRight {
				if dataTable != nil {
					app.SetFocus(dataTable)
				}
				return nil
			}
			if event.Key() == tcell.KeyEscape {
				if tableList != nil {
					app.SetFocus(tableList)
				}
				return nil
			}
			return event
		})

		resultTabBar = tview.NewTextView().
			SetDynamicColors(true).
			SetWrap(false)
		resultTabBar.SetBackgroundColor(CurrentTheme.SurfaceBg)
		resultTabBar.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
			if action == tview.MouseLeftClick && event != nil {
				rx, _, _, _ := resultTabBar.GetInnerRect()
				x, _ := event.Position()
				relX := x - rx
				batchTabMutex.RLock()
				var matchedIdx = -1
				for _, box := range batchTabBounds {
					if relX >= box.StartX && relX <= box.EndX {
						matchedIdx = box.Index
						break
					}
				}
				batchTabMutex.RUnlock()
				if matchedIdx >= 0 {
					switchBatchResultTab(app, dataTable, matchedIdx)
					if app != nil && dataTable != nil {
						app.SetFocus(dataTable)
					}
					return action, nil
				}
			}
			return action, event
		})

		resultsContainer = tview.NewFlex().SetDirection(tview.FlexRow).
			AddItem(resultTabBar, 0, 0, false).
			AddItem(dataTable, 0, 1, false)

		mainLeftPanel = tview.NewFlex().SetDirection(tview.FlexRow).
			AddItem(searchInput, 1, 0, false).
			AddItem(tableList, 0, 1, true).
			AddItem(dataBaseList, 0, 1, true)

		// Center panel: Query + Tabbed Data Results
		mainCenterPanel = tview.NewFlex().SetDirection(tview.FlexRow).
			AddItem(queryPanel, 9, 0, true).
			AddItem(resultsContainer, 0, 1, false)

		// Main layout
		mainFlex = tview.NewFlex().
			AddItem(mainLeftPanel, 32, 0, true).
			AddItem(mainCenterPanel, 0, 1, false)
		layout := CreateLayoutWithFooter(app, mainFlex)
		app.SetRoot(layout, true)
		setupGlobalInputCapture(app, db, dbName)
	}
}
