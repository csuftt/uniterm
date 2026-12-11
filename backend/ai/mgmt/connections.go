package mgmt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ys-ll/uniterm/backend/session"
)

// ── Connection types ───────────────────────────────────────────────
//
// ConnectionConfig is one flat struct shared by every protocol. The table
// below is what create_connection/update_connection accept per type: the
// default port, the auth types and an allow-list of type-specific option
// keys (the stored field names), so a wrong key is rejected instead of being
// written into connections.json.

type optionKind string

const (
	optString optionKind = "string"
	optBool   optionKind = "bool"
	optInt    optionKind = "int"
	optFloat  optionKind = "float"
	optEnum   optionKind = "enum"
)

type optionSpec struct {
	key  string
	kind optionKind
	enum []string
	desc string
}

type typeSpec struct {
	// port is the default port; 0 = the type has none.
	port        int
	requireHost bool
	auth        []string
	options     []optionSpec
}

var (
	terminalOptions = []optionSpec{
		{"encoding", optString, nil, "character encoding: utf-8 (default), gbk, gb2312, gb18030, big5, shift-jis, euc-jp, euc-kr or latin-1"},
		{"termType", optString, nil, "terminal type reported to the host (default xterm-256color)"},
		{"backspaceKey", optEnum, []string{"del", "bs", "vt220"}, "backspace key sequence"},
		{"newlineMode", optEnum, []string{"cr", "crlf"}, "what Enter sends"},
	}
	fileTransferOptions = []optionSpec{
		{"fileTransferProto", optEnum, []string{"sftp", "scp"}, "protocol of the connection's file panel (default sftp)"},
		{"sftpMaxConcurrency", optInt, nil, "max parallel transfers, 0 = unlimited"},
		{"logOnConnect", optBool, nil, "start the session output log on connect"},
	}
	sshFamilyAuth = []string{"password", "key", "keyText", "identity", "agent", "kerberos"}
	// passwordAuth types may also reference a saved identity, as long as the
	// identity is password-based (the connection form's rule).
	passwordAuth = []string{"password", "identity"}
	apiKeyAuth   = []string{"password", "apikey", "identity"}
)

func joinOptions(lists ...[]optionSpec) []optionSpec {
	var out []optionSpec
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}

// sqlDBPorts maps the SQL family's dbType to its default port (mirrors the
// frontend registry in utils/connectionTypes.ts).
var sqlDBPorts = map[string]int{
	"mysql": 3306, "mariadb": 3306, "greatsql": 3306, "goldendb": 3306,
	"postgres": 5432, "greenplum": 5432, "opengauss": 5432, "gbase8c": 5432,
	"vastbase": 5432, "cloudberry": 5432, "cockroachdb": 26257, "yugabytedb": 5433,
	"oracle": 1521, "sqlserver": 1433, "sqlite": 0, "rqlite": 4001, "dm": 5236,
	"tidb": 4000, "oceanbase": 2881, "doris": 9030, "starrocks": 9030, "clickhouse": 9000,
	"gbase8a": 5258, "gbase8s": 9088, "kingbase": 54321, "highgo": 5866,
}

var searchOptions = []optionSpec{
	{"esUseSsl", optBool, nil, "connect over HTTPS"},
	{"esPathPrefix", optString, nil, "path prefix such as /es"},
	{"esSkipVerify", optBool, nil, "skip TLS certificate verification"},
}

