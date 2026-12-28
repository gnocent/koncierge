package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"koncierge/internal/auth"
	"koncierge/internal/config"
	"koncierge/internal/rules"
	"koncierge/internal/store"
)

// The writes of the settings are one path with three doors: saving a section, going back to a version,
// importing a document. Each works out the whole document that would be the next version, then:
//
//   - nothing changes: nothing is written;
//   - a section that the file keeps: refused; the directory (auth.ldap) is refused too unless the
//     write carries the proof that settings_ldap.go asks for (a test of connection of a real
//     account against the new directory, and the current password of who saves);
//   - the document, with the file, does not validate: refused, with the section and the line;
//   - a guard is taken away, or a secret could be sent somewhere else (a new or changed address, a
//     weaker transport, a new or moved file of a secret): refused (409 confirm_weaker, with the whole list as it
//     stands) unless confirm_weaker is true AND `confirmed` lists every weakening found at the time of the write:
//     the confirmation is about what the person was shown, not about what the server finds meanwhile (the
//     test of the directory finds one more, ldap_no_super_admin). The boolean alone confirms nothing; and
//     for the second kind (Weakening.NeedsPassword) unless current_password is the password of whoever
//     saves, which the brake of the logins counts, as for the directory;
//   - dry_run: the answer says what would be written, and nothing is;
//   - else the version and its line of audit are written in one transaction.
//
// A saved version is put in force at once for the hot sections (settings_hot.go), in the same step under
// the same lock; the others are applied when the server restarts.
//
// After a fall back (the start refused the current version and applied an older one) whose current version
// no longer reads, the writes work from the version in force (settingsView.prev): its text is what a section
// is read from, compared with and checked against; base_version stays the current version (the lock); the new
// version has the version in force as its parent and "replaces" the refused one, even when it changes nothing.
//
// In the repair mode (Server.RepairMode: started with -settings-from-yaml, or degraded because no version
// of the settings holds) the server runs on the configuration file alone. Only the import is taken, to
// repair the database: a save of a section and a rollback are refused (409 from_yaml or repair_mode). The
// import is checked as always, and as a first version when the current version does not read
// (settingsView.prev): so a text that can send a secret elsewhere still wants the confirmation and the
// current password. It is not put in force: nothing is applied on a configuration reduced to the file; the
// answer says that the version is applied at the next normal start.

// Codes of the errors of the settings, besides bad_request and not_found. They are stable.
const (
	codeConflict       = "version_conflict"          // 409: someone saved meanwhile
	codeConfirmWeaker  = "confirm_weaker"            // 409: a guard is taken away, say it with confirm_weaker
	codeFromYAML       = "from_yaml"                 // 409: started with -settings-from-yaml: only an import is taken
	codeRepairMode     = "repair_mode"               // 409: no version of the settings holds, the server runs on the file: only an import is taken
	codeInvalid        = "invalid_settings"          // 422: the document does not validate
	codeKeptInFile     = "kept_in_file"              // 422: the file keeps the section, it writes a secret inline
	codeLDAPNeedsTest  = "ldap_needs_test"           // 422: a change of auth.ldap carries no test of connection
	codePasswordNeeded = "current_password_required" // 422: the write can send a secret elsewhere, and carries no current password
	codeImportRefused  = "import_refused"            // 422: sections of the import cannot be taken
	codeTooLarge       = "too_large"                 // 413
	maxSettingsPayload = 4 * config.MaxSettingsBytes
)

// repairRefusal is the answer to a save or a rollback in the repair mode (nil outside it).
func repairRefusal(fromYAML bool) *settingsProblem {
	if fromYAML {
		return &settingsProblem{Error: "the server was started with -settings-from-yaml: the settings of the database are not read, only an import can be saved (it is applied at the next normal start)", Code: codeFromYAML}
	}
	return &settingsProblem{Error: "no version of the settings holds and the server runs on the configuration file alone: only an import can be saved to repair them (it is applied at the next normal start)", Code: codeRepairMode}
}

// refuseInRepair writes the refusal of a save or of a rollback when the server is in the repair mode.
func (s *Server) refuseInRepair(w http.ResponseWriter) bool {
	s.settings.mu.RLock()
	repair, fromYAML := s.settings.fromYAML || (s.settings.fallback != nil && s.settings.fallback.Degraded), s.settings.fromYAML
	s.settings.mu.RUnlock()
	if !repair {
		return false
	}
	writeProblem(w, http.StatusConflict, *repairRefusal(fromYAML))
	return true
}

