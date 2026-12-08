package mgmt

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/ys-ll/uniterm/backend/session"
)

func TestCreateConnectionAppliesTypeDefaults(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()

	out := ok(t)(s.toolCreateConnection(ctx, nil, connectionFields{
		Name: " web-1 ", Type: " SSH ", Host: "10.0.0.1", User: "root", Path: "生产/应用",
		Auth: &authIn{Password: "pw"}, Remark: "note",
	}))
	c, detail := f.conns.Connections[0], out["connections"].([]connectionDetail)[0]
	if c.Type != "ssh" || c.Name != "web-1" || c.Port != 22 || c.AuthType != "password" || c.Password != "pw" || !strings.HasPrefix(c.ID, "conn-") {
		t.Errorf("config = id:%s type:%s name:%s port:%d auth:%s", c.ID, c.Type, c.Name, c.Port, c.AuthType)
	}
	if p := groupPath(f.conns.Groups, deref(c.GroupId)); p != "生产/应用" || len(f.conns.Groups) != 2 {
		t.Errorf("path = %q groups = %+v", p, f.conns.Groups)
	}
	if detail.Port != 22 || detail.GroupPath != "生产/应用" || !detail.Auth.HasPassword || detail.Remark != "note" {
		t.Errorf("detail = %+v", detail)
	}

	out = ok(t)(s.toolCreateConnection(ctx, nil, connectionFields{
		Name: "db", Type: "database", Host: "db.internal", User: "app",
		Options: map[string]any{"dbType": "postgres", "dbName": "order"},
	}))
	if c := f.conns.Connections[1]; c.Port != 5432 || c.DBType != "postgres" || c.DBName != "order" {
		t.Errorf("database defaults: port=%d dbType=%s dbName=%s", c.Port, c.DBType, c.DBName)
	}
	if detail := out["connections"].([]connectionDetail)[0]; detail.Options["dbName"] != "order" {
		t.Errorf("detail options = %v", detail.Options)
	}

	ok(t)(s.toolCreateConnection(ctx, nil, connectionFields{Name: "win", Type: "rdp", Host: "10.0.0.9", User: "admin", Options: map[string]any{"rdpDomain": "CORP"}}))
	if c := f.conns.Connections[2]; c.Port != 3389 || c.RdpDomain != "CORP" {
		t.Errorf("rdp defaults: port=%d domain=%s", c.Port, c.RdpDomain)
	}
	// s3 has no host requirement and no default port.
	ok(t)(s.toolCreateConnection(ctx, nil, connectionFields{Name: "files", Type: "s3", Options: map[string]any{"s3Bucket": "b"}}))
	if c := f.conns.Connections[3]; c.Port != 0 || c.Host != "" {
		t.Errorf("s3 defaults: port=%d host=%q", c.Port, c.Host)
	}
	if len(f.changes) != 4 || f.changes[0].Tool != "create_connection" {
		t.Errorf("change records = %+v", f.changes)
	}
}

