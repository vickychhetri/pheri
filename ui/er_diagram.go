package ui

import (
	"fmt"
	"mysql-tui/dbs"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/rivo/tview"
)

// ERColumn describes a column inside an ER entity box.
type ERColumn struct {
	Name       string
	DataType   string
	IsPK       bool
	IsUnique   bool
	IsFK       bool
	IsNullable bool
}

// ERRelation represents a directed foreign-key edge from a child column to a parent column.
type ERRelation struct {
	ConstraintName string
	FromSchema     string
	FromTable      string
	FromColumn     string
	ToSchema       string
	ToTable        string
	ToColumn       string
	Cardinality    string // "1:1" or "N:1" (from child -> parent perspective)
	OnDelete       string
	OnUpdate       string
}

// FromQualified returns schema.table when FromSchema is present, else FromTable.
func (r ERRelation) FromQualified() string {
	if r.FromSchema != "" {
		return r.FromSchema + "." + r.FromTable
	}
	return r.FromTable
}

// ToQualified returns schema.table when ToSchema is present, else ToTable.
func (r ERRelation) ToQualified() string {
	if r.ToSchema != "" {
		return r.ToSchema + "." + r.ToTable
	}
	return r.ToTable
}

// ERTable represents a table node with ordered columns and resolved inbound/outbound edges.
type ERTable struct {
	Schema   string
	Name     string
	Columns  []ERColumn
	Outbound []ERRelation
	Inbound  []ERRelation
}

// QualifiedName returns schema.name when Schema is non-empty, else Name.
func (t ERTable) QualifiedName() string {
	if t.Schema != "" {
		return t.Schema + "." + t.Name
	}
	return t.Name
}

// Degree returns total inbound + outbound relationships for layout ordering.
func (t ERTable) Degree() int {
	return len(t.Outbound) + len(t.Inbound)
}

// ERGraph captures the full ER topology for a database or filtered PostgreSQL schema.
type ERGraph struct {
	Database     string
	SchemaFilter string
	Engine       dbs.Engine
	Tables       []ERTable
	Relations    []ERRelation
}

// ERRenderOptions controls Unicode/ASCII glyphs, column verbosity, filtering, and coloring.
type ERRenderOptions struct {
	ASCII          bool
	CompactColumns bool
	ShowOrphans    bool
	FocusTable     string
	FilterText     string
	Colorize       bool
}

type erRawColumn struct {
	Schema         string
	Table          string
	Name           string
	DataType       string
	IsNullable     bool
	IsPK           bool
	IsSingleUnique bool
}

type erRawFK struct {
	ConstraintName string
	FromSchema     string
	FromTable      string
	FromColumn     string
	ToSchema       string
	ToTable        string
	ToColumn       string
	OnDelete       string
	OnUpdate       string
}

func qualifiedKey(schema, table string) string {
	if schema != "" {
		return schema + "." + table
	}
	return table
}

