package assistant

import (
	"fmt"
	"strings"
	"testing"
)

// certificatesUsers is what the route answers for origin=certificate: two listeners, an account whose name the rules give
// (yes), one that Kafka writes with no space (never, spaces) and a short name that nothing gives (never, short).
func certificatesUsers() map[string]any {
	names := func(prod, partners string) []any {
		return []any{
			map[string]any{"listener": "PROD", "gives": prod, "rule": 0},
			map[string]any{"listener": "PARTNERS", "gives": partners, "rule": 1, "name": "facturation"},
		}
	}
	items := []any{
		map[string]any{"name": "CN=orders,OU=Shop,O=Example", "mechanisms": []any{}, "cn": "orders", "ou": "Shop", "never": false,
			"names": names("yes", "no")},
		map[string]any{"name": "CN=billing, OU=Pay, O=Example", "mechanisms": []any{}, "cn": "billing", "ou": "Pay", "never": true, "never_why": "spaces",
			"names": names("no", "no")},
		map[string]any{"name": "ghost", "mechanisms": []any{}, "never": true, "never_why": "short",
			"names": names("no", "no")},
	}
	return map[string]any{"state": "ok", "at": t0.UnixMilli(), "acls": map[string]any{"state": "ok", "at": t0.UnixMilli()}, "total": 3, "items": items,
		"origins": map[string]any{"password": 0, "certificate": 3, "unknown": 1},
		"listeners": []any{
			map[string]any{"name": "PROD", "auth": "certificate", "inter": false, "state": "ok", "differs": false},
			map[string]any{"name": "PARTNERS", "auth": "certificate", "inter": false, "state": "ok", "rules": "RULE:^CN=(.*?),.*$/$1/,DEFAULT", "differs": false},
		},
		"summary": map[string]any{"accounts": 3, "never": 2, "never_acls": 5}}
}

// The tool says, for an account named by its certificate, what each listener makes of the name, and why a name is never given
// in a sentence: not the code the screen draws from.
func TestAccountsSayTheNamesOfTheCertificates(t *testing.T) {
	bodies := map[string]any{"/clusters/x/security/users": certificatesUsers()}
	out := runFake(t, bodies, "accounts", `{"cluster":"x","origin":"certificate"}`)
	if link := fmt.Sprint(out["link"]); !strings.Contains(link, "origin=certificate") {
		t.Errorf("the link loses the origin: %s", link)
	}
	if l, _ := out["listeners"].([]any); len(l) != 2 || out["origins"] == nil {
		t.Errorf("listeners %v, origins %v", out["listeners"], out["origins"])
	}
	list := out["accounts"].([]any)
	first, billing, ghost := list[0].(map[string]any), list[1].(map[string]any), list[2].(map[string]any)
	if first["cn"] != "orders" || first["never"] == true || first["never_because"] != nil {
		t.Errorf("a name that a listener gives: %v", first)
	}
	gives := first["names"].([]any)[1].(map[string]any)
	if gives["listener"] != "PARTNERS" || gives["gives"] != "no" || gives["name"] != "facturation" {
		t.Errorf("what a listener makes of it: %v", gives)
	}
	for _, c := range []struct {
		got  map[string]any
		want string
	}{{billing, "space"}, {ghost, "SCRAM"}} {
		because := fmt.Sprint(c.got["never_because"])
		if c.got["never"] != true || !strings.Contains(because, c.want) || c.got["never_why"] != nil {
			t.Errorf("never: %v", c.got)
		}
	}
	if !strings.Contains(fmt.Sprint(out["never_note"]), "copy") {
		t.Errorf("no advice to copy the rights rather than remove them: %v", out["never_note"])
	}
	if s, _ := out["all_accounts"].(map[string]any); s["never"] != 2.0 || s["never_acls"] != 5.0 {
		t.Errorf("summary: %v", out["all_accounts"])
	}
}

