package lift

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/emmansun/golt/internal/pathelement"
)

// forbiddenPathChars mirrors the characters mapping table path segments may
// not contain. A shift or modify spec key that is not a plain table key and is
// not the wildcard "*" cannot be lifted.
const forbiddenPathChars = `.*@$&[]|#?\',()"`

// validPathKey reports whether key can be one literal segment of a mapping
// table path.
func validPathKey(key string) bool {
	if key == "" {
		return false
	}
	if strings.ContainsAny(key, forbiddenPathChars) {
		return false
	}
	return strings.IndexFunc(key, unicode.IsSpace) < 0
}

// liftError carries a rejection code with the readable reason.
type liftError struct {
	code   string
	reason string
}

func (e *liftError) Error() string { return e.reason }

func errAt(code, format string, args ...any) *liftError {
	return &liftError{code: code, reason: fmt.Sprintf(format, args...)}
}

// pathSegment is one segment of a parsed table path: a literal key or an array
// wildcard.
type pathSegment struct {
	key      string
	wildcard bool
}

// tablePath is a validated mapping table path in the form the compiler builds
// for rules: the raw dot path, its segments and the wildcard reference of each
// wildcard counted from the leaf (the leaf itself is 0, its parent 1, and so
// on).
type tablePath struct {
	raw       string
	segments  []pathSegment
	wildcards int
	refs      []int
}

// makePath validates segments and assembles the raw path and wildcard refs.
func makePath(segments []pathSegment) (tablePath, error) {
	if len(segments) == 0 {
		return tablePath{}, errAt(CodeUnsupportedPath, "path is empty")
	}
	if segments[0].wildcard {
		return tablePath{}, errAt(CodeUnsupportedPath, "a table path must start with a literal key")
	}
	var builder strings.Builder
	wildcards := 0
	for index, seg := range segments {
		if seg.wildcard {
			builder.WriteString("[]")
			wildcards++
			continue
		}
		if !validPathKey(seg.key) {
			return tablePath{}, errAt(CodeUnsupportedPath, "path segment %q contains a reserved character or whitespace", seg.key)
		}
		if index > 0 {
			builder.WriteByte('.')
		}
		builder.WriteString(seg.key)
	}
	refs := make([]int, 0, wildcards)
	for index, seg := range segments {
		if seg.wildcard {
			refs = append(refs, len(segments)-1-index)
		}
	}
	return tablePath{
		raw:       builder.String(),
		segments:  segments,
		wildcards: wildcards,
		refs:      refs,
	}, nil
}

// shiftTokensPath converts a shift tree path (keys with "*" standing for a
// wildcard segment) into a table path.
func shiftTokensPath(tokens []string) (tablePath, error) {
	segments := make([]pathSegment, 0, len(tokens))
	for _, token := range tokens {
		if token == "*" {
			segments = append(segments, pathSegment{wildcard: true})
			continue
		}
		if !validPathKey(token) {
			return tablePath{}, errAt(CodeUnsupportedPath, "path segment %q contains a reserved character or whitespace", token)
		}
		segments = append(segments, pathSegment{key: token})
	}
	return makePath(segments)
}

// parseRawPath parses a mapping table path string in the written form, with
// "[]" suffixes on literal keys.
func parseRawPath(raw string) (tablePath, error) {
	if raw == "" {
		return tablePath{}, errAt(CodeUnsupportedPath, "path is empty")
	}
	parts := strings.Split(raw, ".")
	segments := make([]pathSegment, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			return tablePath{}, errAt(CodeUnsupportedPath, "path %q has an empty segment", raw)
		}
		key := part
		wildcards := 0
		for strings.HasSuffix(key, "[]") {
			key = key[:len(key)-2]
			wildcards++
		}
		if key == "" {
			return tablePath{}, errAt(CodeUnsupportedPath, "path %q must name a key before []", raw)
		}
		if !validPathKey(key) {
			return tablePath{}, errAt(CodeUnsupportedPath, "path segment %q contains a reserved character or whitespace", key)
		}
		segments = append(segments, pathSegment{key: key})
		for count := 0; count < wildcards; count++ {
			segments = append(segments, pathSegment{wildcard: true})
		}
	}
	return makePath(segments)
}

