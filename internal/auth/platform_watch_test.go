package auth

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
)

// An employee who is in none of the groups of the access and who insists (several questions, each of
// several requests, all refused) is answered 429 for herself alone: the people who are legitimate
// are served meanwhile, and so are the other names.
func TestAnEmployeeWhoInsistsIsBrakedAloneNotTheAgent(t *testing.T) {
	r := newPlatformRig(t, nil)
	secret := r.access(PlatformOptions{Groups: []string{ldaptest.ReaderGroupDN}})
	other := r.access(PlatformOptions{Name: "other", Groups: []string{ldaptest.OperatorGroupDN}})

	refused := 0
	var err error
	for i := 0; i < 40; i++ {
		if i%3 == 2 { // the legitimate people keep asking in between
			if _, e := r.resolve(request(secret, "bob")); e != nil {
				t.Fatalf("bob while alice insists (request %d): %v", i, e)
			}
		}
		_, err = r.resolve(request(secret, "alice")) // in the operator group only: not represented here
		if errors.Is(err, ErrThrottled) {
			break
		}
		if !errors.Is(err, ErrPersonRefused) {
			t.Fatalf("alice %d: %v", i, err)
		}
		refused++
	}
	if !errors.Is(err, ErrThrottled) || refused < 5 || refused > 15 {
		t.Fatalf("alice braked after %d refusals: %v", refused, err)
	}
	// Her again, however she writes her name.
	if _, err := r.resolve(request(secret, "ALICE")); !errors.Is(err, ErrThrottled) {
		t.Errorf("ALICE while braked: %v", err)
	}
	// Everybody else goes on: the person who is served, a name that is new (refused, not braked).
	if _, err := r.resolve(request(secret, "bob")); err != nil {
		t.Errorf("bob while alice is braked: %v", err)
	}
	if _, err := r.resolve(request(secret, "stranger")); !errors.Is(err, ErrPersonRefused) {
		t.Errorf("a new name while alice is braked: %v", err)
	}
	// She is represented by the other access, which is not hers to be braked on.
	if _, err := r.resolve(request(other, "alice")); err != nil {
		t.Errorf("alice by another access: %v", err)
	}
	// One person who insists is no enumeration.
	if n := len(r.audited("platform.enumeration")); n != 0 {
		t.Errorf("%d enumeration lines for one person", n)
	}
	// The delay passes: she is refused again, not braked.
	r.clk.Advance(10 * time.Second)
	if _, err := r.resolve(request(secret, "alice")); !errors.Is(err, ErrPersonRefused) {
		t.Errorf("alice after the delay: %v", err)
	}
}

