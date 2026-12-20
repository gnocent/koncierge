package config

import (
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"
)

// Server is the HTTP server and the local storage.
type Server struct {
	// Listen is the address to bind, 127.0.0.1:8090 by default.
	Listen string `yaml:"listen"`
	// DataDir holds the SQLite files, ./data by default.
	DataDir string `yaml:"data_dir"`
	// SecretsDir is the one folder that the files of secrets and certificates of the settings kept
	// in the database may be under. Optional; when set it is an absolute path to a folder that
	// exists. Nothing reads it yet.
	SecretsDir string `yaml:"secrets_dir"`
	// MetricsTokenFile is a file holding the bearer token that /metrics then requires. Optional: without it
	// /metrics is open, as before. MetricsToken is its content, read at loading.
	MetricsTokenFile string    `yaml:"metrics_token_file"`
	MetricsToken     string    `yaml:"-"`
	TLS              ServerTLS `yaml:"tls"`
}

// ServerTLS serves the API over HTTPS when both files are set.
type ServerTLS struct {
	CertFile string `yaml:"cert_file"`
	KeyFile  string `yaml:"key_file"`
}

// Auth selects how users log in.
type Auth struct {
	// Mode is none (everyone is an operator, with a warning banner), local
	// (accounts in the meta database), ldap or oidc.
	Mode    string  `yaml:"mode"`
	Session Session `yaml:"session"`
	LDAP    LDAP    `yaml:"ldap"`
	OIDC    OIDC    `yaml:"oidc"`
	// SuperAdmins names the accounts that are super administrators whatever the database says:
	// the way back in when the settings are wrong. Not allowed with mode none. Nothing reads it yet.
	SuperAdmins []string `yaml:"super_admins"`
	// AllowUnauthenticatedNetwork lets mode none listen outside this machine: without it
	// the server refuses to start there. False by default; ignored in the other modes.
	AllowUnauthenticatedNetwork bool `yaml:"allow_unauthenticated_network"`
}

