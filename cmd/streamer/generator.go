package main

import (
	"fmt"
	"math/rand/v2"
	"time"
)

// generator produces deterministic random documents for the demo
// collections. Same seed in, same sequence out — useful so the visual
// progress-bar demo looks identical between runs and integration
// tests can pin expected merge volumes.
//
// rand/v2's PCG is small, fast, and explicitly seeded; no global rand.
type generator struct {
	r   *rand.Rand
	seq uint64 // monotonic, baked into one field per doc to defeat content-addressed dedup
}

var firstNames = []string{"Alice", "Bob", "Carol", "Dave", "Eve", "Frank", "Gwen", "Henry"}
var lastNames = []string{"Adams", "Baker", "Clark", "Davis", "Evans", "Ford", "Green"}
var postSubjects = []string{"the rig", "a defradb worker", "a topology bug", "the seed peer", "an unread merge"}
var postBodies = []string{
	"lorem ipsum dolor sit amet",
	"consectetur adipiscing elit",
	"sed do eiusmod tempor incididunt",
	"ut labore et dolore magna aliqua",
}
var eventKinds = []string{"click", "view", "purchase", "login", "logout", "error"}
var eventSources = []string{"web", "mobile", "api", "cron"}

func newGenerator(seed uint64) *generator {
	return &generator{r: rand.New(rand.NewPCG(seed, seed^0xdeadbeef))}
}

// next returns one random document for the given collection name, or
// nil if the collection is not in the pre-baked schema set.
//
// Each doc bakes the generator's monotonic seq into one identifying
// field so the content-addressed _docID stays unique across the full
// run. Without this, the small string pool (8 names × 7 surnames × 70
// ages ≈ 3,920 unique User combos) saturates within minutes and every
// further write collides with an existing _docID, becoming a silent
// no-op as far as defradb's merge events are concerned. The seq is
// still deterministic for a given --seed (incremented purely from
// next() call order), so re-runs produce identical sequences.
func (g *generator) next(collection string) map[string]any {
	g.seq++
	switch collection {
	case "User":
		fn := firstNames[g.r.IntN(len(firstNames))]
		ln := lastNames[g.r.IntN(len(lastNames))]
		return map[string]any{
			"name":  fn + " " + ln,
			"email": fmt.Sprintf("%s.%s.%d@example.test", fn, ln, g.seq),
			"age":   18 + g.r.IntN(70),
		}
	case "Post":
		return map[string]any{
			"title":     fmt.Sprintf("About %s #%d", postSubjects[g.r.IntN(len(postSubjects))], g.seq),
			"body":      postBodies[g.r.IntN(len(postBodies))],
			"authorID":  fmt.Sprintf("user-%d", g.r.IntN(1000)),
			"createdAt": fakeTime(g.r).Format(time.RFC3339),
		}
	case "Sensor":
		return map[string]any{
			"deviceID": fmt.Sprintf("device-%03d-%d", g.r.IntN(64), g.seq),
			"reading":  g.r.Float64() * 100,
			"ts":       fakeTime(g.r).Format(time.RFC3339),
		}
	case "Event":
		return map[string]any{
			"kind":    eventKinds[g.r.IntN(len(eventKinds))],
			"payload": fmt.Sprintf("seq=%d val=%d", g.seq, g.r.IntN(1000)),
			"source":  eventSources[g.r.IntN(len(eventSources))],
			"ts":      fakeTime(g.r).Format(time.RFC3339),
		}
	default:
		return nil
	}
}

// fakeTime produces a timestamp that lives within the last day, so
// reading the data back via GraphQL looks plausibly real instead of
// always-now. Deterministic given the same rand state.
func fakeTime(r *rand.Rand) time.Time {
	// 2026-06-10 used as a deterministic epoch reference instead of
	// time.Now() so generator output stays seed-bound.
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	return base.Add(time.Duration(r.IntN(86400)) * time.Second)
}