var connectionTypes = map[string]typeSpec{
	"ssh": {port: 22, requireHost: true, auth: sshFamilyAuth, options: joinOptions(terminalOptions, fileTransferOptions, []optionSpec{
		{"kerberosRealm", optString, nil, "Kerberos realm appended to the service principal (auth type kerberos)"},
		{"x11Forwarding", optBool, nil, "enable SSH X11 forwarding"},
		{"agentForwarding", optBool, nil, "forward the local SSH agent to the remote session"},
		{"sshKeepAliveEnabled", optBool, nil, "application-level keepalive, default true"},
		{"sshKeepAliveInterval", optInt, nil, "keepalive interval in seconds, default 90"},
		{"postLoginScript", optString, nil, "commands to run after login"},
	})},
	"sftp": {port: 22, requireHost: true, auth: sshFamilyAuth, options: fileTransferOptions},
	"scp":  {port: 22, requireHost: true, auth: sshFamilyAuth, options: fileTransferOptions},
	"mosh": {port: 22, requireHost: true, auth: sshFamilyAuth, options: joinOptions(terminalOptions, []optionSpec{
		{"moshPort", optString, nil, "UDP port or port range passed to mosh-server -p"},
		{"moshLang", optString, nil, "locale passed to mosh-server -l"},
	})},
	"telnet": {port: 23, requireHost: true, auth: passwordAuth, options: joinOptions(terminalOptions, []optionSpec{
		{"telnetNegotiationMode", optEnum, []string{"active", "passive"}, "who initiates option negotiation (default active)"},
		{"localEcho", optBool, nil, "echo typed characters locally"},
		{"telnetSendMode", optEnum, []string{"character", "line"}, "send each keystroke or whole lines (default character)"},
	})},
	"serial": {auth: passwordAuth, options: []optionSpec{
		{"serialPort", optString, nil, "serial port device, required (COM3, /dev/ttyUSB0)"},
		{"serialBaudRate", optInt, nil, "baud rate, default 9600"},
		{"serialDataBits", optInt, nil, "data bits, default 8"},
		{"serialStopBits", optFloat, nil, "stop bits, default 1"},
		{"serialParity", optEnum, []string{"none", "odd", "even", "mark", "space"}, "parity, default none"},
	}},
	"rdp": {port: 3389, requireHost: true, auth: passwordAuth, options: []optionSpec{
		{"rdpDomain", optString, nil, "Windows domain of the account"},
		{"rdpSecurityMode", optEnum, []string{"nla-prefer", "nla", "tls", "unencrypted"}, "security protocol preference (default nla-prefer)"},
		{"rdpEnableNLA", optBool, nil, "legacy NLA switch, kept for old clients"},
		{"rdpAdminSession", optBool, nil, "connect to the admin console session (mstsc /admin)"},
		{"rdpQuality", optEnum, []string{"high", "balanced", "low"}, "graphics profile (default high)"},
		{"rdpFixedWidth", optInt, nil, "desktop width; -1 = full screen, -2 = follow the window size"},
		{"rdpFixedHeight", optInt, nil, "desktop height"},
	}},
	"vnc": {port: 5900, requireHost: true, auth: passwordAuth, options: []optionSpec{
		{"vncShared", optBool, nil, "let several clients view the server at once"},
		{"vncRepeaterID", optString, nil, "connect through an UltraVNC repeater with this ID"},
		{"vncClipboardEncoding", optString, nil, "clipboard text encoding"},
	}},
	"x11-desktop": {port: 22, requireHost: true, auth: sshFamilyAuth, options: []optionSpec{
		{"x11DesktopDesktopType", optEnum, []string{"gnome", "kde", "xfce", "mate", "cinnamon", "openbox", "custom"}, "remote desktop session to start"},
		{"x11DesktopCustomCmd", optString, nil, "session command when x11DesktopDesktopType is custom"},
	}},
	"database": {requireHost: true, auth: passwordAuth, options: []optionSpec{
		{"dbType", optString, nil, "SQL engine, required: mysql, mariadb, postgres, oracle, sqlserver, sqlite, clickhouse and others (see db_types)"},
		{"dbName", optString, nil, "default database name"},
		{"dbParams", optString, nil, "extra DSN parameters such as sslmode=require&connect_timeout=30"},
	}},
	"redis": {port: 6379, requireHost: true, auth: passwordAuth, options: []optionSpec{
		{"redisMode", optEnum, []string{"standalone", "sentinel", "cluster"}, "default standalone; cluster fills ANY one node into host/port and discovers the rest"},
		{"redisMasterName", optString, nil, "sentinel primary group name (sentinel mode)"},
		{"redisSentinels", optString, nil, "comma-separated sentinel host:port list (sentinel mode)"},
		{"sentinelUser", optString, nil, "sentinel ACL user (sentinel mode)"},
		{"redisUseSsl", optBool, nil, "connect over TLS"},
		{"redisSkipVerify", optBool, nil, "skip TLS certificate verification (self-signed servers)"},
		{"redisKeySeparator", optString, nil, "separator used to group keys in the browser, default :"},
	}},
	"mongodb": {port: 27017, requireHost: true, auth: passwordAuth, options: []optionSpec{
		{"dbName", optString, nil, "default database, also the one the credentials authenticate against"},
		{"dbParams", optString, nil, "extra connection-string parameters"},
	}},
	"elasticsearch": {port: 9200, requireHost: true, auth: apiKeyAuth, options: searchOptions},
	"opensearch":    {port: 9200, requireHost: true, auth: apiKeyAuth, options: searchOptions},
	"ftp": {port: 21, requireHost: true, auth: passwordAuth, options: []optionSpec{
		{"ftpEncryption", optEnum, []string{"none", "auto", "required"}, "FTPS mode (default none)"},
		{"ftpSkipVerify", optBool, nil, "skip TLS certificate verification"},
		{"encoding", optString, nil, "filename character encoding"},
	}},
	"smb": {port: 445, requireHost: true, auth: passwordAuth, options: []optionSpec{
		{"smbDomain", optString, nil, "Windows domain of the account"},
		{"smbShare", optString, nil, "share to open"},
	}},
	"webdav": {requireHost: true, auth: passwordAuth},
	"s3": {auth: passwordAuth, options: []optionSpec{
		{"s3Region", optString, nil, "region"},
		{"s3Bucket", optString, nil, "bucket to open"},
		{"s3UrlStyle", optEnum, []string{"virtual", "path"}, "URL addressing for a custom endpoint (default virtual)"},
	}},
}

func connectionTypeNames() []string {
	return sortedKeys(connectionTypes)
}

func allowedOptions(typ string) map[string]optionSpec {
	out := map[string]optionSpec{}
	for _, o := range connectionTypes[typ].options {
		out[o.key] = o
	}
	return out
}

// sshFamilyTypes may reference key-based identities; every other type only
// password identities (the rule the connection form applies).
func isSSHFamily(typ string) bool {
	return slices.Contains([]string{"ssh", "sftp", "scp", "mosh", "x11-desktop"}, typ)
}

func checkDBType(cfg *session.ConnectionConfig) error {
	if cfg.Type != "database" {
		return nil
	}
	names := strings.Join(sortedKeys(sqlDBPorts), ", ")
	if cfg.DBType == "" {
		return fmt.Errorf("options.dbType is required for type database (one of %s)", names)
	}
	if _, ok := sqlDBPorts[cfg.DBType]; !ok {
		return fmt.Errorf("options.dbType %q is not supported (one of %s)", cfg.DBType, names)
	}
	return nil
}

// isEmptyJSONValue reports a decoded zero value (false, "", 0, null): the
// fields ConnectionConfig serializes without omitempty would otherwise show
// up in every connection's options.
func isEmptyJSONValue(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case bool:
		return !x
	case string:
		return x == ""
	case float64:
		return x == 0
	}
	return false
}

// ── Secrets ────────────────────────────────────────────────────────

// secretKeyMarks match the stored field names whose values must never appear
// in a tool result: credentials and anything that can embed them.
var secretKeyMarks = []string{"password", "secret", "keycontent", "privatekey", "k8sconfiginline"}

func isSecretKey(key string) bool {
	k := strings.ToLower(key)
	if k == "pass" {
		return true
	}
	return slices.ContainsFunc(secretKeyMarks, func(mark string) bool { return strings.Contains(k, mark) })
}

// connectionBaseKeys are the stored fields shown outside `options` in views.
var connectionBaseKeys = map[string]bool{
	"id": true, "name": true, "type": true, "host": true, "port": true, "user": true,
	"authType": true, "identityId": true, "keyPath": true, "groupId": true, "remark": true,
	"color": true, "proxyId": true, "tunnelSSHConnId": true, "totpEnabled": true,
}

type connectionSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	GroupPath   string `json:"group_path,omitempty"`
	Host        string `json:"host,omitempty"`
	Port        int    `json:"port,omitempty"`
	User        string `json:"user,omitempty"`
	AuthType    string `json:"auth_type,omitempty"`
	IdentityID  string `json:"identity_id,omitempty"`
	HasPassword bool   `json:"has_password"`
	Remark      string `json:"remark,omitempty"`
	// Container connections only: where their daemon runs (containerVia) and
	// with which runtime. Their host is empty by design.
	Via     string `json:"via,omitempty"`
	Runtime string `json:"runtime,omitempty"`
}

