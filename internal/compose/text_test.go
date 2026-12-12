package compose

import (
	"strings"
	"testing"
	"time"
)

var utc1 = time.FixedZone("", 3600)

func sampleMessage() Message {
	at := time.Date(2026, 11, 30, 9, 14, 0, 0, utc1).UnixMilli()
	return Message{
		Lang: "fr", Subject: "Retard de billing-sink depuis 2 h 14", Body: "La partition 7 de orders n'avance plus.", Author: "a.martin",
		Loc: utc1, BaseURL: "https://k.exemple.local/",
		Items: []Item{{
			Piece: Piece{Kind: KindGroup, Clusters: []string{"kafka-prod-par1"}, Object: "billing-sink", At: at, Title: "Retard par partition",
				Lines: []string{"1 284 000 messages attendent."}, Bars: []Bar{{Label: "partition 7", Value: 1281400, Text: "1 281 400"}, {Label: "partition 2", Value: 1600, Text: "1 600"}},
				Link: "/c/kafka-prod-par1/groups/billing-sink?at=1"},
			Note: "Coïncide avec le redémarrage de b-3.",
		}},
	}
}

func TestTextFrenchHasItsWordsDateOffsetAndMentions(t *testing.T) {
	got := RenderText(sampleMessage())
	for _, want := range []string{
		"Retard de billing-sink depuis 2 h 14\n\n", "partition 7 : 1 281 400", "Relevé du 30/11/2026 à 09:14 (UTC+1)",
		"Voir à cette date : https://k.exemple.local/c/kafka-prod-par1/groups/billing-sink?at=1",
		"Préparé par a.martin. Envoyé depuis Koncierge. Aucune donnée de message Kafka jointe.", "Coïncide avec le redémarrage de b-3.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestTextEnglishHasItsWords(t *testing.T) {
	m := sampleMessage()
	m.Lang = "en"
	got := RenderText(m)
	for _, want := range []string{"Taken on 2026-11-30 09:14 (UTC+1)", "See at this date: https://k.exemple.local/c/", "Prepared by a.martin. Sent from Koncierge. No Kafka message data attached."} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	m.Lang = "de" // an unknown language reads as English
	if RenderText(m) != got {
		t.Error("an unknown language is not English")
	}
}

func TestTextStampOffsets(t *testing.T) {
	ms := time.Date(2026, 11, 30, 8, 14, 0, 0, time.UTC).UnixMilli()
	for _, c := range []struct {
		loc  *time.Location
		want string
	}{
		{time.UTC, "2026-11-30 08:14 (UTC)"},
		{time.FixedZone("", 3600), "2026-11-30 09:14 (UTC+1)"},
		{time.FixedZone("", 5*3600+1800), "2026-11-30 13:44 (UTC+5:30)"},
		{time.FixedZone("", -3*3600), "2026-11-30 05:14 (UTC-3)"},
		{nil, "2026-11-30 08:14 (UTC)"},
	} {
		if got := Stamp(ms, c.loc, "en"); got != c.want {
			t.Errorf("%v: got %q, want %q", c.loc, got, c.want)
		}
	}
}

func TestTextNoLinkWithoutAPublicAddressOrWithAnOtherScheme(t *testing.T) {
	for _, base := range []string{"", "javascript:alert(1)", "ftp://x"} {
		m := sampleMessage()
		m.BaseURL = base
		if got := RenderText(m); strings.Contains(got, "Voir à cette date") {
			t.Errorf("base %q gives a link:\n%s", base, got)
		}
	}
}

func TestTextCleansWhatTheAuthorWrote(t *testing.T) {
	m := sampleMessage()
	m.Subject = "a\r\nBcc: x"
	m.Body = "ligne‮retournée\x00fin"
	got := RenderText(m)
	if strings.ContainsAny(got, "\u202e\x00\r") || !strings.Contains(got, "a  Bcc: x") {
		t.Errorf("not cleaned: %q", got)
	}
}

func TestTextEventsAndConfigPhotosShowTheirLinesInBothLanguages(t *testing.T) {
	for _, lang := range []string{"fr", "en"} {
		m := sampleMessage()
		m.Lang = lang
		m.Items = []Item{
			{Piece: Piece{Kind: KindEvents, Clusters: []string{"prod"}, At: 1764489420000, Title: "Events", Lines: []string{"08:50 Broker restarted b-3"}}},
			{Piece: Piece{Kind: KindConfig, Clusters: []string{"prod"}, At: 1764489420000, Title: "Configurations changed", Lines: []string{"08:55 Topic config changed orders"}}},
		}
		got := RenderText(m)
		for _, want := range []string{"Events", "08:50 Broker restarted b-3", "Configurations changed", "08:55 Topic config changed orders"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: missing %q in:\n%s", lang, want, got)
			}
		}
	}
}
