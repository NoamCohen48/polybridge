package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	pbv1 "github.com/polybridge/polybridge/gen/go/polybridge/v1"
	"github.com/polybridge/polybridge/internal/values"
)

type polyResource struct {
	b    *Bridge
	def  *resourceDef
	caps *pbv1.Capabilities
}

var (
	_ resource.Resource                = (*polyResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*polyResource)(nil)
	_ resource.ResourceWithImportState = (*polyResource)(nil)
)

func (r *polyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.def.name
}

func (r *polyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.def.schema
}

func (r *polyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	c, _, err := r.b.ensure(ctx)
	if err != nil {
		resp.Diagnostics.AddError("PolyBridge provider failed to start", err.Error())
		return
	}
	planned, unknown, err := values.ToJSON(req.Plan.Raw)
	if !r.ok(&resp.Diagnostics, "encoding the plan", err) {
		return
	}
	cfg, _, err := values.ToJSON(req.Config.Raw)
	if !r.ok(&resp.Diagnostics, "encoding the configuration", err) {
		return
	}
	out, err := c.Client.CreateResource(ctx, &pbv1.CreateResourceRequest{
		Type: r.def.name, Planned: planned, Config: cfg, Unknown: unknown,
	})
	if err != nil {
		resp.Diagnostics.AddError(r.title("CreateResource failed"), rpcError(c, err))
		return
	}
	addDiagnostics(&resp.Diagnostics, out.GetDiagnostics())
	if resp.Diagnostics.HasError() {
		return
	}
	state, ok := r.decodeState(&resp.Diagnostics, "CreateResource", out.GetState())
	if !ok {
		return
	}
	r.checkPlanKept(&resp.Diagnostics, "CreateResource", req.Plan.Raw, state)
	resp.State.Raw = state
}

func (r *polyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	c, _, err := r.b.ensure(ctx)
	if err != nil {
		resp.Diagnostics.AddError("PolyBridge provider failed to start", err.Error())
		return
	}
	state, _, err := values.ToJSON(req.State.Raw)
	if !r.ok(&resp.Diagnostics, "encoding the state", err) {
		return
	}
	out, err := c.Client.ReadResource(ctx, &pbv1.ReadResourceRequest{Type: r.def.name, State: state})
	if err != nil {
		resp.Diagnostics.AddError(r.title("ReadResource failed"), rpcError(c, err))
		return
	}
	addDiagnostics(&resp.Diagnostics, out.GetDiagnostics())
	if resp.Diagnostics.HasError() {
		return
	}
	if out.GetNotFound() {
		resp.State.RemoveResource(ctx)
		return
	}
	v, ok := r.decodeState(&resp.Diagnostics, "ReadResource", out.GetState())
	if !ok {
		return
	}
	resp.State.Raw = v
}

func (r *polyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	c, _, err := r.b.ensure(ctx)
	if err != nil {
		resp.Diagnostics.AddError("PolyBridge provider failed to start", err.Error())
		return
	}
	prior, _, err := values.ToJSON(req.State.Raw)
	if !r.ok(&resp.Diagnostics, "encoding the prior state", err) {
		return
	}
	planned, unknown, err := values.ToJSON(req.Plan.Raw)
	if !r.ok(&resp.Diagnostics, "encoding the plan", err) {
		return
	}
	cfg, _, err := values.ToJSON(req.Config.Raw)
	if !r.ok(&resp.Diagnostics, "encoding the configuration", err) {
		return
	}
	out, err := c.Client.UpdateResource(ctx, &pbv1.UpdateResourceRequest{
		Type: r.def.name, Prior: prior, Planned: planned, Config: cfg, Unknown: unknown,
	})
	if err != nil {
		resp.Diagnostics.AddError(r.title("UpdateResource failed"), rpcError(c, err))
		return
	}
	addDiagnostics(&resp.Diagnostics, out.GetDiagnostics())
	if resp.Diagnostics.HasError() {
		return
	}
	state, ok := r.decodeState(&resp.Diagnostics, "UpdateResource", out.GetState())
	if !ok {
		return
	}
	r.checkPlanKept(&resp.Diagnostics, "UpdateResource", req.Plan.Raw, state)
	resp.State.Raw = state
}

func (r *polyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	c, _, err := r.b.ensure(ctx)
	if err != nil {
		resp.Diagnostics.AddError("PolyBridge provider failed to start", err.Error())
		return
	}
	prior, _, err := values.ToJSON(req.State.Raw)
	if !r.ok(&resp.Diagnostics, "encoding the prior state", err) {
		return
	}
	out, err := c.Client.DeleteResource(ctx, &pbv1.DeleteResourceRequest{Type: r.def.name, Prior: prior})
	if err != nil {
		resp.Diagnostics.AddError(r.title("DeleteResource failed"), rpcError(c, err))
		return
	}
	addDiagnostics(&resp.Diagnostics, out.GetDiagnostics())
}

