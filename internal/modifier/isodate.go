package modifier

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// The date functions speak a small JSON date subset rather than the whole of
// java.time. A pattern is one of a fixed list of ISO 8601 shapes, a zone is
// UTC, a fixed offset or an IANA region, and an output that carries an offset
// is RFC 3339. Everything outside that list is "no value", the same answer the
// reference implementation gives for a pattern or zone it cannot use.
var (
	errDatePattern = errors.New("date does not match the pattern")
	errDateRange   = errors.New("date outside the supported year range")
	errDateZone    = errors.New("unsupported time zone")
	errDateOffset  = errors.New("unsupported offset")
	errDateShift   = errors.New("unsupported duration")
)

// datePatternKind is which of the three layouts a pattern spells: a local
// date, a local date-time, or an offset date-time.
type datePatternKind int

const (
	dateKindDate datePatternKind = iota
	dateKindDateTime
	dateKindOffset
)

// datePattern is the layout one supported Java pattern stands for. millis
// says whether the seconds carry a three-digit fraction.
type datePattern struct {
	kind   datePatternKind
	millis bool
}

// datePatterns is the complete list of Java pattern strings the functions
// accept. These are fixed ISO 8601 shapes, not a pattern language. X is kept
// as an alias for XXX so that the reference defaultDatePattern still works;
// both parse and format the same RFC 3339 offset.
var datePatterns = map[string]datePattern{
	"yyyy-MM-dd":                   {kind: dateKindDate},
	"yyyy-MM-dd'T'HH:mm:ss":        {kind: dateKindDateTime},
	"yyyy-MM-dd'T'HH:mm:ss.SSS":    {kind: dateKindDateTime, millis: true},
	"yyyy-MM-dd'T'HH:mm:ssX":       {kind: dateKindOffset},
	"yyyy-MM-dd'T'HH:mm:ssXXX":     {kind: dateKindOffset},
	"yyyy-MM-dd'T'HH:mm:ss.SSSX":   {kind: dateKindOffset, millis: true},
	"yyyy-MM-dd'T'HH:mm:ss.SSSXXX": {kind: dateKindOffset, millis: true},
}

const defaultDatePattern = "yyyy-MM-dd'T'HH:mm:ssX"

func lookupDatePattern(text string) (datePattern, bool) {
	pattern, ok := datePatterns[text]
	return pattern, ok
}

// loadDateZone resolves the zone argument. UTC is the default outside the
// functions; a zone string may name UTC under one of its two common spellings,
// a fixed offset written exactly as RFC 3339 writes it, or an IANA region ID.
// Abbreviations and one-word legacy IDs are refused on purpose: without a
// region they do not carry daylight saving rules, and the JSON subset does not
// promise a locale or abbreviation table.
func loadDateZone(name string) (*time.Location, error) {
	switch name {
	case "Z", "UTC", "GMT":
		return time.UTC, nil
	}
	if name != "" && (name[0] == '+' || name[0] == '-') {
		offset, err := parseDateOffset(name)
		if err != nil {
			return nil, err
		}
		if offset == 0 {
			return time.UTC, nil
		}
		return time.FixedZone(name, offset), nil
	}
	if !strings.Contains(name, "/") {
		return nil, errDateZone
	}
	location, err := time.LoadLocation(name)
	if err != nil {
		return nil, errDateZone
	}
	return location, nil
}

// parseDateOffset reads an RFC 3339 offset, +HH:MM or -HH:MM, and answers the
// offset in seconds. The sign is mandatory and the largest accepted magnitude
// is 18:00, which is the range UTC offsets share.
func parseDateOffset(text string) (int, error) {
	if len(text) != 6 || (text[0] != '+' && text[0] != '-') || text[3] != ':' {
		return 0, errDateOffset
	}
	hours, ok := parseFixedDigits(text[1:3], 2)
	if !ok {
		return 0, errDateOffset
	}
	minutes, ok := parseFixedDigits(text[4:6], 2)
	if !ok || minutes > 59 {
		return 0, errDateOffset
	}
	total := hours*60 + minutes
	if total > 18*60 {
		return 0, errDateOffset
	}
	if text[0] == '-' {
		total = -total
	}
	return total * 60, nil
}

func parseFixedDigits(text string, count int) (int, bool) {
	if len(text) != count {
		return 0, false
	}
	value := 0
	for index := 0; index < count; index++ {
		digit := text[index]
		if digit < '0' || digit > '9' {
			return 0, false
		}
		value = value*10 + int(digit-'0')
	}
	return value, true
}

