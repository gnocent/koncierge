package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"

	"koncierge/internal/chronicle"
	"koncierge/internal/diag"
	"koncierge/internal/operations"
	"koncierge/internal/store"
)

// chronicleOthersSource is what the chronicle reads besides the events (store.Store).
type chronicleOthersSource interface {
	EpisodesBetween(ctx context.Context, clusters []string, from, to int64) ([]store.Episode, error)
	Operations(ctx context.Context, cluster string, from, to int64) ([]store.Operation, error)
	MoveJobsNear(ctx context.Context, cluster string, from, to int64) ([]store.MoveJob, error)
	Annotations(ctx context.Context, cluster string, from, to int64) ([]store.Annotation, error)
}

// ChronicleOthers are the alert episodes, operations, jobs and annotations around an object. Episodes and jobs are kept only
// for the object and its neighbours; operations are windows on the cluster and all of them are kept.
type ChronicleOthers struct {
	Episodes    []store.Episode
	Operations  []store.Operation
	Jobs        []store.MoveJob
	Annotations []store.Annotation
	// Partial: the cluster was read up to its bound (500 episodes, 200 jobs), so what concerns the object may be beyond it.
	Partial bool
}

// readChronicleOthers reads them for [from, to]. Annotations: those of the cluster and of the teams given are in both
// readings; those of the object itself (its scope and name) too; those of a neighbour only when near is true (arbitrage 5:
// the neighbours bring the cluster and the team, not their own notes).
func readChronicleOthers(ctx context.Context, src chronicleOthersSource, cluster string, self chronicle.Object, near []chronicle.Near, teams []string, withNear bool, from, to int64) (ChronicleOthers, error) {
	var out ChronicleOthers
	names := map[string]bool{self.Name: true}
	kinded := map[string]bool{self.Kind + "|" + self.Name: true}
	for _, n := range near {
		if n.Kind != kindACL { // the name of an ACL is that of a resource: a topic or a group may share it
			names[n.Name] = true
			kinded[n.Kind+"|"+n.Name] = true
		}
	}
	eps, err := src.EpisodesBetween(ctx, []string{cluster}, from, to)
	if err != nil {
		return out, err
	}
	out.Partial = len(eps) >= store.EpisodesBetweenMost
	for _, e := range eps {
		if slices.ContainsFunc(episodeObjects(e), func(c episodeObject) bool { return c.kind == "" && names[c.name] || kinded[c.kind+"|"+c.name] }) {
			out.Episodes = append(out.Episodes, e)
		}
	}
	ops, err := src.Operations(ctx, cluster, from, to)
	if err != nil {
		return out, err
	}
	for _, o := range ops { // without the neighbours, an operation is the object's only when it is in its scope (arbitrage 5)
		if withNear || operationConcerns(o, self) {
			out.Operations = append(out.Operations, o)
		}
	}
	jobs, err := src.MoveJobsNear(ctx, cluster, from, to)
	if err != nil {
		return out, err
	}
	out.Partial = out.Partial || len(jobs) >= store.NearJobsMost
	for _, j := range jobs {
		if names[j.Target] || (self.Kind == chronicle.KindBroker && slices.ContainsFunc(j.Brokers, func(b int32) bool { return strconv.Itoa(int(b)) == self.Name })) {
			out.Jobs = append(out.Jobs, j)
		}
	}
	notes, err := src.Annotations(ctx, cluster, from, to)
	if err != nil {
		return out, err
	}
	for _, a := range notes {
		switch {
		case withNear && (a.Scope == "cluster" || a.Scope == "team" && slices.Contains(teams, a.Name)), a.Scope == self.Kind && a.Name == self.Name:
			out.Annotations = append(out.Annotations, a)
		}
	}
	return out, nil
}

// operationConcerns says whether the object is in the scope of an operation: the cluster is in all of them, a broker in those that name it.
func operationConcerns(o store.Operation, self chronicle.Object) bool {
	if self.Kind == chronicle.KindCluster {
		return true
	}
	var sc operations.Scope
	_ = json.Unmarshal(o.Scope, &sc)
	return self.Kind == chronicle.KindBroker && slices.ContainsFunc(sc.Brokers, func(b int32) bool { return strconv.Itoa(int(b)) == self.Name })
}

// episodeObject is a name that an episode is about, with its kind of object ("" when the kind of alert does not say).
type episodeObject struct{ kind, name string }

// episodeObjects are what an episode is about: its items (topics or groups, by diag.ItemsOf) and its subject (a connector, a
// broker or a group, by the kind of alert). A group and a topic of the same name are two objects: the kind decides.
func episodeObjects(e store.Episode) []episodeObject {
	items := map[string]string{diag.ItemsTopics: chronicle.KindTopic, diag.ItemsGroups: chronicle.KindGroup}[diag.ItemsOf(e.Kind)]
	subject := ""
	switch e.Kind {
	case diag.KindConnectorFailed, diag.KindConnectorDLQ, diag.KindConnectTasksUnassigned:
		subject = chronicle.KindConnector
	case diag.KindRackLost, diag.KindMachineLost, diag.KindBrokerLost, diag.KindBrokerFenced, diag.KindBrokerMute, diag.KindExposedBroker, diag.KindExposedMachine, diag.KindExposedRack, diag.KindOutOfISR:
		subject = chronicle.KindBroker
	default:
		if items == chronicle.KindGroup {
			subject = items
		}
	}
	var out []episodeObject
	if e.Subject != "" {
		out = append(out, episodeObject{subject, e.Subject})
	}
	for _, i := range e.Items {
		out = append(out, episodeObject{items, i})
	}
	return out
}
