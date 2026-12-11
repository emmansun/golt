package modifier

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/emmansun/golt/internal/diff"
	"github.com/emmansun/golt/internal/doc"
)

// modifyOnce compiles specJSON for mode and edits inputJSON, failing on any
// error.
func modifyOnce(t *testing.T, specJSON, inputJSON string, mode Mode) any {
	t.Helper()
	transformer, err := New(decode(t, specJSON), mode)
	if err != nil {
		t.Fatalf("compiling %s: %v", specJSON, err)
	}
	return transformer.Transform(decode(t, inputJSON), nil)
}

func decode(t *testing.T, raw string) any {
	t.Helper()
	value, err := doc.Decode([]byte(raw))
	if err != nil {
		t.Fatalf("decoding %s: %v", raw, err)
	}
	return value
}

// TestModes covers what tells the three modes apart: whether a key is there at
// all, and whether the value under it is null. The spec is the same throughout,
// because it is the operation rather than the spec that decides.
func TestModes(t *testing.T) {
	tests := []struct {
		name  string
		mode  Mode
		spec  string
		input string
		want  string
	}{
		{
			name:  "overwrite replaces a value",
			mode:  Overwritr,
			spec:  `{"a":"x"}`,
			input: `{"a":1}`,
			want:  `{"a":"x"}`,
		},
		{
			name:  "overwrite creates a key",
			mode:  Overwritr,
			spec:  `{"a":"x"}`,
			input: `{"b":1}`,
			want:  `{"b":1,"a":"x"}`,
		},
		{
			name:  "default leaves a value alone",
			mode:  Defaultr,
			spec:  `{"a":"x"}`,
			input: `{"a":1}`,
			want:  `{"a":1}`,
		},
		{
			name:  "default replaces a null",
			mode:  Defaultr,
			spec:  `{"a":"x"}`,
			input: `{"a":null}`,
			want:  `{"a":"x"}`,
		},
		{
			name:  "default creates a key",
			mode:  Defaultr,
			spec:  `{"a":"x"}`,
			input: `{}`,
			want:  `{"a":"x"}`,
		},
		{
			name:  "define leaves a null alone",
			mode:  Definr,
			spec:  `{"a":"x"}`,
			input: `{"a":null}`,
			want:  `{"a":null}`,
		},
		{
			name:  "define creates a key",
			mode:  Definr,
			spec:  `{"a":"x"}`,
			input: `{}`,
			want:  `{"a":"x"}`,
		},
		{
			name:  "a prefix overrides the mode for one key",
			mode:  Overwritr,
			spec:  `{"~a":"x"}`,
			input: `{"a":1}`,
			want:  `{"a":1}`,
		},
		{
			name:  "a trailing ? claims a missing key without writing",
			mode:  Overwritr,
			spec:  `{"a?":"x"}`,
			input: `{}`,
			want:  `{}`,
		},
		{
			name:  "a star overwrites every member of a list",
			mode:  Overwritr,
			spec:  `{"*":"x"}`,
			input: `[1,2]`,
			want:  `["x","x"]`,
		},
		{
			name:  "a star defaults a null member of a list",
			mode:  Defaultr,
			spec:  `{"*":"x"}`,
			input: `[1,null]`,
			want:  `[1,"x"]`,
		},
		{
			name:  "a star cannot define an index the list already had",
			mode:  Definr,
			spec:  `{"*":"x"}`,
			input: `[1,null]`,
			want:  `[1,null]`,
		},
		{
			name:  "an explicit index overwrites in place",
			mode:  Overwritr,
			spec:  `{"[0]":"x"}`,
			input: `[1,2]`,
			want:  `["x",2]`,
		},
		{
			name:  "an explicit index pads the list",
			mode:  Definr,
			spec:  `{"[2]":"x"}`,
			input: `[1]`,
			want:  `[1,null,"x"]`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := modifyOnce(t, test.spec, test.input, test.mode)
			if differences := diff.Compare(decode(t, test.want), got); len(differences) != 0 {
				t.Errorf("%s produced %#v, want %s: %+v", test.mode.name(), got, test.want, differences)
			}
		})
	}
}

