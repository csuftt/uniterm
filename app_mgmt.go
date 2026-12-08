package main

import (
	"context"

	"github.com/ys-ll/uniterm/backend/ai/mcpclient"
	"github.com/ys-ll/uniterm/backend/ai/mgmt"
	"github.com/ys-ll/uniterm/backend/log"
	"github.com/ys-ll/uniterm/backend/session"
	"github.com/ys-ll/uniterm/backend/store"
)

// Management MCP tools (backend/ai/mgmt): uniTerm's own configuration as
// tools for the built-in AI's management session. The server lives in this
// process, is reached over the SDK's in-memory transport and shows up in the
// AI panel as the built-in connection "uniterm_manage"
// (mcp__uniterm_manage__<tool>). Desktop only: the server build's gateway
// must never expose config mutation.
func (a *App) registerManagementTools(mgr *mcpclient.Manager) {
	if serverMode {
		return
	}
	env := mgmt.Env{
		LoadConnections:   a.LoadConnections,
		SaveConnections:   a.SaveConnections, // emits store:connections:changed + auto-sync
		LoadQuickCommands: a.LoadQuickCommands,
		SaveQuickCommands: func(d store.QuickCommandData) error {
			if err := a.SaveQuickCommands(d); err != nil {
				return err
			}
			// SaveQuickCommands only triggers auto-sync; tell the open UI.
			a.emit("store:quickCommands:changed", d)
			return nil
		},
		LoadIdentities: a.LoadIdentities,
		SaveIdentities: func(d session.IdentityStoreData) error {
			if err := a.SaveIdentities(d); err != nil {
				return err
			}
			a.emit("store:identities:changed", d)
			return nil
		},
		LoadProxies: a.LoadProxies,
		SaveProxies: func(d session.ProxyStoreData) error {
			if err := a.SaveProxies(d); err != nil {
				return err
			}
			a.emit("store:proxies:changed", d)
			return nil
		},
		LoadTunnels:    a.LoadTunnels, // SaveTunnels already emits store:tunnels:changed
		SaveTunnels:    a.SaveTunnels,
		TunnelStates:   a.ListTunnelStates,
		TestConnection: a.TestConnection,
		Changed:        func(c mgmt.Change) { a.emit("mgmt:changed", c) },
	}
	// The context scopes the connect handshake only. The server serves until
	// its session is closed (the manager's CloseAll); the SDK keeps a
	// Connect-ed server alive regardless of the context, Run would not.
	cs, err := mgmt.ServeInMemory(context.Background(), env)
	if err != nil {
		log.Writef("mgmt: management tools unavailable: %v", err)
		return
	}
	if err := mgr.AddBuiltin(context.Background(), mgmt.ServerName, cs); err != nil {
		log.Writef("mgmt: register management tools: %v", err)
	}
}
