package provider

import (
	"strings"
	"testing"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
	"github.com/NoamCohen48/polybridge/internal/manifest"
)

func TestCheckIdentity(t *testing.T) {
	m := &manifest.Manifest{Provider: manifest.Provider{Name: "hello", Version: "0.3.0"},
		Runtime: manifest.Runtime{Adapter: "exec", Params: map[string]manifest.StringList{"command": {"python3", "-m", "hello"}}}, Source: "/x/polybridge.yaml"}
	cases := map[string]struct {
		name, version, want string
	}{
		"match":            {"hello", "0.3.0", ""},
		"child says none":  {"", "", ""},
		"other version":    {"hello", "0.2.0", "Terraform is using hello 0.3.0, but `exec -- python3 -m hello` started hello 0.2.0"},
		"other provider":   {"github", "0.3.0", `this is the "hello" provider, but`},
		"only version set": {"", "0.2.0", "version mismatch"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := checkIdentity(m, &pbv1.GetSchemaResponse{ProviderName: tc.name, ProviderVersion: tc.version})
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
	unversioned := *m
	unversioned.Provider.Version = ""
	if err := checkIdentity(&unversioned, &pbv1.GetSchemaResponse{ProviderVersion: "9.9.9"}); err != nil {
		t.Fatalf("a manifest without a version accepts any: %v", err)
	}
}
