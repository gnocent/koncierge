package assistant

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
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

// The instance gone is named with its machine and what it carried; unknown when the history does not give it. A finding
// keeps its value under the name of what it is.
func TestStreamsAppSaysWhoLeftAndWhatIsWrong(t *testing.T) {
	x := &exec{env: Env{Loc: time.UTC}}
	answer := func(raw string) string {
		var p streamsAppIn
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(streamsAppAnswer(x, "demo", "a", url.Values{}, 20, &p))
		return string(b)
	}
	const before = `"known":true,"items":[],"before":{"state":"dropped","now":1,"count":2}`
	s := answer(`{"name":"a","live":true,"findings":[{"code":"behind","level":"bad","step":0,"value":400000}],"instances":{` + before + `,"carried":[{"id":"a-2","host":"","read":3,"rep":1}]}}`)
	for _, want := range []string{`"client_id":"a-2","address":"unknown"`, `"partitions_of_topics_read":3`, `"oldest_unread_age_s":400,"step":0`} {
		if !strings.Contains(s, want) {
			t.Errorf("%s missing: %s", want, s)
		}
	}
	if s := answer(`{"name":"a","live":true,"instances":{` + before + `,"carried":null}}`); !strings.Contains(s, `"gone":"unknown: the history does not give the assignment of before"`) {
		t.Errorf("%s", s)
	}
}

// A delay that is not judged is said so, with its reason: an empty list of findings does not say the application is on time.
func TestStreamsAppSaysTheDelayIsNotJudged(t *testing.T) {
	x := &exec{env: Env{Loc: time.UTC}}
	var p streamsAppIn
	if err := json.Unmarshal([]byte(`{"name":"a","live":true,"behind_ms":null,"behind_judged":false}`), &p); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(streamsAppAnswer(x, "demo", "a", url.Values{}, 20, &p))
	for _, want := range []string{`"oldest_unread_age_s":"unknown: behind is not judged`, `; behind is not judged`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %q in %s", want, b)
		}
	}
}

type streamsAnswer string

func (a streamsAnswer) Call(context.Context, auth.User, string, string, any) (int, []byte, error) {
	return 200, []byte(a), nil
}

// A size refused is said with its reason on each store of the list, as on the total.
func TestStreamsAppsSaysWhyASizeOfAStoreIsUnknown(t *testing.T) {
	raw := `{"live":true,"items":[{"name":"a","kept_total":null,"kept_total_why":"describe_denied",
	 "steps":[{"index":0,"stores":[{"name":"s","bytes":null,"copies":2}]}]}]}`
	x := &exec{c: New(streamsAnswer(raw)), ctx: context.Background(), env: Env{Loc: time.UTC}}
	got, err := streamsApps(x, args{"cluster": "demo"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(got)
	if !strings.Contains(string(b), `"bytes":"unknown: the right Describe is missing"`) {
		t.Errorf("%s", b)
	}
}
