package mgmt

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/ys-ll/uniterm/backend/session"
)

func quickIDs(cmds []quickCommandView) []string {
	out := make([]string, 0, len(cmds))
	for _, c := range cmds {
		out = append(out, c.ID)
	}
	return out
}

func TestQuickCommandsLifecycle(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()
	g := ok(t)(s.toolCreateCommandGroup(ctx, nil, nameOnlyIn{Name: "DB"}))["group"].(map[string]any)["id"].(string)
	out := ok(t)(s.toolCreateQuickCommands(ctx, nil, createQuickCommandsIn{Commands: []quickCommandFields{
		{Name: "keys", Command: "KEYS *", GroupID: g, Remark: "scan"},
		{Name: "info", Command: "INFO", GroupID: g},
		{Command: "uptime"},
	}}))
	created := out["commands"].([]quickCommandView)
	if len(created) != 3 || created[0].SortOrder != 0 || created[1].SortOrder != 1 || created[2].GroupID != "" {
		t.Fatalf("created = %+v", created)
	}
	if f.quick.Commands[0].SortOrder != 0 || f.quick.Commands[1].SortOrder != 1 {
		t.Errorf("stored sort orders = %+v", f.quick.Commands)
	}

	list := ok(t)(s.toolListQuickCommands(ctx, nil, listQuickCommandsIn{}))
	groups := list["groups"].([]quickCommandGroupView)
	if len(groups) != 1 || groups[0].Name != "DB" || len(groups[0].Commands) != 2 || len(list["ungrouped"].([]quickCommandView)) != 1 {
		t.Fatalf("list = %+v", list)
	}

	// Move the ungrouped command in front of "keys": the group is renumbered.
	uptime := created[2].ID
	moved := ok(t)(s.toolUpdateQuickCommand(ctx, nil, updateQuickCommandIn{ID: uptime, GroupID: g, BeforeID: created[0].ID}))["command"].(quickCommandView)
	if moved.SortOrder != 0 {
		t.Errorf("moved sort order = %d", moved.SortOrder)
	}
	if f.quick.Commands[2].SortOrder != 0 || f.quick.Commands[0].SortOrder != 1 || f.quick.Commands[1].SortOrder != 2 {
		t.Errorf("renumbered = %+v", f.quick.Commands)
	}
	if got := quickIDs(ok(t)(s.toolListQuickCommands(ctx, nil, listQuickCommandsIn{GroupID: g}))["groups"].([]quickCommandGroupView)[0].Commands); !slices.Equal(got, []string{uptime, created[0].ID, created[1].ID}) {
		t.Errorf("display order = %v", got)
	}

	// Search hides groups without a match.
	if got := ok(t)(s.toolListQuickCommands(ctx, nil, listQuickCommandsIn{Search: "info"}))["groups"].([]quickCommandGroupView); len(got) != 1 || len(got[0].Commands) != 1 {
		t.Errorf("search = %+v", got)
	}

	ok(t)(s.toolUpdateQuickCommand(ctx, nil, updateQuickCommandIn{ID: created[0].ID, Command: "SCAN 0", Ungroup: true, Clear: []string{"remark"}}))
	if c := f.quick.Commands[0]; c.Command != "SCAN 0" || c.GroupID != "" || c.Remark != "" {
		t.Errorf("update = %+v", c)
	}
	ok(t)(s.toolRenameCommandGroup(ctx, nil, renameCommandGroupIn{GroupID: g, Name: "Redis"}))
	out = ok(t)(s.toolDeleteCommandGroup(ctx, nil, deleteCommandGroupIn{GroupID: g, Commands: "delete"}))
	// "info" and the moved-in "uptime" were in the group; "keys" left it before.
	if len(f.quick.Groups) != 0 || len(f.quick.Commands) != 1 || f.quick.Commands[0].ID != created[0].ID {
		t.Errorf("delete group: groups=%d commands=%+v", len(f.quick.Groups), f.quick.Commands)
	}
	if deleted := out["deleted_commands"].([]string); len(deleted) != 2 {
		t.Errorf("deleted_commands = %v", deleted)
	}

	if _, _, err := s.toolCreateQuickCommands(ctx, nil, createQuickCommandsIn{Commands: []quickCommandFields{{Command: "x", GroupID: "ghost"}}}); err == nil {
		t.Fatal("unknown group must fail")
	}
	if _, _, err := s.toolCreateQuickCommands(ctx, nil, createQuickCommandsIn{Commands: []quickCommandFields{{Name: "x"}}}); err == nil {
		t.Fatal("missing command text must fail")
	}
	ok(t)(s.toolDeleteQuickCommands(ctx, nil, deleteQuickCommandsIn{IDs: []string{created[0].ID, "ghost"}}))
	if len(f.quick.Commands) != 0 {
		t.Errorf("commands left = %d", len(f.quick.Commands))
	}
}

