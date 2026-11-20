// Package schema turns a polybridge.v1.Schema (declared by the provider's code
// at runtime) into terraform-plugin-framework schemas.
package schema

import (
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	pschema "github.com/hashicorp/terraform-plugin-framework/provider/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	pbv1 "github.com/polybridge/polybridge/gen/go/polybridge/v1"
)

// AttrType maps a wire Type to a framework attribute type.
func AttrType(t *pbv1.Type) (attr.Type, error) {
	if t == nil {
		return nil, fmt.Errorf("missing type")
	}
	switch k := t.Kind.(type) {
	case *pbv1.Type_Primitive_:
		switch k.Primitive {
		case pbv1.Type_PRIMITIVE_STRING:
			return types.StringType, nil
		case pbv1.Type_PRIMITIVE_NUMBER:
			return types.NumberType, nil
		case pbv1.Type_PRIMITIVE_BOOL:
			return types.BoolType, nil
		}
		return nil, fmt.Errorf("unknown primitive type %v", k.Primitive)
	case *pbv1.Type_List:
		e, err := AttrType(k.List)
		if err != nil {
			return nil, fmt.Errorf("list element: %w", err)
		}
		return types.ListType{ElemType: e}, nil
	case *pbv1.Type_Set:
		e, err := AttrType(k.Set)
		if err != nil {
			return nil, fmt.Errorf("set element: %w", err)
		}
		return types.SetType{ElemType: e}, nil
	case *pbv1.Type_Map:
		e, err := AttrType(k.Map)
		if err != nil {
			return nil, fmt.Errorf("map element: %w", err)
		}
		return types.MapType{ElemType: e}, nil
	case *pbv1.Type_Object_:
		attrs, err := objectAttrTypes(k.Object)
		if err != nil {
			return nil, err
		}
		return types.ObjectType{AttrTypes: attrs}, nil
	}
	return nil, fmt.Errorf("type has no kind set")
}

func objectAttrTypes(o *pbv1.Type_Object) (map[string]attr.Type, error) {
	out := map[string]attr.Type{}
	if o == nil {
		return out, nil
	}
	for name, t := range o.Attributes {
		at, err := AttrType(t)
		if err != nil {
			return nil, fmt.Errorf("object attribute %q: %w", name, err)
		}
		out[name] = at
	}
	return out, nil
}

func checkFlags(name string, a *pbv1.Attribute, allowComputed bool) error {
	if a.Required && (a.Optional || a.Computed) {
		return fmt.Errorf("attribute %q: required cannot be combined with optional or computed", name)
	}
	if !a.Required && !a.Optional && !a.Computed {
		return fmt.Errorf("attribute %q: set one of required, optional or computed", name)
	}
	if a.Computed && !allowComputed {
		return fmt.Errorf("attribute %q: provider configuration attributes cannot be computed", name)
	}
	if a.GetPlan().GetUseStateForUnknown() && !a.Computed {
		return fmt.Errorf("attribute %q: use_state_for_unknown only applies to computed attributes", name)
	}
	return nil
}

