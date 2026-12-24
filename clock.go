package golt

import (
	"time"

	"github.com/emmansun/golt/internal/modifier"
)

// SetClock replaces the clock the date functions read and returns a function
// that restores the clock that was current before the call:
//
//	restore := golt.SetClock(func() time.Time { return fixed })
//	defer restore()
//
// It makes now and nowEpochMillis repeatable in tests and in replay. The clock
// is read atomically, so a concurrent transform sees either the old clock or
// the new one. A nil clock panics.
func SetClock(clock func() time.Time) func() {
	return modifier.SetClock(clock)
}
