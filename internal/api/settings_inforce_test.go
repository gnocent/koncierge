package api

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"koncierge/internal/store"
)

func TestTheSectionsSayTheirRulesAndThresholds(t *testing.T) {
	s := newSettingsEnv(t)
	alerts := func() (count *int, set *[]string) {
		t.Helper()
		var got struct{ Sections []sectionInfo }
		decode(t, s.root("GET", "/api/v1/settings", ""), &got)
		for _, in := range got.Sections {
			if in.Key == "alerts" {
				count, set = in.Count, in.ThresholdsSet
			} else if in.ThresholdsSet != nil {
				t.Errorf("thresholds_set on %s", in.Key)
			}
		}
		return count, set
	}

	s.version("boss", store.SettingUI, teamsV1, "")
	if n, set := alerts(); n != nil || set == nil || len(*set) != 0 {
		t.Errorf("no section: %v %v", n, set)
	}
	s.version("boss", store.SettingUI, teamsV1+"alerts:\n  certificates: {warn: 9d}\n  min_duration: 5m\n  saturation_days: 3\n"+
		"  rules:\n    - name: a\n    - name: b\n  events:\n    - name: c\n", "")
	if n, set := alerts(); n == nil || *n != 3 || set == nil || strings.Join(*set, ",") != "saturation_days,certificates" {
		t.Errorf("section: %v %v", n, set)
	}
	// A section that the file keeps says nothing of what it holds.
	s2 := newSettingsEnv(t)
	s2.srv.SetSettingsBase(bootFile(s2.secrets, "alerts:\n  saturation_days: 3\n  mail: {addr: 'smtp:25', from: k@x, to: [ops@x], password: "+secretValue+"}\n"), 0, false)
	s = s2
	if n, set := alerts(); n != nil || set != nil {
		t.Errorf("held in the file: %v %v", n, set)
	}
}

func TestASectionThatWaitsShowsWhatRuns(t *testing.T) {
	// running reads value and in_force of a section; ran is false when in_force is left out.
	running := func(s *settingsEnv, key string) (value, inForce string, ran bool) {
		t.Helper()
		rec := s.root("GET", sections+key, "")
		if rec.Code != 200 || strings.Contains(rec.Body.String(), secretValue) {
			t.Fatal(rec.Code, rec.Body.String())
		}
		var got map[string]json.RawMessage
		decode(t, rec, &got)
		raw, ran := got["in_force"]
		return string(got["value"]), string(raw), ran
	}
	same := func(label, got, want string) {
		t.Helper()
		var a, b any
		if json.Unmarshal([]byte(got), &a) != nil || json.Unmarshal([]byte(want), &b) != nil || !reflect.DeepEqual(a, b) {
			t.Errorf("%s: %s, want %s", label, got, want)
		}
	}

	h := newHotEnv(t)
	v1 := h.version("boss", store.SettingUI, teamsV1+"alerts:\n  min_duration: 2m\n  exclude: [no_reader]\n", "")
	h.srv.SetSettingsBase(h.file, v1.ID, false)

	h.hotSave("teams", teamsV2, v1.ID, "")
	value, now, _ := running(h.settingsEnv, "teams")
	same("teams after their save", now, value)
	teams := now

	h.hotSave("alerts", "alerts:\n  min_duration: 5m\n  exclude: [disk_imbalance]\n", v1.ID+1, "")
	_, now, _ = running(h.settingsEnv, "alerts")
	same("alerts: the threshold runs, the other key waits", now, `{"min_duration":"5m","exclude":["no_reader"]}`)
	_, now, _ = running(h.settingsEnv, "teams")
	same("teams after the save of the alerts", now, teams)

	// A section that waits for a restart runs as at the start: here without a text.
	h.hotSave("clusters", clustersV1, v1.ID+2, "")
	if value, now, ran := running(h.settingsEnv, "clusters"); !ran || now != "null" || value == "null" {
		t.Errorf("clusters: %q %q %v", value, now, ran)
	}

	// The file alone, and what it keeps for a secret is not told.
	s := newSettingsEnv(t)
	file := bootFile(s.secrets, teamsV1+"alerts:\n  mail: {addr: 'smtp:25', from: k@x, to: [ops@x], password: "+secretValue+"}\n")
	s.srv.SetSettingsBase(file, 0, false)
	_, now, _ = running(s, "teams")
	same("the file", now, `[{"name":"payments","topics":["^payments\\."]}]`)
	if _, now, ran := running(s, "alerts"); ran {
		t.Errorf("held in the file: %s", now)
	}
	// Over a database, -settings-from-yaml does not run what the database holds: nothing to tell.
	s.version("boss", store.SettingUI, teamsV2, "")
	s.srv.SetSettingsBase(file, 0, true)
	if _, now, ran := running(s, "teams"); ran {
		t.Errorf("repair: %s", now)
	}
}
