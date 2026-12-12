//go:build bench

package recette

import (
	"context"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// The v33, lot F3a, step 0c: fact 8 again, without the artifact of step 0a (there, the transaction was left open longer than the
// 40 s default of franz-go and Kafka had aborted it). Here the timeout is 5 minutes, the transaction is opened just before the
// demotion of its coordinator, committed 10 s after; a witness does the same without any demotion; a new transaction follows.
// Same bench as TestF3aFactsDemotion (kc-f3a-*, ports 29601 to 29603). An experiment: it logs "fact8:" lines, fails only when the
// bench does not come up.
func TestF3aFactsTxn(t *testing.T) {
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	f3aSetup(t)
	for id := 1; id <= 3; id++ {
		f3aRun(t, id, image, false)
	}
	_, adm := f3aClients(t)
	f3aWaitBrokers(t, adm, 3)
	t.Logf("fact8: image %s, 3 brokers up", image)
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	for _, name := range []string{"f3a-txn-w", "f3a-txn-d"} {
		if _, err := adm.CreateTopic(ctx, 1, 3, map[string]*string{"min.insync.replicas": ptr("2")}, name); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
	}
	if !f3aWhole(t, adm, 2*time.Minute, "f3a-txn-w", "f3a-txn-d") {
		t.Fatalf("the topics are not whole")
	}
	newTx := func(id, topic string) *kgo.Client {
		c, err := kgo.NewClient(kgo.SeedBrokers("localhost:29601", "localhost:29602", "localhost:29603"), kgo.TransactionalID(id),
			kgo.DefaultProduceTopic(topic), kgo.TransactionTimeout(5*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Close)
		return c
	}
	open := func(c *kgo.Client, what string) {
		if err := c.BeginTransaction(); err != nil {
			t.Fatalf("%s begin: %v", what, err)
		}
		if err := c.ProduceSync(ctx, &kgo.Record{Value: []byte("one")}, &kgo.Record{Value: []byte("two")}).FirstErr(); err != nil {
			t.Fatalf("%s produce: %v", what, err)
		}
	}
	commit := func(c *kgo.Client, what string) {
		t0 := time.Now()
		err := c.EndTransaction(ctx, kgo.TryCommit)
		t.Logf("fact8: %s: commit after 10 s: error %v (%v)", what, err, time.Since(t0).Round(time.Millisecond))
	}
	after := func(c *kgo.Client, what string) {
		err := c.BeginTransaction()
		if err == nil {
			err = c.ProduceSync(ctx, &kgo.Record{Value: []byte("three")}).FirstErr()
		}
		if err == nil {
			err = c.EndTransaction(ctx, kgo.TryCommit)
		}
		t.Logf("fact8: %s: a new transaction after: error %v", what, err)
	}

	// Witness: same steps, no demotion.
	w := newTx("f3a-tx-w", "f3a-txn-w")
	open(w, "witness")
	time.Sleep(10 * time.Second)
	commit(w, "witness (no demotion)")
	after(w, "witness")

	// Test: opened just before the demotion of its coordinator.
	d := newTx("f3a-tx-d", "f3a-txn-d")
	tx := adm.FindTxnCoordinators(ctx, "f3a-tx-d")["f3a-tx-d"].NodeID
	t.Logf("fact8: the coordinator of the transaction is broker %d", tx)
	open(d, "demoted")
	internal := []string{"__consumer_offsets", "__transaction_state", "f3a-txn-d"}
	ibefore := f3aRead(t, adm, internal...)
	ireq, ielect, inre, ineo, ileft := f3aDemote(ibefore, map[int32]bool{tx: true})
	t.Logf("fact8: plan: %d reordered, %d election only, %d left", inre, ineo, ileft)
	t.Logf("fact8: reorder: %s", f3aAlter(t, adm, ireq))
	t.Logf("fact8: election: %s", f3aElect(t, adm, ielect))
	time.Sleep(10 * time.Second)
	il, _ := f3aCounts(f3aRead(t, adm, internal...))
	t.Logf("fact8: 10 s after: internal leaders %v (broker %d leads %d)", il, tx, il[tx])
	commit(d, "demoted coordinator")
	after(d, "demoted")
}