// daysInMonth answers the length of a month in the proleptic Gregorian
// calendar, which is the calendar both Go's time and java.time use.
func daysInMonth(year, month int) int {
	switch month {
	case 4, 6, 9, 11:
		return 30
	case 2:
		if year%4 == 0 && (year%100 != 0 || year%400 == 0) {
			return 29
		}
		return 28
	}
	return 31
}

// parseJSONDate reads one date string in exactly the layout the pattern names.
// Nothing is optional: the separator, field widths, fraction digits and offset
// must all be there, and a local result is interpreted in zone. A date-only
// value is midnight in zone. A pattern that carries an offset ignores zone:
// the offset in the text already names the instant.
func parseJSONDate(text string, pattern datePattern, zone *time.Location) (time.Time, error) {
	if len(text) < 10 {
		return time.Time{}, errDatePattern
	}
	year, ok := parseFixedDigits(text[0:4], 4)
	if !ok || year < 1 || year > 9999 {
		return time.Time{}, errDatePattern
	}
	if text[4] != '-' || text[7] != '-' {
		return time.Time{}, errDatePattern
	}
	month, monthOK := parseFixedDigits(text[5:7], 2)
	day, dayOK := parseFixedDigits(text[8:10], 2)
	if !monthOK || !dayOK || month < 1 || month > 12 || day < 1 || day > daysInMonth(year, month) {
		return time.Time{}, errDatePattern
	}
	if pattern.kind == dateKindDate {
		if len(text) != 10 {
			return time.Time{}, errDatePattern
		}
		return time.Date(year, time.Month(month), day, 0, 0, 0, 0, zone), nil
	}
	if len(text) < 19 || text[10] != 'T' || text[13] != ':' || text[16] != ':' {
		return time.Time{}, errDatePattern
	}
	hour, hourOK := parseFixedDigits(text[11:13], 2)
	minute, minuteOK := parseFixedDigits(text[14:16], 2)
	second, secondOK := parseFixedDigits(text[17:19], 2)
	if !hourOK || !minuteOK || !secondOK || hour > 23 || minute > 59 || second > 59 {
		return time.Time{}, errDatePattern
	}
	position := 19
	nanos := 0
	if pattern.millis {
		if len(text) < position+4 || text[position] != '.' {
			return time.Time{}, errDatePattern
		}
		millis, millisOK := parseFixedDigits(text[position+1:position+4], 3)
		if !millisOK {
			return time.Time{}, errDatePattern
		}
		nanos = millis * int(time.Millisecond)
		position += 4
	}
	remainder := text[position:]
	if pattern.kind == dateKindDateTime {
		if remainder != "" {
			return time.Time{}, errDatePattern
		}
		return time.Date(year, time.Month(month), day, hour, minute, second, nanos, zone), nil
	}
	offset := 0
	if remainder != "Z" {
		var err error
		offset, err = parseDateOffset(remainder)
		if err != nil {
			return time.Time{}, err
		}
	}
	utc := time.Date(year, time.Month(month), day, hour, minute, second, nanos, time.UTC)
	return utc.Add(-time.Duration(offset) * time.Second), nil
}

// formatJSONDate writes an instant in the layout the pattern names. The local
// fields come from zone; a pattern with an offset writes Z for zero or
// +/-HH:MM otherwise, so the text is always a valid RFC 3339 timestamp. A year
// outside 0001..9999 cannot be written with four digits and is refused, as is
// a zone offset that is not a whole number of minutes.
func formatJSONDate(t time.Time, pattern datePattern, zone *time.Location) (string, error) {
	local := t.In(zone)
	year, month, day := local.Date()
	if year < 1 || year > 9999 {
		return "", errDateRange
	}
	var builder strings.Builder
	builder.Grow(29)
	fmt.Fprintf(&builder, "%04d-%02d-%02d", year, int(month), day)
	if pattern.kind == dateKindDate {
		return builder.String(), nil
	}
	hour, minute, second := local.Clock()
	fmt.Fprintf(&builder, "T%02d:%02d:%02d", hour, minute, second)
	if pattern.millis {
		fmt.Fprintf(&builder, ".%03d", local.Nanosecond()/int(time.Millisecond))
	}
	if pattern.kind == dateKindDateTime {
		return builder.String(), nil
	}
	_, offset := local.Zone()
	if offset == 0 {
		builder.WriteByte('Z')
		return builder.String(), nil
	}
	if offset%60 != 0 {
		return "", errDateOffset
	}
	sign := byte('+')
	if offset < 0 {
		sign = '-'
		offset = -offset
	}
	fmt.Fprintf(&builder, "%c%02d:%02d", sign, offset/3600, (offset%3600)/60)
	return builder.String(), nil
}

