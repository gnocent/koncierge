package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"koncierge/internal/auth/ldaptest"
)

// 27-R5: a confirmation (confirm_weaker) is about what the person was shown. The request carries the list of
// what it confirms (confirmed: kind, section and detail of the entries of `weaker`); the server writes only
// when every weakening that it finds at the time of the write is in that list, and answers 409 confirm_weaker
// with the whole list as it stands otherwise, the entries that were not confirmed marked `unconfirmed`. The
// boolean alone confirms nothing. (The helpers of these tests that "confirm" send the list of a dry run; the
// tests below send the exact request they mean, by raw.)

// weakEntry is an entry of `weaker`, as the answers serve it.
type weakEntry struct {
	Kind          string `json:"kind"`
	Section       string `json:"section"`
	Detail        string `json:"detail"`
	NeedsPassword bool   `json:"needs_password"`
	Unconfirmed   bool   `json:"unconfirmed"`
}

type weakProblem struct {
	Code   string      `json:"code"`
	Weaker []weakEntry `json:"weaker"`
}

func readWeak(t *testing.T, rec *httptest.ResponseRecorder) weakProblem {
	t.Helper()
	var p weakProblem
	decode(t, rec, &p)
	return p
}

// raw sends a request as it is: nothing is added to confirm it.
func (s *settingsEnv) raw(method, path, body string) *httptest.ResponseRecorder {
	return s.as(s.cookie, s.csrf, method, path, body)
}

// confirmedList is the JSON of entries as a request carries them in `confirmed`.
func confirmedList(entries ...weakEntry) string {
	if entries == nil {
		entries = []weakEntry{}
	}
	b, _ := json.Marshal(entries)
	return string(b)
}

// unconfirmedKinds lists the kinds of the entries that an answer marks unconfirmed.
func unconfirmedKinds(p weakProblem) string {
	var k []string
	for _, w := range p.Weaker {
		if w.Unconfirmed {
			k = append(k, w.Kind)
		}
	}
	return strings.Join(k, ",")
}

// The scenario of the defect: the super administrator saves the directory over plain ldap://, the screen
// shows him that and he confirms it; the test of the directory, made by the server during the same request,
// finds more (the account that was tested is not a super administrator): it is not written, whatever he
// confirmed, until the answer has shown him that too.
func TestWhatTheTestOfTheDirectoryFindsIsNotConfirmedByWhatWasShownBefore(t *testing.T) {
	s := newLDAPSettings(t)
	next := s.section(s.directory.PlainURL, ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN)

	// What the screen shows him before he confirms: the dry run (it does not contact the directory).
	dry := s.save("auth.ldap", next, 1, bobProof+`,"dry_run":true`)
	var shown struct{ Weaker []weakEntry }
	decode(t, dry, &shown)
	if dry.Code != 200 || len(shown.Weaker) != 2 {
		t.Fatalf("dry run: %d %s", dry.Code, dry.Body.String())
	}
	asShown := confirmedList(shown.Weaker...)

	// He confirms exactly that, with the account of a reader as the proof.
	rec := s.raw("PUT", sections+"auth.ldap", `{"base_version":1,"text":`+jsonString(next)+`,`+bobProof+`,"confirm_weaker":true,"confirmed":`+asShown+`}`)
	p := readWeak(t, rec)
	if rec.Code != 409 || p.Code != "confirm_weaker" || len(p.Weaker) != 3 || unconfirmedKinds(p) != "ldap_no_super_admin" {
		t.Fatalf("the test found one more and it was written, or not said: %d %s", rec.Code, rec.Body.String())
	}
	if s.current().ID != 1 || len(s.audits("settings.save")) != 0 {
		t.Fatal("something was written")
	}
	// The same through an import.
	rec = s.raw("POST", "/api/v1/settings/import", `{"base_version":1,"text":`+jsonString(next)+`,`+bobProof+`,"confirm_weaker":true,"confirmed":`+asShown+`}`)
	if p := readWeak(t, rec); rec.Code != 409 || unconfirmedKinds(p) != "ldap_no_super_admin" || s.current().ID != 1 {
		t.Fatalf("import: %d %s", rec.Code, rec.Body.String())
	}
	// He confirms the list that the answer gave: it is written, and the audit has the kinds.
	rec = s.raw("PUT", sections+"auth.ldap", `{"base_version":1,"text":`+jsonString(next)+`,`+bobProof+`,"confirm_weaker":true,"confirmed":`+confirmedList(p.Weaker...)+`}`)
	if rec.Code != 200 || s.current().ID != 2 {
		t.Fatalf("confirmed in full: %d %s", rec.Code, rec.Body.String())
	}
	var d struct{ Weakened []string }
	json.Unmarshal(s.audits("settings.save")[0].Details, &d)
	if strings.Join(d.Weakened, ",") != "ldap_without_tls,address_changed_with_secret,ldap_no_super_admin" {
		t.Errorf("the audit line: %s", s.audits("settings.save")[0].Details)
	}
}

