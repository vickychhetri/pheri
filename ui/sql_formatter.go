package ui

import (
	"strings"
	"unicode"
)

type sqlTokKind int

const (
	sqlTokWord sqlTokKind = iota
	sqlTokNumber
	sqlTokString
	sqlTokBacktick
	sqlTokLineComment
	sqlTokBlockComment
	sqlTokPunct
	sqlTokOperator
)

type sqlToken struct {
	kind  sqlTokKind
	raw   string
	upper string
}

var coreSQLKeywords = map[string]bool{
	"SELECT": true, "FROM": true, "WHERE": true, "AND": true, "OR": true, "NOT": true,
	"IN": true, "EXISTS": true, "BETWEEN": true, "LIKE": true, "ILIKE": true, "RLIKE": true,
	"REGEXP": true, "IS": true, "NULL": true, "TRUE": true, "FALSE": true, "AS": true,
	"ON": true, "USING": true, "JOIN": true, "INNER": true, "LEFT": true, "RIGHT": true,
	"FULL": true, "OUTER": true, "CROSS": true, "NATURAL": true, "STRAIGHT_JOIN": true,
	"GROUP": true, "BY": true, "ORDER": true, "HAVING": true, "LIMIT": true, "OFFSET": true,
	"UNION": true, "ALL": true, "DISTINCT": true, "WITH": true, "RECURSIVE": true,
	"CASE": true, "WHEN": true, "THEN": true, "ELSE": true, "END": true, "CAST": true,
	"OVER": true, "PARTITION": true, "ASC": true, "DESC": true, "INSERT": true, "INTO": true,
	"VALUES": true, "UPDATE": true, "SET": true, "DELETE": true, "CREATE": true, "ALTER": true,
	"DROP": true, "TRUNCATE": true, "TABLE": true, "VIEW": true, "DATABASE": true, "SCHEMA": true,
	"PRIMARY": true, "FOREIGN": true, "REFERENCES": true, "CONSTRAINT": true, "UNIQUE": true,
	"CHECK": true, "DEFAULT": true, "AUTO_INCREMENT": true, "SHOW": true, "DESCRIBE": true,
	"EXPLAIN": true, "ANALYZE": true, "USE": true, "COMMIT": true, "ROLLBACK": true,
	"INTERSECT": true, "EXCEPT": true, "RETURNING": true, "IGNORE": true,
}

var ddlExtraKeywords = map[string]bool{
	"IF": true, "KEY": true, "INDEX": true, "COMMENT": true, "ENGINE": true,
	"CHARSET": true, "COLLATE": true, "TEMPORARY": true, "UNSIGNED": true, "ZEROFILL": true,
	"INT": true, "INTEGER": true, "TINYINT": true, "SMALLINT": true, "MEDIUMINT": true,
	"BIGINT": true, "DECIMAL": true, "NUMERIC": true, "FLOAT": true, "DOUBLE": true,
	"BIT": true, "DATE": true, "DATETIME": true, "TIMESTAMP": true, "TIME": true,
	"YEAR": true, "CHAR": true, "VARCHAR": true, "TEXT": true, "TINYTEXT": true,
	"MEDIUMTEXT": true, "LONGTEXT": true, "BLOB": true, "TINYBLOB": true,
	"MEDIUMBLOB": true, "LONGBLOB": true, "ENUM": true, "BOOLEAN": true, "BOOL": true,
	"JSON": true, "VARBINARY": true, "BINARY": true,
}

var builtinSQLFunctions = map[string]bool{
	"COUNT": true, "SUM": true, "AVG": true, "MIN": true, "MAX": true,
	"COALESCE": true, "IFNULL": true, "NULLIF": true, "IF": true,
	"CONCAT": true, "CONCAT_WS": true, "SUBSTRING": true, "SUBSTR": true,
	"TRIM": true, "LTRIM": true, "RTRIM": true, "LENGTH": true, "CHAR_LENGTH": true,
	"LOWER": true, "UPPER": true, "REPLACE": true, "ROUND": true, "FLOOR": true,
	"CEIL": true, "CEILING": true, "ABS": true, "MOD": true, "POWER": true, "SQRT": true,
	"NOW": true, "CURDATE": true, "CURTIME": true, "CURRENT_TIMESTAMP": true,
	"CURRENT_DATE": true, "CURRENT_TIME": true, "DATE_FORMAT": true, "DATEDIFF": true,
	"DATE_ADD": true, "DATE_SUB": true, "YEAR": true, "MONTH": true, "DAY": true,
	"HOUR": true, "MINUTE": true, "SECOND": true, "UNIX_TIMESTAMP": true, "FROM_UNIXTIME": true,
	"JSON_EXTRACT": true, "JSON_ARRAY": true, "JSON_OBJECT": true, "JSON_UNQUOTE": true,
	"JSON_CONTAINS": true, "GROUP_CONCAT": true, "ROW_NUMBER": true, "RANK": true,
	"DENSE_RANK": true, "LAG": true, "LEAD": true, "FIRST_VALUE": true, "LAST_VALUE": true,
	"NTILE": true, "UUID": true, "MD5": true, "SHA1": true, "SHA2": true,
}

