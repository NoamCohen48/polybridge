// Package values converts between Terraform values (tftypes.Value) and the
// PolyBridge wire encoding: JSON with every attribute present, plus a separate
// list of paths that are unknown.
package values

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-go/tftypes"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
)

// maxSafeInt is the largest integer every common JSON parser (including
// JavaScript's) represents exactly.
const maxSafeInt = 1 << 53

// ToJSON encodes v. Unknown values become null and are reported in the
// returned paths. A null top-level value encodes as JSON null.
func ToJSON(v tftypes.Value) ([]byte, []*pbv1.Path, error) {
	var unknown []*pbv1.Path
	x, err := toGo(v, nil, &unknown)
	if err != nil {
		return nil, nil, err
	}
	b, err := json.Marshal(x)
	if err != nil {
		return nil, nil, err
	}
	return b, unknown, nil
}

func toGo(v tftypes.Value, path []*pbv1.Path_Step, unknown *[]*pbv1.Path) (any, error) {
	if !v.IsKnown() {
		*unknown = append(*unknown, &pbv1.Path{Steps: append([]*pbv1.Path_Step(nil), path...)})
		return nil, nil
	}
	if v.IsNull() {
		return nil, nil
	}
	typ := v.Type()
	switch {
	case typ.Is(tftypes.String):
		var s string
		if err := v.As(&s); err != nil {
			return nil, err
		}
		return s, nil
	case typ.Is(tftypes.Bool):
		var b bool
		if err := v.As(&b); err != nil {
			return nil, err
		}
		return b, nil
	case typ.Is(tftypes.Number):
		f := new(big.Float)
		if err := v.As(&f); err != nil {
			return nil, err
		}
		return encodeNumber(f), nil
	case typ.Is(tftypes.List{}), typ.Is(tftypes.Set{}), typ.Is(tftypes.Tuple{}):
		var elems []tftypes.Value
		if err := v.As(&elems); err != nil {
			return nil, err
		}
		out := make([]any, len(elems))
		for i, e := range elems {
			x, err := toGo(e, append(path, indexStep(int64(i))), unknown)
			if err != nil {
				return nil, err
			}
			out[i] = x
		}
		return out, nil
	case typ.Is(tftypes.Map{}):
		var elems map[string]tftypes.Value
		if err := v.As(&elems); err != nil {
			return nil, err
		}
		out := make(map[string]any, len(elems))
		for _, k := range sortedKeys(elems) {
			x, err := toGo(elems[k], append(path, keyStep(k)), unknown)
			if err != nil {
				return nil, err
			}
			out[k] = x
		}
		return out, nil
	case typ.Is(tftypes.Object{}):
		var attrs map[string]tftypes.Value
		if err := v.As(&attrs); err != nil {
			return nil, err
		}
		out := make(map[string]any, len(attrs))
		for _, k := range sortedKeys(attrs) {
			x, err := toGo(attrs[k], append(path, attrStep(k)), unknown)
			if err != nil {
				return nil, err
			}
			out[k] = x
		}
		return out, nil
	}
	return nil, fmt.Errorf("polybridge: unsupported value type %s at %s", typ, FormatPath(&pbv1.Path{Steps: path}))
}

// encodeNumber returns a JSON number when every common parser reads it
// exactly, and a decimal string otherwise.
func encodeNumber(f *big.Float) any {
	if f.IsInt() {
		if i, acc := f.Int64(); acc == big.Exact && i <= maxSafeInt && i >= -maxSafeInt {
			return json.Number(strconv.FormatInt(i, 10))
		}
		if f.MantExp(nil) <= 1024 {
			return f.Text('f', 0)
		}
		// Writing out every digit of 1e10000000 takes seconds and megabytes.
		return f.Text('g', -1)
	}
	if f64, acc := f.Float64(); acc == big.Exact && !math.IsInf(f64, 0) {
		return json.Number(strconv.FormatFloat(f64, 'g', -1, 64))
	}
	return f.Text('g', -1)
}

