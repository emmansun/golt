package modifier

import (
	"encoding/json"
	"regexp"
	"strconv"
	"testing"
	"time"

	// The region and daylight saving cases must not depend on the host's
	// tz database; only a program decides whether to embed one.
	_ "time/tzdata"
)

const (
	testDate        = "yyyy-MM-dd"
	testLocal       = "yyyy-MM-dd'T'HH:mm:ss"
	testLocalMillis = "yyyy-MM-dd'T'HH:mm:ss.SSS"
	testOffsetX     = "yyyy-MM-dd'T'HH:mm:ssX"
	testOffsetXXX   = "yyyy-MM-dd'T'HH:mm:ssXXX"
	testMillisX     = "yyyy-MM-dd'T'HH:mm:ss.SSSX"
	testMillisXXX   = "yyyy-MM-dd'T'HH:mm:ss.SSSXXX"
)

func dateStock(t *testing.T, name string, args ...any) optional {
	t.Helper()
	fn, ok := stockFunctions[name]
	if !ok {
		t.Fatalf("%s is not a stock function", name)
	}
	return fn(args)
}

func wantDateString(t *testing.T, name string, args []any, want string) {
	t.Helper()
	got := dateStock(t, name, args...)
	if !got.present {
		t.Fatalf("%s%v produced nothing, want %q", name, args, want)
	}
	text, ok := got.value.(string)
	if !ok || text != want {
		t.Fatalf("%s%v = %#v, want %q", name, args, got.value, want)
	}
}

func wantDateAbsent(t *testing.T, name string, args ...any) {
	t.Helper()
	if got := dateStock(t, name, args...); got.present {
		t.Fatalf("%s%v produced %#v, want nothing", name, args, got.value)
	}
}

// TestUUIDFunction pins the shape uuid writes: a lower-case version 4 UUID in
// the 8-4-4-4-12 form, ignoring whatever arguments the call carried.
func TestUUIDFunction(t *testing.T) {
	pattern := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	seen := make(map[string]bool)
	for index := 0; index < 100; index++ {
		got := dateStock(t, "uuid", "ignored", json.Number("1"), nil)
		if !got.present {
			t.Fatal("uuid produced nothing")
		}
		text, ok := got.value.(string)
		if !ok {
			t.Fatalf("uuid produced %T, want a string", got.value)
		}
		if !pattern.MatchString(text) {
			t.Fatalf("uuid produced %q, want a lower-case version 4 UUID", text)
		}
		if seen[text] {
			t.Fatalf("uuid repeated %q", text)
		}
		seen[text] = true
	}
}

