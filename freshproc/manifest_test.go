package freshproc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/syntaxir/bench/internal/journal"
	"github.com/syntaxir/bench/internal/probe"
)

// TestSweepManifestNamesTheBuildFlags pins that a sweep's journal names the build flags of its
// runners and their profile, and that a journal of a manifest without them is not resumed.
func TestSweepManifestNamesTheBuildFlags(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GOFLAGS", "")
	profile := "off"
	manifest := func() string {
		m, err := sweepManifest(Corpus{Name: "c"}, "sweep", root, profile, "a", "b", DefaultCaps, time.Second, "", "")
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	plain := manifest()
	profile = "sha256:1"
	if manifest() == plain {
		t.Errorf("manifest %q does not name the profile", plain)
	}
	profile = "off"
	script := filepath.Join(root, filepath.FromSlash(probe.BuildFlagsScript))
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("echo -trimpath\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	trimmed := manifest()
	if !strings.Contains(trimmed, ` goflags="-trimpath" `) || trimmed == plain {
		t.Errorf("manifests %q and %q do not tell the build flags apart", plain, trimmed)
	}
	old := strings.Replace(trimmed, ` goflags="-trimpath"`, "", 1)
	path := filepath.Join(t.TempDir(), "journal.jsonl")
	j, _, _, err := journal.Open(path, old, false)
	if err != nil {
		t.Fatal(err)
	}
	j.Close()
	if j, _, _, err := journal.Open(path, trimmed, false); err == nil {
		j.Close()
		t.Error("a journal of a manifest without the build flags is resumed")
	}
}