// bracketToken is one "[...]" access in a writer path: either "[]" (the auto
// expanding array a collected value is written to) or "[&N]" (a wildcard
// reference).
type bracketToken struct {
	auto bool
	ref  int
}

// parseBracketSuffix parses zero or more bracket accesses.
func parseBracketSuffix(text string) ([]bracketToken, bool) {
	if text == "" {
		return nil, true
	}
	var tokens []bracketToken
	index := 0
	for index < len(text) {
		if text[index] != '[' {
			return nil, false
		}
		end := strings.IndexByte(text[index:], ']')
		if end < 0 {
			return nil, false
		}
		content := text[index+1 : index+end]
		switch {
		case content == "":
			tokens = append(tokens, bracketToken{auto: true})
		case strings.HasPrefix(content, "&") && digitsOnly(content[1:]):
			value, err := strconv.Atoi(content[1:])
			if err != nil {
				return nil, false
			}
			tokens = append(tokens, bracketToken{ref: value})
		default:
			return nil, false
		}
		index += end + 1
	}
	return tokens, true
}

func digitsOnly(text string) bool {
	if text == "" {
		return false
	}
	for index := 0; index < len(text); index++ {
		if text[index] < '0' || text[index] > '9' {
			return false
		}
	}
	return true
}

// argClass is how one function source argument relates to the target's array
// wildcards, matching the mapping compiler's classification.
type argClass int

const (
	classAligned argClass = iota
	classBroadcast
	classCollect
)

func (c argClass) String() string {
	switch c {
	case classAligned:
		return "aligned"
	case classBroadcast:
		return "broadcast"
	case classCollect:
		return "collect"
	}
	return "unknown"
}

// classifyArgument classifies a source path against a target path.
func classifyArgument(from, to tablePath) (argClass, error) {
	switch {
	case from.wildcards == to.wildcards:
		return classAligned, nil
	case from.wildcards == 0 && to.wildcards > 0:
		return classBroadcast, nil
	case from.wildcards > 0 && to.wildcards == 0:
		return classCollect, nil
	}
	return classAligned, errAt(CodeAmbiguousShape, "source %q has %d [] and target %q has %d; their wildcards cannot be aligned, broadcast or collected",
		from.raw, from.wildcards, to.raw, to.wildcards)
}