const passwordNeededMsg = "this version can send a secret somewhere else (a new or changed address, a weaker transport, a new or moved file of a secret): it needs the current password (current_password) of whoever saves"

var lineAtStart = regexp.MustCompile(`^(?:yaml: )?line (\d+):`)

// decodeSettingsBody reads a JSON body that carries a document: 413 when it is too large.
func decodeSettingsBody(r *http.Request, v any) error {
	if err := DecodeJSONMax(r, v, maxSettingsPayload); err != nil {
		if strings.Contains(err.Error(), "too large") {
			return Error(http.StatusRequestEntityTooLarge, codeTooLarge, fmt.Sprintf("the body is larger than %d bytes", maxSettingsPayload))
		}
		return err
	}
	return nil
}

// checkText bounds a document as the settings are.
func checkText(text string) error {
	if len(text) > config.MaxSettingsBytes {
		return Error(http.StatusRequestEntityTooLarge, codeTooLarge, fmt.Sprintf("the text is %d bytes, %d at most", len(text), config.MaxSettingsBytes))
	}
	return nil
}

// checkComment applies the rules of the store to the comment of a version before anything is worked out.
func checkComment(c string) error {
	switch {
	case utf8.RuneCountInString(c) > store.MaxSettingComment:
		return BadRequest(fmt.Sprintf("the comment is longer than %d characters", store.MaxSettingComment))
	case !utf8.ValidString(c) || strings.IndexFunc(c, unicode.IsControl) >= 0:
		return BadRequest("the comment has a control character")
	}
	return nil
}

// invalidProblem turns an error of the analysis into its answer: the section and the line when it
// has them; section is the one being written, for an error that names none.
func invalidProblem(err error, section string) settingsProblem {
	var loc *config.Located
	var p settingsProblem
	if errors.As(err, &loc) {
		p = settingsProblem{Error: loc.Msg, Code: codeInvalid, Section: loc.Section, Line: loc.Line, FromFile: loc.FromFile}
	} else {
		p = settingsProblem{Error: err.Error(), Code: codeInvalid, Section: section}
		if m := lineAtStart.FindStringSubmatch(p.Error); m != nil {
			p.Line, _ = strconv.Atoi(m[1])
		}
	}
	var fe *rules.FieldError
	if errors.As(err, &fe) {
		p.Field, p.FieldCode = fe.Field, fe.Code
	}
	return p
}

// A write is one of the three doors.
type write struct {
	source string // store.SettingUI, SettingRollback or SettingImport
	// text is the whole document that would be the next version.
	text string
	// base is the version the caller worked from.
	base int64
	// parent is the version that a rollback copies.
	parent  int64
	comment string
	// confirmed is what the caller says it was shown and confirms (nil without confirm_weaker: true).
	confirmed []config.Weakening
	dryRun    bool
	// extra is added to the answer, whatever it is.
	extra map[string]any
	// proof is what a change of auth.ldap carries: see settings_ldap.go.
	proof ldapProof
	// done, when set, shapes the answer of a write that was saved: the status and body to write, and what to
	// run once the answer is written.
	done func(saved store.SettingVersion) (status int, body any, after func())
	// guard, when set, is run under the lock of the settings just before the write: a problem stops it, nothing is written.
	guard func() *settingsProblem
}

// staged is a write that was worked out and checked.
type staged struct {
	changed []string
	weaker  []config.Weakening
	diff    []sectionDiff
}

