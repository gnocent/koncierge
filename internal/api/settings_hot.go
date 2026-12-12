package api

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

// The hot application of the settings. A version that was saved is put in force in the running server
// for three sections, without a restart; the others wait for one.
//
//   - teams: who owns the topics, the groups and the principals, and the channels of the teams.
//   - masking: the rules, the exemptions and the key of the method hash. A change of it also ends the
//     live tails and the exports that are open (they were opened under the rules of before).
//   - alerts, its thresholds only: min_duration, saturation_days, disk_target, abandoned_days, producer_silent, partitioning, future_timestamp.
//     Its rules, shipped and events are in force too. Its certificates, exclude, webhook and mail wait for a restart; so does what
//     else is saved with them (config.HotAlertKeys and ColdAlertKeys name every key).
//
// The save and its application are one step under one lock (settingsBase.apply): two saves are never
// applied out of the order they were saved in. The application is all or nothing: what is to be put in
// force is built first (HotPrepare), and nothing is changed unless all of it is ready; if it fails, the
// version stays saved and not confirmed, the settings in force are those of before, whole, and the state
// of the section says so (state "failed", with the reason).

// hotSections are the sections that a running server puts in force when they are saved (alerts: its
// thresholds). They are hot only for a server that was given a HotPrepare (SetHot).
var hotSections = map[string]bool{"teams": true, "masking": true, "alerts": true}

// HotChange says what a version changes, for the part of it that a running server puts in force.
type HotChange struct {
	Teams bool
	// Masking: the rules, the exemptions or the key of the hash changed; ExemptGroups: the groups
	// exempted from the masking changed (the directory is asked again about each account).
	Masking, ExemptGroups bool
	// Thresholds: a threshold of alerts changed.
	Thresholds bool
	// Rules: alerts.rules changed (the rules of the operators are compiled and swapped).
	Rules bool
	// Shipped: alerts.shipped changed (where the problems that Koncierge recognises are cut).
	Shipped bool
	// Events: alerts.events changed (the rules on events are swapped under the followers of the journals).
	Events bool
	// Procedures: alerts.procedures changed (the links of the team).
	Procedures bool
}

// HotPrepare checks that a configuration can be put in force for the sections that changed and gets
// everything ready: it returns the function that puts it in force, which cannot fail and does nothing
// but replace values under their readers. next is the whole configuration of the version, with its
// secrets read; the server it is put in force in has the one it started with.
type HotPrepare func(next *config.Config, change HotChange) (apply func(), err error)

// SetHot gives the server the configuration it runs with and what puts a change of the hot sections in
// force. Called once at the start, after SetSettingsBase. Without it a save is applied at the restart,
// for every section.
func (s *Server) SetHot(live *config.Config, prepare HotPrepare) {
	s.settings.mu.Lock()
	defer s.settings.mu.Unlock()
	cp := *live
	s.settings.live, s.settings.prepare = &cp, prepare
	s.settings.whole = s.settings.applied
	s.settings.hot = map[string]hotState{}
}

// hotState is where a hot section stands after a save was applied.
type hotState struct {
	// State is applied, pending (alerts: only keys that wait for a restart changed), partial (alerts: its
	// thresholds are in force, other keys wait for a restart) or failed (the application did not
	// succeed: the section is as it was).
	State string
	// Version is the version whose text of the section is in force.
	Version int64
	// Waiting are the keys of alerts that were saved and wait for a restart.
	Waiting []string
	// Error says why a failed application failed.
	Error string
}

const (
	stateApplied = "applied"
	statePending = "pending"
	statePartial = "partial"
	stateFailed  = "failed"
)

// modeOf is how a section is put in force, for the server that this view was read from.
func (v settingsView) modeOf(key string) string {
	switch {
	case !v.hotOn || !hotSections[key]:
		return "restart"
	case key == "alerts":
		return "partial"
	}
	return "hot"
}

// applyMode is how a section is put in force: hot, partial (the thresholds of alerts) or restart.
func (s *Server) applyMode(section string) string {
	s.settings.mu.RLock()
	defer s.settings.mu.RUnlock()
	switch {
	case s.settings.prepare == nil || !hotSections[section]:
		return "restart"
	case section == "alerts":
		return "partial"
	}
	return "hot"
}

