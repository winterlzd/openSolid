package cad

import (
	"encoding/json"
	"sync"
	"testing"
	"time"
)

func TestDocumentCreationCoarseClock(t *testing.T) {
	var clock creationClock
	tick := time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("local", 8*3600))
	if got := clock.next(tick); got != tick.UTC() {
		t.Fatal("first timestamp not preserved", got)
	}
	// Force a shared tick even on hosts with a high-resolution clock.
	const n = 512
	times := make([]time.Time, n)
	var wg sync.WaitGroup
	for i := range times {
		wg.Go(func() { times[i] = clock.next(tick) })
	}
	wg.Wait()
	raw, err := json.Marshal(times)
	if err != nil {
		t.Fatal(err)
	}
	var stored []time.Time
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	seen := map[time.Time]bool{tick.UTC(): true}
	for _, ts := range stored {
		if seen[ts] || ts.Location() != time.UTC || ts.Sub(tick) > n*time.Nanosecond {
			t.Fatal("ambiguous creation timestamp on disk", ts)
		}
		seen[ts] = true
	}
	if !clock.next(tick.Add(-time.Second)).After(tick.Add(n * time.Nanosecond)) {
		t.Fatal("clock adjustment reused a timestamp")
	}
	if got := clock.next(tick.Add(time.Second)); !got.Equal(tick.Add(time.Second)) {
		t.Fatal("physical clock did not resume", got)
	}
}

func TestDistinctDocumentCreation(t *testing.T) {
	prev := NewDocument().Created
	for range 100 {
		assembly, part := NewAssemblyDoc("").Created, NewDocument().Created
		if !prev.Before(assembly) || !assembly.Before(part) {
			t.Fatalf("duplicate or unordered timestamps %v %v %v", prev, assembly, part)
		}
		prev = part
	}
}
