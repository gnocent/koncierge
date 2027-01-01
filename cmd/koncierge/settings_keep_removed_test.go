package main

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"
)

// A start in repair mode does not know the channels of the settings: what waits for a channel it does not have stays in the queue, whatever
// the first rounds of delivery do. (Red when KeepRemoved is not called from main: the first round gives the line up.)
func TestServeDegradedKeepsWhatWaitsForAChannelItDoesNotHave(t *testing.T) {
	addr := freeAddr(t)
	f := newBootFixture(t, func(f bootFixture) string { return preMigrationFile(f, addr) })
	f.saved(t, savedVersion{f.maskingNotLoaded(), true})
	st := f.store(t)
	if err := st.Enqueue(context.Background(), []string{"webhook"}, []byte(`{"cluster":"a","id":"k","kind":"topic_offline","severity":"warn","subject":"orders","phase":"start"}`), time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	st.Close()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, []string{"serve", "-config", f.file}, func(string) string { return "" }, nil, io.Discard, io.Discard)
	}()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			t.Error("serve did not stop")
		}
	}()
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	for deadline := time.Now().Add(60 * time.Second); ; {
		resp, err := client.Get("http://" + addr + "/api/v1/clusters")
		if err == nil {
			resp.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("serve does not answer: %v", err)
		}
		select {
		case c := <-done:
			t.Fatalf("serve ended with code %d", c)
		case <-time.After(50 * time.Millisecond):
		}
	}
	// The first round of delivery runs as the engine starts; the queue is read on the other handle of the database.
	seen := f.store(t)
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if lines, err := seen.ChannelLines(context.Background(), "webhook"); err != nil || len(lines) != 1 {
			t.Fatalf("the line that waits for a channel the repair mode does not have: %d lines, %v", len(lines), err)
		}
	}
}
