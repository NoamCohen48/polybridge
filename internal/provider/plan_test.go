package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
	"github.com/NoamCohen48/polybridge/internal/schema"
	"github.com/NoamCohen48/polybridge/internal/values"
)

func str(flags func(*pbv1.Attribute)) *pbv1.Attribute {
	a := &pbv1.Attribute{Kind: &pbv1.Attribute_Type{Type: &pbv1.Type{Kind: &pbv1.Type_Primitive_{Primitive: pbv1.Type_PRIMITIVE_STRING}}}}
	flags(a)
	return a
}

func nestedAttr(n pbv1.NestedAttributes_Nesting, attrs map[string]*pbv1.Attribute) *pbv1.Attribute {
	return &pbv1.Attribute{Optional: true, Kind: &pbv1.Attribute_Nested{Nested: &pbv1.NestedAttributes{Nesting: n, Attributes: attrs}}}
}

var (
	opt      = func(a *pbv1.Attribute) { a.Optional = true }
	computed = func(a *pbv1.Attribute) { a.Computed = true }
)

func testDef(t *testing.T) *resourceDef {
	t.Helper()
	inner := func() map[string]*pbv1.Attribute {
		return map[string]*pbv1.Attribute{"owner": str(opt), "stamp": str(computed)}
	}
	rs := &pbv1.ResourceSchema{CustomPlan: true, Block: &pbv1.Block{Attributes: map[string]*pbv1.Attribute{
		"name":  str(opt),
		"hash":  str(computed),
		"meta":  nestedAttr(pbv1.NestedAttributes_NESTING_SINGLE, inner()),
		"parts": nestedAttr(pbv1.NestedAttributes_NESTING_LIST, inner()),
		"byKey": nestedAttr(pbv1.NestedAttributes_NESTING_MAP, inner()),
	}}}
	fs, err := schema.Resource(rs)
	if err != nil {
		t.Fatal(err)
	}
	return &resourceDef{name: "thing", wire: rs, schema: fs, typ: fs.Type().TerraformType(context.Background()).(tftypes.Object)}
}

func TestCheckFixed(t *testing.T) {
	def := testDef(t)
	decode := func(js string, unknown ...*pbv1.Path) tftypes.Value {
		v, err := values.FromJSONWithUnknown([]byte(js), def.typ, unknown)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	proposed := decode(`{"name":"a","meta":{"owner":"x"},"parts":[{"owner":"p"}],"byKey":{"k":{"owner":"q"}}}`)
	cases := map[string]struct {
		planned string
		want    string // empty: allowed
	}{
		"computed values filled in, at every depth": {
			`{"name":"a","hash":"h","meta":{"owner":"x","stamp":"s"},"parts":[{"owner":"p","stamp":"s"}],"byKey":{"k":{"owner":"q","stamp":"s"}}}`, ""},
		"top-level configured value":   {`{"name":"b","meta":{"owner":"x"},"parts":[{"owner":"p"}],"byKey":{"k":{"owner":"q"}}}`, "name"},
		"inside a single nested":       {`{"name":"a","meta":{"owner":"y"},"parts":[{"owner":"p"}],"byKey":{"k":{"owner":"q"}}}`, "meta.owner"},
		"inside a list element":        {`{"name":"a","meta":{"owner":"x"},"parts":[{"owner":"z"}],"byKey":{"k":{"owner":"q"}}}`, "parts[0].owner"},
		"inside a map element":         {`{"name":"a","meta":{"owner":"x"},"parts":[{"owner":"p"}],"byKey":{"k":{"owner":"z"}}}`, `byKey["k"].owner`},
		"element added to a list":      {`{"name":"a","meta":{"owner":"x"},"parts":[{"owner":"p"},{"owner":"p"}],"byKey":{"k":{"owner":"q"}}}`, "parts"},
		"nested attribute set to null": {`{"name":"a","meta":null,"parts":[{"owner":"p"}],"byKey":{"k":{"owner":"q"}}}`, "meta"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var d diag.Diagnostics
			checkFixed(&d, def, def.wire.GetBlock().GetAttributes(), proposed, decode(tc.planned), path.Empty())
			if tc.want == "" {
				if d.HasError() {
					t.Fatal(d)
				}
				return
			}
			if d.ErrorsCount() != 1 || !strings.Contains(d.Errors()[0].Detail(), "planned "+tc.want+" = ") {
				t.Fatalf("want one error about %s, got %v", tc.want, d)
			}
		})
	}

	// A configured value turned unknown is a change too.
	var d diag.Diagnostics
	unknownName := decode(`{"meta":{"owner":"x"},"parts":[{"owner":"p"}],"byKey":{"k":{"owner":"q"}}}`,
		&pbv1.Path{Steps: []*pbv1.Path_Step{{Step: &pbv1.Path_Step_Attribute{Attribute: "name"}}}})
	checkFixed(&d, def, def.wire.GetBlock().GetAttributes(), proposed, unknownName, path.Empty())
	if !d.HasError() {
		t.Fatal("configured value marked unknown was accepted")
	}
}
