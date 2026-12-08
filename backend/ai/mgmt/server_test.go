package mgmt

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ys-ll/uniterm/backend/ai/mcpclient"
	"github.com/ys-ll/uniterm/backend/store"
)

// toolCount is the number of tools NewServer registers. Exact on purpose: a
// registration that silently disappears is a regression.
const toolCount = 34

// TestToolsOverInMemoryTransport drives the management server the way the AI
// panel does: through the MCP client manager and the SDK's in-memory
// transport, by qualified tool name.
func TestToolsOverInMemoryTransport(t *testing.T) {
	env, f := newFakeEnv()
	ctx := context.Background()
	cs, err := ServeInMemory(ctx, env)
	if err != nil {
		t.Fatal(err)
	}
	m := mcpclient.NewManager(store.NewMCPClientStore(t.TempDir()))
	if err := m.AddBuiltin(ctx, ServerName, cs); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.CloseAll)

	tools := m.ListTools()
	if len(tools) != toolCount {
		names := make([]string, 0, len(tools))
		for _, tool := range tools {
			names = append(names, tool.Name)
		}
		t.Fatalf("registered %d tools, want %d: %v", len(tools), toolCount, names)
	}
	for _, tool := range tools {
		if tool.Server != ServerName || tool.QualifiedName != "mcp__"+ServerName+"__"+tool.Name {
			t.Errorf("namespacing = %s / %s", tool.Server, tool.QualifiedName)
		}
		if tool.Annotations == nil {
			t.Errorf("%s has no risk annotation", tool.Name)
			continue
		}
		ro, de := tool.Annotations.ReadOnlyHint, tool.Annotations.DestructiveHint
		switch tool.Name[:strings.Index(tool.Name, "_")] {
		case "list", "get", "describe":
			if !ro {
				t.Errorf("%s must be read-only", tool.Name)
			}
		case "delete":
			if ro || de == nil || !*de {
				t.Errorf("%s must be destructive", tool.Name)
			}
		default:
			if ro || de == nil || *de {
				t.Errorf("%s must be an additive write", tool.Name)
			}
		}
	}

	// A write and a read, by qualified name.
	res, err := m.CallTool(ctx, "mcp__"+ServerName+"__ensure_group_path", map[string]any{"path": "生产/数据库"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res, `"path":"生产/数据库"`) || !strings.Contains(res, `"created":2`) {
		t.Errorf("ensure_group_path = %s", res)
	}
	res, err = m.CallTool(ctx, "mcp__"+ServerName+"__create_connection", map[string]any{
		"name": "orders", "type": "database", "path": "生产/数据库", "host": "10.0.0.5", "user": "app",
		"auth":    map[string]any{"type": "password", "password": "SECRET-PW"},
		"options": map[string]any{"dbType": "mysql", "dbName": "order"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res, "SECRET-PW") || !strings.Contains(res, `"has_password":true`) || !strings.Contains(res, `"port":3306`) {
		t.Errorf("create_connection result = %s", res)
	}
	res, err = m.CallTool(ctx, "mcp__"+ServerName+"__list_connections", nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res, "SECRET-PW") || !strings.Contains(res, `"group_path":"生产/数据库"`) {
		t.Errorf("list_connections result = %s", res)
	}
	// path takes one folder path or several. The SDK validates a call against
	// the tool's schema before the handler runs, so both forms have to pass
	// there — and anything else has to be turned away.
	list := "mcp__" + ServerName + "__list_connections"
	if res, err = m.CallTool(ctx, list, map[string]any{"path": "生产", "recursive": true}); err != nil || !strings.Contains(res, `"total":1`) {
		t.Errorf("path as a string: res = %s, err = %v", res, err)
	}
	if res, err = m.CallTool(ctx, list, map[string]any{"path": []any{"生产/数据库", "生产"}, "recursive": true}); err != nil || !strings.Contains(res, `"total":1`) {
		t.Errorf("path as an array: res = %s, err = %v", res, err)
	}
	if _, err = m.CallTool(ctx, list, map[string]any{"path": []any{"生产", "数据库不存在"}}); err == nil || !strings.Contains(err.Error(), "数据库不存在") {
		t.Errorf("unknown path in an array: err = %v", err)
	}
	if _, err = m.CallTool(ctx, list, map[string]any{"path": 42}); err == nil {
		t.Error("a number for path was accepted")
	}

	// A rejected call comes back as a tool error that names the problem.
	_, err = m.CallTool(ctx, "mcp__"+ServerName+"__create_connection", map[string]any{"name": "x", "type": "ssh", "host": "h", "options": map[string]any{"nope": 1}})
	if err == nil || !strings.Contains(err.Error(), "unknown option") {
		t.Errorf("rejected input: err = %v", err)
	}
	if len(f.conns.Connections) != 1 || f.saves != 2 {
		t.Errorf("state: conns=%d saves=%d", len(f.conns.Connections), f.saves)
	}
	if _, err := m.CallTool(ctx, "mcp__"+ServerName+"__delete_connections", map[string]any{"ids": []any{f.conns.Connections[0].ID}}); err != nil {
		t.Fatal(err)
	}
	if len(f.conns.Connections) != 0 || len(f.changes) != 3 {
		t.Errorf("after delete: conns=%d changes=%d", len(f.conns.Connections), len(f.changes))
	}
}

func TestSchemaTreatsOptionalInputAsOptional(t *testing.T) {
	// The SDK derives the input schema from the In struct: a field without
	// omitempty becomes required and some providers reject calls that leave
	// it out. Only truly mandatory fields may be required.
	srv := NewServer(Env{})
	ctx := context.Background()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, serverTransport, nil); err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	cs, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"create_connection":     {"name", "type"},
		"create_connections":    {"connections"},
		"update_connection":     {"id"},
		"delete_connections":    {"ids"},
		"move_connections":      {"ids"},
		"create_group":          {"name"},
		"rename_group":          {"name"},
		"ensure_group_path":     {"path"},
		"create_identity":       {},
		"update_identity":       {"id"},
		"delete_identities":     {"ids"},
		"create_proxy":          {},
		"create_tunnel":         {},
		"create_quick_commands": {"commands"},
	}
	seen := 0
	for _, tool := range res.Tools {
		expected, ok := want[tool.Name]
		if !ok {
			continue
		}
		seen++
		if got := requiredOf(tool); got != strings.Join(expected, ",") {
			t.Errorf("%s: required = %q, want %q", tool.Name, got, strings.Join(expected, ","))
		}
		if tool.Name == "list_connections" {
			assertPathTakesOneOrSeveral(t, tool)
		}
	}
	if seen != len(want) {
		t.Fatalf("checked %d of %d tools", seen, len(want))
	}
}

