package schema

import (
	"context"
	"math/big"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
)

var boolean = &pbv1.Type{Kind: &pbv1.Type_Primitive_{Primitive: pbv1.Type_PRIMITIVE_BOOL}}

func dflt(js string, extra ...func(*pbv1.Attribute)) func(*pbv1.Attribute) {
	return func(a *pbv1.Attribute) {
		a.Optional, a.Computed = true, true
		a.DefaultValue = []byte(js)
		for _, f := range extra {
			f(a)
		}
	}
}

func TestResourceDefaults(t *testing.T) {
	ctx := context.Background()
	rs := resourceWith(map[string]*pbv1.Attribute{
		"name":    typed(str, dflt(`"web"`)),
		"port":    typed(num, dflt(`8080`)),
		"big":     typed(num, dflt(`"18446744073709551617"`)),
		"enabled": typed(boolean, dflt(`false`)),
		"tags":    typed(&pbv1.Type{Kind: &pbv1.Type_Map{Map: str}}, dflt(`{"env":"dev"}`)),
		"zones":   typed(&pbv1.Type{Kind: &pbv1.Type_List{List: str}}, dflt(`[]`)),
		"rules": nested(pbv1.NestedAttributes_NESTING_LIST, map[string]*pbv1.Attribute{
			"proto": typed(str, dflt(`"tcp"`)),
			"port":  typed(num, required),
		}, dflt(`[{"proto":"udp","port":53}]`)),
		"meta": nested(pbv1.NestedAttributes_NESTING_SINGLE, map[string]*pbv1.Attribute{
			"owner": typed(str, optional),
		}, dflt(`{"owner":null}`)),
	})
	s, err := Resource(rs)
	if err != nil {
		t.Fatal(err)
	}
	if d := s.ValidateImplementation(ctx); d.HasError() {
		t.Fatal(d)
	}
	run := func(d interface{ Description(context.Context) string }) attr.Value {
		switch x := d.(type) {
		case defaults.String:
			var r defaults.StringResponse
			x.DefaultString(ctx, defaults.StringRequest{}, &r)
			return r.PlanValue
		case defaults.Number:
			var r defaults.NumberResponse
			x.DefaultNumber(ctx, defaults.NumberRequest{}, &r)
			return r.PlanValue
		case defaults.Bool:
			var r defaults.BoolResponse
			x.DefaultBool(ctx, defaults.BoolRequest{}, &r)
			return r.PlanValue
		case defaults.List:
			var r defaults.ListResponse
			x.DefaultList(ctx, defaults.ListRequest{}, &r)
			return r.PlanValue
		case defaults.Map:
			var r defaults.MapResponse
			x.DefaultMap(ctx, defaults.MapRequest{}, &r)
			return r.PlanValue
		case defaults.Object:
			var r defaults.ObjectResponse
			x.DefaultObject(ctx, defaults.ObjectRequest{}, &r)
			return r.PlanValue
		}
		t.Fatalf("unexpected default %T", d)
		return nil
	}
	a := s.Attributes
	if v := run(a["name"].(rschema.StringAttribute).Default); !v.Equal(types.StringValue("web")) {
		t.Errorf("name: %v", v)
	}
	if v := run(a["port"].(rschema.NumberAttribute).Default); !v.Equal(types.NumberValue(big.NewFloat(8080))) {
		t.Errorf("port: %v", v)
	}
	want, _, _ := new(big.Float).SetPrec(512).Parse("18446744073709551617", 10)
	if v := run(a["big"].(rschema.NumberAttribute).Default).(types.Number); v.ValueBigFloat().Cmp(want) != 0 {
		t.Errorf("big: %v (precision lost)", v)
	}
	if v := run(a["enabled"].(rschema.BoolAttribute).Default); !v.Equal(types.BoolValue(false)) {
		t.Errorf("enabled: %v", v)
	}
	if v := run(a["tags"].(rschema.MapAttribute).Default).(types.Map); len(v.Elements()) != 1 {
		t.Errorf("tags: %v", v)
	}
	if v := run(a["zones"].(rschema.ListAttribute).Default).(types.List); v.IsNull() || len(v.Elements()) != 0 {
		t.Errorf("zones: %v", v)
	}
	rules := a["rules"].(rschema.ListNestedAttribute)
	if v := run(rules.Default).(types.List); len(v.Elements()) != 1 {
		t.Errorf("rules: %v", v)
	}
	if v := run(rules.NestedObject.Attributes["proto"].(rschema.StringAttribute).Default); !v.Equal(types.StringValue("tcp")) {
		t.Errorf("rules[*].proto: %v", v)
	}
	if v := run(a["meta"].(rschema.SingleNestedAttribute).Default).(types.Object); v.IsNull() {
		t.Errorf("meta: %v", v)
	}
}