// buildERGraph normalizes raw catalog rows into an ordered ERGraph with inferred 1:1 / N:1 cardinality.
func buildERGraph(eng dbs.Engine, dbName, schemaFilter string, rawCols []erRawColumn, rawFKs []erRawFK) *ERGraph {
	graph := &ERGraph{
		Database:     dbName,
		SchemaFilter: schemaFilter,
		Engine:       dbs.ParseEngine(string(eng)),
	}

	tableMap := make(map[string]*ERTable)
	var tableOrder []string
	ensureTable := func(schema, name string) *ERTable {
		key := qualifiedKey(schema, name)
		if existing, ok := tableMap[key]; ok {
			return existing
		}
		t := &ERTable{Schema: schema, Name: name}
		tableMap[key] = t
		tableOrder = append(tableOrder, key)
		return t
	}

	singleUniqueCols := make(map[string]bool)
	for _, rc := range rawCols {
		tbl := ensureTable(rc.Schema, rc.Table)
		isUnique := rc.IsSingleUnique
		if rc.IsPK && !isUnique {
			// A lone single-column PK lookup can also be tracked via single-col counts if needed;
			// fetchERGraphData already computes single-column PK/unique safely.
			isUnique = rc.IsSingleUnique
		}
		if isUnique {
			singleUniqueCols[qualifiedKey(rc.Schema, rc.Table)+"."+rc.Name] = true
		}
		tbl.Columns = append(tbl.Columns, ERColumn{
			Name:       rc.Name,
			DataType:   rc.DataType,
			IsPK:       rc.IsPK,
			IsUnique:   isUnique,
			IsNullable: rc.IsNullable,
		})
	}

	// Detect multi-column FKs so composite FKs are not misclassified as 1:1 on an individual column.
	constraintCounts := make(map[string]int)
	for _, fk := range rawFKs {
		ck := qualifiedKey(fk.FromSchema, fk.FromTable) + ":" + fk.ConstraintName
		constraintCounts[ck]++
	}

	fkColSet := make(map[string]bool)
	seenEdges := make(map[string]bool)
	for _, fk := range rawFKs {
		fromKey := qualifiedKey(fk.FromSchema, fk.FromTable)
		ck := fromKey + ":" + fk.ConstraintName
		edgeKey := fmt.Sprintf("%s.%s->%s.%s", fromKey, fk.FromColumn, qualifiedKey(fk.ToSchema, fk.ToTable), fk.ToColumn)
		if seenEdges[edgeKey] {
			continue
		}
		seenEdges[edgeKey] = true

		fkColSet[fromKey+"."+fk.FromColumn] = true
		card := "N:1"
		if constraintCounts[ck] == 1 && singleUniqueCols[fromKey+"."+fk.FromColumn] {
			card = "1:1"
		}

		rel := ERRelation{
			ConstraintName: fk.ConstraintName,
			FromSchema:     fk.FromSchema,
			FromTable:      fk.FromTable,
			FromColumn:     fk.FromColumn,
			ToSchema:       fk.ToSchema,
			ToTable:        fk.ToTable,
			ToColumn:       fk.ToColumn,
			Cardinality:    card,
			OnDelete:       fk.OnDelete,
			OnUpdate:       fk.OnUpdate,
		}
		graph.Relations = append(graph.Relations, rel)

		srcTbl := ensureTable(fk.FromSchema, fk.FromTable)
		srcTbl.Outbound = append(srcTbl.Outbound, rel)

		if dstTbl, ok := tableMap[qualifiedKey(fk.ToSchema, fk.ToTable)]; ok {
			dstTbl.Inbound = append(dstTbl.Inbound, rel)
		}
	}

	// Mark IsFK on columns
	for _, key := range tableOrder {
		tbl := tableMap[key]
		for i := range tbl.Columns {
			if fkColSet[key+"."+tbl.Columns[i].Name] {
				tbl.Columns[i].IsFK = true
			}
		}
		graph.Tables = append(graph.Tables, *tbl)
	}

	// Order connected tables first (highest degree -> alphabetical), then orphans alphabetically.
	sort.SliceStable(graph.Tables, func(i, j int) bool {
		di, dj := graph.Tables[i].Degree(), graph.Tables[j].Degree()
		if (di > 0) != (dj > 0) {
			return di > 0
		}
		if di != dj {
			return di > dj
		}
		return graph.Tables[i].QualifiedName() < graph.Tables[j].QualifiedName()
	})

	return graph
}

type erBoxChars struct {
	tl, tr, bl, br string
	h, v, ml, mr   string
	arrowR, arrowL string
	one, many      string
}

func boxCharset(ascii bool) erBoxChars {
	if ascii {
		return erBoxChars{
			tl: "+", tr: "+", bl: "+", br: "+",
			h: "-", v: "|", ml: "+", mr: "+",
			arrowR: "->", arrowL: "<-",
			one: "--[1]--", many: "--<[N]--",
		}
	}
	return erBoxChars{
		tl: "┌", tr: "┐", bl: "└", br: "┘",
		h: "─", v: "│", ml: "├", mr: "┤",
		arrowR: "──▶", arrowL: "◀──",
		one: "──[1]──", many: "──<[N]──",
	}
}