// decodeWriter parses one shift right hand side writer path the compiler
// produces for a source path and a wildcard reference offset. It returns the
// target path the writer names. With allowAggregation a writer ending in "[]"
// stands for a source with wildcards writing into a target without any; a
// lookup writer must carry the same number of wildcards as its source.
func decodeWriter(writer string, from tablePath, offset int, allowAggregation bool) (tablePath, error) {
	if writer == "" {
		return tablePath{}, errAt(CodeUnsupportedPath, "empty writer path")
	}
	var segments []pathSegment
	var refs []int
	autoCount := 0
	index := 0
	expectLiteral := true
	for index < len(writer) {
		if expectLiteral {
			start := index
			for index < len(writer) && writer[index] != '[' && writer[index] != '.' {
				index++
			}
			literal := writer[start:index]
			if literal == "" {
				return tablePath{}, errAt(CodeUnsupportedPath, "writer %q has an empty path segment", writer)
			}
			if !validPathKey(literal) {
				return tablePath{}, errAt(CodeUnsupportedPath, "writer %q uses path segment %q with a reserved character or whitespace", writer, literal)
			}
			segments = append(segments, pathSegment{key: literal})
			for index < len(writer) && writer[index] == '[' {
				end := strings.IndexByte(writer[index:], ']')
				if end < 0 {
					return tablePath{}, errAt(CodeUnsupportedPath, "writer %q has an unclosed bracket", writer)
				}
				content := writer[index+1 : index+end]
				index += end + 1
				switch {
				case content == "":
					autoCount++
					if index != len(writer) {
						return tablePath{}, errAt(CodeUnsupportedPath, "writer %q uses [] before the end of the path", writer)
					}
				case strings.HasPrefix(content, "&") && digitsOnly(content[1:]):
					value, err := strconv.Atoi(content[1:])
					if err != nil {
						return tablePath{}, errAt(CodeUnsupportedPath, "writer %q has an invalid wildcard reference", writer)
					}
					refs = append(refs, value)
					segments = append(segments, pathSegment{wildcard: true})
				default:
					return tablePath{}, errAt(CodeUnsupportedPath, "writer %q uses unsupported bracket expression [%s]", writer, content)
				}
			}
		}
		if index < len(writer) {
			if writer[index] != '.' {
				return tablePath{}, errAt(CodeUnsupportedPath, "writer %q has unexpected character %q", writer, writer[index])
			}
			index++
			if index == len(writer) {
				return tablePath{}, errAt(CodeUnsupportedPath, "writer %q ends with a dot", writer)
			}
			expectLiteral = true
		}
	}
	if autoCount > 0 {
		if autoCount > 1 || len(refs) > 0 {
			return tablePath{}, errAt(CodeAmbiguousShape, "writer %q mixes array collection with wildcard references", writer)
		}
		if !allowAggregation {
			return tablePath{}, errAt(CodeAmbiguousShape, "writer %q collects array wildcards where an aligned target is required", writer)
		}
		if from.wildcards == 0 {
			return tablePath{}, errAt(CodeAmbiguousShape, "writer %q appends [] although source %q has no array wildcards", writer, from.raw)
		}
	} else if len(refs) > 0 {
		if len(refs) != from.wildcards {
			return tablePath{}, errAt(CodeAmbiguousShape, "writer %q has %d wildcard references but source %q has %d", writer, len(refs), from.raw, from.wildcards)
		}
		for position, ref := range refs {
			if ref != from.refs[position]+offset {
				return tablePath{}, errAt(CodeAmbiguousShape, "writer %q references wildcard &%d where source %q expects &%d at offset %d",
					writer, ref, from.raw, from.refs[position]+offset, offset)
			}
		}
	} else if from.wildcards > 0 {
		return tablePath{}, errAt(CodeAmbiguousShape, "writer %q writes a wildcard source %q to a target without [] or an array collection", writer, from.raw)
	}
	target, err := makePath(segments)
	if err != nil {
		return tablePath{}, err
	}
	return target, nil
}

// tempWriterKind names the compiler temporary writer a string matched.
type tempWriterKind int

const (
	tempNone tempWriterKind = iota
	tempStash
	tempPlaceholderTop
	tempPlaceholderHolder
)

// tempWriterMatch is one classified compiler temporary writer.
type tempWriterMatch struct {
	kind      tempWriterKind
	tempKey   string
	rule      int
	arg       int
	suffix    []bracketToken
	parent    string // writer prefix before the holder for tempPlaceholderHolder
	holderKey string // holder member name for tempPlaceholderHolder
}

// isTempBase reports whether name is a compiler temporary root key:
// "_golt_mapping" followed only by underscores.
func isTempBase(name string) bool {
	const base = "_golt_mapping"
	if !strings.HasPrefix(name, base) {
		return false
	}
	for index := len(base); index < len(name); index++ {
		if name[index] != '_' {
			return false
		}
	}
	return true
}

