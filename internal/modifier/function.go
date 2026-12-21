package modifier

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/javaregex"
	"github.com/emmansun/golt/internal/pathelement"
	"github.com/emmansun/golt/internal/traversr"
)

// function is one stock function: it takes the evaluated arguments and returns
// the value to write, or nothing when it cannot make one. A function never
// reports an error, because the reference implementation swallows every
// exception a function raises and treats it as "no value".
type function func(args []any) optional

// baseFunction is Function.BaseFunction: no argument is nothing, one argument is
// a list to walk or a value to convert, and more than one is a list.
func baseFunction(list func(args []any) optional, single func(arg any) optional) function {
	return func(args []any) optional {
		switch {
		case len(args) == 0:
			return absent()
		case len(args) == 1:
			switch typed := args[0].(type) {
			case *doc.Array:
				if typed.Len() == 0 {
					return absent()
				}
				return list(typed.Items())
			case nil:
				return absent()
			}
			return single(args[0])
		}
		return list(args)
	}
}

// singleFunction converts each element of a list, and keeps the element that
// could not be converted.
func singleFunction(single func(arg any) optional) function {
	return baseFunction(func(items []any) optional {
		converted := make([]any, len(items))
		for index, item := range items {
			if value := single(item); value.present {
				converted[index] = value.value
			} else {
				converted[index] = item
			}
		}
		return present(arrayOf(converted))
	}, single)
}

// listFunction only works on a list.
func listFunction(list func(args []any) optional) function {
	return baseFunction(list, func(any) optional { return absent() })
}

// squashFunction is Function.SquashFunction: the input is one list or one map,
// and a list is passed on as it stands rather than walked.
func squashFunction(single func(arg any) optional) function {
	return func(args []any) optional {
		switch {
		case len(args) == 0:
			return absent()
		case len(args) == 1:
			switch typed := args[0].(type) {
			case *doc.Array:
				if typed.Len() == 0 {
					return absent()
				}
				return single(typed)
			case nil:
				return absent()
			}
			return single(args[0])
		}
		return single(arrayOf(args))
	}
}

// argDrivenFunction is Function.ArgDrivenFunction: the first argument is the
// special one, and the rest are the input.
func argDrivenFunction(accepts func(arg any) bool, list func(special any, args []any) optional, single func(special, arg any) optional) function {
	return func(args []any) optional {
		if len(args) == 1 {
			if array, ok := args[0].(*doc.Array); ok {
				args = array.Items()
			}
		}
		if len(args) < 2 || !accepts(args[0]) {
			return absent()
		}
		special := args[0]
		if len(args) == 2 {
			if array, ok := args[1].(*doc.Array); ok {
				return list(special, array.Items())
			}
			return single(special, args[1])
		}
		return list(special, args[1:])
	}
}

// argDrivenSingleFunction converts each element of a list, and keeps the element
// that could not be converted.
func argDrivenSingleFunction(accepts func(arg any) bool, single func(special, arg any) optional) function {
	return argDrivenFunction(accepts, func(special any, args []any) optional {
		converted := make([]any, len(args))
		for index, item := range args {
			if value := single(special, item); value.present {
				converted[index] = value.value
			} else {
				converted[index] = item
			}
		}
		return present(arrayOf(converted))
	}, single)
}

// argDrivenListFunction only works on a list.
func argDrivenListFunction(accepts func(arg any) bool, list func(special any, args []any) optional) function {
	return argDrivenFunction(accepts, list, func(any, any) optional { return absent() })
}

// isString reports whether the value is the special argument a string driven
// function wants.
func isString(value any) bool {
	_, ok := value.(string)
	return ok
}

// integerArgument returns the Integer an argument holds. Only a JSON integer
// counts: the reference implementation casts the argument to Integer and lets
// the cast fail, so a Long or a Double is not an integer here.
func integerArgument(value any) (int, bool) {
	literal, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	parsed, ok := numberOfLiteral(string(literal))
	if !ok || parsed.kind != numInt {
		return 0, false
	}
	return int(parsed.i), true
}

// doubleArgument returns the Double an argument holds.
func doubleArgument(value any) (float64, bool) {
	literal, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	parsed, ok := numberOfLiteral(string(literal))
	if !ok || parsed.kind != numDouble {
		return 0, false
	}
	return parsed.f, true
}

