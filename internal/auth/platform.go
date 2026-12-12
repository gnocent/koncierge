package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-ldap/ldap/v3"

	"koncierge/internal/store"
)

// A platform access is the one secret of a shared agent that speaks for the people who talk to it.
// On each request of the MCP server it names the person (see personOf); Koncierge trusts that
// naming (a delegation of trust, not a proof: whoever holds the secret may name anybody the access
// may represent), and limits what it allows:
//   - the person must be in one of the directory groups the access may represent;
//   - her rights are those of the directory now, per cluster, at most a reader, and never an
//     exemption from the masking: the agent reads, it never acts, and it does not reach the settings;
//   - the secret works from the addresses listed for the access only (see allowedFrom);
//   - it exists in directory mode only.
//
// A signature by an identity provider will later replace the naming by the header: personOf is
// the one place that reads the person, and it is the only one to change.

// PlatformPrefix starts every platform secret; it is not the prefix of a personal token, so that
// each door takes its own secrets only.
const PlatformPrefix = "kcp_"

// PersonHeader is the HTTP header in which the agent names, on each request, the person it asks for.
// A header applies to the whole request, batch included, and is checked before any message is read.
const PersonHeader = "X-Koncierge-On-Behalf-Of"

// Errors of the platform door. ErrUnauthenticated (a secret that is unknown, revoked or of the wrong
// mode) is the one of the other doors.
var (
	// ErrPersonRequired: the request does not name the person, or names several.
	ErrPersonRequired = errors.New("the request must name the person it asks for, once, in the " + PersonHeader + " header")
	// ErrPersonRefused is the one refusal of a person: unknown to the directory, turned off, in none
	// of the groups the access represents, with no role, or whose name a local account has. The
	// message is the same for all of them, so that it tells nothing about the directory.
	ErrPersonRefused = errors.New("this person cannot be represented by this access")
	// ErrBadAccess wraps the reason why the options of an access are refused.
	ErrBadAccess = errors.New("invalid platform access")
	// ErrNoPlatform is the answer to the creation of an access outside the directory mode.
	ErrNoPlatform = errors.New("platform accesses need auth.mode: ldap")
)

// PlatformOptions are what a super administrator sets for an access.
type PlatformOptions struct {
	Name string
	// Groups are the directory groups (DNs) the access may represent; at least one.
	Groups []string
	// AllowedIPs are the addresses and CIDR prefixes (IPv4 or IPv6) that the secret may be presented
	// from; at least one. The address is the one of the connection (RemoteAddr): behind a reverse
	// proxy it is the proxy's, and no forwarding header is read (see allowedFrom).
	AllowedIPs []string
}

const (
	maxAccessName = 64
	maxAllowedIPs = 64
)

// The refusals of an access are watched, since the secret of an access, once stolen, is used from an
// address that is allowed to ask who is in the groups, and the refusal of a person is the answer:
//   - they are audited, once per access and per person (or per address) in platformAuditEvery, so that a
//     loop does not fill the table; the line names the access and the person, never why;
//   - a person who is refused again and again is answered ErrThrottled (429) for herself alone, and the
//     number of distinct people refused tells an enumeration, which brakes the people not yet known as
//     authorized and is audited once per episode (see platform_watch.go). The directory not answering is
//     no refusal of a person. The refusals of an address are audited but not braked: the one who holds
//     the secret from elsewhere must not be able to shut the agent that comes from the right address.
const (
	platformBrakeMax   = 5 * time.Minute
	platformAuditEvery = 5 * time.Minute
	// maxPlatformAudited bounds what is remembered of the lines already audited: the names come from a client.
	maxPlatformAudited = 4096
)

// parseAllowed reads one entry of the list of addresses: an address or a CIDR prefix, IPv4 or IPv6, and
// returns its canonical spelling (an IPv4 address written as IPv6 is the IPv4 one; a prefix is
// masked). A prefix of no bit (0.0.0.0/0, ::/0) is refused: it would allow the whole world, and
// the list exists to say who may come.
func parseAllowed(entry string) (netip.Prefix, error) {
	entry = strings.TrimSpace(entry)
	if strings.Contains(entry, "/") {
		p, err := netip.ParsePrefix(entry)
		if err != nil || p.Addr().Zone() != "" || p.Addr().Is4In6() {
			return netip.Prefix{}, fmt.Errorf("%q is not an address or a CIDR prefix", entry)
		}
		if p.Bits() == 0 {
			return netip.Prefix{}, fmt.Errorf("%q would allow every address", entry)
		}
		return p.Masked(), nil
	}
	a, err := netip.ParseAddr(entry)
	if err != nil || a.Zone() != "" {
		return netip.Prefix{}, fmt.Errorf("%q is not an address or a CIDR prefix", entry)
	}
	a = a.Unmap()
	return netip.PrefixFrom(a, a.BitLen()), nil
}