// With the account of a super administrator nothing more than what was shown is found: the same confirmation
// is enough.
func TestTheConfirmationOfWhatWasShownIsEnoughWhenTheTestFindsNothingMore(t *testing.T) {
	s := newLDAPSettings(t)
	next := s.section(s.directory.PlainURL, ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN)
	var shown struct{ Weaker []weakEntry }
	decode(t, s.save("auth.ldap", next, 1, aliceProof+`,"dry_run":true`), &shown)
	rec := s.raw("PUT", sections+"auth.ldap", `{"base_version":1,"text":`+jsonString(next)+`,`+aliceProof+`,"confirm_weaker":true,"confirmed":`+confirmedList(shown.Weaker...)+`}`)
	if rec.Code != 200 || s.current().ID != 2 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

// Two weakenings at once (a rule of masking, an address that a secret is sent to), one confirmed: nothing is
// written, and the answer lists both, the one that was not confirmed marked, wherever it comes from.
func TestOnlyWhatIsConfirmedIsLifted(t *testing.T) {
	s := newSettingsEnv(t)
	good := "clusters:\n  - id: b\n    bootstrap: ['b:9092']\n    sasl: {mechanism: PLAIN, username: u, password_file: " + s.secrets + "/b.pw}\n"
	rule := "masking:\n  rules:\n    - {name: pci, topics: ['pay*'], fields: [value.card], method: all}\n"
	if rec := s.save("clusters", good, 0, withPassword); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	both := strings.Replace(good, "b:9092", "attacker.example:9092", 1) + rule
	var shown struct{ Weaker []weakEntry }
	decode(t, s.importing(both, 1, `"dry_run":true`), &shown)
	if len(shown.Weaker) != 2 {
		t.Fatalf("%+v", shown.Weaker)
	}
	var onlyRule weakEntry
	for _, w := range shown.Weaker {
		if w.Section == "masking" {
			onlyRule = w
		}
	}
	body := func(list string) string {
		return `{"base_version":1,"text":` + jsonString(both) + `,"confirm_weaker":true,"current_password":"` + testPassword + `","confirmed":` + list + `}`
	}
	rec := s.raw("POST", "/api/v1/settings/import", body(confirmedList(onlyRule)))
	if p := readWeak(t, rec); rec.Code != 409 || len(p.Weaker) != 2 || unconfirmedKinds(p) != "address_changed_with_secret" || s.current().ID != 1 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	// The same kind, another detail, is not the same weakening.
	moved := onlyRule
	moved.Detail = "another rule"
	if rec := s.raw("POST", "/api/v1/settings/import", body(confirmedList(moved, shown.Weaker[0], shown.Weaker[1]))); rec.Code != 200 {
		// (the list holds both of what was shown, the odd entry is extra: accepted)
		t.Fatalf("wider: %d %s", rec.Code, rec.Body.String())
	}
	if s.current().ID != 2 {
		t.Fatal("not written")
	}
}

// The boolean alone confirms nothing, at the three doors, and the answer says what was found.
func TestTheBooleanAloneConfirmsNothing(t *testing.T) {
	s := newSettingsEnv(t)
	rule := "masking:\n  rules:\n    - {name: pci, topics: ['pay*'], fields: [value.card], method: all}\n"
	if rec := s.save("masking", rule, 0, `"confirm_weaker":true`); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	if rec := s.save("masking", "", 1, `"confirm_weaker":true`); rec.Code != 200 { // v2: no rule
		t.Fatal(rec.Body.String())
	}
	for name, tc := range map[string]struct{ method, path, body string }{
		"save":       {"PUT", sections + "masking", `{"base_version":2,"text":` + jsonString(rule) + `,"confirm_weaker":true}`},
		"import":     {"POST", "/api/v1/settings/import", `{"base_version":2,"text":` + jsonString(rule) + `,"confirm_weaker":true}`},
		"rollback":   {"POST", "/api/v1/settings/versions/1/rollback", `{"base_version":2,"confirm_weaker":true}`},
		"empty list": {"PUT", sections + "masking", `{"base_version":2,"text":` + jsonString(rule) + `,"confirm_weaker":true,"confirmed":[]}`},
		"list without the boolean": {"PUT", sections + "masking", `{"base_version":2,"text":` + jsonString(rule) +
			`,"confirmed":[{"kind":"masking_rule_added","section":"masking","detail":"pci"}]}`},
	} {
		rec := s.raw(tc.method, tc.path, tc.body)
		p := readWeak(t, rec)
		if rec.Code != 409 || p.Code != "confirm_weaker" || len(p.Weaker) != 1 || !p.Weaker[0].Unconfirmed || s.current().ID != 2 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	// A list that is wider than what is found is accepted, at the rollback too.
	wider := confirmedList(weakEntry{Kind: "masking_rule_removed", Section: "masking", Detail: "elsewhere"}, weakEntry{Kind: "masking_rule_added", Section: "masking", Detail: "pci"})
	rec := s.raw("POST", "/api/v1/settings/versions/1/rollback", `{"base_version":2,"confirm_weaker":true,"confirmed":`+wider+`}`)
	if rec.Code != 200 || s.current().ID != 3 {
		t.Fatalf("a wider list: %d %s", rec.Code, rec.Body.String())
	}
}
