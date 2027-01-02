package selfwatch

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/security"
)

// The account of Koncierge and its super user flag reach the session of a super administrator and nobody else; a reader sees only the
// clusters of its roles.
func TestRightsReader(t *testing.T) {
	w, f := newFeed("a", "b", "hidden")
	w.Sample()
	s := api.New(api.Options{Clock: f.clk})
	RegisterRights(s, w)
	yes := true
	w.SetRights(func() []RightsTarget {
		var out []RightsTarget
		for _, id := range []string{"a", "b", "hidden"} {
			out = append(out, RightsTarget{ID: id, Actions: true, Account: "User:CN=secret-" + id + ",O=x y",
				SuperUser: func() *bool { return &yes },
				Read: func(context.Context) (AuthorizedReading, error) {
					return AuthorizedReading{ClusterKnown: true}, nil
				}})
		}
		return out
	})
	for _, id := range []string{"a", "b", "hidden"} {
		if err := w.RefreshRights(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}
	answer := func(u auth.User) (Rights, string) {
		r := w.rightsAnswer(rightsVisibleTo(u), u.Super)
		body, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		return r, string(body)
	}
	ids := func(r Rights) []string {
		var out []string
		for _, c := range r.Clusters {
			out = append(out, c.ID)
		}
		return out
	}
	noAccount := func(who, body string) {
		t.Helper()
		for _, k := range []string{"secret-", `"account"`, `"super_user"`} {
			if strings.Contains(body, k) {
				t.Errorf("%s reads %s", who, k)
			}
		}
	}
	for who, c := range map[string]struct {
		u    auth.User
		want []string
	}{
		"reader":               {auth.User{Name: "r", Clusters: map[string]auth.Role{"a": auth.RoleReader}}, []string{"a"}},
		"operator of one":      {auth.User{Name: "o", Clusters: map[string]auth.Role{"b": auth.RoleOperator}}, []string{"b"}},
		"operator by default":  {auth.User{Name: "d", Role: auth.RoleOperator, Clusters: map[string]auth.Role{"a": auth.RoleReader, "hidden": auth.RoleNone}}, []string{"a", "b"}},
		"anonymous of no role": {auth.User{Name: "n"}, nil},
	} {
		r, body := answer(c.u)
		if !slices.Equal(ids(r), c.want) {
			t.Errorf("%s: %v", who, ids(r))
		}
		noAccount(who, body)
		if len(c.want) > 0 && !strings.Contains(body, "--allow-principal 'User:\\u003ckoncierge-account") {
			t.Errorf("%s: the placeholder is gone from the lines", who)
		}
	}

	r, _ := answer(auth.User{Name: "s", Super: true})
	if !slices.Equal(ids(r), []string{"a", "b", "hidden"}) {
		t.Fatalf("a super administrator without a role: %v", ids(r))
	}
	c := r.Clusters[0]
	named := "--allow-principal 'User:CN=secret-a,O=x y' "
	if c.Account != "User:CN=secret-a,O=x y" || c.SuperUser == nil || !*c.SuperUser || len(c.Copy) == 0 || !strings.Contains(c.Copy[0], named) {
		t.Errorf("%q %v %v", c.Account, c.SuperUser, c.Copy)
	}
	i := slices.IndexFunc(c.Functions, func(fr FunctionRights) bool { return len(fr.Copy) > 0 })
	if i < 0 || !strings.Contains(c.Functions[i].Copy[0], named) {
		t.Errorf("the lines of a function: %d", i)
	}
	// What was kept is untouched: the next reader, and the diagnostic bundle, see no account.
	kept, err := json.Marshal(w.RightsFor(nil))
	if err != nil {
		t.Fatal(err)
	}
	noAccount("the bundle", string(kept))

	// A call of a tool of a super administrator: the flag is taken off.
	code, body, err := s.Call(context.Background(), auth.User{Name: "s", Role: auth.RoleReader, Super: true}, "GET", RightsRoute, nil)
	if err != nil || code != http.StatusOK {
		t.Fatalf("%d %v", code, err)
	}
	noAccount("a tool", string(body))
	// The two routes, as a session that is not a super administrator.
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", RightsRoute, nil))
	noAccount("the route", rec.Body.String())
	f.clk.Advance(2 * RefreshEvery)
	rec = httptest.NewRecorder()
	w.refreshHandler(s)(rec, httptest.NewRequest("POST", RightsRefreshRoute, strings.NewReader(`{"cluster":"a"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	noAccount("the recheck", rec.Body.String())
}

func TestRightsReaderShellWord(t *testing.T) {
	for in, want := range map[string]string{"User:kc": "User:kc", "User:CN=kc": "'User:CN=kc'", "User:a'b": `'User:a'\''b'`, "User:$(x)": "'User:$(x)'"} {
		if got := security.ShellWord(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