type authView struct {
	Type          string `json:"type"`
	IdentityID    string `json:"identity_id,omitempty"`
	KeyPath       string `json:"key_path,omitempty"`
	HasPassword   bool   `json:"has_password"`
	HasKeyContent bool   `json:"has_key_content"`
}

type connectionDetail struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Type       string         `json:"type"`
	GroupID    string         `json:"group_id,omitempty"`
	GroupPath  string         `json:"group_path,omitempty"`
	Host       string         `json:"host,omitempty"`
	Port       int            `json:"port,omitempty"`
	User       string         `json:"user,omitempty"`
	Auth       authView       `json:"auth"`
	Options    map[string]any `json:"options"`
	Remark     string         `json:"remark,omitempty"`
	Color      string         `json:"color,omitempty"`
	ProxyID    string         `json:"proxy_id,omitempty"`
	JumpHostID string         `json:"jump_host_id,omitempty"`
	TOTP       bool           `json:"totp_enabled,omitempty"`
	Via        string         `json:"via,omitempty"`
	Runtime    string         `json:"runtime,omitempty"`
}

func summarizeConnection(data session.ConnectionStoreData, c session.ConnectionConfig) connectionSummary {
	s := connectionSummary{
		ID: c.ID, Name: c.Name, Type: c.Type, GroupPath: groupPath(data.Groups, deref(c.GroupId)),
		Host: c.Host, Port: c.Port, User: c.User, AuthType: c.AuthType, IdentityID: c.IdentityId,
		HasPassword: c.Password != "", Remark: c.Remark,
	}
	if c.Type == "container" {
		s.Via, s.Runtime = containerVia(data.Connections, c), containerRuntime(c)
	}
	return s
}

// containerVia says where a container connection's daemon runs: on this
// machine, or on the host of the SSH connection it references. Such a
// connection's own host is empty by design; listed without this it reads as
// a connection that cannot work.
func containerVia(conns []session.ConnectionConfig, c session.ConnectionConfig) string {
	// The connection form reads an absent transport as "ssh", and only
	// "local" as local.
	if c.ContainerTransport == "local" {
		return "local"
	}
	if c.ContainerSSHConnID == "" {
		return "ssh: no connection set"
	}
	idx := connectionIndex(conns, c.ContainerSSHConnID)
	if idx < 0 {
		return "ssh: missing connection " + c.ContainerSSHConnID
	}
	ssh := conns[idx]
	switch {
	case ssh.Host == "":
		return "ssh: " + ssh.Name
	case ssh.Port != 0:
		return fmt.Sprintf("ssh: %s (%s:%d)", ssh.Name, ssh.Host, ssh.Port)
	default:
		return fmt.Sprintf("ssh: %s (%s)", ssh.Name, ssh.Host)
	}
}

// containerRuntime is docker unless the connection says otherwise, as the
// sidebar reads it.
func containerRuntime(c session.ConnectionConfig) string {
	if c.ContainerRuntime != "" {
		return c.ContainerRuntime
	}
	return "docker"
}

// describeConnection is the full, redacted view: credentials are reported as
// has_password / has_key_content, never as values.
func describeConnection(data session.ConnectionStoreData, c session.ConnectionConfig) (connectionDetail, error) {
	m, err := structMap(c)
	if err != nil {
		return connectionDetail{}, err
	}
	options := map[string]any{}
	for k, v := range m {
		if !connectionBaseKeys[k] && !isSecretKey(k) && !isEmptyJSONValue(v) {
			options[k] = v
		}
	}
	d := connectionDetail{
		ID: c.ID, Name: c.Name, Type: c.Type,
		GroupID:   deref(c.GroupId),
		GroupPath: groupPath(data.Groups, deref(c.GroupId)),
		Host:      c.Host, Port: c.Port, User: c.User,
		Auth:    authView{Type: c.AuthType, IdentityID: c.IdentityId, KeyPath: c.KeyPath, HasPassword: c.Password != "", HasKeyContent: c.KeyContent != ""},
		Options: options,
		Remark:  c.Remark, Color: c.Color, ProxyID: c.ProxyId, JumpHostID: c.TunnelSSHConnID,
		TOTP: c.TOTPEnabled,
	}
	if c.Type == "container" {
		d.Via, d.Runtime = containerVia(data.Connections, c), containerRuntime(c)
	}
	return d, nil
}

func connectionIndex(conns []session.ConnectionConfig, id string) int {
	return slices.IndexFunc(conns, func(c session.ConnectionConfig) bool { return c.ID == id })
}

// ── Inputs ─────────────────────────────────────────────────────────

type authIn struct {
	Type       string `json:"type,omitempty" jsonschema:"password | key | keyText | identity | agent | kerberos | apikey. Defaults to password."`
	Password   string `json:"password,omitempty" jsonschema:"Password or key passphrase. Optional: an empty password is asked for at connect time."`
	KeyPath    string `json:"key_path,omitempty" jsonschema:"Private key file on this machine (auth type key)."`
	KeyContent string `json:"key_content,omitempty" jsonschema:"Private key text in PEM form (auth type keyText)."`
	IdentityID string `json:"identity_id,omitempty" jsonschema:"Saved identity id from list_identities (auth type identity)."`
}

// connectionFields is the create shape of one saved connection.
type connectionFields struct {
	Name       string         `json:"name" jsonschema:"Display name. Required."`
	Type       string         `json:"type" jsonschema:"Connection type: ssh | sftp | scp | telnet | mosh | serial | rdp | vnc | x11-desktop | database | redis | mongodb | elasticsearch | opensearch | ftp | smb | webdav | s3. Call describe_connection_types for each type's options."`
	Host       string         `json:"host,omitempty" jsonschema:"Hostname or IP address. Required except for serial and s3."`
	Port       int            `json:"port,omitempty" jsonschema:"0 (the default) uses the type's default port."`
	User       string         `json:"user,omitempty" jsonschema:"Login name."`
	GroupID    string         `json:"group_id,omitempty" jsonschema:"Folder id from list_groups. Either group_id or path."`
	Path       string         `json:"path,omitempty" jsonschema:"Folder path such as \"生产/数据库\"; missing levels are created. Either group_id or path."`
	Auth       *authIn        `json:"auth,omitempty" jsonschema:"Authentication. Defaults to password with an empty password."`
	Options    map[string]any `json:"options,omitempty" jsonschema:"Type-specific settings keyed by stored field name (dbType, dbName, rdpDomain, serialPort ...). See describe_connection_types. Unknown keys are rejected."`
	Remark     string         `json:"remark,omitempty" jsonschema:"Free-text note."`
	Color      string         `json:"color,omitempty" jsonschema:"Preset color key tinting the tab."`
	ProxyID    string         `json:"proxy_id,omitempty" jsonschema:"Saved proxy id from list_proxies or \"system\"."`
	JumpHostID string         `json:"jump_host_id,omitempty" jsonschema:"Id of a saved SSH connection to connect through."`
}

