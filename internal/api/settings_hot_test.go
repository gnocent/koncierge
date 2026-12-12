package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

// hotEnv is a settings server that puts the hot sections in force through a recorder instead of the
// registry: what it was asked, in the order the saves were applied.
type hotEnv struct {
	*settingsEnv
	mu      sync.Mutex
	calls   []hotCall
	applied []int // the order in which the changes were put in force (the index of the call)
	// fail makes the next preparation fail; gate, when set, blocks the preparation of the next call.
	fail error
	gate chan struct{}
	in   chan struct{}
}

type hotCall struct {
	change HotChange
	teams  []string
	min    time.Duration
}

func newHotEnv(t *testing.T) *hotEnv {
	t.Helper()
	h := &hotEnv{settingsEnv: newSettingsEnv(t)}
	live, _, err := config.Compose(h.file, "", config.Options{})
	if err != nil {
		t.Fatal(err)
	}
	h.srv.SetHot(live, func(next *config.Config, change HotChange) (func(), error) {
		call := hotCall{change: change, min: next.Alerts.MinDuration}
		for _, tm := range next.Teams {
			call.teams = append(call.teams, tm.Name)
		}
		h.mu.Lock()
		h.calls = append(h.calls, call)
		n, gate, in, fail := len(h.calls)-1, h.gate, h.in, h.fail
		h.gate, h.in, h.fail = nil, nil, nil
		h.mu.Unlock()
		if in != nil {
			close(in)
		}
		if gate != nil {
			<-gate
		}
		if fail != nil {
			return nil, fail
		}
		return func() {
			h.mu.Lock()
			h.applied = append(h.applied, n)
			h.mu.Unlock()
		}, nil
	})
	return h
}

func (h *hotEnv) called() []hotCall {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.calls)
}

// state is what GET /settings says of a section.
type sectionView struct {
	Key            string
	Apply, State   string
	AppliedVersion int64 `json:"applied_version"`
	Waiting        []string
	Error          string
	HotKeys        []string `json:"hot_keys"`
}

type settingsAnswer struct {
	Saved           int64
	Applied         int64
	StartedWith     int64 `json:"started_with"`
	Pending         []string
	RestartRequired bool `json:"restart_required"`
	Sections        []sectionView
}

func (h *hotEnv) get() (settingsAnswer, map[string]sectionView) {
	h.t.Helper()
	rec := h.root("GET", "/api/v1/settings", "")
	if rec.Code != 200 {
		h.t.Fatalf("GET /settings: %d %s", rec.Code, rec.Body.String())
	}
	var a settingsAnswer
	decode(h.t, rec, &a)
	by := map[string]sectionView{}
	for _, in := range a.Sections {
		by[in.Key] = in
	}
	return a, by
}

type hotAnswer struct {
	answer
	Sections   []sectionView `json:"sections_state"`
	Confirmed  bool
	ApplyError string `json:"apply_error"`
	Notice     string
}

func (h *hotEnv) hotSave(key, text string, base int64, extra string) hotAnswer {
	h.t.Helper()
	rec := h.save(key, text, base, extra)
	if rec.Code != 200 {
		h.t.Fatalf("save %s: %d %s", key, rec.Code, rec.Body.String())
	}
	var a hotAnswer
	decode(h.t, rec, &a)
	return a
}

