package config

import (
	"os"
	"strings"
	"testing"
)

const relay = "alerts:\n  mail: {addr: 'smtp:25', from: k@x, to: [ops@x]}\n"

func TestTeamsParse(t *testing.T) {
	cfg, err := Parse([]byte(relay + `teams:
  - name: payments
    topics: ['^payments\.', '^billing$']
    groups: ['^payments-']
    principals: ['^User:payments-']
    webhook: {url: https://chat.example/payments}
    mail: {to: [payments@x]}
  - name: Équipe données
    groups: ['^etl-']
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Teams) != 2 {
		t.Fatalf("teams: %+v", cfg.Teams)
	}
	p := cfg.Teams[0]
	if p.Name != "payments" || len(p.Topics) != 2 || p.Groups[0] != "^payments-" || p.Principals[0] != "^User:payments-" ||
		p.Webhook.URL != "https://chat.example/payments" || p.Mail.To[0] != "payments@x" {
		t.Errorf("payments: %+v", p)
	}
}

func TestNoTeamsByDefault(t *testing.T) {
	cfg, err := Parse([]byte("clusters:\n  - id: a\n    sim: small\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Teams) != 0 {
		t.Errorf("teams: %+v", cfg.Teams)
	}
}

// A refused team names the part of the file that is wrong.
func TestTeamsErrorsNameTheirPath(t *testing.T) {
	ok := "teams:\n  - {name: a, topics: ['^a']}\n"
	for name, c := range map[string]struct{ src, want string }{
		"no name":          {"teams:\n  - {topics: ['^a']}\n", "teams[0].name is required"},
		"name is a dash":   {"teams:\n  - {name: '-', topics: ['^a']}\n", `teams[0].name "-"`},
		"name with space":  {"teams:\n  - {name: ' a', topics: ['^a']}\n", "teams[0].name"},
		"long name":        {"teams:\n  - {name: " + strings.Repeat("x", 65) + ", topics: ['^a']}\n", "teams[0].name: at most 64"},
		"duplicate":        {ok + "  - {name: a, topics: ['^b']}\n", `teams[1].name "a": duplicate`},
		"no pattern":       {"teams:\n  - {name: a}\n", "teams[0]: topics, groups or principals is required"},
		"topic regexp":     {ok + "  - {name: b, topics: ['^b', '(']}\n", "teams[1].topics[1]"},
		"group regexp":     {ok + "  - {name: b, groups: ['[']}\n", "teams[1].groups[0]"},
		"principal regexp": {ok + "  - {name: b, principals: ['*']}\n", "teams[1].principals[0]"},
		"empty pattern":    {ok + "  - {name: b, topics: ['']}\n", "teams[1].topics[0]: a pattern cannot be empty"},
		"webhook url":      {ok + "  - {name: b, topics: ['^b'], webhook: {url: chat.example}}\n", "teams[1].webhook.url"},
		"mail no relay":    {ok + "  - {name: b, topics: ['^b'], mail: {to: [b@x]}}\n", "teams[1].mail.to"},
		"mail empty":       {relay + ok + "  - {name: b, topics: ['^b'], mail: {to: [b@x, ' ']}}\n", "teams[1].mail.to[1]"},
		"unknown field":    {ok + "  - {name: b, topics: ['^b'], owners: [x]}\n", "owners"},
	} {
		_, err := Parse([]byte(c.src))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want an error naming %q", name, err, c.want)
		}
	}
}

// The commented block of the reference file is a valid section.
func TestTeamsExampleParses(t *testing.T) {
	b, err := os.ReadFile("../../koncierge.reference.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var block []string
	in := false
	for _, line := range strings.Split(string(b), "\n") {
		switch {
		case line == "# teams:":
			in = true
		case in && line == "":
			in = false
		}
		if in {
			block = append(block, strings.TrimPrefix(strings.TrimPrefix(line, "#"), " "))
		}
	}
	if len(block) < 5 {
		t.Fatalf("the teams block of the reference is missing: %q", block)
	}
	// The block sends mail through the relay that the reference also shows.
	cfg, err := Parse([]byte(relay + strings.Join(block, "\n")))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Teams) < 2 {
		t.Errorf("teams of the reference: %+v", cfg.Teams)
	}
}
