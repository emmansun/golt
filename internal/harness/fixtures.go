package harness

import (
	"strconv"
	"sync"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/doc"
)

// InstallFixtureFunctions registers the two functions JOLT's own modifier test
// installs into its static function table before it runs
// modifier/functions/labelsLookupTest.json. Without them the fixture cannot
// produce its expected output at all.
//
// They are not part of JOLT's function set, and a port does not ship them: the
// fixture exists to pin down what a caller's own function can do, so this is
// the caller. Registering them here keeps the corpus whole without teaching the
// library a function nobody else has.
//
// Call it before running the corpus. Registering the same name twice panics, so
// the installation is guarded and happens once per process however many times
// the corpus is run.
func InstallFixtureFunctions() {
	installOnce.Do(func() {
		golt.RegisterFunction("minLabelComputation", labelComputation(false))
		golt.RegisterFunction("maxLabelComputation", labelComputation(true))
	})
}

// installOnce keeps the registration to one per process.
var installOnce sync.Once

// labelComputation returns the label under the lowest (or highest) numeric key
// of a map, which is what the fixture's own functions do.
func labelComputation(wantHighest bool) golt.Function {
	return func(args []any) (any, bool) {
		if len(args) == 0 {
			return nil, false
		}
		labels, ok := args[0].(*doc.Object)
		if !ok {
			return nil, false
		}
		best, found := 0, false
		for _, key := range labels.Keys() {
			number, err := strconv.Atoi(key)
			if err != nil {
				continue
			}
			if !found || (wantHighest && number > best) || (!wantHighest && number < best) {
				best, found = number, true
			}
		}
		if !found {
			return nil, false
		}
		// A label computed from keys that are not there is no value: the
		// reference throws on the null it would write.
		value, ok := labels.Get(strconv.Itoa(best))
		if !ok || value == nil {
			return nil, false
		}
		return value, true
	}
}