func formatEdgeCardinality(rel ERRelation, ch erBoxChars) string {
	if rel.Cardinality == "1:1" {
		if ch.one == "--[1]--" {
			return "--[1]------[1]--"
		}
		return "──[1]──────[1]──"
	}
	if ch.one == "--[1]--" {
		return "--[1]-----<[N]--"
	}
	return "──[1]─────<[N]──"
}

func matchesERTableName(tbl ERTable, target string) bool {
	t := strings.ToLower(strings.TrimSpace(target))
	if t == "" {
		return true
	}
	return strings.EqualFold(tbl.QualifiedName(), t) || strings.EqualFold(tbl.Name, t)
}

func matchesERRelTarget(fromQ, fromName, toQ, toName, target string) bool {
	t := strings.ToLower(strings.TrimSpace(target))
	return strings.EqualFold(fromQ, t) || strings.EqualFold(fromName, t) ||
		strings.EqualFold(toQ, t) || strings.EqualFold(toName, t)
}

func filterERView(graph *ERGraph, opts ERRenderOptions) ([]ERTable, []ERRelation) {
	if graph == nil {
		return nil, nil
	}

	focus := strings.TrimSpace(opts.FocusTable)
	filter := strings.ToLower(strings.TrimSpace(opts.FilterText))

	// Determine allowed neighborhood when FocusTable is active
	allowedByFocus := make(map[string]bool)
	var activeRels []ERRelation
	if focus != "" {
		for _, r := range graph.Relations {
			if matchesERRelTarget(r.FromQualified(), r.FromTable, r.ToQualified(), r.ToTable, focus) {
				activeRels = append(activeRels, r)
				allowedByFocus[r.FromQualified()] = true
				allowedByFocus[r.ToQualified()] = true
			}
		}
		for _, tbl := range graph.Tables {
			if matchesERTableName(tbl, focus) {
				allowedByFocus[tbl.QualifiedName()] = true
			}
		}
	} else {
		activeRels = append(activeRels, graph.Relations...)
	}

	var matchedTables []ERTable
	matchedSet := make(map[string]bool)
	for _, tbl := range graph.Tables {
		if focus != "" && !allowedByFocus[tbl.QualifiedName()] {
			continue
		}
		if tbl.Degree() == 0 && !opts.ShowOrphans && focus == "" && filter == "" {
			continue
		}
		if filter != "" {
			hit := strings.Contains(strings.ToLower(tbl.QualifiedName()), filter)
			if !hit {
				for _, c := range tbl.Columns {
					if strings.Contains(strings.ToLower(c.Name), filter) {
						hit = true
						break
					}
				}
			}
			if !hit {
				for _, r := range tbl.Outbound {
					if strings.Contains(strings.ToLower(r.ToQualified()), filter) || strings.Contains(strings.ToLower(r.ConstraintName), filter) {
						hit = true
						break
					}
				}
			}
			if !hit {
				for _, r := range tbl.Inbound {
					if strings.Contains(strings.ToLower(r.FromQualified()), filter) || strings.Contains(strings.ToLower(r.ConstraintName), filter) {
						hit = true
						break
					}
				}
			}
			if !hit {
				continue
			}
		}
		matchedTables = append(matchedTables, tbl)
		matchedSet[tbl.QualifiedName()] = true
	}

	var visibleRels []ERRelation
	for _, r := range activeRels {
		if filter != "" && !matchedSet[r.FromQualified()] && !matchedSet[r.ToQualified()] &&
			!strings.Contains(strings.ToLower(r.ConstraintName), filter) {
			continue
		}
		visibleRels = append(visibleRels, r)
	}

	return matchedTables, visibleRels
}

func colorWrap(colorize bool, tag, text string) string {
	if !colorize {
		return text
	}
	return fmt.Sprintf("[%s]%s[-]", tag, tview.Escape(text))
}