// dateShift is one parsed ISO 8601 duration, split the way the JSON date
// subset requires. The date part (years, months, weeks, days) is calendar
// arithmetic on the local wall clock in the target zone; the time part (hours,
// minutes, seconds) is elapsed time added to the instant. P1D is one calendar
// day and PT24H is twenty-four elapsed hours, which are different instants
// across a daylight saving transition.
type dateShift struct {
	years   int64
	months  int64
	days    int64
	elapsed time.Duration
}

// maxShiftComponent bounds one numeric field in a duration. A value above it
// cannot land in the supported year range, and refusing it here keeps every
// multiplication below inside int64.
const maxShiftComponent = 1_000_000_000

// parseDateShift reads the ISO 8601 duration grammar: an optional leading
// sign, then P with optional Y, M, W and D fields in that order, then an
// optional T with H, M and S fields in that order. Seconds may carry a
// decimal fraction of up to nine digits. Letters are matched without case, as
// java.time matches them. A P or PT with no fields, and a T with no fields
// after it, are refused. Weeks count as seven calendar days.
func parseDateShift(text string) (dateShift, error) {
	if text == "" {
		return dateShift{}, errDateShift
	}
	index := 0
	globalSign := int64(1)
	if text[index] == '+' || text[index] == '-' {
		if text[index] == '-' {
			globalSign = -1
		}
		index++
	}
	if index >= len(text) || (text[index] != 'P' && text[index] != 'p') {
		return dateShift{}, errDateShift
	}
	index++

	var (
		years, months, weeks, days        int64
		hours, minutes, seconds, fraction int64
		inTime                            bool
		dateStage, timeStage              int
		components                        int
	)
	for index < len(text) {
		if text[index] == 'T' || text[index] == 't' {
			if inTime {
				return dateShift{}, errDateShift
			}
			inTime = true
			index++
			continue
		}
		sign := int64(1)
		if text[index] == '+' || text[index] == '-' {
			if text[index] == '-' {
				sign = -1
			}
			index++
		}
		start := index
		for index < len(text) && text[index] >= '0' && text[index] <= '9' {
			index++
		}
		if start == index {
			return dateShift{}, errDateShift
		}
		magnitude, err := strconv.ParseInt(text[start:index], 10, 64)
		if err != nil || magnitude > maxShiftComponent {
			return dateShift{}, errDateShift
		}
		value := sign * magnitude
		// A decimal fraction belongs to the numeric token itself, as in
		// PT1.5S, and is allowed only on the seconds field below.
		var fractionNanos int64
		hasFraction := false
		if index < len(text) && (text[index] == '.' || text[index] == ',') {
			index++
			fractionStart := index
			for index < len(text) && text[index] >= '0' && text[index] <= '9' {
				index++
			}
			digits := text[fractionStart:index]
			if len(digits) == 0 || len(digits) > 9 {
				return dateShift{}, errDateShift
			}
			nanos, parseErr := strconv.ParseInt(digits+strings.Repeat("0", 9-len(digits)), 10, 64)
			if parseErr != nil {
				return dateShift{}, errDateShift
			}
			fractionNanos = nanos
			if sign < 0 {
				fractionNanos = -fractionNanos
			}
			hasFraction = true
		}
		if index >= len(text) {
			return dateShift{}, errDateShift
		}
		unit := text[index]
		if unit >= 'a' && unit <= 'z' {
			unit -= 'a' - 'A'
		}
		index++
		if hasFraction && (!inTime || unit != 'S') {
			return dateShift{}, errDateShift
		}
		if !inTime {
			switch unit {
			case 'Y':
				if dateStage >= 1 {
					return dateShift{}, errDateShift
				}
				dateStage = 1
				years = value
			case 'M':
				if dateStage >= 2 {
					return dateShift{}, errDateShift
				}
				dateStage = 2
				months = value
			case 'W':
				if dateStage >= 3 {
					return dateShift{}, errDateShift
				}
				dateStage = 3
				weeks = value
			case 'D':
				if dateStage >= 4 {
					return dateShift{}, errDateShift
				}
				dateStage = 4
				days = value
			default:
				return dateShift{}, errDateShift
			}
		} else {
			switch unit {
			case 'H':
				if timeStage >= 1 {
					return dateShift{}, errDateShift
				}
				timeStage = 1
				hours = value
			case 'M':
				if timeStage >= 2 {
					return dateShift{}, errDateShift
				}
				timeStage = 2
				minutes = value
			case 'S':
				if timeStage >= 3 {
					return dateShift{}, errDateShift
				}
				timeStage = 3
				seconds = value
				if hasFraction {
					fraction = fractionNanos
				}
			default:
				return dateShift{}, errDateShift
			}
		}
		components++
	}
	if components == 0 || (inTime && timeStage == 0) {
		return dateShift{}, errDateShift
	}

	shift := dateShift{
		years:  years * globalSign,
		months: months * globalSign,
		days:   (days + weeks*7) * globalSign,
	}
	var elapsed int64
	if !addScaled(&elapsed, hours, int64(time.Hour)) ||
		!addScaled(&elapsed, minutes, int64(time.Minute)) ||
		!addScaled(&elapsed, seconds, int64(time.Second)) ||
		!addScaled(&elapsed, fraction, 1) {
		return dateShift{}, errDateShift
	}
	if globalSign < 0 {
		if elapsed == math.MinInt64 {
			return dateShift{}, errDateShift
		}
		elapsed = -elapsed
	}
	shift.elapsed = time.Duration(elapsed)
	return shift, nil
}