// allowedFrom says whether the connection of r comes from one of the addresses of the access. It reads
// r.RemoteAddr, the address of the peer of the connection, and nothing else: a header (X-Forwarded-For,
// Forwarded, X-Real-IP) is written by the client, and Koncierge has no notion of a trusted proxy yet.
// Behind a reverse proxy the address seen is the proxy's: list that one, and know that every client
// of the proxy then passes. An address that cannot be read is not allowed.
func allowedFrom(r *http.Request, list []string) bool {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := ap.Addr().WithZone("").Unmap()
	for _, e := range list {
		if p, err := parseAllowed(e); err == nil && p.Contains(ip) {
			return true
		}
	}
	return false
}

// validAccessName says whether a name may name an access: 1 to maxAccessName of A-Z, a-z, 0-9, ".", "_" and "-". The name is
// the target of the lines of its door in the audit trail, which are read by prefix (the clusters, "prod/..."): a "/" would
// put them in the journal of a cluster.
func validAccessName(name string) bool {
	if name == "" || len(name) > maxAccessName {
		return false
	}
	for _, c := range []byte(name) {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '_', c == '-':
		default:
			return false
		}
	}
	return true
}

// CreatePlatformAccess issues a platform access for a super administrator (by) and returns its
// secret with its record: the secret is shown once, only its hash is stored. The caller has
// checked that by may do it (the routes are behind the api.Super guard).
func (s *Service) CreatePlatformAccess(ctx context.Context, by string, o PlatformOptions) (string, store.PlatformAccess, error) {
	var a store.PlatformAccess
	if s.cfg.Mode != ModeLDAP {
		return "", a, ErrNoPlatform
	}
	bad := func(format string, args ...any) (string, store.PlatformAccess, error) {
		return "", a, fmt.Errorf("%w: %s", ErrBadAccess, fmt.Sprintf(format, args...))
	}
	name := strings.TrimSpace(o.Name)
	if !validAccessName(name) {
		return bad("name: 1 to %d characters among letters, digits, \".\", \"_\" and \"-\"", maxAccessName)
	}
	if len(o.Groups) == 0 {
		return bad("groups: at least one group the access may represent")
	}
	for _, g := range o.Groups {
		if dn, err := ldap.ParseDN(strings.TrimSpace(g)); err != nil || len(dn.RDNs) == 0 {
			return bad("groups: %q is not a group DN", g)
		}
		a.Groups = append(a.Groups, strings.TrimSpace(g))
	}
	if len(o.AllowedIPs) == 0 {
		return bad("allowed_ips: at least one address or CIDR prefix the secret may be presented from")
	}
	if len(o.AllowedIPs) > maxAllowedIPs {
		return bad("allowed_ips: %d entries at most", maxAllowedIPs)
	}
	for _, e := range o.AllowedIPs {
		p, err := parseAllowed(e)
		if err != nil {
			return bad("allowed_ips: %v", err)
		}
		// An address is kept as an address, a prefix as a prefix; a repeated entry is kept once.
		spelling := p.String()
		if !strings.Contains(strings.TrimSpace(e), "/") {
			spelling = p.Addr().String()
		}
		if !slices.Contains(a.AllowedIPs, spelling) {
			a.AllowedIPs = append(a.AllowedIPs, spelling)
		}
	}
	raw := PlatformPrefix + RandomToken(32)
	a.Name, a.Hash, a.CreatedBy, a.CreatedMs = name, hashToken(raw), by, s.clock.Now().UnixMilli()
	id, err := s.st.CreatePlatformAccess(ctx, a)
	if err != nil {
		return "", a, err
	}
	a.ID = id
	return raw, a, nil
}

// IsPlatformSecret says whether the request presents a platform secret: the door that serves the
// MCP server sends it to ResolvePlatform, and the other secrets to ResolveToken.
func IsPlatformSecret(r *http.Request) bool { return strings.HasPrefix(bearer(r), PlatformPrefix) }

// maxPersonLen bounds the name of a person: it comes from a client, and goes to the directory and the audit trail.
const maxPersonLen = maxNameLen

// personOf is the one place where the person a request asks for is read: the PersonHeader, once.
// A name that is blank, repeated, too long or has control characters is not a name.
func personOf(r *http.Request) (string, error) {
	v := r.Header.Values(PersonHeader)
	if len(v) != 1 {
		return "", ErrPersonRequired
	}
	name := strings.TrimSpace(v[0])
	if name == "" || utf8.RuneCountInString(name) > maxPersonLen {
		return "", ErrPersonRequired
	}
	for _, c := range name {
		if c < ' ' || c == 0x7f {
			return "", ErrPersonRequired
		}
	}
	return name, nil
}

