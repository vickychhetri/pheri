package ui

import (
	"testing"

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
