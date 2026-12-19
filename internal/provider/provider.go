// Package provider is a terraform-plugin-framework provider whose resources and
// data sources are built at runtime from the child's GetSchema answer.
package provider

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
	"github.com/NoamCohen48/polybridge/internal/values"
)

type polyProvider struct {
	name    string
	version string
	b       *Bridge
}

// New returns a provider factory for providerserver.Serve.
func New(name, version string, b *Bridge) func() provider.Provider {
	return func() provider.Provider { return &polyProvider{name: name, version: version, b: b} }
}

func (p *polyProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = p.name
	resp.Version = p.version
}

func (p *polyProvider) Schema(ctx context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	_, built, err := p.b.ensure(ctx)
	if err != nil {
		resp.Diagnostics.AddError("PolyBridge provider failed to start", err.Error())
		return
	}
	resp.Schema = built.provider
}

func (p *polyProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	c, built, err := p.b.ensure(ctx)
	if err != nil {
		resp.Diagnostics.AddError("PolyBridge provider failed to start", err.Error())
		return
	}
	raw, err := built.providerDef.Apply(req.Config.Raw)
	if err != nil {
		resp.Diagnostics.AddError("Applying provider configuration defaults", err.Error())
		return
	}
	cfg, unknown, err := values.ToJSON(raw)
	if err != nil {
		resp.Diagnostics.AddError("Encoding provider configuration", err.Error())
		return
	}
	out, err := c.Client.ConfigureProvider(ctx, &pbv1.ConfigureProviderRequest{
		Config: cfg, Unknown: unknown, TerraformVersion: req.TerraformVersion,
	})
	if err != nil {
		resp.Diagnostics.AddError("ConfigureProvider failed", rpcError(c, err))
		return
	}
	addDiagnostics(&resp.Diagnostics, raw.Type(), out.GetDiagnostics())
}

func (p *polyProvider) Resources(ctx context.Context) []func() resource.Resource {
	_, built, err := p.b.ensure(ctx)
	if err != nil {
		return nil // reported by Schema
	}
	var out []func() resource.Resource
	for _, name := range sortedNames(built.resources) {
		def := built.resources[name]
		out = append(out, func() resource.Resource { return &polyResource{b: p.b, def: def, caps: built.caps} })
	}
	return out
}

func (p *polyProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	_, built, err := p.b.ensure(ctx)
	if err != nil {
		return nil
	}
	var out []func() datasource.DataSource
	for _, name := range sortedNames(built.dataSources) {
		def := built.dataSources[name]
		out = append(out, func() datasource.DataSource { return &polyDataSource{b: p.b, def: def, caps: built.caps} })
	}
	return out
}

func sortedNames[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
