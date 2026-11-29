package tools

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/xuri/excelize/v2"
	_ "modernc.org/sqlite"
)

const (
	// MaxTableFileBytes is the hard per-file input cap (TAD §11.6).
	MaxTableFileBytes        int64 = 200 << 20
	DefaultTableRowLimit           = 100
	MaxTableRowLimit               = 1000
	tableSampleRows                = 5
	tableTypeInferenceRows         = 100
	tableInsertBatch               = 100
	DefaultTableQueryTimeout       = 5 * time.Second
)

// TableColumn is one inferred column of a loaded file.
type TableColumn struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// TableSchema is what a user sees before writing any SQL.
type TableSchema struct {
	Table    string           `json:"table"`
	Columns  []TableColumn    `json:"columns"`
	RowCount int              `json:"rowCount"`
	Sample   []map[string]any `json:"sample,omitempty"`
}

type TableQueryOptions struct {
	Limit  int
	Offset int
}

// TableQueryResult carries one bounded page plus the unpaged total.
type TableQueryResult struct {
	Columns   []string         `json:"columns,omitempty"`
	Rows      []map[string]any `json:"rows,omitempty"`
	Total     int              `json:"total,omitempty"`
	Limit     int              `json:"limit,omitempty"`
	Offset    int              `json:"offset,omitempty"`
	Truncated bool             `json:"truncated,omitempty"`
}

// TableStore owns one in-memory SQLite database per run. Databases are created
// lazily and discarded with Close when the run ends; no file is ever opened for
// writing.
type TableStore struct {
	mu           sync.Mutex
	dbs          map[string]*sql.DB
	MaxFileBytes int64
	QueryTimeout time.Duration
}

func NewTableStore() *TableStore {
	return &TableStore{
		dbs:          make(map[string]*sql.DB),
		MaxFileBytes: MaxTableFileBytes,
		QueryTimeout: DefaultTableQueryTimeout,
	}
}

// Close discards the run's in-memory database. It is safe to call more than once.
func (s *TableStore) Close(runID string) {
	s.mu.Lock()
	db := s.dbs[runID]
	delete(s.dbs, runID)
	s.mu.Unlock()
	if db != nil {
		_ = db.Close()
	}
}

