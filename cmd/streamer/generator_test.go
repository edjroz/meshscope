package main

import (
	"reflect"
	"testing"
)

// TestGeneratorDeterministicForSeed asserts that two generators
// constructed with the same seed produce the same sequence of values
// for the same collection — important so reruns of a streamer with
// --seed N produce identical traffic and integration tests can pin
// expected outputs.
func TestGeneratorDeterministicForSeed(t *testing.T) {
	g1 := newGenerator(42)
	g2 := newGenerator(42)
	for i := 0; i < 5; i++ {
		a := g1.next("User")
		b := g2.next("User")
		if !reflect.DeepEqual(a, b) {
			t.Errorf("step %d: generators diverged: %#v vs %#v", i, a, b)
		}
	}
}

func TestGeneratorProducesFieldsPerCollection(t *testing.T) {
	g := newGenerator(1)
	cases := []struct {
		collection string
		want       []string
	}{
		{"User", []string{"name", "email", "age"}},
		{"Post", []string{"title", "body", "authorID", "createdAt"}},
		{"Sensor", []string{"deviceID", "reading", "ts"}},
		{"Event", []string{"kind", "payload", "source", "ts"}},
	}
	for _, c := range cases {
		t.Run(c.collection, func(t *testing.T) {
			doc := g.next(c.collection)
			if doc == nil {
				t.Fatalf("next(%q) returned nil", c.collection)
			}
			for _, k := range c.want {
				if _, ok := doc[k]; !ok {
					t.Errorf("doc[%q] missing field %q (got keys: %v)", c.collection, k, mapKeys(doc))
				}
			}
		})
	}
}

func TestGeneratorUnknownCollectionReturnsNil(t *testing.T) {
	g := newGenerator(1)
	if doc := g.next("DoesNotExist"); doc != nil {
		t.Errorf("unknown collection should return nil; got %#v", doc)
	}
}

func mapKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
