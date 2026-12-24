package modifier

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"time"
)

// The date and identity functions. Their names, argument shapes and
// "no value on any failure" answer follow the reference implementation; the
// formats they accept are the JSON date subset in isodate.go, not the whole
// of java.time.
//
// The clock is replaceable through SetClock so that now and nowEpochMillis can
// be replayed against a fixed instant instead of the wall clock.
var timeSource atomic.Pointer[func() time.Time]

// SetClock replaces the clock the date functions read and returns a function
// that restores the clock that was current before the call. It exists so a
// caller can make now and nowEpochMillis repeatable in tests and replay:
//
//	restore := golt.SetClock(func() time.Time { return fixed })
//	defer restore()
//
// The clock is read atomically, so a transform running concurrently sees
// either the old clock or the new one. A nil clock is a programming error and
// panics.
func SetClock(clock func() time.Time) func() {
	if clock == nil {
		panic("modifier: SetClock called with a nil clock")
	}
	previous := timeSource.Load()
	next := clock
	timeSource.Store(&next)
	return func() {
		timeSource.Store(previous)
	}
}

func currentTime() time.Time {
	if source := timeSource.Load(); source != nil {
		return (*source)()
	}
	return time.Now()
}

// newUUID answers a random version 4 UUID in the lower-case 8-4-4-4-12 form
// java.util.UUID.toString writes. Like Function.uuid, it ignores its
// arguments: the reference registers a plain lambda, not a base or list
// function, so a call always produces a new UUID.
func newUUID() function {
	return func([]any) optional {
		var raw [16]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return absent()
		}
		raw[6] = (raw[6] & 0x0f) | 0x40
		raw[8] = (raw[8] & 0x3f) | 0x80
		return present(fmt.Sprintf("%x-%x-%x-%x-%x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16]))
	}
}

// newNowEpochMillis answers the current epoch in milliseconds as a Long. The
// reference binds the function to the same lambda Dates.now, so it ignores its
// arguments. It is the one date function whose answer does not depend on a
// pattern or a zone.
func newNowEpochMillis() function {
	return func([]any) optional {
		return present(longNumber(currentTime().UnixMilli()).literal())
	}
}

// newNow formats the current instant with pattern in zone. It is a list
// function with exactly two string arguments, the same shape Dates.now takes.
func newNow() function {
	return listFunction(func(args []any) optional {
		if len(args) != 2 {
			return absent()
		}
		patternText, ok := args[0].(string)
		if !ok {
			return absent()
		}
		zoneText, ok := args[1].(string)
		if !ok {
			return absent()
		}
		pattern, ok := lookupDatePattern(patternText)
		if !ok {
			return absent()
		}
		zone, err := loadDateZone(zoneText)
		if err != nil {
			return absent()
		}
		text, err := formatJSONDate(currentTime(), pattern, zone)
		if err != nil {
			return absent()
		}
		return present(text)
	})
}

// newFromEpochMilli formats an epoch in milliseconds. It is a base function:
// one number takes the default pattern in UTC, and a list must hold exactly
// the epoch, the pattern and the zone.
func newFromEpochMilli() function {
	return baseFunction(func(args []any) optional {
		if len(args) != 3 {
			return absent()
		}
		return formatEpochMilli(args[0], args[1], args[2])
	}, func(arg any) optional {
		return formatEpochMilli(arg, defaultDatePattern, "UTC")
	})
}

// formatEpochMilli is the shared body of fromEpochMilli's list and single
// forms.
func formatEpochMilli(epochArg, patternArg, zoneArg any) optional {
	patternText, ok := patternArg.(string)
	if !ok {
		return absent()
	}
	zoneText, ok := zoneArg.(string)
	if !ok {
		return absent()
	}
	epoch, ok := dateEpochMilli(epochArg)
	if !ok {
		return absent()
	}
	pattern, ok := lookupDatePattern(patternText)
	if !ok {
		return absent()
	}
	zone, err := loadDateZone(zoneText)
	if err != nil {
		return absent()
	}
	text, err := formatJSONDate(time.UnixMilli(epoch), pattern, zone)
	if err != nil {
		return absent()
	}
	return present(text)
}

// dateEpochMilli is Dates.castToLong: any JSON number counts, and the value is
// its Number.longValue, which truncates a fractional value towards zero and
// keeps the low bits of an integer too large for a long.
func dateEpochMilli(value any) (int64, bool) {
	literal, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	parsed, ok := numberOfLiteral(string(literal))
	if !ok {
		return 0, false
	}
	return parsed.longValue(), true
}

// newToEpochMilli reads a date in the given pattern and zone and answers the
// epoch in milliseconds as a Long.
func newToEpochMilli() function {
	return listFunction(func(args []any) optional {
		if len(args) != 3 {
			return absent()
		}
		dateText, ok := args[0].(string)
		if !ok {
			return absent()
		}
		patternText, ok := args[1].(string)
		if !ok {
			return absent()
		}
		zoneText, ok := args[2].(string)
		if !ok {
			return absent()
		}
		pattern, ok := lookupDatePattern(patternText)
		if !ok {
			return absent()
		}
		zone, err := loadDateZone(zoneText)
		if err != nil {
			return absent()
		}
		instant, err := parseJSONDate(dateText, pattern, zone)
		if err != nil {
			return absent()
		}
		return present(longNumber(instant.UnixMilli()).literal())
	})
}

// newFormatDate converts a date from one pattern to another. Three arguments
// read and write in UTC; four use the same zone on both sides; five name the
// from and to zones separately.
func newFormatDate() function {
	return listFunction(func(args []any) optional {
		if len(args) < 3 || len(args) > 5 {
			return absent()
		}
		dateText, ok := args[0].(string)
		if !ok {
			return absent()
		}
		fromPatternText, ok := args[1].(string)
		if !ok {
			return absent()
		}
		toPatternText, ok := args[2].(string)
		if !ok {
			return absent()
		}
		fromZoneText, toZoneText := "UTC", "UTC"
		if len(args) >= 4 {
			zoneText, ok := args[3].(string)
			if !ok {
				return absent()
			}
			fromZoneText, toZoneText = zoneText, zoneText
		}
		if len(args) == 5 {
			zoneText, ok := args[4].(string)
			if !ok {
				return absent()
			}
			toZoneText = zoneText
		}
		fromPattern, ok := lookupDatePattern(fromPatternText)
		if !ok {
			return absent()
		}
		toPattern, ok := lookupDatePattern(toPatternText)
		if !ok {
			return absent()
		}
		fromZone, err := loadDateZone(fromZoneText)
		if err != nil {
			return absent()
		}
		toZone, err := loadDateZone(toZoneText)
		if err != nil {
			return absent()
		}
		instant, err := parseJSONDate(dateText, fromPattern, fromZone)
		if err != nil {
			return absent()
		}
		text, err := formatJSONDate(instant, toPattern, toZone)
		if err != nil {
			return absent()
		}
		return present(text)
	})
}

func newDateAdd() function       { return newDateModify(false) }
func newDateSubstract() function { return newDateModify(true) }

// newDateModify is dateAdd and dateSubstract: four strings, the date, the
// pattern it is written in, an ISO 8601 duration and the zone both the
// calendar part and the output use. The reference keeps the spelling
// dateSubstract, and so does the function registry.
func newDateModify(subtract bool) function {
	return listFunction(func(args []any) optional {
		if len(args) != 4 {
			return absent()
		}
		dateText, ok := args[0].(string)
		if !ok {
			return absent()
		}
		patternText, ok := args[1].(string)
		if !ok {
			return absent()
		}
		durationText, ok := args[2].(string)
		if !ok {
			return absent()
		}
		zoneText, ok := args[3].(string)
		if !ok {
			return absent()
		}
		pattern, ok := lookupDatePattern(patternText)
		if !ok {
			return absent()
		}
		shift, err := parseDateShift(durationText)
		if err != nil {
			return absent()
		}
		zone, err := loadDateZone(zoneText)
		if err != nil {
			return absent()
		}
		instant, err := parseJSONDate(dateText, pattern, zone)
		if err != nil {
			return absent()
		}
		result, err := shift.apply(instant, zone, subtract)
		if err != nil {
			return absent()
		}
		text, err := formatJSONDate(result, pattern, zone)
		if err != nil {
			return absent()
		}
		return present(text)
	})
}
