package golt

import (
	"fmt"
	"testing"

	"github.com/emmansun/golt/internal/diff"
)

// The reference's chainr/context fixture mixes its stock steps with two Java
// test transforms. Both are reproduced here as Go transforms registered under
// the class names the fixture uses, so the spec below can be quoted as it is.
const (
	goodContextDrivenName        = "io.joltcommunity.jolt.chainr.transforms.GoodContextDrivenTransform"
	goodSpecAndContextDrivenName = "io.joltcommunity.jolt.chainr.transforms.GoodSpecAndContextDrivenTransform"
)

// goodContextDriven writes one context value into a fixed key.
type goodContextDriven struct{}

func (goodContextDriven) Transform(input any, ctx Context) (any, error) {
	object, ok := input.(*Object)
	if !ok {
		return nil, fmt.Errorf("GoodContextDrivenTransform got %T, want an object", input)
	}
	value, present := ctx["test_context_key_1"]
	if !present {
		return nil, fmt.Errorf("GoodContextDrivenTransform: test_context_key_1 is missing")
	}
	object.Set("c", value)
	return object, nil
}

func (goodContextDriven) Contextual() {}

// goodSpecAndContextDriven writes one context value into the key its spec names.
type goodSpecAndContextDriven struct{ key string }

func newGoodSpecAndContextDriven(spec any) (Transform, error) {
	object, ok := spec.(*Object)
	if !ok {
		return nil, fmt.Errorf("GoodSpecAndContextDrivenTransform expects a spec object")
	}
	raw, present := object.Get("KEY_TO_ADD")
	key, isString := raw.(string)
	if !present || !isString {
		return nil, fmt.Errorf("GoodSpecAndContextDrivenTransform expects KEY_TO_ADD to be a string")
	}
	return goodSpecAndContextDriven{key: key}, nil
}

func (g goodSpecAndContextDriven) Transform(input any, ctx Context) (any, error) {
	object, ok := input.(*Object)
	if !ok {
		return nil, fmt.Errorf("GoodSpecAndContextDrivenTransform got %T, want an object", input)
	}
	value, present := ctx["test_context_key_2"]
	if !present {
		return nil, fmt.Errorf("GoodSpecAndContextDrivenTransform: test_context_key_2 is missing")
	}
	object.Set(g.key, value)
	return object, nil
}

func (goodSpecAndContextDriven) Contextual() {}

// contextChain compiles the fixture's spec against a registry that holds the
// stock operations plus those two.
func contextChain(t *testing.T) *Chainr {
	t.Helper()
	registry := StandardRegistry()
	registry.RegisterNoSpec(goodContextDrivenName, func(any) (Transform, error) { return goodContextDriven{}, nil })
	registry.Register(goodSpecAndContextDrivenName, newGoodSpecAndContextDriven)
	chain, err := registry.Chain(decodeChain(t, `[
		{"operation":"default","spec":{"B":"bb"}},
		{"operation":"shift","spec":{"a":"a","B":"b"}},
		{"operation":"`+goodContextDrivenName+`"},
		{"operation":"`+goodSpecAndContextDrivenName+`","spec":{"KEY_TO_ADD":"d"}}
	]`))
	if err != nil {
		t.Fatalf("compiling the chain: %v", err)
	}
	return chain
}

// TestChainPassesTheContextToEveryStep: the fixture's two cases, cc & dd and
// xx & yy, plus the report the reference's test asserts as well — two contextual
// transforms, at the two positions that hold them.
func TestChainPassesTheContextToEveryStep(t *testing.T) {
	chain := contextChain(t)
	if !chain.HasContextualTransforms() {
		t.Error("HasContextualTransforms said no")
	}
	if got := chain.ContextualTransforms(); len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Errorf("ContextualTransforms gave %v, want [2 3]", got)
	}

	tests := []struct {
		name    string
		context Context
		want    string
	}{
		{"cc & dd", Context{"test_context_key_1": "cc", "test_context_key_2": "dd"}, `{"a":"aa","b":"bb","c":"cc","d":"dd"}`},
		{"xx & yy", Context{"test_context_key_1": "xx", "test_context_key_2": "yy"}, `{"a":"aa","b":"bb","c":"xx","d":"yy"}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := chain.Transform(decodeDocument(t, `{"a":"aa"}`), test.context)
			if err != nil {
				t.Fatalf("transform: %v", err)
			}
			want := decodeDocument(t, test.want)
			if differences := diff.Compare(want, got); len(differences) != 0 {
				t.Errorf("got %v, want %s: %+v", got, test.want, differences)
			}
		})
	}
}

// TestModifyCountsAsContextual: the stock operation that reads the context says
// so, and the ones that ignore it do not.
func TestModifyCountsAsContextual(t *testing.T) {
	chain, err := Chain(decodeChain(t, `[
		{"operation":"default","spec":{"a":"one"}},
		{"operation":"modify-overwrite-beta","spec":{"b":"=toUpper(@(1,a))"}},
		{"operation":"sort"}
	]`))
	if err != nil {
		t.Fatalf("compiling the chain: %v", err)
	}
	if got := chain.ContextualTransforms(); len(got) != 1 || got[0] != 1 {
		t.Errorf("ContextualTransforms gave %v, want [1]", got)
	}
}
