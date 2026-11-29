package repositories

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

const mcpColumns = `id, name, transport, command, args_json, env_names_json, header_names_json,
	secret_ref, enabled, startup_timeout_ms, call_timeout_ms, idle_timeout_ms,
	concurrency, permission_profile, created_at, updated_at`

// mcpEndpoint reuses migration 017's `command` column as the endpoint: a local
// executable for STDIO, a URL for Streamable HTTP. The transport column says
// which one to read, so no new migration or JSON-encoded field is needed.
func mcpEndpoint(server *domain.MCPServer) string {
	if server.Transport == domain.MCPTransportHTTP {
		return strings.TrimSpace(server.URL)
	}
	return server.Command
}

// CreateMCPServer stores only names and an opaque reference; values never
// reach this layer.
func (s *Store) CreateMCPServer(ctx context.Context, server *domain.MCPServer) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO mcp_servers(`+mcpColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		server.ID, server.Name, string(server.Transport), mcpEndpoint(server),
		encodeJSON(server.Args), encodeJSON(server.EnvNames), encodeJSON(server.HeaderNames),
		server.SecretRef, boolInt(server.Enabled),
		int(server.StartupTimeout/time.Millisecond), int(server.CallTimeout/time.Millisecond),
		int(server.IdleTimeout/time.Millisecond), server.Concurrency, server.PermissionProfile,
		stamp(server.CreatedAt), stamp(server.UpdatedAt))
	return err
}

func scanMCPServer(row rowScanner) (*domain.MCPServer, error) {
	var server domain.MCPServer
	var transport, endpoint string
	var args, envNames, headerNames string
	var enabled int
	var startupMS, callMS, idleMS int
	var created, updated string
	err := row.Scan(&server.ID, &server.Name, &transport, &endpoint,
		&args, &envNames, &headerNames, &server.SecretRef, &enabled,
		&startupMS, &callMS, &idleMS, &server.Concurrency, &server.PermissionProfile,
		&created, &updated)
	if err != nil {
		return nil, err
	}
	server.Transport = domain.MCPTransport(transport)
	if server.Transport == domain.MCPTransportHTTP {
		server.URL = endpoint
	} else {
		server.Command = endpoint
	}
	server.Args = decodeStrings(args)
	server.EnvNames = decodeStrings(envNames)
	server.HeaderNames = decodeStrings(headerNames)
	server.Enabled = enabled != 0
	server.StartupTimeout = time.Duration(startupMS) * time.Millisecond
	server.CallTimeout = time.Duration(callMS) * time.Millisecond
	server.IdleTimeout = time.Duration(idleMS) * time.Millisecond
	server.CreatedAt, server.UpdatedAt = parseStamp(created), parseStamp(updated)
	return &server, nil
}

func (s *Store) GetMCPServer(ctx context.Context, id string) (*domain.MCPServer, error) {
	server, err := scanMCPServer(s.db.QueryRowContext(ctx,
		`SELECT `+mcpColumns+` FROM mcp_servers WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, domain.ErrMCPNotFound
	}
	return server, err
}

func (s *Store) ListMCPServers(ctx context.Context) ([]domain.MCPServer, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+mcpColumns+` FROM mcp_servers ORDER BY rowid ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.MCPServer
	for rows.Next() {
		server, err := scanMCPServer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *server)
	}
	return out, rows.Err()
}

func (s *Store) UpdateMCPServer(ctx context.Context, server *domain.MCPServer) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE mcp_servers SET name = ?, transport = ?, secret_ref = ?, enabled = ?, command = ?, args_json = ?, env_names_json = ?,
		 header_names_json = ?, startup_timeout_ms = ?, call_timeout_ms = ?, idle_timeout_ms = ?,
		 concurrency = ?, permission_profile = ?, updated_at = ? WHERE id = ?`,
		server.Name, string(server.Transport), server.SecretRef,
		boolInt(server.Enabled), mcpEndpoint(server), encodeJSON(server.Args),
		encodeJSON(server.EnvNames), encodeJSON(server.HeaderNames),
		int(server.StartupTimeout/time.Millisecond), int(server.CallTimeout/time.Millisecond),
		int(server.IdleTimeout/time.Millisecond), server.Concurrency, server.PermissionProfile,
		stamp(server.UpdatedAt), server.ID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrMCPNotFound
	}
	return nil
}

func (s *Store) DeleteMCPServer(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM mcp_servers WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrMCPNotFound
	}
	return nil
}

func (s *Store) ListMCPTools(ctx context.Context, serverID string) ([]domain.MCPTool, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT server_id, name, description, schema_hash, input_schema_json, discovered_at
		 FROM mcp_tool_cache WHERE server_id = ? ORDER BY name ASC`, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.MCPTool
	for rows.Next() {
		var tool domain.MCPTool
		var schema string
		var discovered string
		if err := rows.Scan(&tool.ServerID, &tool.Name, &tool.Description, &tool.SchemaHash, &schema, &discovered); err != nil {
			return nil, err
		}
		tool.InputSchema = json.RawMessage(schema)
		tool.DiscoveredAt = parseStamp(discovered)
		out = append(out, tool)
	}
	return out, rows.Err()
}

// ReplaceMCPToolCache replaces the whole discovered set atomically: a failed
// Test must never leave stale tools from an earlier connection.
func (s *Store) ReplaceMCPToolCache(ctx context.Context, serverID string, tools []domain.MCPTool, discoveredAt time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM mcp_tool_cache WHERE server_id = ?`, serverID); err != nil {
		tx.Rollback()
		return err
	}
	for _, tool := range tools {
		schema := string(tool.InputSchema)
		if schema == "" {
			schema = "{}"
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO mcp_tool_cache(server_id, name, description, schema_hash, input_schema_json, discovered_at)
			 VALUES(?,?,?,?,?,?)
			 ON CONFLICT(server_id, name) DO UPDATE SET
			   description = excluded.description, schema_hash = excluded.schema_hash,
			   input_schema_json = excluded.input_schema_json, discovered_at = excluded.discovered_at`,
			serverID, tool.Name, tool.Description, tool.SchemaHash, schema, stamp(discoveredAt)); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// MCPSchemaHash is the stable identity of a discovered tool's input schema.
func MCPSchemaHash(schema json.RawMessage) string {
	sum := sha256.Sum256(schema)
	return hex.EncodeToString(sum[:])
}

func encodeJSON(value any) string {
	raw, err := model.MarshalDeterministic(value)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func decodeStrings(raw string) []string {
	var out []string
	_ = json.Unmarshal([]byte(raw), &out)
	if out == nil {
		return []string{}
	}
	return out
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

// secretEnvelope is the JSON held in the Keychain. Only the reference is
// stored in SQLite; env and header values live here.
type secretEnvelope struct {
	Env     map[string]string `json:"env,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

func EncodeMCPSecret(env, headers map[string]string) string {
	raw, _ := model.MarshalDeterministic(secretEnvelope{
		Env: omitEmptyStrings(env), Headers: omitEmptyStrings(headers),
	})
	return string(raw)
}

func DecodeMCPSecret(raw string) (map[string]string, map[string]string) {
	var env secretEnvelope
	_ = json.Unmarshal([]byte(strings.TrimSpace(raw)), &env)
	return env.Env, env.Headers
}

func omitEmptyStrings(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for name, value := range values {
		if strings.TrimSpace(name) == "" {
			continue
		}
		out[name] = value
	}
	return out
}
