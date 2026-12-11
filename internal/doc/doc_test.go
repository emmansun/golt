package doc

import (
	"encoding/json"
	"reflect"
	"testing"
)

// TestContains covers the predicate a write uses to refuse a cycle. Identity is
// what matters, not equality: two separately decoded subtrees with the same
// members are not the same container.
func TestContains(t *testing.T) {
	inner := NewObject()
	inner.Set("leaf", 1)
	outer := NewArray()
	outer.Append(inner)

	tests := []struct {
		name   string
		value  any
		target any
		want   bool
	}{
		{name: "the container itself", value: outer, target: outer, want: true},
		{name: "a member of an object", value: outer, target: inner, want: true},
		{name: "a scalar", value: inner, target: "leaf", want: false},
		{name: "a different container", value: outer, target: NewObject(), want: false},
		{name: "a scalar value", value: 3, target: outer, want: false},
		{name: "a typed nil", value: (*Object)(nil), target: inner, want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := Contains(test.value, test.target); got != test.want {
				t.Errorf("Contains(%v, %v) = %v, want %v", marshal(t, test.value), marshal(t, test.target), got, test.want)
			}
		})
	}
}

// TestContainsTerminatesOnACycle: NewObject and NewArray can build a document
// JSON cannot spell, and a predicate that answers questions about any document
// must not hang on one.
func TestContainsTerminatesOnACycle(t *testing.T) {
	array := NewArray()
	array.Append(array)
	if Contains(array, NewObject()) {
		t.Error("a cycle contains an object that is not in it")
	}
}

func marshal(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encoding: %v", err)
	}
	return string(encoded)
}

// TestObjectKeepsMemberOrder is the property the whole document model exists
// for: a wildcard turns the members of an object into an array in the order the
// document lists them, so decoding into a map would lose the answer.
func TestObjectKeepsMemberOrder(t *testing.T) {
	value, err := Decode([]byte(`{"b":1,"a":2,"c":3}`))
	if err != nil {
		t.Fatal(err)
	}
	object, ok := value.(*Object)
	if !ok {
		t.Fatalf("decoded %T, want an object", value)
	}
	if got, want := object.Keys(), []string{"b", "a", "c"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("keys = %v, want %v", got, want)
	}
	if got, want := marshal(t, object), `{"b":1,"a":2,"c":3}`; got != want {
		t.Errorf("encoded as %s, want %s", got, want)
	}
}

// TestSetKeepsPositionAndAppends covers the two halves of Set: replacing a
// member must not move it, and a new member goes to the end.
func TestSetKeepsPositionAndAppends(t *testing.T) {
	object := NewObject()
	object.Set("first", "1")
	object.Set("second", "2")
	object.Set("first", "uno")
	object.Set("third", "3")

	if got, want := object.Keys(), []string{"first", "second", "third"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("keys = %v, want %v", got, want)
	}
	if got, want := marshal(t, object), `{"first":"uno","second":"2","third":"3"}`; got != want {
		t.Errorf("encoded as %s, want %s", got, want)
	}
}

func TestDeleteReportsAndRemoves(t *testing.T) {
	object := NewObject()
	object.Set("a", 1)
	object.Set("b", 2)

	if !object.Delete("a") {
		t.Error("Delete reported that a present member was absent")
	}
	if object.Delete("a") {
		t.Error("Delete reported that an absent member was present")
	}
	if got, want := marshal(t, object), `{"b":2}`; got != want {
		t.Errorf("encoded as %s, want %s", got, want)
	}
}

// TestGetDistinguishesAbsentFromNull: a member that is there and null is not the
// same as a member that is not there, and only the pair can say which it is.
func TestGetDistinguishesAbsentFromNull(t *testing.T) {
	value, err := Decode([]byte(`{"a":null}`))
	if err != nil {
		t.Fatal(err)
	}
	object := value.(*Object)

	if member, present := object.Get("a"); !present || member != nil {
		t.Errorf("Get(a) = %v, %v; want nil, true", member, present)
	}
	if member, present := object.Get("b"); present || member != nil {
		t.Errorf("Get(b) = %v, %v; want nil, false", member, present)
	}
}

// TestSetAtPadsWithNulls: an output path that names an index past the end of an
// array leaves the gap filled with nulls, which is what a JSON array cannot
// express any other way.
func TestSetAtPadsWithNulls(t *testing.T) {
	array := NewArray()
	array.SetAt(2, "x")

	if got, want := array.Len(), 3; got != want {
		t.Fatalf("length = %d, want %d", got, want)
	}
	if got, want := marshal(t, array), `[null,null,"x"]`; got != want {
		t.Errorf("encoded as %s, want %s", got, want)
	}
}

func TestRemoveAt(t *testing.T) {
	value, err := Decode([]byte(`[1,2,3]`))
	if err != nil {
		t.Fatal(err)
	}
	array := value.(*Array)

	if removed, ok := array.RemoveAt(1); !ok || removed != json.Number("2") {
		t.Fatalf("RemoveAt(1) = %v, %v", removed, ok)
	}
	if got, want := marshal(t, array), `[1,3]`; got != want {
		t.Errorf("encoded as %s, want %s", got, want)
	}
	if _, ok := array.RemoveAt(9); ok {
		t.Error("RemoveAt accepted an index past the end")
	}
}

// TestArraysAreGrownInPlace: a write that appends has to be visible through the
// pointer its parent holds, which a []any could not promise.
func TestArraysAreGrownInPlace(t *testing.T) {
	parent := NewObject()
	array := NewArray()
	parent.Set("list", array)

	array.Append("first")
	array.Append("second")

	if got, want := marshal(t, parent), `{"list":["first","second"]}`; got != want {
		t.Errorf("encoded as %s, want %s", got, want)
	}
}

func TestDecodeRejectsTrailingData(t *testing.T) {
	if _, err := Decode([]byte(`{} {}`)); err == nil {
		t.Fatal("want an error: two documents are not one")
	}
}

// TestNumbersStayLiteral: a number's text is part of the contract, because the
// reference implementation writes 2 for an Integer and 2.0 for a Double.
func TestNumbersStayLiteral(t *testing.T) {
	value, err := Decode([]byte(`{"n":2,"d":2.0}`))
	if err != nil {
		t.Fatal(err)
	}
	object := value.(*Object)
	for key, want := range map[string]json.Number{"n": "2", "d": "2.0"} {
		if got, _ := object.Get(key); got != want {
			t.Errorf("%s = %#v, want %#v", key, got, want)
		}
	}
}

func TestUnmarshalJSONKeepsOrder(t *testing.T) {
	var object Object
	if err := json.Unmarshal([]byte(`{"z":1,"y":2}`), &object); err != nil {
		t.Fatal(err)
	}
	if got, want := object.Keys(), []string{"z", "y"}; !reflect.DeepEqual(got, want) {
		t.Errorf("keys = %v, want %v", got, want)
	}
}
