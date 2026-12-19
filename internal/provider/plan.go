package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
	"github.com/NoamCohen48/polybridge/internal/schema"
	"github.com/NoamCohen48/polybridge/internal/values"
)

var _ resource.ResourceWithModifyPlan = (*polyResource)(nil)

// ModifyPlan calls PlanResource for types that declared custom_plan. The
// framework has already applied defaults and the plan hints' modifiers, so the
// provider sees the plan Terraform would otherwise use.
func (r *polyResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if !r.def.wire.GetCustomPlan() || req.Plan.Raw.IsNull() {
		return // no hook, or the resource is being destroyed
	}
	c, _, err := r.b.ensure(ctx)
	if err != nil {
		resp.Diagnostics.AddError("PolyBridge provider failed to start", err.Error())
		return
	}
	prior, _, err := values.ToJSON(r.strip(req.State.Raw))
	if !r.ok(&resp.Diagnostics, "encoding the prior state", err) {
		return
	}
	proposed, proposedUnknown, err := values.ToJSON(r.strip(req.Plan.Raw))
	if !r.ok(&resp.Diagnostics, "encoding the plan", err) {
		return
	}
	cfg, cfgUnknown, err := values.ToJSON(r.strip(req.Config.Raw))
	if !r.ok(&resp.Diagnostics, "encoding the configuration", err) {
		return
	}
	out, err := c.Client.PlanResource(ctx, &pbv1.PlanResourceRequest{
		Type: r.def.name, Prior: prior,
		Proposed: proposed, ProposedUnknown: proposedUnknown,
		Config: cfg, ConfigUnknown: cfgUnknown,
		Private: getPrivate(ctx, &resp.Diagnostics, req.Private),
	})
	if err != nil {
		resp.Diagnostics.AddError(r.title("PlanResource failed"), rpcError(c, err))
		return
	}
	addDiagnostics(&resp.Diagnostics, r.def.typ, out.GetDiagnostics())
	if resp.Diagnostics.HasError() {
		return
	}

	for _, p := range out.GetRequiresReplace() {
		fp, ok := toFrameworkPath(p, r.def.typ)
		if !ok {
			resp.Diagnostics.AddError(r.title("Invalid plan returned by the provider"),
				fmt.Sprintf("PlanResource for resource %q returned requires_replace path %s, which does not start at an attribute.",
					r.def.name, values.FormatPath(p)))
			return
		}
		resp.RequiresReplace.Append(fp)
	}

	if len(out.GetPlanned()) == 0 {
		return // plan unchanged
	}
	planned, err := values.FromJSONWithUnknown(out.GetPlanned(), r.def.typ, out.GetUnknown())
	if err != nil {
		resp.Diagnostics.AddError(r.title("Invalid plan returned by the provider"),
			fmt.Sprintf("PlanResource for resource %q returned a plan that does not match the schema: %v", r.def.name, err))
		return
	}
	planned = r.attach(planned, req.Plan.Raw)
	checkFixed(&resp.Diagnostics, r.def, r.def.wire.GetBlock().GetAttributes(), req.Plan.Raw, planned, path.Empty())
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Plan.Raw = planned
}

// checkFixed reports attributes that are not computed but differ between the
// proposed and the returned plan. Terraform rejects those too, but its error
// blames the provider binary instead of naming the attribute. It descends into
// nested attributes that have computed attributes inside, except sets, whose
// elements have no stable address (Terraform still checks them).
func checkFixed(diags *diag.Diagnostics, def *resourceDef, attrs map[string]*pbv1.Attribute, proposed, planned tftypes.Value, at path.Path) {
	var p, n map[string]tftypes.Value
	if proposed.As(&p) != nil || planned.As(&n) != nil {
		return
	}
	for _, name := range sortedNames(p) {
		a, pv, nv := attrs[name], p[name], n[name]
		if a == nil || a.GetComputed() {
			continue
		}
		here := at.AtName(name)
		if pv.Equal(nv) {
			continue
		}
		if nested := a.GetNested(); nested != nil && hasComputed(nested.GetAttributes()) &&
			pv.IsKnown() && !pv.IsNull() && nv.IsKnown() && !nv.IsNull() {
			if descend(diags, def, nested, pv, nv, here) {
				continue
			}
		}
		diags.AddAttributeError(here, fmt.Sprintf("Provider changed a configured value (%s)", def.name),
			fmt.Sprintf("PlanResource for resource %q planned %s = %s, but the configuration says %s. "+
				"Only computed attributes may be changed by the plan.", def.name, schema.Readable(here), nv, pv))
	}
}

// descend checks the elements of a nested attribute. It returns false when the
// shapes differ (element count or keys), so the caller reports the attribute.
func descend(diags *diag.Diagnostics, def *resourceDef, nested *pbv1.NestedAttributes, pv, nv tftypes.Value, at path.Path) bool {
	inner := nested.GetAttributes()
	switch nested.GetNesting() {
	case pbv1.NestedAttributes_NESTING_SINGLE:
		checkFixed(diags, def, inner, pv, nv, at)
		return true
	case pbv1.NestedAttributes_NESTING_LIST:
		var ps, ns []tftypes.Value
		if pv.As(&ps) != nil || nv.As(&ns) != nil || len(ps) != len(ns) {
			return false
		}
		for i := range ps {
			checkFixed(diags, def, inner, ps[i], ns[i], at.AtListIndex(i))
		}
		return true
	case pbv1.NestedAttributes_NESTING_MAP:
		var ps, ns map[string]tftypes.Value
		if pv.As(&ps) != nil || nv.As(&ns) != nil || len(ps) != len(ns) {
			return false
		}
		for k := range ps {
			if _, ok := ns[k]; !ok {
				return false
			}
		}
		for _, k := range sortedNames(ps) {
			checkFixed(diags, def, inner, ps[k], ns[k], at.AtMapKey(k))
		}
		return true
	}
	return true // sets: left to Terraform
}

func hasComputed(attrs map[string]*pbv1.Attribute) bool {
	for _, a := range attrs {
		if a.GetComputed() || (a.GetNested() != nil && hasComputed(a.GetNested().GetAttributes())) {
			return true
		}
	}
	return false
}