// hotPlan is what a version would change in the running server.
type hotPlan struct {
	next                       *config.Config
	change                     HotChange
	alertsHot, alertsCold      []string
	err                        error
	teams, masking, thresholds bool
	// teamErr: the files of the headers of a team cannot be read. That team stays as it runs (or is not started);
	// the application of the teams fails when the save touches them, and no other section waits for it.
	teamErr error
}

// planHot compares the configuration of a version with the one in force. With secrets, it reads the files
// of the secrets (what the application does); without, it only looks (what a dry run does).
func (s *Server) planHot(file, text string, secrets bool) hotPlan {
	// The configuration in force is read under the lock that applyHot writes it under: a preview (a dry
	// run of an import) does not take the lock of the writes.
	s.settings.mu.RLock()
	live := s.settings.live
	s.settings.mu.RUnlock()
	var p hotPlan
	if live == nil {
		p.err = fmt.Errorf("the server cannot put settings in force without a restart")
		return p
	}
	// Only the files of what a hot application uses are read: the key of the hash of the masking (the
	// teams and the thresholds of alerts have no secret). A file that is gone from another section is
	// the business of the restart, not of this application.
	next, _, err := config.Compose(file, text, config.Options{ReadSecrets: secrets, SecretsOf: []string{"masking"}})
	if err != nil {
		p.err = err
		return p
	}
	p.next = next
	s.settings.mu.RLock()
	defer s.settings.mu.RUnlock()
	// The values of the headers of the webhooks are read like the password of the mail: those in force are kept
	// while the address and the files are the same, per team (by name) and for alerts.webhook; only a team whose
	// address or files changed has its files read. What is read for the teams is for their engine; the global
	// webhook waits for a restart, as its address does.
	if next.Alerts.Webhook.SameHeaders(live.Alerts.Webhook) {
		next.Alerts.Webhook.Headers = live.Alerts.Webhook.Headers
	}
	for i := range next.Teams {
		tm := &next.Teams[i]
		old := slices.IndexFunc(live.Teams, func(t config.Team) bool { return t.Name == tm.Name })
		switch {
		case old >= 0 && tm.Webhook.SameHeaders(live.Teams[old].Webhook):
			tm.Webhook.Headers = live.Teams[old].Webhook.Headers
		case secrets && len(tm.Webhook.HeaderFiles) > 0:
			if err := tm.Webhook.ReadHeaders(fmt.Sprintf("teams[%d].webhook", i)); err != nil {
				// A file that is gone is the business of the teams: the section fails as a whole and the teams
				// in force stay as they run (a renamed team included), the other sections are put in force.
				p.teamErr = err
			}
		}
	}
	if p.teamErr != nil {
		next.Teams = slices.Clone(live.Teams)
	}
	// The password of the mail was not read: it is the one in force while its file is the same, so that
	// it is not taken for a change of the alerts (the mail waits for a restart anyway).
	if next.Alerts.Mail.PasswordFile == live.Alerts.Mail.PasswordFile {
		next.Alerts.Mail.Password = live.Alerts.Mail.Password
	}
	p.teams = !reflect.DeepEqual(live.Teams, next.Teams)
	p.masking = !reflect.DeepEqual(live.Masking, next.Masking)
	p.alertsHot, p.alertsCold = config.AlertsChange(live.Alerts, next.Alerts)
	p.thresholds = len(p.alertsHot) > 0
	p.change = HotChange{Teams: p.teams, Masking: p.masking, Thresholds: p.thresholds, Rules: slices.Contains(p.alertsHot, "rules"), Shipped: slices.Contains(p.alertsHot, "shipped"), Events: slices.Contains(p.alertsHot, "events"), Procedures: slices.Contains(p.alertsHot, "procedures"),
		ExemptGroups: !slices.Equal(live.Masking.Exempt.Groups, next.Masking.Exempt.Groups)}
	return p
}

// predict says how the sections that a version changes would be put in force, for a dry run: the
// mode of each (hot, partial, restart) and the whole of it (hot, restart, none).
func (s *Server) predict(file, text string, changed []string) (applies string, modes map[string]string) {
	modes = map[string]string{}
	var plan *hotPlan
	for _, k := range changed {
		modes[k] = s.applyMode(k)
		if k == "alerts" && modes[k] == "partial" {
			if plan == nil {
				p := s.planHot(file, text, false)
				plan = &p
			}
			switch {
			case plan.err != nil, len(plan.alertsCold) > 0 && len(plan.alertsHot) == 0:
				modes[k] = "restart"
			case len(plan.alertsCold) == 0:
				modes[k] = "hot"
			}
		}
	}
	return wholeApplies(changed, func(k string) string { return modes[k] }), modes
}