// TestClockInjection pins now and nowEpochMillis against an injected clock, and
// the restore chain SetClock answers.
func TestClockInjection(t *testing.T) {
	fixed := time.Date(2026, 12, 24, 8, 20, 0, 0, time.UTC)
	restore := SetClock(func() time.Time { return fixed })
	defer restore()

	tests := []struct {
		name    string
		pattern string
		zone    string
		want    string
	}{
		{"default shape in UTC", testOffsetX, "UTC", "2026-12-24T08:20:00Z"},
		{"local date-time in Paris", testLocalMillis, "Europe/Paris", "2026-12-24T09:20:00.000"},
		{"offset with millis in New York", testMillisXXX, "America/New_York", "2026-12-24T03:20:00.000-05:00"},
		{"date only in Tokyo", testDate, "Asia/Tokyo", "2026-12-24"},
		{"date only in UTC", testDate, "UTC", "2026-12-24"},
		{"local date-time in UTC", testLocal, "UTC", "2026-12-24T08:20:00"},
	}
	for _, test := range tests {
		t.Run("now "+test.name, func(t *testing.T) {
			wantDateString(t, "now", []any{test.pattern, test.zone}, test.want)
		})
	}

	t.Run("nowEpochMillis reports the injected instant as a long", func(t *testing.T) {
		got := dateStock(t, "nowEpochMillis", "ignored", true)
		if !got.present {
			t.Fatal("nowEpochMillis produced nothing")
		}
		literal, ok := got.value.(json.Number)
		if !ok {
			t.Fatalf("nowEpochMillis produced %T, want json.Number", got.value)
		}
		if want := strconv.FormatInt(fixed.UnixMilli(), 10); string(literal) != want {
			t.Fatalf("nowEpochMillis = %s, want %s", literal, want)
		}
	})

	t.Run("a clock with millis is rendered by the pattern", func(t *testing.T) {
		withMillis := fixed.Add(123 * time.Millisecond)
		innerRestore := SetClock(func() time.Time { return withMillis })
		defer innerRestore()

		wantDateString(t, "now", []any{testMillisXXX, "UTC"}, "2026-12-24T08:20:00.123Z")
		wantDateString(t, "now", []any{testOffsetX, "UTC"}, "2026-12-24T08:20:00Z")
		got := dateStock(t, "nowEpochMillis")
		if literal, ok := got.value.(json.Number); !ok || string(literal) != strconv.FormatInt(withMillis.UnixMilli(), 10) {
			t.Fatalf("nowEpochMillis = %#v, want %d", got.value, withMillis.UnixMilli())
		}

		innerRestore()
		got = dateStock(t, "nowEpochMillis")
		if literal, ok := got.value.(json.Number); !ok || string(literal) != strconv.FormatInt(fixed.UnixMilli(), 10) {
			t.Fatalf("after restore nowEpochMillis = %#v, want the outer clock", got.value)
		}
	})

	t.Run("now refuses calls outside its two-string shape", func(t *testing.T) {
		wantDateAbsent(t, "now", testOffsetXXX)
		wantDateAbsent(t, "now", testOffsetXXX, "UTC", "extra")
		wantDateAbsent(t, "now", json.Number("1"), "UTC")
		wantDateAbsent(t, "now", testOffsetXXX, json.Number("1"))
		wantDateAbsent(t, "now", "INVALID-PATTERN", "UTC")
		wantDateAbsent(t, "now", testOffsetXXX, "EST")
	})

	t.Run("a nil clock panics", func(t *testing.T) {
		if catchPanic(func() { SetClock(nil) }) == nil {
			t.Error("SetClock(nil) did not panic")
		}
	})
}

// TestDatePatternSubset pins the fixed ISO 8601 patterns the JSON date subset
// accepts, and that every other Java pattern is refused rather than guessed at.
func TestDatePatternSubset(t *testing.T) {
	supported := []struct {
		pattern string
		want    string
	}{
		{testDate, "2021-01-01"},
		{testLocal, "2021-01-01T00:00:00"},
		{testLocalMillis, "2021-01-01T00:00:00.123"},
		{testOffsetX, "2021-01-01T00:00:00Z"},
		{testOffsetXXX, "2021-01-01T00:00:00Z"},
		{testMillisX, "2021-01-01T00:00:00.123Z"},
		{testMillisXXX, "2021-01-01T00:00:00.123Z"},
	}
	for _, test := range supported {
		t.Run("supported "+test.pattern, func(t *testing.T) {
			wantDateString(t, "fromEpochMilli",
				[]any{json.Number("1609459200123"), test.pattern, "UTC"}, test.want)
		})
	}

	// Patterns java.time accepts but the JSON subset does not. They must fail
	// on every function that takes a pattern, including a literal Z pattern
	// whose output would not be a parsed instant.
	unsupported := []string{
		"yyyy-MM-dd HH:mm:ss",
		"yyyy/MM/dd",
		"yyyyMMdd",
		"yyyy-MM-dd'T'HH:mm:ss'Z'",
		"yyyy-MM-dd'T'HH:mm:ssZ",
		"yyyy-MM-dd'T'HH:mm:ss.SSSSSS",
		"uuuu-MM-dd",
		"yyyy-mm-dd",
		"yyyy-MM-dd'T'HH:mm:ssX ",
		"INVALID-PATTERN",
		"",
	}
	for _, pattern := range unsupported {
		t.Run("unsupported "+pattern, func(t *testing.T) {
			wantDateAbsent(t, "fromEpochMilli", json.Number("1609459200000"), pattern, "UTC")
			wantDateAbsent(t, "toEpochMilli", "2021-01-01", pattern, "UTC")
			wantDateAbsent(t, "formatDate", "2021-01-01", pattern, testDate)
			wantDateAbsent(t, "formatDate", "2021-01-01", testDate, pattern)
			wantDateAbsent(t, "dateAdd", "2021-01-01", pattern, "P1D", "UTC")
			wantDateAbsent(t, "dateSubstract", "2021-01-01", pattern, "P1D", "UTC")
			wantDateAbsent(t, "now", pattern, "UTC")
		})
	}

	t.Run("X is an alias for XXX on both input and output", func(t *testing.T) {
		// java.time prints +01 for X and refuses +01:00 on input; the subset
		// keeps one RFC 3339 offset spelling for both patterns.
		wantDateString(t, "fromEpochMilli",
			[]any{json.Number("1609459200000"), testOffsetX, "Europe/Paris"},
			"2021-01-01T01:00:00+01:00")
		got := dateStock(t, "toEpochMilli", "2021-01-01T01:00:00+01:00", testOffsetX, "UTC")
		if literal, ok := got.value.(json.Number); !ok || string(literal) != "1609459200000" {
			t.Fatalf("toEpochMilli with X = %#v, want 1609459200000", got.value)
		}
	})
}