// RenderERDiagram produces the Terminal ASCII / Unicode ER relationship diagram text.
func RenderERDiagram(graph *ERGraph, opts ERRenderOptions) string {
	if graph == nil {
		return "No ER diagram metadata available."
	}

	ch := boxCharset(opts.ASCII)
	tables, rels := filterERView(graph, opts)

	connectedCount := 0
	orphanCount := 0
	for _, t := range graph.Tables {
		if t.Degree() > 0 {
			connectedCount++
		} else {
			orphanCount++
		}
	}

	var sb strings.Builder
	scope := graph.Database
	if graph.Engine == dbs.EnginePostgres {
		if graph.SchemaFilter != "" {
			scope = fmt.Sprintf("%s (schema: %s)", graph.Database, graph.SchemaFilter)
		} else {
			scope = fmt.Sprintf("%s (all schemas)", graph.Database)
		}
	}

	modeLabel := "UNICODE"
	if opts.ASCII {
		modeLabel = "ASCII"
	}
	detailLabel := "FULL"
	if opts.CompactColumns {
		detailLabel = "KEYS ONLY"
	}

	title := fmt.Sprintf("ER RELATIONSHIP DIAGRAM: %s (%s)", scope, graph.Engine.DisplayName())
	sb.WriteString(colorWrap(opts.Colorize, "aqua::b", title))
	sb.WriteByte('\n')
	stats := fmt.Sprintf("Tables: %d (%d linked, %d standalone) | Relationships: %d | View: %s / %s",
		len(graph.Tables), connectedCount, orphanCount, len(graph.Relations), modeLabel, detailLabel)
	if opts.FocusTable != "" {
		stats += " | Focus: " + opts.FocusTable
	}
	if opts.FilterText != "" {
		stats += fmt.Sprintf(" | Filter: %q", opts.FilterText)
	}
	sb.WriteString(colorWrap(opts.Colorize, "gray", stats))
	sb.WriteString("\n\n")

	if len(graph.Tables) == 0 {
		sb.WriteString(colorWrap(opts.Colorize, "yellow", "No base tables found in this scope."))
		sb.WriteByte('\n')
		return sb.String()
	}

	// Section 1: Topology Connector Map
	sb.WriteString(colorWrap(opts.Colorize, "yellow::b", "RELATIONSHIP TOPOLOGY (Parent -> Child Cardinality)"))
	sb.WriteByte('\n')
	if len(rels) == 0 {
		sb.WriteString(colorWrap(opts.Colorize, "gray", "  (No foreign key relationships in current view)"))
		sb.WriteString("\n\n")
	} else {
		maxParentLen := 0
		for _, r := range rels {
			if l := utf8.RuneCountInString(r.ToQualified()); l > maxParentLen {
				maxParentLen = l
			}
		}
		if maxParentLen > 34 {
			maxParentLen = 34
		}
		for _, r := range rels {
			parent := r.ToQualified()
			pad := maxParentLen - utf8.RuneCountInString(parent)
			if pad < 0 {
				pad = 0
			}
			connGlyph := formatEdgeCardinality(r, ch)
			actionNote := ""
			if r.OnDelete != "" || r.OnUpdate != "" {
				var parts []string
				if r.OnDelete != "" {
					parts = append(parts, "ON DELETE "+r.OnDelete)
				}
				if r.OnUpdate != "" {
					parts = append(parts, "ON UPDATE "+r.OnUpdate)
				}
				actionNote = " [" + strings.Join(parts, ", ") + "]"
			}
			edgeDetail := fmt.Sprintf("(%s.%s -> %s.%s)%s", r.FromQualified(), r.FromColumn, parent, r.ToColumn, actionNote)
			sb.WriteString("  ")
			sb.WriteString(colorWrap(opts.Colorize, "lime::b", parent))
			sb.WriteString(strings.Repeat(" ", pad+2))
			sb.WriteString(colorWrap(opts.Colorize, "aqua::b", connGlyph))
			sb.WriteString("  ")
			sb.WriteString(colorWrap(opts.Colorize, "white::b", r.FromQualified()))
			sb.WriteString("  ")
			sb.WriteString(colorWrap(opts.Colorize, "gray", edgeDetail))
			sb.WriteByte('\n')
		}
		sb.WriteByte('\n')
	}

	// Section 2: Entity Boxes
	sb.WriteString(colorWrap(opts.Colorize, "yellow::b", "ENTITY SCHEMA BOXES"))
	sb.WriteByte('\n')
	if len(tables) == 0 {
		sb.WriteString(colorWrap(opts.Colorize, "gray", "  (No tables match the active filter / view options)"))
		sb.WriteByte('\n')
		return sb.String()
	}

	for _, tbl := range tables {
		renderEntityBox(&sb, tbl, ch, opts)
		sb.WriteByte('\n')
	}

	return sb.String()
}

