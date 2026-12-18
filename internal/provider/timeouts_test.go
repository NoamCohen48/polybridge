package provider

import (
	"context"
	"strings"
	"testing"
	"time"

	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
	"github.com/NoamCohen48/polybridge/internal/schema"
)

func timedResource(t *testing.T, to *pbv1.Timeouts, attrs map[string]*pbv1.Attribute) (*polyResource, error) {
	t.Helper()
	rs := &pbv1.ResourceSchema{Block: &pbv1.Block{Attributes: attrs}, Timeouts: to}
	fs, err := schema.Resource(rs)
	if err != nil {
		return nil, err
	}
	defaults, err := schema.TimeoutDefaults(to)
	if err != nil {
		return nil, err
	}
	full := fs.Type().TerraformType(context.Background()).(tftypes.Object)
	return &polyResource{def: &resourceDef{name: "slow", wire: rs, schema: fs, typ: wireType(full), full: full, timeouts: defaults}}, nil
}

func TestTimeouts(t *testing.T) {
	r, err := timedResource(t, &pbv1.Timeouts{Create: "20m", Delete: "90s"}, map[string]*pbv1.Attribute{"name": str(opt)})
	if err != nil {
		t.Fatal(err)
	}
	block, ok := r.def.schema.Blocks[schema.TimeoutsName].(rschema.SingleNestedBlock)
	if !ok || len(block.Attributes) != 2 || block.Attributes["create"] == nil || block.Attributes["read"] != nil {
		t.Fatalf("timeouts block: %#v", r.def.schema.Blocks)
	}
	if d := r.def.schema.ValidateImplementation(context.Background()); d.HasError() {
		t.Fatal(d)
	}
	if _, ok := r.def.typ.AttributeTypes[schema.TimeoutsName]; ok {
		t.Fatal("provider type must not contain timeouts")
	}

	tt := r.def.full.AttributeTypes[schema.TimeoutsName]
	timeouts := tftypes.NewValue(tt, map[string]tftypes.Value{
		"create": tftypes.NewValue(tftypes.String, "5s"),
		"delete": tftypes.NewValue(tftypes.String, nil),
	})
	full := tftypes.NewValue(r.def.full, map[string]tftypes.Value{
		"name": tftypes.NewValue(tftypes.String, "a"), schema.TimeoutsName: timeouts,
	})

	// strip and attach round-trip; null `from` gives a null block.
	wire := r.strip(full)
	if !wire.Type().Equal(r.def.typ) {
		t.Fatalf("stripped type: %s", wire.Type())
	}
	if back := r.attach(wire, full); !back.Equal(full) {
		t.Fatalf("attach: %s", back)
	}
	if v, _ := attrOf(r.attach(wire, tftypes.Value{}), schema.TimeoutsName); !v.IsNull() {
		t.Fatalf("attach without a source should give null timeouts, got %s", v)
	}
	if s := r.strip(tftypes.NewValue(r.def.full, nil)); !s.IsNull() || !s.Type().Equal(r.def.typ) {
		t.Fatalf("strip null: %s", s)
	}
	if v, _ := attrOf(full, schema.TimeoutsName); !v.Equal(timeouts) {
		t.Fatalf("strip/attach modified their input: %s", v)
	}

	// Configured value wins, else the default; undeclared operations have no deadline.
	check := func(op string, from tftypes.Value, want time.Duration) {
		t.Helper()
		ctx, cancel, dl := r.withTimeout(context.Background(), op, from)
		defer cancel()
		_, has := ctx.Deadline()
		if dl.d != want || has != (want > 0) {
			t.Errorf("%s: deadline %v (set %v), want %v", op, dl.d, has, want)
		}
	}
	check("create", full, 5*time.Second)
	check("delete", full, 90*time.Second)
	check("create", tftypes.NewValue(r.def.full, nil), 20*time.Minute)
	check("read", full, 0)

	msg := r.rpcErr(nil, status.Error(codes.DeadlineExceeded, "context deadline exceeded"), deadline{"create", 5 * time.Second})
	if !strings.Contains(msg, "within 5s (timeouts.create)") || !strings.Contains(msg, `timeouts { create = "10s" }`) {
		t.Errorf("timeout message: %s", msg)
	}
}

func TestTimeoutsErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		to    *pbv1.Timeouts
		attrs map[string]*pbv1.Attribute
		want  string
	}{
		"bad duration":  {&pbv1.Timeouts{Create: "soon"}, nil, `timeouts.create: "soon" is not a positive duration`},
		"zero":          {&pbv1.Timeouts{Read: "0s"}, nil, "timeouts.read"},
		"empty":         {&pbv1.Timeouts{}, nil, "at least one of create, read, update, delete"},
		"reserved name": {&pbv1.Timeouts{Create: "1m"}, map[string]*pbv1.Attribute{"timeouts": str(opt)}, "reserved for the timeouts block"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := timedResource(t, tc.to, tc.attrs)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}