func TestCreateConnectionRejectsInvalidInput(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()
	cases := []struct {
		name string
		in   connectionFields
		want string
	}{
		{"no name", connectionFields{Type: "ssh", Host: "h"}, "name is required"},
		{"unknown type", connectionFields{Name: "x", Type: "nope", Host: "h"}, "unknown type"},
		{"no host", connectionFields{Name: "x", Type: "ssh"}, "host is required"},
		{"no dbType", connectionFields{Name: "x", Type: "database", Host: "h"}, "options.dbType is required"},
		{"bad dbType", connectionFields{Name: "x", Type: "database", Host: "h", Options: map[string]any{"dbType": "access"}}, "is not supported"},
		{"serial without port", connectionFields{Name: "x", Type: "serial", Options: map[string]any{"serialBaudRate": 9600}}, "options.serialPort"},
		{"bad port", connectionFields{Name: "x", Type: "ssh", Host: "h", Port: 70000}, "between 1 and 65535"},
		{"wrong option type", connectionFields{Name: "x", Type: "ssh", Host: "h", Options: map[string]any{"sshKeepAliveInterval": "soon"}}, `option "sshKeepAliveInterval": must be an integer`},
		{"bad enum", connectionFields{Name: "x", Type: "rdp", Host: "h", Options: map[string]any{"rdpQuality": "ultra"}}, "must be one of"},
		{"unknown option", connectionFields{Name: "x", Type: "ssh", Host: "h", Options: map[string]any{"dbType": "mysql"}}, "unknown option"},
		{"auth not valid for type", connectionFields{Name: "x", Type: "rdp", Host: "h", Auth: &authIn{Type: "agent"}}, "not valid for connection type"},
		{"key without path", connectionFields{Name: "x", Type: "ssh", Host: "h", Auth: &authIn{Type: "key"}}, "needs auth.key_path"},
		{"unknown identity", connectionFields{Name: "x", Type: "ssh", Host: "h", Auth: &authIn{Type: "identity", IdentityID: "ghost"}}, "identity \"ghost\" not found"},
		{"unknown proxy", connectionFields{Name: "x", Type: "ssh", Host: "h", ProxyID: "ghost"}, "proxy \"ghost\" not found"},
		{"jump host not ssh", connectionFields{Name: "x", Type: "ssh", Host: "h", JumpHostID: "nope"}, "is not a saved SSH connection"},
	}
	for _, tc := range cases {
		_, _, err := s.toolCreateConnection(ctx, nil, tc.in)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want it to contain %q", tc.name, err, tc.want)
		}
	}
	if len(f.conns.Connections) != 0 || f.saves != 0 {
		t.Fatalf("rejected input must not persist: conns=%d saves=%d", len(f.conns.Connections), f.saves)
	}
}

func TestCreateConnectionsIsAllOrNothing(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()
	_, _, err := s.toolCreateConnections(ctx, nil, createConnectionsIn{Connections: []connectionFields{
		{Name: "ok", Type: "ssh", Host: "h"},
		{Name: "bad", Type: "ssh", Host: "h", Options: map[string]any{"nope": true}},
	}})
	if err == nil || !strings.Contains(err.Error(), `connections[1] ("bad")`) {
		t.Fatalf("err = %v", err)
	}
	if len(f.conns.Connections) != 0 || f.saves != 0 || len(f.changes) != 0 {
		t.Fatalf("a failed batch must leave nothing behind: conns=%d saves=%d changes=%d", len(f.conns.Connections), f.saves, len(f.changes))
	}

	out := ok(t)(s.toolCreateConnections(ctx, nil, createConnectionsIn{Connections: []connectionFields{
		{Name: "a", Type: "ssh", Host: "a", Path: "batch"},
		{Name: "b", Type: "ssh", Host: "b", Path: "batch"},
	}}))
	if ids := connIDs(f.conns.Connections); len(ids) != 2 || ids[0] == ids[1] {
		t.Errorf("batch ids = %v", ids)
	}
	if f.saves != 1 || len(out["connections"].([]connectionDetail)) != 2 {
		t.Errorf("one save for the whole batch: saves=%d", f.saves)
	}
	if f.conns.Connections[0].GroupId == nil || *f.conns.Connections[0].GroupId != *f.conns.Connections[1].GroupId {
		t.Errorf("both connections must share the created folder")
	}
}

