package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

var footerBar *tview.TextView
var commandInput *tview.InputField
var currentApp *tview.Application

// currentWorkspaceLayout returns the active workspace root wrapped with the footer,
// preserving SQL editor Full-Screen mode when active.
func currentWorkspaceLayout(app *tview.Application) tview.Primitive {
	if activeSQLEditor != nil && activeSQLEditor.IsFullscreen && activeQueryPanel != nil {
		return CreateLayoutWithFooter(app, activeQueryPanel)
	}
	return CreateLayoutWithFooter(app, mainFlex)
}

// restoreWorkspaceView restores the workspace root (preserving Full-Screen mode if active)
// and moves focus to the SQL editor in Full-Screen or fallbackFocus otherwise.
func restoreWorkspaceView(app *tview.Application, fallbackFocus tview.Primitive) {
	if app == nil || mainFlex == nil {
		return
	}
	app.SetRoot(currentWorkspaceLayout(app), true)
	if activeSQLEditor != nil && activeSQLEditor.IsFullscreen && activeSQLEditor.Editor != nil {
		app.SetFocus(activeSQLEditor.Editor)
		return
	}
	if fallbackFocus != nil {
		app.SetFocus(fallbackFocus)
	}
}

func CreateLayoutWithFooter(app *tview.Application, mainContent tview.Primitive) tview.Primitive {
	currentApp = app
	footerBar = tview.NewTextView()
	footerBar.SetDynamicColors(true)
	footerBar.SetTextAlign(tview.AlignLeft)
	footerBar.SetBackgroundColor(CurrentTheme.HeaderBg)

	footerBar.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		if action == tview.MouseLeftClick {
			x, _ := event.Position()
			plainText := footerBar.GetText(true)
			handleFooterClick(app, x, plainText)
			return tview.MouseConsumed, nil
		}
		return action, event
	})

	footerBar.SetFocusFunc(func() {
		if dataTable != nil {
			app.SetFocus(dataTable)
		} else if activeSQLEditor != nil && activeSQLEditor.Editor != nil {
			app.SetFocus(activeSQLEditor.Editor)
		}
	})

	updateFooterText("Ready")

	commandInput = tview.NewInputField().
		SetLabel(" : ").
		SetFieldWidth(40).
		SetPlaceholder("Enter command (:help, :use <db>, :export, :quit)...").
		SetFieldBackgroundColor(CurrentTheme.FieldBg).
		SetFieldTextColor(CurrentTheme.TextPrimary).
		SetLabelColor(CurrentTheme.BorderFocused)

	commandInput.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEnter {
			cmd := strings.TrimSpace(commandInput.GetText())
			commandInput.SetText("")
			if cmd != "" {
				handleGlobalCommand(app, cmd)
			}
			app.SetFocus(mainContent)
		} else if key == tcell.KeyEscape {
			commandInput.SetText("")
			app.SetFocus(mainContent)
		}
	})

	bottomFlex := tview.NewFlex().
		SetDirection(tview.FlexColumn).
		AddItem(footerBar, 0, 1, false)

	layout := tview.NewFlex().
		SetDirection(tview.FlexRow).
		AddItem(mainContent, 0, 1, true).
		AddItem(bottomFlex, 1, 0, false)

	return layout
}

func updateFooterText(status string) {
	if footerBar == nil {
		return
	}
	envColor := "green"
	if ActiveEnv == "PROD" {
		envColor = "red"
	} else if ActiveEnv == "STAGING" {
		envColor = "yellow"
	}

	txBadge := "[lime::b]AUTOCOMMIT: ON[-::-]"
	if !IsAutoCommitMode() {
		dirtyCount := GetUncommittedTxCount()
		if dirtyCount == 0 {
			txBadge = "[yellow::b]TX: READY[-::-]"
		} else {
			txBadge = fmt.Sprintf("[orange::b]TX: %d PENDING (F10 Commit │ Shift+F10 Rollback │ :review)[-::-]", dirtyCount)
		}
	}

	text := fmt.Sprintf(" [white::b]PHERI[-::-] [%s::b]%s[-::-] %s [gray]│[-] [aqua::b]F1[-::-] Help  [aqua::b]F2[-::-] AutoCommit  [aqua::b]Ctrl+H[-::-] History  [aqua::b]Tab/Click[-::-] Switch  [aqua::b]Enter[-::-] Edit  [aqua::b]e[-::-] Editor  [aqua::b]Ctrl+R[-::-] Run  [aqua::b]F3[-::-] Schema  [aqua::b]Ctrl+E[-::-] Export [gray]│[-] [white]%s", envColor, ActiveEnv, txBadge, status)
	footerBar.SetText(FormatThemeMarkup(text))
}

