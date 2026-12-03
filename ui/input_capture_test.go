package ui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func newCapture(t *testing.T) (*tview.Application, func(*tcell.EventKey) *tcell.EventKey) {
	t.Helper()
	saveUIGlobals(t)
	footerBar = tview.NewTextView()
	activeSQLEditor = nil
	app := tview.NewApplication()
	setupGlobalInputCapture(app, nil, "shop")
	return app, app.GetInputCapture()
}

func key(k tcell.Key, mod tcell.ModMask) *tcell.EventKey { return tcell.NewEventKey(k, 0, mod) }
func runeKey(r rune) *tcell.EventKey                     { return tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone) }

func TestIsInputFocused(t *testing.T) {
	if isInputFocused(nil) {
		t.Error("nil app is not focused on an input")
	}
	app := tview.NewApplication()
	if isInputFocused(app) {
		t.Error("nothing focused yet")
	}
	for _, p := range []tview.Primitive{tview.NewInputField(), tview.NewTextArea()} {
		app.SetFocus(p)
		if !isInputFocused(app) {
			t.Errorf("%T should count as an input", p)
		}
	}
	for _, p := range []tview.Primitive{tview.NewTable(), tview.NewList(), tview.NewButton("x")} {
		app.SetFocus(p)
		if isInputFocused(app) {
			t.Errorf("%T should not count as an input", p)
		}
	}
}

func TestGlobalCapture_EditingKeysPassThrough(t *testing.T) {
	_, capture := newCapture(t)
	for _, ev := range []*tcell.EventKey{key(tcell.KeyBackspace2, 0), key(tcell.KeyDelete, 0), key(tcell.KeyBackspace, 0)} {
		if capture(ev) != ev {
			t.Errorf("%s must reach the focused widget", ev.Name())
		}
	}
}

func TestGlobalCapture_CtrlCWhenIdleShowsQuitHint(t *testing.T) {
	_, capture := newCapture(t)
	if capture(key(tcell.KeyCtrlC, 0)) != nil {
		t.Fatal("idle Ctrl+C must be consumed so it cannot kill the app")
	}
	if !strings.Contains(footerBar.GetText(true), "Ctrl+Q") {
		t.Errorf("footer = %q", footerBar.GetText(true))
	}
	shifted := key(tcell.KeyCtrlC, tcell.ModShift|tcell.ModCtrl)
	if capture(shifted) != shifted {
		t.Error("Ctrl+Shift+C (copy row menu) must pass through")
	}
}

func TestGlobalCapture_CtrlCInSQLEditorPassesThrough(t *testing.T) {
	app, capture := newCapture(t)
	activeSQLEditor = NewSQLEditor(app)
	activeSQLEditor.Editor.Focus(func(tview.Primitive) {})
	ev := key(tcell.KeyCtrlC, 0)
	if capture(ev) != ev {
		t.Error("Ctrl+C in the SQL editor is copy, it must pass through")
	}
}

func TestGlobalCapture_CancelsRunningQuery(t *testing.T) {
	for _, k := range []tcell.Key{tcell.KeyCtrlC, tcell.KeyEscape} {
		_, capture := newCapture(t)
		isQueryRunning.Store(true)
		if capture(key(k, 0)) != nil {
			t.Errorf("%v must be consumed while a query runs", k)
		}
		if isQueryRunning.Load() {
			t.Errorf("%v must cancel the running query", k)
		}
	}
	_, capture := newCapture(t)
	esc := key(tcell.KeyEscape, 0)
	if capture(esc) != esc {
		t.Error("Esc with no query running must pass through (closes dialogs etc.)")
	}
}

func TestGlobalCapture_RuneShortcutsRespectTyping(t *testing.T) {
	app, capture := newCapture(t)
	app.SetFocus(tview.NewInputField())
	for _, r := range []rune{'?', ':', 'e', 'E'} {
		ev := runeKey(r)
		if capture(ev) != ev {
			t.Errorf("%q typed into an input must not trigger a shortcut", r)
		}
	}

	app.SetFocus(tview.NewTable())
	ev := runeKey('e')
	if capture(ev) != ev {
		t.Error("'e' with no SQL editor available must pass through")
	}
	activeSQLEditor = NewSQLEditor(app)
	if capture(runeKey('e')) != nil || app.GetFocus() != activeSQLEditor.Editor {
		t.Error("'e' outside an input must jump to the SQL editor")
	}
}

