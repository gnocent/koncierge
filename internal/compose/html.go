package compose

import (
	"encoding/base64"
	"fmt"
	"html"
	"math"
	"strings"
)

// ImageRef says how the sheet points at the image of a photo.
type ImageRef int

const (
	ImageCID  ImageRef = iota // cid:, for the mail, which carries the images as parts
	ImageData                 // data:image/png;base64, for a page alone: the export and the preview shown on the screen
)

// RenderHTML is the sheet of the mail (images by cid:).
func RenderHTML(m Message) string { return RenderHTMLAs(m, ImageCID) }

// RenderHTMLAs is the sheet: one self-contained page, with its style inline and no script. Every text goes through html.EscapeString; the
// only addresses are the links to Koncierge (http or https, built here from the public address and a path that Clean has checked) and,
// for the images, cid: (the mail carries them) or a data:image/png address (the page carries them), as ref says.
func RenderHTMLAs(m Message, ref ImageRef) string { return renderHTML(m, ref, true) }

// RenderHTMLPreview is the sheet for the frame of the screen: images in the page and no link to follow (the text of a link is kept), so that
// a click cannot take the frame away from the sheet being read.
func RenderHTMLPreview(m Message) string { return renderHTML(m, ImageData, false) }

func renderHTML(m Message, ref ImageRef, links bool) string {
	m = m.cleaned()
	w := wordsOf(m.Lang)
	esc := html.EscapeString
	ids := m.imageIDs()
	var b strings.Builder
	b.WriteString("<!doctype html>\n<html lang=\"" + esc(langOf(m.Lang)) + "\"><head><meta charset=\"utf-8\"><title>" + esc(m.Subject) + "</title></head>\n")
	b.WriteString("<body style=\"margin:0;padding:16px;background:#f4f5f7;color:#1f2933;font:15px/1.5 -apple-system,Segoe UI,Helvetica,Arial,sans-serif\">\n")
	b.WriteString("<div style=\"max-width:640px;margin:0 auto;background:#ffffff;border:1px solid #d9dde3;border-radius:8px;padding:20px\">\n")
	if m.Subject != "" {
		b.WriteString("<h1 style=\"margin:0 0 12px;font-size:20px\">" + esc(m.Subject) + "</h1>\n")
	}
	if m.Body != "" {
		b.WriteString("<p style=\"margin:0 0 16px;white-space:pre-wrap\">" + esc(m.Body) + "</p>\n")
	}
	for i, it := range m.Items {
		p := it.Piece
		b.WriteString("<div style=\"margin:16px 0;padding-top:12px;border-top:1px solid #e5e8ec\">\n")
		b.WriteString("<h2 style=\"margin:0 0 4px;font-size:16px\">" + esc(p.Title) + "</h2>\n")
		if p.Object != "" {
			b.WriteString("<div style=\"color:#52606d\">" + esc(p.Object) + "</div>\n")
		}
		for _, l := range p.Lines {
			b.WriteString("<p style=\"margin:4px 0\">" + esc(l) + "</p>\n")
		}
		writeBars(&b, p.Bars)
		if id, ok := ids[i]; ok {
			src := "cid:" + id
			if ref == ImageData {
				src = "data:image/png;base64," + base64.StdEncoding.EncodeToString(it.Image)
			}
			b.WriteString("<p style=\"margin:8px 0\"><img src=\"" + esc(src) + "\" alt=\"" + esc(p.Title) + "\" style=\"max-width:100%;height:auto\"></p>\n")
		}
		if it.Note != "" {
			b.WriteString("<p style=\"margin:8px 0;white-space:pre-wrap\">" + esc(it.Note) + "</p>\n")
		}
		b.WriteString("<div style=\"font-size:12px;color:#52606d\">" + esc(capital(fmt.Sprintf(w.takenAt, Stamp(p.At, m.Loc, m.Lang)))))
		if l := m.linkOf(it); l != "" {
			text := esc(fmt.Sprintf(w.seeAtDate, l))
			if links {
				// Opened apart, and told nothing of the page it comes from.
				b.WriteString(" · <a href=\"" + esc(l) + "\" target=\"_blank\" rel=\"noreferrer noopener\" style=\"color:#1f5fbf\">" + text + "</a>")
			} else {
				b.WriteString(" · <span style=\"color:#1f5fbf\">" + text + "</span>")
			}
		}
		b.WriteString("</div>\n</div>\n")
	}
	foot := w.sentFrom + " " + w.noKafka
	if m.Author != "" {
		foot = capital(fmt.Sprintf(w.preparedBy, m.Author)) + ". " + foot
	}
	b.WriteString("<p style=\"margin:16px 0 0;font-size:12px;color:#52606d\">" + esc(foot) + "</p>\n</div>\n</body></html>\n")
	return b.String()
}

// writeBars draws the bars of a photo: each is a share of the widest, as a width in percent (an integer, never a text of the screen).
func writeBars(b *strings.Builder, bars []Bar) {
	max := 0.0
	for _, x := range bars {
		max = math.Max(max, x.Value)
	}
	for _, x := range bars {
		pct := 0
		if max > 0 {
			pct = int(math.Round(x.Value / max * 100))
		}
		fmt.Fprintf(b, "<div style=\"margin:6px 0\"><div style=\"font-size:13px\">%s <span style=\"color:#52606d\">%s</span></div>"+
			"<div style=\"background:#e5e8ec;border-radius:3px\"><div style=\"width:%d%%;min-width:2px;height:8px;background:#3b6fb6;border-radius:3px\"></div></div></div>\n",
			html.EscapeString(x.Label), html.EscapeString(x.Text), pct)
	}
}

func langOf(l string) string {
	if _, ok := wordsets[l]; ok {
		return l
	}
	return "en"
}