func UpdateFooterRunningQuery(elapsed time.Duration) {
	if footerBar == nil {
		return
	}
	envColor := "green"
	if ActiveEnv == "PROD" {
		envColor = "red"
	} else if ActiveEnv == "STAGING" {
		envColor = "yellow"
	}

	threadInfo := ""
	if threadID := GetActiveQueryConnectionID(); threadID > 0 {
		threadInfo = fmt.Sprintf(" [gray](Thread %d)[-::-]", threadID)
	}

	text := fmt.Sprintf(" [white::b]PHERI[-::-] [%s::b]%s[-::-] [gray]│[-] [yellow::b]Executing Query... (%0.1fs)%s[-::-] [gray]│[-] [aqua::b]Ctrl+C / Esc:[-] Cancel (Server Kill)", envColor, ActiveEnv, elapsed.Seconds(), threadInfo)
	footerBar.SetText(FormatThemeMarkup(text))
}

func handleGlobalCommand(app *tview.Application, cmd string) {
	cleanCmd := strings.ToLower(strings.TrimPrefix(cmd, ":"))
	parts := strings.Fields(cleanCmd)
	if len(parts) == 0 {
		return
	}

	switch parts[0] {
	case "quit", "exit", "q":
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
	case "tx":
		if GetUncommittedTxCount() > 0 {
			ShowTransactionReviewModal(app, activeGridDB,
				func() {
					if count, err := CommitActiveTx(app); err == nil && count > 0 {
						updateFooterText(fmt.Sprintf("Committed %d mutation(s) to database.", count))
					}
				},
				func() {
					if count, err := RollbackActiveTx(app); err == nil && count > 0 {
						updateFooterText(fmt.Sprintf("Rolled back %d mutation(s).", count))
						if activeGridDB != nil && activeGridQuery != "" && dataTable != nil {
							ExecuteQueryAsync(app, activeGridDB, activeGridQuery, dataTable, nil)
						}
					}
				},
			)
		} else {
			ToggleAutoCommit(app, activeGridDB)
		}
	case "autocommit":
		ToggleAutoCommit(app, activeGridDB)
	case "review", "audit", "txstatus":
		ShowTransactionReviewModal(app, activeGridDB,
			func() {
				if count, err := CommitActiveTx(app); err == nil && count > 0 {
					updateFooterText(fmt.Sprintf("Committed %d mutation(s) to database.", count))
				}
			},
			func() {
				if count, err := RollbackActiveTx(app); err == nil && count > 0 {
					updateFooterText(fmt.Sprintf("Rolled back %d mutation(s).", count))
					if activeGridDB != nil && activeGridQuery != "" && dataTable != nil {
						ExecuteQueryAsync(app, activeGridDB, activeGridQuery, dataTable, nil)
					}
				}
			},
		)
	case "commit", "c":
		if count, err := CommitActiveTx(app); err == nil && count > 0 {
			updateFooterText(fmt.Sprintf("Committed %d mutation(s) to database.", count))
		}
	case "rollback", "rb", "abort":
		if count, err := RollbackActiveTx(app); err == nil && count > 0 {
			updateFooterText(fmt.Sprintf("Rolled back %d mutation(s).", count))
			if activeGridDB != nil && activeGridQuery != "" && dataTable != nil {
				ExecuteQueryAsync(app, activeGridDB, activeGridQuery, dataTable, nil)
			}
		}
	case "help", "h":
		ShowComprehensiveHelpModal(app)
	case "clear", "cls":
		if activeSQLEditor != nil {
			activeSQLEditor.SetText("")
		}
	case "expand":
		toggleEditorExpand(app)
	case "fullscreen", "full", "fs":
		toggleEditorFullscreen(app)
	case "default", "compact", "restore":
		setEditorViewMode(app, EditorModeDefault)
	case "export", "exp":
		if activeGridDB != nil && activeGridDBName != "" {
			ShowExportWizardModal(app, activeGridDB, activeGridDBName)
		} else {
			updateFooterText("No active database selected to export")
		}
	case "import", "imp":
		if activeGridDB != nil && activeGridDBName != "" {
			ShowImportWizardModal(app, activeGridDB, activeGridDBName)
		} else {
			updateFooterText("No active database selected to import")
		}
	case "process", "top", "proc":
		if activeGridDB != nil {
			ShowProcessListModal(app, activeGridDB)
		} else {
			updateFooterText("No active database connection for Process Manager")
		}
	case "explain", "expq", "plan":
		if activeGridDB != nil && activeGridQuery != "" {
			showExplainModal(app, activeGridDB, activeGridQuery)
		} else {
			updateFooterText("No active query available to explain")
		}
	case "health", "metrics", "stats":
		if activeGridDB != nil {
			showHealthDashboardModal(app, activeGridDB)
		} else {
			updateFooterText("No active connection for health metrics")
		}
	case "diff", "migrate":
		if activeGridDB != nil && activeGridDBName != "" {
			showSchemaDiffModal(app, activeGridDB, activeGridDBName)
		} else {
			updateFooterText("No active database selected for schema comparison")
		}
	case "er", "diagram", "erd":
		focusTable := ""
		if len(parts) > 1 {
			focusTable = strings.TrimSpace(parts[1])
		}
		if activeGridDB != nil && activeGridDBName != "" {
			showERDiagramModal(app, activeGridDB, activeGridDBName, focusTable)
		} else {
			updateFooterText("No active database selected for ER diagram")
		}
	case "deadlock", "locks", "innodb", "engine":
		if activeGridDB != nil {
			showDeadlockInspectorModal(app, activeGridDB)
		} else {
			updateFooterText("No active database connection for deadlock inspection")
		}
	case "history", "hist":
		if activeGridDB != nil {
			showQueryHistoryModal(app, activeGridDB, activeSQLEditor)
		} else {
			updateFooterText("No history available")
		}
	case "format", "fmt":
		if activeSQLEditor != nil {
			if activeSQLEditor.Format() {
				updateFooterText("SQL formatted and keywords normalized!")
			} else {
				updateFooterText("SQL query is empty. Nothing to format.")
			}
		}
	case "about", "info":
		showAboutModal(app)
	case "theme", "colors":
		showThemePickerModal(app)
	case "use":
		if len(parts) < 2 {
			updateFooterText("Usage: :use <database_name>")
			return
		}
		if activeGridDB == nil {
			updateFooterText("No active database connection.")
			return
		}
		UseDatabase(app, activeGridDB, parts[1])
	case "disconnect", "connect", "login":
		if GetUncommittedTxCount() > 0 {
			PromptUncommittedChangesModal(app, "disconnect from server",
				func() {
					_, _ = CommitActiveTx(app)
					ResetTransactionState()
					if activeGridDB != nil {
						_ = activeGridDB.Close()
						activeGridDB = nil
					}
					ShowConnectionForm(app, "", "", "", "")
				},
				func() {
					_, _ = RollbackActiveTx(app)
					ResetTransactionState()
					if activeGridDB != nil {
						_ = activeGridDB.Close()
						activeGridDB = nil
					}
					ShowConnectionForm(app, "", "", "", "")
				},
				func() {
					updateFooterText("Disconnect cancelled.")
				},
			)
			return
		}
		ResetTransactionState()
		if activeGridDB != nil {
			_ = activeGridDB.Close()
			activeGridDB = nil
		}
		ShowConnectionForm(app, "", "", "", "")
	default:
		updateFooterText("Unknown command: " + cmd)
	}
}

