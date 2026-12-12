package api

import "net/http"

// CodeMaskingUnavailable is the code of the answer of the routes that read, tail, export or write
// messages, and of the actions, while the masking rules are not in force.
const CodeMaskingUnavailable = "masking_unavailable"

// SetMaskingClosed says that the masking rules are not in force and the messages are closed: the
// database owns the section masking and the start did not load it (see config.SettingsOrigin). Called
// once at the start.
func (s *Server) SetMaskingClosed(closed bool) {
	s.settings.mu.Lock()
	defer s.settings.mu.Unlock()
	s.settings.maskingClosed = closed
}

// MaskingClosed says whether the messages and the actions are closed for want of the masking rules.
func (s *Server) MaskingClosed() bool {
	s.settings.mu.RLock()
	defer s.settings.mu.RUnlock()
	return s.settings.maskingClosed
}

// WhenMaskingHolds wraps the handler of a route that shows or writes the contents of the messages, or
// runs an action: while the masking rules are not in force, it answers 503 masking_unavailable, for
// everybody, and says why. Nobody is exempted: without the rules there is no telling what is masked.
func (s *Server) WhenMaskingHolds(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.MaskingClosed() {
			s.Fail(w, r, Error(http.StatusServiceUnavailable, CodeMaskingUnavailable,
				"the masking rules are not in force (the settings of the database are not applied, and the masking is among them): "+
					"reading, tailing, exporting and writing messages, and the actions, are closed until the settings are repaired and the server restarted"))
			return
		}
		h(w, r)
	}
}