// longArgument returns the Long an argument holds.
func longArgument(value any) (int64, bool) {
	literal, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	parsed, ok := numberOfLiteral(string(literal))
	if !ok || parsed.kind != numLong {
		return 0, false
	}
	return parsed.i, true
}

// isInteger reports whether the value is the special argument a function that
// counts an Integer wants.
func isInteger(value any) bool {
	_, ok := integerArgument(value)
	return ok
}

// evaluator produces the value of one right hand side entry.
type evaluator struct {
	// fn is nil when the entry is an argument rather than a function call. It is
	// also nil for a function name the registry does not know, which the
	// reference implementation quietly treats as "return the first argument".
	fn function
	// name is the function name the spec spelled, kept even when fn is nil so a
	// trace can report the call and lint can report the unknown name.
	name string
	args []argument
}

// evaluate is FunctionEvaluator.evaluate. Every failure is "no value": a
// function that cannot work with what it was given writes nothing.
func (e evaluator) evaluate(input optional, walked *pathelement.WalkedPath, context *doc.Object, rule int) optional {
	if e.fn == nil {
		if len(e.args) == 0 {
			return absent()
		}
		return e.args[0].evaluate(walked, context)
	}
	var args []any
	switch len(e.args) {
	case 0:
		if input.present {
			args = []any{input.value}
		}
	case 1:
		value := e.args[0].evaluate(walked, context)
		if value.present {
			args = []any{value.value}
		}
	default:
		args = make([]any, len(e.args))
		for index, arg := range e.args {
			args[index] = arg.evaluate(walked, context).value
		}
	}
	result := e.fn(args)
	if e.name != "" {
		if recorder := walked.Recorder(); recorder != nil {
			recorder.Call(rule, e.name, args, result.value, result.present)
		}
	}
	return result
}

// argKind is where an argument takes its value from.
type argKind int

const (
	literalArg argKind = iota
	contextArg
	selfArg
)

// argument is one evaluated function argument, or the whole right hand side of
// an entry that is not a call.
type argument struct {
	kind       argKind
	traversal  *pathelement.Traversal // a "^" lookup, read from the context
	transposer pathelement.Transposer // an "@" lookup, read from the document
	value      any                    // a literal

	// copied marks a literal the spec wrote down as an object or an array.
	// Writing it as it is would make the document, the spec and every other
	// document from the same spec one container.
	copied bool
}

func (a argument) evaluate(walked *pathelement.WalkedPath, context *doc.Object) optional {
	switch a.kind {
	case contextArg:
		value, ok := a.traversal.Read(context, walked)
		if !ok {
			return absent()
		}
		return present(value)
	case selfArg:
		value, ok := a.transposer.ObjectEvaluate(walked)
		if !ok {
			return absent()
		}
		return present(value)
	}
	if a.copied {
		return present(doc.Clone(a.value))
	}
	return present(a.value)
}

// newEvaluator compiles one right hand side entry.
func newEvaluator(rhs string) (evaluator, error) {
	if !strings.HasPrefix(rhs, "=") {
		arg, err := newArgument(rhs, false)
		if err != nil {
			return evaluator{}, err
		}
		return evaluator{args: []argument{arg}}, nil
	}
	// "=abs" calls the function with the value being modified.
	if !strings.Contains(rhs, "(") && !strings.HasSuffix(rhs, ")") {
		name := rhs[1:]
		return evaluator{fn: lookupFunction(name), name: name}, nil
	}
	parts, err := parseFunctionArgs(rhs[1:])
	if err != nil {
		return evaluator{}, err
	}
	node := evaluator{fn: lookupFunction(parts[0]), name: parts[0]}
	for _, text := range parts[1:] {
		arg, err := newArgument(text, true)
		if err != nil {
			return evaluator{}, err
		}
		node.args = append(node.args, arg)
	}
	if err := checkPatterns(parts[0], node.args); err != nil {
		return evaluator{}, err
	}
	return node, nil
}

// checkPatterns refuses the regular expression arguments a spec spells out when
// they use syntax java.util.regex has and RE2 does not.
//
// Only the dialect is checked here. A pattern that is simply malformed is a
// transform-time failure in the reference implementation too, and there it
// means "no value" rather than a spec error; the same gate runs when the
// transform asks, so a pattern read from the document gets the same answer.
func checkPatterns(name string, args []argument) error {
	switch name {
	case "split":
		return checkPattern(args, 0)
	case "replaceAll":
		return checkPattern(args, 1)
	}
	return nil
}