func showAboutModal(app *tview.Application) {
	aboutText := ` [yellow::b]PHERI - MODERN TERMINAL DATABASE CLIENT[-::-]
 [gray]Version 3.1.0 │ MIT License │ Author: Vicky Chhetri[-::-]
 [gray]Repository: https://github.com/vickychhetri/pheri[-::-]

 [aqua::b]About Pheri[-::-]
 Pheri is a high-performance terminal user interface (TUI) for MySQL & PostgreSQL written in Go.
 It gives software engineers and DBAs an interactive, keyboard-driven console
 with instant query cancellation, real-time DevOps diagnostics, execution plan
 analysis, schema migrations, and high-speed backups without leaving the terminal.

 [aqua::b]Key Architecture Highlights[-::-]
  * [white]Asynchronous Execution:[-] Non-blocking queries with real-time Ctrl+C / Esc abort
  * [white]Interactive SQL Editor:[-] Multiline editing, table autocomplete, and SQL snippets
  * [white]Live Process Manager:[-] Real-time connection monitor and runaway query killer (F4)
  * [white]Execution Plan Analyzer:[-] EXPLAIN and EXPLAIN ANALYZE visual tree diagrams (F5)
  * [white]Server Health Dashboard:[-] Live QPS, connection pools, and cache hit metrics (F6)
  * [white]Schema Diff Generator:[-] Cross-database schema comparisons and ALTER generators (F7)
  * [white]Parallel Backups:[-] High-speed multi-threaded .sql.gz compressed exports (Ctrl+W)
  * [white]Enterprise Safety:[-] Read-only production safety guards and import verification (F9)`

	view := tview.NewTextView().
		SetDynamicColors(true).
		SetScrollable(true).
		SetWrap(true).
		SetText(FormatThemeMarkup(aboutText))
	view.SetBackgroundColor(CurrentTheme.SurfaceBg)
	view.SetTextColor(CurrentTheme.TextPrimary)
	StyleModalBox(view.Box, "About Pheri")

	statusBar := tview.NewTextView().
		SetDynamicColors(true).
		SetTextAlign(tview.AlignCenter).
		SetText(FormatThemeMarkup(" [yellow::b]ESC / ENTER[-::-] Close About "))
	statusBar.SetBackgroundColor(CurrentTheme.HeaderBg)

	contentFlex := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(view, 0, 1, true).
		AddItem(statusBar, 1, 0, false)

	outerFlex := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(nil, 2, 0, false).
		AddItem(tview.NewFlex().SetDirection(tview.FlexColumn).
			AddItem(nil, 4, 0, false).
			AddItem(contentFlex, 0, 1, true).
			AddItem(nil, 4, 0, false),
			0, 1, true).
		AddItem(nil, 2, 0, false)

	closeModal := func() {
		restoreWorkspaceView(app, nil)
	}

	view.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
		if e.Key() == tcell.KeyEscape || e.Key() == tcell.KeyEnter {
			closeModal()
			return nil
		}
		return e
	})

	outerFlex.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
		if e.Key() == tcell.KeyEscape || e.Key() == tcell.KeyEnter {
			closeModal()
			return nil
		}
		return e
	})

	app.SetRoot(CreateLayoutWithFooter(app, outerFlex), true).SetFocus(view)
}