func TestIdentityLifecycle(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()
	out := ok(t)(s.toolCreateIdentity(ctx, nil, identityFields{Name: "root", Username: "root", Password: "ROOTPW"}))
	id := out["identity"].(identityView)
	if !strings.HasPrefix(id.ID, "id-") || id.AuthType != "password" || !id.HasPassword {
		t.Errorf("created = %+v", id)
	}
	assertNoSecret(t, out, "ROOTPW")

	ok(t)(s.toolCreateConnection(ctx, nil, connectionFields{Name: "web", Type: "ssh", Host: "h", Auth: &authIn{Type: "identity", IdentityID: id.ID}}))
	list := ok(t)(s.toolListIdentities(ctx, nil, emptyIn{}))
	views := list["identities"].([]identityView)
	if len(views) != 1 || len(views[0].UsedBy) != 1 || views[0].UsedBy[0].Name != "web" {
		t.Errorf("used_by = %+v", views)
	}
	assertNoSecret(t, list, "ROOTPW")

	ok(t)(s.toolUpdateIdentity(ctx, nil, updateIdentityIn{ID: id.ID, Set: &identityFields{Name: "superuser"}}))
	if i := f.ids.Identities[0]; i.Name != "superuser" || i.Password != "ROOTPW" {
		t.Errorf("rename must keep the password: name=%s kept=%v", i.Name, i.Password == "ROOTPW")
	}
	if err := fail(t)(s.toolUpdateIdentity(ctx, nil, updateIdentityIn{ID: id.ID, Set: &identityFields{AuthType: "keyText"}})); !strings.Contains(err.Error(), "needs key_content") {
		t.Errorf("switching to keyText without material = %v", err)
	}
	ok(t)(s.toolUpdateIdentity(ctx, nil, updateIdentityIn{ID: id.ID, Set: &identityFields{AuthType: "key", KeyPath: "/k", Password: "pass"}}))
	if i := f.ids.Identities[0]; i.AuthType != "key" || i.KeyPath != "/k" || i.Password != "pass" {
		t.Errorf("switch to key: auth=%s key=%s", i.AuthType, i.KeyPath)
	}
	if err := fail(t)(s.toolUpdateIdentity(ctx, nil, updateIdentityIn{ID: id.ID, Clear: []string{"key_path"}})); !strings.Contains(err.Error(), "change set.auth_type") {
		t.Errorf("clearing key_path of a key identity = %v", err)
	}

	// Add a password identity without a credential (asked at connect time).
	f.ids.Identities = append(f.ids.Identities, session.Identity{ID: "id-empty", Name: "nopass", AuthType: "password"})
	out = ok(t)(s.toolDeleteIdentities(ctx, nil, deleteIdentitiesIn{IDs: []string{id.ID, "ghost"}}))
	if dangling := out["dangling_connections"].([]refUser); len(dangling) != 1 || dangling[0].Name != "web" {
		t.Errorf("dangling = %+v", dangling)
	}
	if nf := out["not_found"].([]string); !slices.Equal(nf, []string{"ghost"}) {
		t.Errorf("not_found = %v", nf)
	}
	if len(f.ids.Identities) != 1 || f.ids.Identities[0].ID != "id-empty" {
		t.Errorf("identities left = %+v", f.ids.Identities)
	}
	assertNoSecret(t, f.changes, "ROOTPW", "pass")
}

func TestProxyLifecycle(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()
	out := ok(t)(s.toolCreateProxy(ctx, nil, proxyFields{Name: "office", Host: "proxy.corp", Port: 1080, Pass: "PROXYPASS"}))
	p := out["proxy"].(proxyView)
	if !strings.HasPrefix(p.ID, "px-") || p.Kind != "socks5" || !p.Enabled || !p.HasPass {
		t.Errorf("created = %+v", p)
	}
	assertNoSecret(t, out, "PROXYPASS")

	ok(t)(s.toolCreateConnection(ctx, nil, connectionFields{Name: "web", Type: "ssh", Host: "h", ProxyID: p.ID}))
	views := ok(t)(s.toolListProxies(ctx, nil, emptyIn{}))["proxies"].([]proxyView)
	if len(views) != 1 || len(views[0].UsedBy) != 1 || !views[0].HasPass {
		t.Errorf("list = %+v", views)
	}

	ok(t)(s.toolUpdateProxy(ctx, nil, updateProxyIn{ID: p.ID, Set: &proxyFields{Kind: "http", Enabled: new(bool)}}))
	if got := f.px.Proxies[0]; got.Kind != "http" || got.Enabled == nil || *got.Enabled || got.Pass != "PROXYPASS" {
		t.Errorf("update: kind=%s enabled=%v passKept=%v", got.Kind, got.Enabled != nil && *got.Enabled, got.Pass == "PROXYPASS")
	}
	ok(t)(s.toolUpdateProxy(ctx, nil, updateProxyIn{ID: p.ID, Clear: []string{"pass"}}))
	if f.px.Proxies[0].Pass != "" {
		t.Errorf("clear pass failed")
	}
	if _, _, err := s.toolCreateProxy(ctx, nil, proxyFields{Name: "bad", Host: "h", Port: 70000}); err == nil {
		t.Fatal("invalid port must fail")
	}
	if _, _, err := s.toolCreateProxy(ctx, nil, proxyFields{Name: "bad", Host: "h"}); err == nil {
		t.Fatal("missing port must fail")
	}
	out = ok(t)(s.toolDeleteProxies(ctx, nil, deleteProxiesIn{IDs: []string{p.ID}}))
	if dangling := out["dangling_connections"].([]refUser); len(dangling) != 1 || dangling[0].Name != "web" {
		t.Errorf("dangling = %+v", dangling)
	}
}