func (s *TableStore) dbFor(runID string) (*sql.DB, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if db := s.dbs[runID]; db != nil {
		return db, nil
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // modernc :memory: databases live on one connection.
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	s.dbs[runID] = db
	return db, nil
}

// Load reads an attached tabular file into the run's database and returns the
// schema of its first table. XLSX workbooks hold one table per sheet, so use
// LoadAll when every sheet matters.
func (s *TableStore) Load(ctx context.Context, runID, path string) (TableSchema, error) {
	schemas, err := s.LoadAll(ctx, runID, path)
	if err != nil {
		return TableSchema{}, err
	}
	if len(schemas) == 0 {
		return TableSchema{}, fmt.Errorf("file %q has no columns", filepath.Base(path))
	}
	return schemas[0], nil
}

// LoadAll reads an attached file into the run's database. CSV, TSV and JSON
// contribute one table; each non-empty XLSX sheet contributes its own table
// named from the sheet. The database is per run and never touches the source.
func (s *TableStore) LoadAll(ctx context.Context, runID, path string) ([]TableSchema, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	limit := s.MaxFileBytes
	if limit <= 0 {
		limit = MaxTableFileBytes
	}
	if info.Size() > limit {
		return nil, errors.New("file exceeds the 200 MB limit for tabular data")
	}

	var sources []tableSource
	if strings.EqualFold(filepath.Ext(path), ".xlsx") {
		sources, err = readXLSX(path)
	} else {
		var file *os.File
		file, err = os.Open(path)
		if err == nil {
			defer file.Close()
			sources, err = readTable(path, io.LimitReader(file, limit+1))
		}
	}
	if err != nil {
		return nil, err
	}
	if len(sources) == 0 {
		return nil, fmt.Errorf("file %q has no tabular data", filepath.Base(path))
	}

	db, err := s.dbFor(runID)
	if err != nil {
		return nil, err
	}
	schemas := make([]TableSchema, 0, len(sources))
	for _, source := range sources {
		if len(source.Columns) == 0 {
			continue
		}
		schema, err := writeTable(ctx, db, source)
		if err != nil {
			return nil, err
		}
		schemas = append(schemas, schema)
	}
	if len(schemas) == 0 {
		return nil, fmt.Errorf("file %q has no columns", filepath.Base(path))
	}
	return schemas, nil
}

// tableSource is one file or one workbook sheet, ready to be written as a
// single SQLite table.
type tableSource struct {
	Name    string
	Columns []string
	Records [][]any
}

// readTable chooses a loader by extension in one place, so the tool and the
// query path do not change when a format is added.
func readTable(path string, reader io.Reader) ([]tableSource, error) {
	switch ext := strings.ToLower(filepath.Ext(path)); ext {
	case ".csv", ".tsv":
		comma := ','
		if ext == ".tsv" {
			comma = '\t'
		}
		columns, records, err := readDelimited(reader, comma)
		if err != nil {
			return nil, err
		}
		return []tableSource{{Name: tableStem(path), Columns: columns, Records: records}}, nil
	case ".json":
		columns, records, err := readJSON(reader)
		if err != nil {
			return nil, err
		}
		return []tableSource{{Name: tableStem(path), Columns: columns, Records: records}}, nil
	default:
		return nil, fmt.Errorf("unsupported tabular file type %q; CSV, TSV, JSON and XLSX are supported", ext)
	}
}

// readXLSX streams every sheet of a workbook. Leading blank rows are skipped
// before the header is detected; blank trailing rows are not stored. A sheet
// without any header is omitted, so it never becomes a queryable table.
func readXLSX(path string) ([]tableSource, error) {
	book, err := excelize.OpenFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot open workbook: %w", err)
	}
	defer book.Close()

	sources := make([]tableSource, 0, len(book.GetSheetList()))
	for _, sheet := range book.GetSheetList() {
		rows, err := book.Rows(sheet)
		if err != nil {
			return nil, err
		}
		var columns []string
		var records [][]any
		for rows.Next() {
			cells, err := rows.Columns()
			if err != nil {
				_ = rows.Close()
				return nil, err
			}
			cells = trimTrailingEmpty(cells)
			if columns == nil {
				if allEmpty(cells) {
					continue // title or blank rows above the header
				}
				columns = normalizeColumns(cells)
				continue
			}
			if allEmpty(cells) {
				continue
			}
			row := make([]any, len(columns))
			for i := range columns {
				if i < len(cells) && strings.TrimSpace(cells[i]) != "" {
					row[i] = strings.TrimSpace(cells[i])
				}
			}
			records = append(records, row)
		}
		rowErr := rows.Error()
		closeErr := rows.Close()
		if rowErr == nil {
			rowErr = closeErr
		}
		if rowErr != nil {
			return nil, rowErr
		}
		if len(columns) > 0 {
			sources = append(sources, tableSource{Name: sheet, Columns: columns, Records: records})
		}
	}
	return sources, nil
}

func trimTrailingEmpty(cells []string) []string {
	end := len(cells)
	for end > 0 && strings.TrimSpace(cells[end-1]) == "" {
		end--
	}
	return cells[:end]
}