func renderEntityBox(sb *strings.Builder, tbl ERTable, ch erBoxChars, opts ERRenderOptions) {
	outboundByCol := make(map[string][]ERRelation)
	for _, r := range tbl.Outbound {
		outboundByCol[r.FromColumn] = append(outboundByCol[r.FromColumn], r)
	}

	pkCount, fkCount := 0, 0
	for _, c := range tbl.Columns {
		if c.IsPK {
			pkCount++
		}
		if c.IsFK {
			fkCount++
		}
	}

	headerPlain := fmt.Sprintf("%s  (PK:%d FK:%d In:%d)", tbl.QualifiedName(), pkCount, fkCount, len(tbl.Inbound))

	type rowEntry struct {
		plain string
		col   ERColumn
		rels  []ERRelation
	}
	var rows []rowEntry
	maxNameW, maxTypeW := 0, 0
	var visibleCols []ERColumn
	for _, c := range tbl.Columns {
		if opts.CompactColumns && !c.IsPK && !c.IsFK && !c.IsUnique {
			continue
		}
		visibleCols = append(visibleCols, c)
		if l := utf8.RuneCountInString(c.Name); l > maxNameW {
			maxNameW = l
		}
		if l := utf8.RuneCountInString(c.DataType); l > maxTypeW {
			maxTypeW = l
		}
	}
	if maxNameW > 28 {
		maxNameW = 28
	}
	if maxTypeW > 22 {
		maxTypeW = 22
	}

	innerW := utf8.RuneCountInString(headerPlain)
	for _, c := range visibleCols {
		badge := "    "
		switch {
		case c.IsPK && c.IsFK:
			badge = "PKFK"
		case c.IsPK:
			badge = "PK  "
		case c.IsFK:
			badge = "FK  "
		case c.IsUnique:
			badge = "UK  "
		}
		nullMark := " "
		if c.IsNullable {
			nullMark = "?"
		}
		linePlain := fmt.Sprintf("[%s] %-*s  %-*s%s", badge, maxNameW, c.Name, maxTypeW, c.DataType, nullMark)
		if l := utf8.RuneCountInString(linePlain); l > innerW {
			innerW = l
		}
		rows = append(rows, rowEntry{
			plain: linePlain,
			col:   c,
			rels:  outboundByCol[c.Name],
		})
	}
	if innerW < 28 {
		innerW = 28
	}
	boxW := innerW + 2

	borderLine := func(left, right string) {
		sb.WriteString("  ")
		sb.WriteString(colorWrap(opts.Colorize, "aqua", left+strings.Repeat(ch.h, boxW)+right))
		sb.WriteByte('\n')
	}

	// Top border + header
	borderLine(ch.tl, ch.tr)
	hdrPad := innerW - utf8.RuneCountInString(headerPlain)
	if hdrPad < 0 {
		hdrPad = 0
	}
	sb.WriteString("  ")
	sb.WriteString(colorWrap(opts.Colorize, "aqua", ch.v))
	sb.WriteByte(' ')
	sb.WriteString(colorWrap(opts.Colorize, "white::b", headerPlain))
	sb.WriteString(strings.Repeat(" ", hdrPad+1))
	sb.WriteString(colorWrap(opts.Colorize, "aqua", ch.v))
	sb.WriteByte('\n')

	// Separator
	borderLine(ch.ml, ch.mr)

	if len(rows) == 0 {
		msg := "(no key columns)"
		if !opts.CompactColumns {
			msg = "(no columns)"
		}
		pad := innerW - utf8.RuneCountInString(msg)
		if pad < 0 {
			pad = 0
		}
		sb.WriteString("  ")
		sb.WriteString(colorWrap(opts.Colorize, "aqua", ch.v))
		sb.WriteByte(' ')
		sb.WriteString(colorWrap(opts.Colorize, "gray", msg))
		sb.WriteString(strings.Repeat(" ", pad+1))
		sb.WriteString(colorWrap(opts.Colorize, "aqua", ch.v))
		sb.WriteByte('\n')
	}

	for _, re := range rows {
		pad := innerW - utf8.RuneCountInString(re.plain)
		if pad < 0 {
			pad = 0
		}
		colColor := "white"
		switch {
		case re.col.IsPK && re.col.IsFK:
			colColor = "aqua::b"
		case re.col.IsPK:
			colColor = "yellow::b"
		case re.col.IsFK:
			colColor = "lime"
		case re.col.IsUnique:
			colColor = "cyan"
		}
		sb.WriteString("  ")
		sb.WriteString(colorWrap(opts.Colorize, "aqua", ch.v))
		sb.WriteByte(' ')
		sb.WriteString(colorWrap(opts.Colorize, colColor, re.plain))
		sb.WriteString(strings.Repeat(" ", pad+1))
		sb.WriteString(colorWrap(opts.Colorize, "aqua", ch.v))

		if len(re.rels) > 0 {
			var refs []string
			for _, rel := range re.rels {
				refs = append(refs, fmt.Sprintf("%s %s %s.%s", ch.arrowR, rel.Cardinality, rel.ToQualified(), rel.ToColumn))
			}
			sb.WriteByte(' ')
			sb.WriteString(colorWrap(opts.Colorize, "lime::b", strings.Join(refs, " ; ")))
		}
		sb.WriteByte('\n')
	}

	borderLine(ch.bl, ch.br)

	if len(tbl.Inbound) > 0 {
		for _, in := range tbl.Inbound {
			inCard := "1:N"
			if in.Cardinality == "1:1" {
				inCard = "1:1"
			}
			line := fmt.Sprintf("    %s %s from %s.%s (-> %s)", ch.arrowL, inCard, in.FromQualified(), in.FromColumn, in.ToColumn)
			sb.WriteString(colorWrap(opts.Colorize, "gray", line))
			sb.WriteByte('\n')
		}
	}
}

