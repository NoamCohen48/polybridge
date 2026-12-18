package schema

import (
	"context"
	"math/big"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
)

var num = &pbv1.Type{Kind: &pbv1.Type_Primitive_{Primitive: pbv1.Type_PRIMITIVE_NUMBER}}

func i64(n int64) *int64 { return &n }

func length(lo, hi *int64) *pbv1.Validator {
	return &pbv1.Validator{Kind: &pbv1.Validator_Length_{Length: &pbv1.Validator_Length{Min: lo, Max: hi}}}
}

func pattern(re, msg string) *pbv1.Validator {
	return &pbv1.Validator{Kind: &pbv1.Validator_Pattern_{Pattern: &pbv1.Validator_Pattern{Regex: re, Message: msg}}}
}

func oneOf(vals ...string) *pbv1.Validator {
	return &pbv1.Validator{Kind: &pbv1.Validator_OneOf_{OneOf: &pbv1.Validator_OneOf{Values: vals}}}
}

func rng(lo, hi string) *pbv1.Validator {
	return &pbv1.Validator{Kind: &pbv1.Validator_Range_{Range: &pbv1.Validator_Range{Min: lo, Max: hi}}}
}

func integer() *pbv1.Validator {
	return &pbv1.Validator{Kind: &pbv1.Validator_Integer_{Integer: &pbv1.Validator_Integer{}}}
}

func size(lo, hi *int64) *pbv1.Validator {
	return &pbv1.Validator{Kind: &pbv1.Validator_Size_{Size: &pbv1.Validator_Size{Min: lo, Max: hi}}}
}

func with(vs ...*pbv1.Validator) func(*pbv1.Attribute) {
	return func(a *pbv1.Attribute) {
		a.Optional = true
		a.Validators = vs
	}
}

// problems runs one compiled validator against a value.
func problems(t *testing.T, v *pbv1.Validator, sensitive bool, val attr.Value) string {
	t.Helper()
	c, _, err := compileOne(v, sensitive)
	if err != nil {
		t.Fatal(err)
	}
	var d diag.Diagnostics
	c.run(path.Root("x"), val, &d)
	var out []string
	for _, e := range d.Errors() {
		out = append(out, e.Detail())
	}
	return strings.Join(out, "; ")
}