// connectionPatch is the update shape: only the given fields change.
type connectionPatch struct {
	Name       string         `json:"name,omitempty" jsonschema:"New display name."`
	Host       string         `json:"host,omitempty" jsonschema:"New hostname or IP address."`
	Port       int            `json:"port,omitempty" jsonschema:"New port. 0 keeps the current one."`
	User       string         `json:"user,omitempty" jsonschema:"New login name."`
	GroupID    string         `json:"group_id,omitempty" jsonschema:"Move the connection into this folder."`
	Path       string         `json:"path,omitempty" jsonschema:"Move the connection into the folder at this path; missing levels are created."`
	Auth       *authIn        `json:"auth,omitempty" jsonschema:"Replaces the authentication. An omitted password, key_path or key_content keeps its stored value unless auth.type changes."`
	Options    map[string]any `json:"options,omitempty" jsonschema:"Option keys to set or change (merged into the current options). Set a key to null to remove it."`
	Remark     string         `json:"remark,omitempty" jsonschema:"New note. Use clear:[\"remark\"] to remove it."`
	Color      string         `json:"color,omitempty" jsonschema:"New preset color key. Use clear:[\"color\"] to remove it."`
	ProxyID    string         `json:"proxy_id,omitempty" jsonschema:"New proxy id or \"system\"."`
	JumpHostID string         `json:"jump_host_id,omitempty" jsonschema:"Id of a saved SSH connection to connect through."`
}

// refCatalog lazily loads the stores a connection can reference (identities,
// proxies) so a call only pays for what its input mentions.
type refCatalog struct {
	env        Env
	conns      []session.ConnectionConfig
	identities []session.Identity
	proxies    []session.Proxy
	idLoaded   bool
	idErr      error
	pxLoaded   bool
	pxErr      error
}

func (r *refCatalog) identity(id string) (session.Identity, error) {
	if !r.idLoaded {
		r.idLoaded = true
		var data session.IdentityStoreData
		data, r.idErr = r.env.LoadIdentities()
		r.identities = data.Identities
	}
	if r.idErr != nil {
		return session.Identity{}, r.idErr
	}
	if i := slices.IndexFunc(r.identities, func(idn session.Identity) bool { return idn.ID == id }); i >= 0 {
		return r.identities[i], nil
	}
	return session.Identity{}, fmt.Errorf("identity %q not found (see list_identities)", id)
}

func (r *refCatalog) proxyExists(id string) error {
	if !r.pxLoaded {
		r.pxLoaded = true
		var data session.ProxyStoreData
		data, r.pxErr = r.env.LoadProxies()
		r.proxies = data.Proxies
	}
	if r.pxErr != nil {
		return r.pxErr
	}
	if slices.ContainsFunc(r.proxies, func(p session.Proxy) bool { return p.ID == id }) {
		return nil
	}
	return fmt.Errorf("proxy %q not found (see list_proxies)", id)
}

func (r *refCatalog) connection(id string) (session.ConnectionConfig, bool) {
	if i := connectionIndex(r.conns, id); i >= 0 {
		return r.conns[i], true
	}
	return session.ConnectionConfig{}, false
}

// ── Validation ─────────────────────────────────────────────────────

func checkOptionValue(o optionSpec, v any) error {
	switch o.kind {
	case optString:
		if _, ok := v.(string); !ok {
			return errors.New("must be a string")
		}
	case optBool:
		if _, ok := v.(bool); !ok {
			return errors.New("must be true or false")
		}
	case optInt:
		// JSON numbers arrive as float64; a direct handler call passes an int.
		switch n := v.(type) {
		case float64:
			if n != math.Trunc(n) {
				return errors.New("must be an integer")
			}
		case int, int64, int32:
		default:
			return errors.New("must be an integer")
		}
	case optFloat:
		switch v.(type) {
		case float64, int, int64, int32:
		default:
			return errors.New("must be a number")
		}
	case optEnum:
		s, ok := v.(string)
		if !ok {
			return errors.New("must be a string")
		}
		if s != "" && !slices.Contains(o.enum, s) {
			return fmt.Errorf("must be one of %s", strings.Join(o.enum, " | "))
		}
	}
	return nil
}

func optionKeyError(typ, key string) error {
	allowed := connectionTypes[typ].options
	names := make([]string, 0, len(allowed))
	for _, o := range allowed {
		names = append(names, o.key)
	}
	return fmt.Errorf("unknown option %q for type %q; allowed: %s (or call describe_connection_types)", key, typ, strings.Join(names, ", "))
}

// applyOptions validates opts against the type's allow-list and writes them
// into cfg.
func applyOptions(cfg *session.ConnectionConfig, typ string, opts map[string]any) error {
	allowed := allowedOptions(typ)
	for _, k := range sortedKeys(opts) {
		o, ok := allowed[k]
		if !ok {
			return optionKeyError(typ, k)
		}
		if err := checkOptionValue(o, opts[k]); err != nil {
			return fmt.Errorf("option %q: %w", k, err)
		}
	}
	if len(opts) == 0 {
		return nil
	}
	raw, err := json.Marshal(opts)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, cfg); err != nil {
		return fmt.Errorf("options: %w", err)
	}
	return nil
}

