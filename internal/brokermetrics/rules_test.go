package brokermetrics

import (
	"os"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type rulesFile struct {
	IncludeObjectNames []string `yaml:"includeObjectNames"`
	Rules              []struct {
		Pattern string            `yaml:"pattern"`
		Name    string            `yaml:"name"`
		Type    string            `yaml:"type"`
		Labels  map[string]string `yaml:"labels"`
	} `yaml:"rules"`
}

func loadRules(t *testing.T, file string) rulesFile {
	t.Helper()
	data, err := os.ReadFile("../../banc-consoles/collect/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var rf rulesFile
	if err := yaml.Unmarshal(data, &rf); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return rf
}

// sourceGroups are the sources of a metric that a rule file must produce: the metric
// itself and, for a MeanOf, the count that goes with its mean (a counter).
func sourceGroups(d Def) []struct {
	jolokia  []JolokiaSource
	prom     []PromSource
	ruleType string
} {
	type group = struct {
		jolokia  []JolokiaSource
		prom     []PromSource
		ruleType string
	}
	if d.Kind == MeanOf {
		return []group{{d.Jolokia, d.Prometheus, "GAUGE"}, {d.CountJolokia, d.CountPrometheus, "COUNTER"}}
	}
	t := "GAUGE"
	if d.Kind != Gauge {
		t = "COUNTER"
	}
	return []group{{d.Jolokia, d.Prometheus, t}}
}

// The rules file that Koncierge ships and the catalog say the same thing: every
// series the reader looks for is produced by a rule, from the MBean and the
// attribute the Jolokia reader reads, and a rule produces nothing else.
func TestOurRulesFileAndTheCatalogAgree(t *testing.T) {
	rf := loadRules(t, "jmx-exporter-kafka.yml")

	// Each MBean the Jolokia reader reads is exported, and nothing else is.
	included := map[string]bool{}
	for _, n := range rf.IncludeObjectNames {
		included[canonicalName(n)] = true
	}
	wanted := map[string]bool{}
	for _, d := range catalog {
		for _, j := range append(slices.Clone(d.Jolokia), d.CountJolokia...) {
			wanted[canonicalName(j.MBean)] = true
		}
	}
	for n := range wanted {
		if !included[n] {
			t.Errorf("the MBean %s is read but not exported", n)
		}
	}
	for n := range included {
		if n == canonicalName("kafka.server:type=app-info,*") {
			continue // the version, read by Prometheus.Read, not a metric of the catalog
		}
		if !wanted[n] {
			t.Errorf("the MBean %s is exported but not read", n)
		}
	}

	// Each series the reader knows from our rules has its rule.
	produced := map[string]bool{}
	for _, r := range rf.Rules {
		produced[r.Name] = true
	}
	ourNames := map[string]bool{}
	for _, d := range catalog {
		for _, g := range sourceGroups(d) {
			for _, src := range g.prom {
				if !strings.HasPrefix(src.Name, "koncierge_") {
					continue
				}
				ourNames[src.Name] = true
				// The rule: same name, same labels, an attribute and an MBean that Jolokia reads.
				var found bool
				for _, r := range rf.Rules {
					if r.Name != src.Name {
						continue
					}
					if !sameLabels(r.Labels, src.Labels) {
						continue
					}
					for _, j := range g.jolokia {
						_, props, _ := strings.Cut(j.MBean, ":")
						nameProp := ""
						for _, kv := range strings.Split(props, ",") {
							if v, ok := strings.CutPrefix(kv, "name="); ok {
								nameProp = v
							}
						}
						attr := j.Attribute
						if j.Path != "" {
							attr = "<" + j.Attribute + ">" + j.Path
						} else {
							attr = "><>" + attr
						}
						if (nameProp == "" || strings.Contains(r.Pattern, "name="+nameProp)) && strings.HasSuffix(r.Pattern, attr) {
							found = true
						}
					}
					if r.Type != g.ruleType {
						t.Errorf("rule %s is a %s, the metric a %v", r.Name, r.Type, d.Kind)
					}
				}
				if !found {
					t.Errorf("no rule produces %s%v from the MBean and attribute of %s", src.Name, src.Labels, d.Metric)
				}
			}
		}
	}
	for n := range produced {
		if n == VersionSeries {
			continue
		}
		if !ourNames[n] {
			t.Errorf("the rule %s produces a series that the reader does not know", n)
		}
	}
	for _, r := range rf.Rules {
		if r.Type == "COUNTER" && !strings.HasSuffix(r.Name, "_total") {
			t.Errorf("counter %s should end in _total", r.Name)
		}
	}
}

func sameLabels(rule map[string]string, want map[string]string) bool {
	if len(rule) != len(want) {
		return false
	}
	for k, v := range want {
		got, ok := rule[k]
		if !ok {
			return false
		}
		// A rule may capture the value ("$1"): the reader then reads any of them.
		if got != v && !strings.HasPrefix(got, "$") {
			return false
		}
	}
	return true
}

// Every series the reader knows from the project's examples comes from one of their
// rules: the families of generic rules below are the ones of kafka-2_0_0.yml and of
// kafka-kraft-3_0_0.yml, unchanged copies of the jmx_exporter 1.0.1 (the pages recorded
// with them, in testdata, are what proves the names).
func TestTheExampleRulesProduceTheNamesWeKnow(t *testing.T) {
	for _, file := range []string{"upstream/kafka-2_0_0.yml", "upstream/kafka-kraft-3_0_0.yml"} {
		rf := loadRules(t, file)
		if len(rf.Rules) < 15 || rf.IncludeObjectNames != nil {
			t.Fatalf("%s: %d rules, include %v", file, len(rf.Rules), rf.IncludeObjectNames)
		}
		// The generic counter rule yields kafka_<domain>_<type>_<name without PerSec>_total.
		kinds := []string{}
		for _, r := range rf.Rules {
			kinds = append(kinds, r.Name)
		}
		for _, want := range []string{"kafka_$1_$2_$3_total", "kafka_$1_$2_$3", "kafka_$1_$2_$3_count"} {
			if !slices.Contains(kinds, want) {
				t.Errorf("%s has no rule named %s", file, want)
			}
		}
	}
	// The kraft example adds the rules of the raft and metadata metrics.
	if raft := loadRules(t, "upstream/kafka-kraft-3_0_0.yml"); !slices.Contains(raftNames(raft), "kafka_server_raft_metrics_current_state_info") {
		t.Error("the kraft example lost its raft rules")
	}
}

func raftNames(rf rulesFile) []string {
	var out []string
	for _, r := range rf.Rules {
		out = append(out, r.Name)
	}
	return out
}

// The rule of the version is in the file, with the series that the reader looks for.
func TestTheVersionRuleProducesTheSeriesTheReaderReads(t *testing.T) {
	rf := loadRules(t, "jmx-exporter-kafka.yml")
	var found bool
	for _, r := range rf.Rules {
		if r.Name == VersionSeries && strings.Contains(r.Pattern, "type=app-info") && strings.HasSuffix(r.Pattern, "><>Version: (.+)") && r.Labels["version"] == "$2" {
			found = true
		}
	}
	if !found {
		t.Error("no rule gives the version of the broker")
	}
	if !slices.Contains(rf.IncludeObjectNames, "kafka.server:type=app-info,*") {
		t.Error("app-info is not in includeObjectNames")
	}
}