func tokenizeSQL(input string) []sqlToken {
	var tokens []sqlToken
	n := len(input)
	i := 0

	for i < n {
		c := input[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}

		// Line comment (-- or #)
		if (c == '-' && i+1 < n && input[i+1] == '-') || c == '#' {
			start := i
			for i < n && input[i] != '\n' {
				i++
			}
			raw := strings.TrimRight(input[start:i], "\r")
			tokens = append(tokens, sqlToken{kind: sqlTokLineComment, raw: raw})
			continue
		}

		// Block comment /* ... */
		if c == '/' && i+1 < n && input[i+1] == '*' {
			start := i
			i += 2
			for i < n {
				if input[i] == '*' && i+1 < n && input[i+1] == '/' {
					i += 2
					break
				}
				i++
			}
			tokens = append(tokens, sqlToken{kind: sqlTokBlockComment, raw: input[start:i]})
			continue
		}

		// Quoted string ('...' or "...")
		if c == '\'' || c == '"' {
			quote := c
			start := i
			i++
			for i < n {
				if input[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if input[i] == quote {
					i++
					if i < n && input[i] == quote {
						i++
						continue
					}
					break
				}
				i++
			}
			tokens = append(tokens, sqlToken{kind: sqlTokString, raw: input[start:i]})
			continue
		}

		// Backtick identifier (`...`)
		if c == '`' {
			start := i
			i++
			for i < n {
				if input[i] == '`' {
					i++
					if i < n && input[i] == '`' {
						i++
						continue
					}
					break
				}
				i++
			}
			tokens = append(tokens, sqlToken{kind: sqlTokBacktick, raw: input[start:i]})
			continue
		}

		// PostgreSQL dollar-quoted string ($$...$$ or $tag$...$tag$)
		if tag, ok := matchDollarQuoteTag(input, i); ok {
			start := i
			i += len(tag)
			if endRel := strings.Index(input[i:], tag); endRel >= 0 {
				i += endRel + len(tag)
			} else {
				i = n
			}
			tokens = append(tokens, sqlToken{kind: sqlTokString, raw: input[start:i]})
			continue
		}

		// Punctuation
		if c == '(' || c == ')' || c == ',' || c == ';' || c == '.' {
			tokens = append(tokens, sqlToken{kind: sqlTokPunct, raw: input[i : i+1]})
			i++
			continue
		}

		// Three-char operators
		if i+2 < n && input[i:i+3] == "->>" {
			tokens = append(tokens, sqlToken{kind: sqlTokOperator, raw: "->>"})
			i += 3
			continue
		}
		// Two-char operators (including PostgreSQL :: cast and JSONB operators)
		if i+1 < n {
			two := input[i : i+2]
			if two == "::" || two == "<>" || two == "!=" || two == "<=" || two == ">=" || two == ":=" || two == "->" || two == "||" || two == "&&" || two == "<<" || two == ">>" || two == "@>" || two == "<@" || two == "?|" || two == "?&" {
				tokens = append(tokens, sqlToken{kind: sqlTokOperator, raw: two})
				i += 2
				continue
			}
		}

		// Single-char operators
		if strings.ContainsRune("=<>+-*/%&|^~!", rune(c)) {
			tokens = append(tokens, sqlToken{kind: sqlTokOperator, raw: input[i : i+1]})
			i++
			continue
		}

		// Numeric literal
		if unicode.IsDigit(rune(c)) {
			start := i
			for i < n && (unicode.IsDigit(rune(input[i])) || input[i] == '.' || input[i] == 'e' || input[i] == 'E' || input[i] == 'x' || input[i] == 'X' || (input[i] >= 'a' && input[i] <= 'f') || (input[i] >= 'A' && input[i] <= 'F')) {
				if (input[i] == 'e' || input[i] == 'E') && i+1 < n && (input[i+1] == '+' || input[i+1] == '-') {
					i += 2
					continue
				}
				i++
			}
			tokens = append(tokens, sqlToken{kind: sqlTokNumber, raw: input[start:i]})
			continue
		}

		// Word (keyword, function, or identifier)
		start := i
		for i < n {
			r := rune(input[i])
			if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$' || r == '@' {
				i++
			} else {
				break
			}
		}
		if i == start {
			// Any unexpected byte is preserved verbatim
			tokens = append(tokens, sqlToken{kind: sqlTokOperator, raw: input[i : i+1]})
			i++
			continue
		}
		raw := input[start:i]
		tokens = append(tokens, sqlToken{kind: sqlTokWord, raw: raw, upper: strings.ToUpper(raw)})
	}

	return tokens
}

