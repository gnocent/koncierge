package compose

import (
	"regexp"
	"strings"
	"testing"
)

var hostile = `<script>alert(1)</script><img src=x onerror=alert(2)>"'&`

func hostileMessage() Message {
	m := sampleMessage()
	m.Subject, m.Body, m.Author = hostile, hostile, hostile
	p := &m.Items[0].Piece
	p.Title, p.Object, p.Lines = hostile, hostile, []string{hostile}
	p.Bars = []Bar{{Label: hostile, Value: 3, Text: hostile}}
	m.Items[0].Note = hostile
	m.Items[0].Image = []byte("png")
	return m
}

func TestHTMLEscapesEveryText(t *testing.T) {
	got := RenderHTML(hostileMessage())
	for _, bad := range []string{"<script", "<img src=x", "onerror=alert(2)>", `alert(1)</`} {
		if strings.Contains(got, bad) {
			t.Errorf("holds %q", bad)
		}
	}
	if !strings.Contains(got, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Error("the text is not escaped")
	}
	// the only tags are those written here
	for _, tag := range regexp.MustCompile(`<([a-zA-Z0-9]+)`).FindAllStringSubmatch(got, -1) {
		switch tag[1] {
		case "html", "head", "meta", "title", "body", "div", "h1", "h2", "p", "span", "a", "img":
		default:
			t.Errorf("unexpected tag %s", tag[1])
		}
	}
}

func TestHTMLIsSelfContained(t *testing.T) {
	m := sampleMessage()
	m.Items[0].Image = []byte("png")
	got := RenderHTML(m)
	for _, bad := range []string{"<script", "javascript:", "data:", "url(", "<link", "@import", "<iframe", "<form", "http://", " on"} {
		if strings.Contains(got, bad) {
			t.Errorf("holds %q", bad)
		}
	}
	for _, m := range regexp.MustCompile(`(?:src|href)="([^"]*)"`).FindAllStringSubmatch(got, -1) {
		if !strings.HasPrefix(m[1], "cid:") && !strings.HasPrefix(m[1], "https://k.exemple.local/") {
			t.Errorf("address %q", m[1])
		}
	}
	if !strings.Contains(got, `src="cid:photo1@koncierge"`) || !strings.Contains(got, `lang="fr"`) {
		t.Error("image or language missing")
	}
}

func TestHTMLBarsAreShares(t *testing.T) {
	got := RenderHTML(sampleMessage())
	if !strings.Contains(got, "width:100%") || !strings.Contains(got, "width:0%") && !strings.Contains(got, "width:") {
		t.Errorf("no widths:\n%s", got)
	}
	if !strings.Contains(got, "width:0%") { // 1 600 of 1 281 400 rounds to 0, drawn at least 2 px
		t.Error("the small bar has no width")
	}
}

func TestHTMLLongLabelAndNoLinkWithoutAnAddress(t *testing.T) {
	m := sampleMessage()
	long := strings.Repeat("com.exemple.paiements.", 8) + "settlement-requested"
	m.Items[0].Piece.Object = long
	m.BaseURL = ""
	got := RenderHTML(m)
	if !strings.Contains(got, long) {
		t.Error("the long name is cut")
	}
	if strings.Contains(got, "<a ") {
		t.Error("a link without a public address")
	}
}

// Every link of the sheet opens apart and tells nothing of the page, in the mail and in the export; the sheet of the preview frame holds
// none to follow (a click would take the frame away) and keeps the text of the link.
func TestHTMLLinksOpenApartAndThePreviewHasNoneToFollow(t *testing.T) {
	m := sampleMessage()
	apart := regexp.MustCompile(`<a href="[^"]+" target="_blank" rel="noreferrer noopener"[ >]`)
	for name, got := range map[string]string{"mail": RenderHTML(m), "export": RenderHTMLAs(m, ImageData)} {
		if n := strings.Count(got, "<a "); n == 0 || n != len(apart.FindAllString(got, -1)) {
			t.Errorf("%s: %d links, %d that open apart", name, n, len(apart.FindAllString(got, -1)))
		}
	}
	got := RenderHTMLPreview(m)
	if strings.Contains(got, "<a ") || strings.Contains(got, "href=") || !strings.Contains(got, "k.exemple.local/c/kafka-prod-par1/groups/billing-sink") {
		t.Errorf("preview: %s", got)
	}
}