// stage works out what a document would change in the current version and checks it. It returns
// the problem to answer, or nil.
//
// proofNeeded says whether a change of auth.ldap must already carry its proof (the test and the current
// password): a real write does, and so does the trial of an import or of a rollback (whose screens learn
// from that refusal that they must offer the fields of the proof); the trial of a save of a section
// (dry_run, source ui) does not, the real write will ask for it, and the trial neither
// tries the directory nor writes anything.
func (s *Server) stage(v settingsView, text string, proof ldapProof, proofNeeded bool) (staged, *settingsProblem, int) {
	var st staged
	changed, err := config.ChangedSections(v.prev, text)
	if err != nil {
		p := invalidProblem(err, "")
		return st, &p, http.StatusUnprocessableEntity
	}
	st.changed = changed
	if len(changed) == 0 {
		return st, nil, 0
	}
	for _, k := range changed {
		if fields, held := v.heldBack[k]; held {
			return st, &settingsProblem{Error: fmt.Sprintf("%s is kept in the configuration file, because it writes a secret inline; it cannot be changed from the settings", k),
				Code: codeKeptInFile, Section: k, Fields: fields}, http.StatusUnprocessableEntity
		}
		if k == "auth.ldap" && proofNeeded && !proof.present() {
			return st, &settingsProblem{Error: ldapNeedsTestMsg, Code: codeLDAPNeedsTest, Section: k}, http.StatusUnprocessableEntity
		}
	}
	if err := config.Validate(v.file, text, v.prev); err != nil {
		p := invalidProblem(err, "")
		return st, &p, http.StatusUnprocessableEntity
	}
	if st.weaker, err = config.Weakenings(v.prev, text); err != nil {
		// The current version should always read: say it, rather than let a guard go unseen.
		s.log.Error("settings: the current version cannot be compared", "version", v.cur.ID, "err", err)
		return st, &settingsProblem{Error: "internal error", Code: "internal"}, http.StatusInternalServerError
	}
	if st.diff, err = s.diffSettings(v.prev, text); err != nil {
		s.log.Error("settings: a difference cannot be worked out", "version", v.cur.ID, "err", err)
		return st, &settingsProblem{Error: "internal error", Code: "internal"}, http.StatusInternalServerError
	}
	return st, nil, 0
}