func splitTokenStatements(tokens []sqlToken) [][]sqlToken {
	var stmts [][]sqlToken
	var cur []sqlToken
	depth := 0
	for _, tok := range tokens {
		cur = append(cur, tok)
		if tok.kind == sqlTokPunct {
			if tok.raw == "(" {
				depth++
			} else if tok.raw == ")" && depth > 0 {
				depth--
			} else if tok.raw == ";" && depth == 0 {
				stmts = append(stmts, cur)
				cur = nil
			}
		}
	}
	if len(cur) > 0 {
		stmts = append(stmts, cur)
	}
	return stmts
}

type parenKind int

const (
	parenInline parenKind = iota
	parenSubquery
	parenCreateTable
	parenBoolGroup
	parenValuesTuple
)

type parenFrame struct {
	kind       parenKind
	baseIndent int
	bodyIndent int
	savedFrame queryFrame
}

type queryFrame struct {
	baseIndent   int
	activeClause string
	inBetween    bool
	selectMulti  bool
	setMulti     bool
	valuesMulti  bool
	caseIndents  []int
}

type sqlFormatter struct {
	tokens        []sqlToken
	buf           strings.Builder
	atLineStart   bool
	pendingIndent int
	unaryPending  bool
	lastKind      sqlTokKind
	lastRaw       string
	lastUpper     string
	parenStack    []parenFrame
	cur           queryFrame
}

func formatSQLScript(rawSQL string) string {
	if strings.TrimSpace(rawSQL) == "" {
		return rawSQL
	}

	tokens := tokenizeSQL(rawSQL)
	if len(tokens) == 0 {
		return strings.TrimSpace(rawSQL)
	}

	stmts := splitTokenStatements(tokens)
	formatted := make([]string, 0, len(stmts))
	for _, stmt := range stmts {
		f := &sqlFormatter{
			tokens:      stmt,
			atLineStart: true,
			cur:         queryFrame{baseIndent: 0},
		}
		if s := strings.TrimSpace(f.format()); s != "" {
			formatted = append(formatted, s)
		}
	}
	return strings.Join(formatted, "\n\n")
}

func (f *sqlFormatter) writeIndent(level int) {
	for i := 0; i < level; i++ {
		f.buf.WriteString("  ")
	}
}

func (f *sqlFormatter) ensureNewline(level int) {
	if !f.atLineStart {
		// Trim trailing spaces on current line before breaking
		s := f.buf.String()
		trimmed := strings.TrimRight(s, " ")
		if len(trimmed) != len(s) {
			f.buf.Reset()
			f.buf.WriteString(trimmed)
		}
		f.buf.WriteByte('\n')
		f.atLineStart = true
	}
	f.pendingIndent = level
}

func (f *sqlFormatter) writeSpaceIfNeeded() {
	if f.unaryPending {
		f.unaryPending = false
		return
	}
	if f.atLineStart || f.buf.Len() == 0 {
		return
	}
	s := f.buf.String()
	last := s[len(s)-1]
	if last == ' ' || last == '\n' || last == '(' || last == '.' {
		return
	}
	f.buf.WriteByte(' ')
}

func (f *sqlFormatter) emitRaw(text string, kind sqlTokKind, upper string) {
	if f.atLineStart {
		f.writeIndent(f.pendingIndent)
	}
	f.buf.WriteString(text)
	f.atLineStart = false
	f.lastKind = kind
	f.lastRaw = text
	f.lastUpper = upper
}

func (f *sqlFormatter) nextNonComment(start int) (int, bool) {
	for i := start; i < len(f.tokens); i++ {
		if f.tokens[i].kind != sqlTokLineComment && f.tokens[i].kind != sqlTokBlockComment {
			return i, true
		}
	}
	return -1, false
}

func (f *sqlFormatter) matchWords(idx int, words ...string) bool {
	if idx+len(words) > len(f.tokens) {
		return false
	}
	for k, w := range words {
		if f.tokens[idx+k].kind != sqlTokWord || f.tokens[idx+k].upper != w {
			return false
		}
	}
	return true
}

func (f *sqlFormatter) isDottedWord(idx int) bool {
	if idx > 0 && f.tokens[idx-1].kind == sqlTokPunct && f.tokens[idx-1].raw == "." {
		return true
	}
	if idx+1 < len(f.tokens) && f.tokens[idx+1].kind == sqlTokPunct && f.tokens[idx+1].raw == "." {
		return true
	}
	return false
}

func (f *sqlFormatter) isDDLContext() bool {
	return f.cur.activeClause == "CREATE" || f.cur.activeClause == "ALTER" ||
		(len(f.parenStack) > 0 && f.parenStack[len(f.parenStack)-1].kind == parenCreateTable)
}

