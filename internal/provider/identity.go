package provider

import (
	"context"
	"fmt"
	"path/filepath"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
	"github.com/NoamCohen48/polybridge/internal/adapter"
	"github.com/NoamCohen48/polybridge/internal/child"
	"github.com/NoamCohen48/polybridge/internal/manifest"
)

// checkIdentity fails when the child says it is a different provider, or a
// different version, than the one Terraform installed. Without this, a
// command like `python3 -m hello_provider` silently runs whatever version
// happens to be installed while the lock file claims another.
func checkIdentity(m *manifest.Manifest, resp *pbv1.GetSchemaResponse) error {
	cmd := adapter.Describe(m.Runtime)
	if got, want := resp.GetProviderName(), m.Provider.Name; got != "" && want != "" && got != want {
		return fmt.Errorf("polybridge: this is the %q provider, but `%s` started the %q provider. Check how it is installed%s",
			want, cmd, got, manifestNote(m, " in "))
	}
	if got, want := resp.GetProviderVersion(), m.Provider.Version; got != "" && want != "" && got != want {
		name := m.Provider.Name
		return fmt.Errorf("polybridge: version mismatch: Terraform is using %s %s, but `%s` started %s %s.\n\n"+
			"Make it run %s %s (e.g. pin the package or image version), or install %s %s instead "+
			"(polybridge add %s --version %s ...) and use that version in required_providers.%s",
			name, want, cmd, name, got, name, want, name, got, name, got, manifestNote(m, "\nManifest: "))
	}
	return nil
}

// manifestNote names the manifest file behind m, after prefix. It is empty when m
// didn't come from a file, as during `polybridge add`'s check.
func manifestNote(m *manifest.Manifest, prefix string) string {
	if !filepath.IsAbs(m.Source) {
		return ""
	}
	return prefix + m.Source
}

// Info describes a provider found by Probe.
type Info struct {
	Name, Version          string // as reported by the provider; empty when it doesn't say
	Resources, DataSources []string
}

// Probe starts the child described by m, checks its schema builds and that it
// matches m's name and version (where both sides say), and stops it again.
func Probe(ctx context.Context, m *manifest.Manifest) (Info, error) {
	c, err := child.Start(ctx, m)
	if err != nil {
		return Info{}, err
	}
	defer c.Stop()
	if _, err := build(ctx, c.Schema); err != nil {
		return Info{}, fmt.Errorf("polybridge: the schema returned by GetSchema is invalid: %w", err)
	}
	if err := checkIdentity(m, c.Schema); err != nil {
		return Info{}, err
	}
	info := Info{Name: c.Schema.GetProviderName(), Version: c.Schema.GetProviderVersion()}
	for name := range c.Schema.GetSchema().GetResources() {
		info.Resources = append(info.Resources, name)
	}
	for name := range c.Schema.GetSchema().GetDataSources() {
		info.DataSources = append(info.DataSources, name)
	}
	return info, nil
}
