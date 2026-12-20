package auth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"koncierge/internal/store"
)

// The rescue account. With the directory in the settings, a directory that is wrong or down closes
// the door on everybody, the super administrators included: the one way back is the local account
// "admin", which signs in with a password of this server and not of the directory. It is open only
// when the server was started with KONCIERGE_BOOTSTRAP_PASSWORD in its environment, the same
// variable that creates "admin" in local mode: whoever can restart the server this way holds the
// machine, and repairing the directory is what the rescue is for. Without the variable nothing is
// different: every login goes to the directory and a local account is refused.
//
// How "admin" is told from a person of the directory named admin. The user table has one row per
// name, with its source, and everything follows the row:
//   - the rescue account is the row "admin" whose source is local; the server creates it (operator,
//     no password in the database) when the rescue opens and there is none. A row "admin" of the
//     directory, which a person of that name left, closes the rescue (warning in the journal,
//     nothing is changed): the directory person is never turned into the rescue account;
//   - while the rescue is open, the name admin goes to the rescue and never to the directory, and a
//     directory login that gives that name is refused, because the row is a local one (the refusal
//     that a local account's name has always had);
//   - the rescue password is the one of the environment, hashed in memory, never stored: what the
//     database may hold of a local "admin" from an earlier life is not used;
//   - the rescue is a super administrator only when auth.super_admins names admin, as for any
//     account, and only for the local row: a directory person named admin is never one through
//     that name (namedSuper);
//   - a session of the rescue account is refused (Resolve) as soon as the server runs without the
//     variable, its sessions are removed each time the rescue opens, and its personal tokens do not
//     work in directory mode.

// RescueName is the name of the rescue account.
const RescueName = "admin"

// ReservedName says whether a name is one that Koncierge writes in the audit trail for what it does by itself (system, cli,
// platform, koncierge), whatever its case: no account may bear it, local or from the directory, or the trail would attribute to a
// person what the machine did, and "Mes actions" would hold the machine's.
func ReservedName(name string) bool { return store.IsTechnicalActor(name) }

// RescueOpen says whether the rescue account can sign in on this server.
func (s *Service) RescueOpen() bool { return s.rescueHash != "" }

// rescueName says whether a login name is the one of the open rescue account (the match ignores
// the case, like the lookup of a local account does).
func (s *Service) rescueName(name string) bool {
	return s.rescueHash != "" && strings.EqualFold(strings.TrimSpace(name), RescueName)
}

// isRescue says whether an account is the rescue account, open: the local row "admin" in directory
// mode with the variable set.
func (s *Service) isRescue(u store.User) bool {
	return s.rescueHash != "" && (s.cfg.Mode == ModeLDAP || s.cfg.Mode == ModeOIDC) && u.Source == SourceLocal && u.Name == RescueName
}

// namedSuper says whether auth.super_admins makes the account a super administrator: it names it,
// and, for the name of the rescue account, the account is the local one: a person of the directory
// named admin is not the account that the file names.
func (s *Service) namedSuper(name, source string) bool {
	return slices.Contains(s.cfg.SuperAdmins, name) && (name != RescueName || source == SourceLocal)
}

// openRescue is Bootstrap in directory mode: it opens the rescue account when the variable is set,
// and says so, loudly, at every start.
func (s *Service) openRescue(ctx context.Context, password string) error {
	if slices.Contains(s.cfg.SuperAdmins, RescueName) {
		s.log.Info("auth.super_admins names admin: in directory mode that is the local rescue account, never a person of the directory called admin")
	}
	if password == "" {
		return nil
	}
	if err := ValidPassword(password); err != nil {
		return fmt.Errorf("KONCIERGE_BOOTSTRAP_PASSWORD: %w", err)
	}
	u, err := s.st.User(ctx, RescueName)
	switch {
	case errors.Is(err, store.ErrNotFound):
		if err := s.st.CreateUser(ctx, store.User{Name: RescueName, Role: string(RoleOperator), Source: SourceLocal}); err != nil && !errors.Is(err, store.ErrExists) {
			return err
		}
	case err != nil:
		return err
	case u.Source != SourceLocal:
		s.log.Warn("KONCIERGE_BOOTSTRAP_PASSWORD is set but the rescue account is NOT open: the name admin belongs to a person of the directory; nothing was changed")
		return s.st.Audit(ctx, "system", "auth.rescue_refused", RescueName, "the name belongs to a directory account")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	// What an earlier opening left is not revived by this one.
	if err := s.st.DeleteUserSessions(ctx, RescueName, ""); err != nil {
		return err
	}
	if err := s.st.DeleteUserTokens(ctx, RescueName); err != nil {
		return err
	}
	s.rescueHash = hash
	s.log.Warn("RESCUE ACCOUNT OPEN: 'admin' signs in with KONCIERGE_BOOTSTRAP_PASSWORD, without the directory; restart without the variable once the directory is repaired")
	return s.st.Audit(ctx, "system", "auth.rescue_open", RescueName, nil)
}

// RescueUsable says whether the rescue account would open at a start with this password: nil when
// it would, else why not. A start that has no other way for anybody to sign in asks it before it
// runs (see cmd/koncierge, the repair mode); it opens nothing and writes nothing.
func RescueUsable(ctx context.Context, st *store.Store, password string) error {
	if password == "" {
		return errors.New("KONCIERGE_BOOTSTRAP_PASSWORD is not set")
	}
	if err := ValidPassword(password); err != nil {
		return fmt.Errorf("KONCIERGE_BOOTSTRAP_PASSWORD: %w", err)
	}
	u, err := st.User(ctx, RescueName)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return nil
	case err != nil:
		return err
	case u.Source != SourceLocal:
		return errors.New("the name admin belongs to a person of the directory: the rescue account stays closed")
	}
	return nil
}
