package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
	"github.com/NoamCohen48/polybridge/internal/values"
)

type polyDataSource struct {
	b    *Bridge
	def  *dataSourceDef
	caps *pbv1.Capabilities
}

var _ datasource.DataSource = (*polyDataSource)(nil)

func (d *polyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.def.name
}

func (d *polyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = d.def.schema
}

func (d *polyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	c, _, err := d.b.ensure(ctx)
	if err != nil {
		resp.Diagnostics.AddError("PolyBridge provider failed to start", err.Error())
		return
	}
	cfg, unknown, err := values.ToJSON(req.Config.Raw)
	if err != nil {
		resp.Diagnostics.AddError("Internal error encoding the configuration", err.Error())
		return
	}
	out, err := c.Client.ReadDataSource(ctx, &pbv1.ReadDataSourceRequest{Type: d.def.name, Config: cfg, Unknown: unknown})
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("ReadDataSource failed (%s)", d.def.name), rpcError(c, err))
		return
	}
	addDiagnostics(&resp.Diagnostics, d.def.typ, out.GetDiagnostics())
	if resp.Diagnostics.HasError() {
		return
	}
	v, err := values.FromJSON(out.GetState(), d.def.typ)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Invalid state returned by the provider (%s)", d.def.name),
			fmt.Sprintf("ReadDataSource for data source %q returned a state that does not match the schema: %v", d.def.name, err))
		return
	}
	resp.State.Raw = v
}
