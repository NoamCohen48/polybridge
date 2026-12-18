package schema

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
)

var str = &pbv1.Type{Kind: &pbv1.Type_Primitive_{Primitive: pbv1.Type_PRIMITIVE_STRING}}

func typed(t *pbv1.Type, mod func(*pbv1.Attribute)) *pbv1.Attribute {
	a := &pbv1.Attribute{Kind: &pbv1.Attribute_Type{Type: t}}
	mod(a)
	return a
}

func nested(n pbv1.NestedAttributes_Nesting, attrs map[string]*pbv1.Attribute, mod func(*pbv1.Attribute)) *pbv1.Attribute {
	a := &pbv1.Attribute{Kind: &pbv1.Attribute_Nested{Nested: &pbv1.NestedAttributes{Nesting: n, Attributes: attrs}}}
	mod(a)
	return a
}

func required(a *pbv1.Attribute) { a.Required = true }
func optional(a *pbv1.Attribute) { a.Optional = true }
func computed(a *pbv1.Attribute) { a.Computed = true }
func replace(a *pbv1.Attribute) {
	a.Required = true
	a.Plan = &pbv1.PlanHints{RequiresReplace: true}
}
func stableID(a *pbv1.Attribute) {
	a.Computed = true
	a.Plan = &pbv1.PlanHints{UseStateForUnknown: true}
}

func resourceWith(attrs map[string]*pbv1.Attribute) *pbv1.ResourceSchema {
	return &pbv1.ResourceSchema{Block: &pbv1.Block{Attributes: attrs}}
}

func TestNestedResourceSchema(t *testing.T) {
	ctx := context.Background()
	rs := resourceWith(map[string]*pbv1.Attribute{
		"name": typed(str, replace),
		"meta": nested(pbv1.NestedAttributes_NESTING_SINGLE, map[string]*pbv1.Attribute{
			"owner":      typed(str, optional),
			"written_at": typed(str, computed),
		}, optional),
		"rules": nested(pbv1.NestedAttributes_NESTING_LIST, map[string]*pbv1.Attribute{
			"name": typed(str, replace),
			"id":   typed(str, stableID),
		}, optional),
		"acl": nested(pbv1.NestedAttributes_NESTING_SET, map[string]*pbv1.Attribute{
			"user": typed(str, required),
		}, optional),
		"envs": nested(pbv1.NestedAttributes_NESTING_MAP, map[string]*pbv1.Attribute{
			"url": typed(str, required),
		}, optional),
	})
	s, err := Resource(rs)
	if err != nil {
		t.Fatal(err)
	}
	if diags := s.ValidateImplementation(ctx); diags.HasError() {
		t.Fatalf("framework rejected the schema: %v", diags)
	}

	obj := func(attrs map[string]tftypes.Type) tftypes.Object { return tftypes.Object{AttributeTypes: attrs} }
	want := obj(map[string]tftypes.Type{
		"name":  tftypes.String,
		"meta":  obj(map[string]tftypes.Type{"owner": tftypes.String, "written_at": tftypes.String}),
		"rules": tftypes.List{ElementType: obj(map[string]tftypes.Type{"name": tftypes.String, "id": tftypes.String})},
		"acl":   tftypes.Set{ElementType: obj(map[string]tftypes.Type{"user": tftypes.String})},
		"envs":  tftypes.Map{ElementType: obj(map[string]tftypes.Type{"url": tftypes.String})},
	})
	if got := s.Type().TerraformType(ctx); !got.Equal(want) {
		t.Fatalf("type:\n got %s\nwant %s", got, want)
	}

	rules := s.Attributes["rules"].(rschema.ListNestedAttribute)
	if n := len(rules.NestedObject.Attributes["name"].(rschema.StringAttribute).PlanModifiers); n != 1 {
		t.Errorf("rules[*].name: want 1 plan modifier (requires_replace), got %d", n)
	}
	if n := len(rules.NestedObject.Attributes["id"].(rschema.StringAttribute).PlanModifiers); n != 1 {
		t.Errorf("rules[*].id: want 1 plan modifier (use_state_for_unknown), got %d", n)
	}
	if n := len(s.Attributes["name"].(rschema.StringAttribute).PlanModifiers); n != 1 {
		t.Errorf("name: want 1 plan modifier, got %d", n)
	}
}

