package lint

import (
	"encoding/json"
	"sort"

	"github.com/emmansun/golt"
)

// intentionalMarker is the object member that marks a subtree as a deliberate
// duplicate. Its value must be true for the marker to apply; a marker is
// dropped from the canonical encodings a duplicate check hashes, so two copies
// of the same content still match when one of them carries the marker.
const intentionalMarker = "intentionalDuplicate"

// scalarMode chooses how leaf values are encoded for a duplicate comparison.
type scalarMode int

const (
	// scalarExact keeps every literal as written.
	scalarExact scalarMode = iota
	// scalarTemplate replaces string value literals with a constant, leaving
	// member names and other literals alone.
	scalarTemplate
	// scalarStructure replaces every scalar value literal with a type tag,
	// leaving member names and the shape alone.
	scalarStructure
)

const (
	templateStringTag  = `"<string>"`
	structureStringTag = `"\u0000string"`
	structureNumberTag = `"\u0000number"`
	structureBoolTag   = `"\u0000boolean"`
	structureNullTag   = `"\u0000null"`
	structureOtherTag  = `"\u0000other"`
)

// encodeCanonical encodes value the way the duplicate check compares subtrees:
// object members keep their document order, array elements keep their order,
// number literals stay as written and strings use golt's canonical escaping.
// When stripMarkers is set, intentionalDuplicate: true members are left out.
func encodeCanonical(dst []byte, value any, mode scalarMode, stripMarkers bool) ([]byte, error) {
	switch typed := value.(type) {
	case *golt.Object:
		if typed == nil {
			return appendNil(dst, mode), nil
		}
		dst = append(dst, '{')
		written := 0
		for _, key := range typed.Keys() {
			member, _ := typed.Get(key)
			if stripMarkers && key == intentionalMarker {
				if flag, ok := member.(bool); ok && flag {
					continue
				}
			}
			encodedKey, err := golt.CanonicalJSON(key)
			if err != nil {
				return nil, err
			}
			if written > 0 {
				dst = append(dst, ',')
			}
			dst = append(dst, encodedKey...)
			dst = append(dst, ':')
			if dst, err = encodeCanonical(dst, member, mode, stripMarkers); err != nil {
				return nil, err
			}
			written++
		}
		return append(dst, '}'), nil
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		dst = append(dst, '{')
		written := 0
		for _, key := range keys {
			member := typed[key]
			if stripMarkers && key == intentionalMarker {
				if flag, ok := member.(bool); ok && flag {
					continue
				}
			}
			encodedKey, err := golt.CanonicalJSON(key)
			if err != nil {
				return nil, err
			}
			if written > 0 {
				dst = append(dst, ',')
			}
			dst = append(dst, encodedKey...)
			dst = append(dst, ':')
			if dst, err = encodeCanonical(dst, member, mode, stripMarkers); err != nil {
				return nil, err
			}
			written++
		}
		return append(dst, '}'), nil
	case *golt.Array:
		if typed == nil {
			return appendNil(dst, mode), nil
		}
		dst = append(dst, '[')
		for index, item := range typed.Items() {
			if index > 0 {
				dst = append(dst, ',')
			}
			var err error
			if dst, err = encodeCanonical(dst, item, mode, stripMarkers); err != nil {
				return nil, err
			}
		}
		return append(dst, ']'), nil
	case []any:
		dst = append(dst, '[')
		for index, item := range typed {
			if index > 0 {
				dst = append(dst, ',')
			}
			var err error
			if dst, err = encodeCanonical(dst, item, mode, stripMarkers); err != nil {
				return nil, err
			}
		}
		return append(dst, ']'), nil
	case string:
		if mode != scalarExact {
			return append(dst, templateStringTag...), nil
		}
		encoded, err := golt.CanonicalJSON(typed)
		if err != nil {
			return nil, err
		}
		return append(dst, encoded...), nil
	case bool:
		if mode == scalarStructure {
			return append(dst, structureBoolTag...), nil
		}
		if typed {
			return append(dst, "true"...), nil
		}
		return append(dst, "false"...), nil
	case nil:
		return appendNil(dst, mode), nil
	case json.Number:
		if mode == scalarStructure {
			return append(dst, structureNumberTag...), nil
		}
		encoded, err := golt.CanonicalJSON(typed)
		if err != nil {
			return nil, err
		}
		return append(dst, encoded...), nil
	}
	if mode == scalarStructure {
		return append(dst, structureOtherTag...), nil
	}
	encoded, err := golt.CanonicalJSON(value)
	if err != nil {
		return nil, err
	}
	return append(dst, encoded...), nil
}

func appendNil(dst []byte, mode scalarMode) []byte {
	if mode == scalarStructure {
		return append(dst, structureNullTag...)
	}
	return append(dst, "null"...)
}
