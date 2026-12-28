package fake

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// The fields that the crowd writes its Avro records with.
const (
	crowdID      = `{"name":"id","type":"string"}`
	crowdAt      = `{"name":"at","type":"long"}`
	crowdAddress = `{"type":"record","name":"Address","namespace":"common","fields":[{"name":"street","type":"string"},{"name":"city","type":"string"}]}`
)

// The topics that the subjects of Demo are named after.
var demoTopics = []string{"orders", "payments", "clickstream", "audit-log", "hot-events"}

// Crowd is a registry of n subjects named after the topics of a simulated cluster (<topic>-value, then <topic>-key), with two
// common types that no topic carries and one subject whose topic is absent: two subjects a topic and three more at most. The
// subjects of Demo come first, all of them and unchanged, when the cluster has one of their topics. Four subjects changed
// within the last week, as History dates them.
func Crowd(topics []string, n int) *Registry {
	r := New()
	if slices.ContainsFunc(demoTopics, func(t string) bool { return slices.Contains(topics, t) }) {
		r = Demo()
	}
	r.days = map[string]int{}
	more := func() bool { return len(r.subjects) < n }
	if _, ok := r.subjects["common-money"]; !ok && more() {
		r.Add("common-money", Protobuf, money)
	}
	address := 0
	if more() {
		_, address = r.Add("common-address", Avro, crowdAddress)
	}
	if more() {
		addLegacy(r)
	}

	var free []string
	for _, suffix := range []string{"-value", "-key"} {
		for _, t := range slices.Sorted(slices.Values(topics)) {
			if _, ok := r.subjects[t+suffix]; !ok {
				free = append(free, t+suffix)
			}
		}
	}
	// The subjects that have a past of their own take the first names.
	cases := []func(string){r.crowdBroken, r.crowdWide, r.crowdGrown, r.crowdShrunk, r.crowdLong}
	for i, subject := range free {
		if !more() {
			break
		}
		switch {
		case i < len(cases):
			cases[i](subject)
		case strings.HasSuffix(subject, "-key"):
			r.Add(subject, Avro, avroString)
		case i%5 == 0 && address > 0:
			r.Add(subject, Avro, crowdRecord(subject, crowdID, `{"name":"address","type":"common.Address"}`), Ref{Name: "common.Address", Subject: "common-address", Version: address})
		default:
			r.Add(subject, Avro, crowdRecord(subject, crowdID, crowdAt))
		}
		if i >= len(cases) {
			r.days[subject+"/1"] = 20 + (i*37)%500
		}
	}
	return r
}

// crowdRecord is an Avro record named after its subject.
func crowdRecord(subject string, fields ...string) string {
	var name strings.Builder
	name.WriteString("R")
	for _, word := range strings.FieldsFunc(subject, func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsDigit(c) }) {
		name.WriteString(strings.ToUpper(word[:1]) + word[1:])
	}
	return `{"type":"record","name":"` + name.String() + `","namespace":"shop.sim","fields":[` + strings.Join(fields, ",") + `]}`
}

func optional(name string) string {
	return `{"name":"` + name + `","type":["null","string"],"default":null}`
}

// changed registers two versions of a subject, the second one days ago.
func (r *Registry) changed(subject string, days int, older, newer []string) {
	r.Add(subject, Avro, crowdRecord(subject, older...))
	r.Add(subject, Avro, crowdRecord(subject, newer...))
	r.days[subject+"/1"], r.days[subject+"/2"] = 240+10*days, days
}

// A required field added under NONE: the new version does not read what was written with the previous one.
func (r *Registry) crowdBroken(subject string) {
	r.SetLevel(subject, "NONE")
	r.days["level:"+subject] = 200
	r.changed(subject, 1, []string{crowdID, crowdAt}, []string{crowdID, crowdAt, `{"name":"region","type":"string"}`})
}

// Sixty fields, the last one added.
func (r *Registry) crowdWide(subject string) {
	fields := []string{crowdID}
	for i := 2; i <= 60; i++ {
		fields = append(fields, optional(fmt.Sprintf("attribute_%02d", i)))
	}
	r.changed(subject, 2, fields[:59], fields)
}

func (r *Registry) crowdGrown(subject string) {
	r.changed(subject, 3, []string{crowdID, crowdAt}, []string{crowdID, crowdAt, optional("channel")})
}

func (r *Registry) crowdShrunk(subject string) {
	r.changed(subject, 5, []string{crowdID, crowdAt, optional("comment")}, []string{crowdID, crowdAt})
}

// Thirty versions, one optional field more at each, over a year.
func (r *Registry) crowdLong(subject string) {
	fields := []string{crowdID}
	for v := 1; v <= 30; v++ {
		if v > 1 {
			fields = append(fields, optional(fmt.Sprintf("step_%02d", v)))
		}
		r.Add(subject, Avro, crowdRecord(subject, fields...))
		r.days[fmt.Sprintf("%s/%d", subject, v)] = 400 - 12*(v-1)
	}
}