func TestSchemaErrorsNameTheAttribute(t *testing.T) {
	cases := map[string]struct {
		attrs map[string]*pbv1.Attribute
		want  string
	}{
		"required+computed deep": {map[string]*pbv1.Attribute{
			"rules": nested(pbv1.NestedAttributes_NESTING_LIST, map[string]*pbv1.Attribute{
				"port": typed(str, func(a *pbv1.Attribute) { a.Required, a.Computed = true, true }),
			}, optional),
		}, `rules[*].port: required cannot be combined`},
		"no flags": {map[string]*pbv1.Attribute{"x": typed(str, func(*pbv1.Attribute) {})},
			`x: set one of required, optional or computed`},
		"hint inside set": {map[string]*pbv1.Attribute{
			"acl": nested(pbv1.NestedAttributes_NESTING_SET, map[string]*pbv1.Attribute{"user": typed(str, replace)}, optional),
		}, `acl[*].user: plan hints are not supported inside set-nested`},
		"use_state on non-computed": {map[string]*pbv1.Attribute{
			"x": typed(str, func(a *pbv1.Attribute) { a.Optional = true; a.Plan = &pbv1.PlanHints{UseStateForUnknown: true} }),
		}, `x: use_state_for_unknown only applies to computed`},
		"no kind": {map[string]*pbv1.Attribute{"x": {Optional: true}}, `x: set either type or nested`},
		"empty nested": {map[string]*pbv1.Attribute{
			"m": nested(pbv1.NestedAttributes_NESTING_SINGLE, nil, optional),
		}, `m: nested attributes need at least one attribute`},
		"unspecified nesting": {map[string]*pbv1.Attribute{
			"m": nested(pbv1.NestedAttributes_NESTING_UNSPECIFIED, map[string]*pbv1.Attribute{"a": typed(str, optional)}, optional),
		}, `m: nested.nesting must be`},
		"map element path": {map[string]*pbv1.Attribute{
			"envs": nested(pbv1.NestedAttributes_NESTING_MAP, map[string]*pbv1.Attribute{"url": typed(str, func(*pbv1.Attribute) {})}, optional),
		}, `envs["*"].url: set one of`},
	}
	for name, c := range cases {
		_, err := Resource(resourceWith(c.attrs))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s:\n got  %v\n want ...%s...", name, err, c.want)
		}
	}
}

func TestProviderAndDataSourceRules(t *testing.T) {
	_, err := Provider(&pbv1.Block{Attributes: map[string]*pbv1.Attribute{
		"auth": nested(pbv1.NestedAttributes_NESTING_SINGLE, map[string]*pbv1.Attribute{"token": typed(str, computed)}, optional),
	}})
	if err == nil || !strings.Contains(err.Error(), `auth.token: provider configuration attributes cannot be computed`) {
		t.Errorf("provider computed: got %v", err)
	}
	_, err = DataSource(resourceWith(map[string]*pbv1.Attribute{"x": typed(str, replace)}))
	if err == nil || !strings.Contains(err.Error(), "plan hints only apply to managed resources") {
		t.Errorf("data source hint: got %v", err)
	}
	ds, err := DataSource(resourceWith(map[string]*pbv1.Attribute{
		"items": nested(pbv1.NestedAttributes_NESTING_LIST, map[string]*pbv1.Attribute{"v": typed(str, computed)}, computed),
	}))
	if err != nil {
		t.Fatal(err)
	}
	if diags := ds.ValidateImplementation(context.Background()); diags.HasError() {
		t.Fatalf("framework rejected data source schema: %v", diags)
	}
}

func TestExistsInState(t *testing.T) {
	ctx := context.Background()
	elem := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"name": tftypes.String}}
	typ := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"rules": tftypes.List{ElementType: elem},
		"meta":  elem,
	}}
	state := tftypes.NewValue(typ, map[string]tftypes.Value{
		"rules": tftypes.NewValue(tftypes.List{ElementType: elem}, []tftypes.Value{
			tftypes.NewValue(elem, map[string]tftypes.Value{"name": tftypes.NewValue(tftypes.String, "a")}),
		}),
		"meta": tftypes.NewValue(elem, nil),
	})
	cases := map[string]struct {
		p    path.Path
		want bool
	}{
		"existing element":  {path.Root("rules").AtListIndex(0), true},
		"new element":       {path.Root("rules").AtListIndex(1), false},
		"null nested":       {path.Root("meta"), false},
		"missing attribute": {path.Root("nope"), false},
	}
	for name, c := range cases {
		if got := existsInState(ctx, c.p, state); got != c.want {
			t.Errorf("%s: got %v want %v", name, got, c.want)
		}
	}
}

// Regression: the framework's UseStateForUnknown plans null for computed
// values in a newly added list element; ours must leave them unknown.
func TestUseStateKeepsNewElementsUnknown(t *testing.T) {
	ctx := context.Background()
	someState := tfsdk.State{Raw: tftypes.NewValue(tftypes.Object{}, map[string]tftypes.Value{})}
	cases := map[string]struct {
		prior types.String
		want  types.String
	}{
		"existing element keeps prior": {types.StringValue("id-1"), types.StringValue("id-1")},
		"new element stays unknown":    {types.StringNull(), types.StringUnknown()},
	}
	for name, c := range cases {
		req := planmodifier.StringRequest{State: someState, ConfigValue: types.StringNull(), PlanValue: types.StringUnknown(), StateValue: c.prior}
		resp := &planmodifier.StringResponse{PlanValue: req.PlanValue}
		useState{}.PlanModifyString(ctx, req, resp)
		if !resp.PlanValue.Equal(c.want) {
			t.Errorf("%s: got %s want %s", name, resp.PlanValue, c.want)
		}
	}
}
