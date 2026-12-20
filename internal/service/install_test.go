package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveInstallPathsRequiresExistingConfig(t *testing.T) {
	_, err := ResolveInstallPaths(filepath.Join(t.TempDir(), "missing.toml"), "", DefaultRefresh)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestResolveInstallPathsAbsolutizesConfig(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "igdmap.toml")
	if err := os.WriteFile(cfg, []byte("[[mapping]]\nip = \"192.168.1.10\"\nport = 80\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	spec, err := ResolveInstallPaths(cfg, "eth0", DefaultRefresh)
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(spec.ConfigPath) || !filepath.IsAbs(spec.Executable) {
		t.Fatalf("paths are not absolute: %+v", spec)
	}
	if spec.Interface != "eth0" {
		t.Fatalf("interface %q", spec.Interface)
	}
}

func TestInstallRequiresElevation(t *testing.T) {
	if IsElevated() {
		t.Skip("test requires a non-elevated process")
	}
	dir := t.TempDir()
	cfg := filepath.Join(dir, "igdmap.toml")
	if err := os.WriteFile(cfg, []byte("[[mapping]]\nip = \"192.168.1.10\"\nport = 80\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	spec, err := ResolveInstallPaths(cfg, "", DefaultRefresh)
	if err != nil {
		t.Fatal(err)
	}
	err = Install(spec)
	if err == nil {
		t.Fatal("expected elevation error")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "root") && !strings.Contains(strings.ToLower(err.Error()), "administrator") {
		t.Fatalf("unclear elevation error: %v", err)
	}
}