func showGlobalHelpModal(app *tview.Application) {
	ShowComprehensiveHelpModal(app)
}

// ShowCommandPaletteModal opens an interactive command prompt dialog for ':' commands.
func ShowCommandPaletteModal(app *tview.Application) {
	if app == nil {
		return
	}

	input := tview.NewInputField().
		SetLabel(" [aqua::b]: [-::-]").
		SetFieldWidth(45).
		SetPlaceholder("commit, rollback, review, autocommit, help, quit...").
		SetFieldBackgroundColor(tcell.ColorReset).
		SetFieldTextColor(tcell.ColorWhite).
		SetLabelColor(CurrentTheme.BorderFocused)

	hintView := tview.NewTextView().
		SetDynamicColors(true).
		SetTextAlign(tview.AlignLeft).
		SetText(" [gray]Commands: [aqua]er[-] │ [aqua]deadlock[-] │ [aqua]diff[-] │ [aqua]expand[-] │ [aqua]full[-] │ [aqua]commit[-] │ [aqua]help[-] │ [aqua]quit[-]")
	hintView.SetBackgroundColor(CurrentTheme.SurfaceBg)

	box := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(input, 1, 0, true).
		AddItem(hintView, 1, 0, false)
	box.SetBorder(true)
	box.SetTitle(" Command Launcher (:command) ")
	box.SetTitleColor(CurrentTheme.TitleFocused)
	box.SetBorderColor(CurrentTheme.BorderFocused)
	box.SetBackgroundColor(CurrentTheme.SurfaceBg)

	modal := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(nil, 0, 1, false).
		AddItem(tview.NewFlex().SetDirection(tview.FlexColumn).
			AddItem(nil, 0, 1, false).
			AddItem(box, 55, 0, true).
			AddItem(nil, 0, 1, false),
			4, 0, true).
		AddItem(nil, 0, 1, false)

	closePalette := func() {
		restoreWorkspaceView(app, nil)
	}

	input.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEnter {
			cmd := strings.TrimSpace(input.GetText())
			closePalette()
			if cmd != "" {
				handleGlobalCommand(app, cmd)
			}
		} else if key == tcell.KeyEscape {
			closePalette()
		}
	})

	app.SetRoot(modal, true).SetFocus(input)
}

