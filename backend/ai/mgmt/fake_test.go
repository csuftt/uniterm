package mgmt

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ys-ll/uniterm/backend/session"
	"github.com/ys-ll/uniterm/backend/store"
)

// fakeEnv backs Env with in-memory copies of the whole-document stores. Load
// returns a deep copy, like the real stores (a fresh unmarshal per call), and
// Save stores a deep copy.
type fakeEnv struct {
	conns     session.ConnectionStoreData
	quick     store.QuickCommandData
	ids       session.IdentityStoreData
	px        session.ProxyStoreData
	tun       session.TunnelStoreData
	states    []session.TunnelState
	saves     int
	changes   []Change
	testErr   error
	testCalls int
}

func clone[T any](v T) T {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		panic(err)
	}
	return out
}

func newFakeEnv() (Env, *fakeEnv) {
	f := &fakeEnv{
		quick: store.QuickCommandData{Version: 1},
		ids:   session.IdentityStoreData{},
		px:    session.ProxyStoreData{},
		tun:   session.TunnelStoreData{Version: 1},
	}
	save := func(dst any, d any) error {
		switch dst := dst.(type) {
		case *session.ConnectionStoreData:
			*dst = clone(d.(session.ConnectionStoreData))
		case *store.QuickCommandData:
			*dst = clone(d.(store.QuickCommandData))
		case *session.IdentityStoreData:
			*dst = clone(d.(session.IdentityStoreData))
		case *session.ProxyStoreData:
			*dst = clone(d.(session.ProxyStoreData))
		case *session.TunnelStoreData:
			*dst = clone(d.(session.TunnelStoreData))
		}
		f.saves++
		return nil
	}
	return Env{
		LoadConnections:   func() (session.ConnectionStoreData, error) { return clone(f.conns), nil },
		SaveConnections:   func(d session.ConnectionStoreData) error { return save(&f.conns, d) },
		LoadQuickCommands: func() (store.QuickCommandData, error) { return clone(f.quick), nil },
		SaveQuickCommands: func(d store.QuickCommandData) error { return save(&f.quick, d) },
		LoadIdentities:    func() (session.IdentityStoreData, error) { return clone(f.ids), nil },
		SaveIdentities:    func(d session.IdentityStoreData) error { return save(&f.ids, d) },
		LoadProxies:       func() (session.ProxyStoreData, error) { return clone(f.px), nil },
		SaveProxies:       func(d session.ProxyStoreData) error { return save(&f.px, d) },
		LoadTunnels:       func() (session.TunnelStoreData, error) { return clone(f.tun), nil },
		SaveTunnels:       func(d session.TunnelStoreData) error { return save(&f.tun, d) },
		TunnelStates:      func() []session.TunnelState { return f.states },
		TestConnection: func(session.ConnectionConfig) (string, error) {
			f.testCalls++
			if f.testErr != nil {
				return "", f.testErr
			}
			return "ok", nil
		},
		Changed: func(c Change) { f.changes = append(f.changes, c) },
	}, f
}

func newTestServer(t *testing.T) (*Server, *fakeEnv) {
	t.Helper()
	env, f := newFakeEnv()
	return &Server{env: env}, f
}

// ok / fail wrap a handler call and are used as ok(t)(s.toolX(ctx, nil, in)):
// Go only forwards a multi-value call into a function whose parameters are
// exactly those values, hence the curried testing.T.
func ok(t *testing.T) func(*mcp.CallToolResult, map[string]any, error) map[string]any {
	t.Helper()
	return func(_ *mcp.CallToolResult, out map[string]any, err error) map[string]any {
		t.Helper()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if out == nil {
			t.Fatal("nil result")
		}
		return out
	}
}

func fail(t *testing.T) func(*mcp.CallToolResult, map[string]any, error) error {
	t.Helper()
	return func(_ *mcp.CallToolResult, _ map[string]any, err error) error {
		t.Helper()
		if err == nil {
			t.Fatal("expected an error")
		}
		return err
	}
}

func connIDs(conns []session.ConnectionConfig) []string {
	out := make([]string, 0, len(conns))
	for _, c := range conns {
		out = append(out, c.ID)
	}
	return out
}

func groupIDByPath(groups []session.ConnectionGroup, path string) string {
	idx, err := groupByPath(groups, path)
	if err != nil {
		return ""
	}
	return groups[idx].ID
}

// assertNoSecret fails when any of the given secret values shows up in the
// JSON rendering of a tool result.
func assertNoSecret(t *testing.T, result any, secrets ...string) {
	t.Helper()
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range secrets {
		if s != "" && strings.Contains(string(raw), s) {
			t.Errorf("tool result leaks a secret: %s", raw)
		}
	}
}
