package alerts

import (
	"encoding/json"
	"strings"
	"testing"
)

func sampleStart() Notification {
	return Notification{Cluster: "prod", ID: "a1", Kind: "group_lag", Severity: "warn", Subject: "orders", Phase: PhaseStart,
		Total: 3, Items: []string{"g1", "g2"}, Episode: 4, Link: "https://k.example/c/prod/alerts?a=4",
		Diagnosis: &Diagnosis{Summary: "The group is late.", Facts: []Fact{{Label: "Lag", Value: "9 000"}}}}
}

func TestMattermostBodyIsTheTextAndNothingElse(t *testing.T) {
	n := sampleStart()
	b, err := webhookBody("mattermost", n)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil || len(got) != 1 || got["text"] != n.clearText() {
		t.Fatalf("body: %s (%v)", b, err)
	}
}

func TestTeamsBodyIsAMessageWithAnAdaptiveCard(t *testing.T) {
	n := sampleStart()
	b, err := webhookBody("teams", n)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Type        string `json:"type"`
		Attachments []struct {
			ContentType string `json:"contentType"`
			Content     struct {
				Type    string           `json:"type"`
				Body    []map[string]any `json:"body"`
				Actions []map[string]any `json:"actions"`
			} `json:"content"`
		} `json:"attachments"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.Type != "message" || len(got.Attachments) != 1 || got.Attachments[0].ContentType != "application/vnd.microsoft.card.adaptive" {
		t.Fatalf("envelope: %s", b)
	}
	c := got.Attachments[0].Content
	if c.Type != "AdaptiveCard" || len(c.Body) != 2 || c.Body[0]["text"] != n.clearHeadline() {
		t.Errorf("card: %s", b)
	}
	if !strings.Contains(c.Body[1]["text"].(string), "Lag: 9 000") {
		t.Errorf("the facts are missing: %v", c.Body[1])
	}
	if len(c.Actions) != 1 || c.Actions[0]["url"] != n.Link {
		t.Errorf("actions: %v", c.Actions)
	}
	n.Link = ""
	b, _ = webhookBody("teams", n)
	if strings.Contains(string(b), "actions") {
		t.Errorf("no link, no button: %s", b)
	}
}