// commit runs a write and answers it.
func (s *Server) commit(w http.ResponseWriter, r *http.Request, wr write) {
	// The save and its application are one step: two saves are never applied out of order.
	s.settings.apply.Lock()
	defer s.settings.apply.Unlock()
	v, err := s.loadSettings(r.Context())
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	if v.repair() && wr.source != store.SettingImport {
		writeProblem(w, http.StatusConflict, *repairRefusal(v.fromYAML))
		return
	}
	if wr.base != v.cur.ID {
		s.conflict(w, r, v.cur)
		return
	}
	if v.replaces != 0 && wr.parent == 0 {
		wr.parent = v.applied // the new version replaces the refused one: it descends from the one in force
	}
	st, problem, status := s.stage(v, wr.text, wr.proof, !(wr.dryRun && wr.source == store.SettingUI))
	if problem != nil {
		writeProblem(w, status, *problem)
		return
	}
	applies, modes := s.predict(v.file, wr.text, st.changed)
	out := map[string]any{
		"changed": nonNil(st.changed), "applies": applies, "diff": nonNilDiff(st.diff),
		"weaker": nonNilWeaker(st.weaker), "restart_required": false,
	}
	for k, x := range wr.extra {
		out[k] = x
	}
	// A check says by name what each section changes, the order among it.
	if wr.dryRun {
		if c := s.sectionChanges(v.prev, wr.text); c != nil {
			out["changes"] = *c
		}
	}
	if v.replaces != 0 {
		out["replaces"] = v.replaces
	}
	// A text that changes nothing writes nothing, unless it replaces a version that the start refused: the
	// version that is in force is then what a rollback, or a save without a change, brings back.
	if len(st.changed) == 0 && v.replaces == 0 {
		out["status"], out["message"] = "unchanged", "nothing changes: no version was saved"
		WriteJSON(w, http.StatusOK, out)
		return
	}
	if wr.dryRun {
		planned := []sectionPlan{}
		for _, k := range st.changed {
			planned = append(planned, sectionPlan{Key: k, Apply: modes[k]})
		}
		out["would_apply"] = planned
		out["status"], out["valid"] = "dry_run", true
		out["message"] = "valid: nothing was saved"
		// The proof is asked once, by the real write, which tries the account itself: the trial asks for none.
		WriteJSON(w, http.StatusOK, out)
		return
	}
	if all, ok := coveredBy(st.weaker, wr.confirmed); !ok {
		s.confirmWeakerAgain(w, all, nil)
		return
	}
	weaker := st.weaker
	ldapChanged := slices.Contains(st.changed, "auth.ldap")
	if !ldapChanged && slices.ContainsFunc(st.weaker, func(w config.Weakening) bool { return w.NeedsPassword }) {
		// A secret could leave for an address that the caller chose: a session that was stolen does not
		// know the password. (A change of the directory is asked the same just below, with its test.)
		if wr.proof.CurrentPassword == "" {
			writeProblem(w, http.StatusUnprocessableEntity, settingsProblem{Error: passwordNeededMsg, Code: codePasswordNeeded, Weaker: st.weaker})
			return
		}
		if !s.confirmCurrent(w, r, wr.proof.CurrentPassword) {
			return
		}
	}
	if ldapChanged {
		// The directory changes only with a test of connection that succeeds now, against this very
		// text, and the current password of whoever saves: nothing is written otherwise.
		test, extra, ok := s.ldapGate(w, r, v, wr, st.weaker)
		if !ok {
			return
		}
		out["ldap_test"] = test
		weaker = append(slices.Clone(st.weaker), extra...)
	}
	if wr.guard != nil {
		if p := wr.guard(); p != nil {
			status := http.StatusConflict
			if p.Code == "internal" {
				status = http.StatusInternalServerError
			}
			writeProblem(w, status, *p)
			return
		}
	}
	saved, err := s.store.SaveSetting(context.WithoutCancel(r.Context()), store.SettingWrite{YAML: wr.text, Actor: s.User(r).Name, Source: wr.source,
		BaseVersion: wr.base, Parent: wr.parent, Comment: wr.comment, Sections: st.changed, Weakened: confirmedKinds(weaker)})
	var conflict *store.SettingConflict
	switch {
	case errors.As(err, &conflict):
		s.conflict(w, r, store.SettingVersion{ID: conflict.Current, Actor: conflict.By, Ts: conflict.Ts})
		return
	case err != nil:
		s.Fail(w, r, err)
		return
	}
	s.log.Info("settings saved", "version", saved.ID, "source", saved.Source, "by", saved.Actor, "sections", strings.Join(st.changed, ","))
	var applied hotOutcome
	if !v.repair() { // on a configuration reduced to the file nothing is put in force
		applied = s.applyHot(r.Context(), v, saved, st.changed)
	}
	if applied.Confirmed {
		if err := s.store.ConfirmSetting(context.WithoutCancel(r.Context()), saved.ID); err != nil {
			// Nothing is lost: the version is in force, and a start confirms it.
			s.log.Warn("settings: the version could not be marked as confirmed", "version", saved.ID, "err", err)
			applied.Confirmed = false
		} else {
			saved.Confirmed = true
		}
	}
	// Where each section stands now, read again from what is in force.
	now, err := s.loadSettings(r.Context())
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	parts, _ := config.SplitSettings(now.cur.YAML)
	inBase := map[string]bool{}
	for _, p := range parts {
		inBase[p.Key] = true
	}
	pending := now.pending()
	states := []sectionInfo{}
	failed := false
	for _, k := range st.changed {
		in := now.info(k, inBase, pending)
		if v.repair() {
			in.State, in.Apply = statePending, "restart"
		}
		failed = failed || in.State == stateFailed
		states = append(states, in)
	}
	out["status"], out["version"], out["sections_state"] = "saved", s.versionView(saved, st.changed, now.whole, saved.ID), states
	out["restart_required"] = s.restartRequired(now, pending)
	out["applies"] = appliedAs(states)
	out["confirmed"] = saved.Confirmed
	switch {
	case v.replaces != 0 && len(st.changed) == 0:
		out["message"] = fmt.Sprintf("version %d saved in place of version %d, which the start refused: it is the text in force (version %d)", saved.ID, v.replaces, v.applied)
	case v.repair():
		out["restart_required"], out["repair_mode"] = true, true
		out["message"] = fmt.Sprintf("version %d saved: nothing is put in force while the server runs on the configuration file alone; it is applied at the next normal start", saved.ID)
	case failed:
		out["apply_error"] = applied.Error
		out["message"] = fmt.Sprintf("version %d saved but NOT put in force: the settings in force are the ones of before (%s)", saved.ID, applied.Error)
	case out["applies"] == "hot":
		out["message"] = fmt.Sprintf("version %d saved and applied", saved.ID)
	default:
		out["message"] = fmt.Sprintf("version %d saved: what waits is applied when the server restarts", saved.ID)
	}
	if v.replaces != 0 && len(st.changed) > 0 {
		out["message"] = fmt.Sprintf("%v (it replaces version %d, which the start refused)", out["message"], v.replaces)
	}
	if applied.ExemptGroups {
		notice := fmt.Sprintf("masking.exempt.groups changed: the directory is asked again about each account at its next request, and an exemption that a group no longer gives stops then; "+
			"if the directory does not answer, it stops at the latest %s after the last answer, as a role does", auth.DirectoryGrace)
		if prev, _ := out["notice"].(string); prev != "" { // the import already has one (the keys it ignored)
			notice = prev + "; " + notice
		}
		out["notice"] = notice
	}
	if wr.done != nil {
		status, body, after := wr.done(saved)
		WriteJSON(w, status, body)
		if after != nil {
			after()
		}
		return
	}
	WriteJSON(w, http.StatusOK, out)
}