func TestResultsNeverCarryCredentials(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()
	f.ids.Identities = []session.Identity{{ID: "id1", Name: "ops", Username: "ops", AuthType: "keyText", KeyContent: "PRIVATEKEYTEXT", Password: "PASSPHRASE"}}
	f.px.Proxies = []session.Proxy{{ID: "px1", Name: "p", Kind: "socks5", Host: "p", Port: 1080, Pass: "PROXYPASS"}}
	secrets := []string{"PRIVATEKEYTEXT", "PASSPHRASE", "PROXYPASS", "PEMTEXT", "KEYPASS", "UPSTREAMPASS", "SENTINELPW", "TOTPSECRET", "KUBECONFIG"}

	ok(t)(s.toolCreateConnections(ctx, nil, createConnectionsIn{Connections: []connectionFields{
		{Name: "via identity", Type: "ssh", Host: "a", Auth: &authIn{Type: "identity", IdentityID: "id1"}, ProxyID: "px1"},
		{Name: "via key text", Type: "ssh", Host: "b", Auth: &authIn{Type: "keyText", KeyContent: "PEMTEXT", Password: "KEYPASS"}},
	}}))
	// Fields written outside the tools (import, sync) must be hidden too.
	f.conns.Connections = append(f.conns.Connections, session.ConnectionConfig{ID: "legacy", Name: "legacy", Type: "redis", Host: "r",
		Password: "pw", SentinelPassword: "SENTINELPW", TOTPEnabled: true, TOTPSecret: "TOTPSECRET", K8sConfigInline: "KUBECONFIG"})
	f.tun.Tunnels = []session.Tunnel{{ID: "t1", Name: "t", Mode: session.TunnelLocal, SSHConnID: f.conns.Connections[0].ID, TargetHost: "h", TargetPort: 80,
		Upstream: &session.SocksProxy{Kind: "socks5", Host: "p", Port: 1080, Pass: "UPSTREAMPASS"}}}

	list := ok(t)(s.toolListConnections(ctx, nil, listConnectionsIn{}))
	for _, c := range f.conns.Connections {
		assertNoSecret(t, ok(t)(s.toolGetConnection(ctx, nil, getConnectionIn{ID: c.ID})), secrets...)
	}
	assertNoSecret(t, list, secrets...)
	assertNoSecret(t, ok(t)(s.toolListIdentities(ctx, nil, emptyIn{})), secrets...)
	assertNoSecret(t, ok(t)(s.toolListProxies(ctx, nil, emptyIn{})), secrets...)
	assertNoSecret(t, ok(t)(s.toolListTunnels(ctx, nil, emptyIn{})), secrets...)
	assertNoSecret(t, f.changes, secrets...)
	for _, c := range f.changes {
		if strings.Contains(strings.ToLower(c.Summary), "password") {
			t.Errorf("change summary mentions a password: %+v", c)
		}
	}

	// The flags still tell the model what is set. A connection referencing a
	// keyText identity holds no key of its own: the credentials live in the
	// identity and are resolved at connect time.
	a := ok(t)(s.toolGetConnection(ctx, nil, getConnectionIn{ID: f.conns.Connections[0].ID}))["connection"].(connectionDetail)
	if a.Auth.HasKeyContent || a.Auth.HasPassword || a.Auth.Type != "identity" || a.Auth.IdentityID != "id1" || a.ProxyID != "px1" {
		t.Errorf("identity connection view = %+v", a.Auth)
	}
	b := ok(t)(s.toolGetConnection(ctx, nil, getConnectionIn{ID: f.conns.Connections[1].ID}))["connection"].(connectionDetail)
	if !b.Auth.HasPassword || !b.Auth.HasKeyContent || b.Auth.KeyPath != "" {
		t.Errorf("keyText connection view = %+v", b.Auth)
	}
	legacy := ok(t)(s.toolGetConnection(ctx, nil, getConnectionIn{ID: "legacy"}))["connection"].(connectionDetail)
	if !legacy.Auth.HasPassword || !legacy.TOTP || len(legacy.Options) != 0 {
		t.Errorf("legacy view = %+v opts=%v", legacy, legacy.Options)
	}
	tun := ok(t)(s.toolListTunnels(ctx, nil, emptyIn{}))["tunnels"].([]tunnelView)[0]
	if tun.Upstream == nil || !tun.Upstream.HasPass {
		t.Errorf("tunnel upstream view = %+v", tun.Upstream)
	}
}

