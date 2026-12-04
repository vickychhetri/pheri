package ui

import (
	"database/sql"
	"database/sql/driver"
	"fmt"
	"io"
	"mysql-tui/dbs"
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

type mysqlBrowserFakeDriver struct{}

func (d *mysqlBrowserFakeDriver) Open(string) (driver.Conn, error) {
	return &mysqlBrowserFakeConn{}, nil
}

type mysqlBrowserFakeConn struct{}

func (c *mysqlBrowserFakeConn) Prepare(q string) (driver.Stmt, error) {
	return &mysqlBrowserFakeStmt{q: q}, nil
}
func (c *mysqlBrowserFakeConn) Close() error              { return nil }
func (c *mysqlBrowserFakeConn) Begin() (driver.Tx, error) { return nil, fmt.Errorf("no tx") }

type mysqlBrowserFakeStmt struct{ q string }

func (s *mysqlBrowserFakeStmt) Close() error  { return nil }
func (s *mysqlBrowserFakeStmt) NumInput() int { return -1 }
func (s *mysqlBrowserFakeStmt) Exec([]driver.Value) (driver.Result, error) {
	return driver.RowsAffected(0), nil
}
func (s *mysqlBrowserFakeStmt) Query([]driver.Value) (driver.Rows, error) {
	if strings.Contains(s.q, "SHOW DATABASES") {
		return &fakeSQLRows{cols: []string{"Database"}, rows: [][]driver.Value{{"sakila"}}}, nil
	}
	if strings.Contains(s.q, "information_schema.tables") {
		return &fakeSQLRows{cols: []string{"name", "type"}, rows: [][]driver.Value{{"actor", "TABLE"}}}, nil
	}
	if strings.Contains(s.q, "SELECT CONNECTION_ID()") {
		return &fakeSQLRows{cols: []string{"id"}, rows: [][]driver.Value{{int64(7)}}}, nil
	}
	return &fakeSQLRows{cols: []string{"actor_id"}, rows: [][]driver.Value{{int64(1)}}}, nil
}

func init() {
	sql.Register("mysql-browser-fake", &mysqlBrowserFakeDriver{})
}

var _ io.Closer = (*mysqlBrowserFakeConn)(nil)

func TestUseDatabase_MySQLInitialTableClickNoNilPanic(t *testing.T) {
	saveUIGlobals(t)
	ActiveEngine = dbs.EngineMySQL
	dataTable = nil // Reproduce startup state where dataTable starts nil
	searchFiltertext = ""
	IsSearchStateEnabled = false

	db, err := sql.Open("mysql-browser-fake", "")
	if err != nil {
		t.Fatalf("failed to open fake mysql db: %v", err)
	}
	defer db.Close()

	app := tview.NewApplication()
	UseDatabase(app, db, "sakila")

	if dataTable == nil {
		t.Fatal("expected UseDatabase to initialize dataTable before returning")
	}
	if tableList == nil || tableList.GetItemCount() == 0 {
		t.Fatalf("expected populated tableList, got %v", tableList)
	}

	// Simulate Enter on the first table item ('actor'), which previously panicked on nil dataTable
	tableList.SetCurrentItem(0)
	tableList.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), func(tview.Primitive) {})

	// Wait briefly for any async worker launched by openTableOrView to settle
	if isQueryRunning.Load() {
		CancelActiveQuery()
	}
}

type pgBrowserFakeDriver struct{}

func (d *pgBrowserFakeDriver) Open(string) (driver.Conn, error) {
	return &pgBrowserFakeConn{}, nil
}

type pgBrowserFakeConn struct{}

func (c *pgBrowserFakeConn) Prepare(q string) (driver.Stmt, error) {
	return &pgBrowserFakeStmt{q: q}, nil
}
func (c *pgBrowserFakeConn) Close() error              { return nil }
func (c *pgBrowserFakeConn) Begin() (driver.Tx, error) { return nil, fmt.Errorf("no tx") }

type pgBrowserFakeStmt struct{ q string }

