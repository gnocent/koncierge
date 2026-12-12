package config

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The type, the template and the cap of a webhook channel are read; a wrong one is refused with its path.
func TestNotifyChannelTypeTemplateAndCap(t *testing.T) {
	cfg, err := Parse([]byte(notifyDoc(`    channels:
      - {channel: webhook, type: template, template: '{"t": "{{.Titre}}"}', max_per_hour: 20}
      - {channel: "team:a:webhook", type: teams}
      - {channel: mail, max_per_hour: 5}
`)))
	if err != nil {
		t.Fatal(err)
	}
	c := cfg.Alerts.Notify.Channels
	if c[0].Type != "template" || c[0].MaxPerHour != 20 || c[0].Template == "" || c[1].Type != "teams" || c[2].MaxPerHour != 5 {
		t.Errorf("%+v", c)
	}
	for name, body := range map[string]string{
		"unknown type":          "      - {channel: webhook, type: slack}\n",
		"a type on a mail":      "      - {channel: mail, type: teams}\n",
		"template without body": "      - {channel: webhook, type: template}\n",
		"body without template": "      - {channel: webhook, type: teams, template: '{}'}\n",
		"negative cap":          "      - {channel: webhook, max_per_hour: -1}\n",
		"cap over 1000":         "      - {channel: webhook, max_per_hour: 1001}\n",
		"template over 16 KiB":  "      - {channel: webhook, type: template, template: '" + strings.Repeat("a", 16<<10+1) + "'}\n",
	} {
		_, err := Parse([]byte(notifyDoc("    channels:\n" + body)))
		if err == nil || !strings.Contains(err.Error(), "alerts.notify.channels[0]") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A template may hold a token: it is not in the bundle, the type and the cap are.
func TestNotifyTemplateIsNotInTheBundle(t *testing.T) {
	cfg, err := Parse([]byte(notifyDoc(`    channels:
      - {channel: webhook, type: template, template: '{"t": "SEEDED-TOKEN-XYZ"}', max_per_hour: 20}
`)))
	if err != nil {
		t.Fatal(err)
	}
	out, err := yaml.Marshal(ForBundle(*cfg))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "SEEDED-TOKEN-XYZ") {
		t.Error("the template comes out of the bundle")
	}
	if !strings.Contains(string(out), "max_per_hour: 20") || !strings.Contains(string(out), "type: template") {
		t.Errorf("type and cap missing:\n%s", out)
	}
}
