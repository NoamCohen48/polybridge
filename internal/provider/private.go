package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// The provider's private state lives under one framework private-state key.
// Terraform stores it with the resource instance and never shows it.
const privateKey = "polybridge"

// The framework's ProviderData type is internal; these are its methods.
type (
	privateGetter interface {
		GetKey(context.Context, string) ([]byte, diag.Diagnostics)
	}
	privateSetter interface {
		SetKey(context.Context, string, []byte) diag.Diagnostics
	}
)

func getPrivate(ctx context.Context, diags *diag.Diagnostics, p privateGetter) []byte {
	b, d := p.GetKey(ctx, privateKey)
	diags.Append(d...)
	return b
}

// setPrivate stores the private state a response returned. A nil value means
// the response left it unset: keep what is stored. Empty removes it.
func (r *polyResource) setPrivate(ctx context.Context, diags *diag.Diagnostics, p privateSetter, rpc string, value []byte) {
	if value == nil {
		return
	}
	if len(value) > 0 && !json.Valid(value) {
		diags.AddError(r.title("Invalid private state returned by the provider"),
			fmt.Sprintf("%s for resource %q returned private state that is not valid JSON.", rpc, r.def.name))
		return
	}
	diags.Append(p.SetKey(ctx, privateKey, value)...)
}