// Resource builds a managed resource schema.
func Resource(rs *pbv1.ResourceSchema) (rschema.Schema, error) {
	out := rschema.Schema{
		Version:             rs.GetVersion(),
		Description:         rs.GetDescription(),
		MarkdownDescription: rs.GetDescription(),
		Attributes:          map[string]rschema.Attribute{},
	}
	for _, name := range names(rs.GetBlock()) {
		a := rs.GetBlock().GetAttributes()[name]
		if err := checkFlags(name, a, true); err != nil {
			return out, err
		}
		t, err := AttrType(a.Type)
		if err != nil {
			return out, fmt.Errorf("attribute %q: %w", name, err)
		}
		d, md, dep := a.Description, a.Description, a.DeprecationMessage
		var fa rschema.Attribute
		switch tt := t.(type) {
		case types.ListType:
			fa = rschema.ListAttribute{ElementType: tt.ElemType, Required: a.Required, Optional: a.Optional, Computed: a.Computed, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
		case types.SetType:
			fa = rschema.SetAttribute{ElementType: tt.ElemType, Required: a.Required, Optional: a.Optional, Computed: a.Computed, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
		case types.MapType:
			fa = rschema.MapAttribute{ElementType: tt.ElemType, Required: a.Required, Optional: a.Optional, Computed: a.Computed, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
		case types.ObjectType:
			fa = rschema.ObjectAttribute{AttributeTypes: tt.AttrTypes, Required: a.Required, Optional: a.Optional, Computed: a.Computed, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
		default:
			switch t {
			case types.StringType:
				fa = rschema.StringAttribute{Required: a.Required, Optional: a.Optional, Computed: a.Computed, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
			case types.NumberType:
				fa = rschema.NumberAttribute{Required: a.Required, Optional: a.Optional, Computed: a.Computed, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
			case types.BoolType:
				fa = rschema.BoolAttribute{Required: a.Required, Optional: a.Optional, Computed: a.Computed, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
			}
		}
		out.Attributes[name] = fa
	}
	return out, nil
}

// DataSource builds a data source schema.
func DataSource(rs *pbv1.ResourceSchema) (dschema.Schema, error) {
	out := dschema.Schema{
		Description:         rs.GetDescription(),
		MarkdownDescription: rs.GetDescription(),
		Attributes:          map[string]dschema.Attribute{},
	}
	for _, name := range names(rs.GetBlock()) {
		a := rs.GetBlock().GetAttributes()[name]
		if err := checkFlags(name, a, true); err != nil {
			return out, err
		}
		t, err := AttrType(a.Type)
		if err != nil {
			return out, fmt.Errorf("attribute %q: %w", name, err)
		}
		d, md, dep := a.Description, a.Description, a.DeprecationMessage
		var fa dschema.Attribute
		switch tt := t.(type) {
		case types.ListType:
			fa = dschema.ListAttribute{ElementType: tt.ElemType, Required: a.Required, Optional: a.Optional, Computed: a.Computed, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
		case types.SetType:
			fa = dschema.SetAttribute{ElementType: tt.ElemType, Required: a.Required, Optional: a.Optional, Computed: a.Computed, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
		case types.MapType:
			fa = dschema.MapAttribute{ElementType: tt.ElemType, Required: a.Required, Optional: a.Optional, Computed: a.Computed, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
		case types.ObjectType:
			fa = dschema.ObjectAttribute{AttributeTypes: tt.AttrTypes, Required: a.Required, Optional: a.Optional, Computed: a.Computed, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
		default:
			switch t {
			case types.StringType:
				fa = dschema.StringAttribute{Required: a.Required, Optional: a.Optional, Computed: a.Computed, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
			case types.NumberType:
				fa = dschema.NumberAttribute{Required: a.Required, Optional: a.Optional, Computed: a.Computed, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
			case types.BoolType:
				fa = dschema.BoolAttribute{Required: a.Required, Optional: a.Optional, Computed: a.Computed, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
			}
		}
		out.Attributes[name] = fa
	}
	return out, nil
}

// Provider builds the provider configuration schema.
func Provider(b *pbv1.Block) (pschema.Schema, error) {
	out := pschema.Schema{Attributes: map[string]pschema.Attribute{}}
	for _, name := range names(b) {
		a := b.GetAttributes()[name]
		if err := checkFlags(name, a, false); err != nil {
			return out, err
		}
		t, err := AttrType(a.Type)
		if err != nil {
			return out, fmt.Errorf("attribute %q: %w", name, err)
		}
		d, md, dep := a.Description, a.Description, a.DeprecationMessage
		var fa pschema.Attribute
		switch tt := t.(type) {
		case types.ListType:
			fa = pschema.ListAttribute{ElementType: tt.ElemType, Required: a.Required, Optional: a.Optional, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
		case types.SetType:
			fa = pschema.SetAttribute{ElementType: tt.ElemType, Required: a.Required, Optional: a.Optional, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
		case types.MapType:
			fa = pschema.MapAttribute{ElementType: tt.ElemType, Required: a.Required, Optional: a.Optional, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
		case types.ObjectType:
			fa = pschema.ObjectAttribute{AttributeTypes: tt.AttrTypes, Required: a.Required, Optional: a.Optional, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
		default:
			switch t {
			case types.StringType:
				fa = pschema.StringAttribute{Required: a.Required, Optional: a.Optional, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
			case types.NumberType:
				fa = pschema.NumberAttribute{Required: a.Required, Optional: a.Optional, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
			case types.BoolType:
				fa = pschema.BoolAttribute{Required: a.Required, Optional: a.Optional, Sensitive: a.Sensitive, Description: d, MarkdownDescription: md, DeprecationMessage: dep}
			}
		}
		out.Attributes[name] = fa
	}
	return out, nil
}

func names(b *pbv1.Block) []string {
	out := make([]string, 0, len(b.GetAttributes()))
	for k := range b.GetAttributes() {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
