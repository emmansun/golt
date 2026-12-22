package mapping

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/doc"
)

// LookupFunctionName is the modifier function a compiled lookup rule calls.
// The mapping package registers it with golt for the process, and every
// compiled lookup rule keeps its resolved table behind an identifier the
// generated spec carries. A JOLT implementation that does not know the function
// treats the call as returning its first argument, so a compiled spec with a
// lookup rule must not be handed to another JOLT engine.
const LookupFunctionName = "_golt_lookup"

// lookupTable is one resolved top-level lookup table. Entries keep the order
// they were written in so a reverse table and diagnostics are deterministic.
type lookupTable struct {
	name      string
	entries   map[string]any
	order     []string
	normalize []string
	reverseOf string
}

// lookupRuntime is everything one lookup rule needs at transform time: the
// resolved table plus the rule's unknown policy and default.
type lookupRuntime struct {
	entries      map[string]any
	order        []string
	normalize    []string
	unknown      string
	defaultValue any
}

var (
	lookupOnce     sync.Once
	lookupMu       sync.RWMutex
	lookupRuntimes = make(map[string]*lookupRuntime)
)

// init registers the lookup function when this package is loaded, so a spec
// compiled elsewhere in the process can call it and a lint check can tell that
// the name is known.
func init() { ensureLookupFunction() }

// ensureLookupFunction registers the one modifier function runtime lookup
// rules call. Registration is process-wide, so it happens once even when many
// tables are compiled.
func ensureLookupFunction() {
	lookupOnce.Do(func() {
		golt.RegisterFunction(LookupFunctionName, callLookup)
	})
}

// registerLookup stores the rule's runtime data under a content-derived id and
// returns the id the generated modifier expression calls with.
func registerLookup(rule mappingRule) string {
	runtime := &lookupRuntime{
		entries:      rule.lookup.entries,
		order:        rule.lookup.order,
		normalize:    rule.lookup.normalize,
		unknown:      rule.unknown,
		defaultValue: rule.lookupDefault,
	}
	id := lookupID(runtime)
	ensureLookupFunction()
	lookupMu.Lock()
	if _, exists := lookupRuntimes[id]; !exists {
		lookupRuntimes[id] = runtime
	}
	lookupMu.Unlock()
	return id
}

// lookupID hashes everything that decides the answer of a lookup rule, so two
// rules with identical tables and options share one runtime entry.
func lookupID(runtime *lookupRuntime) string {
	hasher := sha256.New()
	hasher.Write([]byte("golt lookup v1\x00"))
	for _, key := range runtime.order {
		writeHashString(hasher, key)
		writeHashValue(hasher, runtime.entries[key])
	}
	for _, step := range runtime.normalize {
		writeHashString(hasher, step)
	}
	writeHashString(hasher, runtime.unknown)
	writeHashValue(hasher, runtime.defaultValue)
	return "t" + hex.EncodeToString(hasher.Sum(nil)[:16])
}

func writeHashString(hasher interface{ Write([]byte) (int, error) }, text string) {
	fmt.Fprintf(hasher, "s%d:%s;", len(text), text)
}

func writeHashValue(hasher interface{ Write([]byte) (int, error) }, value any) {
	switch typed := value.(type) {
	case nil:
		hasher.Write([]byte("n;"))
	case string:
		writeHashString(hasher, typed)
	case bool:
		if typed {
			hasher.Write([]byte("b1;"))
		} else {
			hasher.Write([]byte("b0;"))
		}
	case json.Number:
		fmt.Fprintf(hasher, "d%d:%s;", len(typed), string(typed))
	default:
		// Table entries are validated scalars, so this is a compiler bug.
		fmt.Fprintf(hasher, "?%T;", value)
	}
}

// callLookup is the registered modifier function. Its arguments are the
// runtime id and the source value the shift step stashed.
func callLookup(args []any) (any, bool) {
	if len(args) != 2 {
		return nil, false
	}
	id, ok := args[0].(string)
	if !ok {
		return nil, false
	}
	lookupMu.RLock()
	runtime := lookupRuntimes[id]
	lookupMu.RUnlock()
	if runtime == nil {
		return nil, false
	}
	return runtime.apply(args[1])
}

// entryKey turns a source value into the table key it is looked up under,
// applying the table's normalization steps. A null or container has no key.
func (l *lookupRuntime) entryKey(raw any) (string, bool) {
	if raw == nil {
		return "", false
	}
	key, ok := lookupScalarKey(raw)
	if !ok {
		return "", false
	}
	return applyNormalize(key, l.normalize), true
}

// applyNormalize runs a table's normalize steps in written order. Runtime
// lookups and reverse table derivation share it so a derived key is in the
// same form a lookup produces for its input text.
func applyNormalize(text string, steps []string) string {
	for _, step := range steps {
		switch step {
		case "trim":
			text = strings.TrimSpace(text)
		case "lower":
			text = strings.ToLower(text)
		case "upper":
			text = strings.ToUpper(text)
		}
	}
	return text
}

// matchedEntry returns the entry key raw matches, or false when raw is null,
// not a scalar, or names no entry. Trace provenance uses it to report entry
// coverage for runtime lookups.
func (l *lookupRuntime) matchedEntry(raw any) (string, bool) {
	key, ok := l.entryKey(raw)
	if !ok {
		return "", false
	}
	if _, found := l.entries[key]; !found {
		return "", false
	}
	return key, true
}

// lookupRuntimeByID returns the runtime stored under id, or nil when id is not
// one this process registered.
func lookupRuntimeByID(id string) *lookupRuntime {
	lookupMu.RLock()
	defer lookupMu.RUnlock()
	return lookupRuntimes[id]
}

// apply maps one source value through the table. A missing or null source
// arrives as nil and produces no value; a present value that has no entry
// follows the rule's unknown policy.
func (l *lookupRuntime) apply(raw any) (any, bool) {
	if raw == nil {
		return nil, false
	}
	key, ok := l.entryKey(raw)
	if !ok {
		return l.unknownValue(raw)
	}
	if value, found := l.entries[key]; found {
		return value, true
	}
	return l.unknownValue(raw)
}

// lookupScalarKey turns a scalar into the text a table key is matched against.
// Containers have no key text and are always unknown.
func lookupScalarKey(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case json.Number:
		return string(typed), true
	case bool:
		if typed {
			return "true", true
		}
		return "false", true
	}
	return "", false
}

// unknownValue applies keep, drop or default to a value the table does not
// name. keep returns a copy so the output never shares a container with the
// document it came from.
func (l *lookupRuntime) unknownValue(raw any) (any, bool) {
	switch l.unknown {
	case "keep":
		return doc.Clone(raw), true
	case "default":
		return l.defaultValue, true
	}
	return nil, false
}
