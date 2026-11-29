package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

type xlsxFixtureSheet struct {
	name string
	rows [][]string
}

// xlsxFixture writes a real workbook so the tests exercise excelize's reader,
// not a hand-rolled stand-in for it.
func xlsxFixture(t *testing.T, name string, sheets ...xlsxFixtureSheet) string {
	t.Helper()
	book := excelize.NewFile()
	if len(sheets) > 0 {
		if err := book.SetSheetName("Sheet1", sheets[0].name); err != nil {
			t.Fatal(err)
		}
	}
	for index, sheet := range sheets {
		if index > 0 {
			if _, err := book.NewSheet(sheet.name); err != nil {
				t.Fatal(err)
			}
		}
		for rowIndex, values := range sheet.rows {
			row := make([]interface{}, len(values))
			for i, value := range values {
				row[i] = value
			}
			cell, err := excelize.CoordinatesToCellName(1, rowIndex+1)
			if err != nil {
				t.Fatal(err)
			}
			if err := book.SetSheetRow(sheet.name, cell, &row); err != nil {
				t.Fatal(err)
			}
		}
	}
	path := filepath.Join(t.TempDir(), name)
	if err := book.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	if err := book.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func salesWorkbook(t *testing.T) string {
	t.Helper()
	return xlsxFixture(t, "sales.xlsx",
		xlsxFixtureSheet{name: "Orders", rows: [][]string{
			{"id", "month", "total"},
			{"1", "Jan", "120"},
			{"2", "Feb", "300.5"},
		}},
		xlsxFixtureSheet{name: "Customers", rows: [][]string{
			{"id", "name", "city"},
			{"1", "Ada", "Bandung"},
			{"2", "Budi", "Jakarta"},
		}},
	)
}

// Each workbook sheet is a table named from the sheet, with detected headers
// and inferred column types.
func TestQueryTableXLSXLoadsEachSheetAsATable(t *testing.T) {
	path := salesWorkbook(t)
	store := NewTableStore()
	got, err := callQueryTable(t, store, "run-sheets", path, "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.Schema == nil || got.Schema.Table != "Orders" {
		t.Fatalf("first sheet schema = %+v, want table Orders", got.Schema)
	}
	if got.Schema.RowCount != 2 || len(got.Schema.Sample) != 2 {
		t.Fatalf("Orders schema = %+v, want 2 rows in the sample", got.Schema)
	}
	wantTypes := map[string]string{"id": "INTEGER", "month": "TEXT", "total": "REAL"}
	for _, column := range got.Schema.Columns {
		if wantTypes[column.Name] != column.Type {
			t.Errorf("column %q type = %q, want %q", column.Name, column.Type, wantTypes[column.Name])
		}
	}
	if len(got.Schemas) != 2 {
		t.Fatalf("schemas = %+v, want one per sheet", got.Schemas)
	}
	if got.Schemas[1].Table != "Customers" || got.Schemas[1].RowCount != 2 {
		t.Fatalf("second sheet schema = %+v, want Customers with 2 rows", got.Schemas[1])
	}

	orders, err := callQueryTable(t, store, "run-sheets", "", "SELECT month, total FROM Orders ORDER BY id", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(orders.Rows) != 2 || orders.Rows[0]["month"] != "Jan" {
		t.Fatalf("Orders rows = %+v", orders.Rows)
	}
	customers, err := callQueryTable(t, store, "run-sheets", "", "SELECT name FROM Customers WHERE id = 2", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(customers.Rows) != 1 || customers.Rows[0]["name"] != "Budi" {
		t.Fatalf("Customers rows = %+v", customers.Rows)
	}
}

// Read-only SQL can join two sheets of the same workbook.
func TestQueryTableXLSXJoinsAcrossSheets(t *testing.T) {
	path := salesWorkbook(t)
	store := NewTableStore()
	if _, err := callQueryTable(t, store, "run-join", path, "", 0, 0); err != nil {
		t.Fatal(err)
	}
	got, err := callQueryTable(t, store, "run-join", "",
		"SELECT Orders.month, Customers.name, Orders.total FROM Orders "+
			"JOIN Customers ON Orders.id = Customers.id WHERE Orders.total > 200", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rows) != 1 {
		t.Fatalf("join rows = %+v, want one row", got.Rows)
	}
	row := got.Rows[0]
	if row["month"] != "Feb" || row["name"] != "Budi" || row["total"] != float64(300.5) {
		t.Fatalf("join row = %+v", row)
	}
}

// A blank sheet has no header, so it is not a table; a header-only sheet is.
// Neither stops the workbook or the other sheets from loading.
func TestQueryTableXLSXHandlesEmptySheet(t *testing.T) {
	path := xlsxFixture(t, "mixed.xlsx",
		xlsxFixtureSheet{name: "Sales", rows: [][]string{{"month", "total"}, {"Jan", "10"}}},
		xlsxFixtureSheet{name: "Blank"},
		xlsxFixtureSheet{name: "Headers Only", rows: [][]string{{"id", "note"}}},
	)
	store := NewTableStore()
	got, err := callQueryTable(t, store, "run-empty", path, "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Schemas) != 2 {
		t.Fatalf("schemas = %+v, want Sales and Headers Only (Blank has no table)", got.Schemas)
	}
	if got.Schemas[0].Table != "Sales" || got.Schemas[1].Table != "Headers_Only" {
		t.Fatalf("table names = %q and %q, want Sales and Headers_Only", got.Schemas[0].Table, got.Schemas[1].Table)
	}
	headers, err := callQueryTable(t, store, "run-empty", "", "SELECT id, note FROM Headers_Only", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(headers.Rows) != 0 || len(headers.Columns) != 2 {
		t.Fatalf("header-only result = %+v, want two columns and no rows", headers)
	}
	if _, err := callQueryTable(t, store, "run-empty", "", "SELECT * FROM Blank", 0, 0); err == nil {
		t.Fatal("a blank sheet became a queryable table")
	}
}

// A large workbook is sampled and paged, never returned in full. The fixture
// is smaller than 50 MB to keep CI quick; the schema sample (5 rows), the query
// page cap (1000 rows) and the 200 MB file cap do not depend on file size.
func TestQueryTableXLSXLargeWorkbookStaysBounded(t *testing.T) {
	const total = 20000
	rows := make([][]string, 0, total+1)
	rows = append(rows, []string{"n", "label"})
	for i := 1; i <= total; i++ {
		rows = append(rows, []string{strconv.Itoa(i), fmt.Sprintf("label-%d", i)})
	}
	path := xlsxFixture(t, "large.xlsx", xlsxFixtureSheet{name: "Big", rows: rows})
	store := NewTableStore()
	store.QueryTimeout = 30 * time.Second
	started := time.Now()
	got, err := callQueryTable(t, store, "run-large", path, "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.Schema == nil || got.Schema.RowCount != total {
		t.Fatalf("schema = %+v, want rowCount %d", got.Schema, total)
	}
	if len(got.Schema.Sample) > tableSampleRows {
		t.Fatalf("sample has %d rows, want at most %d", len(got.Schema.Sample), tableSampleRows)
	}
	page, err := callQueryTable(t, store, "run-large", "", "SELECT n FROM Big ORDER BY n", 10, total-10)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != total || len(page.Rows) != 10 || page.Truncated {
		t.Fatalf("page = %+v, want total %d, 10 rows on the last page", page, total)
	}
	if page.Rows[0]["n"] != float64(total-9) {
		t.Fatalf("first row of page = %+v, want n=%d", page.Rows[0], total-9)
	}
	all, err := callQueryTable(t, store, "run-large", "", "SELECT n FROM Big", MaxTableRowLimit*2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Rows) > MaxTableRowLimit {
		t.Fatalf("query returned %d rows, want at most %d", len(all.Rows), MaxTableRowLimit)
	}
	t.Logf("loaded %d sheet rows in %s", total, time.Since(started))
}

// Analysis never writes back to the workbook.
func TestQueryTableXLSXDoesNotModifySource(t *testing.T) {
	path := salesWorkbook(t)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	store := NewTableStore()
	if _, err := callQueryTable(t, store, "run-readonly-xlsx", path, "", 0, 0); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("query_table modified the workbook")
	}
}