// matchTempWriter classifies a writer string against the compiler's temporary
// path shapes.
func matchTempWriter(writer string) tempWriterMatch {
	// Stash: <temp>.r<rule>.a<arg>[suffix]
	// Top-level placeholder: <temp>.p<rule>
	if baseEnd := strings.IndexAny(writer, "[."); baseEnd > 0 {
		first := writer[:baseEnd]
		if isTempBase(first) && baseEnd < len(writer) && writer[baseEnd] == '.' {
			rest := writer[baseEnd+1:]
			bracketStart := strings.IndexByte(rest, '[')
			pathPart := rest
			suffixText := ""
			if bracketStart >= 0 {
				pathPart = rest[:bracketStart]
				suffixText = rest[bracketStart:]
			}
			parts := strings.Split(pathPart, ".")
			if len(parts) == 2 && strings.HasPrefix(parts[0], "r") && digitsOnly(parts[0][1:]) &&
				strings.HasPrefix(parts[1], "a") && digitsOnly(parts[1][1:]) {
				suffix, ok := parseBracketSuffix(suffixText)
				if !ok {
					return tempWriterMatch{}
				}
				rule, err1 := strconv.Atoi(parts[0][1:])
				arg, err2 := strconv.Atoi(parts[1][1:])
				if err1 != nil || err2 != nil {
					return tempWriterMatch{}
				}
				return tempWriterMatch{kind: tempStash, tempKey: first, rule: rule, arg: arg, suffix: suffix}
			}
			if len(parts) == 1 && suffixText == "" && strings.HasPrefix(parts[0], "p") && digitsOnly(parts[0][1:]) {
				rule, err := strconv.Atoi(parts[0][1:])
				if err != nil {
					return tempWriterMatch{}
				}
				return tempWriterMatch{kind: tempPlaceholderTop, tempKey: first, rule: rule}
			}
		}
	}
	// Holder placeholder: <parent>.<temp>_p<rule>
	lastDot := strings.LastIndexByte(writer, '.')
	if lastDot > 0 {
		last := writer[lastDot+1:]
		if strings.HasPrefix(last, "_golt_mapping") {
			trimmed := strings.TrimRight(last, "0123456789")
			if strings.HasSuffix(trimmed, "_p") {
				base := trimmed[:len(trimmed)-2]
				digits := last[len(trimmed):]
				if isTempBase(base) && digits != "" {
					rule, err := strconv.Atoi(digits)
					if err == nil {
						return tempWriterMatch{
							kind:      tempPlaceholderHolder,
							tempKey:   base,
							rule:      rule,
							parent:    writer[:lastDot],
							holderKey: last,
						}
					}
				}
			}
		}
	}
	return tempWriterMatch{}
}

// stashWriterPath computes the shift writer the compiler uses to stash one
// function source argument.
func stashWriterPath(tempKey string, rule, arg int, from tablePath, class argClass, offset int) string {
	path := tempKey + ".r" + strconv.Itoa(rule) + ".a" + strconv.Itoa(arg)
	switch class {
	case classAligned:
		if from.wildcards > 0 {
			for _, ref := range from.refs {
				path += "[&" + strconv.Itoa(ref+offset) + "]"
			}
		}
	case classCollect:
		path += "[]"
	}
	return path
}

// readWriterPath computes the temporary path a modify expression reads one
// source argument from.
func readWriterPath(tempKey string, rule, arg int, to tablePath, class argClass) string {
	path := tempKey + ".r" + strconv.Itoa(rule) + ".a" + strconv.Itoa(arg)
	if class == classAligned && to.wildcards > 0 {
		for _, ref := range to.refs {
			path += "[&" + strconv.Itoa(ref) + "]"
		}
	}
	return path
}

// placeholderWriterPath computes the placeholder writer a rule creates the
// target ancestors with, and the remove tree path that cleans the holder up
// when the target has a parent. offset is 1 for stock lookup rules and 0 for
// runtime lookups.
func placeholderWriterPath(tempKey string, rule int, from, to tablePath, offset int) (string, []string, error) {
	parent := to.segments[:len(to.segments)-1]
	if len(parent) == 0 {
		return tempKey + ".p" + strconv.Itoa(rule), nil, nil
	}
	if to.wildcards != from.wildcards {
		return "", nil, errAt(CodeAmbiguousShape, "target %q has %d [] and source %q has %d; a lookup needs the same number",
			to.raw, to.wildcards, from.raw, from.wildcards)
	}
	var builder strings.Builder
	removal := make([]string, 0, len(parent)+1)
	wildcard := 0
	for index, seg := range parent {
		if seg.wildcard {
			if wildcard >= len(from.refs) {
				return "", nil, errAt(CodeAmbiguousShape, "target %q has more [] than source %q", to.raw, from.raw)
			}
			builder.WriteString("[&")
			builder.WriteString(strconv.Itoa(from.refs[wildcard] + offset))
			builder.WriteString("]")
			wildcard++
			removal = append(removal, "*")
			continue
		}
		if index > 0 {
			builder.WriteByte('.')
		}
		builder.WriteString(seg.key)
		removal = append(removal, seg.key)
	}
	holder := tempKey + "_p" + strconv.Itoa(rule)
	builder.WriteByte('.')
	builder.WriteString(holder)
	removal = append(removal, holder)
	return builder.String(), removal, nil
}

