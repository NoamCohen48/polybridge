package provider

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"google.golang.org/grpc/status"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
	"github.com/NoamCohen48/polybridge/internal/child"
)

// addDiagnostics converts provider diagnostics into framework diagnostics.
func addDiagnostics(out *diag.Diagnostics, in []*pbv1.Diagnostic) {
	for _, d := range in {
		p, ok := toFrameworkPath(d.GetAttribute())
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

func toFrameworkPath(p *pbv1.Path) (path.Path, bool) {
	if p == nil || len(p.Steps) == 0 {
		return path.Empty(), false
	}
	first, ok := p.Steps[0].Step.(*pbv1.Path_Step_Attribute)
	if !ok {
		return path.Empty(), false
	}
	fp := path.Root(first.Attribute)
	for _, s := range p.Steps[1:] {
		switch st := s.Step.(type) {
		case *pbv1.Path_Step_Attribute:
			fp = fp.AtName(st.Attribute)
		case *pbv1.Path_Step_Key:
			fp = fp.AtMapKey(st.Key)
		case *pbv1.Path_Step_Index:
			fp = fp.AtListIndex(int(st.Index))
		}
	}
	return fp, true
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
