package provider

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"google.golang.org/grpc/status"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
	"github.com/NoamCohen48/polybridge/internal/child"
)

// addDiagnostics converts provider diagnostics into framework diagnostics. typ is
// the type of the value the attribute paths point into.
func addDiagnostics(out *diag.Diagnostics, typ tftypes.Type, in []*pbv1.Diagnostic) {
	for _, d := range in {
		p, ok := toFrameworkPath(d.GetAttribute(), typ)
		switch d.GetSeverity() {
		case pbv1.Diagnostic_SEVERITY_WARNING:
			if ok {
				out.AddAttributeWarning(p, d.GetSummary(), d.GetDetail())
			} else {
				out.AddWarning(d.GetSummary(), d.GetDetail())
			}
		default:
			if ok {
				out.AddAttributeError(p, d.GetSummary(), d.GetDetail())
			} else {
				out.AddError(d.GetSummary(), d.GetDetail())
			}
		}
	}
}

// toFrameworkPath converts a protocol path into a framework path, walking typ to
// tell list indexes from set elements. The framework addresses a set element by
// its value, not by an index, so a path into a set stops at the set itself.
func toFrameworkPath(p *pbv1.Path, typ tftypes.Type) (path.Path, bool) {
	if p == nil || len(p.Steps) == 0 {
		return path.Empty(), false
	}
	first, ok := p.Steps[0].Step.(*pbv1.Path_Step_Attribute)
	if !ok {
		return path.Empty(), false
	}
	fp := path.Root(first.Attribute)
	cur := attrType(typ, first.Attribute)
	for _, s := range p.Steps[1:] {
		switch st := s.Step.(type) {
		case *pbv1.Path_Step_Attribute:
			fp = fp.AtName(st.Attribute)
			cur = attrType(cur, st.Attribute)
		case *pbv1.Path_Step_Key:
			fp = fp.AtMapKey(st.Key)
			if m, ok := cur.(tftypes.Map); ok {
				cur = m.ElementType
			} else {
				cur = nil
			}
		case *pbv1.Path_Step_Index:
			switch t := cur.(type) {
			case tftypes.Set:
				return fp, true
			case tftypes.List:
				cur = t.ElementType
			default:
				cur = nil
			}
			fp = fp.AtListIndex(int(st.Index))
		}
	}
	return fp, true
}

// attrType is the type of attribute name in an object type, or nil if unknown.
func attrType(t tftypes.Type, name string) tftypes.Type {
	if o, ok := t.(tftypes.Object); ok {
		return o.AttributeTypes[name]
	}
	return nil
}

// rpcError describes a failed RPC. If the child died, its exit and last output
// are more useful than the gRPC transport error.
func rpcError(c *child.Child, err error) string {
	if exitErr := c.Exited(); exitErr != nil {
		return exitErr.Error()
	}
	if s, ok := status.FromError(err); ok {
		return fmt.Sprintf("The provider implementation returned an error (%s): %s", s.Code(), s.Message())
	}
	return err.Error()
}
