package schema

import (
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
)

// TimeoutsName is the block the shim adds for resources that declare timeouts.
const TimeoutsName = "timeouts"

// Operations that can have a timeout, in display order.
var Operations = []string{"create", "read", "update", "delete"}

// TimeoutDefaults returns the default duration per declared operation.
func TimeoutDefaults(t *pbv1.Timeouts) (map[string]time.Duration, error) {
	if t == nil {
		return nil, nil
	}
	raw := map[string]string{"create": t.GetCreate(), "read": t.GetRead(), "update": t.GetUpdate(), "delete": t.GetDelete()}
	out := map[string]time.Duration{}
	for _, op := range Operations {
		if raw[op] == "" {
			continue
		}
		d, err := time.ParseDuration(raw[op])
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("timeouts.%s: %q is not a positive duration such as \"20m\"", op, raw[op])
		}
		out[op] = d
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("timeouts: set a default for at least one of create, read, update, delete")
	}
	return out, nil
}

// timeoutsBlock is the `timeouts { ... }` block for the declared operations.
func timeoutsBlock(defaults map[string]time.Duration) rschema.SingleNestedBlock {
	attrs := map[string]rschema.Attribute{}
	for op, d := range defaults {
		desc := fmt.Sprintf("How long %s may take, e.g. \"30m\" or \"1h30m\". Default: %s.", op, d)
		attrs[op] = rschema.StringAttribute{
			Optional: true, Description: desc, MarkdownDescription: desc,
			Validators: []validator.String{durationCheck},
		}
	}
	return rschema.SingleNestedBlock{Attributes: attrs, Description: "Operation timeouts.", MarkdownDescription: "Operation timeouts."}
}

var durationCheck = check{
	desc: "a duration such as \"30m\"",
	problem: func(v attr.Value) string {
		s := v.(basetypes.StringValue).ValueString()
		if d, err := time.ParseDuration(s); err != nil || d <= 0 {
			return fmt.Sprintf(`must be a positive duration such as "90s", "30m" or "1h30m", got: %q`, s)
		}
		return ""
	},
}
