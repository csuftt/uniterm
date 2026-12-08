package mgmt

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ys-ll/uniterm/backend/session"
)

// ── SSH tunnels ────────────────────────────────────────────────────
//
// These tools manage tunnel *definitions*. Starting and stopping stays in the
// tunnels panel; deleting a definition that is running stops it (the App's
// SaveTunnels does that).

type upstreamIn struct {
	Kind string `json:"kind,omitempty" jsonschema:"socks5 or http. Defaults to socks5."`
	Host string `json:"host" jsonschema:"Proxy host."`
	Port int    `json:"port" jsonschema:"Proxy port, 1 to 65535."`
	User string `json:"user,omitempty" jsonschema:"Proxy user name."`
	Pass string `json:"pass,omitempty" jsonschema:"Proxy password."`
}

type upstreamView struct {
	Kind    string `json:"kind"`
	Host    string `json:"host"`
	Port    int    `json:"port"`
	User    string `json:"user,omitempty"`
	HasPass bool   `json:"has_pass"`
}

type tunnelView struct {
	ID                string        `json:"id"`
	Name              string        `json:"name"`
	Mode              string        `json:"mode"`
	SSHConnID         string        `json:"ssh_conn_id"`
	SSHConnName       string        `json:"ssh_conn_name,omitempty"`
	GroupID           string        `json:"group_id,omitempty"`
	ListenHost        string        `json:"listen_host,omitempty"`
	ListenPort        int           `json:"listen_port,omitempty"`
	TargetHost        string        `json:"target_host,omitempty"`
	TargetPort        int           `json:"target_port,omitempty"`
	AutoStart         bool          `json:"auto_start"`
	AutoReconnect     bool          `json:"auto_reconnect"`
	ReconnectInterval int           `json:"reconnect_interval,omitempty"`
	ReconnectJitter   int           `json:"reconnect_jitter,omitempty"`
	Upstream          *upstreamView `json:"upstream,omitempty"`
	Status            string        `json:"status,omitempty"`
	LocalPort         int           `json:"local_port,omitempty"`
	Error             string        `json:"error,omitempty"`
}

// tunnelFields is the create shape of a tunnel; the same fields are the
// update shape, where an omitted field keeps its value.
type tunnelFields struct {
	Name              string      `json:"name,omitempty" jsonschema:"Display name. Required when creating."`
	Mode              string      `json:"mode,omitempty" jsonschema:"local (reach a target behind the SSH host through a local port) | remote (expose a local service on the SSH host) | dynamic (local SOCKS5 proxy through the SSH host). Required when creating."`
	SSHConnID         string      `json:"ssh_conn_id,omitempty" jsonschema:"Id of the saved SSH connection used as the exit host."`
	ListenHost        string      `json:"listen_host,omitempty" jsonschema:"Bind address. Default 127.0.0.1."`
	ListenPort        int         `json:"listen_port,omitempty" jsonschema:"Listening port. 0 lets the OS pick one (not for mode remote)."`
	TargetHost        string      `json:"target_host,omitempty" jsonschema:"Destination host (modes local and remote)."`
	TargetPort        int         `json:"target_port,omitempty" jsonschema:"Destination port (modes local and remote)."`
	GroupID           string      `json:"group_id,omitempty" jsonschema:"Tunnel group id from list_tunnels."`
	AutoStart         bool        `json:"auto_start,omitempty" jsonschema:"Start the tunnel when uniTerm starts."`
	AutoReconnect     bool        `json:"auto_reconnect,omitempty" jsonschema:"Reconnect automatically when the tunnel drops."`
	ReconnectInterval int         `json:"reconnect_interval,omitempty" jsonschema:"Seconds between reconnect attempts. Default 120."`
	ReconnectJitter   int         `json:"reconnect_jitter,omitempty" jsonschema:"Random +/- percentage added to the interval, 0 to 100."`
	Upstream          *upstreamIn `json:"upstream,omitempty" jsonschema:"SOCKS5/HTTP proxy the SSH host is dialed through. Replaces the current one; an omitted pass keeps the stored one when the proxy is otherwise unchanged."`
}

func tunnelGroupIndex(groups []session.TunnelGroup, id string) int {
	return slices.IndexFunc(groups, func(g session.TunnelGroup) bool { return g.ID == id })
}

