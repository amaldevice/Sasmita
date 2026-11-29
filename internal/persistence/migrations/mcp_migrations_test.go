package migrations_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// TestMCPTablesAreCreatedDisabled checks the observable schema contract:
// servers default to disabled, discovered tools cascade on removal, and the
// schema has no column that could hold a raw credential.
func TestMCPTablesAreCreatedDisabled(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	version, err := migrations.Version(db)
	if err != nil || version != migrations.Latest {
		t.Fatalf("version = %d, want %d (err %v)", version, migrations.Latest, err)
	}

	if _, err := db.ExecContext(ctx,
		`INSERT INTO mcp_servers(id, name, transport, command) VALUES('s1','Local','stdio','/bin/true')`); err != nil {
		t.Fatal(err)
	}
	var enabled int
	if err := db.QueryRowContext(ctx, `SELECT enabled FROM mcp_servers WHERE id = 's1'`).Scan(&enabled); err != nil {
		t.Fatal(err)
	}
	if enabled != 0 {
		t.Fatalf("new server enabled = %d, want 0", enabled)
	}

	if _, err := db.ExecContext(ctx,
		`INSERT INTO mcp_tool_cache(server_id, name, schema_hash, description, discovered_at)
		 VALUES('s1','ping','hash','Answers pong.','2026-11-29T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM mcp_servers WHERE id = 's1'`); err != nil {
		t.Fatal(err)
	}
	var cached int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM mcp_tool_cache WHERE server_id = 's1'`).Scan(&cached); err != nil {
		t.Fatal(err)
	}
	if cached != 0 {
		t.Fatalf("cached tools survived server removal: %d", cached)
	}

	rows, err := db.Query(`PRAGMA table_info(mcp_servers)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			t.Fatal(err)
		}
		if name == "api_key" || name == "token" || name == "secret_value" {
			t.Fatalf("mcp_servers has a raw credential column %q", name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}