// TestDateZones pins which zone strings are accepted, how fixed offsets are
// read, and that abbreviations and other Java legacy names are refused.
func TestDateZones(t *testing.T) {
	valid := []struct {
		zone string
		want string
	}{
		{"UTC", "2021-01-01T00:00:00Z"},
		{"GMT", "2021-01-01T00:00:00Z"},
		{"Z", "2021-01-01T00:00:00Z"},
		{"Etc/UTC", "2021-01-01T00:00:00Z"},
		{"+00:00", "2021-01-01T00:00:00Z"},
		{"-00:00", "2021-01-01T00:00:00Z"},
		{"+05:30", "2021-01-01T05:30:00+05:30"},
		{"-05:00", "2020-12-31T19:00:00-05:00"},
		{"+14:00", "2021-01-01T14:00:00+14:00"},
		{"+18:00", "2021-01-01T18:00:00+18:00"},
		{"-18:00", "2020-12-31T06:00:00-18:00"},
		{"America/New_York", "2020-12-31T19:00:00-05:00"},
		{"Europe/Paris", "2021-01-01T01:00:00+01:00"},
		{"Asia/Kolkata", "2021-01-01T05:30:00+05:30"},
	}
	for _, test := range valid {
		t.Run("zone "+test.zone, func(t *testing.T) {
			wantDateString(t, "fromEpochMilli",
				[]any{json.Number("1609459200000"), testOffsetXXX, test.zone}, test.want)
		})
	}

	invalid := []string{
		"",
		"EST",
		"CET",
		"Local",
		"GMT+0",
		"GMT+1",
		"Europe",
		"America",
		"utc",
		"UTC+0",
		"+5:30",
		"+0530",
		"+05",
		"+05:30:00",
		"+18:01",
		"-18:01",
		"+19:00",
		"+05:60",
		"+05:-1",
		"Z ",
		"America/New_York ",
	}
	for _, zone := range invalid {
		t.Run("refused zone "+zone, func(t *testing.T) {
			wantDateAbsent(t, "fromEpochMilli", json.Number("1609459200000"), testOffsetXXX, zone)
			if _, err := loadDateZone(zone); err == nil {
				t.Fatalf("loadDateZone(%q) accepted the zone", zone)
			}
		})
	}
}

