package auth

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"

	"koncierge/internal/config"
)

// ldapTimeout bounds the connection and each operation.
const ldapTimeout = 10 * time.Second

// LDAPResult is the outcome of a successful directory authentication.
type LDAPResult struct {
	UserDN string
	Name   string // account name: the user attribute of the entry, lower case
	Groups []string
	Role   Role
}

// ErrUnavailable is returned when the directory cannot be used (network,
// TLS, service account): the credentials were not checked.
var ErrUnavailable = errors.New("directory unavailable")

// errNoGlobalRole is the refusal of a user in none of the global groups. It is
// an ErrInvalid, but the groups of the result are known: a cluster with groups
// of its own may still give the person a role.
var errNoGlobalRole = fmt.Errorf("%w: in none of the groups of auth.ldap", ErrInvalid)

// errUserFilter is a user_filter that the check of an account cannot apply:
// the configuration is wrong (it is refused at the start), the directory is not
// at fault.
var errUserFilter = errors.New("user_filter cannot be applied")

// ldapAuthenticate checks name/password against the directory (config
// already validated and its secrets read): the service account searches the
// user under UserBaseDN with UserFilter, the server binds as the user, and
// the role comes from the groups found under GroupBaseDN (or, without one,
// from the memberOf attribute of the user). Wrong credentials, unknown
// users and users outside the configured groups give ErrInvalid (the latter
// as errNoGlobalRole, with the groups found); infrastructure problems wrap
// ErrUnavailable.
func ldapAuthenticate(c config.LDAP, name, password string) (LDAPResult, error) {
	if name == "" || password == "" {
		// An empty password would be an unauthenticated bind, which the
		// directory accepts: never let it through.
		return LDAPResult{}, ErrInvalid
	}
	return ldapQuery(c, name, password, queryLogin, nil)
}

// ldapLookup asks the directory what it says now of an account, with the
// service account only: no password is checked. The account is the name that
// ldapAuthenticate gave (the user attribute of the entry), so the entry is
// searched by that attribute, and not by UserFilter whose %s is the login, which
// may be another attribute (the mail); the fixed part of UserFilter is applied
// too (config.LDAP.LookupFilter), so that an account that the filter does not
// let in any more is not found. The errors are those of ldapAuthenticate:
// ErrInvalid for an account the directory does not have; a filter that cannot
// be applied gives errUserFilter.
func ldapLookup(c config.LDAP, name string) (LDAPResult, error) {
	if name == "" {
		return LDAPResult{}, ErrInvalid
	}
	return ldapQuery(c, name, "", queryLookup, nil)
}

// queryKind is how ldapQuery finds the entry and whether it binds as the person.
type queryKind int

const (
	// queryLogin searches with the filter of the login, and binds as the person.
	queryLogin queryKind = iota
	// queryLookup searches by the user attribute and binds nothing: what the directory says now of
	// an account.
	queryLookup
	// queryConfirm searches as a lookup does (the account is the name of the entry, not a login)
	// and binds as the person: the check of a password of an account already known.
	queryConfirm
)

// ldapSeen is what a query got through before it ended: the test of a directory reports it.
type ldapSeen struct {
	Connected, ServiceBound, Found, UserBound bool
	Groups                                    int
}

