package assistant

import (
	"fmt"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// A problem of several disks says when the first is full, not that all are by then; past four, its list says how many it leaves out.
func TestSeveralDisksSayTheFirstAndTheOthers(t *testing.T) {
	iss := diag.Issue{Kind: diag.KindDiskSaturation, Total: 6}
	for i, h := range []int64{25, 30, 34, 34, 36, 40} {
		iss.Items = append(iss.Items, diag.Item{Name: fmt.Sprint(i + 1), Value: h})
	}
	if got, want := headline(iss), "6 disks will be full at this rate, the first in 25 h."; got != want {
		t.Errorf("en: %q, want %q", got, want)
	}
	if got, want := headlineFR(iss), "6 disques seront pleins à ce rythme, le premier dans 25 h."; got != want {
		t.Errorf("fr: %q, want %q", got, want)
	}
}

// Every list that stops at four objects says how many it leaves out, in both languages; one of four says nothing more.
func TestAListOfFourSaysHowManyItLeavesOut(t *testing.T) {
	reading := 0.9
	for _, kind := range []string{diag.KindLogDirOffline, diag.KindDiskFull, diag.KindDiskSaturation, diag.KindHostDiskSaturation, diag.KindHostDiskFull, diag.KindProducerSilent,
		diag.KindThreadsSaturated, diag.KindNetworkThreadsSaturated, diag.KindLeadersNotPreferred, diag.KindMembersUnbalanced, diag.KindControllerLost, diag.KindRuleCrossed, diag.KindCertExpiring} {
		for total, want := range map[int]string{6: "2", 4: ""} {
			iss := diag.Issue{Kind: kind, Total: total, Subject: "s"}
			for i := range total {
				iss.Items = append(iss.Items, diag.Item{Name: fmt.Sprint(i + 1), Value: 3_600_000, Reading: &reading, Source: "client", NotAfter: 1_798_000_000_000})
			}
			if kind == diag.KindRuleCrossed {
				iss.Rule = &diag.RuleInfo{Metric: "broker.disk_used_ratio", Op: ">", Value: 0.8, Unit: "ratio"}
			}
			for _, fr := range []bool{false, true} {
				d := &diagnosing{cluster: "a", fr: fr}
				if kind == diag.KindCertExpiring {
					d.certFacts(iss)
				} else {
					d.issueFacts(iss)
				}
				lists := [][]store.Fact{d.facts}
				if d.plain != nil {
					lists = append(lists, d.plain.Facts)
				}
				if kind == diag.KindRuleCrossed && len(lists) != 2 {
					t.Fatalf("a threshold without its clear text: %+v", d)
				}
				label := map[bool]string{false: "Others", true: "Autres"}[fr]
				for _, l := range lists {
					last := l[len(l)-1]
					if want == "" && last.Label == label || want != "" && last != (store.Fact{Label: label, Value: want}) {
						t.Errorf("%s, %d objects, fr %v: %+v", kind, total, fr, l)
					}
				}
			}
		}
	}
}

// An object that has no figure is left out of the list: it is counted with the others.
func TestAnObjectWithoutAFigureIsCountedWithTheOthers(t *testing.T) {
	reading := 0.9
	iss := diag.Issue{Kind: diag.KindRuleCrossed, Subject: "s", Total: 5, Rule: &diag.RuleInfo{Metric: "broker.disk_used_ratio", Op: ">", Value: 0.8, Unit: "ratio"}}
	for i := range 5 {
		iss.Items = append(iss.Items, diag.Item{Name: fmt.Sprint(i + 1), Reading: &reading})
	}
	iss.Items[2].Reading = nil
	d := &diagnosing{cluster: "a"}
	d.issueFacts(iss)
	for _, l := range [][]store.Fact{d.facts, d.plain.Facts} {
		if last := l[len(l)-1]; last != (store.Fact{Label: "Others", Value: "2"}) {
			t.Errorf("%+v", l)
		}
	}
	iss.Total, iss.Items = 1, iss.Items[2:3]
	d = &diagnosing{cluster: "a"}
	if d.issueFacts(iss); len(d.facts) != 1 || len(d.plain.Facts) != 0 {
		t.Errorf("others said of an empty list: %+v, %+v", d.facts, d.plain.Facts)
	}
}

// Certificates that end together are one line: what is left out is counted in certificates, as the title counts them.
func TestTheCertificatesLeftOutAreCountedOneByOne(t *testing.T) {
	iss := diag.Issue{Kind: diag.KindCertExpiring, Total: 5}
	for i := range 4 {
		iss.Items = append(iss.Items, diag.Item{Name: fmt.Sprint(i), Source: "client", NotAfter: 1_798_000_000_000})
	}
	iss.Items = append(iss.Items, diag.Item{Name: "b1:9093", Source: "broker", Group: &diag.CertGroup{Count: 8, Targets: []string{"b1:9093"}}, NotAfter: 1_798_000_000_000})
	d := &diagnosing{cluster: "a"}
	d.certFacts(iss)
	if last, want := d.facts[len(d.facts)-1], (store.Fact{Label: "Others", Value: "8"}); last != want {
		t.Errorf("%+v, want %+v", d.facts, want)
	}
}

// The brokers of a list of numbers: five, then how many more.
func TestAListOfBrokersSaysHowManyItLeavesOut(t *testing.T) {
	for _, kind := range []string{diag.KindOutOfISR, diag.KindLeadershipAway} {
		iss := diag.Issue{Kind: kind, Focus: diag.Focus{Brokers: []int32{1, 2, 3, 4, 5, 6, 7}}}
		for fr, want := range map[bool]string{false: "1, 2, 3, 4, 5 and 2 more", true: "1, 2, 3, 4, 5 et 2 autres"} {
			d := &diagnosing{cluster: "a", fr: fr}
			if d.issueFacts(iss); len(d.facts) == 0 || d.facts[0].Value != want {
				t.Errorf("%s, fr %v: %+v, want %q", kind, fr, d.facts, want)
			}
		}
	}
}