func TestValidatorMessages(t *testing.T) {
	big := func(s string) types.Number {
		f, _, _ := new(big.Float).SetPrec(512).Parse(s, 10)
		return types.NumberValue(f)
	}
	list := func(n int) types.List {
		vs := make([]attr.Value, n)
		for i := range vs {
			vs[i] = types.StringValue("x")
		}
		return types.ListValueMust(types.StringType, vs)
	}
	cases := []struct {
		name string
		v    *pbv1.Validator
		val  attr.Value
		want string // substring of the error, "" for valid
	}{
		{"length ok", length(i64(1), i64(3)), types.StringValue("héé"), ""},
		{"length short", length(i64(2), nil), types.StringValue("a"), "Attribute x must be at least 2 characters long, got: 1"},
		{"length long", length(i64(1), i64(3)), types.StringValue("abcd"), "between 1 and 3 characters"},
		{"length exact", length(i64(2), i64(2)), types.StringValue("abc"), "exactly 2 characters"},
		{"pattern ok", pattern(`^[a-z]+$`, ""), types.StringValue("abc"), ""},
		{"pattern bad", pattern(`^[a-z]+$`, ""), types.StringValue("aB"), `must match the regular expression "^[a-z]+$", got: "aB"`},
		{"pattern message", pattern(`^[a-z]+$`, "must be lowercase"), types.StringValue("aB"), `Attribute x must be lowercase, got: "aB"`},
		{"one_of ok", oneOf("r", "rw"), types.StringValue("rw"), ""},
		{"one_of bad", oneOf("r", "rw"), types.StringValue("x"), `must be one of: "r", "rw", got: "x"`},
		{"range ok", rng("1", "65535"), big("80"), ""},
		{"range high", rng("1", "65535"), big("70000"), "must be between 1 and 65535, got: 70000"},
		{"range min only", rng("0.5", ""), big("0.25"), "must be at least 0.5, got: 0.25"},
		{"range exact big", rng("", "18446744073709551616"), big("18446744073709551617"), "at most 18446744073709551616"},
		{"integer ok", integer(), big("12345678901234567890"), ""},
		{"integer bad", integer(), big("1.5"), "must be a whole number, got: 1.5"},
		{"size ok", size(nil, i64(2)), list(2), ""},
		{"size bad", size(i64(1), nil), list(0), "must contain at least 1 element, got: 0"},
		{"null skipped", length(i64(5), nil), types.StringNull(), ""},
		{"unknown skipped", oneOf("a"), types.StringUnknown(), ""},
		{"unknown number skipped", integer(), types.NumberUnknown(), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := problems(t, tc.v, false, tc.val)
			if tc.want == "" && got != "" {
				t.Fatalf("expected valid, got %q", got)
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSensitiveValuesNotShown(t *testing.T) {
	got := problems(t, pattern(`^[a-z]+$`, ""), true, types.StringValue("Secret"))
	if got == "" || strings.Contains(got, "Secret") || strings.Contains(got, "got:") {
		t.Fatalf("sensitive value leaked or no error: %q", got)
	}
}

func TestValidatorsAttached(t *testing.T) {
	rs := resourceWith(map[string]*pbv1.Attribute{
		"name": typed(str, with(length(i64(1), nil), pattern(`^\w+$`, ""))),
		"port": typed(num, with(integer(), rng("1", "65535"))),
		"tags": typed(&pbv1.Type{Kind: &pbv1.Type_Map{Map: str}}, with(size(nil, i64(3)))),
		"rules": nested(pbv1.NestedAttributes_NESTING_LIST, map[string]*pbv1.Attribute{
			"proto": typed(str, with(oneOf("tcp", "udp"))),
		}, with(size(i64(1), nil))),
	})
	s, err := Resource(rs)
	if err != nil {
		t.Fatal(err)
	}
	if d := s.ValidateImplementation(context.Background()); d.HasError() {
		t.Fatal(d)
	}
	if n := len(s.Attributes["name"].(rschema.StringAttribute).Validators); n != 2 {
		t.Fatalf("name validators: %d", n)
	}
	if n := len(s.Attributes["port"].(rschema.NumberAttribute).Validators); n != 2 {
		t.Fatalf("port validators: %d", n)
	}
	if n := len(s.Attributes["tags"].(rschema.MapAttribute).Validators); n != 1 {
		t.Fatalf("tags validators: %d", n)
	}
	l := s.Attributes["rules"].(rschema.ListNestedAttribute)
	if len(l.Validators) != 1 || len(l.NestedObject.Attributes["proto"].(rschema.StringAttribute).Validators) != 1 {
		t.Fatal("nested validators not attached")
	}
}

func TestValidatorSchemaErrors(t *testing.T) {
	cases := map[string]struct {
		attr *pbv1.Attribute
		want string
	}{
		"computed only": {typed(str, func(a *pbv1.Attribute) {
			a.Computed = true
			a.Validators = []*pbv1.Validator{length(i64(1), nil)}
		}), "x: validators only apply to configurable"},
		"wrong type":    {typed(num, with(length(i64(1), nil))), "x: validator 0 (length) applies to string attributes"},
		"size on str":   {typed(str, with(size(i64(1), nil))), "(size) applies to list, set or map attributes"},
		"bad regex":     {typed(str, with(pattern(`(`, ""))), "x: validator 0: pattern"},
		"no bounds":     {typed(str, with(length(nil, nil))), "set min, max or both"},
		"inverted":      {typed(str, with(length(i64(5), i64(1)))), "min 5 is greater than max 1"},
		"negative":      {typed(str, with(length(i64(-1), nil))), "cannot be negative"},
		"bad decimal":   {typed(num, with(rng("ten", ""))), `range min: "ten" is not a decimal number`},
		"range order":   {typed(num, with(rng("10", "1"))), "greater than max"},
		"empty one_of":  {typed(str, with(oneOf())), "at least one value"},
		"no kind":       {typed(str, with(&pbv1.Validator{})), "no kind set"},
		"single nested": {nested(pbv1.NestedAttributes_NESTING_SINGLE, map[string]*pbv1.Attribute{"a": typed(str, optional)}, with(size(i64(1), nil))), "applies to list, set or map"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Resource(resourceWith(map[string]*pbv1.Attribute{"x": tc.attr}))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestRules(t *testing.T) {
	block := &pbv1.Block{Attributes: map[string]*pbv1.Attribute{
		"a":  typed(str, optional),
		"b":  typed(str, optional),
		"c":  typed(str, optional),
		"id": typed(str, computed),
	}}
	typ := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"a": tftypes.String, "b": tftypes.String, "c": tftypes.String, "id": tftypes.String,
	}}
	const set, null, unk = "set", "null", "unknown"
	cfg := func(a, b, c string) tfsdk.Config {
		v := func(s string) tftypes.Value {
			switch s {
			case null:
				return tftypes.NewValue(tftypes.String, nil)
			case unk:
				return tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
			}
			return tftypes.NewValue(tftypes.String, "x")
		}
		return tfsdk.Config{Raw: tftypes.NewValue(typ, map[string]tftypes.Value{
			"a": v(a), "b": v(b), "c": v(c), "id": tftypes.NewValue(tftypes.String, nil),
		})}
	}
	rule := func(k pbv1.ConfigRule_Kind) Rule {
		b := &pbv1.Block{Attributes: block.Attributes, Rules: []*pbv1.ConfigRule{{Kind: k, Attributes: []string{"a", "b", "c"}}}}
		rs, err := Rules(b)
		if err != nil {
			t.Fatal(err)
		}
		return rs[0]
	}
	cases := []struct {
		kind    pbv1.ConfigRule_Kind
		a, b, c string
		want    string
	}{
		{pbv1.ConfigRule_KIND_CONFLICTING, set, null, null, ""},
		{pbv1.ConfigRule_KIND_CONFLICTING, set, null, set, "Only one of a, b, c may be set, but a, c are all set."},
		{pbv1.ConfigRule_KIND_CONFLICTING, set, unk, null, ""},
		{pbv1.ConfigRule_KIND_REQUIRED_TOGETHER, null, null, null, ""},
		{pbv1.ConfigRule_KIND_REQUIRED_TOGETHER, set, set, set, ""},
		{pbv1.ConfigRule_KIND_REQUIRED_TOGETHER, set, null, null, "a set and b, c missing"},
		{pbv1.ConfigRule_KIND_REQUIRED_TOGETHER, set, unk, null, ""},
		{pbv1.ConfigRule_KIND_AT_LEAST_ONE_OF, null, null, null, "At least one of a, b, c must be set."},
		{pbv1.ConfigRule_KIND_AT_LEAST_ONE_OF, null, unk, null, ""},
		{pbv1.ConfigRule_KIND_AT_LEAST_ONE_OF, null, set, set, ""},
		{pbv1.ConfigRule_KIND_EXACTLY_ONE_OF, null, set, null, ""},
		{pbv1.ConfigRule_KIND_EXACTLY_ONE_OF, set, set, null, "Exactly one of a, b, c must be set, but a, b are all set."},
		{pbv1.ConfigRule_KIND_EXACTLY_ONE_OF, null, null, null, "Exactly one of a, b, c must be set."},
		{pbv1.ConfigRule_KIND_EXACTLY_ONE_OF, null, unk, null, ""},
	}
	for _, tc := range cases {
		var d diag.Diagnostics
		rule(tc.kind).check(cfg(tc.a, tc.b, tc.c), &d)
		got := ""
		if d.HasError() {
			got = d.Errors()[0].Detail()
		}
		if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s a=%s b=%s c=%s: got %q, want %q", ruleName(tc.kind), tc.a, tc.b, tc.c, got, tc.want)
		}
	}

	for name, tc := range map[string]struct {
		r    *pbv1.ConfigRule
		want string
	}{
		"no kind":    {&pbv1.ConfigRule{Attributes: []string{"a", "b"}}, "kind must be set"},
		"one attr":   {&pbv1.ConfigRule{Kind: pbv1.ConfigRule_KIND_CONFLICTING, Attributes: []string{"a"}}, "at least two"},
		"unknown":    {&pbv1.ConfigRule{Kind: pbv1.ConfigRule_KIND_CONFLICTING, Attributes: []string{"a", "z"}}, `no attribute "z"`},
		"computed":   {&pbv1.ConfigRule{Kind: pbv1.ConfigRule_KIND_CONFLICTING, Attributes: []string{"a", "id"}}, "id is not configurable"},
		"duplicated": {&pbv1.ConfigRule{Kind: pbv1.ConfigRule_KIND_CONFLICTING, Attributes: []string{"a", "a"}}, "listed twice"},
	} {
		_, err := Rules(&pbv1.Block{Attributes: block.Attributes, Rules: []*pbv1.ConfigRule{tc.r}})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}

func TestReadablePath(t *testing.T) {
	setElem := types.ObjectValueMust(map[string]attr.Type{"u": types.StringType}, map[string]attr.Value{"u": types.StringValue("x")})
	p := path.Root("acl").AtSetValue(setElem).AtName("access")
	if got := Readable(p); got != "acl.access" {
		t.Fatalf("set path: %q", got)
	}
	if got := Readable(path.Root("rules").AtListIndex(2).AtName("tags").AtMapKey("env")); got != `rules[2].tags["env"]` {
		t.Fatalf("list/map path: %q", got)
	}
}

func TestElementValidators(t *testing.T) {
	each := func(t *pbv1.Type, vs ...*pbv1.Validator) *pbv1.Attribute {
		return typed(t, func(a *pbv1.Attribute) { a.Optional = true; a.ElementValidators = vs })
	}
	listOf := func(e *pbv1.Type) *pbv1.Type { return &pbv1.Type{Kind: &pbv1.Type_List{List: e}} }
	setOf := func(e *pbv1.Type) *pbv1.Type { return &pbv1.Type{Kind: &pbv1.Type_Set{Set: e}} }
	mapOf := func(e *pbv1.Type) *pbv1.Type { return &pbv1.Type{Kind: &pbv1.Type_Map{Map: e}} }
	run := func(a *pbv1.Attribute, v attr.Value) []string {
		t.Helper()
		cs, err := compile(a, scope{path: "x"})
		if err != nil {
			t.Fatal(err)
		}
		var d diag.Diagnostics
		for _, c := range cs {
			c.run(path.Root("x"), v, &d)
		}
		var out []string
		for _, e := range d.Errors() {
			out = append(out, e.Detail())
		}
		return out
	}
	s := func(xs ...string) []attr.Value {
		out := make([]attr.Value, len(xs))
		for i, x := range xs {
			out[i] = types.StringValue(x)
		}
		return out
	}

	got := run(each(listOf(str), pattern(`^[a-z]+$`, "must be lowercase")),
		types.ListValueMust(types.StringType, append(s("ok", "BAD"), types.StringUnknown(), types.StringNull())))
	if want := `Attribute x[1] must be lowercase, got: "BAD"`; len(got) != 1 || got[0] != want {
		t.Errorf("list: %q, want %q", got, want)
	}

	got = run(each(mapOf(num), integer(), rng("0", "10")), types.MapValueMust(types.NumberType, map[string]attr.Value{
		"b": types.NumberValue(big.NewFloat(1.5)), "a": types.NumberValue(big.NewFloat(11)), "c": types.NumberValue(big.NewFloat(3)),
	}))
	want := []string{`Attribute x["a"] must be between 0 and 10, got: 11`, `Attribute x["b"] must be a whole number, got: 1.5`}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("map: %q, want %q", got, want)
	}

	got = run(each(setOf(str), oneOf("r", "w")), types.SetValueMust(types.StringType, s("r", "x")))
	if want := `Attribute element of x must be one of: "r", "w", got: "x"`; len(got) != 1 || got[0] != want {
		t.Errorf("set: %q, want %q", got, want)
	}

	// Collection-level and element checks together.
	both := each(listOf(str), length(i64(1), nil))
	both.Validators = []*pbv1.Validator{size(nil, i64(1))}
	if got := run(both, types.ListValueMust(types.StringType, s("", "a"))); len(got) != 2 {
		t.Errorf("size + element: %q", got)
	}

	// Attached to the framework attribute, and schema errors.
	rs, err := Resource(resourceWith(map[string]*pbv1.Attribute{"x": each(listOf(str), length(i64(1), nil))}))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(rs.Attributes["x"].(rschema.ListAttribute).Validators); n != 1 {
		t.Errorf("list validators attached: %d", n)
	}
	for name, tc := range map[string]struct {
		attr *pbv1.Attribute
		want string
	}{
		"on a string":     {each(str, length(i64(1), nil)), "element validators apply to lists, sets and maps of strings or numbers"},
		"list of bools":   {each(listOf(boolean), oneOf("a")), "element validators apply to lists"},
		"list of lists":   {each(listOf(listOf(str)), length(i64(1), nil)), "element validators apply to lists"},
		"wrong kind":      {each(listOf(num), length(i64(1), nil)), "element validator 0 (length) applies to string elements"},
		"nested list":     {nested(pbv1.NestedAttributes_NESTING_LIST, map[string]*pbv1.Attribute{"a": typed(str, optional)}, func(a *pbv1.Attribute) { a.Optional = true; a.ElementValidators = []*pbv1.Validator{size(i64(1), nil)} }), "element validators apply to lists"},
		"bad element arg": {each(listOf(str), pattern(`(`, "")), "element validator 0: pattern"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Resource(resourceWith(map[string]*pbv1.Attribute{"x": tc.attr}))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}
