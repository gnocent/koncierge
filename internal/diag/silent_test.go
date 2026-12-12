package diag

import (
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

const (
	silentMinute = int64(60_000)
	silentHour   = 60 * silentMinute
)

// silentInput is a reading at `at` with the topics given; the topology holds them so that the
// issues read as they do live.
func silentInput(t *testing.T, silent ...SilentTopic) Input {
	t.Helper()
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1, Host: "h1", Port: 9092}}}
	for _, s := range silent {
		topo.Topics = append(topo.Topics, source.Topic{Name: s.Topic})
	}
	return Input{Topology: topo, Known: known(topo), Silent: silent, SilentAt: t0.UnixMilli()}
}

// A topic usually active whose last write is older than its silence is a problem, with its
// silence and its usual rate; one written to within its silence is not.
func TestATopicThatWrittenNothingForItsSilenceIsSilent(t *testing.T) {
	at := t0.UnixMilli()
	in := silentInput(t,
		SilentTopic{Topic: "payments.auth", Rate: 920, LastWrite: at - 134*silentMinute, Silence: silentHour},
		SilentTopic{Topic: "orders", Rate: 40, LastWrite: at - 59*silentMinute, Silence: silentHour},
		SilentTopic{Topic: "exports", Rate: 3, LastWrite: at - 5*silentHour, Silence: 26 * silentHour},
		SilentTopic{Topic: "clicks", Rate: 500, LastWrite: at - 80*silentMinute, Silence: silentHour},
	)
	iss := byKind(Issues(in), KindProducerSilent)
	if iss == nil {
		t.Fatal("no problem")
	}
	if iss.Severity != Warn || iss.Total != 2 || iss.Since != at-134*silentMinute {
		t.Errorf("%+v", iss)
	}
	// The longest silence first, with its duration and the rate it usually has.
	if len(iss.Items) != 2 || iss.Items[0].Name != "payments.auth" || iss.Items[0].Value != 134*silentMinute || iss.Items[1].Name != "clicks" {
		t.Fatalf("items: %+v", iss.Items)
	}
	if r := iss.Items[0].Reading; r == nil || *r != 920 {
		t.Errorf("usual rate: %v", r)
	}
	// And the silence that applied to each, which is not the same for every topic.
	if iss.Items[0].SilenceMs != silentHour || iss.Items[1].SilenceMs != silentHour {
		t.Errorf("silence applied: %d, %d", iss.Items[0].SilenceMs, iss.Items[1].SilenceMs)
	}
	if len(iss.Focus.Topics) != 2 {
		t.Errorf("focus: %+v", iss.Focus)
	}
	// Exactly at its silence it is not yet.
	in = silentInput(t, SilentTopic{Topic: "a", Rate: 5, LastWrite: at - silentHour, Silence: silentHour})
	if byKind(Issues(in), KindProducerSilent) != nil {
		t.Error("a silence of exactly its length")
	}
}

// Nothing is judged without proof: an unknown last write, a date that is only the start of the
// data, a collection that is late, a silence of 0, and the detector with nothing to look at.
func TestNothingIsSaidWithoutProof(t *testing.T) {
	at := t0.UnixMilli()
	old := at - 10*silentHour
	for name, mod := range map[string]func(*Input){
		"unknown last write":  func(in *Input) { in.Silent[0].LastWrite = 0 },
		"open last write":     func(in *Input) { in.Silent[0].Open = true },
		"silence of 0":        func(in *Input) { in.Silent[0].Silence = 0 },
		"collection late":     func(in *Input) { in.Stale = map[int32]source.Stale{1: {Since: at - 5*silentMinute}} },
		"reading not dated":   func(in *Input) { in.SilentAt = 0 },
		"nothing to judge":    func(in *Input) { in.Silent = nil },
		"write after reading": func(in *Input) { in.Silent[0].LastWrite = at + silentHour },
	} {
		in := silentInput(t, SilentTopic{Topic: "a", Rate: 50, LastWrite: old, Silence: silentHour})
		mod(&in)
		if iss := byKind(Issues(in), KindProducerSilent); iss != nil {
			t.Errorf("%s: %+v", name, iss)
		}
		if got := SilentTopics(in); len(got) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// The same topic with every proof there is silent: the cases above each took one away.
	if byKind(Issues(silentInput(t, SilentTopic{Topic: "a", Rate: 50, LastWrite: old, Silence: silentHour})), KindProducerSilent) == nil {
		t.Error("the reference case is not silent")
	}
}

// The problem is cut at the fifty objects shown, but the teams of all the topics hear of it.
func TestTheTeamsOfASilentTopicHearOfItBeforeTheCut(t *testing.T) {
	at := t0.UnixMilli()
	var silent []SilentTopic
	for i := range 60 {
		name := "a-" + string(rune('a'+i/26)) + string(rune('a'+i%26))
		if i == 59 {
			name = "z-payments"
		}
		silent = append(silent, SilentTopic{Topic: name, Rate: 10, LastWrite: at - int64(i+2)*silentHour, Silence: silentHour})
	}
	in := silentInput(t, silent...)
	in.Teams = model.NewTeams([]config.Team{{Name: "payments", Topics: []string{`z-.*`}}})
	iss := byKind(Issues(in), KindProducerSilent)
	if iss == nil || iss.Total != 60 || len(iss.Items) != maxItems {
		t.Fatalf("%+v", iss)
	}
	if len(iss.Teams) != 1 || iss.Teams[0] != "payments" {
		t.Errorf("teams %v", iss.Teams)
	}
}
