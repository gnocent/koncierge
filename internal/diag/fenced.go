package diag

// broker_fenced is a broker that the metadata no longer lists and that answers when Koncierge reaches it
// directly (source.Fenced): it runs, and the controller has set it aside (a cut between it and the quorum,
// the disk of its metadata, an expired session). It is one problem for each broker, a warning: it leads no
// partition and its replicas are out of the ISR, as for a lost one, and the partitions that the loss of
// the broker explains are explained by it, once (causes). A broker that was stopped is lost, not fenced,
// and one that restarts while isolated does not come back and becomes lost.
//
// In the layout it stays lost (place.lost) next to place.fenced, so that the map, the exposure, the disks
// and the placement read it as a broker out of the cluster: only the kind of its problem changes.

// fencedCause is the cause of a fenced broker: the same partitions as a lost one, a warning, dated from
// the first reading that did not list it.
func fencedCause(in Input, l *layout, id int32) *cause {
	c := &cause{kind: KindBrokerFenced, subject: strconvID(id), severity: Warn, focus: Focus{Machine: l.brokers[id].machine}}
	for _, f := range in.Topology.Fenced {
		if f.ID == id {
			c.since = f.Since
		}
	}
	return c
}
