package clusters

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"koncierge/internal/api"
	"koncierge/internal/security"
	"koncierge/internal/store"
)

// What a super administrator declares of the security of a cluster (super.users, allow.everyone.if.no.acl.found) is what
// the brokers do not tell. It is kept in the base, apart from what is read, and nothing of it is written to
// Kafka: a line of the audit trail (security.declare) is its only trace. Only a super administrator declares.

const (
	maxDeclaredNames = 100
	maxDeclaredLen   = 1024
)

// declaredBody is a declaration. A setting left out of it stays as it was declared: the screen sends those that the brokers hide
// only, and one that a broker tells today is kept for the day when it hides it again. An empty list, or null, is no longer declared.
type declaredBody struct {
	SuperUsers    *[]string       `json:"super_users"`
	AllowEveryone json.RawMessage `json:"allow_everyone"`
}

// over applies the declaration to the one kept.
func (b declaredBody) over(kept store.SecurityDeclared) (names []string, allow *bool, err error) {
	names, allow = kept.SuperUsers, kept.AllowEveryone
	if b.SuperUsers != nil {
		if names, err = checkedSuperUsers(*b.SuperUsers); err != nil {
			return nil, nil, err
		}
	}
	if b.AllowEveryone != nil {
		allow = nil
		if err := json.Unmarshal(b.AllowEveryone, &allow); err != nil {
			return nil, nil, api.BadRequest("allow_everyone is true, false or null")
		}
	}
	return names, allow, nil
}

// checkedSuperUsers checks the principals of a declaration (Type:name, as super.users writes them), drops the doubles and sorts them: the
// same names in another order are no change.
func checkedSuperUsers(in []string) ([]string, error) {
	if len(in) > maxDeclaredNames {
		return nil, api.BadRequest("at most 100 super users can be declared")
	}
	var out []string
	for _, n := range in {
		n = strings.TrimSpace(n)
		typ, name, ok := strings.Cut(n, ":")
		switch {
		case n == "":
			return nil, api.BadRequest("a super user is empty")
		case utf8.RuneCountInString(n) > maxDeclaredLen:
			return nil, api.BadRequest("a super user is longer than 1024 characters")
		case !ok || typ == "" || name == "":
			return nil, api.BadRequest("a super user is written Type:name, like User:alice: " + n)
		case n == security.WildcardPrincipal:
			return nil, api.BadRequest("User:* cannot be a super user: it is everyone")
		case strings.Contains(n, ";"):
			return nil, api.BadRequest("a super user holds no semicolon, it separates them in super.users: " + n)
		case strings.IndexFunc(n, unicode.IsControl) >= 0:
			return nil, api.BadRequest("a super user holds no control character")
		}
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out, nil
}

// declaredAudit is a declaration as the journal keeps it.
type declaredAudit struct {
	SuperUsers    []string `json:"super_users"`
	AllowEveryone *bool    `json:"allow_everyone"`
}

// securityDeclare changes the declaration of a cluster and answers the settings as the screens show them.
func (h *handlers) securityDeclare(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	var body declaredBody
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	st := h.s.Store()
	before, after, changed, err := st.SetSecurityDeclared(r.Context(), c.Cfg.ID, h.s.User(r).Name, body.over)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if changed {
		// The target carries the cluster, as every line of a cluster does: a bare name would be shown to everyone.
		h.s.Audit(r, "security.declare", c.Cfg.ID+"/", map[string]any{
			"before": declaredAudit{SuperUsers: before.SuperUsers, AllowEveryone: before.AllowEveryone},
			"after":  declaredAudit{SuperUsers: after.SuperUsers, AllowEveryone: after.AllowEveryone},
		})
	}
	shown, _ := c.shownSettings(r.Context(), st)
	api.WriteJSON(w, http.StatusOK, shown)
}
