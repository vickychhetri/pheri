package ui

import (
	"strings"
	"testing"

	"github.com/rivo/tview"
)

// saveUIGlobals snapshots the package-level widgets/state these tests touch and restores them afterwards.
func saveUIGlobals(t *testing.T) {
	t.Helper()
	sDBList, sAllDBs := dataBaseList, allDatabases
	sFlex, sLeft, sCenter, sCollapsed := mainFlex, mainLeftPanel, mainCenterPanel, isSidebarCollapsed
	sFooter, sEditor := footerBar, activeSQLEditor
	sQueryPanel, sExpandBtn, sFullBtn := activeQueryPanel, editorExpandButton, editorFullButton
	sTable, sTableList, sSearch, sScreen := dataTable, tableList, SchemaSearchInput, ActiveScreen
	sResults := resultsContainer
	sEngine, sActiveDB, sConnectCfg, sGridSchema := ActiveEngine, ActiveDatabase, ActiveConnectConfig, activeGridSchema
	t.Cleanup(func() {
		dataBaseList, allDatabases = sDBList, sAllDBs
		mainFlex, mainLeftPanel, mainCenterPanel, isSidebarCollapsed = sFlex, sLeft, sCenter, sCollapsed
		footerBar, activeSQLEditor = sFooter, sEditor
		activeQueryPanel, editorExpandButton, editorFullButton = sQueryPanel, sExpandBtn, sFullBtn
		dataTable, tableList, SchemaSearchInput, ActiveScreen = sTable, sTableList, sSearch, sScreen
		resultsContainer = sResults
		ActiveEngine, ActiveDatabase, ActiveConnectConfig, activeGridSchema = sEngine, sActiveDB, sConnectCfg, sGridSchema
		isQueryRunning.Store(false)
	})
}

var sidebarObjects = []DBObject{
	{Name: "orders", Type: "TABLE"},
	{Name: "order_items", Type: "TABLE"},
	{Name: "customers", Type: "TABLE"},
	{Name: "v_orders", Type: "VIEW"},
	{Name: "add_order", Type: "PROCEDURE"},
	{Name: "calc_tax", Type: "FUNCTION"},
	{Name: "trg_orders", Type: "TRIGGER"},
	{Name: "nightly_cleanup", Type: "EVENT"},
}

func filteredNames(list *tview.List) []string {
	var names []string
	for i := 0; i < list.GetItemCount(); i++ {
		text, _ := list.GetItemText(i)
		fields := strings.Fields(text)
		names = append(names, fields[len(fields)-1]) // label is " <badge> <name>"
	}
	return names
}

func TestFilterTableList(t *testing.T) {
	tests := []struct {
		search string
		want   string
	}{
		{"", "orders order_items customers v_orders add_order calc_tax trg_orders nightly_cleanup"},
		{"order", "orders order_items v_orders add_order trg_orders"},
		{"ORDERS", "orders v_orders trg_orders"},
		{"table:order", "orders order_items"},
		{"table:", "orders order_items customers"},
		{"  TABLE :  cust ", "customers"},
		{"view:", "v_orders"},
		{"proc:", "add_order"},
		{"procedure:", "add_order"},
		{"func:tax", "calc_tax"},
		{"trig:", "trg_orders"},
		{"event:", "nightly_cleanup"},
		{"unknowntype:order", ""},
		{"nomatch", ""},
		{"order:items", ""}, // text before ':' is always treated as a type filter
	}
	for _, tt := range tests {
		t.Run(tt.search, func(t *testing.T) {
			list := tview.NewList()
			list.AddItem("stale item", "", 0, nil)
			filterTableList(tt.search, sidebarObjects, list, nil, nil, tview.NewApplication(), nil, "shop")
			if got := strings.Join(filteredNames(list), " "); got != tt.want {
				t.Errorf("filterTableList(%q) = %q, want %q", tt.search, got, tt.want)
			}
		})
	}
}

func TestFilterTableList_EmptyObjectList(t *testing.T) {
	list := tview.NewList()
	filterTableList("order", nil, list, nil, nil, tview.NewApplication(), nil, "shop")
	if list.GetItemCount() != 0 {
		t.Errorf("expected no items, got %d", list.GetItemCount())
	}
}

func TestFilterTableList_DatabaseFilter(t *testing.T) {
	saveUIGlobals(t)
	dataBaseList = tview.NewList()
	dataBaseList.AddItem("stale", "", 0, nil)
	allDatabases = []string{"sales", "Sales_Archive", "inventory"}
	objects := tview.NewList()
	objects.AddItem("untouched?", "", 0, nil)

	filterTableList("db:sal", sidebarObjects, objects, nil, nil, tview.NewApplication(), nil, "shop")

	var got []string
	for i := 0; i < dataBaseList.GetItemCount(); i++ {
		text, _ := dataBaseList.GetItemText(i)
		got = append(got, strings.TrimSpace(text))
	}
	if strings.Join(got, ",") != "sales,Sales_Archive" {
		t.Errorf("database filter = %v (case-insensitive substring expected)", got)
	}
	if objects.GetItemCount() != 0 {
		t.Errorf("db: filter clears the object list, got %d items", objects.GetItemCount())
	}
}

func TestToggleSidebarVisibility(t *testing.T) {
	saveUIGlobals(t)
	app := tview.NewApplication()

	t.Run("no-op before the workspace exists", func(t *testing.T) {
		mainFlex, mainLeftPanel, mainCenterPanel = nil, nil, nil
		isSidebarCollapsed = false
		toggleSidebarVisibility(app)
		if isSidebarCollapsed {
			t.Error("state must not change when panels are missing")
		}
	})

	t.Run("collapse and restore", func(t *testing.T) {
		mainFlex, mainLeftPanel, mainCenterPanel = tview.NewFlex(), tview.NewFlex(), tview.NewFlex()
		mainFlex.AddItem(mainLeftPanel, 32, 0, false).AddItem(mainCenterPanel, 0, 1, true)
		footerBar = tview.NewTextView()
		isSidebarCollapsed = false

		toggleSidebarVisibility(app)
		if !isSidebarCollapsed || mainFlex.GetItemCount() != 1 || mainFlex.GetItem(0) != mainCenterPanel {
			t.Fatalf("collapsed: state=%v items=%d", isSidebarCollapsed, mainFlex.GetItemCount())
		}
		if !strings.Contains(footerBar.GetText(true), "Sidebar collapsed") {
			t.Errorf("footer = %q", footerBar.GetText(true))
		}

		toggleSidebarVisibility(app)
		if isSidebarCollapsed || mainFlex.GetItemCount() != 2 || mainFlex.GetItem(0) != mainLeftPanel {
			t.Fatalf("restored: state=%v items=%d", isSidebarCollapsed, mainFlex.GetItemCount())
		}
		if !strings.Contains(footerBar.GetText(true), "Sidebar restored") {
			t.Errorf("footer = %q", footerBar.GetText(true))
		}
	})
}