// TestFunctions covers the three ways a right hand side can reach a function:
// a call with an argument read from the document, a bare "=name" on the value
// being modified, and a list of alternatives where the first to produce a value
// wins.
func TestFunctions(t *testing.T) {
	tests := []struct {
		name  string
		spec  string
		input string
		want  string
	}{
		{
			name:  "an argument is read from the document",
			spec:  `{"a":"=toUpper(@(1,b))"}`,
			input: `{"a":"x","b":"hi"}`,
			want:  `{"a":"HI","b":"hi"}`,
		},
		{
			name:  "a bare call takes the value being modified",
			spec:  `{"a":"=toUpper"}`,
			input: `{"a":"hi"}`,
			want:  `{"a":"HI"}`,
		},
		{
			name:  "an alternative takes over when the first produces nothing",
			spec:  `{"a":["=toInteger('abc')",7]}`,
			input: `{"a":"x"}`,
			want:  `{"a":7}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := modifyOnce(t, test.spec, test.input, Overwritr)
			if differences := diff.Compare(decode(t, test.want), got); len(differences) != 0 {
				t.Errorf("modify produced %#v, want %s: %+v", got, test.want, differences)
			}
		})
	}
}

// TestRefusesToWriteTheDocumentIntoItself: a function with two arguments answers
// with the list of those arguments, so a call can produce a container that holds
// the document being modified. Storing it under a key of that document would
// leave the document containing itself, which JSON cannot express and the
// reference implementation cannot serialise (S21). The result counts as one the
// function could not produce, and the key keeps what it had.
func TestRefusesToWriteTheDocumentIntoItself(t *testing.T) {
	got := modifyOnce(t, `{"lower":{"leading":"=toLower(@2, 'x')"}}`, `{"lower":{"leading":"tuna"}}`, Overwritr)

	want := `{"lower":{"leading":"tuna"}}`
	if differences := diff.Compare(decode(t, want), got); len(differences) != 0 {
		t.Errorf("modify produced %#v, want %s: %+v", got, want, differences)
	}
	if _, err := json.Marshal(got); err != nil {
		t.Errorf("the document cannot be written as JSON: %v", err)
	}
}

// TestALiteralContainerIsCopied: a right hand side the spec wrote down as an
// array or an object is a value to write, and what is written is a copy of it.
// Written as it stands, the document, the compiled spec and every other document
// from the same transform would be one container: a change to one result would
// show up in the next, and a spec that is shared by every call would change under
// the calls. The documented concurrency contract is that a compiled transform
// keeps its spec read only.
func TestALiteralContainerIsCopied(t *testing.T) {
	tests := []struct {
		name string
		spec string
		want string
	}{
		{name: "an empty array", spec: `{"a":[]}`, want: `{"a":[]}`},
		{name: "an empty object", spec: `{"a":{}}`, want: `{"a":{}}`},
		{name: "a container inside a list of alternatives", spec: `{"a":[[1,2]]}`, want: `{"a":[1,2]}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			specTree := decode(t, test.spec)
			transformer, err := New(specTree, Overwritr)
			if err != nil {
				t.Fatalf("compiling %s: %v", test.spec, err)
			}

			first := transformer.Transform(decode(t, `{}`), nil)
			if differences := diff.Compare(decode(t, test.want), first); len(differences) != 0 {
				t.Fatalf("first call produced %#v, want %s: %+v", first, test.want, differences)
			}
			changeLiteral(t, first)

			second := transformer.Transform(decode(t, `{}`), nil)
			if differences := diff.Compare(decode(t, test.want), second); len(differences) != 0 {
				t.Errorf("a second call produced %#v, want %s: %+v", second, test.want, differences)
			}
			if differences := diff.Compare(decode(t, test.spec), specTree); len(differences) != 0 {
				t.Errorf("the spec became %#v, want %s: %+v", specTree, test.spec, differences)
			}
		})
	}
}

// changeLiteral edits what "a" holds, the way a caller or a later step of a chain
// may, so that a copy is told from a share.
func changeLiteral(t *testing.T, document any) {
	t.Helper()
	value, _ := document.(*doc.Object).Get("a")
	switch typed := value.(type) {
	case *doc.Array:
		typed.Append("changed")
	case *doc.Object:
		typed.Set("changed", true)
	default:
		t.Fatalf("a holds %T, want a container", value)
	}
}

