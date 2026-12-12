package assistant

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The fields added by v33 are given as the route gives them: the cause of a null, the dates of the pass, the history, the lag now.
func TestStreamsAppSaysTheCauseOfWhatItDoesNotKnow(t *testing.T) {
	x := &exec{env: Env{Loc: time.UTC}}
	var p streamsAppIn
	raw := `{"at":2000000,"live":true,"pass_at":1900000,"now_ms":2000500,"history_start":1000000,"name":"a","subtopologies":[{"index":0}],
	 "lags":[{"index":0,"known":true,"now_known":false,"first":5,"now":900,"rising":true}],
	 "instances":{"known":false,"why":"describe_denied","items":null,"before":{"state":"unknown"}},
	 "estimates":[{"id":"","known":false,"reason":"stateless"},{"id":"i2","known":false,"reason":"no_instance"}],
	 "kept_state":{"complete":false,"total":null,"why":"broker_silent","stores":[{"name":"s","changelog":"c","bytes":null,"why":"describe_denied","subtopology":0}]},
	 "restores":[],"changes":null}`
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	got := streamsAppAnswer(x, "demo", "a", url.Values{}, 20, &p)
	b, _ := json.Marshal(got)
	s := string(b)
	for _, want := range []string{
		`"pass_at":"1970-01-01T00:31:40Z"`, `"now_ms":2000500`, `"history_start":"1970-01-01T00:16:40Z"`,
		`the last point of the curve is too old`, `the right Describe is missing`, `the application keeps no state`, `no instance is running`,
		`a broker did not answer`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in %s", want, s)
		}
	}
	if strings.Contains(s, `"lag_rising":true`) {
		t.Errorf("a lag not known now is not said rising: %s", s)
	}
}

func TestStreamsAppsSaysWhyTheStateIsUnknown(t *testing.T) {
	x := &exec{env: Env{Loc: time.UTC}}
	n, note, _ := streamsInstancesOf(x, &streamsInstancesIn{Known: false, Why: "coordinator_silent"}, "w")
	if n != nil || !strings.Contains(note, "coordinator of the consumer group did not answer") {
		t.Errorf("%v %q", n, note)
	}
	if streamsDateOrNull(x, 0) != nil {
		t.Errorf("a pass without a date is null")
	}
}

func TestStreamsBeforeSaysWhyTheCountIsUnknown(t *testing.T) {
	x := &exec{env: Env{Loc: time.UTC}}
	if m := streamsBefore(x, streamsBeforeIn{State: "unknown", Why: "short_history"}); m["why"] != "short_history" {
		t.Errorf("%v", m)
	}
	if m := streamsBefore(x, streamsBeforeIn{State: "stable", Now: 2}); m["why"] != nil {
		t.Errorf("a known count has no why: %v", m)
	}
}

// lag_rising of the list is true, false or unknown: what the pass did not judge is never said false.
func TestStreamsRisingSaysTrueFalseOrUnknown(t *testing.T) {
	yes, no := true, false
	if streamsRisingSay(&yes) != true || streamsRisingSay(&no) != false {
		t.Fatal("a judged lag is said as judged")
	}
	if s, ok := streamsRisingSay(nil).(string); !ok || !strings.HasPrefix(s, "unknown") {
		t.Fatalf("not judged: %v", streamsRisingSay(nil))
	}
}

// The text of the checks says the number of copies the server proposes, not a fixed 3.
func TestStreamsAppChecksSayTheCopiesProposed(t *testing.T) {
	x := &exec{env: Env{Loc: time.UTC}}
	var p streamsAppIn
	raw := `{"name":"a","checks":[{"check":"one_copy","topic":"a-store-changelog","gesture":true,"copies":2}]}`
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(streamsAppAnswer(x, "demo", "a", url.Values{}, 20, &p))
	if s := string(b); !strings.Contains(s, `"copies_proposed":2`) || !strings.Contains(s, `"gesture_more_copies_ready":true`) {
		t.Errorf("%s", s)
	}
}