func (f *sqlFormatter) normalizeWord(idx int) string {
	tok := f.tokens[idx]
	if f.isDottedWord(idx) {
		return tok.raw
	}
	if coreSQLKeywords[tok.upper] {
		return tok.upper
	}
	if idx+1 < len(f.tokens) && f.tokens[idx+1].kind == sqlTokPunct && f.tokens[idx+1].raw == "(" {
		if builtinSQLFunctions[tok.upper] {
			return tok.upper
		}
	}
	if f.isDDLContext() && ddlExtraKeywords[tok.upper] {
		return tok.upper
	}
	if (tok.upper == "AS" || f.lastUpper == "AS") && len(f.parenStack) > 0 && ddlExtraKeywords[tok.upper] {
		return tok.upper
	}
	if (tok.upper == "KEY" || tok.upper == "DUPLICATE" || tok.upper == "IF" || tok.upper == "TEMPORARY" || tok.upper == "FORMAT" || tok.upper == "VALUE") &&
		(f.matchWords(idx, "DUPLICATE", "KEY") || f.matchWords(idx, "KEY", "UPDATE") || f.matchWords(idx, "IF", "NOT", "EXISTS") || f.matchWords(idx, "IF", "EXISTS") || f.matchWords(idx, "TEMPORARY", "TABLE")) {
		return tok.upper
	}
	return tok.raw
}

func (f *sqlFormatter) isSubqueryParen(openIdx int) bool {
	nextIdx, ok := f.nextNonComment(openIdx + 1)
	if !ok {
		return false
	}
	nt := f.tokens[nextIdx]
	if nt.kind == sqlTokWord && (nt.upper == "SELECT" || nt.upper == "WITH") {
		return true
	}
	if nt.kind == sqlTokPunct && nt.raw == "(" {
		return f.isSubqueryParen(nextIdx)
	}
	return false
}

func (f *sqlFormatter) parenHasBoolOps(openIdx int) bool {
	depth := 0
	inBetween := false
	for i := openIdx; i < len(f.tokens); i++ {
		t := f.tokens[i]
		if t.kind == sqlTokPunct {
			if t.raw == "(" {
				depth++
			} else if t.raw == ")" {
				depth--
				if depth == 0 {
					return false
				}
			}
		} else if depth == 1 && t.kind == sqlTokWord {
			if t.upper == "BETWEEN" {
				inBetween = true
			} else if t.upper == "AND" {
				if inBetween {
					inBetween = false
				} else {
					return true
				}
			} else if t.upper == "OR" {
				return true
			}
		}
	}
	return false
}

func (f *sqlFormatter) clauseHasTopComma(startIdx int, stopWords ...string) bool {
	depth := 0
	for i := startIdx; i < len(f.tokens); i++ {
		t := f.tokens[i]
		if t.kind == sqlTokPunct {
			if t.raw == "(" {
				depth++
			} else if t.raw == ")" {
				if depth == 0 {
					return false
				}
				depth--
			} else if t.raw == ";" && depth == 0 {
				return false
			} else if t.raw == "," && depth == 0 {
				return true
			}
		} else if depth == 0 && t.kind == sqlTokWord && !f.isDottedWord(i) {
			for _, sw := range stopWords {
				if t.upper == sw {
					return false
				}
			}
		}
	}
	return false
}

func (f *sqlFormatter) valuesHasMultipleTuples(valuesIdx int) bool {
	depth := 0
	tupleCount := 0
	for i := valuesIdx + 1; i < len(f.tokens); i++ {
		t := f.tokens[i]
		if t.kind == sqlTokPunct {
			if t.raw == "(" {
				if depth == 0 {
					tupleCount++
					if tupleCount > 1 {
						return true
					}
				}
				depth++
			} else if t.raw == ")" {
				if depth == 0 {
					return false
				}
				depth--
			} else if t.raw == ";" && depth == 0 {
				return false
			}
		} else if depth == 0 && t.kind == sqlTokWord && (t.upper == "ON" || t.upper == "RETURNING") {
			return false
		}
	}
	return false
}