// TestTheRegexDialect holds the two regular expression dialects apart. A spec
// that needs a construct RE2 does not have is refused while it is compiled, so
// that the failure is at load time rather than a key that quietly keeps its old
// value. A pattern that is merely malformed is not refused: the reference
// implementation accepts that spec and writes nothing when it runs, and so does
// this one. A replacement is read in Java's syntax, where "$1bc" is a group
// reference followed by two letters.
func TestTheRegexDialect(t *testing.T) {
	t.Run("a literal pattern outside the shared subset is refused", func(t *testing.T) {
		_, err := New(decode(t, `{"a":"=split('(?<=-)', @(1,b))"}`), Overwritr)
		if err == nil {
			t.Fatal("compiled a spec holding a lookbehind")
		}
		if !strings.Contains(err.Error(), "javaregex") {
			t.Errorf("refused it with %v, want the dialect named", err)
		}
	})

	t.Run("a malformed pattern writes nothing and is not a spec error", func(t *testing.T) {
		got := modifyOnce(t, `{"a":"=split('[abc', @(1,b))"}`, `{"a":"mine","b":"x"}`, Overwritr)
		if differences := diff.Compare(decode(t, `{"a":"mine","b":"x"}`), got); len(differences) != 0 {
			t.Errorf("modify produced %#v: %+v", got, differences)
		}
	})

	t.Run("the replacement uses Java group references", func(t *testing.T) {
		got := modifyOnce(t, `{"a":"=replaceAll(@(1,b),'(a)-(b)','$2-$1')"}`, `{"a":"x","b":"a-b"}`, Overwritr)
		if differences := diff.Compare(decode(t, `{"a":"b-a","b":"a-b"}`), got); len(differences) != 0 {
			t.Errorf("modify produced %#v: %+v", got, differences)
		}
	})

	t.Run("a group reference followed by letters stays a reference", func(t *testing.T) {
		// Go would read "$1bc" as a group called "1bc"; Java reads group one.
		got := modifyOnce(t, `{"a":"=replaceAll(@(1,b),'(a)','$1bc')"}`, `{"a":"x","b":"a"}`, Overwritr)
		if differences := diff.Compare(decode(t, `{"a":"abc","b":"a"}`), got); len(differences) != 0 {
			t.Errorf("modify produced %#v: %+v", got, differences)
		}
	})
}

// TestRejectsBadSpecs: a spec the reference implementation refuses has to be
// refused while it is compiled, not on the first document that arrives.
func TestRejectsBadSpecs(t *testing.T) {
	tests := []struct {
		name string
		spec string
	}{
		{"a spec has to be a map", `[1]`},
		{"a reference cannot be written to", `{"&":"x"}`},
		{"two keys cannot name the same thing", `{"a":"x","a|a":"y"}`},
		{"an array on the left has to name one index", `{"[]":"x"}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := New(decode(t, test.spec), Overwritr); err == nil {
				t.Fatalf("compiled %s, want an error", test.spec)
			}
		})
	}
}

// shout upper-cases its first argument, so that a test can see a supplied
// function run. It reports "no value" for anything that is not a string.
func shout(args []any) (any, bool) {
	if len(args) == 0 {
		return nil, false
	}
	text, ok := args[0].(string)
	if !ok {
		return nil, false
	}
	return strings.ToUpper(text), true
}

// noValue is a function that never produces anything.
func noValue([]any) (any, bool) { return nil, false }

var (
	testFunctionsOnce sync.Once
	duplicatePanic    any
)

// registerTestFunctions installs the functions these tests call. Registering a
// name twice panics, so it runs once however many times the package is tested;
// the duplicate attempt is made here and its panic kept for the test to assert.
func registerTestFunctions() {
	testFunctionsOnce.Do(func() {
		RegisterFunction("modifierTestShout", shout)
		RegisterFunction("modifierTestTwice", noValue)
		duplicatePanic = catchPanic(func() {
			RegisterFunction("modifierTestTwice", noValue)
		})
	})
}

// catchPanic runs fn and returns what it panicked with, or nil.
func catchPanic(fn func()) (recovered any) {
	defer func() { recovered = recover() }()
	fn()
	return
}

// TestRegisterFunction covers the door into the function table: a caller can
// add a function, and the names that already mean something stay put.
func TestRegisterFunction(t *testing.T) {
	registerTestFunctions()

	t.Run("a supplied function is called by name", func(t *testing.T) {
		got := modifyOnce(t, `{"a":"=modifierTestShout"}`, `{"a":"hi"}`, Overwritr)
		if differences := diff.Compare(decode(t, `{"a":"HI"}`), got); len(differences) != 0 {
			t.Errorf("modify produced %#v, want the supplied function's answer: %+v", got, differences)
		}
	})

	t.Run("a supplied function can report no value", func(t *testing.T) {
		got := modifyOnce(t, `{"a":"=modifierTestShout"}`, `{"a":1}`, Overwritr)
		if differences := diff.Compare(decode(t, `{"a":1}`), got); len(differences) != 0 {
			t.Errorf("modify produced %#v, want the original: %+v", got, differences)
		}
	})

	t.Run("a stock function cannot be replaced", func(t *testing.T) {
		if catchPanic(func() { RegisterFunction("toUpper", shout) }) == nil {
			t.Error("replacing a stock function was allowed")
		}
	})

	t.Run("a name cannot be registered twice", func(t *testing.T) {
		if duplicatePanic == nil {
			t.Error("registering the same name twice was allowed")
		}
	})

	t.Run("an empty name is refused", func(t *testing.T) {
		if catchPanic(func() { RegisterFunction("", shout) }) == nil {
			t.Error("an empty name was accepted")
		}
	})

	t.Run("a nil function is refused", func(t *testing.T) {
		if catchPanic(func() { RegisterFunction("modifierTestNil", nil) }) == nil {
			t.Error("a nil function was accepted")
		}
	})
}
