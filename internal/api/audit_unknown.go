package api

import "context"

// unknownRounds bounds how many pages of changes one call reads to find a page of the ones that no gesture explains.
const unknownRounds = 5

// unexplainedChanges reads the changes that no gesture of Koncierge explains (actor=unknown): the pages of changes are read in turn,
// the ones that carry a gesture dropped, until a page is full. When the rounds run out first, the page says it stopped, with the
// place to go on from, as a search of a text does.
func (s *Server) unexplainedChanges(ctx context.Context, req AuditChangeRequest) (AuditChangePage, error) {
	out := AuditChangePage{Changes: []AuditChange{}}
	limit := req.Limit
	if limit <= 0 {
		limit = 100
	}
	seen := map[string]bool{}
	for round := 0; round < unknownRounds; round++ {
		p, err := s.auditChanges(ctx, req)
		if err != nil {
			return AuditChangePage{}, err
		}
		for _, c := range p.Missing {
			if !seen[c] {
				seen[c] = true
				out.Missing = append(out.Missing, c)
			}
		}
		for _, c := range p.Changes {
			if c.Gesture != 0 || c.Job != 0 {
				continue
			}
			out.Changes = append(out.Changes, c)
			if len(out.Changes) >= limit {
				return out, nil // a full page: the next one goes on after its last change
			}
		}
		if p.Cursor == "" {
			return out, nil // nothing more to read
		}
		if p.Stopped {
			out.Stopped, out.Cursor, out.StopTS = true, p.Cursor, p.StopTS
			return out, nil
		}
		req.After = p.Cursor // a full page of changes, all explained or not: on to the next
		if n := len(p.Changes); n > 0 {
			out.Cursor, out.StopTS = p.Cursor, p.Changes[n-1].Event.TsHi
		}
	}
	// Out of rounds with a page that is not full: it says where it stopped.
	out.Stopped = true
	return out, nil
}