func allEmpty(cells []string) bool {
	for _, cell := range cells {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}

func insertPlaceholders(rows, columns int) string {
	row := "(" + strings.TrimSuffix(strings.Repeat("?,", columns), ",") + ")"
	return strings.TrimSuffix(strings.Repeat(row+",", rows), ",")
}

func execBatch(ctx context.Context, stmt *sql.Stmt, values []any) error {
	if _, err := stmt.ExecContext(ctx, values...); err != nil {
		return err
	}
	return ctx.Err()
}

// writeTable creates one inferred-schema table and inserts its bounded rows.
func writeTable(ctx context.Context, db *sql.DB, source tableSource) (TableSchema, error) {
	table := uniqueTableName(db, source.Name)
	types := inferTypes(source.Columns, source.Records)
	defs := make([]string, len(source.Columns))
	for i, column := range source.Columns {
		defs[i] = fmt.Sprintf("%s %s", quoteIdent(column), types[i])
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return TableSchema{}, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("CREATE TABLE %s (%s)", quoteIdent(table), strings.Join(defs, ", "))); err != nil {
		return TableSchema{}, err
	}
	// Batched inserts keep a large workbook inside the tool timeout.
	stmt, err := tx.PrepareContext(ctx, fmt.Sprintf("INSERT INTO %s VALUES %s",
		quoteIdent(table), insertPlaceholders(tableInsertBatch, len(source.Columns))))
	if err != nil {
		return TableSchema{}, err
	}
	defer stmt.Close()
	values := make([]any, 0, tableInsertBatch*len(source.Columns))
	for _, row := range source.Records {
		for i := range source.Columns {
			values = append(values, convertValue(row[i], types[i]))
		}
		if len(values) == cap(values) {
			if err := execBatch(ctx, stmt, values); err != nil {
				return TableSchema{}, err
			}
			values = values[:0]
		}
	}
	if len(values) > 0 {
		partial, err := tx.PrepareContext(ctx, fmt.Sprintf("INSERT INTO %s VALUES %s",
			quoteIdent(table), insertPlaceholders(len(values)/len(source.Columns), len(source.Columns))))
		if err != nil {
			return TableSchema{}, err
		}
		defer partial.Close()
		if err := execBatch(ctx, partial, values); err != nil {
			return TableSchema{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return TableSchema{}, err
	}
	committed = true
	return TableSchema{
		Table:    table,
		Columns:  columnList(source.Columns, types),
		RowCount: len(source.Records),
		Sample:   sampleRows(source.Columns, source.Records, types),
	}, nil
}

func readDelimited(reader io.Reader, comma rune) ([]string, [][]any, error) {
	decoder := csv.NewReader(reader)
	decoder.Comma = comma
	decoder.FieldsPerRecord = -1
	header, err := decoder.Read()
	if err != nil {
		return nil, nil, fmt.Errorf("cannot read table header: %w", err)
	}
	columns := normalizeColumns(header)
	var records [][]any
	for {
		record, err := decoder.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		row := make([]any, len(columns))
		for i := range columns {
			if i < len(record) {
				row[i] = strings.TrimSpace(record[i])
			} else {
				row[i] = ""
			}
		}
		records = append(records, row)
	}
	return columns, records, nil
}

func readJSON(reader io.Reader) ([]string, [][]any, error) {
	var objects []json.RawMessage
	if err := json.NewDecoder(reader).Decode(&objects); err != nil {
		return nil, nil, fmt.Errorf("expected a JSON array: %w", err)
	}
	keys := make(map[string]bool)
	for _, raw := range objects {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(raw, &object); err != nil {
			return nil, nil, errors.New("expected a JSON array of objects")
		}
		for key := range object {
			keys[key] = true
		}
	}
	names := make([]string, 0, len(keys))
	for key := range keys {
		names = append(names, key)
	}
	sort.Strings(names)
	columns := normalizeColumns(names)
	records := make([][]any, 0, len(objects))
	for _, raw := range objects {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(raw, &object); err != nil {
			return nil, nil, errors.New("expected a JSON array of objects")
		}
		row := make([]any, len(columns))
		for i, column := range columns {
			value, ok := object[column]
			if !ok || string(value) == "null" {
				continue
			}
			var decoded any
			if err := json.Unmarshal(value, &decoded); err != nil {
				row[i] = string(value)
				continue
			}
			switch typed := decoded.(type) {
			case string:
				row[i] = typed
			case float64:
				row[i] = typed
			case bool:
				row[i] = strconv.FormatBool(typed)
			default:
				rawValue, _ := json.Marshal(typed)
				row[i] = string(rawValue)
			}
		}
		records = append(records, row)
	}
	return columns, records, nil
}

func normalizeColumns(raw []string) []string {
	columns := make([]string, len(raw))
	seen := make(map[string]bool, len(raw))
	for i, value := range raw {
		name := strings.TrimSpace(value)
		if name == "" {
			name = fmt.Sprintf("column_%d", i+1)
		}
		base := name
		for suffix := 2; seen[name]; suffix++ {
			name = fmt.Sprintf("%s_%d", base, suffix)
		}
		seen[name] = true
		columns[i] = name
	}
	return columns
}

func inferTypes(columns []string, records [][]any) []string {
	types := make([]string, len(columns))
	for i := range columns {
		integer, real, seen := true, true, false
		for row := 0; row < len(records) && row < tableTypeInferenceRows; row++ {
			value := records[row][i]
			if value == nil || value == "" {
				continue
			}
			seen = true
			switch typed := value.(type) {
			case int64:
				// Fits both affinities.
			case float64:
				integer = integer && typed == math.Trunc(typed)
			case string:
				text := strings.TrimSpace(typed)
				if _, err := strconv.ParseInt(text, 10, 64); err == nil {
					// Fits both affinities.
				} else if _, err := strconv.ParseFloat(text, 64); err == nil {
					integer = false
				} else {
					integer, real = false, false
				}
			default:
				integer, real = false, false
			}
		}
		switch {
		case seen && integer:
			types[i] = "INTEGER"
		case seen && real:
			types[i] = "REAL"
		default:
			types[i] = "TEXT"
		}
	}
	return types
}

func convertValue(value any, typ string) any {
	if value == nil {
		return nil
	}
	switch typ {
	case "INTEGER":
		switch typed := value.(type) {
		case string:
			if number, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64); err == nil {
				return number
			}
		case float64:
			if typed == math.Trunc(typed) {
				return int64(typed)
			}
		}
	case "REAL":
		if text, ok := value.(string); ok {
			if number, err := strconv.ParseFloat(strings.TrimSpace(text), 64); err == nil {
				return number
			}
		}
	case "TEXT":
		switch typed := value.(type) {
		case float64:
			return strconv.FormatFloat(typed, 'g', -1, 64)
		case bool:
			return strconv.FormatBool(typed)
		}
	}
	return value
}

func columnList(columns []string, types []string) []TableColumn {
	out := make([]TableColumn, len(columns))
	for i, column := range columns {
		out[i] = TableColumn{Name: column, Type: types[i]}
	}
	return out
}

func sampleRows(columns []string, records [][]any, types []string) []map[string]any {
	out := make([]map[string]any, 0, tableSampleRows)
	for i, record := range records {
		if i >= tableSampleRows {
			break
		}
		row := make(map[string]any, len(columns))
		for j, column := range columns {
			row[column] = convertValue(record[j], types[j])
		}
		out = append(out, row)
	}
	return out
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// tableStem is the default table name for single-table files.
func tableStem(path string) string {
	return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
}

// uniqueTableName sanitizes a file stem or sheet name into a SQL identifier
// and disambiguates it against tables already in the run's database.
func uniqueTableName(db *sql.DB, stem string) string {
	var clean strings.Builder
	for _, r := range stem {
		switch {
		case r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			clean.WriteRune(r)
		default:
			clean.WriteByte('_')
		}
	}
	name := clean.String()
	if name == "" || (name[0] >= '0' && name[0] <= '9') {
		name = "data_" + name
	}
	stem = name
	for suffix := 2; ; suffix++ {
		var found int
		err := db.QueryRow("SELECT 1 FROM sqlite_master WHERE type='table' AND name=?", name).Scan(&found)
		if errors.Is(err, sql.ErrNoRows) || err != nil {
			return name
		}
		name = fmt.Sprintf("%s_%d", stem, suffix)
	}
}

// Query executes exactly one SELECT against the run's database, wrapped so the
// unpaged total and the page share one deterministic statement.
func (s *TableStore) Query(ctx context.Context, runID, sqlText string, opts TableQueryOptions) (TableQueryResult, error) {
	query, err := validateReadOnlyQuery(sqlText)
	if err != nil {
		return TableQueryResult{}, err
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = DefaultTableRowLimit
	}
	if limit > MaxTableRowLimit {
		limit = MaxTableRowLimit
	}
	offset := opts.Offset
	if offset < 0 {
		offset = 0
	}
	db, err := s.dbFor(runID)
	if err != nil {
		return TableQueryResult{}, err
	}
	timeout := s.QueryTimeout
	if timeout <= 0 {
		timeout = DefaultTableQueryTimeout
	}
	queryCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var total int
	if err := db.QueryRowContext(queryCtx, "SELECT COUNT(*) FROM ("+query+")").Scan(&total); err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(queryCtx.Err(), context.DeadlineExceeded) {
			return TableQueryResult{}, fmt.Errorf("query timed out after %s", timeout)
		}
		return TableQueryResult{}, err
	}
	rows, err := db.QueryContext(queryCtx, "SELECT * FROM ("+query+") LIMIT ? OFFSET ?", limit, offset)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return TableQueryResult{}, fmt.Errorf("query timed out after %s", timeout)
		}
		return TableQueryResult{}, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return TableQueryResult{}, err
	}
	result := TableQueryResult{
		Columns: columns, Rows: []map[string]any{},
		Total: total, Limit: limit, Offset: offset,
	}
	for rows.Next() {
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			return TableQueryResult{}, err
		}
		row := make(map[string]any, len(columns))
		for i, column := range columns {
			row[column] = queryValue(values[i])
		}
		result.Rows = append(result.Rows, row)
	}
	if err := rows.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(queryCtx.Err(), context.DeadlineExceeded) {
			return TableQueryResult{}, fmt.Errorf("query timed out after %s", timeout)
		}
		return TableQueryResult{}, err
	}
	result.Truncated = offset+len(result.Rows) < total
	return result, nil
}

