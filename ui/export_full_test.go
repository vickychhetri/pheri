package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func browserList(t *testing.T, app *tview.Application) *tview.List {
	t.Helper()
	list, ok := app.GetFocus().(*tview.List)
	if !ok {
		t.Fatalf("expected the file list to have focus, got %T", app.GetFocus())
	}
	return list
}

func listItems(list *tview.List) []string {
	out := make([]string, list.GetItemCount())
	for i := range out {
		out[i], _ = list.GetItemText(i)
	}
	return out
}

func pressEnterOn(list *tview.List, index int) {
	list.SetCurrentItem(index)
	list.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), func(tview.Primitive) {})
}

func TestFileBrowser_ListsDirsFirstThenSQLFiles(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"b.sql", "a.sql", "notes.txt", "dump.sql.gz", "z_dir/x.sql", "a_dir/.keep"} {
		p := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("SELECT 1;"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	app := tview.NewApplication()
	fileBrowser(tview.NewButton(""), dir, app, tview.NewTextArea(), tview.NewBox())

	got := listItems(browserList(t, app))
	want := []string{"[::b]<..>", "a_dir", "z_dir", "[green]a.sql", "[green]b.sql"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("items = %q, want %q (dirs first, sorted; only .sql shown)", got, want)
	}
}

func TestFileBrowser_SelectingFileLoadsEditor(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "report.sql"), []byte("SELECT * FROM orders;"), 0o644); err != nil {
		t.Fatal(err)
	}
	saved := activeSQLEditor
	activeSQLEditor = nil
	defer func() { activeSQLEditor = saved }()

	app := tview.NewApplication()
	queryBox := tview.NewTextArea()
	fileBrowser(tview.NewButton(""), dir, app, queryBox, tview.NewBox())
	list := browserList(t, app)

	pressEnterOn(list, 1) // index 0 is "<..>"
	if got := queryBox.GetText(); got != "SELECT * FROM orders;" {
		t.Errorf("editor text = %q", got)
	}
	if app.GetFocus() != queryBox {
		t.Errorf("expected focus back on the editor, got %T", app.GetFocus())
	}
}

func TestFileBrowser_NavigateIntoAndUp(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "inner.sql"), []byte("--"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := tview.NewApplication()
	fileBrowser(tview.NewButton(""), dir, app, tview.NewTextArea(), tview.NewBox())

	pressEnterOn(browserList(t, app), 1) // "sub"
	if got := listItems(browserList(t, app)); len(got) != 2 || got[1] != "[green]inner.sql" {
		t.Fatalf("inside sub: %q", got)
	}
	pressEnterOn(browserList(t, app), 0) // "<..>"
	if got := listItems(browserList(t, app)); len(got) < 2 || got[1] != "sub" {
		t.Errorf("after going up: %q", got)
	}
}

func TestFileBrowser_NoParentEntryAtFilesystemRoot(t *testing.T) {
	root := filepath.VolumeName(os.TempDir()) + string(filepath.Separator) // "/" or "C:\"
	app := tview.NewApplication()
	fileBrowser(tview.NewButton(""), root, app, tview.NewTextArea(), tview.NewBox())
	if items := listItems(browserList(t, app)); len(items) > 0 && items[0] == "[::b]<..>" {
		t.Errorf("root %q must not offer <..> (it would loop back to itself)", root)
	}
}

func TestFileBrowser_UnreadableDirReturnsToCaller(t *testing.T) {
	app := tview.NewApplication()
	returnTo := tview.NewBox()
	fileBrowser(tview.NewButton(""), filepath.Join(t.TempDir(), "missing"), app, tview.NewTextArea(), returnTo)
	if app.GetFocus() != returnTo {
		t.Errorf("expected to return to the caller, focus is %T", app.GetFocus())
	}
}