// TestEpochMilliBounds pins the accepted year range and the Number.longValue
// conversion fromEpochMilli applies to its epoch argument.
func TestEpochMilliBounds(t *testing.T) {
	wantDateString(t, "fromEpochMilli", []any{json.Number("0")}, "1970-01-01T00:00:00Z")
	wantDateString(t, "fromEpochMilli",
		[]any{json.Number("-62135596800000"), testLocalMillis, "UTC"}, "0001-01-01T00:00:00.000")
	wantDateString(t, "fromEpochMilli",
		[]any{json.Number("253402300799999"), testMillisXXX, "UTC"}, "9999-12-31T23:59:59.999Z")
	wantDateString(t, "fromEpochMilli",
		[]any{json.Number("253402300799999"), testDate, "UTC"}, "9999-12-31")

	// A year before 0001 or after 9999 has no four-digit spelling.
	for _, epoch := range []string{"-62135596800001", "253402300800000"} {
		wantDateAbsent(t, "fromEpochMilli", json.Number(epoch), testOffsetXXX, "UTC")
		wantDateAbsent(t, "fromEpochMilli", json.Number(epoch), testDate, "UTC")
	}

	// Number.longValue: a fraction truncates towards zero, and an integer too
	// large for a long keeps its low bits.
	wantDateString(t, "fromEpochMilli", []any{json.Number("2.5")}, "1970-01-01T00:00:00Z")
	wantDateString(t, "fromEpochMilli",
		[]any{json.Number("18446744073709551617"), testMillisXXX, "UTC"}, "1970-01-01T00:00:00.001Z")
	wantDateString(t, "fromEpochMilli", []any{json.Number("-2.5")}, "1969-12-31T23:59:59Z")

	// Anything that is not a JSON number is not an epoch.
	wantDateAbsent(t, "fromEpochMilli", "0")
	wantDateAbsent(t, "fromEpochMilli", true)
	wantDateAbsent(t, "fromEpochMilli", nil)

	// A result that would leave the range is "no value".
	wantDateAbsent(t, "dateAdd", "9999-12-31T23:59:59Z", testOffsetXXX, "PT1S", "UTC")
	wantDateAbsent(t, "dateAdd", "9999-12-31", testDate, "P1D", "UTC")
	wantDateAbsent(t, "dateAdd", "9999-12-01T00:00:00Z", testOffsetXXX, "P1M", "UTC")
	wantDateAbsent(t, "dateSubstract", "0001-01-01T00:00:00Z", testOffsetXXX, "PT1S", "UTC")
	wantDateAbsent(t, "dateSubstract", "0001-01-01", testDate, "P1D", "UTC")
}

