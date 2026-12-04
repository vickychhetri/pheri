# PHERI-23: Terminal ASCII / Unicode ER Relationship Diagram

- **Task Code**: `PHERI-23`
- **Feature Name**: Terminal ASCII / Unicode ER Relationship Diagram
- **Category**: Diagnostics
- **Priority**: `P2 - Medium`
- **Status**: `Completed`
- **Target Files**: `ui/er_diagram.go`, `ui/provider.go`, `ui/tools.go`, `ui/footer.go`, `ui/input_capture.go`, `ui/help.go`, `ui/er_diagram_test.go`
- **GitHub Issue**: [#38](https://github.com/vickychhetri/pheri/issues/38)

---

## 1. Reason of Adding

Users exploring an unfamiliar MySQL or PostgreSQL database in Pheri previously had to inspect individual table `SHOW CREATE TABLE` / DDL panes one by one to reconstruct how tables relate through foreign keys.

### Operational Improvements:
1. **Cross-Dialect ER Extraction**: Inspects base tables, columns, primary/unique key indexes, and foreign-key constraints across both **MySQL** (`INFORMATION_SCHEMA`) and **PostgreSQL** (`pg_catalog` with active schema filter support).
2. **Cardinality Inference (`1:1` vs `N:1`)**: Distinguishes unique single-column foreign keys (`1:1`) from non-unique or composite foreign keys (`N:1` / `1:N`) without misclassifying composite keys.
3. **Interactive Terminal Canvas**: Renders scrollable Unicode (`┌─┐`, `──[1]─────<[N]──`) or ASCII (`+--+`, `--[1]-----<[N]--`) entity boxes, full vs key-only views, orphan toggling, table/column filtering, neighborhood focus (`:er <table>` or `f`), plain-text copy (`c`), and Mermaid `erDiagram` clipboard export (`m`).

---

## 2. Technical Architecture & Implementation Details

### 1. Dialect-Aware Graph Extraction (`ui/provider.go`)
- `fetchERGraphData(ctx, db, dbName, schemaFilter)` branches on `activeEngine()`:
  - **PostgreSQL**: Queries `pg_catalog.pg_class` (`relkind IN ('r', 'p')`), `pg_attribute`, single-column PK/unique index sets via `JOIN LATERAL unnest(i.indkey)`, and `pg_constraint` (`contype = 'f'`) with `ON DELETE` / `ON UPDATE` action decoding via `decodePGFKAction`.
  - **MySQL**: Queries `INFORMATION_SCHEMA.COLUMNS` joined with `INFORMATION_SCHEMA.TABLES` (`TABLE_TYPE = 'BASE TABLE'`), `INFORMATION_SCHEMA.STATISTICS` (`NON_UNIQUE = 0` single-column unique keys), and `INFORMATION_SCHEMA.KEY_COLUMN_USAGE` (preserving cross-schema `REFERENCED_TABLE_SCHEMA`).

### 2. Graph Builder & Pure Renderers (`ui/er_diagram.go`)
- `buildERGraph`: Normalizes columns, deduplicates constraint edges, detects composite constraints so multi-column FKs remain `N:1`, attaches inbound/outbound edges per `ERTable`, and orders connected tables by degree descending before standalone tables.
- `RenderERDiagram`: Renders the topology connector map plus aligned Unicode or ASCII entity boxes, column badges (`[PK  ]`, `[FK  ]`, `[PKFK]`, `[UK  ]`), inbound back-references, and optional `tview.Escape`-protected dynamic color tags (`Colorize: true`) vs clean clipboard text (`Colorize: false`).
- `RenderERMermaid`: Exports the currently filtered graph as Mermaid `erDiagram` markdown with `||--||` (`1:1`) and `||--o{` (`N:1`) relationships and entity attribute blocks.

### 3. Modal & Keybinding Wiring (`ui/tools.go`, `ui/footer.go`, `ui/input_capture.go`, `ui/help.go`)
- `showERDiagramModal(app, db, dbName, focusTable)` runs `fetchERGraphData` asynchronously with a 5-second timeout and updates the view via `app.QueueUpdateDraw`.
- Commands: `:er`, `:diagram`, `:erd` (with optional `<table>` focus argument) in `ui/footer.go`.
- Shortcut: `Ctrl+D` (outside text input controls) in `ui/input_capture.go`.
- Modal keys: `u` Unicode/ASCII, `v` All/Key columns, `o` Show/Hide orphans, `f` Toggle focus neighborhood, `/` Filter input overlay, `c` Copy plain ER diagram, `m` Copy Mermaid `erDiagram`, `r` Refresh, `Esc`/`q`/`Enter` Close.

---

## 3. Verification & Automated Testing

### Unit Tests Added (`ui/er_diagram_test.go`):
- `TestFetchERGraphData_MySQL`: Verifies MySQL catalog queries, `1:1` vs `N:1` inference, composite FK guard, and cross-database qualification.
- `TestFetchERGraphData_Postgres`: Verifies PostgreSQL `pg_catalog` schema-filtered extraction and `ON DELETE`/`ON UPDATE` action decoding.
- `TestFetchERGraphData_ErrorsAndNil`: Verifies nil-DB guard and catalog error propagation.
- `TestRenderERDiagram_ModesAndFilters`: Verifies Unicode/ASCII glyphs, compact key-only mode, orphan hiding, neighborhood focus, filter text matching, self-referencing cycles, empty/no-FK states, and `tview.Escape` badge safety when colorized.
- `TestRenderERMermaid`: Verifies Mermaid `erDiagram` cardinality syntax, identifier sanitization, and compact column filtering.
- `TestShowERDiagramModalAndCommands`: Verifies nil-DB footer guards and `:er` / `:diagram` / `:erd orders` command routing.
