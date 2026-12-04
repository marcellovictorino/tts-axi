package guard

import "time"

// A _test.go file in package guard (not guard_test) is compiled only into
// this package's tests, so the external tests can reach the warm-up mode
// without it joining the package's API.

// NewWarmingWatcher is a Watcher as RunAfterWarmup starts it before its warm
// channel closes.
func NewWarmingWatcher(lim Limits, base Sample, at time.Time) *Watcher {
	w := NewWatcher(lim, base, at)
	w.warming = true
	return w
}

// WithTicks is lim with readings taken on ticks instead of every Interval.
func WithTicks(lim Limits, ticks <-chan time.Time) Limits {
	lim.ticks = ticks
	return lim
}
