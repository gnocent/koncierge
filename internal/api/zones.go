package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
	"unicode/utf8"
)

// ZoneLabel is the label that a super administrator gives to a zone of the screen, from the demo overlay
// (?zones=1). It is an internal tool of arbitration: one JSON file in the data directory, no migration.
type ZoneLabel struct {
	Domain   string `json:"domain,omitempty"`
	Screen   string `json:"screen,omitempty"`
	View     string `json:"view,omitempty"`
	State    string `json:"state,omitempty"`
	Decision string `json:"decision,omitempty"`
	Comment  string `json:"comment,omitempty"`
	At       string `json:"at"`
	By       string `json:"by"`
}

const zonesFile = "zones-labels.json"
const zoneTextMax = 2000

var zoneID = regexp.MustCompile(`^[A-Z]{1,3}-[0-9]{1,3}$`)

var (
	zoneDomains   = []string{"socle", "hors", "physique", "donnees", "consommation", "exploitation", "organisation"}
	zoneStates    = []string{"garde", "deplacee", "evolue", "fusion", "nouvelle"}
	zoneDecisions = []string{"proposee", "validee", "refusee"}
)

// zoneStore guards the file of the labels.
type zoneStore struct {
	mu   sync.Mutex
	path string
}

func (z *zoneStore) read() (map[string]ZoneLabel, error) {
	out := map[string]ZoneLabel{}
	b, err := os.ReadFile(z.path)
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// write replaces the file atomically: a temporary file in the same directory, then a rename.
func (z *zoneStore) write(m map[string]ZoneLabel) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(z.path), zonesFile+".*.tmp")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmp.Name())
		if werr != nil {
			return werr
		}
		return cerr
	}
	if err := os.Rename(tmp.Name(), z.path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

func zoneChoice(name, v string, allowed []string) error {
	if v == "" {
		return nil
	}
	for _, a := range allowed {
		if a == v {
			return nil
		}
	}
	return BadRequest("valeur inconnue pour « " + name + " »")
}

func (l ZoneLabel) validate() error {
	if err := zoneChoice("domaine", l.Domain, zoneDomains); err != nil {
		return err
	}
	if err := zoneChoice("état", l.State, zoneStates); err != nil {
		return err
	}
	if err := zoneChoice("décision", l.Decision, zoneDecisions); err != nil {
		return err
	}
	for name, v := range map[string]string{"écran": l.Screen, "vue": l.View, "commentaire": l.Comment} {
		if utf8.RuneCountInString(v) > zoneTextMax {
			return BadRequest("« " + name + " » dépasse 2000 caractères")
		}
	}
	return nil
}

func (s *Server) handleZoneLabels(w http.ResponseWriter, r *http.Request) {
	s.zones.mu.Lock()
	m, err := s.zones.read()
	s.zones.mu.Unlock()
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"labels": m})
}

func (s *Server) handleZoneLabelPut(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !zoneID.MatchString(id) {
		s.Fail(w, r, BadRequest("identifiant de zone invalide"))
		return
	}
	var l ZoneLabel
	if err := DecodeJSON(r, &l); err != nil {
		s.Fail(w, r, err)
		return
	}
	if err := l.validate(); err != nil {
		s.Fail(w, r, err)
		return
	}
	empty := l.Domain == "" && l.Screen == "" && l.View == "" && l.State == "" && l.Decision == "" && l.Comment == ""
	l.At, l.By = s.clock.Now().UTC().Format(time.RFC3339), s.User(r).Name
	s.zones.mu.Lock()
	defer s.zones.mu.Unlock()
	m, err := s.zones.read()
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	if empty {
		delete(m, id)
	} else {
		m[id] = l
	}
	if err := s.zones.write(m); err != nil {
		s.Fail(w, r, err)
		return
	}
	if empty {
		WriteJSON(w, http.StatusOK, map[string]any{"label": nil})
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"label": l})
}