// An account of unknown origin says why in a sentence; the password origin stays what it was.
func TestAccountsSayWhyTheOriginIsUnknown(t *testing.T) {
	body := map[string]any{"state": "ok", "at": t0.UnixMilli(), "total": 1, "origins": map[string]any{"password": 2, "certificate": 0, "unknown": 1},
		"listeners": []any{}, "items": []any{map[string]any{"name": "ANONYMOUS", "mechanisms": []any{}, "why": "anonymous", "never": false}}}
	out := runFake(t, map[string]any{"/clusters/x/security/users": body}, "accounts", `{"cluster":"x","origin":"unknown"}`)
	got := out["accounts"].([]any)[0].(map[string]any)
	if got["why"] != nil || !strings.Contains(fmt.Sprint(got["origin_unknown_because"]), "without") {
		t.Errorf("unknown origin: %v", got)
	}
	plain := runFake(t, map[string]any{"/clusters/x/security/users": map[string]any{"state": "ok", "at": t0.UnixMilli(), "total": 1,
		"items": []any{map[string]any{"name": "app", "mechanisms": []any{}}}}}, "accounts", `{"cluster":"x"}`)
	if strings.Contains(fmt.Sprint(plain["link"]), "origin") || plain["listeners"] != nil || plain["accounts"].([]any)[0].(map[string]any)["origin"] != nil {
		t.Errorf("the password origin changed: %v", plain)
	}
	// The other blocks are told of, only when they hold an account, even where Kafka refuses the list of the SCRAM accounts.
	for _, c := range []struct {
		state        string
		certificates int
	}{{"ok", 0}, {"ok", 3}, {"denied", 3}} {
		body := map[string]any{"state": c.state, "at": t0.UnixMilli(), "total": 0, "items": []any{}, "origins": map[string]any{"password": 1, "certificate": c.certificates, "unknown": 0},
			"summary": map[string]any{"accounts": 1, "never": 0, "never_acls": 0, "never_elsewhere": 2}}
		got := runFake(t, map[string]any{"/clusters/x/security/users": body}, "accounts", `{"cluster":"x"}`)
		if other, _ := got["other_origins"].(map[string]any); (c.certificates > 0) != (other["certificate"] == float64(3)) {
			t.Errorf("%+v: %v", c, got)
		}
		if all, _ := got["all_accounts"].(map[string]any); (all != nil) != (c.state == "ok") || all != nil && (all["never"] != nil || all["never_elsewhere"] != 2.0) {
			t.Errorf("%+v: all_accounts %v", c, all)
		}
	}
	if _, err := newBench(t, listsConfig).try("accounts", `{"cluster":"demo","origin":"nope"}`); err == nil || !strings.Contains(err.Error(), "origin") {
		t.Errorf("an origin that does not exist must be refused: %v", err)
	}
}

// open_screen opens the block that was asked, and the link keeps it.
func TestOpenScreenAccountsKeepsTheOrigin(t *testing.T) {
	b := newBench(t, listsConfig)
	b.collect(2)
	if out := b.run("open_screen", `{"screen":"accounts","origin":"certificate"}`); !strings.Contains(fmt.Sprint(out["link"]), "tab=users&origin=certificate") {
		t.Errorf("link: %v", out["link"])
	}
	if _, err := b.try("open_screen", `{"screen":"accounts","origin":"nope"}`); err == nil || !strings.Contains(err.Error(), "origin") {
		t.Errorf("an origin that does not exist must be refused: %v", err)
	}
	for _, screen := range []string{"acls", "flow", "brokers"} {
		if out, err := b.try("open_screen", `{"screen":"`+screen+`","origin":"certificate"}`); err == nil {
			t.Errorf("origin is of the accounts only, not of %s: %v", screen, out)
		}
	}
}

// On the bench whose accounts are named by their certificate, the tool and the route say the same.
func TestAccountsOfTheCertificatesBench(t *testing.T) {
	b := newBench(t, "clusters:\n  - {id: cert, sim: certificates}\n")
	b.collect(4)
	var oracle struct {
		Total     int
		Listeners []struct{ Name string }
		Items     []struct{ Name string }
	}
	b.apiGet("/clusters/cert/security/users?origin=certificate", &oracle)
	if oracle.Total == 0 || len(oracle.Listeners) == 0 {
		t.Fatalf("the bench names no account by certificate: %+v", oracle)
	}
	out := b.run("accounts", `{"cluster":"cert","origin":"certificate","limit":3}`)
	list, _ := out["accounts"].([]any)
	if int(out["accounts_matched"].(float64)) != oracle.Total || len(list) != 3 || len(out["listeners"].([]any)) != len(oracle.Listeners) {
		t.Fatalf("tool %v, API %+v", out, oracle)
	}
	if first := list[0].(map[string]any); first["origin"] != "certificate" || first["names"] == nil {
		t.Errorf("first account: %v", first)
	}
}

// A name that is refused, or that no listener asks for, has none to copy its rights to: the note does not propose it, alone or not.
func TestAccountsNeverProposeACopyWhereKafkaGivesNoName(t *testing.T) {
	body := certificatesUsers()
	item := func(why string) map[string]any {
		return map[string]any{"name": "CN=x," + why, "mechanisms": []any{}, "never": true, "never_why": why}
	}
	for name, c := range map[string]struct {
		why  []string
		copy bool
	}{
		"refused alone":  {[]string{"refused"}, false},
		"no certificate": {[]string{"refused", "no_certificate"}, false},
		"mixed":          {[]string{"refused", "short"}, true},
	} {
		var items []any
		for _, w := range c.why {
			items = append(items, item(w))
		}
		body["items"] = items
		out := runFake(t, map[string]any{"/clusters/x/security/users": body}, "accounts", `{"cluster":"x","origin":"certificate"}`)
		note := fmt.Sprint(out["never_note"])
		if strings.Contains(note, "plan_acl copy_from") != c.copy || !strings.Contains(note, "refused") && !c.copy {
			t.Errorf("%s: %s", name, note)
		}
	}
}