func handleFooterClick(app *tview.Application, clickX int, plainText string) {
	if app == nil {
		return
	}

	matchZone := func(needle string) (int, int) {
		idx := strings.Index(plainText, needle)
		if idx == -1 {
			return -1, -1
		}
		return idx, idx + len(needle)
	}

	inZone := func(needle string) bool {
		start, end := matchZone(needle)
		return start != -1 && clickX >= start-1 && clickX <= end+1
	}

	// 1. F2 / AutoCommit / TX toggle
	if inZone("F2 AutoCommit") || inZone("AUTOCOMMIT") || inZone("TX:") {
		ToggleAutoCommit(app, activeGridDB)
		return
	}

	// 2. F1 Help
	if inZone("F1 Help") {
		ShowComprehensiveHelpModal(app)
		return
	}

	// 3. Ctrl+H History
	if inZone("Ctrl+H History") {
		showQueryHistoryModal(app, activeGridDB, activeSQLEditor)
		return
	}

	// 4. Tab / Switch
	if inZone("Tab/Click Switch") || inZone("Tab Switch") {
		focusNextPanel(app)
		return
	}

	// 5. Enter Edit
	if inZone("Enter Edit") {
		if dataTable != nil {
			app.SetFocus(dataTable)
		}
		return
	}

	// 6. e Editor
	if inZone("e Editor") {
		if activeSQLEditor != nil && activeSQLEditor.Editor != nil {
			app.SetFocus(activeSQLEditor.Editor)
		}
		return
	}

	// 7. Ctrl+R Run
	if inZone("Ctrl+R Run") {
		if activeSQLEditor != nil {
			activeSQLEditor.OnExecute(activeSQLEditor.GetExecutableText())
		}
		return
	}

	// 8. F3 Schema
	if inZone("F3 Schema") {
		if activeGridObject != "" && activeGridDBName != "" {
			showSchemaInspectorModal(app, activeGridDB, activeGridDBName, activeGridObject)
		}
		return
	}

	// 9. Ctrl+E Export
	if inZone("Ctrl+E Export") {
		if activeGridDB != nil && activeGridDBName != "" {
			ShowExportWizardModal(app, activeGridDB, activeGridDBName)
		}
		return
	}
}

func focusNextPanel(app *tview.Application) {
	if app == nil {
		return
	}
	f := app.GetFocus()
	if f == nil || f == dataTable {
		if schemaList != nil {
			app.SetFocus(schemaList)
		} else if tableList != nil {
			app.SetFocus(tableList)
		}
	} else if f == schemaList {
		if tableList != nil {
			app.SetFocus(tableList)
		}
	} else if f == tableList {
		if dataBaseList != nil {
			app.SetFocus(dataBaseList)
		}
	} else if f == dataBaseList {
		if activeSQLEditor != nil && activeSQLEditor.Editor != nil {
			app.SetFocus(activeSQLEditor.Editor)
		}
	} else if f == activeSQLEditor.Editor {
		if dataTable != nil {
			app.SetFocus(dataTable)
		}
	} else {
		if dataTable != nil {
			app.SetFocus(dataTable)
		}
	}
}