// A save of the teams is in force at once: the answer says so, section by section, GET /settings agrees, the
// version is confirmed (a start must never go back before it), and the banner of a restart does not show.
func TestASaveOfTheTeamsIsPutInForceAtOnce(t *testing.T) {
	h := newHotEnv(t)
	a := h.hotSave("teams", teamsV1, 0, "")
	if a.Status != "saved" || a.Applies != "hot" || a.RestartRequired || !a.Confirmed || a.Version == nil || !a.Version.Confirmed || !strings.Contains(a.Message, "applied") {
		t.Fatalf("%+v", a)
	}
	if len(a.Sections) != 1 || a.Sections[0].Key != "teams" || a.Sections[0].State != "applied" || a.Sections[0].Apply != "hot" || a.Sections[0].AppliedVersion != 1 {
		t.Errorf("sections: %+v", a.Sections)
	}
	if calls := h.called(); len(calls) != 1 || !calls[0].change.Teams || calls[0].change.Masking || calls[0].change.Thresholds || !slices.Equal(calls[0].teams, []string{"payments"}) {
		t.Errorf("calls: %+v", calls)
	}
	if cur := h.current(); !cur.Confirmed {
		t.Errorf("the version is not confirmed in the database: %+v", cur)
	}
	got, by := h.get()
	if got.Saved != 1 || got.Applied != 1 || got.RestartRequired || len(got.Pending) != 0 || by["teams"].State != "applied" || by["teams"].Apply != "hot" || by["teams"].AppliedVersion != 1 {
		t.Errorf("GET /settings: %+v %+v", got, by["teams"])
	}

	// The same teams written otherwise change nothing in force, and are in force too.
	a = h.hotSave("teams", "# the same\n"+teamsV1, 1, "")
	if a.Applies != "hot" || len(h.called()) != 2 || h.called()[1].change.Teams {
		t.Errorf("a comment: %+v %+v", a.Applies, h.called())
	}
}