// wholeApplies is the answer of a save as a whole: none, hot (all of it is in force), or restart (some of
// it waits for a restart).
func wholeApplies(changed []string, mode func(string) string) string {
	switch {
	case len(changed) == 0:
		return "none"
	case slices.ContainsFunc(changed, func(k string) bool { return mode(k) != "hot" }):
		return "restart"
	}
	return "hot"
}

// hotOutcome is what the application of a saved version came to.
type hotOutcome struct {
	// Applied are the sections put in force now; Failed those that could not be, with Error.
	Applied, Failed []string
	Error           string
	// ExemptGroups: the groups exempted from the masking changed, and the directory is asked again.
	ExemptGroups bool
	// Confirmed: the version is wholly in force, and a start is not needed to accept it.
	Confirmed bool
}

// applyHot puts a version that was just saved in force, for the hot sections that it brings, or that an
// earlier failure left waiting. v is the view before the save. It is called under the lock of the
// writes. It never fails the save: what goes wrong is in the outcome and in the state of the sections.
func (s *Server) applyHot(ctx context.Context, v settingsView, saved store.SettingVersion, changed []string) (out hotOutcome) {
	if !v.hotOn {
		return out
	}
	hot := func(k string) bool { return slices.Contains(changed, k) }
	failedBefore := false
	for _, h := range v.hot {
		failedBefore = failedBefore || h.State == stateFailed
	}
	var plan hotPlan
	planned := false
	if !hot("teams") && !hot("masking") && !hot("alerts") && !failedBefore {
		// A text can carry a hot section that differs from the one in force without changing it from the
		// version it was saved over: the current version that the start refused, which reads, is such a
		// version (its masking was never in force). The application puts in force what differs from what
		// runs, so it must be told, and the state of the section must say it.
		plan, planned = s.planHot(v.file, saved.YAML, true), true
		if plan.err != nil || !(plan.teams || plan.masking || plan.thresholds) {
			s.settings.mu.Lock()
			defer s.settings.mu.Unlock()
			s.markWhole(v, saved.ID, saved.YAML)
			return out
		}
	}
	fail := func(err error) hotOutcome {
		out = hotOutcome{Error: err.Error()}
		s.settings.mu.Lock()
		defer s.settings.mu.Unlock()
		for _, k := range []string{"teams", "masking", "alerts"} {
			if hot(k) || v.hot[k].State == stateFailed {
				prev := s.settings.hot[k]
				s.settings.hot[k] = hotState{State: stateFailed, Version: prev.version(v.applied), Waiting: prev.Waiting, Error: out.Error}
				out.Failed = append(out.Failed, k)
			}
		}
		s.log.Error("settings: the hot application failed, the settings in force are those of before", "version", saved.ID, "sections", strings.Join(out.Failed, ","), "err", err)
		return out
	}
	if !planned {
		plan = s.planHot(v.file, saved.YAML, true)
	}
	if plan.err != nil {
		return fail(plan.err)
	}
	// The teams of this save cannot be put in force when a file of a header is gone; masking and thresholds are,
	// with the teams as they run.
	if plan.teamErr != nil {
		s.log.Error("settings: the files of the headers of a team cannot be read, the teams in force are those of before", "version", saved.ID, "err", plan.teamErr)
	}
	teamFailed := plan.teamErr != nil && (hot("teams") || v.hot["teams"].State == stateFailed)
	apply, err := s.settings.prepare(plan.next, plan.change)
	if err != nil {
		return fail(err)
	}
	apply() // cannot fail
	out.ExemptGroups = plan.change.ExemptGroups

	s.settings.mu.Lock()
	defer s.settings.mu.Unlock()
	live := s.settings.live
	live.Teams, live.Masking = plan.next.Teams, plan.next.Masking
	live.Alerts = live.Alerts.WithThresholds(plan.next.Alerts)
	// What a section is put in force for: its text changed in this save, or what runs is not what the text
	// says (see above), or an earlier application of it failed.
	touch := map[string]bool{
		"teams":   (hot("teams") || plan.teams || v.hot["teams"].State == stateFailed) && plan.teamErr == nil,
		"masking": hot("masking") || plan.masking || v.hot["masking"].State == stateFailed,
		"alerts":  hot("alerts") || plan.thresholds || v.hot["alerts"].State == stateFailed,
	}
	set := func(k string, st hotState) {
		prev, ok := s.settings.hot[k]
		switch {
		case k == "alerts" && st.State != stateApplied && len(plan.alertsHot) == 0:
			// Only keys that wait changed: the thresholds in force are those of before.
			st.Version = prev.version(v.applied)
		case !ok || prev.State != stateApplied || touch[k] || st.State != stateApplied:
			st.Version = saved.ID
		default:
			st.Version = prev.Version
		}
		s.settings.hot[k] = st
	}
	// A section whose text did not change is left alone unless it was failed or differs from what runs: it
	// is in force now.
	if touch["teams"] {
		set("teams", hotState{State: stateApplied})
		out.Applied = append(out.Applied, "teams")
	}
	if touch["masking"] {
		set("masking", hotState{State: stateApplied})
		out.Applied = append(out.Applied, "masking")
	}
	if touch["alerts"] {
		st := hotState{State: stateApplied}
		if len(plan.alertsCold) > 0 {
			st = hotState{State: statePending, Waiting: plan.alertsCold}
			if len(plan.alertsHot) > 0 || s.settings.hot["alerts"].State == statePartial {
				st.State = statePartial
			}
		}
		set("alerts", st)
		out.Applied = append(out.Applied, "alerts")
	}
	if teamFailed {
		prev := s.settings.hot["teams"]
		out.Error = plan.teamErr.Error()
		s.settings.hot["teams"] = hotState{State: stateFailed, Version: prev.version(v.applied), Waiting: prev.Waiting, Error: out.Error}
		out.Failed = append(out.Failed, "teams")
	}
	out.Confirmed = s.markWhole(v, saved.ID, saved.YAML) && len(out.Applied) > 0 && plan.teamErr == nil
	return out
}

