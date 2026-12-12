package compose

import (
	"fmt"
	"strings"
)

// RenderText is the text version of the message, which some clients read instead of the sheet and which the author reads again before
// sending. Line breaks are "\n"; the mail layer turns them into those of mail.
func RenderText(m Message) string {
	m = m.cleaned()
	w := wordsOf(m.Lang)
	var b strings.Builder
	if m.Subject != "" {
		b.WriteString(m.Subject + "\n\n")
	}
	if m.Body != "" {
		b.WriteString(m.Body + "\n\n")
	}
	for _, it := range m.Items {
		p := it.Piece
		b.WriteString(p.Title + "\n")
		if p.Object != "" {
			b.WriteString(p.Object + "\n")
		}
		for _, l := range p.Lines {
			b.WriteString(l + "\n")
		}
		for _, bar := range p.Bars {
			fmt.Fprintf(&b, "  %s : %s\n", bar.Label, bar.Text)
		}
		if len(it.Image) > 0 {
			b.WriteString(fmt.Sprintf(w.imageAttached, p.Title) + "\n")
		}
		if it.Note != "" {
			b.WriteString(it.Note + "\n")
		}
		if p.At > 0 {
			b.WriteString(capital(fmt.Sprintf(w.takenAt, Stamp(p.At, m.Loc, m.Lang))) + "\n")
		}
		if l := m.linkOf(it); l != "" {
			b.WriteString(fmt.Sprintf(w.seeAtDate, l) + "\n")
		}
		b.WriteString("\n")
	}
	if m.Author != "" {
		b.WriteString(capital(fmt.Sprintf(w.preparedBy, m.Author)) + ". ")
	}
	b.WriteString(w.sentFrom + " " + w.noKafka + "\n")
	return b.String()
}

// capital puts the first letter in capitals (the words are written in the middle of a sentence in the table).
func capital(s string) string {
	for i, r := range s {
		return strings.ToUpper(string(r)) + s[i+len(string(r)):]
	}
	return s
}