// addScaled adds value*scale to total and reports whether the multiplication
// and the addition both fit in int64. scale is always positive.
func addScaled(total *int64, value, scale int64) bool {
	if value != 0 && (value > math.MaxInt64/scale || value < math.MinInt64/scale) {
		return false
	}
	product := value * scale
	if (product > 0 && *total > math.MaxInt64-product) || (product < 0 && *total < math.MinInt64-product) {
		return false
	}
	*total += product
	return true
}

// apply adds the shift to an instant in zone, or subtracts it when subtract is
// true. Years and months are combined into whole months and applied to the
// local calendar in one step, the way java.time Period does, with the day
// clamped to the last day of the month reached; days then move the local date
// without touching the wall clock; finally the elapsed part is added to (or
// subtracted from) the instant. A shift with no calendar part never rebuilds
// the local time, so an instant that falls in a daylight saving overlap keeps
// the offset it arrived with.
func (s dateShift) apply(t time.Time, zone *time.Location, subtract bool) (time.Time, error) {
	result := t
	totalMonths := s.years*12 + s.months
	days := s.days
	if subtract {
		totalMonths = -totalMonths
		days = -days
	}
	if totalMonths != 0 || days != 0 {
		local := t.In(zone)
		dateYear, dateMonth, dateDay := local.Date()
		hour, minute, second := local.Clock()
		nanosecond := local.Nanosecond()
		year := int64(dateYear)
		month := int64(dateMonth)
		day := dateDay
		if totalMonths != 0 {
			year += totalMonths / 12
			month += totalMonths % 12
			for month > 12 {
				month -= 12
				year++
			}
			for month < 1 {
				month += 12
				year--
			}
			if last := daysInMonth(int(year), int(month)); day > last {
				day = last
			}
		}
		if days != 0 {
			// Calendar day addition works on the date alone in UTC, so no
			// daylight saving transition can move the wall clock.
			shifted := time.Date(int(year), time.Month(month), day, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(days))
			shiftedYear, shiftedMonth, shiftedDay := shifted.Date()
			year, month, day = int64(shiftedYear), int64(shiftedMonth), shiftedDay
		}
		if year < 1 || year > 9999 {
			return time.Time{}, errDateRange
		}
		result = time.Date(int(year), time.Month(month), day, hour, minute, second, nanosecond, zone)
	}
	if s.elapsed != 0 {
		result = addElapsed(result, s.elapsed, subtract)
	}
	return result, nil
}

// addElapsed moves t by d, or by -d when subtract is true. Negating
// math.MinInt64 does not fit in a Duration, so that one value is applied as
// the sum of math.MaxInt64 and one nanosecond, which is exact.
func addElapsed(t time.Time, d time.Duration, subtract bool) time.Time {
	if !subtract {
		return t.Add(d)
	}
	if d == math.MinInt64 {
		return t.Add(math.MaxInt64).Add(time.Nanosecond)
	}
	return t.Add(-d)
}