func TestGlobalCapture_CtrlBTogglesSidebar(t *testing.T) {
	_, capture := newCapture(t)
	mainFlex, mainLeftPanel, mainCenterPanel = tview.NewFlex(), tview.NewFlex(), tview.NewFlex()
	isSidebarCollapsed = false
	if capture(key(tcell.KeyCtrlB, 0)) != nil || !isSidebarCollapsed {
		t.Error("Ctrl+B must collapse the sidebar")
	}
	if capture(key(tcell.KeyCtrlB, 0)) != nil || isSidebarCollapsed {
		t.Error("second Ctrl+B must restore it")
	}
}

func TestGlobalCapture_TableShortcutsNeedActiveTable(t *testing.T) {
	_, capture := newCapture(t)
	savedObj, savedType, savedDB := activeGridObject, activeGridObjectType, activeGridDBName
	defer func() { activeGridObject, activeGridObjectType, activeGridDBName = savedObj, savedType, savedDB }()
	activeGridObject, activeGridObjectType, activeGridDBName = "", "", ""
	// With nothing open these are swallowed quietly instead of acting on stale state.
	for _, k := range []tcell.Key{tcell.KeyCtrlX, tcell.KeyCtrlE} {
		if capture(key(k, 0)) != nil {
			t.Errorf("%v should be consumed", k)
		}
	}
}

func TestGlobalCapture_UnhandledKeysPassThrough(t *testing.T) {
	app, capture := newCapture(t)
	app.SetFocus(tview.NewTable())
	for _, ev := range []*tcell.EventKey{runeKey('x'), runeKey('1'), key(tcell.KeyTab, 0), key(tcell.KeyDown, 0), key(tcell.KeyEnter, 0)} {
		if capture(ev) != ev {
			t.Errorf("%s must reach the focused widget", ev.Name())
		}
	}
}

// tcell reports Ctrl+H as KeyBackspace (both are 8), so History must only fire when Ctrl is
// really held and no text input has focus; a plain key 8 (Backspace on some terminals) must still delete.
func TestGlobalCapture_CtrlHOpensHistoryWithoutBreakingBackspace(t *testing.T) {
	app, capture := newCapture(t)
	grid := tview.NewTable()

	app.SetFocus(grid)
	if capture(key(tcell.KeyCtrlH, tcell.ModCtrl)) != nil {
		t.Fatal("Ctrl+H outside an input must be consumed")
	}
	if app.GetFocus() == grid {
		t.Error("Ctrl+H should open the history view (or its 'no history' notice)")
	}

	app.SetFocus(grid)
	plain := key(tcell.KeyBackspace, tcell.ModNone)
	if capture(plain) != plain || app.GetFocus() != grid {
		t.Error("plain key 8 (Backspace on some terminals) must not open history")
	}

	field := tview.NewInputField()
	app.SetFocus(field)
	inField := key(tcell.KeyCtrlH, tcell.ModCtrl)
	if capture(inField) != inField || app.GetFocus() != field {
		t.Error("Ctrl+H while typing must reach the input (it deletes a character there)")
	}

	app.SetFocus(grid)
	altBackspace := key(tcell.KeyBackspace2, tcell.ModAlt)
	if capture(altBackspace) != altBackspace {
		t.Error("Alt+Backspace must pass through; it is word-delete in editors, not rollback")
	}
}

func TestGlobalCapture_CtrlGTogglesEditorExpand(t *testing.T) {
	app, capture := newCapture(t)
	ActiveScreen = "browser"
	activeSQLEditor = NewSQLEditor(app)
	activeQueryPanel = tview.NewFlex().AddItem(activeSQLEditor.Container, 0, 1, true)
	resultsContainer = tview.NewFlex()
	mainCenterPanel = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(activeQueryPanel, 9, 0, true).
		AddItem(resultsContainer, 0, 1, false)
	dataTable = tview.NewTable()

	// Focused on dataTable in browser screen: Ctrl+G toggles expand -> default
	app.SetFocus(dataTable)
	if capture(key(tcell.KeyCtrlG, tcell.ModCtrl)) != nil || activeSQLEditor.ViewMode != EditorModeExpanded {
		t.Fatalf("expected Ctrl+G from results table to expand editor, mode=%v", activeSQLEditor.ViewMode)
	}
	if capture(key(tcell.KeyCtrlG, tcell.ModCtrl)) != nil || activeSQLEditor.ViewMode != EditorModeDefault {
		t.Fatalf("expected second Ctrl+G from results table to restore default, mode=%v", activeSQLEditor.ViewMode)
	}

	// Focused on an unrelated modal input: Ctrl+G must pass through
	modalField := tview.NewInputField()
	app.SetFocus(modalField)
	ev := key(tcell.KeyCtrlG, tcell.ModCtrl)
	if capture(ev) != ev || activeSQLEditor.ViewMode != EditorModeDefault {
		t.Error("Ctrl+G inside an unrelated modal input must pass through untouched")
	}
}
