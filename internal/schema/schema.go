// Package schema turns a polybridge.v1.Schema (declared by the provider's code
// at runtime) into terraform-plugin-framework schemas.
//
// Plan hints become framework plan modifiers on each attribute, so the
// framework applies them at every nesting level with its own semantics.
package schema

import (
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	pschema "github.com/hashicorp/terraform-plugin-framework/provider/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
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
		out := map[string]attr.Type{}
		for name, ft := range k.Object.GetAttributes() {
			at, err := AttrType(ft)
			if err != nil {
				return nil, fmt.Errorf("object attribute %s: %w", name, err)
			}
			out[name] = at
		}
		return types.ObjectType{AttrTypes: out}, nil
	}
	return nil, fmt.Errorf("type has no kind set")
}

// kind of schema being built; controls which flags are allowed.
type kind int

const (
	kindResource kind = iota
	kindDataSource
	kindProvider
)

// scope carries context down the nesting tree.
type scope struct {
	kind  kind
	path  string // for error messages: rules[*].port
	inSet bool   // inside a set-nested attribute
}

func (s scope) child(nesting pbv1.NestedAttributes_Nesting) scope {
	c := s
	switch nesting {
	case pbv1.NestedAttributes_NESTING_LIST, pbv1.NestedAttributes_NESTING_SET:
		c.path = s.path + "[*]"
	case pbv1.NestedAttributes_NESTING_MAP:
		c.path = s.path + `["*"]`
	}
	if nesting == pbv1.NestedAttributes_NESTING_SET {
		c.inSet = true
	}
	return c
}

func (s scope) at(name string) scope {
	c := s
	if s.path == "" {
		c.path = name
	} else {
		c.path = s.path + "." + name
	}
	return c
}

func (s scope) check(a *pbv1.Attribute) error {
	h := a.GetPlan()
	switch {
	case a.GetKind() == nil:
		return fmt.Errorf("attribute %s: set either type or nested", s.path)
	case a.Required && (a.Optional || a.Computed):
		return fmt.Errorf("attribute %s: required cannot be combined with optional or computed", s.path)
	case !a.Required && !a.Optional && !a.Computed:
		return fmt.Errorf("attribute %s: set one of required, optional or computed", s.path)
	case a.Computed && s.kind == kindProvider:
		return fmt.Errorf("attribute %s: provider configuration attributes cannot be computed", s.path)
	case (h.GetRequiresReplace() || h.GetUseStateForUnknown()) && s.kind != kindResource:
		return fmt.Errorf("attribute %s: plan hints only apply to managed resources", s.path)
	case h.GetUseStateForUnknown() && !a.Computed:
		return fmt.Errorf("attribute %s: use_state_for_unknown only applies to computed attributes", s.path)
	case (h.GetRequiresReplace() || h.GetUseStateForUnknown()) && s.inSet:
		return fmt.Errorf("attribute %s: plan hints are not supported inside set-nested attributes, "+
			"because set elements have no stable identity; put requires_replace on the set attribute itself", s.path)
	}
	if len(a.GetDefaultValue()) > 0 {
		switch {
		case s.kind == kindDataSource:
			return fmt.Errorf("attribute %s: data source attributes cannot have a default", s.path)
		case s.kind == kindResource && !(a.Optional && a.Computed):
			return fmt.Errorf("attribute %s: an attribute with a default must be optional and computed", s.path)
		case s.kind == kindProvider && strings.ContainsAny(s.path, ".["):
			return fmt.Errorf("attribute %s: provider configuration defaults are only supported on top-level attributes", s.path)
		case s.kind == kindProvider && !a.Optional:
			return fmt.Errorf("attribute %s: an attribute with a default must be optional", s.path)
		}
	}
	if n := a.GetNested(); n != nil && n.Nesting == pbv1.NestedAttributes_NESTING_UNSPECIFIED {
		return fmt.Errorf("attribute %s: nested.nesting must be SINGLE, LIST, SET or MAP", s.path)
	}
	if n := a.GetNested(); n != nil && len(n.Attributes) == 0 {
		return fmt.Errorf("attribute %s: nested attributes need at least one attribute", s.path)
	}
	return nil
}