func (s *Server) conflict(w http.ResponseWriter, r *http.Request, cur store.SettingVersion) {
	writeProblem(w, http.StatusConflict, settingsProblem{Error: fmt.Sprintf("the settings were saved by %s meanwhile: version %d", cur.Actor, cur.ID),
		Code: codeConflict, Current: cur.ID, By: cur.Actor, Ts: cur.Ts})
}

func nonNilDiff(d []sectionDiff) []sectionDiff {
	if d == nil {
		return []sectionDiff{}
	}
	return d
}

func nonNilWeaker(w []config.Weakening) []config.Weakening {
	if w == nil {
		return []config.Weakening{}
	}
	return w
}

// sectionPlan is how a section that a dry run would change is put in force.
type sectionPlan struct {
	Key   string `json:"key"`
	Apply string `json:"apply"`
}

// appliedAs is the answer of a save as a whole, from where the sections that it changed stand: none,
// hot (all of it is in force), restart (some of it waits for a restart) or failed (a hot application did not
// succeed).
func appliedAs(states []sectionInfo) string {
	out := "none"
	for _, in := range states {
		switch {
		case in.State == stateFailed:
			return "failed"
		case in.State != stateApplied:
			out = "restart"
		case out == "none":
			out = "hot"
		}
	}
	return out
}

// coveredBy says whether every weakening that was found is in the list that the caller confirmed: a confirmation
// is about what was shown, not about whatever the server finds when it writes. It answers the found list, each
// entry marked Unconfirmed when the list does not have it (the list may be larger than what is found).
func coveredBy(found, confirmed []config.Weakening) ([]config.Weakening, bool) {
	out, ok := make([]config.Weakening, 0, len(found)), true
	for _, f := range found {
		f.Unconfirmed = !slices.ContainsFunc(confirmed, f.Same)
		ok = ok && !f.Unconfirmed
		out = append(out, f)
	}
	return out, ok
}

// confirmWeakerAgain answers 409 confirm_weaker with the whole list as it stands now (entries marked Unconfirmed
// when the request did not confirm them); nothing is written. test is the test of the directory, when it
// was made.
func (s *Server) confirmWeakerAgain(w http.ResponseWriter, all []config.Weakening, test *auth.DirectoryTest) {
	writeProblem(w, http.StatusConflict, settingsProblem{Error: "this version takes a guard away or can send a secret somewhere else, and the request does not confirm all of it: " +
		"confirm_weaker with the list of what was shown (confirmed), the entries marked unconfirmed included (and current_password where weaker says needs_password)",
		Code: codeConfirmWeaker, Weaker: all, Test: test})
}

// weakerConfirmation is what the body of a write carries to confirm weakenings: confirm_weaker says it is meant,
// confirmed lists what the caller was shown (the entries of `weaker` as the server served them). The boolean
// alone confirms nothing.
type weakerConfirmation struct {
	ConfirmWeaker bool               `json:"confirm_weaker"`
	Confirmed     []config.Weakening `json:"confirmed"`
}

func (c weakerConfirmation) list() []config.Weakening {
	if !c.ConfirmWeaker {
		return nil
	}
	return c.Confirmed
}

// confirmedKinds names the kinds of weakening that a save went through with confirm_weaker: the kinds only,
// for the audit trail (never what they are about).
func confirmedKinds(weaker []config.Weakening) []string {
	var kinds []string
	for _, w := range weaker {
		if !slices.Contains(kinds, w.Kind) {
			kinds = append(kinds, w.Kind)
		}
	}
	return kinds
}

