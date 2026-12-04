// ui/input_capture.go
package ui

import (
	"database/sql"
	"fmt"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func isInputFocused(app *tview.Application) bool {
	if app == nil {
		return false
	}
	f := app.GetFocus()
	if f == nil {
		return false
	}
	switch f.(type) {
	case *tview.InputField, *tview.TextArea:
		return true
	}
	return false
}

func isWorkspacePaneFocused(app *tview.Application) bool {
	if app == nil || ActiveScreen != "browser" {
		return false
	}
	f := app.GetFocus()
	if f == nil {
		return false
	}
	return f == dataTable || f == tableList || f == dataBaseList || f == SchemaSearchInput
}

func setupGlobalInputCapture(app *tview.Application, db *sql.DB, dbName string) {
	app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		// 1. If an async query is actively executing, Ctrl+C / Esc aborts it
		if isQueryRunning.Load() {
			if event.Key() == tcell.KeyCtrlC || event.Key() == tcell.KeyEscape {
				CancelActiveQuery()
				return nil
			}
		}

		// 2. Ctrl+C when not running query (let Ctrl+Shift+C pass through for Quick Copy Row menu)
		if event.Key() == tcell.KeyCtrlC {
			if event.Modifiers()&tcell.ModShift != 0 {
				return event
			}
			if activeSQLEditor != nil && activeSQLEditor.Editor != nil && activeSQLEditor.Editor.HasFocus() {
				return event
			}
			updateFooterText("Press Ctrl+Q or type :quit to exit Pheri")
			return nil
		}

		// 3. Searchable Query History (Ctrl+H / :history). tcell reports Ctrl+H as KeyBackspace (both
		// are 8), so it must be checked before rule 4 and only when Ctrl is really held outside text
		// inputs; some terminals send 8 for the plain Backspace key, which must keep deleting.
		if event.Key() == tcell.KeyCtrlH && event.Modifiers()&tcell.ModCtrl != 0 && !isInputFocused(app) {
			showQueryHistoryModal(app, activeGridDB, activeSQLEditor)
			return nil
		}

		// 4. Never hijack Backspace or Delete in global capture so editing always works in all inputs and editors
		if event.Key() == tcell.KeyBackspace || event.Key() == tcell.KeyBackspace2 || event.Key() == tcell.KeyDelete {
			return event
		}

		// 5. Ctrl+Q - Clean exit with transaction protection
		if event.Key() == tcell.KeyCtrlQ {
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
				return nil
			}
			app.Stop()
			return nil
		}

		// 6. Help (F1 / '?')
		if event.Key() == tcell.KeyF1 {
			ShowComprehensiveHelpModal(app)
			return nil
		}
		if event.Key() == tcell.KeyRune && event.Rune() == '?' {
			if !isInputFocused(app) {
				ShowComprehensiveHelpModal(app)
				return nil
			}
		}

		// 7. Auto-Commit Toggle (F2 / :autocommit)
		if event.Key() == tcell.KeyF2 {
			ToggleAutoCommit(app, activeGridDB)
			return nil
		}

		// 8. Schema Inspector (F3)
		if event.Key() == tcell.KeyF3 {
			if activeGridObject != "" && activeGridDBName != "" {
				showSchemaInspectorModal(app, activeGridDB, activeGridDBName, activeGridObject)
			} else {
				ShowComprehensiveHelpModal(app)
			}
			return nil
		}

		// 9. Live Process Manager (F4)
		if event.Key() == tcell.KeyF4 {
			if activeGridDB != nil {
				ShowProcessListModal(app, activeGridDB)
			}
			return nil
		}

		// 10. Run SQL Query (F5 / Ctrl+R)
		if event.Key() == tcell.KeyF5 || event.Key() == tcell.KeyCtrlR {
			if activeSQLEditor != nil {
				activeSQLEditor.OnExecute(activeSQLEditor.GetExecutableText())
				return nil
			}
		}

		// 11. Real-Time Health Dashboard (F6)
		if event.Key() == tcell.KeyF6 {
			if activeGridDB != nil {
				showHealthDashboardModal(app, activeGridDB)
			}
			return nil
		}

		// 12. Schema Diff & Migration Generator (F7)
		if event.Key() == tcell.KeyF7 {
			if activeGridDB != nil && activeGridDBName != "" {
				showSchemaDiffModal(app, activeGridDB, activeGridDBName)
			}
			return nil
		}

		// 12b. ER Relationship Diagram (Ctrl+D outside text inputs)
		if event.Key() == tcell.KeyCtrlD && !isInputFocused(app) {
			if activeGridDB != nil && activeGridDBName != "" {
				showERDiagramModal(app, activeGridDB, activeGridDBName, "")
			} else {
				updateFooterText("No active database selected for ER diagram")
			}
			return nil
		}

		// 13. High-Speed Parallel Worker Export (Ctrl+W or F8)
		if event.Key() == tcell.KeyCtrlW || event.Key() == tcell.KeyF8 {
			if activeGridDB != nil && activeGridDBName != "" {
				ShowParallelWorkerExportModal(app, activeGridDB, activeGridDBName)
			}
			return nil
		}

		// 13b. Deadlock & Engine Lock Inspector (Ctrl+L outside text inputs)
		if event.Key() == tcell.KeyCtrlL && !isInputFocused(app) {
			if activeGridDB != nil {
				showDeadlockInspectorModal(app, activeGridDB)
			} else {
				updateFooterText("No active database connection for deadlock inspection")
			}
			return nil
		}

		// 14. Database Import Wizard (F9)
		if event.Key() == tcell.KeyF9 {
			if activeGridDB != nil && activeGridDBName != "" {
				ShowImportWizardModal(app, activeGridDB, activeGridDBName)
			}
			return nil
		}

		// 15. Explicit Transaction Commit (F10 / :commit)
		if event.Key() == tcell.KeyF10 && (event.Modifiers()&tcell.ModShift == 0) {
			if count, err := CommitActiveTx(app); err == nil && count > 0 {
				updateFooterText(fmt.Sprintf("Committed %d mutation(s) to database.", count))
			}
			return nil
		}

		// 16. Explicit Transaction Rollback (Shift+F10 / F22)
		if (event.Key() == tcell.KeyF10 && (event.Modifiers()&tcell.ModShift != 0)) ||
			event.Key() == tcell.KeyF22 {
			if count, err := RollbackActiveTx(app); err == nil && count > 0 {
				updateFooterText(fmt.Sprintf("Rolled back %d mutation(s).", count))
				if activeGridDB != nil && activeGridQuery != "" && dataTable != nil {
					ExecuteQueryAsync(app, activeGridDB, activeGridQuery, dataTable, nil)
				}
			}
			return nil
		}

		// 17. Export Wizard (Ctrl+E)
		if event.Key() == tcell.KeyCtrlE {
			if activeGridDB != nil && activeGridDBName != "" {
				ShowExportWizardModal(app, activeGridDB, activeGridDBName)
			}
			return nil
		}

		// 18. Toggle Sidebar Collapse (Ctrl+B)
		if event.Key() == tcell.KeyCtrlB {
			toggleSidebarVisibility(app)
			return nil
		}

		// 18b. Toggle SQL Editor Expand / Default (Ctrl+G) from workspace panes
		if event.Key() == tcell.KeyCtrlG && isWorkspacePaneFocused(app) {
			toggleEditorExpand(app)
			return nil
		}

		// 19. Terminal Color Theme Picker (F12)
		if event.Key() == tcell.KeyF12 {
			showThemePickerModal(app)
			return nil
		}

		// 20. Full DB Dump (Ctrl+Y)
		if event.Key() == tcell.KeyCtrlY {
			startFullDatabaseExport(app, db, dbName)
			return nil
		}

		// 21. Table DDL + Data Export (Ctrl+X)
		if event.Key() == tcell.KeyCtrlX {
			if activeGridObject != "" && activeGridObjectType == "TABLE" {
				exportTableDDLAndDataAsync(app, activeGridDB, activeGridDBName, activeGridObject)
			}
			return nil
		}

		// 22. Command Palette (':') when not typing in text input/editor
		if event.Key() == tcell.KeyRune && event.Rune() == ':' {
			if !isInputFocused(app) {
				ShowCommandPaletteModal(app)
				return nil
			}
		}

		// 23. Quick Jump to SQL Editor ('e' / 'E') when not typing in text input/editor
		if event.Key() == tcell.KeyRune && (event.Rune() == 'e' || event.Rune() == 'E') {
			if !isInputFocused(app) {
				if activeSQLEditor != nil && activeSQLEditor.Editor != nil {
					app.SetFocus(activeSQLEditor.Editor)
					return nil
				}
			}
		}

		return event
	})
}