func (s *pgBrowserFakeStmt) Close() error  { return nil }
func (s *pgBrowserFakeStmt) NumInput() int { return -1 }
func (s *pgBrowserFakeStmt) Exec([]driver.Value) (driver.Result, error) {
	return driver.RowsAffected(0), nil
}
func (s *pgBrowserFakeStmt) Query([]driver.Value) (driver.Rows, error) {
	if strings.Contains(s.q, "AS catalog_objects") {
		return &fakeSQLRows{
			cols: []string{"schema_name", "obj_name", "obj_type"},
			rows: [][]driver.Value{
				{"public", "users", "TABLE"},
				{"analytics", "events", "TABLE"},
				{"analytics", "mv_kpis", "MATVIEW"},
			},
		}, nil
	}
	if strings.Contains(s.q, "pg_catalog.pg_database") {
		return &fakeSQLRows{cols: []string{"datname"}, rows: [][]driver.Value{{"appdb"}}}, nil
	}
	if strings.Contains(s.q, "pg_catalog.pg_namespace") {
		return &fakeSQLRows{cols: []string{"nspname"}, rows: [][]driver.Value{{"public"}, {"analytics"}}}, nil
	}
	if strings.Contains(s.q, "pg_backend_pid()") {
		return &fakeSQLRows{cols: []string{"pid"}, rows: [][]driver.Value{{int64(42)}}}, nil
	}
	return &fakeSQLRows{cols: []string{"id"}, rows: [][]driver.Value{{int64(1)}}}, nil
}

func init() {
	sql.Register("pg-browser-fake", &pgBrowserFakeDriver{})
}

func TestUseDatabase_PostgresSchemasAndStaleFilterReset(t *testing.T) {
	saveUIGlobals(t)
	ActiveEngine = dbs.EnginePostgres
	ActiveDatabase = "appdb"
	dataTable = nil
	searchFiltertext = "db:stale_filter"
	IsSearchStateEnabled = false

	pgDB, err := sql.Open("pg-browser-fake", "")
	if err != nil {
		t.Fatalf("failed to open fake pg db: %v", err)
	}
	defer pgDB.Close()

	app := tview.NewApplication()
	UseDatabase(app, pgDB, "appdb")

	if dataTable == nil {
		t.Fatal("expected UseDatabase to initialize dataTable under Postgres")
	}
	if searchFiltertext != "" {
		t.Errorf("expected stale filter reset when IsSearchStateEnabled=false, got %q", searchFiltertext)
	}
	if schemaList == nil || schemaList.GetItemCount() != 3 {
		t.Fatalf("expected 3 items in schemaList (* All Schemas, public, analytics), got %v", schemaList)
	}
	if activeSchemaFilter != "public" || tableList.GetItemCount() != 1 {
		t.Fatalf("expected public schema selected by default with 1 object, got filter=%q count=%d", activeSchemaFilter, tableList.GetItemCount())
	}

	// Switch selected schema to 'analytics' (index 2: 0=* All, 1=public, 2=analytics)
	schemaList.SetCurrentItem(2)
	schemaList.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), func(tview.Primitive) {})
	if activeSchemaFilter != "analytics" || activeGridSchema != "analytics" {
		t.Fatalf("expected activeSchemaFilter=analytics, got %q / %q", activeSchemaFilter, activeGridSchema)
	}
	if tableList.GetItemCount() != 2 {
		t.Fatalf("expected 2 analytics objects (events + mv_kpis), got %d", tableList.GetItemCount())
	}

	// Click first item in analytics and ensure no nil panic
	tableList.SetCurrentItem(0)
	tableList.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), func(tview.Primitive) {})
	if isQueryRunning.Load() {
		CancelActiveQuery()
	}

	// Switch back to MySQL: schemaList must clear and 2-panel MySQL sidebar must restore cleanly
	ActiveEngine = dbs.EngineMySQL
	ActiveDatabase = ""
	myDB, err := sql.Open("mysql-browser-fake", "")
	if err != nil {
		t.Fatalf("failed to open fake mysql db: %v", err)
	}
	defer myDB.Close()

	UseDatabase(app, myDB, "sakila")
	if schemaList != nil || activeSchemaFilter != "" || activeGridSchema != "" {
		t.Errorf("expected MySQL switch to clear Postgres schema state, got schemaList=%v filter=%q gridSchema=%q",
			schemaList, activeSchemaFilter, activeGridSchema)
	}
}