// removeOptions deletes option keys from cfg (a JSON round-trip, so nested
// values go too).
func removeOptions(cfg *session.ConnectionConfig, typ string, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	allowed := allowedOptions(typ)
	for _, k := range keys {
		if _, ok := allowed[k]; !ok {
			return optionKeyError(typ, k)
		}
	}
	m, err := structMap(*cfg)
	if err != nil {
		return err
	}
	for _, k := range keys {
		delete(m, k)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	var out session.ConnectionConfig
	if err := json.Unmarshal(raw, &out); err != nil {
		return err
	}
	*cfg = out
	return nil
}

func applyOptionPatch(cfg *session.ConnectionConfig, opts map[string]any) error {
	set, remove := map[string]any{}, []string{}
	for k, v := range opts {
		if v == nil {
			remove = append(remove, k)
		} else {
			set[k] = v
		}
	}
	if err := removeOptions(cfg, cfg.Type, remove); err != nil {
		return err
	}
	return applyOptions(cfg, cfg.Type, set)
}

// applyAuth sets cfg's authentication. On update (cfg.AuthType already set) an
// omitted secret keeps its stored value unless the auth type changes.
func applyAuth(cfg *session.ConnectionConfig, a *authIn, typ string, refs *refCatalog) error {
	spec := connectionTypes[typ]
	prevType, prevPassword, prevKeyPath, prevKeyContent, prevIdentity := cfg.AuthType, cfg.Password, cfg.KeyPath, cfg.KeyContent, cfg.IdentityId
	var in authIn
	if a != nil {
		in = *a
	}
	t := trim(in.Type)
	if t == "" {
		t = prevType
	}
	if t == "" {
		t = "password"
	}
	if !slices.Contains(spec.auth, t) {
		return fmt.Errorf("auth type %q is not valid for connection type %q (allowed: %s)", t, typ, strings.Join(spec.auth, " | "))
	}
	keep := func(v, prev string) string {
		if v != "" || t != prevType {
			return v
		}
		return prev
	}
	cfg.AuthType, cfg.Password, cfg.KeyPath, cfg.KeyContent, cfg.IdentityId = t, "", "", "", ""
	switch t {
	case "password", "apikey":
		if in.KeyPath != "" || in.KeyContent != "" || in.IdentityID != "" {
			return fmt.Errorf("auth type %s does not use key_path, key_content or identity_id", t)
		}
		cfg.Password = keep(in.Password, prevPassword)
	case "key":
		if in.KeyContent != "" || in.IdentityID != "" {
			return errors.New("auth type key does not use key_content or identity_id")
		}
		cfg.KeyPath = keep(in.KeyPath, prevKeyPath)
		cfg.Password = keep(in.Password, prevPassword) // key passphrase
		if cfg.KeyPath == "" {
			return errors.New("auth type key needs auth.key_path")
		}
	case "keyText":
		if in.KeyPath != "" || in.IdentityID != "" {
			return errors.New("auth type keyText does not use key_path or identity_id")
		}
		cfg.KeyContent = keep(in.KeyContent, prevKeyContent)
		cfg.Password = keep(in.Password, prevPassword) // key passphrase
		if cfg.KeyContent == "" {
			return errors.New("auth type keyText needs auth.key_content")
		}
	case "identity":
		if in.Password != "" || in.KeyPath != "" || in.KeyContent != "" {
			return errors.New("auth type identity takes its credentials from the identity: do not pass password, key_path or key_content")
		}
		cfg.IdentityId = keep(in.IdentityID, prevIdentity)
		if cfg.IdentityId == "" {
			return errors.New("auth type identity needs auth.identity_id (see list_identities)")
		}
		id, err := refs.identity(cfg.IdentityId)
		if err != nil {
			return err
		}
		if id.AuthType != "password" && id.AuthType != "key" && id.AuthType != "keyText" {
			return fmt.Errorf("identity %q has unsupported auth type %q", id.Name, id.AuthType)
		}
		if !isSSHFamily(typ) && id.AuthType != "password" {
			return fmt.Errorf("connection type %q can only reference password identities", typ)
		}
	case "agent", "kerberos":
		if in.Password != "" || in.KeyPath != "" || in.KeyContent != "" || in.IdentityID != "" {
			return fmt.Errorf("auth type %s does not use a password or key", t)
		}
	}
	return nil
}

func applyRefs(cfg *session.ConnectionConfig, proxyID, jumpHostID string, refs *refCatalog) error {
	if p := trim(proxyID); p != "" {
		if p != session.ProxyIDSystem {
			if err := refs.proxyExists(p); err != nil {
				return err
			}
		}
		cfg.ProxyId = p
	}
	if j := trim(jumpHostID); j != "" {
		if j == cfg.ID {
			return errors.New("a connection cannot be its own jump host")
		}
		if c, ok := refs.connection(j); !ok || c.Type != "ssh" {
			return fmt.Errorf("jump_host_id %q is not a saved SSH connection", j)
		}
		cfg.TunnelSSHConnID = j
	}
	return nil
}

// buildNewConnection turns the create input into a complete ConnectionConfig.
func buildNewConnection(in *connectionFields, refs *refCatalog) (session.ConnectionConfig, error) {
	typ := strings.ToLower(trim(in.Type))
	spec, ok := connectionTypes[typ]
	if !ok {
		return session.ConnectionConfig{}, fmt.Errorf("unknown type %q (supported: %s)", in.Type, strings.Join(connectionTypeNames(), ", "))
	}
	name := trim(in.Name)
	if name == "" {
		return session.ConnectionConfig{}, errors.New("name is required")
	}
	if in.Port != 0 {
		if err := checkPort(in.Port); err != nil {
			return session.ConnectionConfig{}, err
		}
	}
	cfg := session.ConnectionConfig{ID: newID("conn"), Name: name, Type: typ, Host: trim(in.Host), User: trim(in.User), Remark: trim(in.Remark), Color: trim(in.Color)}
	if err := applyOptions(&cfg, typ, in.Options); err != nil {
		return session.ConnectionConfig{}, err
	}
	if err := checkDBType(&cfg); err != nil {
		return session.ConnectionConfig{}, err
	}
	if typ == "serial" && cfg.SerialPort == "" {
		return session.ConnectionConfig{}, errors.New("options.serialPort is required for type serial")
	}
	if spec.requireHost && cfg.Host == "" {
		return session.ConnectionConfig{}, fmt.Errorf("host is required for type %q", typ)
	}
	cfg.Port = spec.port
	if typ == "database" {
		cfg.Port = sqlDBPorts[cfg.DBType]
	}
	if in.Port != 0 {
		cfg.Port = in.Port // already validated
	}
	if err := applyAuth(&cfg, in.Auth, typ, refs); err != nil {
		return session.ConnectionConfig{}, err
	}
	if err := applyRefs(&cfg, in.ProxyID, in.JumpHostID, refs); err != nil {
		return session.ConnectionConfig{}, err
	}
	return cfg, nil
}

// applyConnectionPatch changes cfg per p and clear.
func applyConnectionPatch(cfg *session.ConnectionConfig, p *connectionPatch, clear []string, refs *refCatalog) error {
	if p != nil {
		if v := trim(p.Name); v != "" {
			cfg.Name = v
		}
		if v := trim(p.Host); v != "" {
			cfg.Host = v
		}
		if p.Port != 0 {
			if err := checkPort(p.Port); err != nil {
				return err
			}
			cfg.Port = p.Port
		}
		if v := trim(p.User); v != "" {
			cfg.User = v
		}
		if v := trim(p.Remark); v != "" {
			cfg.Remark = v
		}
		if v := trim(p.Color); v != "" {
			cfg.Color = v
		}
		if len(p.Options) > 0 {
			if err := applyOptionPatch(cfg, p.Options); err != nil {
				return err
			}
		}
		if p.Auth != nil {
			if err := applyAuth(cfg, p.Auth, cfg.Type, refs); err != nil {
				return err
			}
		}
		if p.ProxyID != "" || p.JumpHostID != "" {
			if err := applyRefs(cfg, p.ProxyID, p.JumpHostID, refs); err != nil {
				return err
			}
		}
	}
	var remove []string
	for _, raw := range clear {
		switch k := strings.ToLower(trim(raw)); k {
		case "password":
			cfg.Password = ""
		case "key_path":
			if cfg.AuthType == "key" {
				return errors.New("auth type key needs key_path: change set.auth as well")
			}
			cfg.KeyPath = ""
		case "key_content":
			if cfg.AuthType == "keyText" {
				return errors.New("auth type keyText needs key_content: change set.auth as well")
			}
			cfg.KeyContent = ""
		case "totp_secret":
			cfg.TOTPSecret, cfg.TOTPEnabled = "", false
		case "remark":
			cfg.Remark = ""
		case "color":
			cfg.Color = ""
		case "proxy_id":
			cfg.ProxyId = ""
		case "jump_host_id":
			cfg.TunnelSSHConnID = ""
		case "user":
			cfg.User = ""
		case "group":
			// resolved by the caller (it needs the group list)
		default:
			remove = append(remove, strings.TrimSpace(raw))
		}
	}
	if err := removeOptions(cfg, cfg.Type, remove); err != nil {
		return err
	}
	return checkDBType(cfg)
}

// ── Tools ──────────────────────────────────────────────────────────

const maxConnectionsPerCall = 100

func (s *Server) registerConnectionTools(srv *mcp.Server) {
	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "describe_connection_types",
		Description: "List the connection types create_connection accepts, with each type's option keys, default port and auth types. Call it before creating a type you have not created in this conversation.",
	}, true, false), s.toolDescribeConnectionTypes)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "list_connections",
		Description: "List saved connections without their credentials (has_password only). Filter by folder (path takes one folder path or several), type or a name/host search; call get_connection for a connection's full options. A container connection has no host of its own: via says where its daemon runs (\"local\", or the SSH connection and address it is reached through).",
		InputSchema: listConnectionsSchema(),
	}, true, false), s.toolListConnections)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "get_connection",
		Description: "Get one saved connection by id: its auth summary (has_password only), folder path and type-specific options.",
	}, true, false), s.toolGetConnection)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "create_connection",
		Description: "Save one new connection. Missing levels of path are created. auth.type=identity takes the credentials from a saved identity; an empty password is asked for at connect time.",
	}, false, false), s.toolCreateConnection)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "create_connections",
		Description: "Save several connections in one call (all-or-nothing). Prefer it over repeated create_connection calls.",
	}, false, false), s.toolCreateConnections)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "update_connection",
		Description: "Change a saved connection: rename, move (set.group_id or set.path), change host/port/user/options or auth, or remove fields (clear). Omitted secrets keep their stored value.",
	}, false, false), s.toolUpdateConnection)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "test_connection",
		Description: "Try to connect to a saved connection with its stored credentials and report the result. Nothing is modified.",
	}, false, false), s.toolTestConnection)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "delete_connections",
		Description: "Permanently delete saved connections by id. Connections or tunnels that used one of them as a jump host, and container connections that reached their daemon through them, are listed in referenced_by; they are left dangling.",
	}, false, true), s.toolDeleteConnections)
}

