package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"koncierge/internal/auth"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// The routes of the settings are for the super administrators, in a session (api.Super): a reader, an
// operator, a personal token, the assistant and the MCP server get 404 on them. They keep the texts
// of the versions in the database and read them back as text, never as a structure written again from
// the configuration: no secret is in what they answer, and what they write to the audit trail and to
// the journal is the number of a version, the names of sections and a hash, never a text.

// settingsBase is what the routes validate against and compare with: the configuration file as the
// server read it, and the version of the settings that it applied.
type settingsBase struct {
	// apply makes a save and its application one step: see settings_hot.go. It is taken before mu.
	apply    sync.Mutex
	mu       sync.RWMutex
	file     string
	applied  int64 // the version the server started with
	fromYAML bool
	// maskingClosed: the masking rules are not in force, the messages and the actions are closed (see
	// masking_closed.go).
	maskingClosed bool
	// fallback is what the start did when the current version did not hold (nil: nothing).
	fallback *config.SettingsFallback
	// What the hot application keeps (SetHot): the configuration in force, what puts a change in
	// force (nil: nothing is hot), where each hot section stands, and the latest version that is wholly
	// in force (the one the server started with until a save is applied).
	live    *config.Config
	prepare HotPrepare
	hot     map[string]hotState
	whole   int64
	// bootstrap is what the server read of the bootstrap keys of the file (nil: not told).
	bootstrap *bootstrapView
}

// SetSettingsBase tells the server the text of the configuration file, the version of the settings
// that the server was started with (0: none) and whether the database was left aside
// (-settings-from-yaml). Called once at the start.
func (s *Server) SetSettingsBase(file string, applied int64, fromYAML bool) {
	s.settings.mu.Lock()
	defer s.settings.mu.Unlock()
	s.settings.file, s.settings.applied, s.settings.fromYAML = file, applied, fromYAML
}

// SetSettingsFallback tells the server what the start did when the current version of the settings
// did not hold: which versions it refused and why, which one it applied instead, or that no version
// holds and the server runs on the file alone (the repair mode). Called once at the start, with
// nil when the start applied the current version.
func (s *Server) SetSettingsFallback(fb *config.SettingsFallback) {
	s.settings.mu.Lock()
	defer s.settings.mu.Unlock()
	s.settings.fallback = fb
}

// RepairMode says that the server runs without the settings of the database: no version of them
// holds (the degraded start), or the database was left aside (-settings-from-yaml). It is the mode
// where a valid text can be imported to repair them even though nothing else is written, and where
// nothing is put in force: see repairRefusal and commit (settings_write.go).
func (s *Server) RepairMode() bool {
	s.settings.mu.RLock()
	defer s.settings.mu.RUnlock()
	return s.settings.fromYAML || (s.settings.fallback != nil && s.settings.fallback.Degraded)
}

// appliedVersion is the latest version that is wholly in force.
func (s *Server) appliedVersion() int64 {
	s.settings.mu.RLock()
	defer s.settings.mu.RUnlock()
	if s.settings.prepare != nil {
		return s.settings.whole
	}
	return s.settings.applied
}

func (s *Server) settingsState() (file string, applied int64, fromYAML bool) {
	s.settings.mu.RLock()
	defer s.settings.mu.RUnlock()
	return s.settings.file, s.settings.applied, s.settings.fromYAML
}

// stateRefused is the state of a section of the current version that the start refused (see
// settingsView.refusedSections): the others are in settings_hot.go.
const stateRefused = "refused"

// Reasons why a section cannot be changed from the settings.
const (
	reasonBootstrap     = "bootstrap"
	reasonSecretInline  = "secret_inline"
	reasonLDAPNeedsTest = "ldap_needs_test"
)

