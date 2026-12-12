package assistant

import (
	"fmt"

	"koncierge/internal/diag"
)

// readingHeadline is the first words of the diagnosis of a problem reading_incomplete: what the reading lacks against
// what another broker still holds, or the doubt when none could say.
func readingHeadline(iss diag.Issue, fr bool) string {
	r := iss.Reading
	if r == nil {
		r = &diag.ReadingInfo{}
	}
	if fr {
		lack := ""
		switch {
		case r.Topics > 0:
			lack = fmt.Sprintf(" : il manque %s %s de %s %s", frInt(r.Partitions), frPlural(r.Partitions, "partition", "partitions"), frInt(r.Topics), frPlural(r.Topics, "topic", "topics"))
		case r.Partitions > 0:
			lack = fmt.Sprintf(" : il manque %s %s", frInt(r.Partitions), frPlural(r.Partitions, "partition", "partitions"))
		}
		who := ", et aucun autre broker n’a pu dire ce que le cluster contient"
		if r.Broker != nil {
			who = fmt.Sprintf(", que le broker %d connaît encore", *r.Broker)
		}
		if lack == "" {
			return "La lecture du cluster n’a pu être confirmée par aucun autre broker. Les actions calculées sur tout le cluster sont refusées."
		}
		return "La lecture du cluster est incomplète" + lack + who + ". Les actions calculées sur tout le cluster sont refusées."
	}
	lack := ""
	switch {
	case r.Topics > 0:
		lack = fmt.Sprintf(": it lacks %d %s of %d %s", r.Partitions, plural(r.Partitions, "partition", "partitions"), r.Topics, plural(r.Topics, "topic", "topics"))
	case r.Partitions > 0:
		lack = fmt.Sprintf(": it lacks %d %s", r.Partitions, plural(r.Partitions, "partition", "partitions"))
	}
	who := ", and no other broker could say what the cluster holds"
	if r.Broker != nil {
		who = fmt.Sprintf(", which broker %d still holds", *r.Broker)
	}
	if lack == "" {
		return "No other broker could confirm the reading of the cluster. The actions computed on the whole cluster are refused."
	}
	return "The reading of the cluster is incomplete" + lack + who + ". The actions computed on the whole cluster are refused."
}

// readingFacts are the figures of a problem reading_incomplete: what the reading lacks and the broker that knows it.
func (d *diagnosing) readingFacts(iss diag.Issue, home string) {
	r := iss.Reading
	if r == nil {
		return
	}
	if r.Topics > 0 {
		d.fact("Topics lacking", d.num(int64(r.Topics)), "")
	}
	if r.Partitions > 0 {
		d.fact("Partitions lacking", d.num(int64(r.Partitions)), "")
	}
	if r.Broker != nil {
		d.fact("Broker that holds them", fmt.Sprintf("%d", *r.Broker), fmt.Sprintf("%s/b/%d", home, *r.Broker))
	}
}
