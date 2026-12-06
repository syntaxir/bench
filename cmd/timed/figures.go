package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// SyntaxIR's documents quote figures of the performance board (boardgen.Figures), so that they say
// what the pinned board version says. A document marks a quoted figure
//
//	<!-- fig:NAME -->0.44–0.61×<!-- /fig -->
//
// board build computes every figure from the version's board.json and writes figures.json, which
// lists the value of each by its name, and go run ./cmd/timed pin copies it into a SyntaxIR checkout
// and rewrites the text between the markers with the value of figure NAME. A test of SyntaxIR's
// site checks that every marked text equals the value of its figure in the copy, and that every
// marker names a figure.
var figureMarker = regexp.MustCompile(`<!-- fig:([a-z0-9-]+) -->(.*?)<!-- /fig -->`)

// figuresFile is the format of figures.json: the value of every figure by its name.
type figuresFile struct {
	Figures map[string]string `json:"figures"`
}

// encodeFigures returns the contents of figures.json for the values of the figures.
func encodeFigures(values map[string]string) ([]byte, error) {
	data, err := json.MarshalIndent(figuresFile{Figures: values}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// decodeFigures reads the contents of figures.json.
func decodeFigures(data []byte) (map[string]string, error) {
	var f figuresFile
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&f); err != nil {
		return nil, fmt.Errorf("figures.json: %w", err)
	}
	if len(f.Figures) == 0 {
		return nil, fmt.Errorf("figures.json lists no figures")
	}
	return f.Figures, nil
}

// figureDocuments lists the documents of a SyntaxIR checkout that may quote figures: README.md and
// the Markdown files of docs/.
func figureDocuments(root string) ([]string, error) {
	docs := []string{filepath.Join(root, "README.md")}
	err := filepath.WalkDir(filepath.Join(root, "docs"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".md") {
			docs = append(docs, path)
		}
		return nil
	})
	return docs, err
}

// applyFigures sets the text of every figure marker in the documents to the value of its figure. It
// returns the documents whose markers were stale, and writes them when write is set. A marker
// that names no figure, or a figure that this run lacks, is an error.
func applyFigures(root string, values map[string]string, write bool) (stale []string, err error) {
	docs, err := figureDocuments(root)
	if err != nil {
		return nil, err
	}
	for _, path := range docs {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var bad []string
		out := figureMarker.ReplaceAllStringFunc(string(data), func(m string) string {
			sub := figureMarker.FindStringSubmatch(m)
			v, ok := values[sub[1]]
			if !ok {
				bad = append(bad, sub[1])
				return m
			}
			return "<!-- fig:" + sub[1] + " -->" + v + "<!-- /fig -->"
		})
		if len(bad) > 0 {
			rel, _ := filepath.Rel(root, path)
			return nil, fmt.Errorf("%s quotes figures that the results do not give: %s", rel, strings.Join(bad, ", "))
		}
		if out == string(data) {
			continue
		}
		rel, _ := filepath.Rel(root, path)
		stale = append(stale, rel)
		if write {
			if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
				return nil, err
			}
		}
	}
	return stale, nil
}
