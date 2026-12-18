package schema

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	pschema "github.com/hashicorp/terraform-plugin-framework/provider/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/numberdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
	"github.com/NoamCohen48/polybridge/internal/values"
)

// parseDefault decodes an attribute's default_value against its type and
// checks it passes the attribute's own validators.
func parseDefault(a *pbv1.Attribute, s scope, typ attr.Type) (attr.Value, tftypes.Value, error) {
	ctx := context.Background()
	tf, err := values.FromJSON(a.GetDefaultValue(), typ.TerraformType(ctx))
	if err != nil {
		return nil, tftypes.Value{}, fmt.Errorf("attribute %s: invalid default: %w", s.path, err)
	}
	if tf.IsNull() {
		return nil, tftypes.Value{}, fmt.Errorf("attribute %s: the default cannot be null; leave default_value empty for no default", s.path)
	}
	v, err := typ.ValueFromTerraform(ctx, tf)
	if err != nil {
		return nil, tftypes.Value{}, fmt.Errorf("attribute %s: invalid default: %w", s.path, err)
	}
	checks, err := compile(a, s)
	if err != nil {
		return nil, tftypes.Value{}, err
	}
	for _, c := range checks {
		if msg := c.problem(v); msg != "" {
			return nil, tftypes.Value{}, fmt.Errorf("attribute %s: the default fails its own validator: %s", s.path, msg)
		}
	}
	return v, tf, nil
}

// withDefault sets the framework Default of a built resource attribute.
func withDefault(out rschema.Attribute, a *pbv1.Attribute, s scope) (rschema.Attribute, error) {
	v, _, err := parseDefault(a, s, out.GetType())
	if err != nil {
		return nil, err
	}
	switch x := out.(type) {
	case rschema.StringAttribute:
		x.Default = stringdefault.StaticString(v.(types.String).ValueString())
		return x, nil
	case rschema.NumberAttribute:
		x.Default = numberdefault.StaticBigFloat(v.(types.Number).ValueBigFloat())
		return x, nil
	case rschema.BoolAttribute:
		x.Default = booldefault.StaticBool(v.(types.Bool).ValueBool())
		return x, nil
	case rschema.ListAttribute:
		x.Default = listdefault.StaticValue(v.(types.List))
		return x, nil
	case rschema.ListNestedAttribute:
		x.Default = listdefault.StaticValue(v.(types.List))
		return x, nil
	case rschema.SetAttribute:
		x.Default = setdefault.StaticValue(v.(types.Set))
		return x, nil
	case rschema.SetNestedAttribute:
		x.Default = setdefault.StaticValue(v.(types.Set))
		return x, nil
	case rschema.MapAttribute:
		x.Default = mapdefault.StaticValue(v.(types.Map))
		return x, nil
	case rschema.MapNestedAttribute:
		x.Default = mapdefault.StaticValue(v.(types.Map))
		return x, nil
	case rschema.ObjectAttribute:
		x.Default = objectdefault.StaticValue(v.(types.Object))
		return x, nil
	case rschema.SingleNestedAttribute:
		x.Default = objectdefault.StaticValue(v.(types.Object))
		return x, nil
	}
	return nil, fmt.Errorf("attribute %s: defaults are not supported for %T", s.path, out)
}

// ProviderDefaults are the defaults of top-level provider configuration
// attributes. The framework has no provider defaults, so the shim applies
// them itself with ApplyDefaults.
type ProviderDefaults map[string]tftypes.Value

// ProviderDefaultsOf parses the defaults in a provider block, whose framework
// schema was built by Provider.
func ProviderDefaultsOf(b *pbv1.Block, built pschema.Schema) (ProviderDefaults, error) {
	out := ProviderDefaults{}
	for name, a := range b.GetAttributes() {
		if len(a.GetDefaultValue()) == 0 {
			continue
		}
		_, tf, err := parseDefault(a, scope{kind: kindProvider, path: name}, built.Attributes[name].GetType())
		if err != nil {
			return nil, err
		}
		out[name] = tf
	}
	return out, nil
}

// Apply returns cfg with null top-level attributes replaced by their
// defaults. Unknown values stay unknown.
func (d ProviderDefaults) Apply(cfg tftypes.Value) (tftypes.Value, error) {
	if len(d) == 0 || cfg.IsNull() || !cfg.IsKnown() {
		return cfg, nil
	}
	var in map[string]tftypes.Value
	if err := cfg.As(&in); err != nil {
		return cfg, err
	}
	attrs := make(map[string]tftypes.Value, len(in)) // As() hands out cfg's own map: don't modify it
	for k, v := range in {
		attrs[k] = v
	}
	for name, def := range d {
		if v, ok := attrs[name]; ok && v.IsNull() {
			attrs[name] = def
		}
	}
	return tftypes.NewValue(cfg.Type(), attrs), nil
}