func TestDefaultErrors(t *testing.T) {
	cases := map[string]struct {
		attr *pbv1.Attribute
		want string
	}{
		"not computed": {typed(str, func(a *pbv1.Attribute) { a.Optional = true; a.DefaultValue = []byte(`"x"`) }),
			"x: an attribute with a default must be optional and computed"},
		"wrong type":      {typed(num, dflt(`"ten"`)), "x: invalid default"},
		"unknown field":   {nested(pbv1.NestedAttributes_NESTING_SINGLE, map[string]*pbv1.Attribute{"a": typed(str, optional)}, dflt(`{"a":"x","b":1}`)), "x: invalid default"},
		"null":            {typed(str, dflt(`null`)), "x: the default cannot be null"},
		"bad json":        {typed(str, dflt(`{`)), "invalid JSON"},
		"fails validator": {typed(str, dflt(`"udp"`, func(a *pbv1.Attribute) { a.Validators = []*pbv1.Validator{oneOf("tcp")} })), `x: the default fails its own validator: must be one of: "tcp", got: "udp"`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Resource(resourceWith(map[string]*pbv1.Attribute{"x": tc.attr}))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}

	_, err := DataSource(resourceWith(map[string]*pbv1.Attribute{"x": typed(str, dflt(`"a"`))}))
	if err == nil || !strings.Contains(err.Error(), "data source attributes cannot have a default") {
		t.Errorf("data source: %v", err)
	}
	_, err = Provider(&pbv1.Block{Attributes: map[string]*pbv1.Attribute{
		"x": nested(pbv1.NestedAttributes_NESTING_SINGLE, map[string]*pbv1.Attribute{
			"a": typed(str, func(a *pbv1.Attribute) { a.Optional = true; a.DefaultValue = []byte(`"a"`) }),
		}, optional),
	}})
	if err == nil || !strings.Contains(err.Error(), "x.a: provider configuration defaults are only supported on top-level") {
		t.Errorf("nested provider default: %v", err)
	}
}

func TestProviderDefaults(t *testing.T) {
	b := &pbv1.Block{Attributes: map[string]*pbv1.Attribute{
		"region":  typed(str, func(a *pbv1.Attribute) { a.Optional = true; a.DefaultValue = []byte(`"eu-west-1"`) }),
		"retries": typed(num, func(a *pbv1.Attribute) { a.Optional = true; a.DefaultValue = []byte(`3`) }),
		"token":   typed(str, optional),
	}}
	ps, err := Provider(b)
	if err != nil {
		t.Fatal(err)
	}
	defs, err := ProviderDefaultsOf(b, ps)
	if err != nil {
		t.Fatal(err)
	}
	typ := ps.Type().TerraformType(context.Background())
	cfg := tftypes.NewValue(typ, map[string]tftypes.Value{
		"region":  tftypes.NewValue(tftypes.String, nil),
		"retries": tftypes.NewValue(tftypes.Number, tftypes.UnknownValue),
		"token":   tftypes.NewValue(tftypes.String, nil),
	})
	got, err := defs.Apply(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var before map[string]tftypes.Value
	_ = cfg.As(&before)
	if !before["region"].IsNull() {
		t.Errorf("Apply modified its input: %v", before["region"])
	}
	var m map[string]tftypes.Value
	_ = got.As(&m)
	if !m["region"].Equal(tftypes.NewValue(tftypes.String, "eu-west-1")) {
		t.Errorf("region: %v", m["region"])
	}
	if m["retries"].IsKnown() {
		t.Errorf("unknown value replaced: %v", m["retries"])
	}
	if !m["token"].IsNull() {
		t.Errorf("token: %v", m["token"])
	}

	bad := &pbv1.Block{Attributes: map[string]*pbv1.Attribute{
		"n": typed(num, func(a *pbv1.Attribute) { a.Optional = true; a.DefaultValue = []byte(`true`) }),
	}}
	badSchema, err := Provider(bad)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ProviderDefaultsOf(bad, badSchema); err == nil || !strings.Contains(err.Error(), "n: invalid default") {
		t.Errorf("bool default on a number: %v", err)
	}
}
