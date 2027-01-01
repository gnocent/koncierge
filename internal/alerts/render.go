package alerts

import (
	"encoding/json"
	"strings"
)

// genericBody is the body of a generic webhook: the notification, and its text for the readers who want
// only that. It is what the webhook has always sent, byte for byte.
func genericBody(n Notification) ([]byte, error) {
	return json.Marshal(struct {
		Notification
		Text string `json:"text"`
	}{n.rendered(), n.Text()})
}

// mattermostBody is the body of a Mattermost incoming webhook: {"text": …} and nothing more. Teams and Mattermost are read by people:
// they say the clear text (clear.go), the generic webhook and the templates the codes.
func mattermostBody(n Notification) ([]byte, error) {
	return json.Marshal(map[string]string{"text": n.clearText()})
}

// teamsBody is the body of a Teams Workflows webhook: a message that carries an adaptive card, with the
// headline, the lines that follow it and a button to the page of the alert when there is a link.
func teamsBody(n Notification) ([]byte, error) {
	head := n.sayHeadline()
	rest := strings.TrimSpace(strings.TrimPrefix(n.sayBody(), head))
	card := []map[string]any{{"type": "TextBlock", "text": head, "weight": "Bolder", "size": "Medium", "wrap": true}}
	if rest != "" {
		card = append(card, map[string]any{"type": "TextBlock", "text": rest, "wrap": true})
	}
	content := map[string]any{
		"$schema": "http://adaptivecards.io/schemas/adaptive-card.json",
		"type":    "AdaptiveCard",
		"version": "1.4",
		"body":    card,
	}
	if n.Link != "" {
		content["actions"] = []map[string]any{{"type": "Action.OpenUrl", "title": "Koncierge", "url": n.Link}}
	}
	return json.Marshal(map[string]any{
		"type":        "message",
		"attachments": []map[string]any{{"contentType": "application/vnd.microsoft.card.adaptive", "contentUrl": nil, "content": content}},
	})
}

// webhookBody renders a notification for the type of a channel: generic (and any type that this version
// does not know: in doubt, it is sent), teams or mattermost.
func webhookBody(kind string, n Notification) ([]byte, error) { return webhookBodyOf(kind, "", n) }

// webhookBodyOf is webhookBody with the template of a channel of type template.
func webhookBodyOf(kind, template string, n Notification) ([]byte, error) {
	switch kind {
	case "template":
		return templateBody(template, n)
	case "teams":
		return teamsBody(n)
	case "mattermost":
		return mattermostBody(n)
	}
	return genericBody(n)
}
