package history

import (
	"sync"
	"time"
)

type Event struct {
	Time             time.Time
	Kind, Peer, Name string
	Bytes            int64
}
type Ring struct {
	mu          sync.Mutex
	entries     [25]Event
	next, count int
}

func (r *Ring) Add(e Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e.Time = time.Now().UTC()
	r.entries[r.next] = e
	r.next = (r.next + 1) % len(r.entries)
	r.count = min(r.count+1, len(r.entries))
}
func (r *Ring) Recent() []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Event, r.count)
	for i := range out {
		out[i] = r.entries[(r.next-1-i+len(r.entries))%len(r.entries)]
	}
	return out
}