// ResolvePlatform returns the person that a request made with a platform secret asks for, with
// the rights she has now (see the doc of this file). ErrUnauthenticated: not a platform secret, an
// unknown or revoked one, or not the directory mode. ErrPersonRequired:
// the person is not named. ErrPersonRefused: she cannot be represented. Any other error means that
// the request could not be decided (the store failed): it must be refused.
func (s *Service) ResolvePlatform(ctx context.Context, r *http.Request) (User, error) {
	if s.cfg.Mode != ModeLDAP {
		return User{}, ErrUnauthenticated
	}
	raw := bearer(r)
	if !strings.HasPrefix(raw, PlatformPrefix) {
		return User{}, ErrUnauthenticated
	}
	h := hashToken(raw)
	a, err := s.st.PlatformAccessByHash(ctx, h)
	if errors.Is(err, store.ErrNotFound) {
		return User{}, ErrUnauthenticated
	} else if err != nil {
		return User{}, err
	}
	// Before anything about the person: from an address that is not the access's, the secret is one
	// that is unknown (the same error, so that the answer tells nothing), and the refusal is kept in
	// the audit trail with the address, for whoever must see that a secret is in other hands.
	if !allowedFrom(r, a.AllowedIPs) {
		s.refuseAddress(ctx, a, r)
		return User{}, ErrUnauthenticated
	}
	name, err := personOf(r)
	if err != nil {
		return User{}, err
	}
	who := foldName(shortName(name))
	// A person who is braked for herself, or any person not yet known as authorized while an enumeration
	// goes on, is answered 429 before the directory is asked; one who was served lately never is.
	if (s.platformWatch.personBraked(a.Name, who) || s.platformWatch.enumerating(a.Name)) && !s.knownAuthorized(a, name) {
		return User{}, ErrThrottled
	}
	u, unsure, err := s.represent(ctx, a, name)
	if errors.Is(err, ErrPersonRefused) && !unsure {
		s.auditOnce(ctx, "platform.refused_person", a.Name, who, map[string]string{"person": shortName(name)})
		if people, started := s.platformWatch.refused(a.Name, who); started {
			s.audit(ctx, "platform.enumeration", a.Name, map[string]int{"people_refused": people})
		}
	}
	if err != nil {
		return User{}, err
	}
	now := s.clock.Now()
	if now.Sub(time.UnixMilli(a.LastUsedMs)) >= touchInterval {
		s.touch(ctx, "platform", h, a.Name, now, func() error { return s.st.TouchPlatformAccess(ctx, h, now.UnixMilli()) })
	}
	return u, nil
}

// refuseAddress audits a secret that was presented from an address that is not the access's, once per
// access and address in a while.
func (s *Service) refuseAddress(ctx context.Context, a store.PlatformAccess, r *http.Request) {
	addr := r.RemoteAddr
	if ap, err := netip.ParseAddrPort(addr); err == nil {
		addr = ap.Addr().String()
	} else if len(addr) > 64 {
		addr = addr[:64]
	}
	s.auditOnce(ctx, "platform.refused_address", a.Name, addr, map[string]string{"address": addr})
}

// auditOnce writes a line of the platform door, unless the same one (the action, the access, and what
// tells the case apart: an address, a person) was written less than platformAuditEvery ago.
func (s *Service) auditOnce(ctx context.Context, action, access, who string, details any) {
	key := action + "\x00" + access + "\x00" + who
	now := s.clock.Now()
	s.platformMu.Lock()
	if at, ok := s.platformAudited[key]; ok && now.Sub(at) < platformAuditEvery {
		s.platformMu.Unlock()
		return
	}
	if len(s.platformAudited) >= maxPlatformAudited {
		for k, at := range s.platformAudited {
			if now.Sub(at) >= platformAuditEvery {
				delete(s.platformAudited, k)
			}
		}
	}
	// When the room is short of old lines the line is written anyway, and not remembered: the
	// brake bounds what a client can make of them.
	if len(s.platformAudited) < maxPlatformAudited {
		s.platformAudited[key] = now
	}
	s.platformMu.Unlock()
	s.audit(ctx, action, access, details)
}

// audit writes a line of the platform door.
func (s *Service) audit(ctx context.Context, action, access string, details any) {
	if err := s.st.Audit(context.WithoutCancel(ctx), "platform", action, access, details); err != nil {
		s.log.Error("audit", "action", action, "err", err)
	}
}