func (s *Server) toolDescribeConnectionTypes(_ context.Context, _ *mcp.CallToolRequest, _ emptyIn) (*mcp.CallToolResult, map[string]any, error) {
	types := []map[string]any{}
	for _, typ := range connectionTypeNames() {
		spec := connectionTypes[typ]
		opts := map[string]any{}
		for _, o := range spec.options {
			d := map[string]any{"type": string(o.kind), "description": o.desc}
			if o.enum != nil {
				d["values"] = o.enum
			}
			opts[o.key] = d
		}
		entry := map[string]any{"type": typ, "requires_host": spec.requireHost, "auth_types": spec.auth, "options": opts}
		if typ == "database" {
			entry["required_options"] = []string{"dbType"}
			entry["db_types"] = sqlDBPorts
		} else {
			entry["default_port"] = spec.port
		}
		types = append(types, entry)
	}
	return nil, map[string]any{
		"note":  "Options are keyed by the stored field names shown here. name, type, host, port, user and auth are top-level connection fields, not options.",
		"types": types,
	}, nil
}

// pathList is a tool input that takes one path or a list of them, so several
// folders can be read in a single call.
type pathList []string

func (p *pathList) UnmarshalJSON(b []byte) error {
	text := strings.TrimSpace(string(b))
	switch {
	case text == "" || text == "null":
		*p = nil
	case text[0] == '"':
		var one string
		if err := json.Unmarshal(b, &one); err != nil {
			return err
		}
		*p = pathList{one}
	default:
		var many []string
		if err := json.Unmarshal(b, &many); err != nil {
			return errors.New("path must be a string or an array of strings")
		}
		*p = many
	}
	return nil
}

