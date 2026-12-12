package moves

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

func TestCodedKeepsTheCodeAndTheTextOfTheBroker(t *testing.T) {
	text := "The replication factor is changed from 3 to 2"
	for name, c := range map[string]struct {
		err  error
		want string
	}{
		"with a text":    {kafkaclient.NewRefusal(38, &text), "kafka:INVALID_REPLICATION_FACTOR: " + text},
		"without a text": {kafkaclient.NewRefusal(85, nil), "kafka:NO_REASSIGNMENT_IN_PROGRESS"},
		"wrapped":        {fmt.Errorf("lot: %w", kafkaclient.NewRefusal(85, nil)), "kafka:NO_REASSIGNMENT_IN_PROGRESS"},
		"not a refusal":  {errors.New("controller unreachable"), "controller unreachable"},
	} {
		if got := Coded(c.err); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestTheRefusalsOfALotAreGroupedByCodeAndText(t *testing.T) {
	a, b := "a", "b"
	var list []LotRefusal
	for _, e := range []error{kafkaclient.NewRefusal(38, &a), kafkaclient.NewRefusal(38, &a), kafkaclient.NewRefusal(38, &b), errors.New("x"), kafkaclient.NewRefusal(85, nil)} {
		list = tally(list, e)
	}
	if len(list) != 3 || list[0].N != 2 || list[1].N != 1 || list[2].Code != "NO_REASSIGNMENT_IN_PROGRESS" {
		t.Errorf("%+v", list)
	}
}

// refusing answers each move of a lot with the refusal of Kafka.
type refusing struct{ source.Source }

func (f refusing) ReplicasMove(ctx context.Context, moves []source.Move) (map[source.PartitionRef]error, error) {
	text := "Replica assignment is invalid"
	out := map[source.PartitionRef]error{}
	for _, m := range moves {
		out[m.PartitionRef] = kafkaclient.NewRefusal(39, &text)
	}
	return out, nil
}

func TestAMoveKeepsTheCodeOfTheRefusalAndTheTextOfTheBroker(t *testing.T) {
	k := newRig(t, sim.TopicSpec{Name: "t", Partitions: 2, RF: 3, RateMsgsPerSec: 1, MsgBytes: 1})
	k.r.src = refusing{k.c}
	j := k.run(k.start(k.items("t")))
	failed, err := k.st.MoveItems(k.ctx, j.ID, store.ItemFailed, 10, 0)
	if err != nil || len(failed) != 2 || failed[0].Error != "kafka:INVALID_REPLICA_ASSIGNMENT: Replica assignment is invalid" {
		t.Errorf("%+v %v", failed, err)
	}
}

func TestReasonSubjectKeepsTheCodeOnly(t *testing.T) {
	for in, want := range map[string]string{
		"kafka:INVALID_REPLICA_ASSIGNMENT: Unable to revert": "kafka:INVALID_REPLICA_ASSIGNMENT",
		"kafka:REQUEST_TIMED_OUT":                            "kafka:REQUEST_TIMED_OUT",
		"INVALID_REPLICA_ASSIGNMENT: older row":              "kafka:INVALID_REPLICA_ASSIGNMENT",
		"broker_lost:3":                                      "broker_lost:3",
		"operator":                                           "operator",
		"cluster_changed":                                    "cluster_changed",
	} {
		if got := ReasonSubject(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