// ---------------------------------------------------------------- resources

// Resource builds a managed resource schema.
func Resource(rs *pbv1.ResourceSchema) (rschema.Schema, error) {
	if rs.GetVersion() < 0 {
		return rschema.Schema{}, fmt.Errorf("resource schema version cannot be negative")
	}
	seen := make(map[int64]bool)
	for _, version := range rs.GetStateUpgradeVersions() {
		if version < 0 || version >= rs.GetVersion() {
			return rschema.Schema{}, fmt.Errorf("state upgrade version %d must be older than schema version %d and nonnegative", version, rs.GetVersion())
		}
		if seen[version] {
			return rschema.Schema{}, fmt.Errorf("duplicate state upgrade version %d", version)
		}
		seen[version] = true
	}
	attrs, err := resourceAttrs(rs.GetBlock().GetAttributes(), scope{kind: kindResource})
	out := rschema.Schema{
		Version:             rs.GetVersion(),
		Description:         rs.GetDescription(),
		MarkdownDescription: rs.GetDescription(),
		Attributes:          attrs,
	}
	if err != nil || rs.GetTimeouts() == nil {
		return out, err
	}
	defaults, err := TimeoutDefaults(rs.GetTimeouts())
	if err != nil {
		return out, err
	}
	if _, taken := attrs[TimeoutsName]; taken {
		return out, fmt.Errorf("attribute %q: the name is reserved for the timeouts block when the resource declares timeouts", TimeoutsName)
	}
	out.Blocks = map[string]rschema.Block{TimeoutsName: timeoutsBlock(defaults)}
	return out, nil
}

func resourceAttrs(in map[string]*pbv1.Attribute, s scope) (map[string]rschema.Attribute, error) {
	out := map[string]rschema.Attribute{}
	for _, name := range names(in) {
		a, err := resourceAttr(in[name], s.at(name))
		if err != nil {
			return nil, err
		}
		out[name] = a
	}
	return out, nil
}

func resourceAttr(a *pbv1.Attribute, s scope) (rschema.Attribute, error) {
	out, err := resourceAttrBase(a, s)
	if err != nil || len(a.GetDefaultValue()) == 0 {
		return out, err
	}
	return withDefault(out, a, s)
}

func resourceAttrBase(a *pbv1.Attribute, s scope) (rschema.Attribute, error) {
	if err := s.check(a); err != nil {
		return nil, err
	}
	cs, err := compile(a, s)
	if err != nil {
		return nil, err
	}
	h := a.GetPlan()
	d, dep := a.Description, a.DeprecationMessage
	req, opt, comp, sens := a.Required, a.Optional, a.Computed, a.Sensitive

	if n := a.GetNested(); n != nil {
		inner, err := resourceAttrs(n.Attributes, s.child(n.Nesting))
		if err != nil {
			return nil, err
		}
		obj := rschema.NestedAttributeObject{Attributes: inner}
		switch n.Nesting {
		case pbv1.NestedAttributes_NESTING_SINGLE:
			return rschema.SingleNestedAttribute{Attributes: inner, Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, PlanModifiers: objectMods(h)}, nil
		case pbv1.NestedAttributes_NESTING_LIST:
			return rschema.ListNestedAttribute{NestedObject: obj, Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.List](cs), PlanModifiers: listMods(h)}, nil
		case pbv1.NestedAttributes_NESTING_SET:
			return rschema.SetNestedAttribute{NestedObject: obj, Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.Set](cs), PlanModifiers: setMods(h)}, nil
		case pbv1.NestedAttributes_NESTING_MAP:
			return rschema.MapNestedAttribute{NestedObject: obj, Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.Map](cs), PlanModifiers: mapMods(h)}, nil
		}
	}

	t, err := AttrType(a.GetType())
	if err != nil {
		return nil, fmt.Errorf("attribute %s: %w", s.path, err)
	}
	switch tt := t.(type) {
	case types.ListType:
		return rschema.ListAttribute{ElementType: tt.ElemType, Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.List](cs), PlanModifiers: listMods(h)}, nil
	case types.SetType:
		return rschema.SetAttribute{ElementType: tt.ElemType, Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.Set](cs), PlanModifiers: setMods(h)}, nil
	case types.MapType:
		return rschema.MapAttribute{ElementType: tt.ElemType, Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.Map](cs), PlanModifiers: mapMods(h)}, nil
	case types.ObjectType:
		return rschema.ObjectAttribute{AttributeTypes: tt.AttrTypes, Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, PlanModifiers: objectMods(h)}, nil
	}
	switch t {
	case types.StringType:
		return rschema.StringAttribute{Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.String](cs), PlanModifiers: stringMods(h)}, nil
	case types.NumberType:
		return rschema.NumberAttribute{Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.Number](cs), PlanModifiers: numberMods(h)}, nil
	case types.BoolType:
		return rschema.BoolAttribute{Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, PlanModifiers: boolMods(h)}, nil
	}
	return nil, fmt.Errorf("attribute %s: unsupported type %s", s.path, t)
}