func tunnelIndex(tunnels []session.Tunnel, id string) int {
	return slices.IndexFunc(tunnels, func(t session.Tunnel) bool { return t.ID == id })
}

// applyTunnelFields writes the given fields into t (empty / 0 = keep).
func applyTunnelFields(t *session.Tunnel, f *tunnelFields) {
	if v := trim(f.Name); v != "" {
		t.Name = v
	}
	if v := trim(f.Mode); v != "" {
		t.Mode = session.TunnelMode(v)
	}
	if v := trim(f.SSHConnID); v != "" {
		t.SSHConnID = v
	}
	if v := trim(f.ListenHost); v != "" {
		t.ListenHost = v
	}
	if v := trim(f.TargetHost); v != "" {
		t.TargetHost = v
	}
	if v := trim(f.GroupID); v != "" {
		t.GroupID = v
	}
	if f.ListenPort != 0 {
		t.ListenPort = f.ListenPort
	}
	if f.TargetPort != 0 {
		t.TargetPort = f.TargetPort
	}
	if f.AutoStart {
		t.AutoStart = true
	}
	if f.AutoReconnect {
		t.AutoReconnect = true
	}
	if f.ReconnectInterval != 0 {
		t.ReconnectInterval = f.ReconnectInterval
	}
	if f.ReconnectJitter != 0 {
		t.ReconnectJitter = f.ReconnectJitter
	}
	if f.Upstream != nil {
		up := &session.SocksProxy{Kind: "socks5", Host: trim(f.Upstream.Host), Port: f.Upstream.Port, User: trim(f.Upstream.User), Pass: f.Upstream.Pass}
		if k := strings.ToLower(trim(f.Upstream.Kind)); k != "" {
			up.Kind = k
		}
		// Same proxy (kind, host, port and user) with the password left out:
		// keep the stored one.
		if prev := t.Upstream; up.Pass == "" && prev != nil &&
			(session.SocksProxy{Kind: prev.Kind, Host: prev.Host, Port: prev.Port, User: prev.User}) == (session.SocksProxy{Kind: up.Kind, Host: up.Host, Port: up.Port, User: up.User}) {
			up.Pass = prev.Pass
		}
		t.Upstream = up
	}
}

// validateTunnel checks a definition against its references.
func validateTunnel(t session.Tunnel, conns []session.ConnectionConfig, groups []session.TunnelGroup) error {
	if trim(t.Name) == "" {
		return errors.New("name is required")
	}
	switch t.Mode {
	case session.TunnelLocal, session.TunnelRemote, session.TunnelDynamic:
	default:
		return fmt.Errorf("mode must be local, remote or dynamic (got %q)", t.Mode)
	}
	if i := connectionIndex(conns, t.SSHConnID); i < 0 || conns[i].Type != "ssh" {
		return fmt.Errorf("ssh_conn_id %q is not a saved SSH connection", t.SSHConnID)
	}
	if t.ListenPort < 0 || t.ListenPort > 65535 {
		return fmt.Errorf("listen_port must be between 0 and 65535 (got %d)", t.ListenPort)
	}
	if t.Mode == session.TunnelRemote && t.ListenPort == 0 {
		return errors.New("listen_port is required for mode remote")
	}
	if t.Mode != session.TunnelDynamic {
		if trim(t.TargetHost) == "" {
			return fmt.Errorf("target_host is required for mode %s", t.Mode)
		}
		if err := checkPort(t.TargetPort); err != nil {
			return fmt.Errorf("target_port: %w", err)
		}
	}
	if t.ReconnectInterval < 0 {
		return fmt.Errorf("reconnect_interval must not be negative (got %d)", t.ReconnectInterval)
	}
	if t.ReconnectJitter < 0 || t.ReconnectJitter > 100 {
		return fmt.Errorf("reconnect_jitter must be between 0 and 100 (got %d)", t.ReconnectJitter)
	}
	if t.GroupID != "" && tunnelGroupIndex(groups, t.GroupID) < 0 {
		return fmt.Errorf("tunnel group %q not found (see list_tunnels)", t.GroupID)
	}
	if up := t.Upstream; up != nil {
		if up.Kind != "socks5" && up.Kind != "http" {
			return fmt.Errorf("upstream kind must be socks5 or http (got %q)", up.Kind)
		}
		if trim(up.Host) == "" {
			return errors.New("upstream host is required")
		}
		if err := checkPort(up.Port); err != nil {
			return fmt.Errorf("upstream port: %w", err)
		}
	}
	return nil
}

