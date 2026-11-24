package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

type fakePrivate map[string][]byte

func (f fakePrivate) SetKey(_ context.Context, k string, v []byte) diag.Diagnostics {
	if len(v) == 0 {
		delete(f, k)
	} else {
		f[k] = v
	}
	return nil
}

func TestSetPrivate(t *testing.T) {
	r := &polyResource{def: &resourceDef{name: "thing"}}
	ctx := context.Background()
	store := fakePrivate{privateKey: []byte(`{"etag":"1"}`)}
	var d diag.Diagnostics

	r.setPrivate(ctx, &d, store, "ReadResource", nil) // unset: keep
	if string(store[privateKey]) != `{"etag":"1"}` || d.HasError() {
		t.Fatalf("unset should keep: %s %v", store[privateKey], d)
	}
	r.setPrivate(ctx, &d, store, "UpdateResource", []byte(`{"etag":"2"}`))
	if string(store[privateKey]) != `{"etag":"2"}` {
		t.Fatalf("not replaced: %s", store[privateKey])
	}
	r.setPrivate(ctx, &d, store, "UpdateResource", []byte("not json"))
	if !d.HasError() || string(store[privateKey]) != `{"etag":"2"}` {
		t.Fatalf("invalid JSON should be rejected and not stored: %v", d)
	}
	d = nil
	r.setPrivate(ctx, &d, store, "ReadResource", []byte{})
	if _, ok := store[privateKey]; ok || d.HasError() {
		t.Fatalf("empty should remove: %v", d)
	}
}