// 40 distinct names tried with one secret: an episode of enumeration starts at the 30th refusal and is
// audited once; for its delay the names that are not yet known as authorized are answered 429, but
// a person served lately is never braked by the refusals of the others; the delay passes.
func TestAnEnumerationBrakesTheNewNamesButNotThePeopleAlreadyServed(t *testing.T) {
	r := newPlatformRig(t, nil)
	secret := r.access(PlatformOptions{Groups: []string{ldaptest.ReaderGroupDN, ldaptest.OperatorGroupDN}})
	other := r.access(PlatformOptions{Name: "other", Groups: []string{ldaptest.ReaderGroupDN, ldaptest.OperatorGroupDN}})
	if _, err := r.resolve(request(secret, "bob")); err != nil { // bob is served: known as authorized
		t.Fatal(err)
	}

	refused := 0
	braked := 0
	for i := 0; i < 40; i++ {
		_, err := r.resolve(request(secret, fmt.Sprintf("probe%d", i)))
		switch {
		case errors.Is(err, ErrPersonRefused):
			refused++
			if braked > 0 {
				t.Fatalf("probe %d refused after the brake", i)
			}
		case errors.Is(err, ErrThrottled):
			braked++
		default:
			t.Fatalf("probe %d: %v", i, err)
		}
	}
	if refused != 30 || braked != 10 {
		t.Fatalf("%d refused then %d braked, wanted 30 then 10", refused, braked)
	}
	lines := r.audited("platform.enumeration")
	if len(lines) != 1 || lines[0].Target != "agent" || lines[0].Actor != "platform" || !strings.Contains(string(lines[0].Details), `"people_refused":30`) {
		t.Fatalf("enumeration lines: %+v", lines)
	}
	// Whoever was served is served, and so is every access that is not the one under attack.
	if _, err := r.resolve(request(secret, "bob")); err != nil {
		t.Errorf("bob during the episode: %v", err)
	}
	if _, err := r.resolve(request(other, "probe0")); !errors.Is(err, ErrPersonRefused) {
		t.Errorf("another access: %v", err)
	}
	// A new name is braked even if the directory knows her (she is not known as authorized yet), and
	// the one who was refused as well; the line is not written again.
	if _, err := r.resolve(request(secret, "alice")); !errors.Is(err, ErrThrottled) {
		t.Errorf("a new legitimate person during the episode: %v", err)
	}
	if _, err := r.resolve(request(secret, "probe3")); !errors.Is(err, ErrThrottled) {
		t.Errorf("an old probe during the episode: %v", err)
	}
	if n := len(r.audited("platform.enumeration")); n != 1 {
		t.Errorf("%d enumeration lines for one episode", n)
	}
	// The delay passes: the people who are new are served again, with no new episode as long as they are served.
	r.clk.Advance(time.Minute + time.Second)
	if _, err := r.resolve(request(secret, "alice")); err != nil {
		t.Errorf("alice after the delay: %v", err)
	}
	if _, err := r.resolve(request(secret, "bob")); err != nil {
		t.Errorf("bob after the delay: %v", err)
	}
	// An attacker who goes on starts the next delay at once (the names are still counted), longer, and the
	// same episode is not audited again.
	if _, err := r.resolve(request(secret, "again")); !errors.Is(err, ErrPersonRefused) {
		t.Fatalf("a new name after the delay: %v", err)
	}
	if _, err := r.resolve(request(secret, "again2")); !errors.Is(err, ErrThrottled) {
		t.Errorf("the second delay: %v", err)
	}
	r.clk.Advance(time.Minute + time.Second)
	if _, err := r.resolve(request(secret, "again2")); !errors.Is(err, ErrThrottled) {
		t.Errorf("the second delay is longer than the first: %v", err)
	}
	r.clk.Advance(time.Minute)
	if _, err := r.resolve(request(secret, "again2")); !errors.Is(err, ErrPersonRefused) {
		t.Errorf("after the second delay: %v", err)
	}
	if n := len(r.audited("platform.enumeration")); n != 1 {
		t.Errorf("%d enumeration lines for one episode", n)
	}
}

// What is counted expires: names refused a long time ago do not make an episode with the new ones, and
// the same episode, once over, can be audited again.
func TestTheRefusalsExpire(t *testing.T) {
	r := newPlatformRig(t, nil)
	secret := r.access(PlatformOptions{Groups: []string{ldaptest.ReaderGroupDN}})
	for i := 0; i < 25; i++ {
		if _, err := r.resolve(request(secret, fmt.Sprintf("old%d", i))); !errors.Is(err, ErrPersonRefused) {
			t.Fatalf("old %d: %v", i, err)
		}
	}
	r.clk.Advance(11 * time.Minute)
	for i := 0; i < 25; i++ { // 50 names in all, but never 30 within ten minutes
		if _, err := r.resolve(request(secret, fmt.Sprintf("new%d", i))); !errors.Is(err, ErrPersonRefused) {
			t.Fatalf("new %d: %v", i, err)
		}
	}
	if n := len(r.audited("platform.enumeration")); n != 0 {
		t.Fatalf("%d enumeration lines for 25 names in ten minutes", n)
	}
	// A person who was braked is not, a while later.
	for i := 0; i < 15; i++ {
		r.resolve(request(secret, "alice"))
	}
	if _, err := r.resolve(request(secret, "alice")); !errors.Is(err, ErrThrottled) {
		t.Fatalf("alice is not braked: %v", err)
	}
	r.clk.Advance(11 * time.Minute)
	if _, err := r.resolve(request(secret, "alice")); !errors.Is(err, ErrPersonRefused) {
		t.Errorf("alice 11 minutes later: %v", err)
	}
	// A first episode, over, then a second one: two lines.
	for i := 0; i < 31; i++ {
		r.resolve(request(secret, fmt.Sprintf("first%d", i)))
	}
	r.clk.Advance(30 * time.Minute)
	for i := 0; i < 31; i++ {
		r.resolve(request(secret, fmt.Sprintf("second%d", i)))
	}
	if n := len(r.audited("platform.enumeration")); n != 2 {
		t.Errorf("%d enumeration lines for two episodes, wanted 2", n)
	}
}
