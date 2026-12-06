package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/syntaxir/bench/board"
)

// pin moves the board version that a SyntaxIR checkout quotes: site/benchmarks.json pins one commit of
// the board branch with the SHA-256 of its manifest, site/figures.json copies the commit's
// figures.json, and the marked figures of the checkout's documents take its values. The checkout's
// changes are then one commit. SyntaxIR's site downloads and checks the same files.

// Paths of the pin and of the copy of the figures in a SyntaxIR checkout.
const (
	pinFile     = "site/benchmarks.json"
	figuresCopy = "site/figures.json"
)

// fullCommit is the form of the commit of a pin.
var fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// pinCmd pins a board version in a SyntaxIR checkout. It downloads the commit's manifest, board.json
// and figures.json from the repository's raw files, checks the two against the manifest, refuses a
// board that does not validate or names other commits than the manifest, or that lacks a figure the
// checkout quotes, and only then writes the pin, the copy of the figures and the quoted figures. A board version holds only a valid capture:
// board build refuses parts measured on battery, under -force or rejected by their A/A geomean.
func pinCmd(args []string) error {
	fl := flag.NewFlagSet("pin", flag.ExitOnError)
	mainDir := fl.String("main", "", "the SyntaxIR checkout to pin the board version in (required)")
	commit := fl.String("commit", "", "the full commit of the board version on the board branch (required)")
	raw := fl.String("raw", "https://raw.githubusercontent.com/syntaxir/bench", "the address of the raw files of "+board.PinRepository+", by commit")
	fl.Parse(args)
	if *mainDir == "" {
		return errors.New("-main names the SyntaxIR checkout to pin the board version in")
	}
	if !fullCommit.MatchString(*commit) {
		return fmt.Errorf("-commit %q: want the full commit of a board version", *commit)
	}
	base := strings.TrimSuffix(*raw, "/") + "/" + *commit + "/"
	manifest, err := download(base + board.ManifestName)
	if err != nil {
		return err
	}
	m, err := board.DecodeManifest(manifest)
	if err != nil {
		return err
	}
	files := map[string][]byte{}
	for _, name := range []string{"board.json", "figures.json"} {
		data, err := download(base + name)
		if err != nil {
			return err
		}
		if err := m.Check(name, data); err != nil {
			return err
		}
		files[name] = data
	}
	b, err := board.Decode(files["board.json"]) // which validates the board
	if err != nil {
		return fmt.Errorf("board.json: %w", err)
	}
	if b.Run.SyntaxIR != m.SyntaxIR || b.Run.Harness != m.Harness {
		return errors.New("board.json and the manifest name different commits")
	}
	values, err := decodeFigures(files["figures.json"])
	if err != nil {
		return err
	}
	pin, err := board.Encode(board.Pin{Repository: board.PinRepository, Commit: *commit, ManifestSHA256: board.Digest(manifest)})
	if err != nil {
		return err
	}
	// Every figure that the checkout quotes must be in the version before anything is written, so
	// that a refused pin leaves the checkout as it was.
	if _, err := applyFigures(*mainDir, values, false); err != nil {
		return err
	}
	for path, content := range map[string][]byte{pinFile: pin, figuresCopy: files["figures.json"]} {
		full := filepath.Join(*mainDir, filepath.FromSlash(path))
		if err := os.WriteFile(full, content, 0o644); err != nil {
			return err
		}
		fmt.Println("wrote", full)
	}
	stale, err := applyFigures(*mainDir, values, true)
	if err != nil {
		return err
	}
	for _, path := range stale {
		fmt.Println("updated the figures in", path)
	}
	return nil
}

// download returns the body of a URL.
func download(url string) ([]byte, error) {
	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}
