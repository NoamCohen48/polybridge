package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
	"github.com/NoamCohen48/polybridge/internal/schema"
	"github.com/NoamCohen48/polybridge/internal/values"
)

var _ resource.ResourceWithUpgradeState = (*polyResource)(nil)

func (r *polyResource) UpgradeState(_ context.Context) map[int64]resource.StateUpgrader {
	versions := r.def.wire.GetStateUpgradeVersions()
	upgraders := make(map[int64]resource.StateUpgrader, len(versions))
	for _, prior := range versions {
		upgraders[prior] = resource.StateUpgrader{
			StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
				r.upgradeState(ctx, prior, req, resp)
			},
		}
	}
	return upgraders
}

func (r *polyResource) upgradeState(ctx context.Context, prior int64, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
	title := r.title(fmt.Sprintf("State upgrade from version %d to %d failed", prior, r.def.schema.Version))
	if req.RawState == nil || len(req.RawState.JSON) == 0 {
		resp.Diagnostics.AddError(title, "The saved state must be in JSON format.")
		return
	}
	state, timeouts, err := r.upgradeInput(req.RawState.JSON)
	if err != nil {
		resp.Diagnostics.AddError(title, fmt.Sprintf("Invalid saved state: %v", err))
		return
	}
	c, _, err := r.b.ensure(ctx)
	if err != nil {
		resp.Diagnostics.AddError(title, err.Error())
		return
	}
	out, err := c.Client.UpgradeResourceState(ctx, &pbv1.UpgradeResourceStateRequest{
		Type: r.def.name, PriorVersion: prior, PriorState: state,
	})
	if err != nil {
		resp.Diagnostics.AddError(title, rpcError(c, err))
		return
	}
	addDiagnostics(&resp.Diagnostics, r.def.typ, out.GetDiagnostics())
	if resp.Diagnostics.HasError() {
		return
	}
	upgraded, err := values.FromCompleteJSON(out.GetState(), r.def.typ)
	if err != nil {
		resp.Diagnostics.AddError(title, fmt.Sprintf("The provider returned invalid upgraded state: %v", err))
		return
	}
	if upgraded.IsNull() {
		resp.Diagnostics.AddError(title, "The provider must return a complete state object.")
		return
	}
	if r.def.timeouts != nil {
		attrs, _ := attrsCopy(upgraded)
		attrs[schema.TimeoutsName] = timeouts
		upgraded = tftypes.NewValue(r.def.full, attrs)
	}
	resp.State.Raw = upgraded
}

// Keep shim-managed timeouts out of the provider payload. Carry forward any
// operations still supported by the current schema, including null values.
func (r *polyResource) upgradeInput(raw []byte) ([]byte, tftypes.Value, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, tftypes.Value{}, err
	}
	if fields == nil {
		return nil, tftypes.Value{}, fmt.Errorf("expected a JSON object")
	}

	var timeouts tftypes.Value
	if typ, ok := r.def.full.AttributeTypes[schema.TimeoutsName]; ok && r.def.timeouts != nil {
		timeouts = tftypes.NewValue(typ, nil)
		if saved := fields[schema.TimeoutsName]; saved != nil {
			var err error
			timeouts, err = tftypes.ValueFromJSONWithOpts(saved, typ, tftypes.ValueFromJSONOpts{IgnoreUndefinedAttributes: true})
			if err != nil {
				return nil, tftypes.Value{}, fmt.Errorf("timeouts: %w", err)
			}
		}
	}
	delete(fields, schema.TimeoutsName)
	state, err := json.Marshal(fields)
	return state, timeouts, err
}
