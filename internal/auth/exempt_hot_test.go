package auth

import (
	"strings"
	"sync"
	"testing"

	"koncierge/internal/auth/ldaptest"
)

// The exemption from the masking is replaced while the server runs (SetMasking). An account that a
// change names, or no longer names, is read from it at its next request; a group is read again at the
// next check of the directory, which RecheckAll brings forward.

func TestAnExemptionChangedWhileTheServerRunsIsInForceAtTheNextRequest(t *testing.T) {
	r := newRecheckRig(t, nil)
	r.svc.SetMasking(exempt(nil, "ALICE"))
	aliceInReaders(r)
	r.login("alice", "alice", ldaptest.AlicePassword)
	if !r.unmasked("alice") {
		t.Fatal("alice, named, is masked")
	}
	// Taken off the list: masked at the very next request, no check of the directory in between.
	r.svc.SetMasking(exempt(nil))
	if r.unmasked("alice") {
		t.Error("alice, no longer named, is still unmasked")
	}
	r.svc.SetMasking(exempt(nil, "alice"))
	if !r.unmasked("alice") {
		t.Error("alice, named again, is masked")
	}
}

// A group taken out of masking.exempt.groups stops exempting its members at the next check of the
// directory: five minutes at the latest, and at the next request of each account once RecheckAll is
// called, which a change of the masking does.
func TestAnExemptGroupTakenOffStopsExemptingAtTheNextCheckOfTheDirectory(t *testing.T) {
	r := newRecheckRig(t, nil)
	r.svc.SetMasking(exempt([]string{ldaptest.ReaderGroupDN}))
	aliceInReaders(r)
	r.login("alice", "alice", ldaptest.AlicePassword)
	if !r.unmasked("alice") {
		t.Fatal("alice, in the group, is masked")
	}

	r.svc.SetMasking(exempt(nil))
	if !r.unmasked("alice") {
		t.Fatal("the stored exemption of alice went with no check of the directory: the test expects it to wait")
	}
	r.svc.RecheckAll()
	if r.unmasked("alice") {
		t.Error("alice is still unmasked after the directory was asked again")
	}

	// The other way: a group put in is read at the check too.
	r.svc.SetMasking(exempt([]string{ldaptest.ReaderGroupDN}))
	if r.unmasked("alice") {
		t.Fatal("alice is exempted before a check")
	}
	r.svc.RecheckAll()
	if !r.unmasked("alice") {
		t.Error("alice, in the group put in, is still masked after the directory was asked again")
	}
	if u, err := r.viaToken(r.svc, "alice"); err != nil || !u.Unmasked || u.ExemptBy != "group" || !strings.Contains(u.Name, "alice") {
		t.Errorf("by token: %+v %v", u, err)
	}
}

// Requests read the exemption while it is replaced: under -race.
func TestTheExemptionIsReplacedWhileRequestsReadIt(t *testing.T) {
	r := newRecheckRig(t, nil)
	r.svc.SetMasking(exempt(nil, "carol"))
	r.login("carol", "carol", ldaptest.CarolPassword)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if _, err := r.viaToken(r.svc, "carol"); err != nil {
					t.Error(err)
					return
				}
				r.svc.namedExempt("carol")
			}
		}()
	}
	for i := range 200 {
		if i%2 == 0 {
			r.svc.SetMasking(exempt([]string{ldaptest.ReaderGroupDN}, "carol"))
		} else {
			r.svc.SetMasking(exempt(nil))
		}
		r.svc.RecheckAll()
	}
	close(stop)
	wg.Wait()
}
