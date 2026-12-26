package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syntaxir/bench/internal/probe"
)

func TestUseBuildFlags(t *testing.T) {
	head := t.TempDir()
	t.Setenv("GOFLAGS", "-mod=mod -p=2")
	if got, err := useBuildFlags(head); err != nil || got != "-mod=mod" {
		t.Errorf("a checkout without the script: %q %v, want -mod=mod", got, err)
	}
	script := filepath.Join(head, filepath.FromSlash(probe.BuildFlagsScript))
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("echo \"$GOFLAGS -trimpath\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := useBuildFlags(head); err != nil || got != "-mod=mod -trimpath" {
		t.Errorf("a checkout with the script: %q %v, want -mod=mod -trimpath", got, err)
	}
	if got := os.Getenv("GOFLAGS"); got != "-mod=mod -p=2 -trimpath" {
		t.Errorf("GOFLAGS: %q", got)
	}
}

// TestArmBuildSettings builds one package with and without -trimpath and checks that arms built alike
// are recorded and arms built differently are refused.
func TestArmBuildSettings(t *testing.T) {
	src := t.TempDir()
	for name, content := range map[string]string{"go.mod": "module p\n\ngo 1.27\n", "p_test.go": "package p\n"} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	build := func(name string, flags ...string) string {
		out := filepath.Join(t.TempDir(), name)
		cmd := exec.Command("go", append(append([]string{"test", "-c", "-o", out}, flags...), ".")...)
		cmd.Dir = src
		cmd.Env = append(os.Environ(), "GOFLAGS=", "GOWORK=off")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, b)
		}
		return out
	}
	trimmed, plain := build("a", "-trimpath"), build("b")
	arms := []string{armHead, armBase}
	off := func(string, string) (string, error) { return "off", nil }
	lines, err := armBuildSettings(arms, map[string]map[string]string{armHead: {"p": trimmed}, armBase: {"p": trimmed}}, off, nil)
	if err != nil || len(lines) != 1 || !strings.Contains(lines[0], "p [head, base] ") || !strings.Contains(lines[0], "-trimpath=true") {
		t.Errorf("arms built alike: %q %v", lines, err)
	}
	if _, err := armBuildSettings(arms, map[string]map[string]string{armHead: {"p": trimmed}, armBase: {"p": plain}}, off, nil); err == nil || !strings.Contains(err.Error(), "differ") {
		t.Errorf("arms built differently: %v, want a refusal", err)
	}
}