type listConnectionsIn struct {
	GroupID string `json:"group_id,omitempty" jsonschema:"Only connections directly in this folder."`
	// The SDK validates arguments against the tool's schema before the handler
	// runs, so path has to be declared as "string or array" there as well:
	// see listConnectionsSchema.
	Path      pathList `json:"path,omitempty" jsonschema:"Only connections directly in the folders at these paths: one path, or several to read more than one folder in a call."`
	Recursive bool     `json:"recursive,omitempty" jsonschema:"With group_id or path: also include connections in subfolders."`
	Ungrouped bool     `json:"ungrouped,omitempty" jsonschema:"Only connections that are in no folder."`
	Type      string   `json:"type,omitempty" jsonschema:"Only this connection type."`
	Search    string   `json:"search,omitempty" jsonschema:"Case-insensitive match on name or host."`
}

func (s *Server) toolListConnections(_ context.Context, _ *mcp.CallToolRequest, in listConnectionsIn) (*mcp.CallToolResult, map[string]any, error) {
	data, err := s.env.LoadConnections()
	if err != nil {
		return nil, nil, err
	}
	var inGroup func(*string) bool
	switch {
	case in.Ungrouped:
		inGroup = func(g *string) bool { return g == nil }
	case in.GroupID != "" || len(in.Path) > 0:
		members, err := listedFolders(data.Groups, in.GroupID, in.Path, in.Recursive)
		if err != nil {
			return nil, nil, err
		}
		inGroup = func(g *string) bool { return g != nil && members[*g] }
	}
	needle, typ := strings.ToLower(trim(in.Search)), trim(in.Type)
	out := []connectionSummary{}
	for _, c := range data.Connections {
		if inGroup != nil && !inGroup(c.GroupId) {
			continue
		}
		if typ != "" && c.Type != typ {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(c.Name), needle) && !strings.Contains(strings.ToLower(c.Host), needle) {
			continue
		}
		out = append(out, summarizeConnection(data, c))
	}
	return nil, map[string]any{"connections": out, "total": len(out)}, nil
}

// listedFolders resolves the folders a list call names — by id and by one or
// several paths — to the set their member connections point at (the folders
// themselves, or those and their subfolders). Every unknown path is reported
// in the same error, so one corrected retry is enough.
func listedFolders(groups []session.ConnectionGroup, groupID string, paths []string, recursive bool) (map[string]bool, error) {
	ids := []string{}
	if groupID != "" {
		idx, err := resolveGroupRef(groups, groupID, "")
		if err != nil {
			return nil, err
		}
		ids = append(ids, groups[idx].ID)
	}
	var unknown []string
	for _, path := range paths {
		idx, err := groupByPath(groups, path)
		if err != nil {
			unknown = append(unknown, err.Error())
			continue
		}
		ids = append(ids, groups[idx].ID)
	}
	if len(unknown) > 0 {
		return nil, errors.New(strings.Join(unknown, "; "))
	}
	members := map[string]bool{}
	for _, id := range ids {
		if recursive {
			for d := range descendantIDs(groups, id) {
				members[d] = true
			}
		} else {
			members[id] = true
		}
	}
	return members, nil
}

// listConnectionsSchema is the schema jsonschema.For derives from
// listConnectionsIn, except that path also accepts an array (pathList).
func listConnectionsSchema() *jsonschema.Schema {
	schema, err := jsonschema.For[listConnectionsIn](&jsonschema.ForOptions{
		TypeSchemas: map[reflect.Type]*jsonschema.Schema{
			reflect.TypeFor[pathList](): {AnyOf: []*jsonschema.Schema{
				{Type: "string"},
				{Type: "array", Items: &jsonschema.Schema{Type: "string"}},
			}},
		},
	})
	if err != nil {
		panic(err) // static: a mistake here fails the tests, never a user's run
	}
	return schema
}

type getConnectionIn struct {
	ID string `json:"id" jsonschema:"Connection id from list_connections"`
}

func (s *Server) toolGetConnection(_ context.Context, _ *mcp.CallToolRequest, in getConnectionIn) (*mcp.CallToolResult, map[string]any, error) {
	data, err := s.env.LoadConnections()
	if err != nil {
		return nil, nil, err
	}
	idx := connectionIndex(data.Connections, in.ID)
	if idx < 0 {
		return nil, nil, fmt.Errorf("connection %q not found (see list_connections)", in.ID)
	}
	detail, err := describeConnection(data, data.Connections[idx])
	if err != nil {
		return nil, nil, err
	}
	return nil, map[string]any{"connection": detail}, nil
}

func (s *Server) toolCreateConnection(_ context.Context, _ *mcp.CallToolRequest, in connectionFields) (*mcp.CallToolResult, map[string]any, error) {
	return s.createConnections("create_connection", []connectionFields{in})
}

type createConnectionsIn struct {
	Connections []connectionFields `json:"connections" jsonschema:"The connections to create (up to 100)."`
}

func (s *Server) toolCreateConnections(_ context.Context, _ *mcp.CallToolRequest, in createConnectionsIn) (*mcp.CallToolResult, map[string]any, error) {
	return s.createConnections("create_connections", in.Connections)
}

// createConnections validates every item before saving anything: a batch is
// all-or-nothing.
func (s *Server) createConnections(tool string, items []connectionFields) (*mcp.CallToolResult, map[string]any, error) {
	if len(items) == 0 {
		return nil, nil, errors.New("provide at least one connection")
	}
	if len(items) > maxConnectionsPerCall {
		return nil, nil, fmt.Errorf("at most %d connections per call (got %d)", maxConnectionsPerCall, len(items))
	}
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadConnections()
		if err != nil {
			return err
		}
		refs := &refCatalog{env: s.env, conns: data.Connections}
		created := make([]session.ConnectionConfig, 0, len(items))
		for i := range items {
			cfg, err := buildNewConnection(&items[i], refs)
			if err != nil {
				return fmt.Errorf("connections[%d] (%q): %w", i, trim(items[i].Name), err)
			}
			cfg.GroupId, err = resolveOrCreateGroup(&data, items[i].GroupID, items[i].Path)
			if err != nil {
				return fmt.Errorf("connections[%d] (%q): %w", i, cfg.Name, err)
			}
			created = append(created, cfg)
		}
		data.Connections = append(data.Connections, created...)
		if err := s.env.SaveConnections(data); err != nil {
			return err
		}
		views, names := make([]connectionDetail, 0, len(created)), make([]string, 0, len(created))
		for _, c := range created {
			v, err := describeConnection(data, c)
			if err != nil {
				return err
			}
			views = append(views, v)
			names = append(names, c.Name)
		}
		out = map[string]any{"connections": views}
		s.changed(tool, fmt.Sprintf("created connections: %s", strings.Join(names, ", ")), created[0].ID)
		return nil
	})
	return nil, out, err
}