// TestCalendarAndElapsedArithmetic pins the split between calendar fields and
// elapsed time, including the single-step month clamp.
func TestCalendarAndElapsedArithmetic(t *testing.T) {
	tests := []struct {
		name     string
		function string
		args     []any
		want     string
	}{
		{
			name: "month end clamps", function: "dateAdd",
			args: []any{"2021-01-31T10:00:00", testLocal, "P1M", "UTC"},
			want: "2021-02-28T10:00:00",
		},
		{
			name: "years and months clamp once in one step", function: "dateAdd",
			args: []any{"2020-02-29T10:00:00", testLocal, "P1Y1M", "UTC"},
			want: "2021-03-29T10:00:00",
		},
		{
			name: "subtracting years and months clamps once too", function: "dateSubstract",
			args: []any{"2020-02-29T10:00:00", testLocal, "P1Y1M", "UTC"},
			want: "2019-01-29T10:00:00",
		},
		{
			name: "mixed period signs combine before clamping", function: "dateAdd",
			args: []any{"2020-02-29T10:00:00", testLocal, "P1Y-14M", "UTC"},
			want: "2019-12-29T10:00:00",
		},
		{
			name: "days follow the clamped month", function: "dateAdd",
			args: []any{"2021-01-31T10:00:00", testLocal, "P1M1D", "UTC"},
			want: "2021-03-01T10:00:00",
		},
		{
			name: "weeks are seven calendar days", function: "dateAdd",
			args: []any{"2021-01-15", testDate, "P2W", "UTC"},
			want: "2021-01-29",
		},
		{
			name: "weeks and days combine", function: "dateAdd",
			args: []any{"2021-01-01", testDate, "P1W2D", "UTC"},
			want: "2021-01-10",
		},
		{
			name: "day subtraction reaches a leap day", function: "dateSubstract",
			args: []any{"2020-03-01T00:00:00", testLocal, "P1D", "UTC"},
			want: "2020-02-29T00:00:00",
		},
		{
			name: "hours are elapsed time", function: "dateAdd",
			args: []any{"2021-01-15T10:00:00", testLocal, "PT2H", "UTC"},
			want: "2021-01-15T12:00:00",
		},
		{
			name: "minutes are elapsed time", function: "dateSubstract",
			args: []any{"2021-01-15T10:00:00", testLocal, "PT30M", "UTC"},
			want: "2021-01-15T09:30:00",
		},
		{
			name: "a decimal second is elapsed time", function: "dateAdd",
			args: []any{"2021-01-15T10:00:00.250", testLocalMillis, "PT1.5S", "UTC"},
			want: "2021-01-15T10:00:01.750",
		},
		{
			name: "a comma decimal second is elapsed time", function: "dateAdd",
			args: []any{"2021-01-15T10:00:00.250", testLocalMillis, "PT1,5S", "UTC"},
			want: "2021-01-15T10:00:01.750",
		},
		{
			name: "date and time parts combine", function: "dateAdd",
			args: []any{"2021-01-15T10:00:00", testLocal, "P1DT2H", "UTC"},
			want: "2021-01-16T12:00:00",
		},
		{
			name: "a fractional second after minutes is allowed", function: "dateAdd",
			args: []any{"2021-01-15T10:00:00.000", testLocalMillis, "PT1H2.5S", "UTC"},
			want: "2021-01-15T11:00:02.500",
		},
		{
			name: "a leading sign reverses the whole duration", function: "dateAdd",
			args: []any{"2021-01-15T10:00:00", testLocal, "-P1D", "UTC"},
			want: "2021-01-14T10:00:00",
		},
		{
			name: "a leading sign applies to the time part too", function: "dateAdd",
			args: []any{"2021-01-15T10:00:00", testLocal, "-PT1H", "UTC"},
			want: "2021-01-15T09:00:00",
		},
		{
			name: "a leading sign and subtract double", function: "dateSubstract",
			args: []any{"2021-01-15T10:00:00", testLocal, "-P1D", "UTC"},
			want: "2021-01-16T10:00:00",
		},
		{
			name: "a component sign is allowed", function: "dateAdd",
			args: []any{"2021-01-15T10:00:00", testLocal, "P-1D", "UTC"},
			want: "2021-01-14T10:00:00",
		},
		{
			name: "a negative decimal second is elapsed time", function: "dateAdd",
			args: []any{"2021-01-15T10:00:00.250", testLocalMillis, "PT-1.5S", "UTC"},
			want: "2021-01-15T09:59:58.750",
		},
		{
			name: "a leading plus sign is accepted", function: "dateAdd",
			args: []any{"2021-01-15T10:00:00", testLocal, "+PT1H", "UTC"},
			want: "2021-01-15T11:00:00",
		},
		{
			name: "lower case duration letters are accepted", function: "dateAdd",
			args: []any{"2021-01-15T10:00:00", testLocal, "p1d", "UTC"},
			want: "2021-01-16T10:00:00",
		},
		{
			name: "zero seconds leaves the value alone", function: "dateAdd",
			args: []any{"2021-01-15T10:00:00", testLocal, "PT0S", "UTC"},
			want: "2021-01-15T10:00:00",
		},
		{
			name: "zero days leaves the value alone", function: "dateAdd",
			args: []any{"2021-01-15T10:00:00", testLocal, "P0D", "UTC"},
			want: "2021-01-15T10:00:00",
		},
		{
			name: "a fixed offset zone keeps its offset", function: "dateAdd",
			args: []any{"2021-01-15T12:00:00", testLocal, "P1D", "+05:30"},
			want: "2021-01-16T12:00:00",
		},
		{
			name: "the smallest duration is added", function: "dateAdd",
			args: []any{"2021-01-01T00:00:00.000", testLocalMillis, "PT-2562047H-47M-16.854775808S", "UTC"},
			want: "1728-09-22T00:12:43.145",
		},
		{
			name: "subtracting the smallest duration does not overflow", function: "dateSubstract",
			args: []any{"2021-01-01T00:00:00.000", testLocalMillis, "PT-2562047H-47M-16.854775808S", "UTC"},
			want: "2313-04-12T23:47:16.854",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			wantDateString(t, test.function, test.args, test.want)
		})
	}
}

