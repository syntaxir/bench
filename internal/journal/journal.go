// Package journal keeps the finished atoms of a part of a capture durable, so that a capture that
// stops, by a crash, a kill or a lost window, resumes where it stopped instead of starting over.
//
// A journal is a file of lines: a manifest line first ("# manifest: ..."), which names what the
// atoms were measured with (the pins of the checkouts and the method's parameters), then one line
// per atom, each written whole and synced to the disk before the atom counts as done. A line that a
// stop cut short has no newline and is dropped when the journal is opened again, so its atom runs
// again. Lines that start with "#" are notes (an input, a window) and are kept apart from the atoms.
package journal

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrMismatch is returned by Open for a journal that was written with another manifest: its atoms
// measured something else, and a capture must not mix them with new ones.
var ErrMismatch = errors.New("the journal was written with another manifest")

// Journal is an open journal, appended to atom by atom.
type Journal struct {
	f    *os.File
	path string
}

// Open opens the journal at path for the manifest, creating it if it does not exist, and returns
// the atoms and the notes that it already holds, in their order. A journal of another manifest is
// refused (ErrMismatch) unless fresh, which starts it over, as does fresh for a journal of the same
// manifest.
func Open(path, manifest string, fresh bool) (j *Journal, atoms, notes []string, err error) {
	if strings.Contains(manifest, "\n") {
		return nil, nil, nil, fmt.Errorf("%s: a manifest of more than one line", path)
	}
	head := "# manifest: " + manifest + "\n"
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist) || fresh:
		data = nil
	case err != nil:
		return nil, nil, nil, err
	}
	if data != nil {
		if !bytes.HasPrefix(data, []byte(head)) {
			first, _, _ := strings.Cut(string(data), "\n")
			return nil, nil, nil, fmt.Errorf("%s: %w: it has %q, the capture %q; start it fresh to measure again",
				path, ErrMismatch, strings.TrimPrefix(first, "# manifest: "), manifest)
		}
		// Drop a last line that a stop cut short.
		data = data[:bytes.LastIndexByte(data, '\n')+1]
		for _, l := range strings.Split(strings.TrimSuffix(string(data[len(head):]), "\n"), "\n") {
			switch {
			case l == "":
			case strings.HasPrefix(l, "#"):
				notes = append(notes, l)
			default:
				atoms = append(atoms, l)
			}
		}
	} else {
		data = []byte(head)
	}
	// Rewrite the kept lines, so that a cut line is gone before new atoms follow it.
	if err := WriteFile(path, data); err != nil {
		return nil, nil, nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return nil, nil, nil, err
	}
	return &Journal{f: f, path: path}, atoms, notes, nil
}

// Append writes one atom, or a note when it starts with "#", and syncs it to the disk (os.File.Sync,
// which on darwin is F_FULLFSYNC).
func (j *Journal) Append(line string) error {
	if line == "" || strings.Contains(line, "\n") {
		return fmt.Errorf("%s: a journal line must be one non-empty line", j.path)
	}
	if _, err := j.f.WriteString(line + "\n"); err != nil {
		return err
	}
	return j.f.Sync()
}

// Close closes the journal.
func (j *Journal) Close() error { return j.f.Close() }

// Remove closes the journal and removes its file, once its atoms are saved elsewhere.
func (j *Journal) Remove() error {
	j.f.Close()
	return os.Remove(j.path)
}

// LastPerKey returns items with one item per key: the last of each key, in the place of the first.
// A part that resumes tries again the failed atoms that stopped it, and appends the new atom of a
// key after the old one; the new one replaces it, in the order in which the part runs its atoms.
func LastPerKey[T any](items []T, key func(T) string) []T {
	last := map[string]int{}
	for i, it := range items {
		last[key(it)] = i
	}
	if len(last) == len(items) {
		return items
	}
	out := make([]T, 0, len(last))
	seen := map[string]bool{}
	for _, it := range items {
		k := key(it)
		if !seen[k] {
			seen[k] = true
			out = append(out, items[last[k]])
		}
	}
	return out
}

// Collapse rewrites the journal with one atom per key (LastPerKey), its notes kept in their places,
// whole or not at all (WriteFile), so that a journal that is the part's output holds one outcome per
// key.
func (j *Journal) Collapse(key func(atom string) (string, error)) error {
	data, err := os.ReadFile(j.path)
	if err != nil {
		return err
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	keys := make([]string, len(lines))
	for i, l := range lines {
		if l == "" || strings.HasPrefix(l, "#") {
			keys[i] = fmt.Sprintf("#%d", i)
			continue
		}
		k, err := key(l)
		if err != nil {
			return fmt.Errorf("%s: %w", j.path, err)
		}
		keys[i] = "atom " + k
	}
	idx := make([]int, len(lines))
	for i := range idx {
		idx[i] = i
	}
	idx = LastPerKey(idx, func(i int) string { return keys[i] })
	if len(idx) == len(lines) {
		return nil
	}
	var b strings.Builder
	for _, i := range idx {
		b.WriteString(lines[i] + "\n")
	}
	if err := j.f.Close(); err != nil {
		return err
	}
	if err := WriteFile(j.path, []byte(b.String())); err != nil {
		return err
	}
	j.f, err = os.OpenFile(j.path, os.O_WRONLY|os.O_APPEND, 0)
	return err
}

// WriteFile writes data to path whole or not at all: to a temporary file first, synced, then
// renamed, and the rename synced with its directory.
func WriteFile(path string, data []byte) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}

// syncDir syncs a directory, so that a rename in it is on the disk.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