func (f *sqlFormatter) needsSpaceBeforeOpenParen(idx int) bool {
	if f.atLineStart || f.buf.Len() == 0 {
		return false
	}
	if f.lastKind == sqlTokPunct && (f.lastRaw == "(" || f.lastRaw == ".") {
		return false
	}
	if f.lastKind == sqlTokOperator {
		return true
	}
	if f.lastKind == sqlTokWord {
		if f.cur.activeClause == "INSERT" || f.cur.activeClause == "WITH" {
			return true
		}
		if f.lastUpper == "VALUES" && f.cur.activeClause != "VALUES" {
			return false
		}
		// Space before '(' after SQL keywords (IN (...), EXISTS (...), AS (...), ON (...), VALUES (...))
		// but NO space for function calls (COUNT(*), COALESCE(...), VARCHAR(255)).
		if coreSQLKeywords[f.lastUpper] && f.lastUpper != "CAST" && f.lastUpper != "IF" && f.lastUpper != "REPLACE" && f.lastUpper != "CHAR" && f.lastUpper != "LEFT" && f.lastUpper != "RIGHT" {
			return true
		}
		if f.lastUpper == "LEFT" || f.lastUpper == "RIGHT" {
			// LEFT(...) function vs JOIN
			return false
		}
		return false
	}
	return true
}

func (f *sqlFormatter) isUnaryOperator(idx int) bool {
	raw := f.tokens[idx].raw
	if raw != "-" && raw != "+" {
		return false
	}
	if idx == 0 {
		return true
	}
	prev := f.tokens[idx-1]
	if prev.kind == sqlTokOperator {
		return true
	}
	if prev.kind == sqlTokPunct && (prev.raw == "(" || prev.raw == ",") {
		return true
	}
	if prev.kind == sqlTokWord && coreSQLKeywords[prev.upper] {
		return true
	}
	return false
}

func (f *sqlFormatter) currentClauseItemIndent() int {
	return f.cur.baseIndent + 1
}

func (f *sqlFormatter) matchJoinClause(idx int) (string, int, bool) {
	for _, j3 := range [][3]string{
		{"LEFT", "OUTER", "JOIN"},
		{"RIGHT", "OUTER", "JOIN"},
		{"FULL", "OUTER", "JOIN"},
	} {
		if f.matchWords(idx, j3[0], j3[1], j3[2]) {
			return j3[0] + " " + j3[1] + " " + j3[2], 3, true
		}
	}
	for _, j2 := range [][2]string{
		{"LEFT", "JOIN"},
		{"RIGHT", "JOIN"},
		{"INNER", "JOIN"},
		{"FULL", "JOIN"},
		{"CROSS", "JOIN"},
		{"NATURAL", "JOIN"},
	} {
		if f.matchWords(idx, j2[0], j2[1]) {
			return j2[0] + " " + j2[1], 2, true
		}
	}
	return "", 0, false
}