// TestDurationGrammar pins what the duration parser refuses, including values
// that pass one Java parser and fail the other.
func TestDurationGrammar(t *testing.T) {
	invalid := []string{
		"",
		"P",
		"PT",
		"P1DT",
		"T1H",
		"1D",
		"P1D2H",
		"PT1H2M3X",
		"P1X",
		"PT.5S",
		"PT1.1234567890S",
		"PT1.5H",
		"P1.5D",
		"P1D1D",
		"P1M1Y",
		"P1DT1S1M",
		" P1D",
		"P1D ",
		"P1000000001D",
		"PT1000000000H",
		// A leading sign cannot negate the smallest Duration either.
		"-PT-2562047H-47M-16.854775808S",
	}
	for _, duration := range invalid {
		t.Run("refused "+duration, func(t *testing.T) {
			wantDateAbsent(t, "dateAdd", "2021-01-15T10:00:00", testLocal, duration, "UTC")
			wantDateAbsent(t, "dateSubstract", "2021-01-15T10:00:00", testLocal, duration, "UTC")
		})
	}
}

// TestDaylightSaving pins the difference between a calendar day and twenty-four
// elapsed hours across a transition, and the Go time.Date rule for a wall clock
// that is missing or repeated.
func TestDaylightSaving(t *testing.T) {
	tests := []struct {
		name     string
		function string
		args     []any
		want     string
	}{
		{
			name: "P1D is a wall clock day in spring", function: "dateAdd",
			args: []any{"2026-03-07T12:00:00", testLocal, "P1D", "America/New_York"},
			want: "2026-03-08T12:00:00",
		},
		{
			name: "PT24H is twenty-four elapsed hours in spring", function: "dateAdd",
			args: []any{"2026-03-07T12:00:00", testLocal, "PT24H", "America/New_York"},
			want: "2026-03-08T13:00:00",
		},
		{
			name: "P1D crosses spring with a new offset", function: "dateAdd",
			args: []any{"2026-03-07T12:00:00-05:00", testOffsetXXX, "P1D", "America/New_York"},
			want: "2026-03-08T12:00:00-04:00",
		},
		{
			name: "PT24H crosses spring with a new offset", function: "dateAdd",
			args: []any{"2026-03-07T12:00:00-05:00", testOffsetXXX, "PT24H", "America/New_York"},
			want: "2026-03-08T13:00:00-04:00",
		},
		{
			name: "P1D is a wall clock day in autumn", function: "dateAdd",
			args: []any{"2026-10-31T12:00:00", testLocal, "P1D", "America/New_York"},
			want: "2026-11-01T12:00:00",
		},
		{
			name: "PT24H is twenty-four elapsed hours in autumn", function: "dateAdd",
			args: []any{"2026-10-31T12:00:00", testLocal, "PT24H", "America/New_York"},
			want: "2026-11-01T11:00:00",
		},
		{
			name: "P1D crosses autumn with a new offset", function: "dateAdd",
			args: []any{"2026-10-31T12:00:00-04:00", testOffsetXXX, "P1D", "America/New_York"},
			want: "2026-11-01T12:00:00-05:00",
		},
		{
			name: "PT24H crosses autumn with a new offset", function: "dateAdd",
			args: []any{"2026-10-31T12:00:00-04:00", testOffsetXXX, "PT24H", "America/New_York"},
			want: "2026-11-01T11:00:00-05:00",
		},
		{
			name: "elapsed time crosses a gap on the instant", function: "dateAdd",
			args: []any{"2026-03-08T01:30:00", testLocal, "PT1H", "America/New_York"},
			want: "2026-03-08T03:30:00",
		},
		{
			name: "a missing wall clock resolves as Go time.Date does", function: "formatDate",
			args: []any{"2026-03-08T02:30:00", testLocal, testOffsetXXX, "America/New_York"},
			want: "2026-03-08T01:30:00-05:00",
		},
		{
			name: "a repeated wall clock resolves to the earlier offset", function: "formatDate",
			args: []any{"2026-11-01T01:30:00", testLocal, testOffsetXXX, "America/New_York"},
			want: "2026-11-01T01:30:00-04:00",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			wantDateString(t, test.function, test.args, test.want)
		})
	}
}

