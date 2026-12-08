// Package mgmt exposes uniTerm's own configuration — saved connections and
// their folder tree, quick commands, identities, proxies and SSH tunnels — as
// MCP tools for the built-in AI assistant's management session.
//
// Unlike backend/ai/mcp (uniTerm exposed to external agents over HTTP) this
// server is never opened to the network: it is served over the SDK's
// in-memory transport and registered as a built-in connection of the MCP
// client manager, so the AI panel reaches it through the ordinary
// mcp__<server>__<tool> path. Every write runs in this process through the
// App-level store wrappers: the open UI refreshes from their events and no
// second process ever touches the encrypted config files.
//
// Tool results never carry credentials — list/get tools report
// hasPassword-style flags instead of the values. Each tool's risk is declared
// with the MCP annotations (readOnlyHint / destructiveHint) and enforced by
// the AI frontend's approval flow.
package mgmt

import (
	"context"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ys-ll/uniterm/backend/ai/mcpclient"
	"github.com/ys-ll/uniterm/backend/log"
	"github.com/ys-ll/uniterm/backend/session"
	"github.com/ys-ll/uniterm/backend/store"
)

// ServerName is the built-in connection's name in the MCP client manager; its
// tools reach the model as mcp__uniterm_manage__<tool>. Reserved: a
// user-configured external server whose name sanitizes to this is skipped.
const ServerName = "uniterm_manage"

// Env is everything the management tools need from the app.
type Env struct {
	// Whole-document stores. The Save functions must persist AND notify the
	// open UI: the App wrappers emit the store:*:changed events (and trigger
	// auto-sync), so a change made here shows up in the UI immediately.
	LoadConnections   func() (session.ConnectionStoreData, error)
	SaveConnections   func(session.ConnectionStoreData) error
	LoadQuickCommands func() (store.QuickCommandData, error)
	SaveQuickCommands func(store.QuickCommandData) error
	LoadIdentities    func() (session.IdentityStoreData, error)
	SaveIdentities    func(session.IdentityStoreData) error
	LoadProxies       func() (session.ProxyStoreData, error)
	SaveProxies       func(session.ProxyStoreData) error
	LoadTunnels       func() (session.TunnelStoreData, error)
	SaveTunnels       func(session.TunnelStoreData) error
	// TunnelStates reports the tunnels' runtime state (may be nil).
	TunnelStates func() []session.TunnelState
	// TestConnection dials a saved connection with its stored credentials and
	// returns the verdict text.
	TestConnection func(session.ConnectionConfig) (string, error)
	// Changed is called after every successful write with a secret-free
	// summary (the management tab's change log).
	Changed func(Change)
}

// Change is one secret-free record of a completed write.
type Change struct {
	Time    string `json:"time"`
	Tool    string `json:"tool"`
	Summary string `json:"summary"`
	Target  string `json:"target,omitempty"`
}

// Server holds the tool handlers. The SDK server itself is created by
// NewServer.
type Server struct {
	env Env
	// mu serializes whole-document read-modify-write cycles: every store
	// saves its full document, so two interleaved mutations would clobber
	// each other.
	mu sync.Mutex
}

// NewServer builds the SDK server with every management tool registered.
func NewServer(env Env) *mcp.Server {
	s := &Server{env: env}
	srv := mcp.NewServer(&mcp.Implementation{Name: "uniterm-manage", Version: "1.0.0"}, nil)
	srv.AddReceivingMiddleware(recoverMiddleware)
	s.registerTools(srv)
	return srv
}

func (s *Server) registerTools(srv *mcp.Server) {
	s.registerConnectionTools(srv)
	s.registerGroupTools(srv)
	s.registerQuickCommandTools(srv)
	s.registerIdentityTools(srv)
	s.registerProxyTools(srv)
	s.registerTunnelTools(srv)
}

// ServeInMemory starts the management server and connects a client to it over
// the SDK's in-memory transport. The returned session is handed to
// mcpclient.Manager.AddBuiltin.
//
// ctx scopes the handshake only: the server serves until the session is
// closed. (That is Server.Connect's contract; Server.Run would instead end
// the session when ctx is done.)
func ServeInMemory(ctx context.Context, env Env) (mcpclient.Session, error) {
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	if _, err := NewServer(env).Connect(ctx, serverTransport, nil); err != nil {
		return nil, fmt.Errorf("management server: %w", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "uniterm-mcp-client", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		return nil, fmt.Errorf("management client: %w", err)
	}
	return cs, nil
}

// mutate runs fn under the write lock.
func (s *Server) mutate(fn func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fn()
}

// changed reports a completed write to the app (no-op without a hook).
func (s *Server) changed(tool, summary, target string) {
	if s.env.Changed == nil {
		return
	}
	s.env.Changed(Change{Time: time.Now().Format(time.RFC3339), Tool: tool, Summary: summary, Target: target})
}

// annotate stamps the risk the AI frontend derives from the MCP annotations:
// read tools are readOnlyHint, delete tools destructiveHint, everything else
// is an additive write.
func annotate(tool *mcp.Tool, readOnly, destructive bool) *mcp.Tool {
	tool.Annotations = &mcp.ToolAnnotations{ReadOnlyHint: readOnly, DestructiveHint: &destructive}
	return tool
}

// recoverMiddleware turns an unexpected panic inside a tool handler into a
// tool error instead of crashing uniTerm: the go-sdk dispatches handlers on
// its own goroutines, outside net/http's recovery.
func recoverMiddleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (res mcp.Result, err error) {
		defer func() {
			if r := recover(); r != nil {
				log.Writef("mgmt: panic in %s: %v\n%s", method, r, debug.Stack())
				res = nil
				err = fmt.Errorf("internal error handling %s: %v", method, r)
			}
		}()
		return next(ctx, method, req)
	}
}
