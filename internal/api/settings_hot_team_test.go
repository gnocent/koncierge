package api

import (
	"fmt"
	"koncierge/internal/config"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"koncierge/internal/store"
)

// A team whose file of header is gone does not stop the masking from being put in force; the teams are said failed
// and the team that runs stays as it runs.
func TestATeamWithAFileGoneDoesNotStopTheOtherSections(t *testing.T) {
	h := newHotEnv(t)
	gone := filepath.Join(h.secrets, "token")
	if err := os.WriteFile(gone, []byte("t0k3n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	h.version("boss", store.SettingUI, "teams:\n  - name: payments\n    topics: ['^payments\\.']\n    webhook: {url: 'https://hooks.example/p', header_files: {X-Token: "+gone+"}}\n", "")
	a := h.hotSave("masking", "masking:\n  rules:\n    - {name: r, topics: [orders], fields: [value.card], method: all}\n", 1, `"confirm_weaker":true`)
	if a.Applies != "hot" || a.ApplyError != "" || len(a.Sections) != 1 || a.Sections[0].State != "applied" {
		t.Fatalf("masking: %+v", a)
	}
}

// A team in force whose file of header is gone, renamed or changed: the teams in force stay as they run as a whole
// (the renamed team does not take the place of the one in force), the section is said failed, and the version is
// not confirmed.
func TestATeamInForceWithItsFileGoneStaysInForceWhateverTheChange(t *testing.T) {
	for name, text := range map[string]string{
		"renamed": "teams:\n  - name: other\n    topics: ['^a']\n    webhook: {url: 'https://t.local/h', header_files: {X-Token: %s}}\n",
		"changed": "teams:\n  - name: t\n    topics: ['^b']\n    webhook: {url: 'https://t.local/h2', header_files: {X-Token: %s}}\n",
	} {
		t.Run(name, func(t *testing.T) {
			h := newHotEnv(t)
			live, _, err := config.Compose(h.file, "", config.Options{})
			if err != nil {
				t.Fatal(err)
			}
			var mu sync.Mutex
			var names [][]string
			h.srv.SetHot(live, func(next *config.Config, change HotChange) (func(), error) {
				mu.Lock()
				defer mu.Unlock()
				var ns []string
				for _, tm := range next.Teams {
					ns = append(ns, tm.Name+"@"+tm.Webhook.URL)
				}
				names = append(names, ns)
				return func() {}, nil
			})
			file := filepath.Join(h.secrets, "x.tok")
			if err := os.WriteFile(file, []byte("v\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			a := h.hotSave("teams", fmt.Sprintf("teams:\n  - name: t\n    topics: ['^a']\n    webhook: {url: 'https://t.local/h', header_files: {X-Token: %s}}\n", file), 0, withPassword)
			if a.ApplyError != "" || !a.Confirmed {
				t.Fatalf("a team that comes: %+v", a)
			}
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			gone := filepath.Join(h.secrets, "gone.tok")
			a = h.hotSave("teams", fmt.Sprintf(text, gone), h.current().ID, withPassword)
			if a.ApplyError == "" || a.Confirmed {
				t.Fatalf("the answer: %+v", a)
			}
			mu.Lock()
			last := names[len(names)-1]
			mu.Unlock()
			if len(last) != 1 || last[0] != "t@https://t.local/h" {
				t.Fatalf("the teams in force: %v", last)
			}
			_, by := h.get()
			if by["teams"].State != "failed" {
				t.Fatalf("the state of the teams: %+v", by["teams"])
			}
		})
	}
}
