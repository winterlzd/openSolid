package cad

import (
	"sync/atomic"
	"time"
)

// Rigid subassembly snapshots use the persisted UTC creation instant to
// recognize the source after save, reopen and refresh. Two new documents
// can be created in the same system clock tick, especially on Windows.
// Break ties in the existing nanosecond field without changing old files.
type creationClock struct{ last atomic.Int64 }

var documentClock creationClock

func (c *creationClock) next(now time.Time) time.Time {
	nanos := now.UnixNano()
	for {
		prev := c.last.Load()
		candidate := max(nanos, prev+1)
		if c.last.CompareAndSwap(prev, candidate) {
			return time.Unix(0, candidate).UTC()
		}
	}
}