func (f *sqlFormatter) format() string {
	n := len(f.tokens)
	i := 0

	for i < n {
		tok := f.tokens[i]

		// 1. Comments
		if tok.kind == sqlTokLineComment {
			if !f.atLineStart {
				f.writeSpaceIfNeeded()
			} else if f.pendingIndent < f.cur.baseIndent {
				f.pendingIndent = f.cur.baseIndent
			}
			f.emitRaw(tok.raw, sqlTokLineComment, "")
			f.ensureNewline(f.cur.baseIndent)
			i++
			continue
		}
		if tok.kind == sqlTokBlockComment {
			if !f.atLineStart {
				f.writeSpaceIfNeeded()
			} else if f.pendingIndent < f.cur.baseIndent {
				f.pendingIndent = f.cur.baseIndent
			}
			f.emitRaw(tok.raw, sqlTokBlockComment, "")
			i++
			continue
		}

		// 2. Punctuation
		if tok.kind == sqlTokPunct {
			switch tok.raw {
			case ";":
				f.emitRaw(";", sqlTokPunct, "")
				i++
				continue
			case ".":
				f.emitRaw(".", sqlTokPunct, "")
				i++
				continue
			case ",":
				f.emitRaw(",", sqlTokPunct, "")
				if len(f.parenStack) > 0 {
					top := f.parenStack[len(f.parenStack)-1]
					switch top.kind {
					case parenCreateTable:
						f.ensureNewline(top.bodyIndent)
						i++
						continue
					case parenInline:
						// Keep inline inside function args / IN lists
						i++
						continue
					}
				}
				switch f.cur.activeClause {
				case "WITH":
					f.ensureNewline(f.cur.baseIndent + 1)
				case "SELECT":
					if f.cur.selectMulti {
						f.ensureNewline(f.cur.baseIndent + 1)
					}
				case "SET":
					if f.cur.setMulti {
						f.ensureNewline(f.cur.baseIndent + 1)
					}
				case "VALUES":
					if f.cur.valuesMulti {
						f.ensureNewline(f.cur.baseIndent + 1)
					}
				case "ON DUPLICATE KEY UPDATE":
					f.ensureNewline(f.cur.baseIndent + 1)
				}
				i++
				continue
			case "(":
				if f.isSubqueryParen(i) {
					if f.needsSpaceBeforeOpenParen(i) {
						f.writeSpaceIfNeeded()
					}
					f.emitRaw("(", sqlTokPunct, "")
					bodyIndent := f.cur.baseIndent + 1
					closeIndent := f.cur.baseIndent
					if f.cur.activeClause == "WITH" || (f.cur.activeClause == "SELECT" && f.cur.selectMulti) {
						bodyIndent = f.cur.baseIndent + 2
						closeIndent = f.cur.baseIndent + 1
					}
					f.parenStack = append(f.parenStack, parenFrame{
						kind:       parenSubquery,
						baseIndent: closeIndent,
						bodyIndent: bodyIndent,
						savedFrame: f.cur,
					})
					f.cur = queryFrame{baseIndent: bodyIndent}
					f.ensureNewline(bodyIndent)
					i++
					continue
				}
				if f.cur.activeClause == "CREATE" && len(f.parenStack) == 0 && f.lastUpper != "AS" {
					f.writeSpaceIfNeeded()
					f.emitRaw("(", sqlTokPunct, "")
					bodyIndent := f.cur.baseIndent + 1
					f.parenStack = append(f.parenStack, parenFrame{
						kind:       parenCreateTable,
						baseIndent: f.cur.baseIndent,
						bodyIndent: bodyIndent,
						savedFrame: f.cur,
					})
					f.ensureNewline(bodyIndent)
					i++
					continue
				}
				if (f.cur.activeClause == "WHERE" || f.cur.activeClause == "HAVING" || f.cur.activeClause == "ON") && f.parenHasBoolOps(i) {
					if f.needsSpaceBeforeOpenParen(i) {
						f.writeSpaceIfNeeded()
					}
					f.emitRaw("(", sqlTokPunct, "")
					bodyIndent := f.cur.baseIndent + 2
					closeIndent := f.cur.baseIndent + 1
					f.parenStack = append(f.parenStack, parenFrame{
						kind:       parenBoolGroup,
						baseIndent: closeIndent,
						bodyIndent: bodyIndent,
						savedFrame: f.cur,
					})
					f.cur.baseIndent = bodyIndent
					f.ensureNewline(bodyIndent)
					i++
					continue
				}

				if f.needsSpaceBeforeOpenParen(i) {
					f.writeSpaceIfNeeded()
				}
				f.emitRaw("(", sqlTokPunct, "")
				f.parenStack = append(f.parenStack, parenFrame{
					kind:       parenInline,
					baseIndent: f.cur.baseIndent,
					bodyIndent: f.cur.baseIndent,
					savedFrame: f.cur,
				})
				i++
				continue
			case ")":
				if len(f.parenStack) > 0 {
					top := f.parenStack[len(f.parenStack)-1]
					f.parenStack = f.parenStack[:len(f.parenStack)-1]
					switch top.kind {
					case parenSubquery, parenCreateTable, parenBoolGroup:
						f.cur = top.savedFrame
						f.ensureNewline(top.baseIndent)
					default:
						// Preserve active clause mutations? Keep parent frame's case/clause state intact
					}
				}
				f.emitRaw(")", sqlTokPunct, "")
				i++
				continue
			}
		}

		// 3. Operators
		if tok.kind == sqlTokOperator {
			if tok.raw == "::" {
				f.emitRaw("::", sqlTokOperator, "")
				f.unaryPending = true
				i++
				continue
			}
			if tok.raw == "*" && (f.lastRaw == "(" || f.lastRaw == ".") {
				f.emitRaw("*", sqlTokOperator, "")
				i++
				continue
			}
			if f.isUnaryOperator(i) {
				if !f.atLineStart {
					f.writeSpaceIfNeeded()
				}
				f.emitRaw(tok.raw, sqlTokOperator, "")
				f.unaryPending = true
				i++
				continue
			}
			if !f.atLineStart {
				f.writeSpaceIfNeeded()
			}
			f.emitRaw(tok.raw, sqlTokOperator, "")
			i++
			continue
		}

		// 4. Multi-word clauses (only when not dotted and at query clause level, i.e., not inside inline paren)
		inInlineParen := len(f.parenStack) > 0 && f.parenStack[len(f.parenStack)-1].kind == parenInline
		if tok.kind == sqlTokWord && !f.isDottedWord(i) && !inInlineParen {
			// 4-word clauses
			if f.matchWords(i, "ON", "DUPLICATE", "KEY", "UPDATE") {
				f.ensureNewline(f.cur.baseIndent)
				f.emitRaw("ON DUPLICATE KEY UPDATE", sqlTokWord, "UPDATE")
				f.cur.activeClause = "ON DUPLICATE KEY UPDATE"
				f.ensureNewline(f.cur.baseIndent + 1)
				i += 4
				continue
			}

			// 2-word and 3-word JOINs
			if joinClause, advance, ok := f.matchJoinClause(i); ok {
				f.ensureNewline(f.cur.baseIndent)
				f.emitRaw(joinClause, sqlTokWord, "JOIN")
				f.cur.activeClause = "JOIN"
				i += advance
				continue
			}

			// 2-word major clauses
			if f.matchWords(i, "GROUP", "BY") {
				f.ensureNewline(f.cur.baseIndent)
				f.emitRaw("GROUP BY", sqlTokWord, "BY")
				f.cur.activeClause = "GROUP BY"
				i += 2
				continue
			}
			if f.matchWords(i, "ORDER", "BY") {
				f.ensureNewline(f.cur.baseIndent)
				f.emitRaw("ORDER BY", sqlTokWord, "BY")
				f.cur.activeClause = "ORDER BY"
				i += 2
				continue
			}
			if f.matchWords(i, "UNION", "ALL") {
				f.ensureNewline(f.cur.baseIndent)
				f.emitRaw("UNION ALL", sqlTokWord, "ALL")
				f.ensureNewline(f.cur.baseIndent)
				f.cur.activeClause = ""
				i += 2
				continue
			}
			if f.matchWords(i, "INSERT", "INTO") {
				f.ensureNewline(f.cur.baseIndent)
				f.emitRaw("INSERT INTO", sqlTokWord, "INTO")
				f.cur.activeClause = "INSERT"
				i += 2
				continue
			}
			if f.matchWords(i, "DELETE", "FROM") {
				f.ensureNewline(f.cur.baseIndent)
				f.emitRaw("DELETE FROM", sqlTokWord, "FROM")
				f.cur.activeClause = "DELETE"
				i += 2
				continue
			}
			if f.matchWords(i, "CREATE", "TABLE") {
				f.ensureNewline(f.cur.baseIndent)
				f.emitRaw("CREATE TABLE", sqlTokWord, "TABLE")
				f.cur.activeClause = "CREATE"
				i += 2
				continue
			}
			if f.matchWords(i, "ALTER", "TABLE") {
				f.ensureNewline(f.cur.baseIndent)
				f.emitRaw("ALTER TABLE", sqlTokWord, "TABLE")
				f.cur.activeClause = "ALTER"
				i += 2
				continue
			}
			if f.matchWords(i, "WITH", "RECURSIVE") {
				f.ensureNewline(f.cur.baseIndent)
				f.emitRaw("WITH RECURSIVE", sqlTokWord, "RECURSIVE")
				f.cur.activeClause = "WITH"
				f.ensureNewline(f.cur.baseIndent + 1)
				i += 2
				continue
			}

			// Single-word major clauses & boolean operators
			switch tok.upper {
			case "WITH":
				if f.cur.activeClause == "" {
					f.ensureNewline(f.cur.baseIndent)
					f.emitRaw("WITH", sqlTokWord, "WITH")
					f.cur.activeClause = "WITH"
					f.ensureNewline(f.cur.baseIndent + 1)
					i++
					continue
				}
			case "SELECT":
				f.ensureNewline(f.cur.baseIndent)
				f.emitRaw("SELECT", sqlTokWord, "SELECT")
				f.cur.activeClause = "SELECT"
				f.cur.selectMulti = f.clauseHasTopComma(i+1, "FROM", "WHERE", "GROUP", "ORDER", "HAVING", "LIMIT", "UNION", "INTERSECT", "EXCEPT")
				if i+1 < n && f.tokens[i+1].kind == sqlTokWord && f.tokens[i+1].upper == "DISTINCT" {
					f.writeSpaceIfNeeded()
					f.emitRaw("DISTINCT", sqlTokWord, "DISTINCT")
					i++
				}
				if f.cur.selectMulti {
					f.ensureNewline(f.cur.baseIndent + 1)
				}
				i++
				continue
			case "FROM":
				if f.cur.activeClause != "DELETE" {
					f.ensureNewline(f.cur.baseIndent)
					f.emitRaw("FROM", sqlTokWord, "FROM")
					f.cur.activeClause = "FROM"
					i++
					continue
				}
			case "JOIN", "STRAIGHT_JOIN":
				f.ensureNewline(f.cur.baseIndent)
				f.emitRaw(tok.upper, sqlTokWord, tok.upper)
				f.cur.activeClause = "JOIN"
				i++
				continue
			case "ON":
				if f.cur.activeClause == "JOIN" || f.cur.activeClause == "FROM" {
					f.ensureNewline(f.cur.baseIndent + 1)
					f.emitRaw("ON", sqlTokWord, "ON")
					f.cur.activeClause = "ON"
					i++
					continue
				}
			case "USING":
				if f.cur.activeClause == "JOIN" {
					f.ensureNewline(f.cur.baseIndent + 1)
					f.emitRaw("USING", sqlTokWord, "USING")
					f.cur.activeClause = "ON"
					i++
					continue
				}
			case "WHERE":
				f.ensureNewline(f.cur.baseIndent)
				f.emitRaw("WHERE", sqlTokWord, "WHERE")
				f.cur.activeClause = "WHERE"
				f.cur.inBetween = false
				i++
				continue
			case "HAVING":
				f.ensureNewline(f.cur.baseIndent)
				f.emitRaw("HAVING", sqlTokWord, "HAVING")
				f.cur.activeClause = "HAVING"
				f.cur.inBetween = false
				i++
				continue
			case "LIMIT", "OFFSET":
				f.ensureNewline(f.cur.baseIndent)
				f.emitRaw(tok.upper, sqlTokWord, tok.upper)
				f.cur.activeClause = tok.upper
				i++
				continue
			case "UNION", "INTERSECT", "EXCEPT":
				f.ensureNewline(f.cur.baseIndent)
				f.emitRaw(tok.upper, sqlTokWord, tok.upper)
				f.ensureNewline(f.cur.baseIndent)
				f.cur.activeClause = ""
				i++
				continue
			case "UPDATE":
				if f.cur.activeClause == "" {
					f.ensureNewline(f.cur.baseIndent)
					f.emitRaw("UPDATE", sqlTokWord, "UPDATE")
					f.cur.activeClause = "UPDATE"
					i++
					continue
				}
			case "SET":
				f.ensureNewline(f.cur.baseIndent)
				f.emitRaw("SET", sqlTokWord, "SET")
				f.cur.activeClause = "SET"
				f.cur.setMulti = f.clauseHasTopComma(i+1, "WHERE", "ORDER", "LIMIT", "RETURNING")
				if f.cur.setMulti {
					f.ensureNewline(f.cur.baseIndent + 1)
				}
				i++
				continue
			case "VALUES":
				if f.cur.activeClause == "ON DUPLICATE KEY UPDATE" || (i+1 < n && f.tokens[i+1].kind == sqlTokPunct && f.tokens[i+1].raw == "(" && f.cur.activeClause != "INSERT") {
					if !f.atLineStart {
						f.writeSpaceIfNeeded()
					}
					f.emitRaw("VALUES", sqlTokWord, "VALUES")
					i++
					continue
				}
				f.ensureNewline(f.cur.baseIndent)
				f.emitRaw("VALUES", sqlTokWord, "VALUES")
				f.cur.activeClause = "VALUES"
				f.cur.valuesMulti = f.valuesHasMultipleTuples(i)
				if f.cur.valuesMulti {
					f.ensureNewline(f.cur.baseIndent + 1)
				}
				i++
				continue
			case "BETWEEN":
				f.cur.inBetween = true
			case "AND", "OR":
				if tok.upper == "AND" && f.cur.inBetween {
					f.cur.inBetween = false
				} else if (f.cur.activeClause == "WHERE" || f.cur.activeClause == "HAVING" || f.cur.activeClause == "ON") && len(f.cur.caseIndents) == 0 {
					indent := f.cur.baseIndent + 1
					if len(f.parenStack) > 0 && f.parenStack[len(f.parenStack)-1].kind == parenBoolGroup {
						indent = f.cur.baseIndent
					}
					f.ensureNewline(indent)
					f.emitRaw(tok.upper, sqlTokWord, tok.upper)
					i++
					continue
				}
			case "CASE":
				caseBase := f.cur.baseIndent
				if f.cur.activeClause == "SELECT" || f.cur.activeClause == "WHERE" || f.cur.activeClause == "HAVING" || f.cur.activeClause == "ON" || f.cur.activeClause == "SET" {
					caseBase = f.cur.baseIndent + 1
				}
				f.writeSpaceIfNeeded()
				f.emitRaw("CASE", sqlTokWord, "CASE")
				f.cur.caseIndents = append(f.cur.caseIndents, caseBase)
				i++
				continue
			case "WHEN", "ELSE":
				if len(f.cur.caseIndents) > 0 {
					caseBase := f.cur.caseIndents[len(f.cur.caseIndents)-1]
					f.ensureNewline(caseBase + 1)
					f.emitRaw(tok.upper, sqlTokWord, tok.upper)
					i++
					continue
				}
			case "END":
				if len(f.cur.caseIndents) > 0 {
					caseBase := f.cur.caseIndents[len(f.cur.caseIndents)-1]
					f.cur.caseIndents = f.cur.caseIndents[:len(f.cur.caseIndents)-1]
					f.ensureNewline(caseBase)
					f.emitRaw("END", sqlTokWord, "END")
					i++
					continue
				}
			}
		}

		// 5. Default token emission (words, numbers, strings, backticks)
		if !f.atLineStart {
			f.writeSpaceIfNeeded()
		}

		out := tok.raw
		upper := tok.upper
		if tok.kind == sqlTokWord {
			out = f.normalizeWord(i)
		}
		f.emitRaw(out, tok.kind, upper)
		i++
	}

	return f.buf.String()
}