// unescapeKey removes one level of backslash escaping, the transformation both
// escapeStockLiteralKey and escapeStockHashValue invert.
func unescapeKey(text string) string {
	var builder strings.Builder
	for index := 0; index < len(text); index++ {
		if text[index] == '\\' && index+1 < len(text) {
			index++
			builder.WriteByte(text[index])
			continue
		}
		builder.WriteByte(text[index])
	}
	return builder.String()
}

// validFunctionName reports whether name can stand between "=" and "(" in a
// modifier expression.
func validFunctionName(name string) bool {
	if name == "" {
		return false
	}
	for position, r := range name {
		if r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (position > 0 && r >= '0' && r <= '9') {
			continue
		}
		return false
	}
	return true
}

// parsedArg is one argument of a parsed function expression: either a scalar
// constant or a reference to a temporary stash path.
type parsedArg struct {
	isSource    bool
	value       any
	rule        int
	argIndex    int
	readPath    string
	hasReadRefs bool
	hasReadAuto bool
}

// parsedExpr is one parsed modify expression.
type parsedExpr struct {
	fn          string
	shorthand   bool
	arguments   []parsedArg
	hasArgs     bool
	runtime     bool
	rule        int
	hasRule     bool
	sourceCount int
}

// splitArguments splits a modifier argument list on top-level commas,
// respecting parentheses and single-quoted strings.
func splitArguments(text string) ([]string, bool) {
	if text == "" {
		// "=fn()" is the call with one null constant argument.
		return []string{""}, true
	}
	var args []string
	depth := 0
	inQuote := false
	start := 0
	for index := 0; index < len(text); index++ {
		switch text[index] {
		case '\'':
			inQuote = !inQuote
		case '(':
			if !inQuote {
				depth++
			}
		case ')':
			if !inQuote {
				depth--
				if depth < 0 {
					return nil, false
				}
			}
		case ',':
			if !inQuote && depth == 0 {
				args = append(args, text[start:index])
				start = index + 1
			}
		}
	}
	if inQuote || depth != 0 {
		return nil, false
	}
	args = append(args, text[start:])
	return args, true
}

// validNumberText reports whether text is a JSON number literal with an
// optional leading minus, the form mapping table constants use.
func validNumberText(text string) bool {
	if text == "" {
		return false
	}
	first := text[0]
	if first != '-' && (first < '0' || first > '9') {
		return false
	}
	return json.Valid([]byte(text))
}

// parseExpression parses one modify-overwrite-beta expression. It returns a
// *liftError when the expression is outside the lifted subset.
func parseExpression(text string, to tablePath) (*parsedExpr, error) {
	if !strings.HasPrefix(text, "=") {
		return nil, errAt(CodeUnsupportedExpression, "expression %q does not start with =", text)
	}
	body := text[1:]
	expr := &parsedExpr{rule: -1}
	if !strings.Contains(body, "(") {
		if !validFunctionName(body) {
			return nil, errAt(CodeUnsupportedExpression, "expression %q is not a function name", text)
		}
		expr.fn = body
		expr.shorthand = true
		return expr, nil
	}
	open := strings.IndexByte(body, '(')
	if !strings.HasSuffix(body, ")") {
		return nil, errAt(CodeUnsupportedExpression, "expression %q is not closed", text)
	}
	name := body[:open]
	if !validFunctionName(name) {
		return nil, errAt(CodeUnsupportedExpression, "expression %q has an invalid function name", text)
	}
	expr.fn = name
	expr.hasArgs = true
	inner := body[open+1 : len(body)-1]
	parts, ok := splitArguments(inner)
	if !ok {
		return nil, errAt(CodeUnsupportedExpression, "expression %q has unbalanced arguments", text)
	}
	for index, part := range parts {
		arg, err := parseExpressionArg(part, index, to)
		if err != nil {
			return nil, err
		}
		if arg.isSource {
			if !expr.hasRule {
				expr.rule = arg.rule
				expr.hasRule = true
			} else if expr.rule != arg.rule {
				return nil, errAt(CodeAmbiguousShape, "expression %q mixes temporary rule numbers %d and %d", text, expr.rule, arg.rule)
			}
			expr.sourceCount++
		}
		expr.arguments = append(expr.arguments, arg)
	}
	if name == "_golt_lookup" { // mapping.LookupFunctionName
		expr.runtime = true
	}
	return expr, nil
}

