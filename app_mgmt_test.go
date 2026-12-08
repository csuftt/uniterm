package main

import (
	"testing"
	"time"

	"github.com/ys-ll/uniterm/backend/ai/mgmt"
	"github.com/ys-ll/uniterm/backend/store"
)

// The management tools are served in-process for as long as uniTerm runs:
// registerManagementTools returns at once, and the server it started must
// keep serving afterwards. This pins the real wiring end to end — the App's
// own methods as the store, the manager's built-in connection, the qualified
// tool name — which the mgmt package's tests, on a fake environment, cannot.
func TestManagementToolsOutliveTheirRegistration(t *testing.T) {
	dir := t.TempDir()
	cs, err := store.NewConnectionStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := &App{dataDir: dir, mcpClientStore: store.NewMCPClientStore(dir), connectionStore: cs}
	t.Cleanup(func() {
		if a.mcpClient != nil {
			a.mcpClient.CloseAll()
		}
	})

	// First use creates the manager, which registers the built-in server.
	tools, err := a.ListMCPTools()
	if err != nil {
		t.Fatal(err)
	}
	builtin := 0
	for _, tool := range tools {
		if tool.Server == mgmt.ServerName {
			builtin++
		}
	}
	if builtin == 0 {
		t.Fatalf("no %q tools among %d listed", mgmt.ServerName, len(tools))
	}
	// Time for a context scoped to the registration to tear a connection
	// down, should the server ever be tied to one again.
	time.Sleep(100 * time.Millisecond)

	if _, err := a.CallMCPTool("mcp__"+mgmt.ServerName+"__create_group", map[string]any{"name": "Staging"}); err != nil {
		t.Fatalf("management tool call after registration: %v", err)
	}
	data, err := a.LoadConnections()
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Groups) != 1 || data.Groups[0].Name != "Staging" {
		t.Fatalf("the folder was not saved: %+v", data.Groups)
	}
}
