package auth

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"syscall"

	"github.com/go-ldap/ldap/v3"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

// This file is what the settings need of the authentication to change the directory: the check of
// the password of the super administrator who saves, and the test of a candidate directory with
// the account of a real person. Neither keeps, logs or audits a password. Both are counted by the
// brake of the logins: they must not be a way round it, to guess a password of the directory or
// the one of a super administrator.

// The stages at which the test of a directory stops, when it does not succeed.
const (
	StageNotConfigured = "not_configured" // no url or no service account in the candidate
	StageConnect       = "connect"        // the directory is not reached (network, TLS)
	StageServiceBind   = "service_bind"   // the service account is refused
	StageUserNotFound  = "user_not_found" // the search finds no entry, or several
	StageUserPassword  = "user_password"  // the person's own bind is refused
	StageDirectory     = "directory"      // the directory failed after the person was found
	StageNoRole        = "no_role"        // the person would not be let in: no group gives a role
)

// DirectoryTest is what the test of a directory saw. Name is the account as the directory names it
// (the user attribute of its entry), the typed name otherwise: never the password.
type DirectoryTest struct {
	OK bool `json:"ok"`
	// Stage says where it stopped when OK is false: one of the Stage constants.
	Stage string `json:"stage,omitempty"`
	// ErrorClass says why the directory did not answer, in a word that tells nothing of its text (see
	// classifyDirectoryError); empty when the directory answered. The text itself goes to the log.
	ErrorClass string `json:"error_class,omitempty"`
	// Found: the search found one entry; Bound: the person's own bind was accepted.
	Found   bool   `json:"found"`
	Bound   bool   `json:"bound"`
	Account string `json:"account,omitempty"`
	Groups  int    `json:"groups"`
	// Role is the global role the groups give: none, reader or operator. WouldLogin: the person
	// would be let in, by the global role or by the groups of a cluster.
	Role       string `json:"role"`
	WouldLogin bool   `json:"would_login"`
	// SuperAdmin: the account is named in auth.super_admins.
	SuperAdmin bool `json:"super_admin"`
}

// classifyDirectoryError names the kind of failure of a directory: timeout, refused (nobody listens),
// dns (the name is not found), tls (the certificate or the handshake), ldap_<code> (the directory
// answered with that result code) and other.
func classifyDirectoryError(err error) string {
	var le *ldap.Error
	var dns *net.DNSError
	var cert x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	var certInvalid x509.CertificateInvalidError
	var tlsRecord tls.RecordHeaderError
	var tlsVerify *tls.CertificateVerificationError
	switch {
	case errors.As(err, &le) && le.ResultCode != ldap.ErrorNetwork && le.ResultCode != ldap.ErrorUnexpectedResponse && le.ResultCode != ldap.ErrorEmptyPassword:
		return "ldap_" + strconv.Itoa(int(le.ResultCode))
	case errors.As(err, &dns):
		return "dns"
	case errors.As(err, &cert), errors.As(err, &hostErr), errors.As(err, &certInvalid), errors.As(err, &tlsRecord), errors.As(err, &tlsVerify),
		strings.Contains(err.Error(), "tls:"):
		return "tls"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded), isTimeout(err):
		return "timeout"
	}
	return "other"
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// TestDirectory authenticates a real account against a candidate directory (c, secrets read): the
// service account binds, searches the person, the person binds, the groups are read and the role
// worked out, exactly as a login does with it. Nothing is written. The attempt counts for the
// brake of the logins under the tested name and the client of r: a wrong password is a failure
// (ErrThrottled when there were too many). The error is ErrThrottled or ErrBusy; whatever the
// directory says is in the answer.
func (s *Service) TestDirectory(ctx context.Context, r *http.Request, c config.LDAP, name, password string) (DirectoryTest, error) {
	out := DirectoryTest{Role: RoleName(RoleNone), Account: shortName(name)}
	if name == "" || password == "" {
		// An empty password would be an unauthenticated bind: never sent.
		out.Stage = StageUserPassword
		return out, nil
	}
	if c.URL == "" || c.BindDN == "" {
		out.Stage = StageNotConfigured
		return out, nil
	}
	at, err := s.reserve(r, name)
	if err != nil {
		return out, err
	}
	var seen ldapSeen
	res, err := ldapQuery(c, strings.ToLower(name), password, queryLogin, &seen)
	out.Found, out.Bound, out.Groups = seen.Found, seen.UserBound, seen.Groups
	if seen.Found {
		out.Account = res.Name
	}
	switch {
	case err == nil || errors.Is(err, errNoGlobalRole):
		at.success()
		out.Role = RoleName(res.Role)
		roles := clusterRoles(res.Groups, s.access)
		out.WouldLogin = res.Role != RoleNone || hasRole(roles)
		out.SuperAdmin = s.namedSuper(res.Name, SourceLDAP)
		if out.OK = out.WouldLogin; !out.OK {
			out.Stage = StageNoRole
		}
	case errors.Is(err, ErrInvalid):
		// A wrong password, or no such person: a failure, counted.
		at.failure(ctx, "settings: directory test")
		out.Stage = StageUserNotFound
		if seen.Found {
			out.Stage = StageUserPassword
		}
	default:
		// The directory did not answer, or failed: no password was checked.
		at.release()
		out.ErrorClass = classifyDirectoryError(err)
		switch {
		case !seen.Connected:
			out.Stage = StageConnect
		case !seen.ServiceBound:
			out.Stage = StageServiceBind
		default:
			out.Stage = StageDirectory
		}
		// The text of the directory is for whoever runs the server, never for the page.
		s.log.Warn("settings: the directory test did not get an answer", "stage", out.Stage, "class", out.ErrorClass, "err", err)
	}
	return out, nil
}

// ConfirmPassword checks the current password of the account name, the one of the super
// administrator who is saving: against the directory in place when it is a directory account (the
// account must still be let in by it), against the local password otherwise. It is counted by the
// brake of the logins: ErrInvalid for a wrong password (a failure), ErrThrottled when there were
// too many, ErrUnavailable when the directory in place cannot be asked (nothing checked, nothing
// counted).
func (s *Service) ConfirmPassword(ctx context.Context, r *http.Request, name, password string) error {
	at, err := s.reserve(r, name)
	if err != nil {
		return err
	}
	u, err := s.st.User(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		at.release()
		return ErrUnauthenticated
	} else if err != nil {
		at.release()
		return err
	}
	ok := false
	switch {
	case u.Source == SourceOIDC:
		at.release()
		return ErrOIDCNoPassword
	case password == "":
		// An empty password is never sent anywhere (a bind with it is accepted by a directory).
	case u.Source == SourceLDAP:
		_, err = ldapQuery(s.cfg.LDAP, u.Name, password, queryConfirm, nil)
		ok = err == nil || errors.Is(err, errNoGlobalRole)
		if !ok && !errors.Is(err, ErrInvalid) {
			// The directory did not answer, or its configuration cannot be applied.
			at.release()
			if errors.Is(err, ErrUnavailable) {
				return err
			}
			return errors.Join(ErrUnavailable, err)
		}
	default:
		// A local account; the rescue account has no password in the database: its password is the
		// one of the environment (see rescue.go).
		hash := u.Password
		if s.isRescue(u) {
			hash = s.rescueHash
		}
		known := hash != ""
		if !known {
			hash = dummyHash
		}
		ok, err = VerifyPasswordContext(ctx, hash, password)
		if errors.Is(err, ErrBusy) {
			at.release()
			return err
		}
		ok = ok && known
	}
	if !ok {
		at.failure(ctx, "settings: current password")
		return ErrInvalid
	}
	at.success()
	return nil
}
