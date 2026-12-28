package bigdata

import (
	"runtime"
	"runtime/debug"
	"sync"
	"time"
)

// Heap returns the live heap in bytes after a collection.
func Heap() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// Peak runs fn and returns the largest heap growth above the heap before it,
// sampled every few milliseconds while fn runs (the sampler itself allocates
// next to nothing). It is the figure the budget table calls "extra resident
// memory during a sweep". A collection first keeps garbage left over by an
// earlier test out of the baseline.
func Peak(fn func()) (peak uint64) {
	base := Heap()
	// Garbage that has not been collected yet is not growth: collect early while
	// measuring, so the figure follows what stays alive, not the collector's timing.
	defer debug.SetGCPercent(debug.SetGCPercent(5))
	var (
		mu   sync.Mutex
		stop = make(chan struct{})
		done = make(chan struct{})
		high = base
	)
	go func() {
		defer close(done)
		var m runtime.MemStats
		t := time.NewTicker(2 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				runtime.ReadMemStats(&m)
				mu.Lock()
				if m.HeapAlloc > high {
					high = m.HeapAlloc
				}
				mu.Unlock()
			}
		}
	}()
	fn()
	close(stop)
	<-done
	mu.Lock()
	defer mu.Unlock()
	if high < base {
		return 0
	}
	return high - base
}

// Floor is the heap growth below which two peaks count as equal whatever their
// ratio: a few megabytes is the noise of the runtime (and of a loaded machine), not of the data: a leak of 100 000 items is tens of megabytes.
const Floor = 4 << 20

// SameWithin reports whether two peaks differ by at most the fraction tol
// (0.2 is "within 20 %") of the larger one, or both stay below Floor. It is
// the check of the budget line "heap use that grows with the library: none":
// run the same work on 10 000 and on 100 000 items and compare.
func SameWithin(small, large uint64, tol float64) bool {
	if small < Floor && large < Floor {
		return true
	}
	hi, lo := large, small
	if lo > hi {
		hi, lo = lo, hi
	}
	return float64(hi-lo) <= tol*float64(hi)
}