// settingsProblem is the body of an error of the settings: the usual error and code, and what each
// code adds (the place of an error, who saved meanwhile, what weakens a guard, what an import
// refuses).
type settingsProblem struct {
	Error string `json:"error"`
	Code  string `json:"code"`
	// invalid_settings: the section that holds the error and the line in its text, from 1 (0: no
	// line); FromFile says that the line is in the configuration file, which no one can change here.
	Section  string `json:"section,omitempty"`
	Line     int    `json:"line,omitempty"`
	FromFile bool   `json:"from_file,omitempty"`
	// version_conflict: the current version, who saved it and when (Unix ms).
	Current int64  `json:"current,omitempty"`
	By      string `json:"by,omitempty"`
	Ts      int64  `json:"ts,omitempty"`
	// confirm_weaker.
	Weaker []config.Weakening `json:"weaker,omitempty"`
	// import_refused.
	Refused []refusal `json:"refused,omitempty"`
	// ldap_test_failed: what the test of the directory saw.
	Test *auth.DirectoryTest `json:"test,omitempty"`
	// invalid_settings, for a rule of the alerts: the field of the rule at fault and the stable code of
	// the refusal (code stays invalid_settings, which the screens classify by).
	Field     string `json:"field,omitempty"`
	FieldCode string `json:"field_code,omitempty"`
	// Fields are paths of fields, never values.
	Fields []string `json:"fields,omitempty"`
}

// refusal is a section that an import cannot take, and why: code is secret_inline, kept_in_file or
// ldap_needs_test.
type refusal struct {
	Section string   `json:"section"`
	Code    string   `json:"code"`
	Reason  string   `json:"reason"`
	Fields  []string `json:"fields,omitempty"`
}

func writeProblem(w http.ResponseWriter, status int, p settingsProblem) {
	WriteJSON(w, status, p)
}

// versionView is a version as the routes show it: its record without the text, and where it stands.
type versionView struct {
	store.SettingVersion
	// Sections are the sections that it changes from the version before it.
	Sections []string `json:"sections"`
	// Applied: the server runs with this version. Current: it is the latest saved.
	Applied bool `json:"applied"`
	Current bool `json:"current"`
	// Changes names what differs, in the list and the detail of the versions: absent when a text
	// does not read.
	Changes *[]sectionChange `json:"changes,omitempty"`
}

// sectionChange is what a version changes in a section: how many lines, and the names of what is
// added, removed or changed.
type sectionChange struct {
	Section      string             `json:"section"`
	Status       string             `json:"status"`
	Apply        string             `json:"apply"`
	LinesAdded   int                `json:"lines_added"`
	LinesRemoved int                `json:"lines_removed"`
	Added        config.NamedChange `json:"added"`
	Removed      config.NamedChange `json:"removed"`
	Changed      config.NamedChange `json:"changed"`
	// Reordered are those whose rank changes, where the order decides (teams, masking rules).
	Reordered config.NamedChange `json:"reordered"`
}

// sectionChanges compares two documents of settings; nil when one does not read.
func (s *Server) sectionChanges(from, to string) *[]sectionChange {
	if !config.Readable(from) || !config.Readable(to) {
		return nil
	}
	diffs, err := s.diffSettings(from, to)
	if err != nil {
		return nil
	}
	out := []sectionChange{}
	for _, d := range diffs {
		c := sectionChange{Section: d.Section, Status: d.Status, Apply: d.Apply, LinesAdded: d.Added, LinesRemoved: d.Removed}
		if c.Added, c.Removed, c.Changed, c.Reordered, err = config.SectionChanges(from, to, d.Section); err != nil {
			return nil
		}
		out = append(out, c)
	}
	return &out
}