func tunnelViews(tunnels []session.Tunnel, conns []session.ConnectionConfig, states []session.TunnelState) []tunnelView {
	status := map[string]session.TunnelState{}
	for _, st := range states {
		status[st.ID] = st
	}
	sshName := func(id string) string {
		if i := connectionIndex(conns, id); i >= 0 {
			return conns[i].Name
		}
		return ""
	}
	out := make([]tunnelView, 0, len(tunnels))
	for _, t := range tunnels {
		v := tunnelView{ID: t.ID, Name: t.Name, Mode: string(t.Mode), SSHConnID: t.SSHConnID, SSHConnName: sshName(t.SSHConnID),
			GroupID: t.GroupID, ListenHost: t.ListenHost, ListenPort: t.ListenPort, TargetHost: t.TargetHost, TargetPort: t.TargetPort,
			AutoStart: t.AutoStart, AutoReconnect: t.AutoReconnect, ReconnectInterval: t.ReconnectInterval, ReconnectJitter: t.ReconnectJitter}
		if t.Upstream != nil {
			v.Upstream = &upstreamView{Kind: t.Upstream.Kind, Host: t.Upstream.Host, Port: t.Upstream.Port, User: t.Upstream.User, HasPass: t.Upstream.Pass != ""}
		}
		if st, ok := status[t.ID]; ok {
			v.Status, v.LocalPort, v.Error = string(st.Status), st.LocalPort, st.Error
		}
		out = append(out, v)
	}
	return out
}

func (s *Server) registerTunnelTools(srv *mcp.Server) {
	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "list_tunnels",
		Description: "List the saved SSH tunnels with their runtime status (running, stopped, error) and the tunnel groups.",
	}, true, false), s.toolListTunnels)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "create_tunnel",
		Description: "Save an SSH tunnel definition. It is not started; start it from the tunnels panel.",
	}, false, false), s.toolCreateTunnel)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "update_tunnel",
		Description: "Change a saved tunnel's name, exit host, ports, targets, reconnect settings, group or upstream proxy, or remove fields (clear).",
	}, false, false), s.toolUpdateTunnel)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "delete_tunnels",
		Description: "Delete tunnel definitions by id. A tunnel that is running is stopped.",
	}, false, true), s.toolDeleteTunnels)
}

func (s *Server) toolListTunnels(_ context.Context, _ *mcp.CallToolRequest, _ emptyIn) (*mcp.CallToolResult, map[string]any, error) {
	data, err := s.env.LoadTunnels()
	if err != nil {
		return nil, nil, err
	}
	connData, err := s.env.LoadConnections()
	if err != nil {
		return nil, nil, err
	}
	var states []session.TunnelState
	if s.env.TunnelStates != nil {
		states = s.env.TunnelStates()
	}
	groups := []map[string]string{}
	for _, g := range data.Groups {
		groups = append(groups, map[string]string{"id": g.ID, "name": g.Name})
	}
	return nil, map[string]any{"tunnels": tunnelViews(data.Tunnels, connData.Connections, states), "groups": groups}, nil
}

func (s *Server) toolCreateTunnel(_ context.Context, _ *mcp.CallToolRequest, in tunnelFields) (*mcp.CallToolResult, map[string]any, error) {
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadTunnels()
		if err != nil {
			return err
		}
		connData, err := s.env.LoadConnections()
		if err != nil {
			return err
		}
		t := session.Tunnel{ID: newID("tun"), ListenHost: "127.0.0.1", ReconnectInterval: 120}
		applyTunnelFields(&t, &in)
		if err := validateTunnel(t, connData.Connections, data.Groups); err != nil {
			return err
		}
		t.SortOrder = nextSortOrder(data.Tunnels, func(x session.Tunnel) bool { return x.GroupID == t.GroupID }, func(x session.Tunnel) int { return x.SortOrder })
		data.Tunnels = append(data.Tunnels, t)
		if err := s.env.SaveTunnels(data); err != nil {
			return err
		}
		out = map[string]any{"tunnel": tunnelViews([]session.Tunnel{t}, connData.Connections, nil)[0]}
		s.changed("create_tunnel", fmt.Sprintf("created tunnel: %q (%s)", t.Name, t.Mode), t.ID)
		return nil
	})
	return nil, out, err
}

