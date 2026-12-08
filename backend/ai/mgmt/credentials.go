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

// ── Identities ─────────────────────────────────────────────────────
//
// An identity is a reusable login (username + password or key). A connection
// with auth type identity references it by id and resolves the credentials at
// connect time.

type identityView struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Username      string    `json:"username,omitempty"`
	AuthType      string    `json:"auth_type"`
	KeyPath       string    `json:"key_path,omitempty"`
	HasPassword   bool      `json:"has_password"`
	HasKeyContent bool      `json:"has_key_content"`
	UsedBy        []refUser `json:"used_by,omitempty"`
}

type identityFields struct {
	Name       string `json:"name,omitempty" jsonschema:"Display name. Required when creating."`
	Username   string `json:"username,omitempty" jsonschema:"Login name a connection inherits when it has no user of its own."`
	AuthType   string `json:"auth_type,omitempty" jsonschema:"password | key | keyText. Defaults to password."`
	Password   string `json:"password,omitempty" jsonschema:"Password or key passphrase. An empty password is asked for at connect time."`
	KeyPath    string `json:"key_path,omitempty" jsonschema:"Private key file on this machine (auth_type key)."`
	KeyContent string `json:"key_content,omitempty" jsonschema:"Private key text in PEM form (auth_type keyText)."`
}

// applyIdentityFields updates an identity's login. On update an omitted
// secret keeps its stored value unless the auth type changes.
func applyIdentityFields(id *session.Identity, f *identityFields, creating bool) error {
	if v := trim(f.Name); v != "" {
		id.Name = v
	}
	if creating {
		id.Username = trim(f.Username)
	} else if v := trim(f.Username); v != "" {
		id.Username = v
	}
	prevType, prevPassword, prevKeyPath, prevKeyContent := id.AuthType, id.Password, id.KeyPath, id.KeyContent
	t := trim(f.AuthType)
	if t == "" {
		t = prevType
	}
	if t == "" {
		t = "password"
	}
	if t != "password" && t != "key" && t != "keyText" {
		return fmt.Errorf("auth_type must be password, key or keyText (got %q)", f.AuthType)
	}
	keep := func(v, prev string) string {
		if v != "" || creating || t != prevType {
			return v
		}
		return prev
	}
	id.AuthType, id.Password, id.KeyPath, id.KeyContent = t, "", "", ""
	switch t {
	case "password":
		if f.KeyPath != "" || f.KeyContent != "" {
			return errors.New("auth_type password does not use key_path or key_content")
		}
		id.Password = keep(f.Password, prevPassword)
	case "key":
		if f.KeyContent != "" {
			return errors.New("auth_type key does not use key_content")
		}
		id.KeyPath = keep(f.KeyPath, prevKeyPath)
		id.Password = keep(f.Password, prevPassword) // key passphrase
		if id.KeyPath == "" {
			return errors.New("auth_type key needs key_path")
		}
	case "keyText":
		if f.KeyPath != "" {
			return errors.New("auth_type keyText does not use key_path")
		}
		id.KeyContent = keep(f.KeyContent, prevKeyContent)
		id.Password = keep(f.Password, prevPassword) // key passphrase
		if id.KeyContent == "" {
			return errors.New("auth_type keyText needs key_content")
		}
	}
	if trim(id.Name) == "" {
		return errors.New("name is required")
	}
	return nil
}

func (s *Server) registerIdentityTools(srv *mcp.Server) {
	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "list_identities",
		Description: "List the saved identities (username plus password or key) without their credentials, and the connections that reference each one.",
	}, true, false), s.toolListIdentities)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "create_identity",
		Description: "Save an identity a connection can reference with auth.type=identity.",
	}, false, false), s.toolCreateIdentity)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "update_identity",
		Description: "Change an identity's name, username, auth type or credentials. An omitted password or key keeps its stored value unless auth_type changes; use clear to remove one.",
	}, false, false), s.toolUpdateIdentity)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "delete_identities",
		Description: "Delete identities by id. Connections referencing one are listed in dangling_connections; they keep the reference and will fail to connect until it is fixed.",
	}, false, true), s.toolDeleteIdentities)
}

func identityViews(ids []session.Identity, conns []session.ConnectionConfig) []identityView {
	out := make([]identityView, 0, len(ids))
	for _, id := range ids {
		v := identityView{ID: id.ID, Name: id.Name, Username: id.Username, AuthType: id.AuthType, KeyPath: id.KeyPath,
			HasPassword: id.Password != "", HasKeyContent: id.KeyContent != ""}
		for _, c := range conns {
			if c.IdentityId == id.ID {
				v.UsedBy = append(v.UsedBy, refUser{Kind: "connection", ID: c.ID, Name: c.Name})
			}
		}
		out = append(out, v)
	}
	return out
}

