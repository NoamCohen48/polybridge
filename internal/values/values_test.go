package values

import (
	"math/big"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
)

var objType = tftypes.Object{AttributeTypes: map[string]tftypes.Type{
	"name":  tftypes.String,
	"count": tftypes.Number,
	"on":    tftypes.Bool,
	"tags":  tftypes.Map{ElementType: tftypes.String},
	"ports": tftypes.List{ElementType: tftypes.Number},
	"users": tftypes.Set{ElementType: tftypes.String},
	"nested": tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"x": tftypes.String,
	}},
}}

func num(s string) *big.Float {
	f, _, err := big.ParseFloat(s, 10, 512, big.ToNearestEven)
	if err != nil {
		panic(err)
	}
	return f
}

func fullValue() tftypes.Value {
	return tftypes.NewValue(objType, map[string]tftypes.Value{
		"name":  tftypes.NewValue(tftypes.String, "team"),
		"count": tftypes.NewValue(tftypes.Number, num("42")),
		"on":    tftypes.NewValue(tftypes.Bool, true),
		"tags": tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{
			"env": tftypes.NewValue(tftypes.String, "dev"),
		}),
		"ports": tftypes.NewValue(tftypes.List{ElementType: tftypes.Number}, []tftypes.Value{
			tftypes.NewValue(tftypes.Number, num("80")),
			tftypes.NewValue(tftypes.Number, num("0.5")),
		}),
		"users": tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, []tftypes.Value{
			tftypes.NewValue(tftypes.String, "a"),
			tftypes.NewValue(tftypes.String, "b"),
		}),
		"nested": tftypes.NewValue(objType.AttributeTypes["nested"], map[string]tftypes.Value{
			"x": tftypes.NewValue(tftypes.String, nil),
		}),
	})
}

func TestRoundTrip(t *testing.T) {
	in := fullValue()
	data, unknown, err := ToJSON(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(unknown) != 0 {
		t.Fatalf("unexpected unknowns: %v", unknown)
	}
	want := `{"count":42,"name":"team","nested":{"x":null},"on":true,"ports":[80,0.5],"tags":{"env":"dev"},"users":["a","b"]}`
	if string(data) != want {
		t.Fatalf("json:\n got %s\nwant %s", data, want)
	}
	out, err := FromJSON(data, objType)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Equal(in) {
		t.Fatalf("round trip mismatch:\n got %s\nwant %s", out, in)
	}
}

func TestCompleteStateRequiresNestedAttributes(t *testing.T) {
	data, _, err := ToJSON(fullValue())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := FromCompleteJSON(data, objType); err != nil {
		t.Fatalf("explicit null should be accepted: %v", err)
	}
	for invalid, want := range map[string]string{
		strings.Replace(string(data), `"nested":{"x":null}`, `"nested":{}`, 1): `nested: missing attribute "x"`,
		string(data) + "]": "invalid JSON",
	} {
		if _, err := FromCompleteJSON([]byte(invalid), objType); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("got %v, want %q", err, want)
		}
	}
}