type updateTunnelIn struct {
	ID    string        `json:"id" jsonschema:"Tunnel id from list_tunnels"`
	Set   *tunnelFields `json:"set,omitempty" jsonschema:"Fields to change. Omitted fields keep their value."`
	Clear []string      `json:"clear,omitempty" jsonschema:"Fields to remove: upstream | upstream_pass | group | listen_host | target_host | target_port | auto_start | auto_reconnect."`
}

func (s *Server) toolUpdateTunnel(_ context.Context, _ *mcp.CallToolRequest, in updateTunnelIn) (*mcp.CallToolResult, map[string]any, error) {
	if in.Set == nil && len(in.Clear) == 0 {
		return nil, nil, errors.New("nothing to change: provide set or clear")
	}
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadTunnels()
		if err != nil {
			return err
		}
		connData, err := s.env.LoadConnections()
		if err != nil {
			return err
		}
		idx := tunnelIndex(data.Tunnels, in.ID)
		if idx < 0 {
			return fmt.Errorf("tunnel %q not found (see list_tunnels)", in.ID)
		}
		t := data.Tunnels[idx]
		if in.Set != nil {
			applyTunnelFields(&t, in.Set)
		}
		for _, k := range in.Clear {
			switch strings.ToLower(trim(k)) {
			case "upstream":
				t.Upstream = nil
			case "upstream_pass":
				if t.Upstream != nil {
					t.Upstream.Pass = ""
				}
			case "group":
				t.GroupID = ""
			case "listen_host":
				t.ListenHost = ""
			case "target_host":
				t.TargetHost = ""
			case "target_port":
				t.TargetPort = 0
			case "auto_start":
				t.AutoStart = false
			case "auto_reconnect":
				t.AutoReconnect = false
			default:
				return fmt.Errorf("clear: %q is not a removable field", k)
			}
		}
		if err := validateTunnel(t, connData.Connections, data.Groups); err != nil {
			return err
		}
		data.Tunnels[idx] = t
		if err := s.env.SaveTunnels(data); err != nil {
			return err
		}
		out = map[string]any{"tunnel": tunnelViews([]session.Tunnel{t}, connData.Connections, nil)[0]}
		s.changed("update_tunnel", fmt.Sprintf("updated tunnel: %q", t.Name), t.ID)
		return nil
	})
	return nil, out, err
}

type deleteTunnelsIn struct {
	IDs []string `json:"ids" jsonschema:"Tunnel ids from list_tunnels"`
}

func (s *Server) toolDeleteTunnels(_ context.Context, _ *mcp.CallToolRequest, in deleteTunnelsIn) (*mcp.CallToolResult, map[string]any, error) {
	if len(in.IDs) == 0 {
		return nil, nil, errors.New("ids is required")
	}
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadTunnels()
		if err != nil {
			return err
		}
		want, deleted, notFound := idSet(in.IDs), []string{}, []string{}
		kept := []session.Tunnel{}
		for _, t := range data.Tunnels {
			if want[t.ID] {
				deleted = append(deleted, t.Name)
			} else {
				kept = append(kept, t)
			}
		}
		for _, id := range in.IDs {
			if tunnelIndex(data.Tunnels, id) < 0 {
				notFound = append(notFound, id)
			}
		}
		if len(deleted) == 0 {
			out = map[string]any{"deleted": deleted, "not_found": notFound}
			return nil
		}
		data.Tunnels = kept
		if err := s.env.SaveTunnels(data); err != nil {
			return err
		}
		out = map[string]any{"deleted": deleted, "not_found": notFound}
		s.changed("delete_tunnels", fmt.Sprintf("deleted tunnels: %s", strings.Join(deleted, ", ")), in.IDs[0])
		return nil
	})
	return nil, out, err
}