func queryValue(value any) any {
	if raw, ok := value.([]byte); ok {
		return string(raw)
	}
	return value
}

var forbiddenQueryWords = map[string]bool{
	"INSERT": true, "UPDATE": true, "DELETE": true, "DROP": true,
	"CREATE": true, "ALTER": true, "REPLACE": true, "TRIGGER": true,
	"ATTACH": true, "DETACH": true, "PRAGMA": true, "VACUUM": true,
	"BEGIN": true, "COMMIT": true, "ROLLBACK": true, "SAVEPOINT": true,
	"RELEASE": true,
}

func validateReadOnlyQuery(text string) (string, error) {
	query := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(text), ";"))
	if query == "" {
		return "", errors.New("sql is required")
	}
	prefix := strings.ToUpper(query)
	if !strings.HasPrefix(prefix, "SELECT") && !strings.HasPrefix(prefix, "WITH") {
		return "", errors.New("query_table accepts only one read-only SELECT")
	}
	for _, token := range queryTokens(query) {
		if token == ";" {
			return "", errors.New("query_table accepts exactly one SELECT statement")
		}
		if forbiddenQueryWords[strings.ToUpper(token)] {
			return "", fmt.Errorf("%s is not allowed in query_table", token)
		}
	}
	return query, nil
}