// sectionInfo is a section of the configuration as the screen lists it.
type sectionInfo struct {
	Key string `json:"key"`
	// Where is database, or file: the bootstrap sections and those that the file keeps.
	Where    string `json:"where"`
	ReadOnly bool   `json:"read_only"`
	// Reason says why it is read only: bootstrap, secret_inline; ldap_needs_test on a section that is
	// not read only: it is saved with a test of connection and the current password.
	Reason string `json:"reason,omitempty"`
	// Fields are the paths of the secrets written inline (reason secret_inline), never their values.
	Fields []string `json:"fields,omitempty"`
	// Present says that the section has a text.
	Present bool `json:"present"`
	// Count is the number of clusters, of teams, of masking rules or of rules of the alerts.
	Count *int `json:"count,omitempty"`
	// ThresholdsSet are the thresholds that the text of alerts writes: empty, they are all the defaults.
	ThresholdsSet *[]string `json:"thresholds_set,omitempty"`
	// Apply is how a save of it is put in force: hot, restart, or partial (alerts: its thresholds
	// are hot, its other keys wait for a restart, see HotKeys).
	Apply string `json:"apply"`
	// State is where it stands: applied (in force), pending (saved, waits for a restart), partial
	// (alerts: the thresholds are in force, Waiting wait for a restart) or failed (the application did
	// not succeed: the section in force is the one before, see Error).
	State string `json:"state,omitempty"`
	// AppliedVersion is the version whose text of the section is in force (for alerts, of its
	// thresholds). Waiting are the keys of alerts that wait for a restart.
	AppliedVersion int64    `json:"applied_version,omitempty"`
	Waiting        []string `json:"waiting,omitempty"`
	Error          string   `json:"error,omitempty"`
	HotKeys        []string `json:"hot_keys,omitempty"`
}

// settingsView gathers what the routes read of the current state.
type settingsView struct {
	cur     store.SettingVersion
	haveCur bool
	// prev is the text that a write is compared with and validated against, and that a section is read from
	// for editing: the current version; when that one does not read, the version in force when the start fell
	// back from it (replaces is then the refused version, and the new version has the version in force as
	// its parent), or, in the repair mode, nothing (a write is then checked as a first version is).
	prev        string
	replaces    int64
	file        string
	applied     int64
	appliedYAML string
	fromYAML    bool
	// fallback is what the start did about a version that did not hold (nil: nothing).
	fallback *config.SettingsFallback
	// hotOn says that the server puts the hot sections in force; hot is where each stands; whole is the
	// latest version that is wholly in force.
	hotOn bool
	hot   map[string]hotState
	whole int64
	// heldBack are the sections that the file keeps for a secret written in it, with the paths.
	heldBack map[string][]string
}

func (s *Server) loadSettings(ctx context.Context) (settingsView, error) {
	v := settingsView{heldBack: map[string][]string{}}
	v.file, v.applied, v.fromYAML = s.settingsState()
	s.settings.mu.RLock()
	v.fallback = s.settings.fallback
	v.hotOn, v.whole, v.hot = s.settings.prepare != nil, s.settings.applied, map[string]hotState{}
	if v.hotOn {
		v.whole = s.settings.whole
	}
	for k, h := range s.settings.hot {
		v.hot[k] = h
	}
	s.settings.mu.RUnlock()
	cur, err := s.store.CurrentSetting(ctx)
	switch {
	case err == nil:
		v.cur, v.haveCur = cur, true
	case !errors.Is(err, store.ErrNotFound):
		return v, err
	}
	if v.applied > 0 {
		if a, err := s.store.Setting(ctx, v.applied); err == nil {
			v.appliedYAML = a.YAML
		} else if !errors.Is(err, store.ErrNotFound) {
			return v, err
		}
	}
	if v.prev = v.cur.YAML; !config.Readable(v.prev) {
		switch {
		case v.repair():
			v.prev = ""
		case v.currentRefused() && v.applied > 0:
			// The start refused this version and fell back: the one in force is what a write works from.
			v.prev, v.replaces = v.appliedYAML, v.cur.ID
		}
	}
	ext, err := config.ExtractSettings(v.file)
	if err != nil {
		return v, fmt.Errorf("the configuration file: %w", err)
	}
	parts, _ := config.SplitSettings(v.prev)
	inBase := map[string]bool{}
	for _, p := range parts {
		inBase[p.Key] = true
	}
	for _, h := range ext.HeldBack {
		if !inBase[h.Section] {
			v.heldBack[h.Section] = h.Fields
		}
	}
	return v, nil
}

// repair says that the server runs without the settings of the database: see RepairMode.
func (v settingsView) repair() bool {
	return v.fromYAML || (v.fallback != nil && v.fallback.Degraded)
}

