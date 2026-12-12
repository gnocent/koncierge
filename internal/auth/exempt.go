package auth

import (
	"strings"

	"koncierge/internal/config"
)

// SetMasking tells the service who is exempted from the masking of messages:
// the accounts it names are exempted whatever the source, the members of its
// groups only in a directory account (the groups are compared as those of
// access, and read again with the roles). Mode none exempts nobody. It may be
// called while the server runs: the accounts it names are read at each request.
// The groups of a directory account are read again at its next check of the
// directory (see RecheckAll).
func (s *Service) SetMasking(m config.Masking) {
	e := m.Exempt
	s.exempt.Store(&e)
}

// exemptNow is the exemption in force.
func (s *Service) exemptNow() config.MaskExempt {
	if e := s.exempt.Load(); e != nil {
		return *e
	}
	return config.MaskExempt{}
}

// namedExempt says whether masking.exempt.users names the account (the match
// ignores the case, like the lookup of an account does).
func (s *Service) namedExempt(name string) bool {
	for _, n := range s.exemptNow().Users {
		if strings.EqualFold(n, name) {
			return true
		}
	}
	return false
}

// RecheckAll has the directory asked again about every directory account at its
// next request, instead of after directoryRecheck: what an account reads in the
// clear because of a group (masking.exempt.groups) is stored with it, and is
// worked out again only at a check. The check is the usual one: one request per
// account asks, the others go on with what is stored, and a directory that does
// not answer changes nothing.
func (s *Service) RecheckAll() {
	s.dueMu.Lock()
	defer s.dueMu.Unlock()
	clear(s.due)
}

// DirectoryGrace is how long what the directory last said of an account stands when it does not answer.
const DirectoryGrace = directoryGrace
