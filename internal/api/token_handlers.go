package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"koncierge/internal/store"
)

// TokenCreated answers the creation of a personal token: the token is
// shown this once.
type TokenCreated struct {
	store.Token
	Secret string `json:"token"`
}

// handleTokens lists the personal tokens of the caller (none in mode none,
// where the MCP server needs no token).
func (s *Server) handleTokens(w http.ResponseWriter, r *http.Request) {
	me := s.User(r)
	if me.NoAuth || s.auth == nil {
		WriteJSON(w, http.StatusOK, []store.Token{})
		return
	}
	list, err := s.store.Tokens(r.Context(), me.Name)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, list)
}

// handleTokenCreate issues a personal token to the caller, for an
// assistant to call /mcp with the caller's rights.
func (s *Server) handleTokenCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		s.Fail(w, r, err)
		return
	}
	me := s.User(r)
	if me.NoAuth || s.auth == nil {
		WriteError(w, http.StatusBadRequest, "no_auth", "authentication is disabled: the MCP server needs no token")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || utf8.RuneCountInString(name) > 64 {
		s.Fail(w, r, BadRequest("name: 1 to 64 characters"))
		return
	}
	ctx := r.Context()
	list, err := s.store.Tokens(ctx, me.Name)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	// Expired tokens, until the janitor removes them, do not count.
	live, now := 0, s.clock.Now().UnixMilli()
	for _, t := range list {
		if t.ExpiresMs > now {
			live++
		}
	}
	if live >= store.MaxTokens {
		WriteError(w, http.StatusConflict, "too_many_tokens", "revoke a token first: "+strconv.Itoa(store.MaxTokens)+" at most")
		return
	}
	raw, t, err := s.auth.CreateToken(ctx, me.Name, name)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.Audit(r, "token.create", me.Name, map[string]any{"id": t.ID, "name": t.Name})
	WriteJSON(w, http.StatusCreated, TokenCreated{Token: t, Secret: raw})
}

// handleTokenRevoke revokes a personal token of the caller.
func (s *Server) handleTokenRevoke(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.Fail(w, r, BadRequest("invalid token id"))
		return
	}
	me := s.User(r)
	if me.NoAuth || s.auth == nil {
		s.Fail(w, r, NotFound("no such token"))
		return
	}
	if err := s.store.DeleteToken(r.Context(), me.Name, id); errors.Is(err, store.ErrNotFound) {
		s.Fail(w, r, NotFound("no such token"))
		return
	} else if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.Audit(r, "token.revoke", me.Name, map[string]any{"id": id})
	w.WriteHeader(http.StatusNoContent)
}
