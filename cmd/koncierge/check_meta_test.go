package main

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"

	"koncierge/internal/config"
	"koncierge/internal/metalog"
	"koncierge/internal/metalog/metalogtest"
)

const metaCapture = "../../internal/metalog/testdata/3.9.2/topic_create.batches"

// controllerOf is a fake controller in SASL PLAIN, as the bench is, and the YAML of the
// section that joins it.
func controllerOf(t *testing.T) (*metalogtest.Controller, string) {
	t.Helper()
	c := metalogtest.New(t, metalogtest.Config{User: "reader", Password: "secret"})
	if err := c.Log().LoadCapture(metaCapture); err != nil {
		t.Fatal(err)
	}
	return c, controllerSection(c.Addr())
}

func controllerSection(addrs ...string) string {
	return fmt.Sprintf("    controller:\n      addresses: [%s]\n      sasl: {mechanism: PLAIN, username: reader, password: secret}\n", strings.Join(addrs, ", "))
}

// checkWithController runs check on a healthy cluster of the fake whose controllers are those of section.
func checkWithController(t *testing.T, section string) (int, string) {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "orders"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	return checkRun(t, fmt.Sprintf("  - id: kraft\n    bootstrap: [%s]\n    messages: {enabled: false}\n%s", fc.ListenAddrs()[0], section))
}

func shortControllerStep(t *testing.T) {
	t.Helper()
	was := controllerStep
	controllerStep = 400 * time.Millisecond
	t.Cleanup(func() { controllerStep = was })
}

func lineOf(state string) *regexp.Regexp {
	return regexp.MustCompile(`(?m)^  ` + state + ` +controller +(.*)$`)
}

// The log of the metadata is tried among the lines of a cluster that has the section.
func TestCheckTriesTheLogOfTheMetadata(t *testing.T) {
	shortControllerStep(t)
	c, section := controllerOf(t)
	code, out := checkWithController(t, section)
	m := lineOf("ok").FindStringSubmatch(out)
	if code != 0 || m == nil || !strings.HasPrefix(m[1], "__cluster_metadata readable on "+c.Addr()+" (") {
		t.Fatalf("exit %d, readable:\n%s", code, out)
	}
	if strings.Contains(out, "rights missing") || strings.Contains(m[1], "KRaft") {
		// the fake does not tell a version that franz-go knows: none is invented
		t.Errorf("a readable log names no right, and the fake no version:\n%s", out)
	}
	for _, k := range c.Received() {
		if k != 18 && k != 17 && k != 36 && k != 1 && k != 55 {
			t.Errorf("key %d sent to a controller", k)
		}
	}
}

// The line of the log comes right under that of the quorum, as in the mockup.
func TestTheLineOfTheControllerComesUnderTheQuorum(t *testing.T) {
	shortControllerStep(t)
	_, section := controllerOf(t)
	_, out := checkWithController(t, section)
	var steps []string
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Fields(l); len(f) >= 2 && strings.HasPrefix(l, "  ") && !strings.HasPrefix(l, "    ") {
			steps = append(steps, f[1])
		}
	}
	for i, s := range steps {
		if s == "quorum" {
			if i+1 >= len(steps) || steps[i+1] != "controller" {
				t.Fatalf("the line under the quorum is not the controller's:\n%s", out)
			}
			return
		}
	}
	t.Fatalf("no line of the quorum:\n%s", out)
}