// TestStrictDateText pins that the subset reads only complete ISO 8601 text:
// invalid calendar dates are refused rather than clamped the way java.time's
// smart resolver clamps them, and field widths and separators are fixed.
func TestStrictDateText(t *testing.T) {
	invalidDates := []string{
		"2021-02-29",
		"1900-02-29",
		"2021-04-31",
		"2021-13-01",
		"2021-00-10",
		"2021-01-00",
		"2021-01-32",
		"2021-1-1",
		"2021-01-1",
		"2021-1-01",
		"2021/01/01",
		" 2021-01-01",
		"2021-01-01 ",
		"0000-01-01",
		"10000-01-01",
		"not-a-date",
	}
	for _, text := range invalidDates {
		t.Run("refused date "+text, func(t *testing.T) {
			wantDateAbsent(t, "toEpochMilli", text, testDate, "UTC")
			wantDateAbsent(t, "formatDate", text, testDate, testLocal)
		})
	}
	wantDateString(t, "formatDate", []any{"2020-02-29", testDate, testLocal}, "2020-02-29T00:00:00")
	wantDateString(t, "formatDate", []any{"2000-02-29", testDate, testLocal}, "2000-02-29T00:00:00")

	invalidTimes := []string{
		"2021-01-01T1:00:00",
		"2021-01-01T01:00",
		"2021-01-01t01:00:00",
		"2021-01-01 01:00:00",
		"2021-01-01T24:00:00",
		"2021-01-01T23:59:60",
		"2021-01-01T23:60:00",
		"2021-01-01T12:00:00.",
		"2021-01-01T12:00:00Z",
	}
	for _, text := range invalidTimes {
		t.Run("refused local time "+text, func(t *testing.T) {
			wantDateAbsent(t, "toEpochMilli", text, testLocal, "UTC")
		})
	}

	for _, text := range []string{
		"2021-01-01T00:00:00.1",
		"2021-01-01T00:00:00.12",
		"2021-01-01T00:00:00.1234",
		"2021-01-01T00:00:00,123",
		"2021-01-01T00:00:00",
	} {
		t.Run("refused millis "+text, func(t *testing.T) {
			wantDateAbsent(t, "toEpochMilli", text, testLocalMillis, "UTC")
		})
	}
	wantDateString(t, "formatDate",
		[]any{"2021-01-01T00:00:00.000", testLocalMillis, testLocal}, "2021-01-01T00:00:00")

	invalidOffsets := []string{
		"2021-01-01T00:00:00",
		"2021-01-01T00:00:00+0100",
		"2021-01-01T00:00:00+01",
		"2021-01-01T00:00:00+01:0",
		"2021-01-01T00:00:00+01:60",
		"2021-01-01T00:00:00+19:00",
		"2021-01-01T00:00:00-19:00",
		"2021-01-01T00:00:00z",
		"2021-01-01T00:00:00Z ",
		"2021-01-01T00:00:00+01:00 ",
	}
	for _, text := range invalidOffsets {
		t.Run("refused offset "+text, func(t *testing.T) {
			wantDateAbsent(t, "toEpochMilli", text, testOffsetXXX, "UTC")
		})
	}
	wantDateString(t, "formatDate",
		[]any{"2021-01-01T00:00:00-00:00", testOffsetXXX, testOffsetXXX}, "2021-01-01T00:00:00Z")
	wantDateString(t, "formatDate",
		[]any{"2021-01-01T00:00:00+18:00", testOffsetXXX, testOffsetXXX, "+18:00"}, "2021-01-01T00:00:00+18:00")
	wantDateString(t, "formatDate",
		[]any{"2021-01-01T00:00:00+05:30", testOffsetXXX, testOffsetXXX}, "2020-12-31T18:30:00Z")

	// A value with an offset names its own instant, but the zone argument is
	// still validated rather than ignored.
	if got := dateStock(t, "toEpochMilli", "2021-01-01T01:00:00+01:00", testOffsetXXX, "America/New_York"); !got.present || string(got.value.(json.Number)) != "1609459200000" {
		t.Fatalf("toEpochMilli with an offset = %#v, want 1609459200000", got.value)
	}
	wantDateAbsent(t, "toEpochMilli", "2021-01-01T01:00:00+01:00", testOffsetXXX, "EST")
	wantDateAbsent(t, "formatDate", "2021-01-01T01:00:00+01:00", testOffsetXXX, testLocal, "EST", "UTC")
	wantDateAbsent(t, "dateAdd", "2021-01-01T01:00:00+01:00", testOffsetXXX, "P1D", "EST")
}