// ldapQuery is what ldapAuthenticate, ldapLookup and the checks of the settings share. seen, when
// not nil, is filled as the query goes.
func ldapQuery(c config.LDAP, name, password string, kind queryKind, seen *ldapSeen) (LDAPResult, error) {
	var res LDAPResult
	if seen == nil {
		seen = &ldapSeen{}
	}
	lookup := kind != queryLogin
	conn, err := dialLDAP(c, ldapTimeout)
	if err != nil {
		return res, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer conn.Close()
	seen.Connected = true

	if err := conn.Bind(c.BindDN, c.BindPassword); err != nil {
		return res, fmt.Errorf("%w: service account: %v", ErrUnavailable, err)
	}
	seen.ServiceBound = true
	userAttr := c.UserAttribute
	filter := strings.Replace(c.UserFilter, "%s", ldap.EscapeFilter(name), 1)
	if lookup {
		// The entry is found by the user attribute, and must still be one that
		// the filter lets in: an account turned off is out of it.
		fixed, err := c.LookupFilter()
		if err != nil {
			return res, fmt.Errorf("%w: %v", errUserFilter, err)
		}
		filter = "(&(" + userAttr + "=" + ldap.EscapeFilter(name) + ")" + fixed + ")"
	}
	sr, err := conn.Search(ldap.NewSearchRequest(c.UserBaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases,
		2, int(ldapTimeout.Seconds()), false, filter, []string{userAttr, "memberOf"}, nil))
	switch {
	case err != nil && !ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded):
		return res, fmt.Errorf("%w: user search: %v", ErrUnavailable, err)
	case sr == nil || len(sr.Entries) != 1:
		// Unknown user, or an ambiguous filter: refused either way.
		return res, ErrInvalid
	}
	entry := sr.Entries[0]
	res.UserDN = entry.DN
	seen.Found = true
	// The account is named by the entry found, not by the typed name: a
	// filter on another attribute (mail) must not give the same person a
	// second account.
	ids := entry.GetEqualFoldAttributeValues(userAttr)
	if len(ids) != 1 || strings.TrimSpace(ids[0]) == "" {
		return res, ErrInvalid
	}
	res.Name = strings.ToLower(ids[0])

	if kind != queryLookup {
		if err := conn.Bind(res.UserDN, password); err != nil {
			if ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials) {
				return res, ErrInvalid
			}
			return res, fmt.Errorf("%w: user bind: %v", ErrUnavailable, err)
		}
		seen.UserBound = true
	}

	res.Groups = []string{}
	if c.GroupBaseDN == "" {
		res.Groups = append(res.Groups, entry.GetEqualFoldAttributeValues("memberOf")...)
	} else {
		// Groups are searched with the service account again.
		if kind != queryLookup {
			if err := conn.Bind(c.BindDN, c.BindPassword); err != nil {
				return res, fmt.Errorf("%w: service account: %v", ErrUnavailable, err)
			}
		}
		attr := c.GroupMemberAttribute
		gr, err := conn.Search(ldap.NewSearchRequest(c.GroupBaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases,
			1000, int(ldapTimeout.Seconds()), false, "("+attr+"="+ldap.EscapeFilter(res.UserDN)+")", []string{"1.1"}, nil))
		if err != nil && !ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded) {
			return res, fmt.Errorf("%w: group search: %v", ErrUnavailable, err)
		}
		if gr != nil {
			for _, e := range gr.Entries {
				res.Groups = append(res.Groups, e.DN)
			}
		}
	}
	seen.Groups = len(res.Groups)

	switch {
	case memberOfAny(res.Groups, c.OperatorGroups):
		res.Role = RoleOperator
	case memberOfAny(res.Groups, c.ReaderGroups):
		res.Role = RoleReader
	default:
		return res, errNoGlobalRole
	}
	return res, nil
}

// memberOfAny compares DNs as LDAP does (case and spacing insensitive).
func memberOfAny(groups, wanted []string) bool {
	for _, g := range groups {
		gd, err := ldap.ParseDN(g)
		for _, w := range wanted {
			wd, werr := ldap.ParseDN(w)
			if err == nil && werr == nil {
				if gd.EqualFold(wd) {
					return true
				}
			} else if strings.EqualFold(g, w) {
				return true
			}
		}
	}
	return false
}

// dialLDAP connects to the directory: LDAPS, or LDAP with StartTLS when
// configured (plain LDAP otherwise, which the server logs as a warning).
// timeout bounds the connection, the TLS handshake and each operation.
func dialLDAP(c config.LDAP, timeout time.Duration) (*ldap.Conn, error) {
	u, err := url.Parse(c.URL)
	if err != nil {
		return nil, err
	}
	tc, err := ldapTLSConfig(c, u.Hostname())
	if err != nil {
		return nil, err
	}
	if u.Scheme == "ldap" && c.StartTLS {
		// Dialled by hand: a deadline on the connection bounds the StartTLS
		// exchange and the TLS handshake that follows, which ldap.Conn
		// leaves unbounded (a directory that accepts and stalls would hang
		// the login).
		addr := u.Host
		if u.Port() == "" {
			addr = net.JoinHostPort(u.Hostname(), "389")
		}
		raw, err := (&net.Dialer{Timeout: timeout}).Dial("tcp", addr)
		if err != nil {
			return nil, err
		}
		raw.SetDeadline(time.Now().Add(timeout))
		conn := ldap.NewConn(raw, false)
		conn.Start()
		conn.SetTimeout(timeout)
		if err := conn.StartTLS(tc); err != nil {
			conn.Close()
			return nil, fmt.Errorf("StartTLS: %w", err)
		}
		raw.SetDeadline(time.Time{})
		return conn, nil
	}
	// The dialer's timeout covers the handshake of ldaps:// too.
	conn, err := ldap.DialURL(c.URL, ldap.DialWithTLSConfig(tc), ldap.DialWithDialer(&net.Dialer{Timeout: timeout}))
	if err != nil {
		return nil, err
	}
	conn.SetTimeout(timeout)
	return conn, nil
}

func ldapTLSConfig(c config.LDAP, host string) (*tls.Config, error) {
	tc := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: host, InsecureSkipVerify: c.InsecureSkipVerify}
	if c.CAFile != "" {
		pem, err := os.ReadFile(c.CAFile)
		if err != nil {
			return nil, fmt.Errorf("LDAP CA: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("LDAP CA %s: no PEM certificate", c.CAFile)
		}
		tc.RootCAs = pool
	}
	return tc, nil
}

// PlainLDAP reports whether the directory is reached without TLS:
// passwords would travel in clear.
func PlainLDAP(c config.LDAP) bool {
	return strings.HasPrefix(c.URL, "ldap://") && !c.StartTLS
}
