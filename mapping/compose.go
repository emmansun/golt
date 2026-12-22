package mapping

import (
	"strconv"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/doc"
)

// Compose assembles fragments into one chainr spec and the chain it compiles
// to.
//
// A fragment is either a mapping table, an object holding "rules" the way
// [Compile] takes it, or a chainr spec, an array of step objects. Mapping table
// fragments are compiled first and their steps follow the fragments in order;
// chainr spec fragments contribute their steps as written. The result is
// validated as one chain by golt.Chain, so a fragment that only worked on its
// own but conflicts with another is refused here.
//
// Provenance of mapping fragments is preserved and shifted to the step indices
// it has in the combined chain. Two fragments may define a lookup table with
// the same name; the later one is renamed with a "#2" suffix (and "#3" when
// that is taken too), and the origins and lookup observer that name it follow
// the new name.
func Compose(fragments ...any) (*golt.Array, *golt.Chainr, error) {
	if len(fragments) == 0 {
		return nil, nil, newError(CodeInvalidFragments, "mapping: compose needs at least one fragment")
	}
	steps := golt.NewArray()
	provenance := &golt.Provenance{Rules: make([]golt.RuleOrigin, 0)}
	usedTableNames := make(map[string]bool)
	var observers []func(golt.LookupCall) (golt.TableEntryRef, bool)
	stepCount := 0

	for index, fragment := range fragments {
		fragmentPath := jsonPathIndex("$", index)
		switch typed := fragment.(type) {
		case *golt.Array:
			if typed.Len() == 0 {
				return nil, nil, newError(CodeInvalidFragments, "mapping: fragment %d: chainr spec must not be empty", index).atPath(fragmentPath)
			}
			if _, err := golt.Chain(typed); err != nil {
				return nil, nil, enrich(CodeInvalidFragments, err, "mapping: fragment %d: %v", index, err).atPath(fragmentPath)
			}
			for _, item := range typed.Items() {
				steps.Append(doc.Clone(item))
			}
			stepCount += typed.Len()
		case *golt.Object:
			fragmentSteps, chain, err := build(typed)
			if err != nil {
				wrapped := enrich(CodeInvalidFragments, err, "mapping: fragment %d: %v", index, err)
				return nil, nil, nestPath(wrapped, fragmentPath)
			}
			fragmentProvenance := chain.Provenance()
			renames := make(map[string]string)
			if fragmentProvenance != nil {
				for _, table := range fragmentProvenance.Tables {
					name := uniqueTableName(table.Name, usedTableNames)
					usedTableNames[name] = true
					renames[table.Name] = name
					renamed := table
					renamed.Name = name
					renamed.BusinessRules = append([]int(nil), table.BusinessRules...)
					renamed.Entries = append([]string(nil), table.Entries...)
					provenance.Tables = append(provenance.Tables, renamed)
				}
				for _, rule := range fragmentProvenance.Rules {
					provenance.Rules = append(provenance.Rules, golt.RuleOrigin{
						Step:   rule.Step + stepCount,
						Rule:   rule.Rule,
						Origin: renameOrigin(rule.Origin, renames),
					})
				}
				if fragmentProvenance.ObserveLookup != nil {
					observer := fragmentProvenance.ObserveLookup
					offset := stepCount
					renamedTables := make(map[string]string, len(renames))
					for oldName, newName := range renames {
						renamedTables[oldName] = newName
					}
					observers = append(observers, func(call golt.LookupCall) (golt.TableEntryRef, bool) {
						call.Step -= offset
						ref, ok := observer(call)
						if !ok {
							return golt.TableEntryRef{}, false
						}
						if name, exists := renamedTables[ref.Table]; exists {
							ref.Table = name
						}
						return ref, true
					})
				}
			}
			for _, item := range fragmentSteps.Items() {
				steps.Append(item)
			}
			stepCount += fragmentSteps.Len()
		default:
			return nil, nil, newError(CodeInvalidFragments, "mapping: fragment %d: expected a mapping table object or a chainr spec array, got %s", index, describeValue(fragment)).atPath(fragmentPath)
		}
	}

	chain, err := golt.Chain(steps)
	if err != nil {
		return nil, nil, enrich(CodeInternal, err, "mapping: composed spec could not be compiled: %v", err)
	}
	if len(observers) > 0 {
		provenance.ObserveLookup = func(call golt.LookupCall) (golt.TableEntryRef, bool) {
			for _, observer := range observers {
				if ref, ok := observer(call); ok {
					return ref, true
				}
			}
			return golt.TableEntryRef{}, false
		}
	}
	chain.SetProvenance(provenance)
	return steps, chain, nil
}

// ComposeJSON is Compose for the JSON text of an array of fragments.
func ComposeJSON(data []byte) (*golt.Array, *golt.Chainr, error) {
	value, err := golt.Decode(data)
	if err != nil {
		return nil, nil, enrich(CodeDecode, err, "mapping: decoding fragments: %v", err)
	}
	fragments, ok := value.(*golt.Array)
	if !ok {
		return nil, nil, newError(CodeInvalidFragments, "mapping: fragments must be a JSON array, got %s", describeValue(value)).atPath("$")
	}
	return Compose(fragments.Items()...)
}

func uniqueTableName(name string, used map[string]bool) string {
	if !used[name] {
		return name
	}
	for suffix := 2; ; suffix++ {
		candidate := name + "#" + strconv.Itoa(suffix)
		if !used[candidate] {
			return candidate
		}
	}
}

func renameOrigin(origin golt.Origin, renames map[string]string) golt.Origin {
	renamed := origin
	if len(origin.BusinessRules) > 0 {
		renamed.BusinessRules = append([]int(nil), origin.BusinessRules...)
	}
	if len(origin.Tables) > 0 {
		renamed.Tables = make([]string, len(origin.Tables))
		for index, name := range origin.Tables {
			if replacement, ok := renames[name]; ok {
				name = replacement
			}
			renamed.Tables[index] = name
		}
	}
	if len(origin.TableEntries) > 0 {
		renamed.TableEntries = make([]golt.TableEntryRef, len(origin.TableEntries))
		for index, ref := range origin.TableEntries {
			if replacement, ok := renames[ref.Table]; ok {
				ref.Table = replacement
			}
			renamed.TableEntries[index] = ref
		}
	}
	return renamed
}
