package api

import (
	"net/http"
	"slices"
	"strings"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

// sectionImport is what an import does to one section of the document it carries.
type sectionImport struct {
	Key string `json:"key"`
	// Status is added, changed or unchanged; a refused section has none of these: see refusal.
	Status  string `json:"status"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Apply   string `json:"apply"`
}

// handleSettingsImport takes a YAML document, a whole configuration (an export) or some sections, and
// saves the sections that it has as a new version of the settings, source `import`. The sections that
// it does not have are left as they are. The bootstrap keys it has (server, auth but its directory)
// are ignored, with a notice, so that an export of the whole configuration can be read again. In
// the repair mode (see Server.RepairMode) it is the one write that is taken, and it is not put in force.
// The import is all or nothing: a section that cannot be taken (it writes a secret inline, the file keeps
// it, it is the directory) or a document that does not validate refuses all of it.
//
// With dry_run it writes nothing and answers 200 whatever it finds: can_apply says whether the same
// call without dry_run would be taken, and what it would change, ignore and refuse is in the answer.
// base_version is the version that the preview was made against, which the import must still be.
func (s *Server) handleSettingsImport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		BaseVersion *int64  `json:"base_version"`
		Text        *string `json:"text"`
		Comment     string  `json:"comment"`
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
		s.Fail(w, r, BadRequest("base_version is required: the current version the caller saw (0 when nothing was saved)"))
		return
	case body.Text == nil:
		s.Fail(w, r, BadRequest("text is required"))
		return
	}
	if err := checkText(*body.Text); err != nil {
		s.Fail(w, r, err)
		return
	}
	if err := checkComment(body.Comment); err != nil {
		s.Fail(w, r, err)
		return
	}
	text := strings.ReplaceAll(*body.Text, "\r\n", "\n")
	v, err := s.loadSettings(r.Context())
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	if *body.BaseVersion != v.cur.ID {
		s.conflict(w, r, v.cur)
		return
	}
	// Where the answer of a dry run says it is.
	answer := func(status int, extra map[string]any, problem *settingsProblem) {
		// A document that could not be read has lists all the same, empty ones.
		out := map[string]any{"status": "dry_run", "base_version": v.cur.ID, "can_apply": problem == nil && extra["refused"] == nil, "ignored": []string{}, "sections": []sectionImport{}}
		for k, x := range extra {
			out[k] = x
		}
		if problem != nil {
			out["error"] = problem
		}
		WriteJSON(w, status, out)
	}
	ext, err := config.ExtractSettings(text)
	if err != nil {
		p := invalidProblem(err, "")
		if body.DryRun {
			answer(http.StatusOK, nil, &p)
			return
		}
		writeProblem(w, http.StatusUnprocessableEntity, p)
		return
	}
	extra := map[string]any{"ignored": nonNil(ext.Ignored), "sections": []sectionImport{}}
	if len(ext.Ignored) > 0 {
		extra["notice"] = strings.Join(ext.Ignored, ", ") + ": bootstrap keys, which are set in the configuration file only: ignored"
	}

	// The sections that cannot be taken, and why.
	var refused []refusal
	for _, h := range ext.HeldBack {
		refused = append(refused, refusal{Section: h.Section, Code: "secret_inline", Fields: h.Fields,
			Reason: h.Section + " writes a secret inline: put the secret in a file under server.secrets_dir and name it with a ..._file field"})
	}
	parts, err := config.SplitSettings(ext.Text)
	if err != nil {
		p := invalidProblem(err, "")
		writeProblem(w, http.StatusUnprocessableEntity, p)
		return
	}
	curParts, _ := config.SplitSettings(v.prev)
	curText := map[string]string{}
	for _, p := range curParts {
		curText[p.Key] = p.Text
	}
	next := v.prev
	for _, p := range parts {
		switch fields, kept := v.heldBack[p.Key]; {
		case kept:
			refused = append(refused, refusal{Section: p.Key, Code: codeKeptInFile, Fields: fields,
				Reason: p.Key + " is kept in the configuration file, because it writes a secret inline; it cannot be changed from the settings"})
			continue
		case p.Key == "auth.ldap" && curText[p.Key] != p.Text && !body.ldapProof.present():
			refused = append(refused, refusal{Section: p.Key, Code: codeLDAPNeedsTest, Reason: ldapNeedsTestMsg})
			continue
		}
		if next, err = config.ReplaceSection(next, p.Key, p.Text); err != nil {
			pr := invalidProblem(err, p.Key)
			writeProblem(w, http.StatusUnprocessableEntity, pr)
			return
		}
	}
	diff, err := s.diffSettings(v.prev, next)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	byKey := map[string]sectionDiff{}
	for _, d := range diff {
		byKey[d.Section] = d
	}
	sections := []sectionImport{}
	for _, p := range parts {
		si := sectionImport{Key: p.Key, Status: "unchanged", Apply: s.applyMode(p.Key)}
		if d, ok := byKey[p.Key]; ok {
			si.Status, si.Added, si.Removed = d.Status, d.Added, d.Removed
		}
		if slices.ContainsFunc(refused, func(x refusal) bool { return x.Section == p.Key }) {
			continue
		}
		sections = append(sections, si)
	}
	extra["sections"] = sections
	if len(refused) > 0 {
		extra["refused"] = refused
		if body.DryRun {
			answer(http.StatusOK, extra, nil)
			return
		}
		writeProblem(w, http.StatusUnprocessableEntity, settingsProblem{Error: "the import is refused as a whole: some of its sections cannot be taken", Code: codeImportRefused, Refused: refused})
		return
	}
	if body.DryRun {
		st, problem, _ := s.stage(v, next, body.ldapProof, true)
		if problem != nil {
			answer(http.StatusOK, extra, problem)
			return
		}
		applies, _ := s.predict(v.file, next, st.changed)
		extra["changed"], extra["applies"], extra["diff"], extra["weaker"] = nonNil(st.changed), applies, nonNilDiff(st.diff), nonNilWeaker(st.weaker)
		extra["message"] = "valid: nothing was saved"
		if len(st.changed) == 0 {
			extra["message"] = "nothing changes: no version would be saved"
		}
		answer(http.StatusOK, extra, nil)
		return
	}
	s.commit(w, r, write{source: store.SettingImport, text: next, base: *body.BaseVersion, comment: body.Comment, confirmed: body.list(), extra: extra, proof: body.ldapProof})
}