// ---------------------------------------------------------------- data sources

// DataSource builds a data source schema.
func DataSource(rs *pbv1.ResourceSchema) (dschema.Schema, error) {
	attrs, err := dataSourceAttrs(rs.GetBlock().GetAttributes(), scope{kind: kindDataSource})
	return dschema.Schema{
		Description:         rs.GetDescription(),
		MarkdownDescription: rs.GetDescription(),
		Attributes:          attrs,
	}, err
}

func dataSourceAttrs(in map[string]*pbv1.Attribute, s scope) (map[string]dschema.Attribute, error) {
	out := map[string]dschema.Attribute{}
	for _, name := range names(in) {
		a, err := dataSourceAttr(in[name], s.at(name))
		if err != nil {
			return nil, err
		}
		out[name] = a
	}
	return out, nil
}

func dataSourceAttr(a *pbv1.Attribute, s scope) (dschema.Attribute, error) {
	if err := s.check(a); err != nil {
		return nil, err
	}
	cs, err := compile(a, s)
	if err != nil {
		return nil, err
	}
	d, dep := a.Description, a.DeprecationMessage
	req, opt, comp, sens := a.Required, a.Optional, a.Computed, a.Sensitive

	if n := a.GetNested(); n != nil {
		inner, err := dataSourceAttrs(n.Attributes, s.child(n.Nesting))
		if err != nil {
			return nil, err
		}
		obj := dschema.NestedAttributeObject{Attributes: inner}
		switch n.Nesting {
		case pbv1.NestedAttributes_NESTING_SINGLE:
			return dschema.SingleNestedAttribute{Attributes: inner, Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep}, nil
		case pbv1.NestedAttributes_NESTING_LIST:
			return dschema.ListNestedAttribute{NestedObject: obj, Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.List](cs)}, nil
		case pbv1.NestedAttributes_NESTING_SET:
			return dschema.SetNestedAttribute{NestedObject: obj, Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.Set](cs)}, nil
		case pbv1.NestedAttributes_NESTING_MAP:
			return dschema.MapNestedAttribute{NestedObject: obj, Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.Map](cs)}, nil
		}
	}

	t, err := AttrType(a.GetType())
	if err != nil {
		return nil, fmt.Errorf("attribute %s: %w", s.path, err)
	}
	switch tt := t.(type) {
	case types.ListType:
		return dschema.ListAttribute{ElementType: tt.ElemType, Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.List](cs)}, nil
	case types.SetType:
		return dschema.SetAttribute{ElementType: tt.ElemType, Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.Set](cs)}, nil
	case types.MapType:
		return dschema.MapAttribute{ElementType: tt.ElemType, Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.Map](cs)}, nil
	case types.ObjectType:
		return dschema.ObjectAttribute{AttributeTypes: tt.AttrTypes, Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep}, nil
	}
	switch t {
	case types.StringType:
		return dschema.StringAttribute{Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.String](cs)}, nil
	case types.NumberType:
		return dschema.NumberAttribute{Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.Number](cs)}, nil
	case types.BoolType:
		return dschema.BoolAttribute{Required: req, Optional: opt, Computed: comp, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep}, nil
	}
	return nil, fmt.Errorf("attribute %s: unsupported type %s", s.path, t)
}