// RenderERMermaid exports the current filtered ER graph as standard Mermaid erDiagram markdown.
func RenderERMermaid(graph *ERGraph, opts ERRenderOptions) string {
	if graph == nil {
		return "erDiagram\n"
	}
	tables, rels := filterERView(graph, opts)

	var sb strings.Builder
	sb.WriteString("erDiagram\n")

	mermaidSafe := func(name string) string {
		r := strings.NewReplacer(".", "_", "-", "_", " ", "_")
		return r.Replace(name)
	}

	for _, r := range rels {
		card := "||--o{"
		if r.Cardinality == "1:1" {
			card = "||--||"
		}
		sb.WriteString(fmt.Sprintf("    %s %s %s : \"%s -> %s\"\n",
			mermaidSafe(r.ToQualified()), card, mermaidSafe(r.FromQualified()), r.FromColumn, r.ToColumn))
	}

	for _, tbl := range tables {
		if len(tbl.Columns) == 0 {
			continue
		}
		sb.WriteString(fmt.Sprintf("    %s {\n", mermaidSafe(tbl.QualifiedName())))
		for _, c := range tbl.Columns {
			if opts.CompactColumns && !c.IsPK && !c.IsFK && !c.IsUnique {
				continue
			}
			var keys []string
			if c.IsPK {
				keys = append(keys, "PK")
			}
			if c.IsFK {
				keys = append(keys, "FK")
			}
			if c.IsUnique && !c.IsPK {
				keys = append(keys, "UK")
			}
			keyStr := ""
			if len(keys) > 0 {
				keyStr = " " + strings.Join(keys, ",")
			}
			cleanType := strings.ReplaceAll(c.DataType, " ", "_")
			sb.WriteString(fmt.Sprintf("        %s %s%s\n", cleanType, c.Name, keyStr))
		}
		sb.WriteString("    }\n")
	}

	return sb.String()
}
