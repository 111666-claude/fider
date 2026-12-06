// Package clock centralizes access to the current time so background jobs and their
// tests share one clock. Production uses the real wall clock; tests freeze it via
// Freeze to make time-dependent scheduling deterministic.
package clock

import "time"

var nowFunc = time.Now

// Now returns the current time.
func Now() time.Time {
	return nowFunc()
}

// Freeze pins Now() to the given time. The returned function restores the real clock;
// callers typically defer it. Only intended for tests.
func Freeze(at time.Time) func() {
	previous := nowFunc
	nowFunc = func() time.Time { return at }
	return func() { nowFunc = previous }
}
