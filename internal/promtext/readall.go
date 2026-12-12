package promtext

import (
	"context"
	"sync"
)

// DefaultConcurrency is the number of agents read at the same time when the
// caller gives none.
const DefaultConcurrency = 16

// Result is what ReadAll got from one agent.
type Result[S any] struct {
	Sample S
	Err    error
}

// ReadAll reads every endpoint with read, at most concurrency at a time
// (DefaultConcurrency when it is not positive). An agent that fails, or does not
// answer, has its own error and holds up no other: the call lasts as long as the
// slowest endpoint's timeout, no more. The result has an entry for each endpoint;
// K is whatever names an agent to the caller (a broker id, a host name).
func ReadAll[K comparable, S any](ctx context.Context, read func(context.Context, Endpoint) (S, error), endpoints map[K]Endpoint, concurrency int) map[K]Result[S] {
	if concurrency <= 0 {
		concurrency = DefaultConcurrency
	}
	out := make(map[K]Result[S], len(endpoints))
	var mu sync.Mutex
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for id, e := range endpoints {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				mu.Lock()
				out[id] = Result[S]{Err: ctx.Err()}
				mu.Unlock()
				return
			}
			s, err := read(ctx, e)
			mu.Lock()
			out[id] = Result[S]{Sample: s, Err: err}
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}
