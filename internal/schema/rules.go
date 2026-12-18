package schema

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
)

// Rule is a compiled ConfigRule. It implements the framework's config
// validator interfaces for resources, data sources and providers.
type Rule struct {
	kind  pbv1.ConfigRule_Kind
	names []string
}

var (
	_ resource.ConfigValidator   = Rule{}
	_ datasource.ConfigValidator = Rule{}
	_ provider.ConfigValidator   = Rule{}
)

// Rules compiles a block's config rules, checking they name configurable
// top-level attributes.
func Rules(b *pbv1.Block) ([]Rule, error) {
	var out []Rule
	for i, r := range b.GetRules() {
		if r.Kind == pbv1.ConfigRule_KIND_UNSPECIFIED {
			return nil, fmt.Errorf("rule %d: kind must be set", i)
		}
		if len(r.Attributes) < 2 {
			return nil, fmt.Errorf("rule %d (%s): needs at least two attributes", i, ruleName(r.Kind))
		}
		seen := map[string]bool{}
		for _, n := range r.Attributes {
			a, ok := b.GetAttributes()[n]
			switch {
			case !ok:
				return nil, fmt.Errorf("rule %d (%s): no attribute %q", i, ruleName(r.Kind), n)
			case !a.Required && !a.Optional:
				return nil, fmt.Errorf("rule %d (%s): attribute %s is not configurable", i, ruleName(r.Kind), n)
			case seen[n]:
				return nil, fmt.Errorf("rule %d (%s): attribute %s listed twice", i, ruleName(r.Kind), n)
			}
			seen[n] = true
		}
		out = append(out, Rule{kind: r.Kind, names: r.Attributes})
	}
	return out, nil
}

func ruleName(k pbv1.ConfigRule_Kind) string {
	return strings.ToLower(strings.TrimPrefix(k.String(), "KIND_"))
}

func (r Rule) Description(context.Context) string {
	list := strings.Join(r.names, ", ")
	switch r.kind {
	case pbv1.ConfigRule_KIND_CONFLICTING:
		return "at most one of " + list + " may be set"
	case pbv1.ConfigRule_KIND_REQUIRED_TOGETHER:
		return list + " must be set together"
	case pbv1.ConfigRule_KIND_AT_LEAST_ONE_OF:
		return "at least one of " + list + " must be set"
	case pbv1.ConfigRule_KIND_EXACTLY_ONE_OF:
		return "exactly one of " + list + " must be set"
	}
	return ""
}

func (r Rule) MarkdownDescription(ctx context.Context) string { return r.Description(ctx) }

func (r Rule) ValidateResource(_ context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	r.check(req.Config, &resp.Diagnostics)
}

func (r Rule) ValidateDataSource(_ context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	r.check(req.Config, &resp.Diagnostics)
}

func (r Rule) ValidateProvider(_ context.Context, req provider.ValidateConfigRequest, resp *provider.ValidateConfigResponse) {
	r.check(req.Config, &resp.Diagnostics)
}

// check applies the rule. Unknown values could turn out either way, so a
// rule only fails when the known values already break it.
func (r Rule) check(cfg tfsdk.Config, d *diag.Diagnostics) {
	var obj map[string]tftypes.Value
	if cfg.Raw.IsNull() || !cfg.Raw.IsKnown() || cfg.Raw.As(&obj) != nil {
		return
	}
	var set []string
	unknown := 0
	for _, n := range r.names {
		v := obj[n]
		switch {
		case !v.IsKnown():
			unknown++
		case !v.IsNull():
			set = append(set, n)
		}
	}
	list := strings.Join(r.names, ", ")
	switch r.kind {
	case pbv1.ConfigRule_KIND_CONFLICTING:
		if len(set) > 1 {
			d.AddAttributeError(path.Root(set[1]), "Conflicting attributes",
				fmt.Sprintf("Only one of %s may be set, but %s are all set.", list, strings.Join(set, ", ")))
		}
	case pbv1.ConfigRule_KIND_REQUIRED_TOGETHER:
		if unknown == 0 && len(set) > 0 && len(set) < len(r.names) {
			d.AddAttributeError(path.Root(set[0]), "Missing required attributes",
				fmt.Sprintf("%s must be set together; %s set and %s missing.", list,
					strings.Join(set, ", "), strings.Join(missing(r.names, set), ", ")))
		}
	case pbv1.ConfigRule_KIND_AT_LEAST_ONE_OF:
		if unknown == 0 && len(set) == 0 {
			d.AddError("Missing attribute", fmt.Sprintf("At least one of %s must be set.", list))
		}
	case pbv1.ConfigRule_KIND_EXACTLY_ONE_OF:
		switch {
		case len(set) > 1:
			d.AddAttributeError(path.Root(set[1]), "Conflicting attributes",
				fmt.Sprintf("Exactly one of %s must be set, but %s are all set.", list, strings.Join(set, ", ")))
		case unknown == 0 && len(set) == 0:
			d.AddError("Missing attribute", fmt.Sprintf("Exactly one of %s must be set.", list))
		}
	}
}

func missing(all, set []string) []string {
	have := map[string]bool{}
	for _, s := range set {
		have[s] = true
	}
	var out []string
	for _, n := range all {
		if !have[n] {
			out = append(out, n)
		}
	}
	return out
}
