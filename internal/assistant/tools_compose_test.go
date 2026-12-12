package assistant

import (
	"context"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// The tools of the composed message give counts and links, never a text; the one that prepares gives a link only, and a platform
// access is offered the journal alone.
func TestComposeToolsGiveNoFreeText(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n")
	for _, name := range []string{"message_drafts", "message_sends"} {
		out := b.run(name, `{}`)
		if items, ok := out["items"].([]any); !ok || len(items) != 0 {
			t.Errorf("%s: %v", name, out)
		}
	}
	out := b.run("message_prepare", `{"template":"incident","cluster":"atelier","object":"billing","episode":"12","at":"-2h"}`)
	link, _ := out["link"].(string)
	if !strings.Contains(link, "/courriers?") || !strings.Contains(link, "tpl=incident") || !strings.Contains(link, "object=billing") || strings.Contains(link, "subject") {
		t.Errorf("link: %v", out)
	}
	if _, err := b.try("message_prepare", `{"template":"mail me"}`); err == nil {
		t.Errorf("an unknown template was accepted")
	}
	platform := auth.User{Name: "platform", Role: auth.RoleReader, Platform: "x"}
	offeredTo := map[string]bool{}
	for _, d := range b.cat.ToolsFor(platform) {
		offeredTo[d.Name] = true
	}
	if !offeredTo["message_sends"] || offeredTo["message_drafts"] || offeredTo["message_prepare"] {
		t.Errorf("platform access offered: %v", offeredTo)
	}
}

// A draft that went, is going or may have gone is not told "draft": the assistant would say nothing was sent.
func TestComposeDraftsToolTellsTheStateOfASentDraft(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n")
	ctx := context.Background()
	d, err := b.st.AddMessageDraft(ctx, store.MessageDraft{Author: operator.Name, Lang: "en", Subject: "s"})
	if err != nil {
		t.Fatal(err)
	}
	state := func() string {
		items, _ := b.run("message_drafts", `{}`)["items"].([]any)
		if len(items) != 1 {
			t.Fatalf("items: %v", items)
		}
		return items[0].(map[string]any)["state"].(string)
	}
	if got := state(); got != "draft" {
		t.Errorf("a draft: %q", got)
	}
	if _, err := b.st.BeginMessageSent(ctx, store.MessageSent{Draft: d.ID, Author: operator.Name, Subject: "s", Text: "t", Pieces: "[]", Channels: "[]", Recipients: "[]", Clusters: "[]"}); err != nil {
		t.Fatal(err)
	}
	if got := state(); got != "sending" {
		t.Errorf("a draft being sent: %q", got)
	}
}