// ---------------------------------------------------------------- provider

// Provider builds the provider configuration schema.
func Provider(b *pbv1.Block) (pschema.Schema, error) {
	attrs, err := providerAttrs(b.GetAttributes(), scope{kind: kindProvider})
	return pschema.Schema{Attributes: attrs}, err
}

func providerAttrs(in map[string]*pbv1.Attribute, s scope) (map[string]pschema.Attribute, error) {
	out := map[string]pschema.Attribute{}
	for _, name := range names(in) {
		a, err := providerAttr(in[name], s.at(name))
		if err != nil {
			return nil, err
		}
		out[name] = a
	}
	return out, nil
}

func providerAttr(a *pbv1.Attribute, s scope) (pschema.Attribute, error) {
	if err := s.check(a); err != nil {
		return nil, err
	}
	cs, err := compile(a, s)
	if err != nil {
		return nil, err
	}
	d, dep := a.Description, a.DeprecationMessage
	req, opt, sens := a.Required, a.Optional, a.Sensitive

	if n := a.GetNested(); n != nil {
		inner, err := providerAttrs(n.Attributes, s.child(n.Nesting))
		if err != nil {
			return nil, err
		}
		obj := pschema.NestedAttributeObject{Attributes: inner}
		switch n.Nesting {
		case pbv1.NestedAttributes_NESTING_SINGLE:
			return pschema.SingleNestedAttribute{Attributes: inner, Required: req, Optional: opt, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep}, nil
		case pbv1.NestedAttributes_NESTING_LIST:
			return pschema.ListNestedAttribute{NestedObject: obj, Required: req, Optional: opt, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.List](cs)}, nil
		case pbv1.NestedAttributes_NESTING_SET:
			return pschema.SetNestedAttribute{NestedObject: obj, Required: req, Optional: opt, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.Set](cs)}, nil
		case pbv1.NestedAttributes_NESTING_MAP:
			return pschema.MapNestedAttribute{NestedObject: obj, Required: req, Optional: opt, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.Map](cs)}, nil
		}
	}

	t, err := AttrType(a.GetType())
	if err != nil {
		return nil, fmt.Errorf("attribute %s: %w", s.path, err)
	}
	switch tt := t.(type) {
	case types.ListType:
		return pschema.ListAttribute{ElementType: tt.ElemType, Required: req, Optional: opt, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.List](cs)}, nil
	case types.SetType:
		return pschema.SetAttribute{ElementType: tt.ElemType, Required: req, Optional: opt, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.Set](cs)}, nil
	case types.MapType:
		return pschema.MapAttribute{ElementType: tt.ElemType, Required: req, Optional: opt, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.Map](cs)}, nil
	case types.ObjectType:
		return pschema.ObjectAttribute{AttributeTypes: tt.AttrTypes, Required: req, Optional: opt, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep}, nil
	}
	switch t {
	case types.StringType:
		return pschema.StringAttribute{Required: req, Optional: opt, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.String](cs)}, nil
	case types.NumberType:
		return pschema.NumberAttribute{Required: req, Optional: opt, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep, Validators: as[validator.Number](cs)}, nil
	case types.BoolType:
		return pschema.BoolAttribute{Required: req, Optional: opt, Sensitive: sens, Description: d, MarkdownDescription: d, DeprecationMessage: dep}, nil
	}
	return nil, fmt.Errorf("attribute %s: unsupported type %s", s.path, t)
}

func names(m map[string]*pbv1.Attribute) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
