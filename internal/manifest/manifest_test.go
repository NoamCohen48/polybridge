package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddrFromPluginPath(t *testing.T) {
	a, ok := AddrFromPluginPath("/w/.terraform/providers/polybridge.local/polybridge/hello/0.1.0/linux_amd64/terraform-provider-hello_v0.1.0")
	if !ok || a != (Addr{"polybridge.local", "polybridge", "hello", "0.1.0"}) {
		t.Fatalf("got %+v %v", a, ok)
	}
	for _, p := range []string{
		"/usr/local/bin/terraform-provider-hello",                        // not in the plugin layout
		"/p/h/n/other/0.1.0/linux_amd64/terraform-provider-hello_v0.1.0", // name doesn't match the binary
	} {
		if _, ok := AddrFromPluginPath(p); ok {
			t.Errorf("%s: want no address", p)
		}
	}
}

func TestLoadFromStore(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EnvConfigDir, filepath.Join(dir, "config"))
	t.Setenv(EnvManifest, "")
	exe := filepath.Join(dir, "plugins", "polybridge.local", "polybridge", "hello", "0.1.0", "linux_amd64", "terraform-provider-hello_v0.1.0")

	if _, err := Load(exe); err == nil || !strings.Contains(err.Error(), "is not installed on this machine") {
		t.Fatalf("want not-installed error, got %v", err)
	}
	store := Addr{"polybridge.local", "polybridge", "hello", "0.1.0"}.StorePath(filepath.Join(dir, "config"))
	if err := os.MkdirAll(filepath.Dir(store), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store, []byte("provider: {name: hello}\nruntime: {adapter: exec, params: {command: [x]}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Load(exe)
	if err != nil || m.Runtime.Params["command"][0] != "x" {
		t.Fatalf("got %+v, %v", m, err)
	}
}