// FromJSON decodes data (as returned by a provider) into a fully known value of
// type typ. It is strict: unknown attribute names and mismatched types are
// errors that name the offending path.
func FromJSON(data []byte, typ tftypes.Type) (tftypes.Value, error) {
	return FromJSONWithUnknown(data, typ, nil)
}

// FromCompleteJSON requires explicit values (including nulls) for every object
// attribute, so an upgrade cannot silently drop fields by omitting them.
func FromCompleteJSON(data []byte, typ tftypes.Type) (tftypes.Value, error) {
	if !json.Valid(data) {
		return tftypes.Value{}, fmt.Errorf("invalid JSON; expected a complete state object")
	}
	return fromJSON(data, typ, nil, true)
}

// FromJSONWithUnknown is FromJSON, except that the values at `unknown` become
// unknown, whatever the JSON holds there (normally null). Every path must
// exist in the value, and the root cannot be unknown.
func FromJSONWithUnknown(data []byte, typ tftypes.Type, unknown []*pbv1.Path) (tftypes.Value, error) {
	return fromJSON(data, typ, unknown, false)
}

func fromJSON(data []byte, typ tftypes.Type, unknown []*pbv1.Path, complete bool) (tftypes.Value, error) {
	marks := map[string]bool{}
	for _, p := range unknown {
		if len(p.GetSteps()) == 0 {
			return tftypes.Value{}, fmt.Errorf("the whole value cannot be unknown")
		}
		marks[FormatPath(p)] = true
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return tftypes.Value{}, fmt.Errorf("empty value; expected a JSON object")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var x any
	if err := dec.Decode(&x); err != nil {
		return tftypes.Value{}, fmt.Errorf("invalid JSON: %w", err)
	}
	if dec.More() {
		return tftypes.Value{}, fmt.Errorf("invalid JSON: trailing data after value")
	}
	v, err := fromGo(x, typ, nil, marks, complete)
	if err != nil {
		return tftypes.Value{}, err
	}
	if len(marks) > 0 {
		return tftypes.Value{}, fmt.Errorf("unknown path %s does not exist in the value", sortedKeys(marks)[0])
	}
	return v, nil
}

// fromGo converts x; marks holds the unknown paths not yet reached (each is
// removed when found).
func fromGo(x any, typ tftypes.Type, path []*pbv1.Path_Step, marks map[string]bool, complete bool) (tftypes.Value, error) {
	at := func(format string, args ...any) error {
		return fmt.Errorf("%s: %s", FormatPath(&pbv1.Path{Steps: path}), fmt.Sprintf(format, args...))
	}
	if len(path) > 0 && len(marks) > 0 {
		if p := FormatPath(&pbv1.Path{Steps: path}); marks[p] {
			delete(marks, p)
			return tftypes.NewValue(typ, tftypes.UnknownValue), nil
		}
	}
	if x == nil {
		return tftypes.NewValue(typ, nil), nil
	}
	switch {
	case typ.Is(tftypes.String):
		s, ok := x.(string)
		if !ok {
			return tftypes.Value{}, at("expected a string, got %s", describe(x))
		}
		return tftypes.NewValue(typ, s), nil
	case typ.Is(tftypes.Bool):
		b, ok := x.(bool)
		if !ok {
			return tftypes.Value{}, at("expected a bool, got %s", describe(x))
		}
		return tftypes.NewValue(typ, b), nil
	case typ.Is(tftypes.Number):
		var text string
		switch n := x.(type) {
		case json.Number:
			text = string(n)
		case string:
			text = n
		default:
			return tftypes.Value{}, at("expected a number, got %s", describe(x))
		}
		f, _, err := big.ParseFloat(strings.TrimSpace(text), 10, 512, big.ToNearestEven)
		if err != nil {
			return tftypes.Value{}, at("invalid number %q", text)
		}
		return tftypes.NewValue(typ, f), nil
	case typ.Is(tftypes.List{}), typ.Is(tftypes.Set{}):
		arr, ok := x.([]any)
		if !ok {
			return tftypes.Value{}, at("expected an array, got %s", describe(x))
		}
		var elemType tftypes.Type
		if l, ok := typ.(tftypes.List); ok {
			elemType = l.ElementType
		} else {
			elemType = typ.(tftypes.Set).ElementType
		}
		elems := make([]tftypes.Value, len(arr))
		for i, e := range arr {
			v, err := fromGo(e, elemType, append(path, indexStep(int64(i))), marks, complete)
			if err != nil {
				return tftypes.Value{}, err
			}
			elems[i] = v
		}
		if _, isSet := typ.(tftypes.Set); isSet {
			if err := checkSetUnique(elems); err != nil {
				return tftypes.Value{}, at("%v", err)
			}
		}
		return tftypes.NewValue(typ, elems), nil
	case typ.Is(tftypes.Map{}):
		obj, ok := x.(map[string]any)
		if !ok {
			return tftypes.Value{}, at("expected an object (map), got %s", describe(x))
		}
		elemType := typ.(tftypes.Map).ElementType
		elems := make(map[string]tftypes.Value, len(obj))
		for k, e := range obj {
			v, err := fromGo(e, elemType, append(path, keyStep(k)), marks, complete)
			if err != nil {
				return tftypes.Value{}, err
			}
			elems[k] = v
		}
		return tftypes.NewValue(typ, elems), nil
	case typ.Is(tftypes.Object{}):
		obj, ok := x.(map[string]any)
		if !ok {
			return tftypes.Value{}, at("expected an object, got %s", describe(x))
		}
		ot := typ.(tftypes.Object)
		for k := range obj {
			if _, known := ot.AttributeTypes[k]; !known {
				return tftypes.Value{}, at("unknown attribute %q (not in the schema)", k)
			}
		}
		attrs := make(map[string]tftypes.Value, len(ot.AttributeTypes))
		for k, attrType := range ot.AttributeTypes {
			value, exists := obj[k]
			if complete && !exists {
				return tftypes.Value{}, at("missing attribute %q", k)
			}
			v, err := fromGo(value, attrType, append(path, attrStep(k)), marks, complete)
			if err != nil {
				return tftypes.Value{}, err
			}
			attrs[k] = v
		}
		return tftypes.NewValue(typ, attrs), nil
	}
	return tftypes.Value{}, at("unsupported schema type %s", typ)
}

func checkSetUnique(elems []tftypes.Value) error {
	for i := range elems {
		for j := i + 1; j < len(elems); j++ {
			// Unknown elements all compare equal, but they are distinct values.
			if elems[i].IsFullyKnown() && elems[j].IsFullyKnown() && elems[i].Equal(elems[j]) {
				return fmt.Errorf("set contains duplicate elements (index %d and %d)", i, j)
			}
		}
	}
	return nil
}

func describe(x any) string {
	switch x.(type) {
	case string:
		return "a string"
	case json.Number:
		return "a number"
	case bool:
		return "a bool"
	case []any:
		return "an array"
	case map[string]any:
		return "an object"
	}
	return fmt.Sprintf("%T", x)
}

func attrStep(name string) *pbv1.Path_Step {
	return &pbv1.Path_Step{Step: &pbv1.Path_Step_Attribute{Attribute: name}}
}

func keyStep(k string) *pbv1.Path_Step {
	return &pbv1.Path_Step{Step: &pbv1.Path_Step_Key{Key: k}}
}

func indexStep(i int64) *pbv1.Path_Step {
	return &pbv1.Path_Step{Step: &pbv1.Path_Step_Index{Index: i}}
}

// FormatPath renders a path the way Terraform users read it: name.tags["env"][0].
func FormatPath(p *pbv1.Path) string {
	if p == nil || len(p.Steps) == 0 {
		return "(root)"
	}
	var sb strings.Builder
	for i, s := range p.Steps {
		switch st := s.Step.(type) {
		case *pbv1.Path_Step_Attribute:
			if i > 0 {
				sb.WriteByte('.')
			}
			sb.WriteString(st.Attribute)
		case *pbv1.Path_Step_Key:
			fmt.Fprintf(&sb, "[%q]", st.Key)
		case *pbv1.Path_Step_Index:
			fmt.Fprintf(&sb, "[%d]", st.Index)
		}
	}
	return sb.String()
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