func TestListConnectionsFilters(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()
	ok(t)(s.toolEnsureGroupPath(ctx, nil, ensureGroupPathIn{Path: "prod/db"}))
	ok(t)(s.toolEnsureGroupPath(ctx, nil, ensureGroupPathIn{Path: "prod/web"}))
	ok(t)(s.toolEnsureGroupPath(ctx, nil, ensureGroupPathIn{Path: "office"}))
	db := groupIDByPath(f.conns.Groups, "prod/db")
	web := groupIDByPath(f.conns.Groups, "prod/web")
	office := groupIDByPath(f.conns.Groups, "office")
	f.conns.Connections = []session.ConnectionConfig{
		{ID: "a", Name: "orders", Type: "database", Host: "db1", GroupId: parentRef(db)},
		{ID: "b", Name: "cache", Type: "redis", Host: "db2", GroupId: parentRef(db)},
		{ID: "w", Name: "gateway", Type: "ssh", Host: "gw1", GroupId: parentRef(web)},
		{ID: "o", Name: "print", Type: "ssh", Host: "printer", GroupId: parentRef(office)},
		{ID: "c", Name: "web", Type: "ssh", Host: "web1"},
	}
	ids := func(out map[string]any) []string {
		var res []string
		for _, c := range out["connections"].([]connectionSummary) {
			res = append(res, c.ID)
		}
		return res
	}
	list := func(in listConnectionsIn) []string { return ids(ok(t)(s.toolListConnections(ctx, nil, in))) }
	if got := list(listConnectionsIn{Path: pathList{"prod"}, Recursive: true}); !slices.Equal(got, []string{"a", "b", "w"}) {
		t.Errorf("recursive = %v", got)
	}
	if got := list(listConnectionsIn{Path: pathList{"prod"}}); len(got) != 0 {
		t.Errorf("direct members of prod = %v", got)
	}
	if got := list(listConnectionsIn{Path: pathList{"prod/db"}}); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("direct members of prod/db = %v", got)
	}
	if got := list(listConnectionsIn{Ungrouped: true}); !slices.Equal(got, []string{"c"}) {
		t.Errorf("ungrouped = %v", got)
	}
	if got := list(listConnectionsIn{Search: "DB2"}); !slices.Equal(got, []string{"b"}) {
		t.Errorf("host search = %v", got)
	}

	// Several paths read several folders in one call: the union of what the
	// calls would have returned separately, in stored order, each path
	// honouring recursive on its own subfolders.
	if got := list(listConnectionsIn{Path: pathList{"prod/db", "office"}}); !slices.Equal(got, []string{"a", "b", "o"}) {
		t.Errorf("two paths = %v", got)
	}
	if got := list(listConnectionsIn{Path: pathList{"prod/web", "prod"}, Recursive: true}); !slices.Equal(got, []string{"a", "b", "w"}) {
		t.Errorf("two recursive paths = %v", got)
	}
	if got := list(listConnectionsIn{GroupID: db, Path: pathList{"office"}}); !slices.Equal(got, []string{"a", "b", "o"}) {
		t.Errorf("group_id and path = %v", got)
	}

	// An unknown path fails the call, and every unknown path is named so a
	// single corrected retry covers them all.
	if _, _, err := s.toolListConnections(ctx, nil, listConnectionsIn{Path: pathList{"ghost"}}); err == nil {
		t.Fatal("unknown path must fail")
	}
	_, _, err := s.toolListConnections(ctx, nil, listConnectionsIn{Path: pathList{"office", "prod/db", "ghost", "nope/x"}})
	if err == nil || !strings.Contains(err.Error(), `"ghost"`) || !strings.Contains(err.Error(), "nope") {
		t.Errorf("unknown paths are not all reported: err = %v", err)
	}
}

func TestPathListTakesOnePathOrSeveral(t *testing.T) {
	for raw, want := range map[string]pathList{
		`"prod"`:          {"prod"},
		`["prod", "dev"]`: {"prod", "dev"},
		`[]`:              {},
		`null`:            nil,
		`   "prod"   `:    {"prod"},
	} {
		var p pathList
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			t.Errorf("%s: %v", raw, err)
			continue
		}
		if !slices.Equal(p, want) {
			t.Errorf("%s = %v, want %v", raw, p, want)
		}
	}
	for _, raw := range []string{`42`, `true`, `{"a":"b"}`, `["a", 2]`} {
		var p pathList
		if err := json.Unmarshal([]byte(raw), &p); err == nil {
			t.Errorf("%s was accepted", raw)
		}
	}
}