// TestOffsetFormatting pins RFC 3339 output: Z for zero, +HH:MM otherwise, and
// no value when the zone offset is not a whole number of minutes.
func TestOffsetFormatting(t *testing.T) {
	tests := []struct {
		zone string
		want string
	}{
		{"UTC", "2021-01-01T00:00:00Z"},
		{"Europe/Paris", "2021-01-01T01:00:00+01:00"},
		{"America/New_York", "2020-12-31T19:00:00-05:00"},
		{"Asia/Kolkata", "2021-01-01T05:30:00+05:30"},
		{"+09:00", "2021-01-01T09:00:00+09:00"},
		{"-05:00", "2020-12-31T19:00:00-05:00"},
	}
	for _, test := range tests {
		t.Run("offset in "+test.zone, func(t *testing.T) {
			wantDateString(t, "fromEpochMilli",
				[]any{json.Number("1609459200000"), testOffsetXXX, test.zone}, test.want)
		})
	}

	t.Run("a zone offset with seconds cannot be written", func(t *testing.T) {
		// 1900 in Europe/Paris is +00:09:21, which is not a whole minute.
		wantDateString(t, "fromEpochMilli",
			[]any{json.Number("-2208988800000"), testDate, "Europe/Paris"}, "1900-01-01")
		wantDateString(t, "fromEpochMilli",
			[]any{json.Number("-2208988800000"), testLocal, "Europe/Paris"}, "1900-01-01T00:09:21")
		wantDateAbsent(t, "fromEpochMilli", json.Number("-2208988800000"), testOffsetXXX, "Europe/Paris")
	})

	t.Run("an offset value round trips through RFC 3339", func(t *testing.T) {
		wantDateString(t, "formatDate",
			[]any{"2021-06-15T12:34:56+05:30", testOffsetXXX, testOffsetXXX, "+05:30"},
			"2021-06-15T12:34:56+05:30")
		wantDateString(t, "formatDate",
			[]any{"2021-06-15T12:34:56.789-04:00", testMillisXXX, testMillisXXX, "-04:00"},
			"2021-06-15T12:34:56.789-04:00")
	})
}
