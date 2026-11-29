package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func tableFixture(t *testing.T, name, content string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, path
}

func callQueryTable(t *testing.T, store *TableStore, runID, path, sql string, limit, offset int) (queryTableResult, error) {
	t.Helper()
	args, err := json.Marshal(map[string]any{
		"path": path, "sql": sql, "limit": limit, "offset": offset,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithScope(context.Background(), Scope{
		Roots: []string{filepath.Dir(path)}, Attached: []string{path},
		RunID: runID, Mode: "analis-data",
	})
	out, err := (queryTableTool{store: store}).Execute(ctx, args)
	if err != nil {
		return queryTableResult{}, err
	}
	var got queryTableResult
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("query_table returned invalid JSON %q: %v", out, err)
	}
	return got, nil
}

// A user attaches a CSV and asks what is in it before writing any SQL.
func TestQueryTableReturnsSchemaRowCountAndSample(t *testing.T) {
	_, path := tableFixture(t, "sales.csv", "month,total,active\nJan,120,true\nFeb,300,false\nMar,75,true\n")
	got, err := callQueryTable(t, NewTableStore(), "run-1", path, "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.Schema == nil {
		t.Fatalf("no schema in result: %+v", got)
	}
	if got.Schema.Table != "sales" {
		t.Errorf("table = %q, want sales", got.Schema.Table)
	}
	if got.Schema.RowCount != 3 {
		t.Errorf("rowCount = %d, want 3", got.Schema.RowCount)
	}
	wantTypes := map[string]string{"month": "TEXT", "total": "INTEGER", "active": "TEXT"}
	if len(got.Schema.Columns) != len(wantTypes) {
		t.Fatalf("columns = %+v, want %v", got.Schema.Columns, wantTypes)
	}
	for _, column := range got.Schema.Columns {
		if wantTypes[column.Name] != column.Type {
			t.Errorf("column %q type = %q, want %q", column.Name, column.Type, wantTypes[column.Name])
		}
	}
	if len(got.Schema.Sample) != 3 {
		t.Fatalf("sample has %d rows, want 3", len(got.Schema.Sample))
	}
	if got.Schema.Sample[0]["month"] != "Jan" || got.Schema.Sample[0]["total"] != float64(120) {
		t.Errorf("sample[0] = %+v", got.Schema.Sample[0])
	}
}

// TSV and JSON arrays load through the same seam with inferred types.
func TestQueryTableLoadsTSVAndJSON(t *testing.T) {
	cases := []struct {
		name    string
		file    string
		content string
		column  string
		want    any
	}{
		{
			name: "tsv", file: "scores.tsv",
			content: "name\tscore\nAda\t9\nBudi\t7\n",
			column:  "score", want: float64(9),
		},
		{
			name: "json", file: "scores.json",
			content: `[{"name":"Ada","score":9},{"name":"Budi","score":7}]`,
			column:  "score", want: float64(9),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, path := tableFixture(t, tc.file, tc.content)
			got, err := callQueryTable(t, NewTableStore(), "run-"+tc.name, path, "", 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			if got.Schema == nil || got.Schema.RowCount != 2 {
				t.Fatalf("schema = %+v, want 2 rows", got.Schema)
			}
			if got.Schema.Sample[0][tc.column] != tc.want {
				t.Errorf("sample[0][%q] = %v, want %v", tc.column, got.Schema.Sample[0][tc.column], tc.want)
			}
		})
	}
}

// Only one read-only SELECT may run: writes, ATTACH and pragmas are refused.
func TestQueryTableAcceptsOnlyOneReadOnlySelect(t *testing.T) {
	_, path := tableFixture(t, "sales.csv", "month,total\nJan,120\nFeb,300\n")
	rejected := []string{
		"DELETE FROM sales",
		"UPDATE sales SET total = 0",
		"DROP TABLE sales",
		"ATTACH DATABASE ':memory:' AS other",
		"PRAGMA table_info(sales)",
		"SELECT * FROM sales; SELECT * FROM sales",
		"SELECT * FROM sales; DROP TABLE sales",
		"WITH x AS (SELECT 1) DELETE FROM sales",
	}
	for _, sql := range rejected {
		t.Run(sql, func(t *testing.T) {
			if _, err := callQueryTable(t, NewTableStore(), "run-select", path, sql, 0, 0); err == nil {
				t.Fatalf("query %q was accepted", sql)
			}
		})
	}
	got, err := callQueryTable(t, NewTableStore(), "run-select-ok", path,
		"SELECT month, total FROM sales WHERE total > 200 ORDER BY total", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rows) != 1 || got.Rows[0]["month"] != "Feb" {
		t.Fatalf("rows = %+v, want one Feb row", got.Rows)
	}
	if got.SQL == "" {
		t.Error("the query result must echo the SQL for the activity timeline")
	}
}

// Results are paged, bounded and report the unpaged total.
func TestQueryTableLimitsPagingAndFileSize(t *testing.T) {
	_, path := tableFixture(t, "nums.csv", "n\n1\n2\n3\n4\n5\n")
	store := NewTableStore()
	got, err := callQueryTable(t, store, "run-page", path, "SELECT n FROM nums ORDER BY n", 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 5 || len(got.Rows) != 2 {
		t.Fatalf("total = %d, rows = %+v; want total 5 and 2 rows", got.Total, got.Rows)
	}
	if got.Rows[0]["n"] != float64(2) || got.Limit != 2 || got.Offset != 1 {
		t.Errorf("page = %+v", got)
	}
	clamped, err := callQueryTable(t, store, "run-page", "", "SELECT n FROM nums", 99999, 0)
	if err != nil {
		t.Fatal(err)
	}
	if clamped.Limit > MaxTableRowLimit {
		t.Errorf("limit = %d, want <= %d", clamped.Limit, MaxTableRowLimit)
	}

	small := NewTableStore()
	small.MaxFileBytes = 4
	if _, err := callQueryTable(t, small, "run-big", path, "", 0, 0); err == nil ||
		!strings.Contains(err.Error(), "200 MB") {
		t.Fatalf("oversized file error = %v, want the plain-language limit", err)
	}
}

// A query that outlives its budget fails instead of hanging the run.
func TestQueryTableHonoursTimeout(t *testing.T) {
	_, path := tableFixture(t, "nums.csv", "n\n1\n2\n")
	store := NewTableStore()
	store.QueryTimeout = time.Nanosecond
	_, err := callQueryTable(t, store, "run-timeout", path, "SELECT n FROM nums", 0, 0)
	if err == nil || !strings.Contains(err.Error(), "query timed out") {
		t.Fatalf("timeout error = %v, want a plain-language timeout", err)
	}
}

// Analysis never writes back to the source file.
func TestQueryTableDoesNotModifySource(t *testing.T) {
	_, path := tableFixture(t, "sales.csv", "month,total\nJan,120\n")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	beforeInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	store := NewTableStore()
	if _, err := callQueryTable(t, store, "run-readonly", path, "", 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := callQueryTable(t, store, "run-readonly", "", "SELECT * FROM sales", 0, 0); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	afterInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) || !beforeInfo.ModTime().Equal(afterInfo.ModTime()) {
		t.Fatal("query_table modified the source file")
	}
}

// The in-memory database belongs to one run and is discarded when it ends.
func TestQueryTableDatabaseIsRunScoped(t *testing.T) {
	_, path := tableFixture(t, "sales.csv", "month,total\nJan,120\n")
	store := NewTableStore()
	if _, err := callQueryTable(t, store, "run-a", path, "", 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := callQueryTable(t, store, "run-a", "", "SELECT * FROM sales", 0, 0); err != nil {
		t.Fatalf("same run lost its loaded table: %v", err)
	}
	if _, err := callQueryTable(t, store, "run-b", "", "SELECT * FROM sales", 0, 0); err == nil {
		t.Fatal("another run reused the first run's database")
	}
	store.Close("run-a")
	if _, err := callQueryTable(t, store, "run-a", "", "SELECT * FROM sales", 0, 0); err == nil {
		t.Fatal("closed run still has a database")
	}
}

// Files outside the run's attachments and project roots stay unreadable.
func TestQueryTableCannotLoadOutsideScope(t *testing.T) {
	dir, path := tableFixture(t, "sales.csv", "month,total\nJan,120\n")
	args, err := json.Marshal(map[string]string{"path": path})
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithScope(context.Background(), Scope{
		Roots: []string{filepath.Join(dir, "elsewhere")}, RunID: "run-scope", Mode: "analis-data",
	})
	if _, err := (queryTableTool{store: NewTableStore()}).Execute(ctx, args); err == nil {
		t.Fatal("query_table loaded a file outside the run scope")
	}
}