func TestContainerConnectionsSayWhereTheirDaemonRuns(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()
	const viaSSH = "ssh: changsha-bim-1 (10.100.18.178:2201)"
	// A container connection reached over SSH has no host of its own: listed
	// without more, it reads as a connection that cannot work.
	f.conns.Connections = []session.ConnectionConfig{
		{ID: "ssh1", Name: "changsha-bim-1", Type: "ssh", Host: "10.100.18.178", Port: 2201, User: "root", Password: "SECRET-PW"},
		{ID: "c-ssh", Name: "bim1-docker", Type: "container", ContainerRuntime: "docker", ContainerTransport: "ssh", ContainerSSHConnID: "ssh1"},
		{ID: "c-local", Name: "dev", Type: "container", ContainerRuntime: "podman", ContainerTransport: "local"},
		{ID: "c-gone", Name: "stale", Type: "container", ContainerTransport: "ssh", ContainerSSHConnID: "ssh-gone"},
		{ID: "c-none", Name: "unset", Type: "container", ContainerTransport: "ssh"},
		{ID: "c-legacy", Name: "legacy", Type: "container", ContainerSSHConnID: "ssh1"},
		{ID: "ssh-other", Name: "web", Type: "ssh", Host: "web1"},
	}
	list := ok(t)(s.toolListConnections(ctx, nil, listConnectionsIn{}))
	got := map[string]string{}
	for _, c := range list["connections"].([]connectionSummary) {
		got[c.ID] = c.Via + " | " + c.Runtime
	}
	want := map[string]string{
		"c-ssh":     viaSSH + " | docker",
		"c-local":   "local | podman",
		"c-gone":    "ssh: missing connection ssh-gone | docker",
		"c-none":    "ssh: no connection set | docker",
		"c-legacy":  viaSSH + " | docker",
		"ssh1":      " | ",
		"ssh-other": " | ",
	}
	if !maps.Equal(got, want) {
		t.Errorf("via/runtime = %v, want %v", got, want)
	}
	assertNoSecret(t, list, "SECRET-PW")

	detail := ok(t)(s.toolGetConnection(ctx, nil, getConnectionIn{ID: "c-ssh"}))["connection"].(connectionDetail)
	if detail.Via != viaSSH || detail.Runtime != "docker" || detail.Host != "" {
		t.Errorf("detail: via %q runtime %q host %q", detail.Via, detail.Runtime, detail.Host)
	}
	// The stored keys stay in options, as for every other type.
	if detail.Options["containerTransport"] != "ssh" || detail.Options["containerSSHConnId"] != "ssh1" {
		t.Errorf("options = %v", detail.Options)
	}
	assertNoSecret(t, detail, "SECRET-PW")

	// What the tools may do with one: rename, move and delete it. Creating it
	// or changing its settings is refused (the type is outside their table).
	ok(t)(s.toolUpdateConnection(ctx, nil, updateConnectionIn{ID: "c-ssh", Set: &connectionPatch{Name: "bim1-docker-2", Path: "国研/x86"}}))
	after := ok(t)(s.toolGetConnection(ctx, nil, getConnectionIn{ID: "c-ssh"}))["connection"].(connectionDetail)
	if after.Name != "bim1-docker-2" || after.GroupPath != "国研/x86" || after.Via != viaSSH || after.Runtime != "docker" {
		t.Errorf("after rename and move = name %q path %q via %q runtime %q", after.Name, after.GroupPath, after.Via, after.Runtime)
	}
	if err := fail(t)(s.toolUpdateConnection(ctx, nil, updateConnectionIn{ID: "c-ssh", Set: &connectionPatch{Options: map[string]any{"containerRuntime": "podman"}}})); err == nil {
		t.Error("changing a container connection's settings was accepted")
	}
	if err := fail(t)(s.toolCreateConnection(ctx, nil, connectionFields{Name: "x", Type: "container"})); err == nil || !strings.Contains(err.Error(), "unknown type") {
		t.Errorf("creating a container connection: err = %v", err)
	}
	ok(t)(s.toolDeleteConnections(ctx, nil, deleteConnectionsIn{IDs: []string{"c-gone"}}))
	if len(f.conns.Connections) != 6 {
		t.Errorf("after delete: %d connections", len(f.conns.Connections))
	}

	// Deleting the SSH connection a container connection is reached through
	// leaves it broken, so it is reported like a dangling jump host.
	out := ok(t)(s.toolDeleteConnections(ctx, nil, deleteConnectionsIn{IDs: []string{"ssh1"}}))
	var refNames []string
	for _, r := range out["referenced_by"].([]refUser) {
		refNames = append(refNames, r.Kind+":"+r.Name)
	}
	// stored order; the renamed one comes last because moving it sent it to
	// the end of its new folder.
	if !slices.Equal(refNames, []string{"connection:legacy", "connection:bim1-docker-2"}) {
		t.Errorf("referenced_by = %v", refNames)
	}
	list = ok(t)(s.toolListConnections(ctx, nil, listConnectionsIn{Search: "bim1-docker"}))
	if got := list["connections"].([]connectionSummary)[0].Via; got != "ssh: missing connection ssh1" {
		t.Errorf("via after deleting its SSH connection = %q", got)
	}
}