// parseExpressionArg parses one argument text of a function call.
func parseExpressionArg(text string, position int, to tablePath) (parsedArg, error) {
	if text == "" {
		return parsedArg{value: nil}, nil
	}
	if strings.HasPrefix(text, "'") {
		if len(text) < 2 || !strings.HasSuffix(text, "'") {
			return parsedArg{}, errAt(CodeUnsupportedExpression, "string constant %s is not closed", text)
		}
		inner := text[1 : len(text)-1]
		if strings.ContainsRune(inner, '\'') {
			return parsedArg{}, errAt(CodeUnsupportedExpression, "string constant %s contains a quote", text)
		}
		return parsedArg{value: inner}, nil
	}
	if strings.HasPrefix(text, "@(") {
		if !strings.HasSuffix(text, ")") {
			return parsedArg{}, errAt(CodeUnsupportedExpression, "source argument %s is not closed", text)
		}
		inner := text[2 : len(text)-1]
		comma := strings.IndexByte(inner, ',')
		if comma <= 0 {
			return parsedArg{}, errAt(CodeUnsupportedExpression, "source argument %s is not @(depth,path)", text)
		}
		depthText := inner[:comma]
		pathText := inner[comma+1:]
		if !digitsOnly(depthText) || pathText == "" || strings.Contains(pathText, ",") {
			return parsedArg{}, errAt(CodeUnsupportedExpression, "source argument %s is not @(depth,path)", text)
		}
		depth, err := strconv.Atoi(depthText)
		if err != nil {
			return parsedArg{}, errAt(CodeUnsupportedExpression, "source argument %s has an invalid depth", text)
		}
		if depth != len(to.segments) {
			return parsedArg{}, errAt(CodeAmbiguousShape, "source argument %s reads depth %d but target %q has %d segments", text, depth, to.raw, len(to.segments))
		}
		match := matchTempWriter(pathText)
		if match.kind != tempStash {
			return parsedArg{}, errAt(CodeUnsupportedExpression, "source argument %s does not read a compiler stash path", text)
		}
		arg := parsedArg{
			isSource: true,
			rule:     match.rule,
			argIndex: match.arg,
			readPath: pathText,
		}
		for _, token := range match.suffix {
			if token.auto {
				arg.hasReadAuto = true
			} else {
				arg.hasReadRefs = true
			}
		}
		return arg, nil
	}
	switch text {
	case "true":
		return parsedArg{value: true}, nil
	case "false":
		return parsedArg{value: false}, nil
	}
	if validNumberText(text) {
		return parsedArg{value: json.Number(text)}, nil
	}
	return parsedArg{}, errAt(CodeUnsupportedExpression, "argument %d (%s) is not a scalar constant or source path", position, text)
}

// decodeLegacyLiteralKey decodes one left hand side key of a legacy shift node
// when the shift parser reads it as a plain literal. Keys with an alternation
// bar are refused because shift splits them into several children first.
func decodeLegacyLiteralKey(raw string) (string, bool) {
	if raw == "" || strings.Contains(raw, "|") {
		return "", false
	}
	element, err := pathelement.ParseMatchable(raw)
	if err != nil {
		return "", false
	}
	if _, ok := element.(pathelement.Literal); !ok {
		return "", false
	}
	decoded := element.RawKey()
	if decoded == "" {
		return "", false
	}
	return decoded, true
}

// decodeLegacyHashKey decodes a "#VALUE" or "#(VALUE)" constant key the way
// the shift parser reads it.
func decodeLegacyHashKey(raw string) (string, bool) {
	if !strings.HasPrefix(raw, "#") {
		return "", false
	}
	element, err := pathelement.ParseMatchable(raw)
	if err != nil {
		return "", false
	}
	if _, ok := element.(pathelement.KeyData); !ok {
		return "", false
	}
	canonical := element.CanonicalForm()
	if !strings.HasPrefix(canonical, "#(") || !strings.HasSuffix(canonical, ")") {
		return "", false
	}
	return canonical[2 : len(canonical)-1], true
}