// queryTokens ignores quoted literals, identifiers and comments so a word like
// "DROP" inside a text value cannot trigger a false refusal (or be smuggled
// past the guard by quoting a real keyword).
func queryTokens(text string) []string {
	runes := []rune(text)
	var tokens []string
	for i := 0; i < len(runes); {
		r := runes[i]
		switch {
		case unicode.IsSpace(r):
			i++
		case r == ';':
			tokens = append(tokens, ";")
			i++
		case r == '-' && i+1 < len(runes) && runes[i+1] == '-':
			for i < len(runes) && runes[i] != '\n' {
				i++
			}
		case r == '/' && i+1 < len(runes) && runes[i+1] == '*':
			i += 2
			for i+1 < len(runes) && !(runes[i] == '*' && runes[i+1] == '/') {
				i++
			}
			i += 2
		case r == '\'' || r == '"' || r == '`':
			quote := r
			i++
			for i < len(runes) {
				if runes[i] == quote {
					if i+1 < len(runes) && runes[i+1] == quote {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
		case r == '[':
			i++
			for i < len(runes) && runes[i] != ']' {
				i++
			}
			if i < len(runes) {
				i++
			}
		case unicode.IsLetter(r) || r == '_':
			start := i
			for i < len(runes) && (unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i]) || runes[i] == '_') {
				i++
			}
			tokens = append(tokens, string(runes[start:i]))
		default:
			i++
		}
	}
	return tokens
}

// queryTableTool is the only tool that reads tabular attachments. It is
// discovery-only: its schema never enters the frozen provider tool list.
type queryTableTool struct{ store *TableStore }

func (queryTableTool) Spec() Spec {
	return Spec{
		Name: "query_table",
		Description: "Load an attached CSV, TSV, JSON or XLSX file into this run's in-memory tables, then answer with one read-only SELECT. " +
			"Each XLSX sheet becomes a table named from the sheet. Without sql it returns schema, row count and a small sample.",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{` +
			`"path":{"type":"string"},"sql":{"type":"string"},` +
			`"limit":{"type":"integer","minimum":1,"maximum":1000},"offset":{"type":"integer","minimum":0}}}`),
		Risk: RiskReadOnly, Timeout: 15 * time.Second, MaxOutputBytes: 8192,
	}
}

func (t queryTableTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Path   string `json:"path"`
		SQL    string `json:"sql"`
		Limit  int    `json:"limit"`
		Offset int    `json:"offset"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	path, query := strings.TrimSpace(in.Path), strings.TrimSpace(in.SQL)
	if path == "" && query == "" {
		return "", errors.New("provide a path to load or sql to query")
	}
	store := t.store
	if store == nil {
		store = NewTableStore()
	}
	var runID string
	var roots, attached []string
	if scope, ok := ScopeFrom(ctx); ok {
		runID, roots, attached = scope.RunID, scope.Roots, scope.Attached
	}
	result := queryTableResult{}
	if path != "" {
		resolver := fileTool{roots: roots, attached: attached}
		resolved, err := resolver.resolve(roots, attached, path)
		if err != nil {
			return "", err
		}
		schemas, err := store.LoadAll(ctx, runID, resolved)
		if err != nil {
			return "", err
		}
		result.Path, result.Schemas = path, schemas
		result.Schema = &schemas[0]
	}
	if query != "" {
		out, err := store.Query(ctx, runID, query, TableQueryOptions{Limit: in.Limit, Offset: in.Offset})
		if err != nil {
			return "", err
		}
		result.SQL, result.Columns = query, out.Columns
		result.Rows, result.Total = out.Rows, out.Total
		result.Limit, result.Offset = out.Limit, out.Offset
		result.Truncated = out.Truncated
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

type queryTableResult struct {
	Path      string           `json:"path,omitempty"`
	Schema    *TableSchema     `json:"schema,omitempty"`
	Schemas   []TableSchema    `json:"schemas,omitempty"`
	SQL       string           `json:"sql,omitempty"`
	Columns   []string         `json:"columns,omitempty"`
	Rows      []map[string]any `json:"rows,omitempty"`
	Total     int              `json:"total,omitempty"`
	Limit     int              `json:"limit,omitempty"`
	Offset    int              `json:"offset,omitempty"`
	Truncated bool             `json:"truncated,omitempty"`
}

// RegisterQueryTable adds query_table as an executable discovery-only tool.
// The provider tool list stays frozen (ADR-0003, ADR-0001).
func RegisterQueryTable(registry *Registry, store *TableStore) {
	if store == nil {
		store = NewTableStore()
	}
	registry.RegisterDiscovery(queryTableTool{store: store})
}