func TestTunnelLifecycle(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()
	ok(t)(s.toolCreateConnections(ctx, nil, createConnectionsIn{Connections: []connectionFields{
		{Name: "exit", Type: "ssh", Host: "e"}, {Name: "db", Type: "database", Host: "d", Options: map[string]any{"dbType": "mysql"}},
	}}))
	exit := f.conns.Connections[0].ID

	for _, in := range []tunnelFields{
		{Name: "x", Mode: "local", SSHConnID: "db-id", ListenPort: 8080, TargetHost: "h", TargetPort: 80},
		{Name: "x", Mode: "local", SSHConnID: exit, ListenPort: 8080},
		{Name: "x", Mode: "remote", SSHConnID: exit},
		{Name: "x", Mode: "socks", SSHConnID: exit},
		{Mode: "local", SSHConnID: exit, ListenPort: 1, TargetHost: "h", TargetPort: 1},
	} {
		if _, _, err := s.toolCreateTunnel(ctx, nil, in); err == nil {
			t.Errorf("%+v must be rejected", in)
		}
	}
	// Point the first case at the database connection's real id.
	if _, _, err := s.toolCreateTunnel(ctx, nil, tunnelFields{Name: "x", Mode: "local", SSHConnID: f.conns.Connections[1].ID, ListenPort: 1, TargetHost: "h", TargetPort: 1}); err == nil {
		t.Fatal("a database connection cannot be a tunnel exit")
	}

	out := ok(t)(s.toolCreateTunnel(ctx, nil, tunnelFields{Name: "db-forward", Mode: "local", SSHConnID: exit, ListenPort: 15432, TargetHost: "db.internal", TargetPort: 5432,
		Upstream: &upstreamIn{Host: "proxy", Port: 1080, Pass: "UPSTREAMPASS"}}))
	tv := out["tunnel"].(tunnelView)
	if tv.ListenHost != "127.0.0.1" || tv.SSHConnName != "exit" || tv.Upstream == nil || !tv.Upstream.HasPass || !strings.HasPrefix(tv.ID, "tun-") {
		t.Errorf("created = %+v", tv)
	}
	assertNoSecret(t, out, "UPSTREAMPASS")

	f.states = []session.TunnelState{{ID: tv.ID, Status: session.TunnelRunning, LocalPort: 15432}}
	list := ok(t)(s.toolListTunnels(ctx, nil, emptyIn{}))
	got := list["tunnels"].([]tunnelView)[0]
	if got.Status != "running" || got.LocalPort != 15432 || f.tun.Tunnels[0].ReconnectInterval != 120 {
		t.Errorf("list = %+v", got)
	}
	assertNoSecret(t, list, "UPSTREAMPASS")

	// Same proxy, pass omitted: kept. Different proxy: dropped.
	ok(t)(s.toolUpdateTunnel(ctx, nil, updateTunnelIn{ID: tv.ID, Set: &tunnelFields{Name: "renamed", Upstream: &upstreamIn{Host: "proxy", Port: 1080}}}))
	if f.tun.Tunnels[0].Upstream.Pass != "UPSTREAMPASS" || f.tun.Tunnels[0].Name != "renamed" {
		t.Errorf("upstream pass must be kept for the same proxy")
	}
	ok(t)(s.toolUpdateTunnel(ctx, nil, updateTunnelIn{ID: tv.ID, Set: &tunnelFields{Upstream: &upstreamIn{Kind: "http", Host: "other", Port: 3128}}}))
	if up := f.tun.Tunnels[0].Upstream; up.Kind != "http" || up.Pass != "" {
		t.Errorf("a new proxy must not inherit the password: kind=%s", up.Kind)
	}
	if err := fail(t)(s.toolUpdateTunnel(ctx, nil, updateTunnelIn{ID: tv.ID, Clear: []string{"target_host"}})); !strings.Contains(err.Error(), "target_host is required") {
		t.Errorf("removing the target of a local tunnel = %v", err)
	}
	out = ok(t)(s.toolDeleteTunnels(ctx, nil, deleteTunnelsIn{IDs: []string{tv.ID, "ghost"}}))
	if len(f.tun.Tunnels) != 0 || len(out["not_found"].([]string)) != 1 {
		t.Errorf("delete: tunnels=%d out=%v", len(f.tun.Tunnels), out)
	}
}