func (s *Server) toolListIdentities(_ context.Context, _ *mcp.CallToolRequest, _ emptyIn) (*mcp.CallToolResult, map[string]any, error) {
	data, err := s.env.LoadIdentities()
	if err != nil {
		return nil, nil, err
	}
	connData, err := s.env.LoadConnections()
	if err != nil {
		return nil, nil, err
	}
	return nil, map[string]any{"identities": identityViews(data.Identities, connData.Connections)}, nil
}

func (s *Server) toolCreateIdentity(_ context.Context, _ *mcp.CallToolRequest, in identityFields) (*mcp.CallToolResult, map[string]any, error) {
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadIdentities()
		if err != nil {
			return err
		}
		id := session.Identity{ID: newID("id")}
		if err := applyIdentityFields(&id, &in, true); err != nil {
			return err
		}
		data.Identities = append(data.Identities, id)
		if err := s.env.SaveIdentities(data); err != nil {
			return err
		}
		views := identityViews([]session.Identity{id}, nil)
		out = map[string]any{"identity": views[0]}
		s.changed("create_identity", fmt.Sprintf("created identity: %q", id.Name), id.ID)
		return nil
	})
	return nil, out, err
}

type updateIdentityIn struct {
	ID    string          `json:"id" jsonschema:"Identity id from list_identities"`
	Set   *identityFields `json:"set,omitempty" jsonschema:"Fields to change. Omitted fields keep their value."`
	Clear []string        `json:"clear,omitempty" jsonschema:"Fields to remove: password | key_path | key_content."`
}

func (s *Server) toolUpdateIdentity(_ context.Context, _ *mcp.CallToolRequest, in updateIdentityIn) (*mcp.CallToolResult, map[string]any, error) {
	if in.Set == nil && len(in.Clear) == 0 {
		return nil, nil, errors.New("nothing to change: provide set or clear")
	}
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadIdentities()
		if err != nil {
			return err
		}
		idx := slices.IndexFunc(data.Identities, func(id session.Identity) bool { return id.ID == in.ID })
		if idx < 0 {
			return fmt.Errorf("identity %q not found (see list_identities)", in.ID)
		}
		id := data.Identities[idx]
		if in.Set != nil {
			if err := applyIdentityFields(&id, in.Set, false); err != nil {
				return err
			}
		}
		for _, k := range in.Clear {
			switch strings.ToLower(trim(k)) {
			case "password":
				id.Password = ""
			case "key_path":
				if id.AuthType == "key" {
					return errors.New("auth_type key needs key_path: change set.auth_type as well")
				}
				id.KeyPath = ""
			case "key_content":
				if id.AuthType == "keyText" {
					return errors.New("auth_type keyText needs key_content: change set.auth_type as well")
				}
				id.KeyContent = ""
			default:
				return fmt.Errorf("clear: %q is not a removable field (password, key_path or key_content)", k)
			}
		}
		data.Identities[idx] = id
		if err := s.env.SaveIdentities(data); err != nil {
			return err
		}
		views := identityViews([]session.Identity{id}, nil)
		out = map[string]any{"identity": views[0]}
		s.changed("update_identity", fmt.Sprintf("updated identity: %q", id.Name), id.ID)
		return nil
	})
	return nil, out, err
}

type deleteIdentitiesIn struct {
	IDs []string `json:"ids" jsonschema:"Identity ids from list_identities"`
}

func (s *Server) toolDeleteIdentities(_ context.Context, _ *mcp.CallToolRequest, in deleteIdentitiesIn) (*mcp.CallToolResult, map[string]any, error) {
	if len(in.IDs) == 0 {
		return nil, nil, errors.New("ids is required")
	}
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadIdentities()
		if err != nil {
			return err
		}
		connData, err := s.env.LoadConnections()
		if err != nil {
			return err
		}
		want, deleted, notFound := idSet(in.IDs), []string{}, []string{}
		kept := []session.Identity{}
		for _, id := range data.Identities {
			if want[id.ID] {
				deleted = append(deleted, id.Name)
			} else {
				kept = append(kept, id)
			}
		}
		for _, id := range in.IDs {
			if !slices.ContainsFunc(data.Identities, func(idn session.Identity) bool { return idn.ID == id }) {
				notFound = append(notFound, id)
			}
		}
		if len(deleted) == 0 {
			out = map[string]any{"deleted": deleted, "not_found": notFound}
			return nil
		}
		data.Identities = kept
		if err := s.env.SaveIdentities(data); err != nil {
			return err
		}
		dangling := []refUser{}
		for _, c := range connData.Connections {
			if want[c.IdentityId] {
				dangling = append(dangling, refUser{Kind: "connection", ID: c.ID, Name: c.Name})
			}
		}
		out = map[string]any{"deleted": deleted, "not_found": notFound, "dangling_connections": dangling}
		s.changed("delete_identities", fmt.Sprintf("deleted identities: %s", strings.Join(deleted, ", ")), in.IDs[0])
		return nil
	})
	return nil, out, err
}