// knownAuthorized says whether the person is one that this access serves, from what is kept of the
// directory's answers (no directory is asked): she was found, lately, and is in a group of the access.
// It is what the people already served look like to the brake of an enumeration.
func (s *Service) knownAuthorized(a store.PlatformAccess, name string) bool {
	s.personMu.Lock()
	p, ok := s.persons[foldName(name)]
	s.personMu.Unlock()
	return ok && p.found && s.clock.Now().Sub(p.checked) <= s.outageGrace && memberOfAny(p.groups, a.Groups)
}

// represent builds the caller for the person: what the directory says of her, kept as long as a
// session's check is, gives her roles; she must be in a group of the access, and has no account of
// the local kind. The roles are those of the clusters now, capped to a reader.
//
// unsure is true when the refusal is only that the directory could not be asked: it says nothing of the person.
func (s *Service) represent(ctx context.Context, a store.PlatformAccess, name string) (u User, unsure bool, err error) {
	p := s.person(ctx, name)
	if !p.found && p.unreachable {
		return User{}, true, ErrPersonRefused
	}
	if !p.found || !memberOfAny(p.groups, a.Groups) {
		return User{}, false, ErrPersonRefused
	}
	if _, local, err := s.localAccount(ctx, p.name); err != nil {
		return User{}, false, err
	} else if local {
		return User{}, false, ErrPersonRefused
	}
	roles := clusterRoles(p.groups, s.access)
	if p.global == RoleNone && !hasRole(roles) {
		return User{}, false, ErrPersonRefused
	}
	u = User{Name: p.name, Role: readOnly(p.global), Platform: a.Name}
	if len(roles) > 0 {
		u.Clusters = make(map[string]Role, len(roles))
		for id, role := range roles {
			u.Clusters[id] = readOnly(role)
		}
	}
	return u, false, nil
}

// readOnly caps a role to a reader: a platform access never acts.
func readOnly(r Role) Role {
	if r == RoleOperator {
		return RoleReader
	}
	return r
}

// personAnswer is what the directory said of a person: her account name and her groups.
type personAnswer struct {
	found bool
	// unreachable: the directory did not answer and there is no earlier answer to go on with.
	unreachable bool
	name        string
	groups      []string
	global      Role
	checked     time.Time // when the directory answered
	retry       time.Time // when it is asked again
}

// maxPersons bounds what is kept of the answers: the names come from a client.
const maxPersons = 4096

// person asks the directory about a person, with the service account, and keeps the answer for
// recheckEvery like a session's check does. A directory that does not answer is asked again after
// retryEvery, and the last answer goes on for outageGrace; with none, the person is not found.
// The answers are kept apart from the accounts: a person who never signed in has none, and none is
// created for her.
func (s *Service) person(ctx context.Context, name string) personAnswer {
	if ReservedName(name) {
		return personAnswer{checked: s.clock.Now(), retry: s.clock.Now().Add(s.recheckEvery)} // no such person: the name is Koncierge's own
	}
	key := foldName(name)
	now := s.clock.Now()
	s.personMu.Lock()
	cached, ok := s.persons[key]
	s.personMu.Unlock()
	if ok && now.Before(cached.retry) {
		return cached
	}
	res, err := ldapLookup(s.cfg.LDAP, strings.ToLower(name))
	var fresh personAnswer
	switch {
	case err == nil || errors.Is(err, errNoGlobalRole):
		fresh = personAnswer{found: true, name: res.Name, groups: res.Groups, global: res.Role, checked: now, retry: now.Add(s.recheckEvery)}
	case errors.Is(err, ErrInvalid):
		fresh = personAnswer{checked: now, retry: now.Add(s.recheckEvery)}
	default:
		// The directory cannot tell: the last answer goes on for the grace, else the person is refused.
		s.log.Warn("directory not answering about a represented person", "err", err)
		if ok && now.Sub(cached.checked) <= s.outageGrace {
			cached.retry = now.Add(s.retryEvery)
			s.keepPerson(key, cached)
			return cached
		}
		return personAnswer{unreachable: true}
	}
	s.keepPerson(key, fresh)
	return fresh
}

// keepPerson remembers an answer, within bounds: when the room is short the answers that are too old to serve go,
// and when none does the answer is not kept (the directory is asked again).
func (s *Service) keepPerson(key string, p personAnswer) {
	s.personMu.Lock()
	defer s.personMu.Unlock()
	if _, ok := s.persons[key]; !ok && len(s.persons) >= maxPersons {
		now := s.clock.Now()
		for k, v := range s.persons {
			if now.Sub(v.checked) > s.outageGrace {
				delete(s.persons, k)
			}
		}
		if len(s.persons) >= maxPersons {
			return
		}
	}
	s.persons[key] = p
}