// pending are the sections that wait for a restart or failed: those whose text in the current version
// is not the one of the version the server started with, but for the hot sections, which a save put in
// force (their state says where they stand).
func (v settingsView) pending() []string {
	if v.currentRefused() {
		// A restart refuses the version again: nothing waits for one (see refusedSections).
		return nil
	}
	p, err := config.ChangedSections(v.appliedYAML, v.cur.YAML)
	if err != nil {
		return nil
	}
	var out []string
	for _, k := range p {
		if _, tracked := v.hot[k]; !(v.hotOn && hotSections[k] && tracked) {
			out = append(out, k)
		}
	}
	for _, k := range []string{"teams", "masking", "alerts"} {
		if st := v.hot[k].State; st == statePending || st == statePartial || st == stateFailed {
			out = append(out, k)
		}
	}
	return out
}

// currentRefused says that the current version is one that the start refused: it is not in force and
// a restart would refuse it again, until it is corrected (a new version) or rolled back.
func (v settingsView) currentRefused() bool {
	if v.fallback == nil || !v.haveCur {
		return false
	}
	return slices.ContainsFunc(v.fallback.Refused, func(r config.RefusedSetting) bool { return r.Version == v.cur.ID })
}

// refusedSections are the sections of the current version that are not in force because the start
// refused it: those it changes from what is in force (the whole of it in the repair mode).
func (v settingsView) refusedSections() []string {
	if !v.currentRefused() {
		return nil
	}
	changed, _ := config.ChangedSections(v.appliedYAML, v.cur.YAML)
	return changed
}

// info describes one section of the settings.
func (v settingsView) info(key string, parts map[string]bool, pending []string) sectionInfo {
	in := sectionInfo{Key: key, Where: "database", Apply: v.modeOf(key), Present: parts[key], AppliedVersion: v.applied}
	if fields, held := v.heldBack[key]; held {
		in.Where, in.ReadOnly, in.Reason, in.Fields, in.Present = "file", true, reasonSecretInline, fields, true
		return in
	}
	if key == "auth.ldap" {
		// Writable, but only with a test of connection and the current password: see settings_ldap.go.
		in.Reason = reasonLDAPNeedsTest
	}
	in.State = stateApplied
	if slices.Contains(v.refusedSections(), key) {
		in.State = stateRefused
		return in
	}
	if v.hotOn && key == "alerts" {
		in.HotKeys = config.HotAlertKeys
	}
	if h, ok := v.hot[key]; ok && v.hotOn && hotSections[key] {
		in.State, in.AppliedVersion, in.Waiting, in.Error = h.State, h.Version, h.Waiting, h.Error
		return in
	}
	if slices.Contains(pending, key) {
		in.State = statePending
	}
	return in
}

func (s *Server) versionView(v store.SettingVersion, sections []string, applied, current int64) versionView {
	v.YAML = ""
	if sections == nil {
		sections = []string{}
	}
	return versionView{SettingVersion: v, Sections: sections, Applied: v.ID == applied, Current: v.ID == current}
}