type updateConnectionIn struct {
	ID       string           `json:"id" jsonschema:"Connection id from list_connections"`
	Set      *connectionPatch `json:"set,omitempty" jsonschema:"Fields to change. Omitted fields keep their value."`
	Clear    []string         `json:"clear,omitempty" jsonschema:"Fields to remove: password | key_path | key_content | totp_secret | remark | color | proxy_id | jump_host_id | user | group or any option key of the connection type."`
	BeforeID string           `json:"before_id,omitempty" jsonschema:"Place the connection right in front of this one. Omit to leave its position alone."`
}

func (s *Server) toolUpdateConnection(_ context.Context, _ *mcp.CallToolRequest, in updateConnectionIn) (*mcp.CallToolResult, map[string]any, error) {
	if in.Set == nil && len(in.Clear) == 0 && trim(in.BeforeID) == "" {
		return nil, nil, errors.New("nothing to change: provide set, clear or before_id")
	}
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadConnections()
		if err != nil {
			return err
		}
		idx := connectionIndex(data.Connections, in.ID)
		if idx < 0 {
			return fmt.Errorf("connection %q not found (see list_connections)", in.ID)
		}
		ungroup := false
		clear := make([]string, 0, len(in.Clear))
		for _, k := range in.Clear {
			if strings.EqualFold(trim(k), "group") {
				ungroup = true
			} else {
				clear = append(clear, k)
			}
		}
		regroup := in.Set != nil && (in.Set.GroupID != "" || in.Set.Path != "")
		if ungroup && regroup {
			return errors.New("clear:[\"group\"] cannot be combined with set.group_id or set.path")
		}
		cfg := data.Connections[idx]
		refs := &refCatalog{env: s.env, conns: data.Connections}
		if err := applyConnectionPatch(&cfg, in.Set, clear, refs); err != nil {
			return err
		}
		before := trim(in.BeforeID)
		if before != "" && before != cfg.ID && connectionIndex(data.Connections, before) < 0 {
			return fmt.Errorf("before_id %q is not a saved connection", before)
		}
		moved := ungroup || regroup || before != ""
		var target *string
		switch {
		case ungroup:
		case regroup:
			if target, err = resolveOrCreateGroup(&data, in.Set.GroupID, in.Set.Path); err != nil {
				return err
			}
		default:
			target = cfg.GroupId
		}
		data.Connections[idx] = cfg
		if moved {
			data.Connections, _ = moveConnections(data.Connections, []string{cfg.ID}, target, before)
		}
		if err := s.env.SaveConnections(data); err != nil {
			return err
		}
		detail, err := describeConnection(data, cfg)
		if err != nil {
			return err
		}
		out = map[string]any{"connection": detail}
		s.changed("update_connection", fmt.Sprintf("updated connection: %q", cfg.Name), cfg.ID)
		return nil
	})
	return nil, out, err
}

func (s *Server) toolTestConnection(_ context.Context, _ *mcp.CallToolRequest, in getConnectionIn) (*mcp.CallToolResult, map[string]any, error) {
	if s.env.TestConnection == nil {
		return nil, nil, errors.New("connection testing is unavailable")
	}
	data, err := s.env.LoadConnections()
	if err != nil {
		return nil, nil, err
	}
	idx := connectionIndex(data.Connections, in.ID)
	if idx < 0 {
		return nil, nil, fmt.Errorf("connection %q not found (see list_connections)", in.ID)
	}
	message, testErr := s.env.TestConnection(data.Connections[idx])
	ok := testErr == nil
	switch {
	case !ok:
		message = testErr.Error()
	case message == "":
		message = "connected"
	}
	return nil, map[string]any{"ok": ok, "message": message}, nil
}

type deleteConnectionsIn struct {
	IDs []string `json:"ids" jsonschema:"Connection ids from list_connections"`
}

// refUser is something that referenced a deleted record.
type refUser struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (s *Server) toolDeleteConnections(_ context.Context, _ *mcp.CallToolRequest, in deleteConnectionsIn) (*mcp.CallToolResult, map[string]any, error) {
	if len(in.IDs) == 0 {
		return nil, nil, errors.New("ids is required")
	}
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadConnections()
		if err != nil {
			return err
		}
		tunnels, err := s.env.LoadTunnels()
		if err != nil {
			return err
		}
		want := idSet(in.IDs)
		deleted, kept := []connectionSummary{}, []session.ConnectionConfig{}
		for _, c := range data.Connections {
			if want[c.ID] {
				deleted = append(deleted, summarizeConnection(data, c))
			} else {
				kept = append(kept, c)
			}
		}
		if len(deleted) == 0 {
			out = map[string]any{"deleted": deleted, "not_found": in.IDs}
			return nil
		}
		data.Connections = kept
		if err := s.env.SaveConnections(data); err != nil {
			return err
		}
		refs := []refUser{}
		for _, t := range tunnels.Tunnels {
			if want[t.SSHConnID] {
				refs = append(refs, refUser{Kind: "tunnel", ID: t.ID, Name: t.Name})
			}
		}
		for _, c := range kept {
			// A deleted connection leaves two kinds of things dangling: what
			// used it as a jump host, and container connections that reached
			// their daemon through it.
			if want[c.TunnelSSHConnID] || want[c.ContainerSSHConnID] {
				refs = append(refs, refUser{Kind: "connection", ID: c.ID, Name: c.Name})
			}
		}
		notFound := []string{}
		for _, id := range in.IDs {
			if !slices.ContainsFunc(deleted, func(d connectionSummary) bool { return d.ID == id }) {
				notFound = append(notFound, id)
			}
		}
		out = map[string]any{"deleted": deleted, "not_found": notFound, "referenced_by": refs}
		s.changed("delete_connections", fmt.Sprintf("deleted connections: %s", joinNames(deleted)), deleted[0].ID)
		return nil
	})
	return nil, out, err
}

func joinNames(items []connectionSummary) string {
	names := make([]string, 0, len(items))
	for _, it := range items {
		names = append(names, it.Name)
	}
	return strings.Join(names, ", ")
}
