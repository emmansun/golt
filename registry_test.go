package golt

import (
	"errors"
	"reflect"
	"testing"
)

// identity is a Transform that returns its input unchanged.
type identity struct{}

func (identity) Transform(input any, _ Context) (any, error) { return input, nil }

func TestRegistryNewReportsAnUnknownOperation(t *testing.T) {
	_, err := NewRegistry().New("shift", nil)
	if !errors.Is(err, ErrUnknownOp) {
		t.Fatalf("got %v, want an ErrUnknownOp", err)
	}
}

func TestRegistryNewTurnsFactoryErrorsIntoSpecErrors(t *testing.T) {
	reg := NewRegistry()
	reg.Register("shift", func(any) (Transform, error) {
		return nil, errors.New("Invalid Shiftr spec RHS")
	})

	_, err := reg.New("shift", nil)
	var specErr *SpecError
	if !errors.As(err, &specErr) {
		t.Fatalf("got %v, want a *SpecError", err)
	}
	if specErr.Reason != "Invalid Shiftr spec RHS" {
		t.Errorf("reason = %q", specErr.Reason)
	}
}

func TestRegistryNewKeepsASpecErrorAsIs(t *testing.T) {
	reg := NewRegistry()
	reg.Register("shift", func(any) (Transform, error) {
		return nil, &SpecError{Reason: "already a spec error"}
	})

	_, err := reg.New("shift", nil)
	var specErr *SpecError
	if !errors.As(err, &specErr) {
		t.Fatalf("got %v, want a *SpecError", err)
	}
	if specErr.Reason != "already a spec error" {
		t.Errorf("reason = %q, want it unchanged rather than double wrapped", specErr.Reason)
	}
}

func TestRegistryNewRejectsANilTransform(t *testing.T) {
	reg := NewRegistry()
	reg.Register("shift", func(any) (Transform, error) { return nil, nil })

	if _, err := reg.New("shift", nil); err == nil {
		t.Fatal("a factory that returns nothing must not produce a usable Transform")
	}
}

func TestRegistryPassesTheSpecThrough(t *testing.T) {
	reg := NewRegistry()
	var seen any
	reg.Register("shift", func(spec any) (Transform, error) {
		seen = spec
		return identity{}, nil
	})

	spec := map[string]any{"a": "b"}
	if _, err := reg.New("shift", spec); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(seen, spec) {
		t.Errorf("factory saw %v, want %v", seen, spec)
	}
}

func TestRegistryPanicsOnMisuse(t *testing.T) {
	tests := map[string]func(*Registry){
		"empty name":  func(r *Registry) { r.Register("", func(any) (Transform, error) { return identity{}, nil }) },
		"nil factory": func(r *Registry) { r.Register("shift", nil) },
		"duplicate": func(r *Registry) {
			r.Register("shift", func(any) (Transform, error) { return identity{}, nil })
			r.Register("shift", func(any) (Transform, error) { return identity{}, nil })
		},
	}
	for name, misuse := range tests {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("want a panic: this is a programming error, not a runtime one")
				}
			}()
			misuse(NewRegistry())
		})
	}
}

func TestRegistryOpsAreSorted(t *testing.T) {
	reg := NewRegistry()
	for _, op := range []string{"sort", "chainr", "default"} {
		reg.Register(op, func(any) (Transform, error) { return identity{}, nil })
	}
	want := []string{"chainr", "default", "sort"}
	if got := reg.Ops(); !reflect.DeepEqual(got, want) {
		t.Errorf("Ops() = %v, want %v", got, want)
	}
}

func TestStandardRegistryIsEmptyForNow(t *testing.T) {
	if ops := StandardRegistry().Ops(); len(ops) != 0 {
		t.Fatalf("Operations are registered as they land, but found %v", ops)
	}
}