// A version that mixes a hot section and one that waits for a restart: the hot one is in force, the other
// is said to wait, the version is not confirmed and is not the one applied as a whole, and the restart is
// asked for. When the one that waits is put back as it was, the version is whole again and is confirmed.
func TestAVersionThatMixesHotAndColdSectionsIsPutInForceByHalf(t *testing.T) {
	h := newHotEnv(t)
	doc := teamsV2 + clustersV1
	rec := h.root("POST", "/api/v1/settings/import", `{"base_version":0,"text":`+quote(doc)+`}`)
	var a hotAnswer
	decode(t, rec, &a)
	if rec.Code != 200 || a.Status != "saved" || a.Applies != "restart" || !a.RestartRequired || a.Confirmed || a.Version.Confirmed {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	by := map[string]sectionView{}
	for _, in := range a.Sections {
		by[in.Key] = in
	}
	if by["teams"].State != "applied" || by["teams"].AppliedVersion != 1 || by["clusters"].State != "pending" || by["clusters"].Apply != "restart" || by["clusters"].AppliedVersion != 0 {
		t.Errorf("sections: %+v", a.Sections)
	}
	got, gby := h.get()
	if got.Saved != 1 || got.Applied != 0 || !got.RestartRequired || !slices.Equal(got.Pending, []string{"clusters"}) || gby["teams"].State != "applied" || gby["clusters"].State != "pending" {
		t.Errorf("GET /settings: %+v", got)
	}
	if h.current().Confirmed {
		t.Error("a version that waits for a restart is confirmed")
	}

	// The cold section is put back as it was (none): the version is whole.
	a = h.hotSave("clusters", "", 1, "")
	if a.Applies != "none" && a.Applies != "hot" || a.RestartRequired {
		t.Errorf("%+v", a)
	}
	got, _ = h.get()
	if got.Applied != 2 || got.RestartRequired || len(got.Pending) != 0 {
		t.Errorf("after: %+v", got)
	}
	if h.current().Confirmed {
		// Nothing was put in force by this save: nothing is claimed of a start either.
		t.Error("a save that put nothing in force is confirmed")
	}
}

// The objective of filling alone is a hot threshold.
func TestTheDiskTargetAloneIsPutInForceAtOnce(t *testing.T) {
	h := newHotEnv(t)
	a := h.hotSave("alerts", "alerts:\n  disk_target:\n    default: 80\n", 0, "")
	if a.Applies != "hot" || a.RestartRequired || !a.Confirmed || len(a.Sections[0].Waiting) != 0 {
		t.Fatalf("%+v", a)
	}
	if c := h.called(); len(c) != 1 || !c[0].change.Thresholds {
		t.Errorf("calls: %+v", c)
	}
}

func quote(s string) string { b, _ := json.Marshal(s); return string(b) }

// In alerts, the thresholds are in force at once and the other keys wait for a restart: the answer and
// GET /settings say which.
func TestOnlyTheThresholdsOfTheAlertsArePutInForce(t *testing.T) {
	h := newHotEnv(t)
	// A threshold alone.
	a := h.hotSave("alerts", "alerts:\n  saturation_days: 3\n  min_duration: 5m\n", 0, "")
	if a.Applies != "hot" || a.RestartRequired || !a.Confirmed || a.Sections[0].State != "applied" || len(a.Sections[0].Waiting) != 0 {
		t.Fatalf("a threshold: %+v", a)
	}
	if c := h.called(); len(c) != 1 || !c[0].change.Thresholds || c[0].change.Teams || c[0].change.Masking || c[0].min != 5*time.Minute {
		t.Errorf("calls: %+v", c)
	}
	// A threshold and a key that waits.
	a = h.hotSave("alerts", "alerts:\n  saturation_days: 4\n  min_duration: 5m\n  exclude: [no_reader]\n", 1, "")
	in := a.Sections[0]
	if a.Applies != "restart" || !a.RestartRequired || a.Confirmed || in.State != "partial" || in.Apply != "partial" || !slices.Equal(in.Waiting, []string{"exclude"}) || in.AppliedVersion != 2 {
		t.Fatalf("a threshold and exclude: %+v", a)
	}
	if !slices.Equal(in.HotKeys, config.HotAlertKeys) {
		t.Errorf("hot keys: %v", in.HotKeys)
	}
	// Only a key that waits: nothing is put in force, the section says it waits.
	a = h.hotSave("alerts", "alerts:\n  saturation_days: 4\n  min_duration: 5m\n  exclude: [no_reader, disk_imbalance]\n  webhook: {url: 'http://127.0.0.1:1/x'}\n", 2, "")
	if in := a.Sections[0]; in.State != "partial" || !slices.Equal(in.Waiting, []string{"exclude", "webhook"}) || in.AppliedVersion != 2 {
		t.Errorf("a key that waits: %+v", a.Sections)
	}
	if c := h.called(); c[2].change.Thresholds {
		t.Errorf("a key that waits is a threshold: %+v", c[2])
	}
	got, by := h.get()
	if !got.RestartRequired || by["alerts"].State != "partial" || !slices.Equal(by["alerts"].Waiting, []string{"exclude", "webhook"}) {
		t.Errorf("GET /settings: %+v %+v", got, by["alerts"])
	}
	// The keys that wait are back as they were: the section is in force.
	a = h.hotSave("alerts", "alerts:\n  saturation_days: 6\n  min_duration: 5m\n", 3, "")
	if in := a.Sections[0]; in.State != "applied" || len(in.Waiting) != 0 || in.AppliedVersion != 4 || !a.Confirmed || a.RestartRequired {
		t.Errorf("back: %+v %+v", a, in)
	}
}

// When the application fails the version stays saved and not confirmed, the state says so, and what is in
// force is what was before: nothing half done. The next save that goes through puts the section in force.
func TestAFailedApplicationLeavesTheVersionSavedAndTheOldSettingsInForce(t *testing.T) {
	h := newHotEnv(t)
	h.hotSave("teams", teamsV1, 0, "")
	h.mu.Lock()
	h.fail = errors.New("the masker cannot be built")
	h.mu.Unlock()
	a := h.hotSave("teams", teamsV2, 1, "")
	if a.Status != "saved" || a.Version == nil || a.Version.ID != 2 || a.Applies != "failed" || a.Confirmed || a.Version.Confirmed || !strings.Contains(a.ApplyError, "masker") ||
		!strings.Contains(a.Message, "NOT put in force") {
		t.Fatalf("%+v", a)
	}
	if in := a.Sections[0]; in.State != "failed" || in.AppliedVersion != 1 || !strings.Contains(in.Error, "masker") {
		t.Errorf("section: %+v", in)
	}
	if cur := h.current(); cur.ID != 2 || cur.Confirmed {
		t.Errorf("the version: %+v", cur)
	}
	got, by := h.get()
	if got.Saved != 2 || got.Applied != 1 || by["teams"].State != "failed" || by["teams"].AppliedVersion != 1 || !slices.Contains(got.Pending, "teams") {
		t.Errorf("GET /settings: %+v %+v", got, by["teams"])
	}
	if len(h.applied) != 1 {
		t.Errorf("something of the failed version was applied: %v", h.applied)
	}

	// A save of another section retries what failed: the teams of version 2 are in force with it.
	a = h.hotSave("clusters", clustersV1, 2, "")
	if a.Applies == "failed" {
		t.Fatalf("%+v", a)
	}
	got, by = h.get()
	// The clusters that this save brought wait for a restart: no version is wholly in force yet but the first.
	if by["teams"].State != "applied" || by["teams"].AppliedVersion != 3 || got.Applied != 1 || by["clusters"].State != "pending" {
		t.Errorf("after the retry: %+v %+v", got, by["teams"])
	}
}

// A secret file that is gone when the version is put in force is a failure of the application, told
// as one: the version is saved, and what is in force is what was.
func TestAFileOfASecretThatIsGoneFailsTheApplicationOnly(t *testing.T) {
	h := newHotEnv(t)
	key := filepath.Join(h.secrets, "hash.key")
	if err := os.WriteFile(key, []byte(strings.Repeat("k", 40)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	text := "masking:\n  hash_key_file: " + key + "\n  rules:\n    - {name: email, topics: [orders], fields: [value.email], method: hash}\n"
	if err := os.Remove(key); err != nil {
		t.Fatal(err)
	}
	a := h.hotSave("masking", text, 0, withPassword)
	if a.Status != "saved" || a.Applies != "failed" || a.Confirmed || a.Sections[0].State != "failed" || strings.Contains(a.ApplyError, strings.Repeat("k", 40)) {
		t.Fatalf("%+v", a)
	}
	if len(h.called()) != 0 {
		t.Errorf("a preparation was asked for with a configuration that does not read: %+v", h.called())
	}
	// The file is back: the next save of anything puts the masking in force.
	if err := os.WriteFile(key, []byte(strings.Repeat("k", 40)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a = h.hotSave("teams", teamsV1, 1, "")
	_, by := h.get()
	if by["masking"].State != "applied" || by["masking"].AppliedVersion != 2 || by["teams"].State != "applied" {
		t.Errorf("after: %+v %+v %+v", a.Sections, by["masking"], by["teams"])
	}
	if c := h.called(); len(c) != 1 || !c[0].change.Masking || !c[0].change.Teams {
		t.Errorf("calls: %+v", c)
	}
}

// Two saves are applied in the order they were saved in: the second waits for the application of the first,
// which is held up here.
func TestTwoSavesAreAppliedInTheOrderTheyWereSavedIn(t *testing.T) {
	h := newHotEnv(t)
	gate, in := make(chan struct{}), make(chan struct{})
	h.mu.Lock()
	h.gate, h.in = gate, in
	h.mu.Unlock()
	first := make(chan *httptest.ResponseRecorder, 1)
	go func() { first <- h.save("teams", teamsV1, 0, "") }()
	<-in // the first is saved, and is being prepared

	second := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		// Version 1 is saved: a second save can be made from it, and has to wait for its application.
		second <- h.save("teams", teamsV2, 1, "")
	}()
	time.Sleep(300 * time.Millisecond)
	if n := len(h.called()); n != 1 {
		t.Fatalf("the second save was prepared before the first was applied: %d calls", n)
	}
	select {
	case rec := <-second:
		t.Fatalf("the second save answered before the first was applied: %d %s", rec.Code, rec.Body.String())
	default:
	}
	close(gate)
	for i, ch := range []chan *httptest.ResponseRecorder{first, second} {
		rec := <-ch
		if rec.Code != 200 {
			t.Fatalf("save %d: %d %s", i+1, rec.Code, rec.Body.String())
		}
	}
	if h.current().ID != 2 || !slices.Equal(h.applied, []int{0, 1}) {
		t.Errorf("version %d, applied in the order %v", h.current().ID, h.applied)
	}
	if calls := h.called(); len(calls[0].teams) != 1 || len(calls[1].teams) != 2 {
		t.Errorf("calls: %+v", calls)
	}
	got, by := h.get()
	if got.Applied != 2 || by["teams"].AppliedVersion != 2 {
		t.Errorf("%+v %+v", got, by["teams"])
	}
}

// Saves that race with each other and with reads: each is saved and applied or is a conflict, never torn.
// Under -race.
func TestSavesAndReadsOfTheSettingsRaceCleanly(t *testing.T) {
	h := newHotEnv(t)
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if rec := h.root("GET", "/api/v1/settings", ""); rec.Code != 200 {
					t.Errorf("GET: %d", rec.Code)
					return
				}
			}
		}()
	}
	var saves sync.WaitGroup
	for i := range 4 {
		saves.Add(1)
		go func() {
			defer saves.Done()
			for range 5 {
				base := h.current().ID
				text := teamsV1
				if i%2 == 1 {
					text = teamsV2
				}
				if rec := h.save("teams", text+"# "+itoa(int64(i))+"\n", base, ""); rec.Code != 200 && rec.Code != 409 {
					t.Errorf("save: %d %s", rec.Code, rec.Body.String())
				}
			}
		}()
	}
	saves.Wait()
	close(stop)
	wg.Wait()
	got, by := h.get()
	if got.Applied != got.Saved || by["teams"].State != "applied" || by["teams"].AppliedVersion != got.Saved {
		t.Errorf("%+v %+v", got, by["teams"])
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !slices.IsSorted(h.applied) {
		t.Errorf("applied out of order: %v", h.applied)
	}
}

// The audit of a save that went through a weakening carries the kinds that were confirmed, never what they
// are about.
func TestTheAuditOfAConfirmedWeakeningHasTheKindsOnly(t *testing.T) {
	h := newHotEnv(t)
	rules := "masking:\n  rules:\n    - {name: secret-rule-name, topics: [orders-secret], fields: [value.card], method: all}\n"
	h.hotSave("teams", teamsV1, 0, "") // weakens nothing (the masking rule that follows now weakens: 27-R1)
	h.hotSave("masking", rules, 1, `"confirm_weaker":true`)
	rec := h.save("masking", "", 2, "")
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "confirm_weaker") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	a := h.hotSave("masking", "", 2, `"confirm_weaker":true`)
	if a.Status != "saved" {
		t.Fatalf("%+v", a)
	}
	lines := h.audits("settings.save")
	if len(lines) != 3 {
		t.Fatalf("%d lines", len(lines))
	}
	var first, last map[string]any
	json.Unmarshal(lines[len(lines)-1].Details, &first)
	json.Unmarshal(lines[0].Details, &last)
	if _, ok := first["weakened"]; ok {
		t.Errorf("a save that weakens nothing has the key: %v", first)
	}
	if w, _ := last["weakened"].([]any); len(w) != 1 || w[0] != "masking_rule_removed" {
		t.Errorf("the last line: %v", last)
	}
	for _, e := range lines {
		if strings.Contains(string(e.Details), "secret-rule-name") || strings.Contains(string(e.Details), "orders-secret") || strings.Contains(string(e.Details), "value.card") {
			t.Errorf("the audit says what the weakening is about: %s", e.Details)
		}
	}
}

// A dry run says how it would be put in force, section by section, and puts nothing in force.
func TestADryRunSaysHowItWouldBePutInForce(t *testing.T) {
	h := newHotEnv(t)
	rec := h.save("alerts", "alerts:\n  saturation_days: 3\n  exclude: [no_reader]\n", 0, `"dry_run":true`)
	var a hotAnswer
	decode(t, rec, &a)
	if rec.Code != 200 || a.Status != "dry_run" || a.Applies != "restart" || len(h.called()) != 0 {
		t.Fatalf("%d %+v", rec.Code, a)
	}
	var raw struct {
		WouldApply []struct{ Key, Apply string } `json:"would_apply"`
	}
	decode(t, rec, &raw)
	if len(raw.WouldApply) != 1 || raw.WouldApply[0].Key != "alerts" || raw.WouldApply[0].Apply != "partial" {
		t.Errorf("would apply: %+v", raw.WouldApply)
	}
	rec = h.save("teams", teamsV1, 0, `"dry_run":true`)
	decode(t, rec, &a)
	if a.Applies != "hot" {
		t.Errorf("teams: %+v", a)
	}
	if cur := h.current(); cur.ID != 0 {
		t.Errorf("a dry run saved %+v", cur)
	}
	_ = context.Background()
}

// A change of the groups exempted from the masking says when the exemption of a group stops: the directory is
// asked again at the next request of each account. (A group needs a directory, which this server does not
// have: the configuration in force is given one by hand.)
func TestAChangeOfTheExemptGroupsTellsWhenItTakesEffect(t *testing.T) {
	h := newHotEnv(t)
	a := h.hotSave("masking", "masking:\n  exempt:\n    users: [carol]\n", 0, `"confirm_weaker":true`)
	if a.Notice != "" || h.called()[0].change.ExemptGroups {
		t.Errorf("a user is not a group: %q %+v", a.Notice, h.called())
	}
	h.srv.settings.live.Masking.Exempt.Groups = []string{"cn=readers,dc=example"}
	a = h.hotSave("masking", "masking:\n  rules:\n    - {name: r, topics: [orders], fields: [value.a], method: all}\n", 1, `"confirm_weaker":true`)
	if !strings.Contains(a.Notice, "asked again") || !strings.Contains(a.Notice, "at the latest") || !h.called()[1].change.ExemptGroups {
		t.Errorf("a group taken off: %q %+v", a.Notice, h.called()[1])
	}
}

// 27-R4: the preview of an import (a dry run) works out how a version would be put in force from the
// configuration in force, while a save writes that configuration: both are under the lock of the
// settings, or the preview reads what is being written. Run under -race.
func TestAPreviewReadsTheConfigurationInForceUnderItsLock(t *testing.T) {
	h := newHotEnv(t)
	done := make(chan struct{})
	go func() { // the previews, with a change of the thresholds of alerts (they look at what is in force)
		defer close(done)
		for i := 0; i < 40; i++ {
			rec := h.importing("alerts:\n  min_duration: "+itoa(int64(i+2))+"m\n", h.current().ID, `"dry_run":true`)
			if rec.Code != 200 && rec.Code != 409 {
				t.Errorf("preview: %d %s", rec.Code, rec.Body.String())
				return
			}
		}
	}()
	for i := 0; i < 40; i++ { // the saves, which put the teams and the masking in force
		text := "teams:\n  - name: t" + itoa(int64(i)) + "\n    topics: ['^t']\n"
		if rec := h.save("teams", text, h.current().ID, ""); rec.Code != 200 && rec.Code != 409 {
			t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
		}
	}
	<-done
}

// 27-R5: the hot application reads the secrets of the sections that it puts in force (the key of the hash
// for the masking, none for the teams), not those of every section: a file that is gone from the
// clusters must not stop a hardening of the masking.
func TestAFileOfAnotherSectionDoesNotStopAHotApplication(t *testing.T) {
	h := newHotEnv(t)
	h.version("boss", store.SettingUI, "clusters:\n  - id: b\n    bootstrap: ['b:9092']\n    sasl: {mechanism: PLAIN, username: u, password_file: "+h.secrets+"/b.pw}\n", "")
	if err := os.Remove(filepath.Join(h.secrets, "b.pw")); err != nil {
		t.Fatal(err)
	}
	a := h.hotSave("masking", "masking:\n  rules:\n    - {name: r, topics: [orders], fields: [value.card], method: all}\n", 1, `"confirm_weaker":true`)
	if a.Applies != "hot" || a.ApplyError != "" || len(a.Sections) != 1 || a.Sections[0].State != "applied" {
		t.Fatalf("masking: %+v", a)
	}
	a = h.hotSave("teams", teamsV1, 2, "")
	if a.Applies != "hot" || a.ApplyError != "" {
		t.Fatalf("teams: %+v", a)
	}
	// The thresholds of alerts: the mail password of the alerts stays what it was in force.
	a = h.hotSave("alerts", "alerts:\n  min_duration: 3m\n", 3, "")
	if a.Applies != "hot" || a.ApplyError != "" {
		t.Fatalf("alerts: %+v", a)
	}
}

// A trial of an import (dry_run) reads the configuration in force while a save puts a new one in force: the
// two meet on the same values, and only the lock of the settings keeps them apart. Run under -race (train 2
// 27-X1: the access that the second review found unprotected).
func TestATrialOfAnImportAndAHotSaveDoNotRaceOnTheConfigurationInForce(t *testing.T) {
	h := newHotEnv(t)
	h.hotSave("alerts", "alerts:\n  min_duration: 3m\n", 0, "")
	var wg sync.WaitGroup
	stop := make(chan struct{})
	var trials, answered int
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			// Thresholds that a trial compares with the ones in force.
			text := "alerts:\n  min_duration: " + []string{"4m", "5m", "6m"}[i%3] + "\n  saturation_days: 3\n"
			rec := h.importing(text, h.current().ID, `"dry_run":true`)
			trials++
			if rec.Code == 200 {
				answered++
			}
		}
	}()
	base := h.current().ID
	for i := 0; i < 40; i++ {
		text := "alerts:\n  min_duration: " + []string{"7m", "8m"}[i%2] + "\n  saturation_days: " + string(rune('2'+i%5)) + "\n"
		rec := h.save("alerts", text, base, "")
		if rec.Code != 200 {
			t.Fatalf("save %d: %d %s", i, rec.Code, rec.Body.String())
		}
		base = h.current().ID
	}
	close(stop)
	wg.Wait()
	if trials == 0 || answered == 0 {
		t.Errorf("the trials did not run: %d trials, %d answered", trials, answered)
	}
}

