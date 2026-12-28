// Package vision suggests what a picture shows, using a local image model.
//
// Pictures are decoded in disposable worker processes and reduced to a small
// raster. A separate optional program turns rasters into feature vectors. This
// package compares each vector with a fixed vocabulary, abstains when nothing
// stands out, and composes a description. The model cannot generate text, so
// every word comes from vocabulary.json. Nothing here uses the network.
package vision

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
)

//go:embed pack.json
var shipped []byte

// concept is one entry of the vocabulary. Concepts of one facet form a tree.
type concept struct {
	ID      string `json:"id"`
	Facet   string `json:"facet"` // medium, subject or scene
	In      string `json:"in"`    // the broader concept
	Name    string `json:"name"`
	Use     string `json:"use"`     // "silent" is never said, "broad" only when alone
	Depicts bool   `json:"depicts"` // a medium whose content is worth describing

	above []int // itself first, then ever broader ones
	below []int // itself and everything narrower
	rival []int // the same facet without its own branch
}

func (c concept) leaf() bool { return len(c.below) == 1 }

// ModelFile is one accepted copy of the image model.
type ModelFile struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// pack holds what evaluation/vision/pack.py computed from the vocabulary.
type pack struct {
	Model         string      `json:"model"`
	Vocabulary    string      `json:"vocabulary"`
	VocabularySHA string      `json:"vocabularySHA256"`
	Files         []ModelFile `json:"files"`
	Side          int         `json:"side"`
	Mean          float64     `json:"mean"`
	Deviation     float64     `json:"deviation"`
	Output        string      `json:"output"`
	Dimension     int         `json:"dimension"`
	Weights       [4]float64  `json:"weights"`
	List          float64     `json:"list"` // least score for a label
	Say           float64     `json:"say"`  // least score for a word in a name
	Concepts      []concept   `json:"concepts"`
	Background    []float64   `json:"background"`
	Vectors       []byte      `json:"vectors"` // one signed byte per axis

	unit [][]float32
}

var loadPack = sync.OnceValues(func() (*pack, error) { return parsePack(shipped) })

func parsePack(b []byte) (*pack, error) {
	p := &pack{}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(p); err != nil {
		return nil, fmt.Errorf("label pack: %w", err)
	}
	n := len(p.Concepts)
	if n == 0 || p.Dimension <= 0 || len(p.Vectors) != n*p.Dimension || len(p.Background) != n || p.Side <= 0 {
		return nil, errors.New("label pack: sizes do not match")
	}
	at := map[string]int{}
	for i, c := range p.Concepts {
		if _, twice := at[c.ID]; twice {
			return nil, fmt.Errorf("label pack: %s is listed twice", c.ID)
		}
		at[c.ID] = i
		for id := c.ID; id != ""; id = p.Concepts[at[id]].In {
			// Broader concepts come first, which also rules out a cycle.
			if j, ok := at[id]; !ok || p.Concepts[j].Facet != c.Facet {
				return nil, fmt.Errorf("label pack: %s has no valid parent", c.ID)
			}
			p.Concepts[i].above = append(p.Concepts[i].above, at[id])
			p.Concepts[at[id]].below = append(p.Concepts[at[id]].below, i)
		}
		v := make([]float32, p.Dimension)
		for k, x := range p.Vectors[i*p.Dimension:][:p.Dimension] {
			v[k] = float32(int8(x))
		}
		if !normalise(v) {
			return nil, fmt.Errorf("label pack: %s has no vector", c.ID)
		}
		p.unit = append(p.unit, v)
	}
	for i := range p.Concepts {
		c := &p.Concepts[i]
		for j, d := range p.Concepts {
			if d.Facet == c.Facet && !slices.Contains(c.above, j) && !slices.Contains(d.above, i) {
				c.rival = append(c.rival, j)
			}
		}
	}
	return p, nil
}

// normalise scales v to unit length. It returns false for unusable vectors.
func normalise(v []float32) bool {
	sum := 0.0
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if !(sum > 0) || math.IsInf(sum, 0) {
		return false
	}
	k := float32(1 / math.Sqrt(sum))
	for i := range v {
		v[i] *= k
	}
	return true
}

// Setup explains how to install the optional parts. It is the only place that
// mentions a download, and the program never performs one.
func Setup(dir string) string {
	p, err := loadPack()
	if err != nil {
		return err.Error()
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Local image recognition is optional. Put three files into %s:\n", dir)
	fmt.Fprintf(&b, "  1. %s, built with: go build -C workers/vision -o %q .\n", workerName(), join(dir, workerName()))
	fmt.Fprintf(&b, "  2. %s from ONNX Runtime 1.23 or later (MIT licence): https://github.com/microsoft/onnxruntime/releases\n", libraryName())
	for i, f := range p.Files {
		lead := "  3."
		if i > 0 {
			lead = "     or"
		}
		fmt.Fprintf(&b, "%s %s (%d MB, Apache-2.0): %s\n     SHA-256 %s\n", lead, f.Name, f.Bytes/1_000_000, f.URL, f.SHA256)
	}
	return b.String()
}