func TestUnknownsBecomeNullWithPaths(t *testing.T) {
	v := tftypes.NewValue(objType, map[string]tftypes.Value{
		"name":  tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"count": tftypes.NewValue(tftypes.Number, nil),
		"on":    tftypes.NewValue(tftypes.Bool, nil),
		"tags": tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{
			"env": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		}),
		"ports":  tftypes.NewValue(tftypes.List{ElementType: tftypes.Number}, tftypes.UnknownValue),
		"users":  tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, nil),
		"nested": tftypes.NewValue(objType.AttributeTypes["nested"], nil),
	})
	data, unknown, err := ToJSON(v)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"count":null,"name":null,"nested":null,"on":null,"ports":null,"tags":{"env":null},"users":null}`; string(data) != want {
		t.Fatalf("json:\n got %s\nwant %s", data, want)
	}
	var got []string
	for _, p := range unknown {
		got = append(got, FormatPath(p))
	}
	if want := `name ports tags["env"]`; strings.Join(got, " ") != want {
		t.Fatalf("unknown paths: got %q want %q", strings.Join(got, " "), want)
	}
}

func TestFromJSONWithUnknown(t *testing.T) {
	v := tftypes.NewValue(objType, map[string]tftypes.Value{
		"name":  tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"count": tftypes.NewValue(tftypes.Number, 1),
		"on":    tftypes.NewValue(tftypes.Bool, nil),
		"tags": tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{
			"env": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		}),
		"ports": tftypes.NewValue(tftypes.List{ElementType: tftypes.Number}, []tftypes.Value{
			tftypes.NewValue(tftypes.Number, 80), tftypes.NewValue(tftypes.Number, tftypes.UnknownValue),
		}),
		"users":  tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, tftypes.UnknownValue),
		"nested": tftypes.NewValue(objType.AttributeTypes["nested"], nil),
	})
	data, unknown, err := ToJSON(v)
	if err != nil {
		t.Fatal(err)
	}
	back, err := FromJSONWithUnknown(data, objType, unknown)
	if err != nil {
		t.Fatal(err)
	}
	if !back.Equal(v) {
		t.Fatalf("round trip mismatch:\n got %s\nwant %s", back, v)
	}

	path := func(steps ...*pbv1.Path_Step) []*pbv1.Path { return []*pbv1.Path{{Steps: steps}} }
	for name, tc := range map[string]struct {
		unknown []*pbv1.Path
		want    string
	}{
		"root":           {[]*pbv1.Path{{}}, "the whole value cannot be unknown"},
		"missing index":  {path(attrStep("ports"), indexStep(5)), "unknown path ports[5] does not exist"},
		"null parent":    {path(attrStep("nested"), attrStep("x")), "unknown path nested.x does not exist"},
		"key, not field": {path(keyStep("name")), `unknown path ["name"] does not exist`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := FromJSONWithUnknown(data, objType, tc.unknown)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestNumberEncoding(t *testing.T) {
	cases := map[string]string{
		"0":                        `0`,
		"-17":                      `-17`,
		"9007199254740992":         `9007199254740992`,   // 2^53: safe
		"9007199254740993":         `"9007199254740993"`, // 2^53+1: string
		"123456789012345678901234": `"123456789012345678901234"`,
		"0.1":                      `"0.1"`, // not exactly representable as float64
		"0.5":                      `0.5`,
		"1e-3":                     `"0.001"`,
	}
	typ := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"n": tftypes.Number}}
	for in, want := range cases {
		v := tftypes.NewValue(typ, map[string]tftypes.Value{"n": tftypes.NewValue(tftypes.Number, num(in))})
		data, _, err := ToJSON(v)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSuffix(strings.TrimPrefix(string(data), `{"n":`), "}"); got != want {
			t.Errorf("%s: got %s want %s", in, got, want)
		}
		// Whatever the encoding, decoding must give back the exact number.
		back, err := FromJSON(data, typ)
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if !back.Equal(v) {
			t.Errorf("%s: lossy round trip: %s", in, back)
		}
	}
}

func TestFromJSONMissingAttributesAreNull(t *testing.T) {
	v, err := FromJSON([]byte(`{"name":"x"}`), objType)
	if err != nil {
		t.Fatal(err)
	}
	var attrs map[string]tftypes.Value
	if err := v.As(&attrs); err != nil {
		t.Fatal(err)
	}
	if !attrs["count"].IsNull() || !attrs["tags"].IsNull() {
		t.Fatalf("missing attributes should be null: %s", v)
	}
}

func TestFromJSONErrorsNameThePath(t *testing.T) {
	cases := map[string]string{
		`{"nmae":"x"}`:          `(root): unknown attribute "nmae"`,
		`{"count":"many"}`:      `count: invalid number "many"`,
		`{"on":"yes"}`:          `on: expected a bool, got a string`,
		`{"tags":{"env":3}}`:    `tags["env"]: expected a string, got a number`,
		`{"ports":[1,"x"]}`:     `ports[1]: invalid number "x"`,
		`{"nested":{"x":1}}`:    `nested.x: expected a string, got a number`,
		`{"users":["a","a"]}`:   `users: set contains duplicate elements`,
		`["not an object"]`:     `(root): expected an object, got an array`,
		`{"name":"x"} trailing`: `trailing data`,
		``:                      `empty value`,
	}
	for in, want := range cases {
		_, err := FromJSON([]byte(in), objType)
		if err == nil {
			t.Errorf("%s: expected error containing %q", in, want)
			continue
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s:\n got  %v\n want ...%s...", in, err, want)
		}
	}
}

func FuzzFromJSON(f *testing.F) {
	f.Add([]byte(`{"name":"x","count":1,"tags":{"a":"b"},"ports":[1,2],"users":["u"]}`))
	f.Add([]byte(`{"count":"1e400"}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := FromJSON(data, objType)
		if err != nil {
			return
		}
		// Anything we accept must re-encode and decode to the same value.
		again, unknown, err := ToJSON(v)
		if err != nil || len(unknown) != 0 {
			t.Fatalf("re-encode: %v %v", err, unknown)
		}
		v2, err := FromJSON(again, objType)
		if err != nil {
			t.Fatalf("decode of our own output failed: %v (%s)", err, again)
		}
		if !v2.Equal(v) {
			t.Fatalf("unstable round trip:\n%s\n%s", v, v2)
		}
	})
}

// Two unknown set elements compare equal but are distinct values, e.g.
// tags = [a.id, b.id] before apply.
func TestSetWithSeveralUnknownElementsRoundTrips(t *testing.T) {
	typ := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"s": tftypes.Set{ElementType: tftypes.String}}}
	v := tftypes.NewValue(typ, map[string]tftypes.Value{
		"s": tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, []tftypes.Value{
			tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			tftypes.NewValue(tftypes.String, "x"),
		}),
	})
	data, unknown, err := ToJSON(v)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := FromJSONWithUnknown(data, typ, unknown); err != nil {
		t.Fatalf("round trip: %v", err)
	}
}

func TestHugeIntegersEncodeQuickly(t *testing.T) {
	f, _, err := big.ParseFloat("1e5000", 10, 512, big.ToNearestEven)
	if err != nil {
		t.Fatal(err)
	}
	if s, ok := encodeNumber(f).(string); !ok || len(s) > 100 {
		t.Fatalf("encodeNumber(1e5000) = %v", encodeNumber(f))
	}
}