// handleSettingsSave saves the text of one section as a new version.
func (s *Server) handleSettingsSave(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !slices.Contains(config.SettingsKeys, key) {
		s.Fail(w, r, NotFound("no such section"))
		return
	}
	if s.refuseInRepair(w) {
		return
	}
	var body struct {
		BaseVersion *int64  `json:"base_version"`
		Text        *string `json:"text"`
		// Value is the section as JSON, in place of text: see sectionText.
		Value   json.RawMessage `json:"value"`
		Comment string          `json:"comment"`
		weakerConfirmation
		DryRun bool `json:"dry_run"`
		ldapProof
	}
	if err := decodeSettingsBody(r, &body); err != nil {
		s.Fail(w, r, err)
		return
	}
	switch {
	case body.BaseVersion == nil || *body.BaseVersion < 0:
		s.Fail(w, r, BadRequest("base_version is required: the version the text was read from (0 when nothing was saved)"))
		return
	case body.Text != nil && body.Value != nil:
		s.Fail(w, r, BadRequest("text and value are two ways to say the same thing: send one"))
		return
	case body.Text == nil && body.Value == nil:
		s.Fail(w, r, BadRequest("text or value is required (text empty, or value null: remove the section)"))
		return
	}
	if body.Text != nil {
		*body.Text = strings.ReplaceAll(*body.Text, "\r\n", "\n")
	}
	if err := errors.Join(checkText(strOf(body.Text)), checkComment(body.Comment)); err != nil {
		s.Fail(w, r, unwrapFirst(err))
		return
	}
	cur, err := s.loadSettings(r.Context())
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	// A save from an old version answers with the conflict before the text is looked at.
	if *body.BaseVersion != cur.cur.ID {
		s.conflict(w, r, cur.cur)
		return
	}
	// The text is worked out from the current version, or from the one in force when that one was refused.
	// A value becomes the text of the section first, and goes the way a text goes.
	sectionText, err := s.sectionText(cur, key, body.Text, body.Value)
	if err == nil {
		sectionText, err = config.ReplaceSection(cur.prev, key, sectionText)
	}
	text := sectionText
	if err != nil {
		if errors.Is(err, config.ErrBadValue) {
			s.Fail(w, r, BadRequest(err.Error()))
			return
		}
		p := invalidProblem(err, key)
		writeProblem(w, http.StatusUnprocessableEntity, p)
		return
	}
	s.commit(w, r, write{source: store.SettingUI, text: text, base: *body.BaseVersion, comment: body.Comment, confirmed: body.list(), dryRun: body.DryRun, proof: body.ldapProof})
}

// sectionText is the text of a section that a body gives: its text, or its value applied on the text that
// the section has in the version that the write works from (config.SectionFromValue).
func (s *Server) sectionText(v settingsView, key string, text *string, value json.RawMessage) (string, error) {
	if text != nil {
		return *text, nil
	}
	return config.SectionFromValue(v.prev, key, value)
}

func strOf(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// unwrapFirst gives the first error of a join, an HTTPError that Fail writes as it is.
func unwrapFirst(err error) error {
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		return j.Unwrap()[0]
	}
	return err
}

// handleSettingsRollback saves a copy of an older version as a new one: the history is never
// rewritten. The copy is checked again by the program that runs now: an old version may no longer
// validate, and stays readable.
func (s *Server) handleSettingsRollback(w http.ResponseWriter, r *http.Request) {
	id, err := versionID(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	if s.refuseInRepair(w) {
		return
	}
	var body struct {
		BaseVersion *int64 `json:"base_version"`
		Comment     string `json:"comment"`
		weakerConfirmation
		DryRun bool `json:"dry_run"`
		ldapProof
	}
	if err := decodeSettingsBody(r, &body); err != nil {
		s.Fail(w, r, err)
		return
	}
	if body.BaseVersion == nil || *body.BaseVersion < 0 {
		s.Fail(w, r, BadRequest("base_version is required: the current version the caller saw"))
		return
	}
	if err := checkComment(body.Comment); err != nil {
		s.Fail(w, r, err)
		return
	}
	target, err := s.store.Setting(r.Context(), id)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.commit(w, r, write{source: store.SettingRollback, text: target.YAML, base: *body.BaseVersion, parent: target.ID, comment: body.Comment,
		confirmed: body.list(), dryRun: body.DryRun, proof: body.ldapProof})
}