// The bundle of diagnostic reads the configuration in force, not the one of the start: after a hot save of the teams, InForce has the new
// teams and the version of their section.
func TestInForceHasTheHotSectionsAsTheSavePutThemAndTheirVersion(t *testing.T) {
	h := newHotEnv(t)
	got, ok := h.srv.InForce()
	if !ok || len(got.Config.Teams) != 0 || len(got.Hot) != 0 {
		t.Fatalf("at the start: %+v %v", got, ok)
	}
	h.hotSave("teams", teamsV1, 0, "")
	got, _ = h.srv.InForce()
	if len(got.Config.Teams) != 1 || got.Config.Teams[0].Name != "payments" {
		t.Errorf("the teams in force are not those of the save: %+v", got.Config.Teams)
	}
	if s := got.Hot["teams"]; s.Version != 1 || s.State != "applied" {
		t.Errorf("hot: %+v", got.Hot)
	}
	// A copy: what the caller does to it does not reach the server.
	got.Config.Teams = nil
	if again, _ := h.srv.InForce(); len(again.Config.Teams) != 1 {
		t.Error("InForce gives the configuration itself, not a copy")
	}
}

// A rule alone is put in force at once: the section is hot, the preparation is told that the rules
// changed, and once applied the configuration in force has them, so that nothing of the alerts differs
// from the version any more (hot or cold).
func TestARuleAloneIsPutInForceAtOnce(t *testing.T) {
	h := newHotEnv(t)
	text := "alerts:\n  rules:\n    - {name: late, metric: group.lag_seconds, op: \">\", value: 60, for: 5m, off_in: [development]}\n"
	a := h.hotSave("alerts", text, 0, "")
	if a.Applies != "hot" || a.RestartRequired || !a.Confirmed || a.Sections[0].State != "applied" || len(a.Sections[0].Waiting) != 0 {
		t.Fatalf("a rule: %+v", a)
	}
	if c := h.called(); len(c) != 1 || !c[0].change.Rules || !c[0].change.Thresholds || c[0].change.Teams || c[0].change.Masking {
		t.Errorf("calls: %+v", c)
	}
	got, _ := h.srv.InForce()
	next, _, err := config.Compose(h.file, h.current().YAML, config.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if hot, cold := config.AlertsChange(got.Config.Alerts, next.Alerts); len(hot) != 0 || len(cold) != 0 {
		t.Errorf("after the application the alerts differ: hot %v cold %v", hot, cold)
	}
	if len(got.Config.Alerts.Rules) != 1 || got.Config.Alerts.Rules[0].Name != "late" {
		t.Errorf("rules in force: %+v", got.Config.Alerts.Rules)
	}
	// A dry run says the same before anything is written.
	a = h.hotSave("alerts", strings.Replace(text, "value: 60", "value: 90", 1), 1, "")
	if a.Applies != "hot" || !h.called()[1].change.Rules {
		t.Errorf("a second rule version: %+v", a)
	}
}
