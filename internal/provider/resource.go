package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
	"github.com/NoamCohen48/polybridge/internal/values"
)

type polyResource struct {
	b    *Bridge
	def  *resourceDef
	caps *pbv1.Capabilities
}

var (
	_ resource.Resource                = (*polyResource)(nil)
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
	ctx, cancel, dl := r.withTimeout(ctx, "create", req.Plan.Raw)
	defer cancel()
	planned, unknown, err := values.ToJSON(r.strip(req.Plan.Raw))
	if !r.ok(&resp.Diagnostics, "encoding the plan", err) {
		return
	}
	cfg, _, err := values.ToJSON(r.strip(req.Config.Raw))
	if !r.ok(&resp.Diagnostics, "encoding the configuration", err) {
		return
	}
	out, err := c.Client.CreateResource(ctx, &pbv1.CreateResourceRequest{
		Type: r.def.name, Planned: planned, Config: cfg, Unknown: unknown,
	})
	if err != nil {
		resp.Diagnostics.AddError(r.title("CreateResource failed"), r.rpcErr(c, err, dl))
		return
	}
	addDiagnostics(&resp.Diagnostics, r.def.typ, out.GetDiagnostics())
	if resp.Diagnostics.HasError() {
		return
	}
	state, ok := r.decodeState(&resp.Diagnostics, "CreateResource", out.GetState(), req.Plan.Raw)
	if !ok {
		return
	}
	r.checkPlanKept(&resp.Diagnostics, "CreateResource", req.Plan.Raw, state)
	resp.State.Raw = state
	r.setPrivate(ctx, &resp.Diagnostics, resp.Private, "CreateResource", out.Private)
}

func (r *polyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	c, _, err := r.b.ensure(ctx)
	if err != nil {
		resp.Diagnostics.AddError("PolyBridge provider failed to start", err.Error())
		return
	}
	ctx, cancel, dl := r.withTimeout(ctx, "read", req.State.Raw)
	defer cancel()
	state, _, err := values.ToJSON(r.strip(req.State.Raw))
	if !r.ok(&resp.Diagnostics, "encoding the state", err) {
		return
	}
	out, err := c.Client.ReadResource(ctx, &pbv1.ReadResourceRequest{
		Type: r.def.name, State: state, Private: getPrivate(ctx, &resp.Diagnostics, req.Private),
	})
	if err != nil {
		resp.Diagnostics.AddError(r.title("ReadResource failed"), r.rpcErr(c, err, dl))
		return
	}
	addDiagnostics(&resp.Diagnostics, r.def.typ, out.GetDiagnostics())
	if resp.Diagnostics.HasError() {
		return
	}
	if out.GetNotFound() {
		resp.State.RemoveResource(ctx)
		return
	}
	v, ok := r.decodeState(&resp.Diagnostics, "ReadResource", out.GetState(), req.State.Raw)
	if !ok {
		return
	}
	resp.State.Raw = v
	r.setPrivate(ctx, &resp.Diagnostics, resp.Private, "ReadResource", out.Private)
}

func (r *polyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	c, _, err := r.b.ensure(ctx)
	if err != nil {
		resp.Diagnostics.AddError("PolyBridge provider failed to start", err.Error())
		return
	}
	ctx, cancel, dl := r.withTimeout(ctx, "update", req.Plan.Raw)
	defer cancel()
	prior, _, err := values.ToJSON(r.strip(req.State.Raw))
	if !r.ok(&resp.Diagnostics, "encoding the prior state", err) {
		return
	}
	planned, unknown, err := values.ToJSON(r.strip(req.Plan.Raw))
	if !r.ok(&resp.Diagnostics, "encoding the plan", err) {
		return
	}
	cfg, _, err := values.ToJSON(r.strip(req.Config.Raw))
	if !r.ok(&resp.Diagnostics, "encoding the configuration", err) {
		return
	}
	out, err := c.Client.UpdateResource(ctx, &pbv1.UpdateResourceRequest{
		Type: r.def.name, Prior: prior, Planned: planned, Config: cfg, Unknown: unknown,
		Private: getPrivate(ctx, &resp.Diagnostics, req.Private),
	})
	if err != nil {
		resp.Diagnostics.AddError(r.title("UpdateResource failed"), r.rpcErr(c, err, dl))
		return
	}
	addDiagnostics(&resp.Diagnostics, r.def.typ, out.GetDiagnostics())
	if resp.Diagnostics.HasError() {
		return
	}
	state, ok := r.decodeState(&resp.Diagnostics, "UpdateResource", out.GetState(), req.Plan.Raw)
	if !ok {
		return
	}
	r.checkPlanKept(&resp.Diagnostics, "UpdateResource", req.Plan.Raw, state)
	resp.State.Raw = state
	r.setPrivate(ctx, &resp.Diagnostics, resp.Private, "UpdateResource", out.Private)
}

func (r *polyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	c, _, err := r.b.ensure(ctx)
	if err != nil {
		resp.Diagnostics.AddError("PolyBridge provider failed to start", err.Error())
		return
	}
	ctx, cancel, dl := r.withTimeout(ctx, "delete", req.State.Raw)
	defer cancel()
	prior, _, err := values.ToJSON(r.strip(req.State.Raw))
	if !r.ok(&resp.Diagnostics, "encoding the prior state", err) {
		return
	}
	out, err := c.Client.DeleteResource(ctx, &pbv1.DeleteResourceRequest{
		Type: r.def.name, Prior: prior, Private: getPrivate(ctx, &resp.Diagnostics, req.Private),
	})
	if err != nil {
		resp.Diagnostics.AddError(r.title("DeleteResource failed"), r.rpcErr(c, err, dl))
		return
	}
	addDiagnostics(&resp.Diagnostics, r.def.typ, out.GetDiagnostics())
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
	addDiagnostics(&resp.Diagnostics, r.def.typ, out.GetDiagnostics())
	if resp.Diagnostics.HasError() {
		return
	}
	v, ok := r.decodeState(&resp.Diagnostics, "ImportResource", out.GetState(), tftypes.Value{})
	if !ok {
		return
	}
	resp.State.Raw = v
	r.setPrivate(ctx, &resp.Diagnostics, resp.Private, "ImportResource", out.Private)
}

// decodeState validates a provider response against the schema, and adds the
// timeouts block from `from` (the plan or prior state).
func (r *polyResource) decodeState(diags *diag.Diagnostics, rpc string, data []byte, from tftypes.Value) (tftypes.Value, bool) {
	v, err := values.FromJSON(data, r.def.typ)
	if err != nil {
		diags.AddError(r.title("Invalid state returned by the provider"),
			fmt.Sprintf("%s for resource %q returned a state that does not match the schema: %v", rpc, r.def.name, err))
		return tftypes.Value{}, false
	}
	return r.attach(v, from), true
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