func TestAuthRulesPerConnectionType(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()
	f.ids.Identities = []session.Identity{
		{ID: "pw", Name: "app", Username: "app", AuthType: "password", Password: "apppw"},
		{ID: "key", Name: "root", AuthType: "key", KeyPath: "/k"},
	}
	ok(t)(s.toolCreateConnection(ctx, nil, connectionFields{Name: "db", Type: "database", Host: "h", Options: map[string]any{"dbType": "mysql"}, Auth: &authIn{Type: "identity", IdentityID: "pw"}}))
	if c := f.conns.Connections[0]; c.IdentityId != "pw" || c.Password != "" || c.User != "" {
		t.Errorf("password identity reference: identity=%s password set=%v user=%q", c.IdentityId, c.Password != "", c.User)
	}
	err := fail(t)(s.toolCreateConnection(ctx, nil, connectionFields{Name: "db2", Type: "database", Host: "h", Options: map[string]any{"dbType": "mysql"}, Auth: &authIn{Type: "identity", IdentityID: "key"}}))
	if !strings.Contains(err.Error(), "password identities") {
		t.Errorf("key identity on a database = %v", err)
	}
	ok(t)(s.toolCreateConnection(ctx, nil, connectionFields{Name: "bastion", Type: "ssh", Host: "h", Auth: &authIn{Type: "identity", IdentityID: "key"}}))
	ok(t)(s.toolCreateConnection(ctx, nil, connectionFields{Name: "agentless", Type: "ssh", Host: "h", Auth: &authIn{Type: "agent"}}))
	if _, _, err := s.toolCreateConnection(ctx, nil, connectionFields{Name: "x", Type: "ssh", Host: "h", Auth: &authIn{Type: "kerberos", Password: "no"}}); err == nil {
		t.Fatal("kerberos must not take a password")
	}
	ok(t)(s.toolCreateConnection(ctx, nil, connectionFields{Name: "es", Type: "elasticsearch", Host: "h", Auth: &authIn{Type: "apikey", Password: "token-value"}}))
	if c := f.conns.Connections[3]; c.AuthType != "apikey" || c.Password != "token-value" {
		t.Errorf("apikey auth: type=%s", c.AuthType)
	}
}