func (r *polyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.caps.GetImportResource() {
		resp.Diagnostics.AddError("Import not supported",
			fmt.Sprintf("Resource %s does not support import (the provider's capabilities.import_resource is false).", r.def.name))
		return
	}
	c, _, err := r.b.ensure(ctx)
	if err != nil {
		resp.Diagnostics.AddError("PolyBridge provider failed to start", err.Error())
		return
	}
	out, err := c.Client.ImportResource(ctx, &pbv1.ImportResourceRequest{Type: r.def.name, Id: req.ID})
	if err != nil {
		resp.Diagnostics.AddError(r.title("ImportResource failed"), rpcError(c, err))
		return
	}
	addDiagnostics(&resp.Diagnostics, out.GetDiagnostics())
	if resp.Diagnostics.HasError() {
		return
	}
	v, ok := r.decodeState(&resp.Diagnostics, "ImportResource", out.GetState())
	if !ok {
		return
	}
	resp.State.Raw = v
}

// ModifyPlan is the default planner. The framework has already marked
// unconfigured computed attributes unknown; here we apply the schema's plan
// hints. (Top-level attributes only in M0.)
func (r *polyResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || req.State.Raw.IsNull() {
		return // destroy or create: nothing to compare against
	}
	var plan, state, config map[string]tftypes.Value
	if err := req.Plan.Raw.As(&plan); err != nil {
		resp.Diagnostics.AddError("Planning failed", err.Error())
		return
	}
	if err := req.State.Raw.As(&state); err != nil {
		resp.Diagnostics.AddError("Planning failed", err.Error())
		return
	}
	if err := req.Config.Raw.As(&config); err != nil {
		resp.Diagnostics.AddError("Planning failed", err.Error())
		return
	}
	changed := false
	attrs := r.def.wire.GetBlock().GetAttributes()
	for _, name := range sortedNames(attrs) {
		hints := attrs[name].GetPlan()
		pv, sv := plan[name], state[name]
		if hints.GetUseStateForUnknown() && !pv.IsKnown() && !sv.IsNull() {
			plan[name] = sv
			changed = true
		}
	}
	for _, name := range sortedNames(attrs) {
		if !attrs[name].GetPlan().GetRequiresReplace() {
			continue
		}
		pv, sv := plan[name], state[name]
		if pv.Equal(sv) {
			continue
		}
		// An unknown planned value only forces replacement when it comes from
		// configuration (e.g. depends on another resource), not when the
		// framework is re-computing an unconfigured computed attribute.
		if !pv.IsKnown() && config[name].IsNull() {
			continue
		}
		resp.RequiresReplace = append(resp.RequiresReplace, path.Root(name))
	}
	if changed {
		resp.Plan.Raw = tftypes.NewValue(r.def.typ, plan)
	}
}

// decodeState validates a provider response against the schema.
func (r *polyResource) decodeState(diags *diag.Diagnostics, rpc string, data []byte) (tftypes.Value, bool) {
	v, err := values.FromJSON(data, r.def.typ)
	if err != nil {
		diags.AddError(r.title("Invalid state returned by the provider"),
			fmt.Sprintf("%s for resource %q returned a state that does not match the schema: %v", rpc, r.def.name, err))
		return tftypes.Value{}, false
	}
	return v, true
}

// checkPlanKept reports, with a clear message, when the provider changed a
// value that Terraform planned as known. Terraform would reject this anyway,
// but its error blames the provider binary rather than naming the attribute.
func (r *polyResource) checkPlanKept(diags *diag.Diagnostics, rpc string, planned, state tftypes.Value) {
	var p, s map[string]tftypes.Value
	if planned.As(&p) != nil || state.As(&s) != nil {
		return
	}
	for _, name := range sortedNames(p) {
		pv := p[name]
		if !pv.IsFullyKnown() {
			continue
		}
		if !pv.Equal(s[name]) {
			diags.AddAttributeError(path.Root(name), r.title("Provider changed a planned value"),
				fmt.Sprintf("%s for resource %q returned %s = %s, but the plan said %s. "+
					"Return planned values unchanged; only attributes that were unknown in the plan may be filled in.",
					rpc, r.def.name, name, s[name], pv))
		}
	}
}

func (r *polyResource) ok(diags *diag.Diagnostics, what string, err error) bool {
	if err != nil {
		diags.AddError(r.title("Internal error "+what), err.Error())
		return false
	}
	return true
}

func (r *polyResource) title(s string) string {
	return fmt.Sprintf("%s (%s)", s, r.def.name)
}