// handleSettings lists the sections, the saved version and the applied one.
func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	v, err := s.loadSettings(r.Context())
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	parts, _ := config.SplitSettings(v.prev)
	inBase := map[string]bool{}
	for _, p := range parts {
		inBase[p.Key] = true
	}
	pending := v.pending()
	counts := config.SettingsCounts(v.prev)
	sections := []sectionInfo{
		{Key: "server", Where: "file", ReadOnly: true, Reason: reasonBootstrap, Present: true, Apply: "restart"},
		{Key: "auth", Where: "file", ReadOnly: true, Reason: reasonBootstrap, Present: true, Apply: "restart"},
	}
	for _, k := range config.SettingsKeys {
		in := v.info(k, inBase, pending)
		if n, ok := counts[k]; ok && in.Present && in.Where == "database" {
			in.Count = &n
		}
		if k == "alerts" && in.Where == "database" {
			in.ThresholdsSet = thresholdsSet(v.prev)
		}
		sections = append(sections, in)
	}
	confirmed, err := s.store.LastConfirmedSetting(r.Context())
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.Fail(w, r, err)
		return
	}
	out := map[string]any{
		// The version a start goes back to when the saved one does not hold.
		"confirmed": confirmed.ID,
		// applied is the latest version that is wholly in force; started_with the one the server started
		// with; what is in force of the sections, one by one, is in sections.
		"saved": v.cur.ID, "applied": v.whole, "started_with": v.applied, "from_yaml": v.fromYAML,
		"pending": nonNil(pending), "restart_required": s.restartRequired(v, pending),
		// masking_closed: the masking rules are not in force, so the messages and the actions answer
		// 503 masking_unavailable for everybody (the repair mode, -settings-from-yaml over a database).
		"masking_closed": s.MaskingClosed(),
		"version":        nil, "sections": sections,
	}
	if v.haveCur {
		out["version"] = s.versionView(v.cur, nil, v.whole, v.cur.ID)
	}
	if v.fallback != nil {
		// What the start did about a version that did not hold: the screen says "version N was refused
		// at the start: correct it", and not "restart required", for it.
		out["fallback"] = fallbackView{SettingsFallback: *v.fallback, CurrentRefused: v.currentRefused()}
	}
	WriteJSON(w, http.StatusOK, out)
}

// thresholdKeys are the keys of alerts that move a threshold of the screen.
var thresholdKeys = []string{"saturation_days", "disk_target", "abandoned_days", "producer_silent", "partitioning", "future_timestamp", "certificates"}

// thresholdsSet names those that the text of the settings writes; nil when it cannot be read.
func thresholdsSet(text string) *[]string {
	value, err := config.SectionValue(text, "alerts")
	if err != nil {
		return nil
	}
	written, _ := value.(map[string]any)
	out := []string{}
	for _, k := range thresholdKeys {
		if _, ok := written[k]; ok {
			out = append(out, k)
		}
	}
	return &out
}

// inForce is a section as it runs, in the form of value: the version that a save last put in force,
// else the one of the start; for alerts, its hot keys from the first and the others from the second.
// Never InForce(), which holds the secrets as they were read. known is false when it cannot be told.
func (s *Server) inForce(ctx context.Context, v settingsView, in sectionInfo) (value any, known bool, err error) {
	if in.Where != "database" {
		return nil, false, nil
	}
	at := func(version int64) (any, bool, error) {
		var text string
		switch {
		case version == 0 && v.cur.ID > 0 && v.repair():
			// The server runs without what the database holds.
			return nil, false, nil
		case version == 0:
			ext, err := config.ExtractSettings(v.file) // leaves the secrets written inline
			if err != nil {
				return nil, false, fmt.Errorf("the configuration file: %w", err)
			}
			text = ext.Text
		case version == v.applied:
			text = v.appliedYAML
		default:
			a, err := s.store.Setting(ctx, version)
			if err != nil {
				return nil, false, err
			}
			text = a.YAML
		}
		val, unreadable := config.SectionValue(text, in.Key)
		return val, unreadable == nil, nil
	}
	now, known, err := at(in.AppliedVersion)
	if err != nil || !known || in.Key != "alerts" || in.AppliedVersion == v.applied {
		return now, known, err
	}
	start, known, err := at(v.applied)
	if err != nil || !known {
		return nil, false, err
	}
	out := map[string]any{}
	hot, _ := now.(map[string]any)
	cold, _ := start.(map[string]any)
	for k, x := range cold {
		if !slices.Contains(config.HotAlertKeys, k) {
			out[k] = x
		}
	}
	for k, x := range hot {
		if slices.Contains(config.HotAlertKeys, k) {
			out[k] = x
		}
	}
	if len(out) == 0 {
		return nil, true, nil
	}
	return out, true, nil
}

// fallbackView is the state of a start that did not apply the current version, as the overview serves it.
type fallbackView struct {
	config.SettingsFallback
	// CurrentRefused: the current version is one of the refused: nothing newer was saved since.
	CurrentRefused bool `json:"current_refused"`
}