func checkPattern(args []argument, index int) error {
	text, ok := literalText(args, index)
	if !ok {
		return nil
	}
	return javaregex.Unsupported(text)
}

// literalText is the argument at index, when it is a string the spec wrote down
// rather than a path to look up when the document arrives.
func literalText(args []argument, index int) (string, bool) {
	if index >= len(args) || args[index].kind != literalArg {
		return "", false
	}
	text, ok := args[index].value.(string)
	return text, ok
}

// literalEvaluator returns the value from the spec itself, whatever its type.
//
// A container is copied on the way out, once per call. The compiled spec is read
// only -- one transform may serve documents concurrently -- and a caller owns the
// document it gets back, including the parts of it that came from the spec. See
// doc.Clone, which defaultr uses for the same reason.
func literalEvaluator(value any) evaluator {
	arg := argument{value: value}
	switch value.(type) {
	case *doc.Object, *doc.Array:
		arg.copied = true
	}
	return evaluator{args: []argument{arg}}
}

// newArgument compiles one argument. A "^^" or an "@" is looked up when the
// value is needed; everything else is taken as written, and a function argument
// is parsed for its type first.
func newArgument(text string, forFunction bool) (argument, error) {
	switch {
	case strings.HasPrefix(text, "^"):
		traversal, err := newTraversal(text[1:])
		if err != nil {
			return argument{}, err
		}
		return argument{kind: contextArg, traversal: traversal}, nil
	case strings.HasPrefix(text, "@"):
		traversal, err := newTraversal(text)
		if err != nil {
			return argument{}, err
		}
		transposer, ok := traversal.LastTransposer()
		if !ok {
			return argument{}, errors.New("Expected @ path element here")
		}
		return argument{kind: selfArg, transposer: transposer}, nil
	}
	return literalArgument(text, forFunction), nil
}

// literalArgument is FunctionArg.forLiteral: an empty argument is null, quotes
// are stripped, "true" and "false" are booleans, and anything numeric is a
// number. A right hand side that is not a function argument is taken as it
// stands.
func literalArgument(text string, parse bool) argument {
	if !parse {
		return argument{value: text}
	}
	switch {
	case text == "":
		return argument{value: nil}
	case len(text) >= 2 && strings.HasPrefix(text, "'") && strings.HasSuffix(text, "'"):
		return argument{value: text[1 : len(text)-1]}
	case strings.EqualFold(text, "true"), strings.EqualFold(text, "false"):
		return argument{value: strings.EqualFold(text, "true")}
	}
	if parsed, ok := toNumber(text); ok {
		return argument{value: parsed.literal()}
	}
	return argument{value: text}
}

// newTraversal builds the read path a function argument names. The reference
// implementation anchors every one of them on the root of the context wrapper,
// so a relative path would be read from the wrong place.
func newTraversal(dotNotation string) (*pathelement.Traversal, error) {
	path := rootKey
	if strings.TrimSpace(dotNotation) != "" {
		path = rootKey + "." + dotNotation
	}
	return pathelement.NewTraversal(path, traversr.Simple{})
}

// parseFunctionArgs splits "name(a,b)" into its name and its arguments, keeping
// commas that sit inside parentheses or quotes with the argument they belong to.
func parseFunctionArgs(text string) ([]string, error) {
	opening := strings.IndexByte(text, '(')
	if opening < 0 {
		return nil, fmt.Errorf("function call %q has no argument list", text)
	}
	if len(text) < opening+2 {
		return nil, fmt.Errorf("function call %q has an unclosed argument list", text)
	}
	parts := make([]string, 0, 4)
	parts = append(parts, text[:opening])
	body := text[opening+1 : len(text)-1]
	var current strings.Builder
	brackets := false
	quoted := false
	for index := 0; index < len(body); index++ {
		switch c := body[index]; c {
		case '(':
			if !quoted {
				brackets = true
			}
			current.WriteByte(c)
		case ')':
			if !quoted {
				brackets = false
			}
			current.WriteByte(c)
		case '\'':
			quoted = !quoted
			current.WriteByte(c)
		case ',':
			if !brackets && !quoted {
				parts = append(parts, strings.TrimSpace(current.String()))
				current.Reset()
				continue
			}
			current.WriteByte(c)
		default:
			current.WriteByte(c)
		}
	}
	return append(parts, strings.TrimSpace(current.String())), nil
}
