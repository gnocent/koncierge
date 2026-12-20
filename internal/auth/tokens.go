package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"koncierge/internal/store"
)

// TokenPrefix starts every personal token, so that a leaked one is
// recognised for what it is.
const TokenPrefix = "kc_"

// TokenLifetime is how long a personal token lives. A directory account is
// asked about in the directory again at most five minutes after the last time (see
// recheck), so a departure ends its tokens within five minutes; this lifetime is
// the bound for what the directory cannot say.
const TokenLifetime = 90 * 24 * time.Hour

// CreateToken issues a personal token for the account name and returns it
// with its record: the token is shown once, only its hash is stored.
func (s *Service) CreateToken(ctx context.Context, name, label string) (string, store.Token, error) {
	raw := TokenPrefix + RandomToken(32)
	now := s.clock.Now()
	life := TokenLifetime
	// The roles of an account of an identity provider are not asked again: its token does not outlive a session.
	if u, err := s.st.User(ctx, name); err == nil && u.Source == SourceOIDC && s.cfg.Session.Max > 0 {
		life = min(life, s.cfg.Session.Max)
	}
	t := store.Token{Hash: hashToken(raw), User: name, Name: label, CreatedMs: now.UnixMilli(),
		ExpiresMs: now.Add(life).UnixMilli()}
	id, err := s.st.CreateToken(ctx, t)
	if err != nil {
		return "", t, err
	}
	t.ID = id
	return raw, t, nil
}

// bearer returns the token of the Authorization header ("" when none).
func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// ResolveToken returns the caller of a request that presents a personal
// token (Authorization: Bearer), with the role its account has now. In mode
// none everybody is an operator, token or not. The errors are those of
// Resolve. The caller has no CSRF token: it sends no cookie to forge.
func (s *Service) ResolveToken(ctx context.Context, r *http.Request) (User, error) {
	if s.cfg.Mode == ModeNone {
		return Anonymous(), nil
	}
	raw := bearer(r)
	if !strings.HasPrefix(raw, TokenPrefix) {
		return User{}, ErrUnauthenticated
	}
	h := hashToken(raw)
	t, err := s.st.TokenByHash(ctx, h)
	if errors.Is(err, store.ErrNotFound) {
		return User{}, ErrUnauthenticated
	} else if err != nil {
		return User{}, err
	}
	now := s.clock.Now()
	if now.UnixMilli() >= t.ExpiresMs {
		return User{}, ErrUnauthenticated
	}
	u, err := s.st.User(ctx, t.User)
	if errors.Is(err, store.ErrNotFound) {
		return User{}, ErrUnauthenticated
	} else if err != nil {
		return User{}, err
	}
	if u.Source != s.source() {
		return User{}, ErrUnauthenticated
	}
	if u.Source == SourceLDAP {
		if u, err = s.recheck(ctx, u); err != nil {
			return User{}, err
		}
	}
	me, err := s.caller(ctx, u)
	if err != nil {
		return User{}, err
	}
	// A personal token never makes a super administrator: the settings are for a session.
	me.Super = false
	me.Token = t.Name
	if now.Sub(time.UnixMilli(t.LastUsedMs)) >= touchInterval {
		s.touch(ctx, "token", h, me.Name, now, func() error { return s.st.TouchToken(ctx, h, now.UnixMilli()) })
	}
	return me, nil
}
