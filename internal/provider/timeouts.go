package provider

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/NoamCohen48/polybridge/internal/child"
	"github.com/NoamCohen48/polybridge/internal/schema"
)

// The timeouts block is the shim's: providers never see it in values. strip
// removes it before a value is sent; attach puts it back into returned state.

// wireType is the resource type the provider sees: full without timeouts.
func wireType(full tftypes.Object) tftypes.Object {
	if _, ok := full.AttributeTypes[schema.TimeoutsName]; !ok {
		return full
	}
	attrs := make(map[string]tftypes.Type, len(full.AttributeTypes)-1)
	for k, t := range full.AttributeTypes {
		if k != schema.TimeoutsName {
			attrs[k] = t
		}
	}
	return tftypes.Object{AttributeTypes: attrs}
}

func (r *polyResource) strip(v tftypes.Value) tftypes.Value {
	if r.def.timeouts == nil {
		return v
	}
	if v.IsNull() {
		return tftypes.NewValue(r.def.typ, nil)
	}
	if !v.IsKnown() {
		return tftypes.NewValue(r.def.typ, tftypes.UnknownValue)
	}
	m, ok := attrsCopy(v)
	if !ok {
		return v
	}
	delete(m, schema.TimeoutsName)
	return tftypes.NewValue(r.def.typ, m)
}

// attach adds the timeouts block of `from` (a full value: plan or prior
// state; null when there is none) to v, a value decoded from the provider.
func (r *polyResource) attach(v, from tftypes.Value) tftypes.Value {
	if r.def.timeouts == nil {
		return v
	}
	t := tftypes.NewValue(r.def.full.AttributeTypes[schema.TimeoutsName], nil)
	if x, ok := attrOf(from, schema.TimeoutsName); ok {
		t = x
	}
	m, ok := attrsCopy(v)
	if !ok {
		return v
	}
	m[schema.TimeoutsName] = t
	return tftypes.NewValue(r.def.full, m)
}

// attrsCopy returns an object's attributes in a new map. As() hands out the
// value's own map, which must not be modified.
func attrsCopy(v tftypes.Value) (map[string]tftypes.Value, bool) {
	var m map[string]tftypes.Value
	if v.As(&m) != nil {
		return nil, false
	}
	out := make(map[string]tftypes.Value, len(m)+1)
	for k, x := range m {
		out[k] = x
	}
	return out, true
}

func attrOf(v tftypes.Value, name string) (tftypes.Value, bool) {
	if v.Type() == nil || v.IsNull() || !v.IsKnown() {
		return tftypes.Value{}, false
	}
	var m map[string]tftypes.Value
	if v.As(&m) != nil {
		return tftypes.Value{}, false
	}
	x, ok := m[name]
	return x, ok
}

type deadline struct {
	op string
	d  time.Duration
}

// withTimeout bounds ctx by the operation's timeout: the value configured in
// `from`'s timeouts block, or the provider's default. Operations without a
// default have no deadline.
func (r *polyResource) withTimeout(ctx context.Context, op string, from tftypes.Value) (context.Context, context.CancelFunc, deadline) {
	d, ok := r.def.timeouts[op]
	if !ok {
		return ctx, func() {}, deadline{}
	}
	if t, ok := attrOf(from, schema.TimeoutsName); ok {
		if s, ok := attrOf(t, op); ok && s.IsKnown() && !s.IsNull() {
			var text string
			if s.As(&text) == nil {
				if parsed, err := time.ParseDuration(text); err == nil && parsed > 0 {
					d = parsed
				}
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, d)
	return ctx, cancel, deadline{op, d}
}

// rpcErr is rpcError, except that a missed deadline says which timeout ran out.
func (r *polyResource) rpcErr(c *child.Child, err error, dl deadline) string {
	if dl.d > 0 && (status.Code(err) == codes.DeadlineExceeded || errors.Is(err, context.DeadlineExceeded)) {
		return fmt.Sprintf("The provider did not finish %s for %q within %s (timeouts.%s). "+
			"If it needs longer, raise it in the resource's timeouts block, e.g. timeouts { %s = \"%s\" }.",
			dl.op, r.def.name, dl.d, dl.op, dl.op, 2*dl.d)
	}
	return rpcError(c, err)
}
