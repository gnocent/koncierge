package fake

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/registry/semdiff"
)

func crowdTopics(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("par1.events-%03d.v1", i)
	}
	return out
}

func textsOf(r *Registry, subject string) []string {
	var out []string
	for _, v := range r.subjects[subject] {
		out = append(out, r.schemas[v.id-1].text)
	}
	return out
}

func fieldsIn(t *testing.T, text string) int {
	t.Helper()
	var rec struct{ Fields []any }
	if err := json.Unmarshal([]byte(text), &rec); err != nil {
		t.Fatalf("%v: %s", err, text)
	}
	return len(rec.Fields)
}

// The crowd holds as many subjects as asked, two for a topic and three more at most, and among them what a screen has to show: a
// subject that no longer reads its previous version, one of thirty versions, one of sixty fields, two common types and one topic
// that the cluster does not have.
func TestCrowdOfSubjects(t *testing.T) {
	topics := crowdTopics(20)
	r := Crowd(topics, 25)
	if len(r.subjects) != 25 {
		t.Fatalf("%d subjects", len(r.subjects))
	}
	var common, absent []string
	var thirty, sixty, broken int
	for subject := range r.subjects {
		base, isValue := strings.CutSuffix(subject, "-value")
		if !isValue {
			base, _ = strings.CutSuffix(subject, "-key")
		}
		switch {
		case strings.HasPrefix(subject, "common-"):
			common = append(common, subject)
		case !slices.Contains(topics, base):
			absent = append(absent, subject)
		}
		texts := textsOf(r, subject)
		if len(texts) == 30 {
			thirty++
		}
		last := texts[len(texts)-1]
		if strings.Contains(last, `"record"`) && fieldsIn(t, last) == 60 {
			sixty++
		}
		if r.own[subject] == "NONE" {
			res, err := semdiff.Diff(Avro, texts[len(texts)-2], last)
			if err != nil {
				t.Fatal(err)
			}
			if res.Verdict != nil && len(res.Verdict.Breaks) > 0 && strings.HasPrefix(res.Verdict.Breaks[0].Why, "backward:") {
				broken++
			}
		}
	}
	if len(common) != 2 || len(absent) != 1 || thirty != 1 || sixty != 1 || broken != 1 {
		t.Errorf("common %v, absent %v, %d of 30 versions, %d of 60 fields, %d broken", common, absent, thirty, sixty, broken)
	}
	if n := len(Crowd(topics[:3], 1000).subjects); n != 9 {
		t.Errorf("three topics: %d subjects", n)
	}

	// The subjects of Demo come first, unchanged, when the cluster has one of their topics: the simulated messages carry their identifiers.
	demo, with := Demo(), Crowd(append(topics, "orders"), 25)
	for subject, versions := range demo.subjects {
		if !slices.Equal(with.subjects[subject], versions) || !slices.Equal(textsOf(with, subject), textsOf(demo, subject)) {
			t.Errorf("%s changed", subject)
		}
	}
	if len(with.subjects) != 25 || with.subjects["common-address"] == nil {
		t.Errorf("with demo: %d subjects", len(with.subjects))
	}
	if _, ok := r.subjects["orders-value"]; ok {
		t.Error("a cluster without the topics of Demo has its subjects")
	}
}

// Four subjects changed within the last seven days of the history of the crowd; every other record is older.
func TestTheCrowdIsDatedInItsHistory(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	for name, topics := range map[string][]string{"alone": crowdTopics(20), "with demo": append(crowdTopics(20), "orders")} {
		recent := map[string]bool{}
		for _, d := range Crowd(topics, 25).History(now) {
			var key struct{ Subject string }
			if err := json.Unmarshal(d.Key, &key); err != nil {
				t.Fatal(err)
			}
			if now.Sub(d.At) < 7*24*time.Hour {
				recent[key.Subject] = true
			}
		}
		if len(recent) != 4 {
			t.Errorf("%s: changed within 7 days: %v", name, recent)
		}
	}
}
