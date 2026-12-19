package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
	"github.com/NoamCohen48/polybridge/internal/child"
	"github.com/NoamCohen48/polybridge/internal/schema"
	"github.com/NoamCohen48/polybridge/internal/values"
)

// Declarative config rules (schema.Rule) are enforced by the framework through
// ConfigValidators. Custom validation goes to the provider's Validate*Config
// RPCs, only when it declared capabilities.validate_config.

var (
	_ resource.ResourceWithConfigValidators     = (*polyResource)(nil)
	_ resource.ResourceWithValidateConfig       = (*polyResource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*polyDataSource)(nil)
	_ datasource.DataSourceWithValidateConfig   = (*polyDataSource)(nil)
	_ provider.ProviderWithConfigValidators     = (*polyProvider)(nil)
	_ provider.ProviderWithValidateConfig       = (*polyProvider)(nil)
)

func (r *polyResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return rulesAs[resource.ConfigValidator](r.def.rules)
}

func (r *polyResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	if !r.caps.GetValidateConfig() {
		return
	}
	validate(ctx, r.b, &resp.Diagnostics, "ValidateResourceConfig ("+r.def.name+")", r.strip(req.Config.Raw),
		func(c *child.Child, cfg []byte, unknown []*pbv1.Path) ([]*pbv1.Diagnostic, error) {
			out, err := c.Client.ValidateResourceConfig(ctx, &pbv1.ValidateResourceConfigRequest{
				Type: r.def.name, Config: cfg, Unknown: unknown,
			})
			return out.GetDiagnostics(), err
		})
}

func (d *polyDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return rulesAs[datasource.ConfigValidator](d.def.rules)
}

func (d *polyDataSource) ValidateConfig(ctx context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	if !d.caps.GetValidateConfig() {
		return
	}
	validate(ctx, d.b, &resp.Diagnostics, "ValidateDataSourceConfig ("+d.def.name+")", req.Config.Raw,
		func(c *child.Child, cfg []byte, unknown []*pbv1.Path) ([]*pbv1.Diagnostic, error) {
			out, err := c.Client.ValidateDataSourceConfig(ctx, &pbv1.ValidateDataSourceConfigRequest{
				Type: d.def.name, Config: cfg, Unknown: unknown,
			})
			return out.GetDiagnostics(), err
		})
}

func (p *polyProvider) ConfigValidators(ctx context.Context) []provider.ConfigValidator {
	_, built, err := p.b.ensure(ctx)
	if err != nil {
		return nil // reported by Schema
	}
	return rulesAs[provider.ConfigValidator](built.providerRul)
}

func (p *polyProvider) ValidateConfig(ctx context.Context, req provider.ValidateConfigRequest, resp *provider.ValidateConfigResponse) {
	_, built, err := p.b.ensure(ctx)
	if err != nil || !built.caps.GetValidateConfig() {
		return
	}
	raw, err := built.providerDef.Apply(req.Config.Raw)
	if err != nil {
		resp.Diagnostics.AddError("Applying provider configuration defaults", err.Error())
		return
	}
	validate(ctx, p.b, &resp.Diagnostics, "ValidateProviderConfig", raw,
		func(c *child.Child, cfg []byte, unknown []*pbv1.Path) ([]*pbv1.Diagnostic, error) {
			out, err := c.Client.ValidateProviderConfig(ctx, &pbv1.ValidateProviderConfigRequest{
				Config: cfg, Unknown: unknown,
			})
			return out.GetDiagnostics(), err
		})
}

func validate(ctx context.Context, b *Bridge, diags *diag.Diagnostics, what string, raw tftypes.Value,
	call func(*child.Child, []byte, []*pbv1.Path) ([]*pbv1.Diagnostic, error)) {
	c, _, err := b.ensure(ctx)
	if err != nil {
		diags.AddError("PolyBridge provider failed to start", err.Error())
		return
	}
	cfg, unknown, err := values.ToJSON(raw)
	if err != nil {
		diags.AddError("Internal error encoding the configuration", err.Error())
		return
	}
	out, err := call(c, cfg, unknown)
	if status.Code(err) == codes.Unimplemented {
		return // implementing only some of the Validate*Config RPCs is fine
	}
	if err != nil {
		diags.AddError(what+" failed", rpcError(c, err))
		return
	}
	addDiagnostics(diags, raw.Type(), out)
}

func rulesAs[T any](rs []schema.Rule) []T {
	out := make([]T, len(rs))
	for i, r := range rs {
		out[i] = any(r).(T)
	}
	return out
}