// ── Proxies ────────────────────────────────────────────────────────

type proxyView struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Kind    string    `json:"kind"`
	Host    string    `json:"host"`
	Port    int       `json:"port"`
	User    string    `json:"user,omitempty"`
	Enabled bool      `json:"enabled"`
	HasPass bool      `json:"has_pass"`
	UsedBy  []refUser `json:"used_by,omitempty"`
}

type proxyFields struct {
	Name    string `json:"name,omitempty" jsonschema:"Display name. Required when creating."`
	Kind    string `json:"kind,omitempty" jsonschema:"socks5 or http. Defaults to socks5."`
	Host    string `json:"host,omitempty" jsonschema:"Proxy host. Required when creating."`
	Port    int    `json:"port,omitempty" jsonschema:"Proxy port, 1 to 65535. Required when creating."`
	User    string `json:"user,omitempty" jsonschema:"Proxy user name."`
	Pass    string `json:"pass,omitempty" jsonschema:"Proxy password."`
	Enabled *bool  `json:"enabled,omitempty" jsonschema:"A disabled proxy is skipped and its connections dial directly. Defaults to true."`
}

func proxyEnabled(p session.Proxy) bool { return p.Enabled == nil || *p.Enabled }

func proxyViews(px []session.Proxy, conns []session.ConnectionConfig) []proxyView {
	out := make([]proxyView, 0, len(px))
	for _, p := range px {
		v := proxyView{ID: p.ID, Name: p.Name, Kind: p.Kind, Host: p.Host, Port: p.Port, User: p.User, Enabled: proxyEnabled(p), HasPass: p.Pass != ""}
		for _, c := range conns {
			if c.ProxyId == p.ID {
				v.UsedBy = append(v.UsedBy, refUser{Kind: "connection", ID: c.ID, Name: c.Name})
			}
		}
		out = append(out, v)
	}
	return out
}

func (s *Server) registerProxyTools(srv *mcp.Server) {
	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "list_proxies",
		Description: "List the saved SOCKS5/HTTP proxies without their passwords, and the connections that use each one.",
	}, true, false), s.toolListProxies)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "create_proxy",
		Description: "Save a proxy a connection can reference with proxy_id.",
	}, false, false), s.toolCreateProxy)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "update_proxy",
		Description: "Change a proxy. An omitted pass keeps the stored one; use clear to remove the user or the password.",
	}, false, false), s.toolUpdateProxy)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "delete_proxies",
		Description: "Delete proxies by id. Connections referencing one are listed in dangling_connections; they keep the reference and will fail to connect until it is fixed.",
	}, false, true), s.toolDeleteProxies)
}

func (s *Server) toolListProxies(_ context.Context, _ *mcp.CallToolRequest, _ emptyIn) (*mcp.CallToolResult, map[string]any, error) {
	data, err := s.env.LoadProxies()
	if err != nil {
		return nil, nil, err
	}
	connData, err := s.env.LoadConnections()
	if err != nil {
		return nil, nil, err
	}
	return nil, map[string]any{"proxies": proxyViews(data.Proxies, connData.Connections)}, nil
}

func (s *Server) toolCreateProxy(_ context.Context, _ *mcp.CallToolRequest, in proxyFields) (*mcp.CallToolResult, map[string]any, error) {
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadProxies()
		if err != nil {
			return err
		}
		// A proxy is enabled until the user disables it (nil also means enabled
		// for old records; set it explicitly so the view is unambiguous).
		enabled := true
		p := session.Proxy{ID: newID("px"), Kind: "socks5", Enabled: &enabled}
		if err := applyProxyFields(&p, &in); err != nil {
			return err
		}
		if trim(p.Name) == "" {
			return errors.New("name is required")
		}
		if trim(p.Host) == "" {
			return errors.New("host is required")
		}
		if p.Port == 0 {
			return errors.New("port is required")
		}
		data.Proxies = append(data.Proxies, p)
		if err := s.env.SaveProxies(data); err != nil {
			return err
		}
		views := proxyViews([]session.Proxy{p}, nil)
		out = map[string]any{"proxy": views[0]}
		s.changed("create_proxy", fmt.Sprintf("created proxy: %q", p.Name), p.ID)
		return nil
	})
	return nil, out, err
}

