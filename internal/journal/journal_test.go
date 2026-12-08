package journal

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestJournal writes atoms and notes, reopens the journal after a stop that cut its last line
// short, and checks that the whole lines come back in order and that the cut line is gone before
// the next atom follows it.
func TestJournal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "j.jsonl")
	j, atoms, notes, err := Open(path, "m=1", false)
	if err != nil || len(atoms) != 0 || len(notes) != 0 {
		t.Fatalf("a new journal: %q %q %v", atoms, notes, err)
	}
	for _, l := range []string{"# window: w1", "a", "b"} {
		if err := j.Append(l); err != nil {
			t.Fatal(err)
		}
	}
	if err := j.Append("two\nlines"); err == nil {
		t.Error("a line of two lines was appended")
	}
	j.Close()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"cut`)
	f.Close()

	j, atoms, notes, err = Open(path, "m=1", false)
	if err != nil || !slices.Equal(atoms, []string{"a", "b"}) || !slices.Equal(notes, []string{"# window: w1"}) {
		t.Fatalf("reopened: %q %q %v", atoms, notes, err)
	}
	if err := j.Append("c"); err != nil {
		t.Fatal(err)
	}
	j.Close()
	if data, _ := os.ReadFile(path); string(data) != "# manifest: m=1\n# window: w1\na\nb\nc\n" {
		t.Errorf("the journal:\n%s", data)
	}
}

// TestJournalManifest checks that a journal of another manifest is refused and left as it is, and
// that fresh starts it over.
func TestJournalManifest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "j.jsonl")
	j, _, _, err := Open(path, "m=1", false)
	if err != nil {
		t.Fatal(err)
	}
	j.Append("a")
	j.Close()
	if _, _, _, err := Open(path, "m=2", false); !errors.Is(err, ErrMismatch) {
		t.Errorf("another manifest: %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "# manifest: m=1\na\n" {
		t.Errorf("the refused journal changed:\n%s", data)
	}
	j, atoms, _, err := Open(path, "m=2", true)
	if err != nil || len(atoms) != 0 {
		t.Fatalf("fresh: %q %v", atoms, err)
	}
	j.Close()
	if data, _ := os.ReadFile(path); string(data) != "# manifest: m=2\n" {
		t.Errorf("the fresh journal:\n%s", data)
	}
	if _, _, _, err := Open(path, "m\n3", false); err == nil {
		t.Error("a manifest of two lines was accepted")
	}
}

// TestWriteFile checks that WriteFile replaces a file whole and leaves no temporary file.
func TestWriteFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "results.txt")
	for _, s := range []string{"first\n", "second\n"} {
		if err := WriteFile(path, []byte(s)); err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(path); string(data) != s {
			t.Errorf("%s: %q, want %q", path, data, s)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("the directory holds %d files", len(entries))
	}
}

// TestCollapse appends an atom of a key a second time, as a resumed part does when it tries a
// failed atom again, and checks that Collapse keeps the last atom of each key in the place of the
// first, keeps the notes in their places, and leaves the journal open for appending.
func TestCollapse(t *testing.T) {
	key := func(a string) string { return a[:1] }
	if got := LastPerKey([]string{"a1", "b1", "c1", "a2", "b2"}, key); !slices.Equal(got, []string{"a2", "b2", "c1"}) {
		t.Errorf("LastPerKey = %q", got)
	}
	path := filepath.Join(t.TempDir(), "j.jsonl")
	j, _, _, err := Open(path, "m=1", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range []string{"a1", "# window: w1", "b1", "# window: w2", "a2"} {
		if err := j.Append(l); err != nil {
			t.Fatal(err)
		}
	}
	if err := j.Collapse(func(a string) (string, error) { return key(a), nil }); err != nil {
		t.Fatal(err)
	}
	if err := j.Append("# ended"); err != nil {
		t.Fatal(err)
	}
	j.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "# manifest: m=1\na2\n# window: w1\nb1\n# window: w2\n# ended\n"; string(data) != want {
		t.Errorf("collapsed:\n%s", data)
	}
}