func TestUpdateConnectionKeepsOmittedSecrets(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()
	ok(t)(s.toolCreateConnection(ctx, nil, connectionFields{Name: "web", Type: "ssh", Host: "h", Auth: &authIn{Password: "pw1"}, Remark: "r"}))
	id := f.conns.Connections[0].ID

	ok(t)(s.toolUpdateConnection(ctx, nil, updateConnectionIn{ID: id, Set: &connectionPatch{Name: "web2"}}))
	if c := f.conns.Connections[0]; c.Name != "web2" || c.Password != "pw1" {
		t.Errorf("rename must keep the password: name=%s pwKept=%v", c.Name, c.Password == "pw1")
	}

	ok(t)(s.toolUpdateConnection(ctx, nil, updateConnectionIn{ID: id, Set: &connectionPatch{Auth: &authIn{Type: "key", KeyPath: "/id_rsa"}}}))
	if c := f.conns.Connections[0]; c.AuthType != "key" || c.KeyPath != "/id_rsa" || c.Password != "" {
		t.Errorf("changing the auth type drops the old password: auth=%s key=%s pwKept=%v", c.AuthType, c.KeyPath, c.Password != "")
	}
	if err := fail(t)(s.toolUpdateConnection(ctx, nil, updateConnectionIn{ID: id, Clear: []string{"key_path"}})); !strings.Contains(err.Error(), "change set.auth") {
		t.Errorf("clearing key_path of a key connection = %v", err)
	}
	// key_path omitted: kept.
	ok(t)(s.toolUpdateConnection(ctx, nil, updateConnectionIn{ID: id, Set: &connectionPatch{Auth: &authIn{Type: "key", Password: "passphrase"}}}))
	if c := f.conns.Connections[0]; c.KeyPath != "/id_rsa" || c.Password != "passphrase" {
		t.Errorf("same-type auth update must keep key_path: key=%s", c.KeyPath)
	}

	ok(t)(s.toolUpdateConnection(ctx, nil, updateConnectionIn{ID: id, Set: &connectionPatch{Auth: &authIn{Type: "password", Password: "pw2"}, Options: map[string]any{"encoding": "gbk", "postLoginScript": nil}}}))
	if c := f.conns.Connections[0]; c.Password != "pw2" || c.Encoding != "gbk" || c.PostLoginScript != "" {
		t.Errorf("auth/options update: auth=%s enc=%s", c.AuthType, c.Encoding)
	}
	ok(t)(s.toolUpdateConnection(ctx, nil, updateConnectionIn{ID: id, Clear: []string{"password", "remark", "encoding"}}))
	if c := f.conns.Connections[0]; c.Password != "" || c.Remark != "" || c.Encoding != "" {
		t.Errorf("clear: pw=%v remark=%q enc=%q", c.Password != "", c.Remark, c.Encoding)
	}
	if err := fail(t)(s.toolUpdateConnection(ctx, nil, updateConnectionIn{ID: id, Clear: []string{"nope"}})); !strings.Contains(err.Error(), "unknown option") {
		t.Errorf("clearing a non-field = %v", err)
	}
	if _, _, err := s.toolUpdateConnection(ctx, nil, updateConnectionIn{ID: id}); err == nil {
		t.Fatal("an update without set/clear/before_id must fail")
	}
}

func TestUpdateConnectionMovesAndReorders(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()
	ok(t)(s.toolCreateConnections(ctx, nil, createConnectionsIn{Connections: []connectionFields{
		{Name: "a", Type: "ssh", Host: "a", Path: "g"}, {Name: "b", Type: "ssh", Host: "b", Path: "g"}, {Name: "c", Type: "ssh", Host: "c", Path: "g"},
	}}))
	a, b, c := f.conns.Connections[0].ID, f.conns.Connections[1].ID, f.conns.Connections[2].ID

	ok(t)(s.toolUpdateConnection(ctx, nil, updateConnectionIn{ID: c, BeforeID: a}))
	if !slices.Equal(connIDs(f.conns.Connections), []string{c, a, b}) {
		t.Errorf("reorder = %v", connIDs(f.conns.Connections))
	}
	ok(t)(s.toolUpdateConnection(ctx, nil, updateConnectionIn{ID: b, Set: &connectionPatch{Path: "other/deep"}}))
	if p := groupPath(f.conns.Groups, deref(f.conns.Connections[2].GroupId)); p != "other/deep" {
		t.Errorf("moved path = %q", p)
	}
	ok(t)(s.toolUpdateConnection(ctx, nil, updateConnectionIn{ID: a, Clear: []string{"group"}}))
	if i := connectionIndex(f.conns.Connections, a); i < 0 || f.conns.Connections[i].GroupId != nil {
		t.Errorf("clear group failed: %v", connIDs(f.conns.Connections))
	}
	if _, _, err := s.toolUpdateConnection(ctx, nil, updateConnectionIn{ID: a, Set: &connectionPatch{Path: "x"}, Clear: []string{"group"}}); err == nil {
		t.Fatal("moving and ungrouping at once must fail")
	}
}