// applyProxyFields writes the given fields into p (0 / empty = keep).
func applyProxyFields(p *session.Proxy, f *proxyFields) error {
	if v := trim(f.Name); v != "" {
		p.Name = v
	}
	if v := strings.ToLower(trim(f.Kind)); v != "" {
		if v != "socks5" && v != "http" {
			return fmt.Errorf("kind must be socks5 or http (got %q)", f.Kind)
		}
		p.Kind = v
	}
	if v := trim(f.Host); v != "" {
		p.Host = v
	}
	if f.Port != 0 {
		if err := checkPort(f.Port); err != nil {
			return err
		}
		p.Port = f.Port
	}
	if v := trim(f.User); v != "" {
		p.User = v
	}
	if f.Pass != "" {
		p.Pass = f.Pass
	}
	if f.Enabled != nil {
		enabled := *f.Enabled
		p.Enabled = &enabled
	}
	return nil
}

type updateProxyIn struct {
	ID    string       `json:"id" jsonschema:"Proxy id from list_proxies"`
	Set   *proxyFields `json:"set,omitempty" jsonschema:"Fields to change. Omitted fields keep their value."`
	Clear []string     `json:"clear,omitempty" jsonschema:"Fields to remove: user | pass."`
}

func (s *Server) toolUpdateProxy(_ context.Context, _ *mcp.CallToolRequest, in updateProxyIn) (*mcp.CallToolResult, map[string]any, error) {
	if in.Set == nil && len(in.Clear) == 0 {
		return nil, nil, errors.New("nothing to change: provide set or clear")
	}
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadProxies()
		if err != nil {
			return err
		}
		idx := slices.IndexFunc(data.Proxies, func(p session.Proxy) bool { return p.ID == in.ID })
		if idx < 0 {
			return fmt.Errorf("proxy %q not found (see list_proxies)", in.ID)
		}
		p := data.Proxies[idx]
		if in.Set != nil {
			if err := applyProxyFields(&p, in.Set); err != nil {
				return err
			}
		}
		for _, k := range in.Clear {
			switch strings.ToLower(trim(k)) {
			case "user":
				p.User = ""
			case "pass":
				p.Pass = ""
			default:
				return fmt.Errorf("clear: %q is not a removable field (user or pass)", k)
			}
		}
		data.Proxies[idx] = p
		if err := s.env.SaveProxies(data); err != nil {
			return err
		}
		views := proxyViews([]session.Proxy{p}, nil)
		out = map[string]any{"proxy": views[0]}
		s.changed("update_proxy", fmt.Sprintf("updated proxy: %q", p.Name), p.ID)
		return nil
	})
	return nil, out, err
}

type deleteProxiesIn struct {
	IDs []string `json:"ids" jsonschema:"Proxy ids from list_proxies"`
}

func (s *Server) toolDeleteProxies(_ context.Context, _ *mcp.CallToolRequest, in deleteProxiesIn) (*mcp.CallToolResult, map[string]any, error) {
	if len(in.IDs) == 0 {
		return nil, nil, errors.New("ids is required")
	}
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadProxies()
		if err != nil {
			return err
		}
		connData, err := s.env.LoadConnections()
		if err != nil {
			return err
		}
		want, deleted, notFound := idSet(in.IDs), []string{}, []string{}
		kept := []session.Proxy{}
		for _, p := range data.Proxies {
			if want[p.ID] {
				deleted = append(deleted, p.Name)
			} else {
				kept = append(kept, p)
			}
		}
		for _, id := range in.IDs {
			if !slices.ContainsFunc(data.Proxies, func(p session.Proxy) bool { return p.ID == id }) {
				notFound = append(notFound, id)
			}
		}
		if len(deleted) == 0 {
			out = map[string]any{"deleted": deleted, "not_found": notFound}
			return nil
		}
		data.Proxies = kept
		if err := s.env.SaveProxies(data); err != nil {
			return err
		}
		dangling := []refUser{}
		for _, c := range connData.Connections {
			if want[c.ProxyId] {
				dangling = append(dangling, refUser{Kind: "connection", ID: c.ID, Name: c.Name})
			}
		}
		out = map[string]any{"deleted": deleted, "not_found": notFound, "dangling_connections": dangling}
		s.changed("delete_proxies", fmt.Sprintf("deleted proxies: %s", strings.Join(deleted, ", ")), in.IDs[0])
		return nil
	})
	return nil, out, err
}