func nonNil(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

// restartRequired says whether a section that waits needs a restart to be in force: a section that
// is not hot, or a hot one that keeps keys back (a failed one may well go through at a restart: it is not
// counted here, its state says it).
func (s *Server) restartRequired(v settingsView, pending []string) bool {
	return !v.fromYAML && slices.ContainsFunc(pending, func(k string) bool {
		return v.modeOf(k) == "restart" || v.hot[k].State == statePending || v.hot[k].State == statePartial
	})
}

// handleSettingsVersions lists the versions, newest first: who, when, from where, which sections,
// whether a start confirmed it.
func (s *Server) handleSettingsVersions(w http.ResponseWriter, r *http.Request) {
	limit, err := IntParam(r, "limit", 50, 1, store.MaxSettingsPage)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	var before int64
	if q := r.URL.Query().Get("before"); q != "" {
		if before, err = strconv.ParseInt(q, 10, 64); err != nil || before < 0 {
			s.Fail(w, r, BadRequest("invalid before="+q+" (expected a version number)"))
			return
		}
	}
	applied := s.appliedVersion()
	cur, err := s.store.CurrentSetting(r.Context())
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.Fail(w, r, err)
		return
	}
	list, err := s.store.SettingVersions(r.Context(), limit, before)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	out := make([]versionView, 0, len(list))
	// The versions follow each other with no gap: each is compared with the next of the list, and
	// the last with the one before it.
	var texts map[int64]string
	if len(list) > 0 {
		texts = map[int64]string{}
		for _, v := range list {
			full, err := s.store.Setting(r.Context(), v.ID)
			if err != nil {
				s.Fail(w, r, err)
				return
			}
			texts[v.ID] = full.YAML
		}
	}
	for i, v := range list {
		var prev string
		known := true
		if i+1 < len(list) {
			prev = texts[list[i+1].ID]
		} else if v.ID > 1 {
			p, err := s.store.Setting(r.Context(), v.ID-1)
			prev, known = p.YAML, err == nil
		}
		changed, _ := config.ChangedSections(prev, texts[v.ID])
		view := s.versionView(v, changed, applied, cur.ID)
		if known {
			view.Changes = s.sectionChanges(prev, texts[v.ID])
		}
		out = append(out, view)
	}
	body := map[string]any{"versions": out}
	if len(list) == limit && list[len(list)-1].ID > 1 {
		body["next"] = list[len(list)-1].ID
	}
	WriteJSON(w, http.StatusOK, body)
}

// versionID reads {id} of a route.
func versionID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, NotFound("no such version")
	}
	return id, nil
}

