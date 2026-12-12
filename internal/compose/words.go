package compose

import (
	"fmt"
	"strings"
	"time"
)

// Message is what the text, the sheet and the mail are made of: the words of the author (subject, body, notes), the photos kept in the
// draft (those a reader may not see are left out by the caller), and how to date and link them. Lang is the language of the author,
// kept with the draft: "fr" or "en" (anything else reads as "en"). BaseURL is the public address of Koncierge, empty for no link.
type Message struct {
	Lang    string
	Subject string
	Body    string
	Author  string
	Loc     *time.Location
	BaseURL string
	Items   []Item
}

// Item is a photo of the draft, with the note written under it and its image (a cleaned PNG, nil for none).
type Item struct {
	Piece Piece
	Note  string
	Image []byte
}

// wordset is every fixed word of a sheet, in one language.
type wordset struct {
	preparedBy, noKafka, sentFrom, seeAtDate, takenAt, imageAttached, dateLayout string
}

var wordsets = map[string]wordset{
	"fr": {
		preparedBy: "préparé par %s", noKafka: "Aucune donnée de message Kafka jointe.", sentFrom: "Envoyé depuis Koncierge.",
		seeAtDate: "Voir à cette date : %s", takenAt: "relevé du %s", imageAttached: "Image jointe : %s",
		dateLayout: "02/01/2006 à 15:04",
	},
	"en": {
		preparedBy: "prepared by %s", noKafka: "No Kafka message data attached.", sentFrom: "Sent from Koncierge.",
		seeAtDate: "See at this date: %s", takenAt: "taken on %s", imageAttached: "Image attached: %s",
		dateLayout: "2006-01-02 15:04",
	},
}

func wordsOf(lang string) wordset {
	if w, ok := wordsets[lang]; ok {
		return w
	}
	return wordsets["en"]
}

// Stamp writes a date with its offset from UTC: "30/11/2026 à 09:14 (UTC+1)", "UTC" alone for no offset, "UTC+5:30" for a half hour.
func Stamp(ms int64, loc *time.Location, lang string) string {
	if loc == nil {
		loc = time.UTC
	}
	t := time.UnixMilli(ms).In(loc)
	_, off := t.Zone()
	zone := "UTC"
	if off != 0 {
		sign, a := "+", off
		if off < 0 {
			sign, a = "-", -off
		}
		zone += fmt.Sprintf("%s%d", sign, a/3600)
		if m := a % 3600 / 60; m != 0 {
			zone += fmt.Sprintf(":%02d", m)
		}
	}
	return t.Format(wordsOf(lang).dateLayout) + " (" + zone + ")"
}

// cleaned returns the message with the words of the author cleaned again (a draft comes from a base, not only from Clean).
func (m Message) cleaned() Message {
	m.Subject = Text(m.Subject, false)
	m.Body = Text(m.Body, true)
	m.Author = Text(m.Author, false)
	items := make([]Item, len(m.Items))
	for i, it := range m.Items {
		it.Note = Text(it.Note, true)
		items[i] = it
	}
	m.Items = items
	return m
}

// linkOf is the address of a photo's page, "" when there is no public address (only http and https are taken) or no link.
func (m Message) linkOf(it Item) string {
	b := strings.TrimRight(m.BaseURL, "/")
	if it.Piece.Link == "" || !(strings.HasPrefix(b, "https://") || strings.HasPrefix(b, "http://")) {
		return ""
	}
	return b + it.Piece.Link
}

// imageIDs names the image of each item that has one, in the order of the items: the sheet points at these names with cid:.
func (m Message) imageIDs() map[int]string {
	ids := map[int]string{}
	n := 0
	for i, it := range m.Items {
		if len(it.Image) > 0 {
			n++
			ids[i] = fmt.Sprintf("photo%d@koncierge", n)
		}
	}
	return ids
}
