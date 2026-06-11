package metrics

import (
	"sort"
	"sync"
	"time"

	"github.com/edjroz/defra-control/internal/model"
)

// Key identifies a single per-(endpoint, collection) rate counter.
// The Endpoint is the TUI's EndpointID (e.g. "local" or whatever
// --endpoint NAME=URL the user passed); Collection is the DefraDB
// collection id reported by the event bus.
type Key struct {
	Endpoint   model.EndpointID
	Collection string
}

// Sample is one row of a Registry.Snapshot — the data the Progress
// tab renders per (endpoint, collection).
type Sample struct {
	Key
	PerMinute float64
	Last      time.Time
}

// Registry holds one *Rate per Key, threadsafe. The TUI's event
// listener calls Observe from a goroutine; the View path calls
// Snapshot from the Bubble Tea reducer goroutine.
type Registry struct {
	mu     sync.Mutex
	rates  map[Key]*Rate
	lastAt map[Key]time.Time
}

// NewRegistry returns an empty Registry ready to Observe.
func NewRegistry() *Registry {
	return &Registry{
		rates:  map[Key]*Rate{},
		lastAt: map[Key]time.Time{},
	}
}

// Observe counts one event for the given key at the given instant.
func (r *Registry) Observe(k Key, at time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rate, ok := r.rates[k]
	if !ok {
		rate = &Rate{}
		r.rates[k] = rate
	}
	rate.Record(at)
	if at.After(r.lastAt[k]) {
		r.lastAt[k] = at
	}
}

// Snapshot returns every known Key with its current PerMinute and
// last-seen timestamp, sorted by PerMinute descending and breaking
// ties on (Endpoint, Collection) for deterministic rendering.
func (r *Registry) Snapshot(now time.Time) []Sample {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Sample, 0, len(r.rates))
	for k, rate := range r.rates {
		out = append(out, Sample{
			Key:       k,
			PerMinute: rate.PerMinute(now),
			Last:      r.lastAt[k],
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].PerMinute != out[j].PerMinute {
			return out[i].PerMinute > out[j].PerMinute
		}
		if out[i].Endpoint != out[j].Endpoint {
			return out[i].Endpoint < out[j].Endpoint
		}
		return out[i].Collection < out[j].Collection
	})
	return out
}