// A refusal fails the check and names the right that is missing: Fetch is ClusterAction,
// DescribeQuorum is Describe.
func TestCheckNamesTheRightOfTheLogOfTheMetadata(t *testing.T) {
	shortControllerStep(t)
	for name, tc := range map[string]struct {
		fetch, describe bool
		missing         string
		absent          string
	}{
		"fetch":           {true, false, "ClusterAction missing", "Describe"},
		"describe quorum": {false, true, "Describe missing", "ClusterAction"},
		"both":            {true, true, "ClusterAction and Describe missing", ""},
	} {
		t.Run(name, func(t *testing.T) {
			c, section := controllerOf(t)
			c.Refuse(tc.fetch, tc.describe)
			code, out := checkWithController(t, section)
			m := lineOf("denied").FindStringSubmatch(out)
			if code != 1 || m == nil {
				t.Fatalf("exit %d, a denied line is expected:\n%s", code, out)
			}
			for _, want := range []string{"CLUSTER_AUTHORIZATION_FAILED", tc.missing + " on the controller listener", "falling back to the captures"} {
				if !strings.Contains(m[1], want) {
					t.Errorf("no %q in %q", want, m[1])
				}
			}
			_, block, ok := strings.Cut(out, "  rights missing:\n")
			if !ok {
				t.Fatalf("no list of rights:\n%s", out)
			}
			for _, right := range []string{"ClusterAction", "Describe"} {
				want := tc.fetch && right == "ClusterAction" || tc.describe && right == "Describe"
				if got := strings.Contains(block, "    "+right+" on the controller listener ("+c.Addr()+")\n"); got != want {
					t.Errorf("%s in the list of rights: %v, want %v\n%s", right, got, want, block)
				}
			}
		})
	}
}

// A controller that answers nothing, or that nobody reaches, is a failure that costs a step and no more.
func TestCheckFailsOnAControllerThatDoesNotAnswer(t *testing.T) {
	shortControllerStep(t)
	c, section := controllerOf(t)
	c.Mute(true)
	began := time.Now()
	code, out := checkWithController(t, section)
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("a mute controller took %v, a step is %v", took, controllerStep)
	}
	m := lineOf("failed").FindStringSubmatch(out)
	if code != 1 || m == nil || strings.Contains(out, "rights missing") {
		t.Fatalf("exit %d, a failed line without a right is expected:\n%s", code, out)
	}

	code, out = checkWithController(t, controllerSection("127.0.0.1:1"))
	if code != 1 || lineOf("failed").FindStringSubmatch(out) == nil {
		t.Errorf("unreachable: exit %d\n%s", code, out)
	}
}

// The addresses are tried in turn, and the line says which one answered.
func TestCheckTriesTheNextController(t *testing.T) {
	shortControllerStep(t)
	c, _ := controllerOf(t)
	code, out := checkWithController(t, controllerSection("127.0.0.1:1", c.Addr()))
	if m := lineOf("ok").FindStringSubmatch(out); code != 0 || m == nil || !strings.Contains(m[1], "readable on "+c.Addr()+" ") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

// A wrong section is told as one line that fails, the others go on.
func TestCheckTellsAControllerSectionThatCannotBeUsed(t *testing.T) {
	c, _ := controllerOf(t)
	cl := config.Cluster{ID: "a", ClientID: "koncierge", Bootstrap: []string{"127.0.0.1:1"},
		Controller: &config.Controller{Addresses: []string{c.Addr()}, SASL: config.SASL{Mechanism: "GSSAPI", Username: "u"}}}
	var w bytes.Buffer
	if ok, rights := checkController(context.Background(), cl, &w); ok || len(rights) != 0 || !lineOf("failed").MatchString(w.String()) {
		t.Errorf("%v %v\n%s", ok, rights, w.String())
	}
}

// The version of Kafka is in the line when franz-go is sure of it, and left out otherwise.
func TestTheLineOfTheControllerTellsAnExactVersionOnly(t *testing.T) {
	for _, tc := range []struct{ version, want string }{
		{"v4.4", "__cluster_metadata readable on c1:9093 (KRaft v4.4)"},
		{"", "__cluster_metadata readable on c1:9093"},
	} {
		if got := readableOn("c1:9093", metalog.Probed{Version: tc.version}); got != tc.want {
			t.Errorf("version %q: %q, want %q", tc.version, got, tc.want)
		}
	}
}

// What each refusal stands for is told in one place.
func TestEachRefusalStandsForOneRight(t *testing.T) {
	for _, tc := range []struct {
		p    metalog.Probed
		want []string
	}{
		{metalog.Probed{FetchDenied: true}, []string{"ClusterAction"}},
		{metalog.Probed{DescribeDenied: true}, []string{"Describe"}},
		{metalog.Probed{FetchDenied: true, DescribeDenied: true}, []string{"ClusterAction", "Describe"}},
		{metalog.Probed{}, nil},
	} {
		if got := missingRights(tc.p); strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("%+v: %v, want %v", tc.p, got, tc.want)
		}
	}
}