// handleSettingsVersion shows a version: its record, its text as it was saved, and what it changes
// from the version before it (against=previous, the default), from the current one (against=current)
// or from any other (against=N): worked out now, per section.
func (s *Server) handleSettingsVersion(w http.ResponseWriter, r *http.Request) {
	id, err := versionID(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	v, err := s.store.Setting(r.Context(), id)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	cur, err := s.store.CurrentSetting(r.Context())
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	var against int64
	switch q := r.URL.Query().Get("against"); q {
	case "", "previous":
		against = id - 1
	case "current":
		against = cur.ID
	default:
		if against, err = strconv.ParseInt(q, 10, 64); err != nil || against < 1 {
			s.Fail(w, r, BadRequest("invalid against="+q+" (expected previous, current or a version number)"))
			return
		}
	}
	var from store.SettingVersion
	if against > 0 {
		if from, err = s.store.Setting(r.Context(), against); err != nil {
			s.Fail(w, r, err)
			return
		}
	}
	diff, err := s.diffSettings(from.YAML, v.YAML)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	applied := s.appliedVersion()
	prev := ""
	if id > 1 {
		if p, err := s.store.Setting(r.Context(), id-1); err == nil {
			prev = p.YAML
		}
	}
	changed, _ := config.ChangedSections(prev, v.YAML)
	view := s.versionView(v, changed, applied, cur.ID)
	view.Changes = s.sectionChanges(from.YAML, v.YAML)
	WriteJSON(w, http.StatusOK, map[string]any{
		"version": view,
		"yaml":    v.YAML, "against": against, "diff": diff,
	})
}

// handleSettingsSection gives the text of one section in the current version, the same as a JSON value,
// and the version a save of it works from (base_version). A section that the file keeps has no text
// nor value here.
func (s *Server) handleSettingsSection(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !slices.Contains(config.SettingsKeys, key) {
		s.Fail(w, r, NotFound("no such section"))
		return
	}
	v, err := s.loadSettings(r.Context())
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	parts, _ := config.SplitSettings(v.prev)
	inBase := map[string]bool{}
	text := ""
	for _, p := range parts {
		inBase[p.Key] = true
		if p.Key == key {
			text = p.Text
		}
	}
	in := v.info(key, inBase, v.pending())
	// text_version is the version that the text is read from: the current one, or the one in force when the
	// current one was refused by the start and does not read (replaces says which: a save replaces it).
	// value is the same section as JSON, with the keys of the YAML (null: no text): what the forms edit.
	value, err := config.SectionValue(v.prev, key)
	if err != nil {
		value = nil
	}
	out := map[string]any{"section": in, "text": text, "value": value, "base_version": v.cur.ID, "text_version": v.cur.ID}
	if v.replaces != 0 {
		out["text_version"], out["replaces"] = v.applied, v.replaces
	}
	running, known, err := s.inForce(r.Context(), v, in)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	if known {
		out["in_force"] = running
	}
	WriteJSON(w, http.StatusOK, out)
}

// handleSettingsExport gives the text of the settings as a file: the sections of the database as they
// were saved (scope=settings, the default), or the document that a start can read, which adds the
// bootstrap sections of the configuration file (scope=full); of the current version, or of version=N.
// A section that the file keeps because it writes a secret is never in it, and is named in the header
// X-Settings-Omitted. The export is audited: the number of the version, its hash and the sections.
func (s *Server) handleSettingsExport(w http.ResponseWriter, r *http.Request) {
	scope := r.URL.Query().Get("scope")
	if scope == "" {
		scope = "settings"
	}
	if scope != "settings" && scope != "full" {
		s.Fail(w, r, BadRequest("invalid scope="+scope+" (expected settings or full)"))
		return
	}
	var v store.SettingVersion
	var err error
	if q := r.URL.Query().Get("version"); q != "" {
		id, perr := strconv.ParseInt(q, 10, 64)
		if perr != nil || id < 1 {
			s.Fail(w, r, BadRequest("invalid version="+q))
			return
		}
		v, err = s.store.Setting(r.Context(), id)
	} else {
		v, err = s.store.CurrentSetting(r.Context())
		if errors.Is(err, store.ErrNotFound) {
			v, err = store.SettingVersion{}, nil // nothing saved yet: an empty document
		}
	}
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	text, name := v.YAML, fmt.Sprintf("koncierge-settings-v%d.yaml", v.ID)
	var omitted []string
	if scope == "full" {
		file, _, _ := s.settingsState()
		if text, omitted, err = config.ExportDocument(file, v.YAML); err != nil {
			s.Fail(w, r, err)
			return
		}
		name = fmt.Sprintf("koncierge-config-v%d.yaml", v.ID)
		if len(omitted) > 0 {
			text = "# Left out: " + strings.Join(omitted, ", ") + " (the configuration file keeps them: they write a secret inline).\n\n" + text
		}
	}
	parts, _ := config.SplitSettings(v.YAML)
	sections := []string{}
	for _, p := range parts {
		sections = append(sections, p.Key)
	}
	s.Audit(r, "settings.export", store.SettingsAuditTarget, map[string]any{"version": v.ID, "sha": v.SHA, "scope": scope, "sections": sections})
	h := w.Header()
	h.Set("Content-Type", "application/yaml; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="`+name+`"`)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Settings-Version", strconv.FormatInt(v.ID, 10))
	if len(omitted) > 0 {
		h.Set("X-Settings-Omitted", strings.Join(omitted, ","))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(text))
}