// markWhole notes that a version is wholly in force when no section of it waits for a restart or failed. The
// lock of the settings is held.
func (s *Server) markWhole(v settingsView, id int64, text string) bool {
	if len(s.waiting(v, text)) > 0 {
		return false
	}
	s.settings.whole = id
	return true
}

// version is the version of a section that a failure leaves in force: the one it had, or the one the
// server started with.
func (h hotState) version(started int64) int64 {
	if h.Version > 0 {
		return h.Version
	}
	return started
}

// waiting names the sections that are not in force for the text of a version: those that wait for a
// restart (changed from the version the server started with, and not hot), and the hot ones that
// are partial or failed. The lock of the settings is held.
func (s *Server) waiting(v settingsView, text string) []string {
	var out []string
	changed, err := config.ChangedSections(v.appliedYAML, text)
	if err != nil {
		return []string{"?"}
	}
	for _, k := range changed {
		if !hotSections[k] {
			out = append(out, k)
		}
	}
	for _, k := range []string{"teams", "masking", "alerts"} {
		if st := s.settings.hot[k].State; st == statePending || st == statePartial || st == stateFailed {
			out = append(out, k)
		}
	}
	return out
}

// InForce is the configuration the server runs with and where its settings stand, for the diagnostic bundle.
type InForce struct {
	// Config is a copy of the configuration in force: the one of the start, with the hot sections as the saves put them in force.
	Config config.Config
	// Started is the version of the settings the server started with (0: the file alone).
	Started int64
	// Hot says, for each hot section (teams, masking, alerts), the version in force and where it stands (applied, pending, partial,
	// failed); a section that no save touched since the start is not listed (it is the version of the start).
	Hot map[string]HotSection
}

// HotSection is where a hot section stands.
type HotSection struct {
	Version int64  `json:"version"`
	State   string `json:"state"`
}

// InForce gives the configuration in force and the versions of the hot sections; false when the server was not given its configuration
// (SetHot).
func (s *Server) InForce() (InForce, bool) {
	s.settings.mu.RLock()
	defer s.settings.mu.RUnlock()
	if s.settings.live == nil {
		return InForce{}, false
	}
	out := InForce{Config: *s.settings.live, Started: s.settings.applied, Hot: map[string]HotSection{}}
	for k, h := range s.settings.hot {
		out.Hot[k] = HotSection{Version: h.version(s.settings.applied), State: h.State}
	}
	return out, true
}