// assertPathTakesOneOrSeveral checks the one hand-written piece of input
// schema: list_connections.path is a string or an array of strings. The SDK
// validates calls against it, so a plain array would reject a single string.
func assertPathTakesOneOrSeveral(t *testing.T, tool *mcp.Tool) {
	t.Helper()
	raw, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	var path struct {
		Description string           `json:"description"`
		AnyOf       []map[string]any `json:"anyOf"`
	}
	if err := json.Unmarshal(schema.Properties["path"], &path); err != nil {
		t.Fatal(err)
	}
	if len(path.AnyOf) != 2 {
		t.Errorf("list_connections.path schema = %s, want string or array", schema.Properties["path"])
		return
	}
	items, _ := path.AnyOf[1]["items"].(map[string]any)
	if path.AnyOf[0]["type"] != "string" || path.AnyOf[1]["type"] != "array" || items["type"] != "string" || path.Description == "" {
		t.Errorf("list_connections.path schema = %s, description = %q", schema.Properties["path"], path.Description)
	}
}

// requiredOf reads a tool's required input properties, whatever concrete type
// the SDK decoded the schema into.
func requiredOf(tool *mcp.Tool) string {
	raw, err := json.Marshal(tool.InputSchema)
	if err != nil {
		return "<marshal error: " + err.Error() + ">"
	}
	var schema struct {
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		return "<unmarshal error: " + err.Error() + ">"
	}
	return strings.Join(schema.Required, ",")
}
