package schema

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/numberplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
)

const replaceDesc = "Changing this value replaces the resource."

const useStateDesc = "Keeps the prior state value while it is unknown during updates."

// useState is use_state_for_unknown. Unlike the framework's UseStateForUnknown,
// it leaves the value unknown when this attribute has no prior value, e.g. in a
// newly added list or map element. (The framework only checks whether the whole
// resource has state, and so plans null for computed values in new elements,
// which the provider then cannot fill in.)
type useState struct{}

func (useState) Description(context.Context) string         { return useStateDesc }
func (useState) MarkdownDescription(context.Context) string { return useStateDesc }

func keepState(state tfsdk.State, config, plan, prior attr.Value) bool {
	return !state.Raw.IsNull() && plan.IsUnknown() && !config.IsUnknown() && !prior.IsNull() && !prior.IsUnknown()
}

func (useState) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if keepState(req.State, req.ConfigValue, req.PlanValue, req.StateValue) {
		resp.PlanValue = req.StateValue
	}
}

func (useState) PlanModifyNumber(_ context.Context, req planmodifier.NumberRequest, resp *planmodifier.NumberResponse) {
	if keepState(req.State, req.ConfigValue, req.PlanValue, req.StateValue) {
		resp.PlanValue = req.StateValue
	}
}

func (useState) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if keepState(req.State, req.ConfigValue, req.PlanValue, req.StateValue) {
		resp.PlanValue = req.StateValue
	}
}

func (useState) PlanModifyList(_ context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if keepState(req.State, req.ConfigValue, req.PlanValue, req.StateValue) {
		resp.PlanValue = req.StateValue
	}
}

func (useState) PlanModifySet(_ context.Context, req planmodifier.SetRequest, resp *planmodifier.SetResponse) {
	if keepState(req.State, req.ConfigValue, req.PlanValue, req.StateValue) {
		resp.PlanValue = req.StateValue
	}
}

func (useState) PlanModifyMap(_ context.Context, req planmodifier.MapRequest, resp *planmodifier.MapResponse) {
	if keepState(req.State, req.ConfigValue, req.PlanValue, req.StateValue) {
		resp.PlanValue = req.StateValue
	}
}

func (useState) PlanModifyObject(_ context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	if keepState(req.State, req.ConfigValue, req.PlanValue, req.StateValue) {
		resp.PlanValue = req.StateValue
	}
}

// shouldReplace decides requires_replace once the framework has established
// that this is an update and the planned value differs from state.
//
//   - An unknown plan value for an unconfigured attribute is the framework
//     re-computing a computed value, not a user change: don't replace.
//   - If the containing element didn't exist in state (a new list/map element,
//     or a nested object that was null), the value is being added, not
//     changed: don't replace.
func shouldReplace(ctx context.Context, p path.Path, state tfsdk.State, config, plan attr.Value) bool {
	if plan.IsUnknown() && config.IsNull() {
		return false
	}
	parent := p.ParentPath()
	if len(parent.Steps()) == 0 {
		return true
	}
	return existsInState(ctx, parent, state.Raw)
}

func existsInState(ctx context.Context, p path.Path, state tftypes.Value) bool {
	tp := tftypes.NewAttributePath()
	for _, step := range p.Steps() {
		switch s := step.(type) {
		case path.PathStepAttributeName:
			tp = tp.WithAttributeName(string(s))
		case path.PathStepElementKeyString:
			tp = tp.WithElementKeyString(string(s))
		case path.PathStepElementKeyInt:
			tp = tp.WithElementKeyInt(int(s))
		case path.PathStepElementKeyValue:
			v, err := s.Value.ToTerraformValue(ctx)
			if err != nil {
				return false
			}
			tp = tp.WithElementKeyValue(v)
		default:
			return false
		}
	}
	got, _, err := tftypes.WalkAttributePath(state, tp)
	if err != nil {
		return false
	}
	v, ok := got.(tftypes.Value)
	return ok && !v.IsNull()
}

func stringMods(h *pbv1.PlanHints) []planmodifier.String {
	var m []planmodifier.String
	if h.GetUseStateForUnknown() {
		m = append(m, useState{})
	}
	if h.GetRequiresReplace() {
		m = append(m, stringplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = shouldReplace(ctx, req.Path, req.State, req.ConfigValue, req.PlanValue)
		}, replaceDesc, replaceDesc))
	}
	return m
}

func numberMods(h *pbv1.PlanHints) []planmodifier.Number {
	var m []planmodifier.Number
	if h.GetUseStateForUnknown() {
		m = append(m, useState{})
	}
	if h.GetRequiresReplace() {
		m = append(m, numberplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.NumberRequest, resp *numberplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = shouldReplace(ctx, req.Path, req.State, req.ConfigValue, req.PlanValue)
		}, replaceDesc, replaceDesc))
	}
	return m
}

func boolMods(h *pbv1.PlanHints) []planmodifier.Bool {
	var m []planmodifier.Bool
	if h.GetUseStateForUnknown() {
		m = append(m, useState{})
	}
	if h.GetRequiresReplace() {
		m = append(m, boolplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.BoolRequest, resp *boolplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = shouldReplace(ctx, req.Path, req.State, req.ConfigValue, req.PlanValue)
		}, replaceDesc, replaceDesc))
	}
	return m
}

func listMods(h *pbv1.PlanHints) []planmodifier.List {
	var m []planmodifier.List
	if h.GetUseStateForUnknown() {
		m = append(m, useState{})
	}
	if h.GetRequiresReplace() {
		m = append(m, listplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.ListRequest, resp *listplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = shouldReplace(ctx, req.Path, req.State, req.ConfigValue, req.PlanValue)
		}, replaceDesc, replaceDesc))
	}
	return m
}

func setMods(h *pbv1.PlanHints) []planmodifier.Set {
	var m []planmodifier.Set
	if h.GetUseStateForUnknown() {
		m = append(m, useState{})
	}
	if h.GetRequiresReplace() {
		m = append(m, setplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.SetRequest, resp *setplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = shouldReplace(ctx, req.Path, req.State, req.ConfigValue, req.PlanValue)
		}, replaceDesc, replaceDesc))
	}
	return m
}

func mapMods(h *pbv1.PlanHints) []planmodifier.Map {
	var m []planmodifier.Map
	if h.GetUseStateForUnknown() {
		m = append(m, useState{})
	}
	if h.GetRequiresReplace() {
		m = append(m, mapplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.MapRequest, resp *mapplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = shouldReplace(ctx, req.Path, req.State, req.ConfigValue, req.PlanValue)
		}, replaceDesc, replaceDesc))
	}
	return m
}

func objectMods(h *pbv1.PlanHints) []planmodifier.Object {
	var m []planmodifier.Object
	if h.GetUseStateForUnknown() {
		m = append(m, useState{})
	}
	if h.GetRequiresReplace() {
		m = append(m, objectplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.ObjectRequest, resp *objectplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = shouldReplace(ctx, req.Path, req.State, req.ConfigValue, req.PlanValue)
		}, replaceDesc, replaceDesc))
	}
	return m
}
