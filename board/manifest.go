package board

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A board version is one commit of the board branch of syntaxir/bench. Its tree holds one capture:
// board.json, RESULTS.md, figures.json, the raw result files under results/, and manifest.json,
// which lists every other file of the commit with its SHA-256. SyntaxIR's site/benchmarks.json pins
// the commit and the manifest's SHA-256, so that a reader of the pin can check every file it
// downloads, whatever the download path.

// ManifestName is the path of the manifest in a board commit.
const ManifestName = "manifest.json"

// RequiredFiles are the files that every board commit holds besides the manifest.
var RequiredFiles = []string{"board.json", "RESULTS.md", "figures.json"}

// Manifest is the content of manifest.json.
type Manifest struct {
	// Schema is the schema version of the commit's board.json.
	Schema   int    `json:"schema"`
	SyntaxIR Commit `json:"syntaxir"`
	Harness  Commit `json:"harness"`
	// Files are every file of the commit but the manifest, sorted by path.
	Files []File `json:"files"`
}

// File is a file of a board commit.
type File struct {
	// Path is relative to the root of the commit, slash-separated and clean.
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// Pin is the content of SyntaxIR's site/benchmarks.json: the board commit that the site draws.
type Pin struct {
	Repository     string `json:"repository"`
	Commit         string `json:"commit"`
	ManifestSHA256 string `json:"manifestSHA256"`
}

// PinRepository is the repository of the board branch.
const PinRepository = "https://github.com/syntaxir/bench"

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// strictDecode decodes data into v, refusing unknown fields and trailing data.
func strictDecode(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("trailing data")
	}
	return nil
}

// DecodeManifest reads manifest.json strictly and validates it.
func DecodeManifest(data []byte) (*Manifest, error) {
	var m Manifest
	if err := strictDecode(data, &m); err != nil {
		return nil, fmt.Errorf("manifest: %w", err)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// Validate checks the manifest: the schema version, full commits, and a list of files whose paths
// are relative, clean, slash-separated, unique and sorted, that holds the required files and not
// the manifest itself, each with a SHA-256 and a size.
func (m *Manifest) Validate() error {
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf("manifest: "+format, args...)) }
	if m.Schema != SchemaVersion {
		fail("schema %d, want %d", m.Schema, SchemaVersion)
	}
	for name, c := range map[string]Commit{"syntaxir": m.SyntaxIR, "harness": m.Harness} {
		if !sha1Hex.MatchString(c.Commit) || c.Repository == "" {
			fail("%s: want a repository and a full SHA-1, got %q %q", name, c.Repository, c.Commit)
		}
	}
	seen := map[string]bool{}
	for i, f := range m.Files {
		if err := checkPath(f.Path); err != nil {
			fail("files[%d]: %v", i, err)
		}
		if f.Path == ManifestName {
			fail("files[%d]: the manifest lists itself", i)
		}
		if seen[f.Path] {
			fail("files[%d]: duplicate path %q", i, f.Path)
		}
		seen[f.Path] = true
		if !sha256Hex.MatchString(f.SHA256) {
			fail("%s: sha256 %q is not 64 lowercase hexadecimal digits", f.Path, f.SHA256)
		}
		if f.Bytes < 0 {
			fail("%s: negative size", f.Path)
		}
	}
	if !slices.IsSortedFunc(m.Files, func(a, b File) int { return strings.Compare(a.Path, b.Path) }) {
		fail("files are not sorted by path")
	}
	for _, r := range RequiredFiles {
		if !seen[r] {
			fail("missing %s", r)
		}
	}
	return errors.Join(errs...)
}

// checkPath refuses a path that is empty, absolute, not clean, or that has an empty, "." or ".."
// element or a backslash.
func checkPath(p string) error {
	switch {
	case p == "":
		return errors.New("empty path")
	case strings.HasPrefix(p, "/"):
		return fmt.Errorf("absolute path %q", p)
	case strings.Contains(p, `\`):
		return fmt.Errorf("path %q has a backslash", p)
	}
	for _, e := range strings.Split(p, "/") {
		if e == "" || e == "." || e == ".." {
			return fmt.Errorf("path %q has the element %q", p, e)
		}
	}
	if path.Clean(p) != p {
		return fmt.Errorf("path %q is not clean", p)
	}
	return nil
}

// Check reports whether data is the content of the manifest's file at p.
func (m *Manifest) Check(p string, data []byte) error {
	for _, f := range m.Files {
		if f.Path != p {
			continue
		}
		if int64(len(data)) != f.Bytes {
			return fmt.Errorf("%s: %d bytes, the manifest says %d", p, len(data), f.Bytes)
		}
		if got := Digest(data); got != f.SHA256 {
			return fmt.Errorf("%s: sha256 %s, the manifest says %s", p, got, f.SHA256)
		}
		return nil
	}
	return fmt.Errorf("%s: not in the manifest", p)
}

// Digest returns the SHA-256 of data in lowercase hexadecimal.
func Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// NewManifest lists every regular file under dir but the manifest, with its digest and size. It
// refuses any other kind of file (a symbolic link, for one), and the result must still pass
// Validate.
func NewManifest(dir string, syntaxir, harness Commit) (*Manifest, error) {
	m := &Manifest{Schema: SchemaVersion, SyntaxIR: syntaxir, Harness: harness, Files: []File{}}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: not a regular file", p)
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == ManifestName {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		m.Files = append(m.Files, File{Path: rel, SHA256: Digest(data), Bytes: int64(len(data))})
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(m.Files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return m, m.Validate()
}

// Encode writes a manifest or a pin as its file holds it: indented, with a final newline.
func Encode(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// DecodePin reads site/benchmarks.json strictly and validates it.
func DecodePin(data []byte) (*Pin, error) {
	var p Pin
	if err := strictDecode(data, &p); err != nil {
		return nil, fmt.Errorf("pin: %w", err)
	}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return &p, nil
}

// Validate checks that the pin names the board repository, a full commit and a manifest digest.
func (p *Pin) Validate() error {
	var errs []error
	if p.Repository != PinRepository {
		errs = append(errs, fmt.Errorf("pin: repository %q, want %q", p.Repository, PinRepository))
	}
	if !sha1Hex.MatchString(p.Commit) {
		errs = append(errs, fmt.Errorf("pin: commit %q is not a full SHA-1", p.Commit))
	}
	if !sha256Hex.MatchString(p.ManifestSHA256) {
		errs = append(errs, fmt.Errorf("pin: manifestSHA256 %q is not a SHA-256", p.ManifestSHA256))
	}
	return errors.Join(errs...)
}
