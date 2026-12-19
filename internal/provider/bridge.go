package provider

import (
	"context"
	"fmt"
	"sync"
	"time"

	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	pschema "github.com/hashicorp/terraform-plugin-framework/provider/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
	"github.com/NoamCohen48/polybridge/internal/child"
	"github.com/NoamCohen48/polybridge/internal/manifest"
	"github.com/NoamCohen48/polybridge/internal/schema"
)

// Bridge owns the child process and the framework schemas built from its
// GetSchema answer. It is created once per shim process and starts the child
// on first use.
type Bridge struct {
	m *manifest.Manifest

	mu      sync.Mutex
	started bool
	err     error
	child   *child.Child
	built   *builtSchema
}

type builtSchema struct {
	caps        *pbv1.Capabilities
	provider    pschema.Schema
	providerTyp tftypes.Type
	providerRul []schema.Rule
	providerDef schema.ProviderDefaults
	resources   map[string]*resourceDef
	dataSources map[string]*dataSourceDef
}

type resourceDef struct {
	name   string
	wire   *pbv1.ResourceSchema
	schema rschema.Schema
	typ    tftypes.Object // what the provider sees: full without the timeouts block
	full   tftypes.Object // the framework's type
	rules  []schema.Rule
	// Default per operation, nil when the resource declares no timeouts.
	timeouts map[string]time.Duration
}

type dataSourceDef struct {
	name   string
	wire   *pbv1.ResourceSchema
	schema dschema.Schema
	typ    tftypes.Object
	rules  []schema.Rule
}

func NewBridge(m *manifest.Manifest) *Bridge { return &Bridge{m: m} }

// ensure starts the child and builds schemas once. A failure is remembered so
// every later call reports the same clear error.
func (b *Bridge) ensure(ctx context.Context) (*child.Child, *builtSchema, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.started {
		if b.err == nil {
			if err := b.child.Exited(); err != nil {
				return nil, nil, err
			}
		}
		return b.child, b.built, b.err
	}
	b.started = true
	c, err := child.Start(ctx, b.m)
	if err != nil {
		if ctx.Err() != nil {
			b.started = false // this request was cancelled; let the next one try again
			return nil, nil, err
		}
		b.err = err
		return nil, nil, err
	}
	b.child = c
	if err := checkIdentity(b.m, c.Schema); err != nil {
		b.err = err
		return nil, nil, err
	}
	built, err := build(ctx, c.Schema)
	if err != nil {
		b.err = fmt.Errorf("polybridge: the schema returned by GetSchema is invalid: %w", err)
		return nil, nil, b.err
	}
	b.built = built
	return c, built, nil
}

// Shutdown stops the child, if it was started.
func (b *Bridge) Shutdown() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.child != nil {
		b.child.Stop()
	}
}

func build(ctx context.Context, resp *pbv1.GetSchemaResponse) (*builtSchema, error) {
	for _, d := range resp.GetDiagnostics() {
		if d.GetSeverity() == pbv1.Diagnostic_SEVERITY_ERROR {
			return nil, fmt.Errorf("%s: %s", d.GetSummary(), d.GetDetail())
		}
	}
	if v := resp.GetProtocolVersion(); v != "" && v[0] != child.ProtocolVersion[0] {
		return nil, fmt.Errorf("provider speaks protocol %s, this shim speaks %s", v, child.ProtocolVersion)
	}
	s := resp.GetSchema()
	out := &builtSchema{
		caps:        resp.GetCapabilities(),
		resources:   map[string]*resourceDef{},
		dataSources: map[string]*dataSourceDef{},
	}
	if out.caps == nil {
		out.caps = &pbv1.Capabilities{}
	}
	ps, err := schema.Provider(s.GetProvider())
	if err != nil {
		return nil, fmt.Errorf("provider configuration: %w", err)
	}
	out.provider = ps
	out.providerTyp = ps.Type().TerraformType(ctx)
	if out.providerRul, err = schema.Rules(s.GetProvider()); err != nil {
		return nil, fmt.Errorf("provider configuration: %w", err)
	}
	if out.providerDef, err = schema.ProviderDefaultsOf(s.GetProvider(), ps); err != nil {
		return nil, fmt.Errorf("provider configuration: %w", err)
	}

	for name, rs := range s.GetResources() {
		fs, err := schema.Resource(rs)
		if err != nil {
			return nil, fmt.Errorf("resource %q: %w", name, err)
		}
		rules, err := schema.Rules(rs.GetBlock())
		if err != nil {
			return nil, fmt.Errorf("resource %q: %w", name, err)
		}
		timeouts, err := schema.TimeoutDefaults(rs.GetTimeouts())
		if err != nil {
			return nil, fmt.Errorf("resource %q: %w", name, err)
		}
		full := fs.Type().TerraformType(ctx).(tftypes.Object)
		out.resources[name] = &resourceDef{name: name, wire: rs, schema: fs, typ: wireType(full), full: full, rules: rules, timeouts: timeouts}
	}
	for name, rs := range s.GetDataSources() {
		fs, err := schema.DataSource(rs)
		if err != nil {
			return nil, fmt.Errorf("data source %q: %w", name, err)
		}
		rules, err := schema.Rules(rs.GetBlock())
		if err != nil {
			return nil, fmt.Errorf("data source %q: %w", name, err)
		}
		out.dataSources[name] = &dataSourceDef{name: name, wire: rs, schema: fs, typ: fs.Type().TerraformType(ctx).(tftypes.Object), rules: rules}
	}
	return out, nil
}