// LoopbackListen reports whether a listen address only accepts local connections
// (127.0.0.0/8, ::1, localhost). An empty host (":8090"), 0.0.0.0, [::], a name or an
// address that does not parse are not local.
func LoopbackListen(listen string) bool {
	host, _, err := net.SplitHostPort(listen)
	if err != nil || host == "" {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// OpenToNetwork reports whether the server would let everyone in as an operator from
// outside this machine: auth.mode none (also when the section is missing) on a listen
// address that is not local.
func (c *Config) OpenToNetwork() bool {
	return c.Auth.Mode == "none" && !LoopbackListen(c.Server.Listen)
}

// Session bounds the lifetime of a login.
type Session struct {
	// Idle expires a session unused for that long, 12h by default.
	Idle time.Duration `yaml:"idle"`
	// Max expires a session after that long whatever happens, 168h by default.
	Max time.Duration `yaml:"max"`
}

// LDAP describes the directory used when auth.mode is ldap: a service account
// searches the user, the server binds as the user, and the role comes from
// the groups the user belongs to.
type LDAP struct {
	// URL is ldap://host:389 or ldaps://host:636.
	URL                string `yaml:"url"`
	StartTLS           bool   `yaml:"start_tls"`
	CAFile             string `yaml:"ca_file"`
	InsecureSkipVerify bool   `yaml:"insecure_skip_verify"`
	BindDN             string `yaml:"bind_dn"`
	BindPassword       string `yaml:"bind_password"`
	BindPasswordFile   string `yaml:"bind_password_file"`
	UserBaseDN         string `yaml:"user_base_dn"`
	// UserFilter is a filter with one %s for the login, (uid=%s) by default.
	UserFilter string `yaml:"user_filter"`
	// UserAttribute is the attribute of the entry found that names the
	// account (lower-cased), uid by default: the typed login only selects
	// the entry.
	UserAttribute string `yaml:"user_attribute"`
	// GroupBaseDN is searched for groups whose member attribute names the
	// user DN; empty means the user's memberOf attribute is used instead.
	GroupBaseDN string `yaml:"group_base_dn"`
	// GroupMemberAttribute is member by default (uniqueMember for groupOfUniqueNames).
	GroupMemberAttribute string `yaml:"group_member_attribute"`
	// OperatorGroups and ReaderGroups are group DNs; a user in none of them
	// cannot log in.
	OperatorGroups []string `yaml:"operator_groups"`
	ReaderGroups   []string `yaml:"reader_groups"`
}

// OIDC describes the identity provider used when auth.mode is oidc: the authorization code flow
// with PKCE, and the roles come from the groups claim of the ID token.
type OIDC struct {
	// Issuer is the URL of the provider (https, or a loopback host).
	Issuer   string `yaml:"issuer"`
	ClientID string `yaml:"client_id"`
	// ClientSecretFile holds the client secret, read into ClientSecret (never written back).
	ClientSecretFile string `yaml:"client_secret_file"`
	ClientSecret     string `yaml:"-"`
	// RedirectURL is the callback of this server, registered at the provider (https, or a loopback host).
	RedirectURL string `yaml:"redirect_url"`
	// CAFile is an internal authority for the provider, besides the system ones.
	CAFile string `yaml:"ca_file"`
	// Scopes asked, openid profile email by default.
	Scopes []string `yaml:"scopes"`
	// UsernameClaim names the account, preferred_username by default. Choose a claim the user
	// cannot change: super_admins applies by name.
	UsernameClaim string `yaml:"username_claim"`
	// GroupsClaim lists the groups, groups by default. Groups are compared exactly, case included.
	GroupsClaim string `yaml:"groups_claim"`
	// OperatorGroups and ReaderGroups are group names; a user in none of them cannot log in.
	OperatorGroups []string `yaml:"operator_groups"`
	ReaderGroups   []string `yaml:"reader_groups"`
}

// LookupFilter is UserFilter with the login left open: the fixed part of the
// filter, which the check of an account in the directory applies besides the
// search by the user attribute (the account is not the login, so %s cannot
// carry it). %s becomes a presence, (uid=%s) gives (uid=*). A filter whose %s
// touches a wildcard (uid=%s*) gives ** and cannot be applied: it is refused. So
// is one whose %s is not the value of a plain equality: go-ldap reads a * as a
// wildcard behind "=" only, and behind ~=, >=, <= or attr:rule:= it is a literal
// value that no account has.
func (l LDAP) LookupFilter() (string, error) {
	if strings.Contains(l.UserFilter, "*%s") || strings.Contains(l.UserFilter, "%s*") {
		return "", fmt.Errorf("auth.ldap.user_filter %q: %%s cannot sit next to a * (the check of an account in the directory needs it alone, as in (uid=%%s))", l.UserFilter)
	}
	if !inEquality(l.UserFilter) {
		return "", fmt.Errorf("auth.ldap.user_filter %q: %%s must be the value of a plain equality, written (attr=%%s): the check of an account in the directory cannot apply it behind ~=, >=, <= or an extensible match (attr:rule:=)", l.UserFilter)
	}
	f := strings.Replace(l.UserFilter, "%s", "*", 1)
	if _, err := ldap.CompileFilter(f); err != nil {
		return "", fmt.Errorf("auth.ldap.user_filter %q: %v", l.UserFilter, err)
	}
	return f, nil
}

// inEquality says that the first %s of a filter sits in the value of a plain
// equality: in the condition that holds it, the first = is not the end of ~=, >=,
// <= or of an extensible match (attr:dn:=, attr:rule:=).
func inEquality(filter string) bool {
	head, _, _ := strings.Cut(filter, "%s")
	cond := head[strings.LastIndex(head, "(")+1:]
	i := strings.Index(cond, "=")
	return i > 0 && !strings.ContainsRune("~><:", rune(cond[i-1]))
}