func TestDeleteConnectionsReportsWhatBroke(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()
	ok(t)(s.toolCreateConnections(ctx, nil, createConnectionsIn{Connections: []connectionFields{
		{Name: "jump", Type: "ssh", Host: "j"}, {Name: "db", Type: "database", Host: "d", Options: map[string]any{"dbType": "mysql"}},
	}}))
	jump := f.conns.Connections[0].ID
	f.conns.Connections[1].TunnelSSHConnID = jump
	f.tun.Tunnels = []session.Tunnel{{ID: "t1", Name: "via jump", Mode: session.TunnelLocal, SSHConnID: jump}}

	out := ok(t)(s.toolDeleteConnections(ctx, nil, deleteConnectionsIn{IDs: []string{jump, "ghost"}}))
	if len(f.conns.Connections) != 1 || f.conns.Connections[0].Name != "db" {
		t.Fatalf("remaining = %v", connIDs(f.conns.Connections))
	}
	refs := out["referenced_by"].([]refUser)
	if len(refs) != 2 || !slices.ContainsFunc(refs, func(r refUser) bool { return r.Kind == "tunnel" && r.Name == "via jump" }) ||
		!slices.ContainsFunc(refs, func(r refUser) bool { return r.Kind == "connection" && r.Name == "db" }) {
		t.Errorf("referenced_by = %+v", refs)
	}
	if nf := out["not_found"].([]string); !slices.Equal(nf, []string{"ghost"}) {
		t.Errorf("not_found = %v", nf)
	}
	if len(out["deleted"].([]connectionSummary)) != 1 || len(f.changes) != 2 {
		t.Errorf("deleted/changes = %v / %d", out["deleted"], len(f.changes))
	}
	// Nothing to delete: no save, no change record.
	before := f.saves
	ok(t)(s.toolDeleteConnections(ctx, nil, deleteConnectionsIn{IDs: []string{"ghost"}}))
	if f.saves != before || len(f.changes) != 2 {
		t.Errorf("a no-op delete must not save or report")
	}
}

func TestTestConnectionReportsVerdict(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()
	ok(t)(s.toolCreateConnection(ctx, nil, connectionFields{Name: "web", Type: "ssh", Host: "h"}))
	id := f.conns.Connections[0].ID
	if out := ok(t)(s.toolTestConnection(ctx, nil, getConnectionIn{ID: id})); out["ok"] != true || out["message"] != "ok" || f.testCalls != 1 {
		t.Errorf("success verdict = %v", out)
	}
	f.testErr = errors.New("dial tcp: timeout")
	if out := ok(t)(s.toolTestConnection(ctx, nil, getConnectionIn{ID: id})); out["ok"] != false || out["message"] != "dial tcp: timeout" {
		t.Errorf("failure verdict = %v", out)
	}
	if f.saves != 1 {
		t.Errorf("testing must not save: saves=%d", f.saves)
	}
}

func TestIsSecretKey(t *testing.T) {
	secret := []string{"password", "keyContent", "totpSecret", "sentinelPassword", "tunnelSSHPassword", "k8sConfigInline", "pass"}
	safe := []string{"totpEnabled", "authType", "keyPath", "identityId", "sentinelUser", "kerberosRealm", "proxyId", "rdpEnableNLA", "sshAlgorithms"}
	for _, k := range secret {
		if !isSecretKey(k) {
			t.Errorf("%q must be treated as a secret", k)
		}
	}
	for _, k := range safe {
		if isSecretKey(k) {
			t.Errorf("%q must not be treated as a secret", k)
		}
	}
}

func TestDescribeConnectionTypes(t *testing.T) {
	s, _ := newTestServer(t)
	out := ok(t)(s.toolDescribeConnectionTypes(context.Background(), nil, emptyIn{}))
	types := out["types"].([]map[string]any)
	if len(types) != len(connectionTypes) {
		t.Fatalf("described %d types, table has %d", len(types), len(connectionTypes))
	}
	raw, _ := json.Marshal(out)
	for _, typ := range connectionTypeNames() {
		if !strings.Contains(string(raw), `"`+typ+`"`) {
			t.Errorf("type %q missing from the description", typ)
		}
	}
}
