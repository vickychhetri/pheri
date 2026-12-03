package ui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestSetEditorText(t *testing.T) {
	saveUIGlobals(t)

	activeSQLEditor = nil
	setEditorText(nil, "SELECT 1") // no editor anywhere: must not panic

	queryBox := tview.NewTextArea()
	setEditorText(queryBox, "SELECT 2")
	if queryBox.GetText() != "SELECT 2" {
		t.Errorf("query box = %q", queryBox.GetText())
	}

	activeSQLEditor = NewSQLEditor(tview.NewApplication())
	setEditorText(queryBox, "SELECT 3;\nSELECT 4;")
	if queryBox.GetText() != "SELECT 3;\nSELECT 4;" || activeSQLEditor.Editor.GetText() != "SELECT 3;\nSELECT 4;" {
		t.Errorf("both editors must be updated: box=%q editor=%q", queryBox.GetText(), activeSQLEditor.Editor.GetText())
	}

	setEditorText(queryBox, "")
	if queryBox.GetText() != "" || activeSQLEditor.Editor.GetText() != "" {
		t.Error("empty text must clear both editors")
	}
}

func TestSetEditorViewMode_LayoutAndRestoration(t *testing.T) {
	saveUIGlobals(t)
	app := tview.NewApplication()
	activeSQLEditor = NewSQLEditor(app)
	activeQueryPanel = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(activeSQLEditor.Container, 0, 1, true)
	resultsContainer = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(tview.NewTable(), 0, 1, false)
	mainCenterPanel = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(activeQueryPanel, 9, 0, true).
		AddItem(resultsContainer, 0, 1, false)
	mainFlex = tview.NewFlex().
		AddItem(tview.NewFlex(), 32, 0, false).
		AddItem(mainCenterPanel, 0, 1, true)
	footerBar = tview.NewTextView()
	editorExpandButton = tview.NewButton(" Expand ")
	editorFullButton = tview.NewButton(" Full ")

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("failed to init simulation screen: %v", err)
	}
	sim.SetSize(120, 40)

	// 1. Default -> Expanded (~60% of 40 = ~24 rows vs default 9)
	toggleEditorExpand(app)
	if activeSQLEditor.ViewMode != EditorModeExpanded {
		t.Fatalf("expected Expanded mode, got %v", activeSQLEditor.ViewMode)
	}
	if editorExpandButton.GetLabel() != " Default " {
		t.Errorf("expected expand button label ' Default ', got %q", editorExpandButton.GetLabel())
	}
	mainCenterPanel.SetRect(0, 0, 88, 39)
	mainCenterPanel.Draw(sim)
	_, _, _, expandedHeight := activeQueryPanel.GetRect()
	if expandedHeight <= 9 {
		t.Errorf("expected expanded query panel height > 9, got %d", expandedHeight)
	}

	// 2. Expanded -> Fullscreen (preserves PrevNonFullscreenMode = Expanded)
	toggleEditorFullscreen(app)
	if activeSQLEditor.ViewMode != EditorModeFullscreen || !activeSQLEditor.IsFullscreen {
		t.Fatalf("expected Fullscreen mode, got %v", activeSQLEditor.ViewMode)
	}
	if editorFullButton.GetLabel() != " Restore " {
		t.Errorf("expected full button label ' Restore ', got %q", editorFullButton.GetLabel())
	}
	if !strings.Contains(footerBar.GetText(true), "Full-Screen") {
		t.Errorf("expected footer to announce Full-Screen, got %q", footerBar.GetText(true))
	}

	// currentWorkspaceLayout keeps activeQueryPanel visible (not mainFlex) while fullscreen
	wsLayout := currentWorkspaceLayout(app).(*tview.Flex)
	if wsLayout.GetItem(0) != activeQueryPanel {
		t.Errorf("expected currentWorkspaceLayout to keep activeQueryPanel in fullscreen")
	}

	// 3. Exiting Fullscreen restores Expanded (not Default)
	toggleEditorFullscreen(app)
	if activeSQLEditor.ViewMode != EditorModeExpanded || activeSQLEditor.IsFullscreen {
		t.Fatalf("expected restore to Expanded, got %v (IsFullscreen=%v)", activeSQLEditor.ViewMode, activeSQLEditor.IsFullscreen)
	}
	if editorFullButton.GetLabel() != " Full " {
		t.Errorf("expected full button label ' Full ', got %q", editorFullButton.GetLabel())
	}

	// 4. Expanded -> Default returns queryPanel back to fixed 9 rows
	toggleEditorExpand(app)
	if activeSQLEditor.ViewMode != EditorModeDefault {
		t.Fatalf("expected Default mode, got %v", activeSQLEditor.ViewMode)
	}
	if editorExpandButton.GetLabel() != " Expand " {
		t.Errorf("expected expand button label ' Expand ', got %q", editorExpandButton.GetLabel())
	}
	mainCenterPanel.SetRect(0, 0, 88, 39)
	mainCenterPanel.Draw(sim)
	_, _, _, defaultHeight := activeQueryPanel.GetRect()
	if defaultHeight != 9 {
		t.Errorf("expected default query panel height 9, got %d", defaultHeight)
	}
}
