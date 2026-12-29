package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/doctext"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/parts/partstest"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
)

func texts() RelateScan { return RelateScan{Text: true, TextLimits: doctext.Defaults, Workers: 4} }

// library is one text in several formats, a part of it, and files that hold
// no text.
func library(t *testing.T) string {
	dir := t.TempDir()
	survey := func(ext string) []byte {
		b, err := os.ReadFile("../doctext/testdata/survey." + ext)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	put(t, dir, map[string][]byte{
		"a/f001":       survey("docx"),
		"b/f002":       survey("odt"),
		"b/copy":       survey("odt"),
		"c/f003":       survey("pdf"),
		"c/photo.jpg":  noisyJPEG(t, 1),
		"c/data.json":  []byte(`{"a": 1}`),
		"d/note":       []byte("Buy milk"),
		"d/locked":     partstest.Locked(partstest.E("word/document.xml", []byte("<w/>"))),
		"d/other.html": []byte("<html><body><p>" + strings.Repeat("Nothing here has anything to do with rivers. ", 9) + "</p></body></html>"),
	})
	return dir
}

func textTold(t *testing.T, dir string, r Relations) (out []string) {
	t.Helper()
	names := map[string]string{}
	for _, f := range r.Files {
		rel, _ := filepath.Rel(dir, f.Path)
		names[f.ID] = filepath.ToSlash(rel)
	}
	for _, g := range r.Texts {
		line := "same " + g.Same
		for _, id := range g.Files {
			line += " " + names[id]
		}
		out = append(out, line)
	}
	for _, x := range r.Relations {
		out = append(out, names[x.From]+" "+string(x.Type)+" "+names[x.To])
	}
	return out
}

func TestTextFindsOneTextInSeveralFormats(t *testing.T) {
	dir := library(t)
	before := tree(t, dir)
	r := relateFolder(t, texts(), dir)
	want := []string{"same characters a/f001 b/copy", "a/f001 overlaps-text c/f003"}
	if got := textTold(t, dir, r); !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if !slices.Equal(before, tree(t, dir)) {
		t.Error("the files changed")
	}
	if !r.Complete || r.Versions["text"] == "" || r.TextScan == nil || r.TextScan.Read != 7 {
		t.Errorf("complete %v %q, versions %v, scan %+v", r.Complete, r.Incomplete, r.Versions, r.TextScan)
	}
	why := map[string]bool{}
	for _, g := range r.TextScan.Gaps {
		why[string(g.Outcome)] = true
	}
	if !why["encrypted"] || !why["unsupported"] {
		t.Errorf("gaps %+v", r.TextScan.Gaps)
	}
	again := relateFolder(t, texts(), dir)
	again.Millis = r.Millis
	a, _ := json.Marshal(r)
	b, _ := json.Marshal(again)
	if !bytes.Equal(a, b) {
		t.Error("two runs differ")
	}
	for _, secret := range []string{"Fenwick", "fenwick", "FS-2291", "northern", `"prints"`, `"strict"`, `"slot`} {
		if bytes.Contains(a, []byte(secret)) {
			t.Errorf("the report holds %q", secret)
		}
	}
}

func TestWithoutTheFlagNothingIsSaidAboutTexts(t *testing.T) {
	b, _ := json.Marshal(relateFolder(t, RelateScan{Workers: 4}, library(t)))
	for _, word := range []string{`"text`, `"templates`, "same-text"} {
		if bytes.Contains(b, []byte(word)) {
			t.Errorf("the default report mentions %q", word)
		}
	}
}

func TestSignaturesAreKeptOnlyInTheJournal(t *testing.T) {
	dir := library(t)
	path := filepath.Join(t.TempDir(), "journal")
	run := func() Relations {
		j, err := vlm.OpenJournal(path)
		if err != nil {
			t.Fatal(err)
		}
		defer j.Close()
		c := texts()
		c.Journal = j
		return relateFolder(t, c, dir)
	}
	first, second := run(), run()
	if first.TextScan.Reused != 0 || second.TextScan.Read != 0 || second.TextScan.Reused != first.TextScan.Read {
		t.Errorf("first %+v, second %+v", first.TextScan, second.TextScan)
	}
	first.TextScan, second.TextScan, second.Millis = nil, nil, first.Millis
	a, _ := json.Marshal(first)
	b, _ := json.Marshal(second)
	if !bytes.Equal(a, b) {
		t.Error("kept signatures give another report")
	}
	kept, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(kept, []byte("text|")) || bytes.Contains(kept, []byte("Fenwick")) || bytes.Contains(kept, []byte("fenwick")) {
		t.Error("the journal holds no signatures, or text")
	}
	if st, _ := os.Stat(path); st.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("others can read the journal: %v", st.Mode())
	}
	// Signatures of older rules are passed over and made again.
	old := bytes.ReplaceAll(kept, []byte("text-1 "), []byte("text-0 "))
	_ = os.WriteFile(path, old, 0o600)
	if third := run(); third.TextScan.Read == 0 {
		t.Errorf("signatures of other rules were used: %+v", third.TextScan)
	}
}

func TestOlderSignaturesAreCounted(t *testing.T) {
	dir := library(t)
	j, _ := vlm.OpenJournal("")
	_ = j.Keep("text|text-0 old|read-0|abc", relate.Text{Scheme: "text-0"})
	c := texts()
	c.Journal = j
	if r := relateFolder(t, c, dir); r.TextScan.OtherRules != 1 {
		t.Errorf("%+v", r.TextScan)
	}
}

func TestRecognisedTextComesFromTheJournalOfAnalyze(t *testing.T) {
	dir := t.TempDir()
	text := strings.Repeat("The keeper counted eleven grey herons beside the lower lock this morning. ", 3) + "Nobody else had been there since Tuesday and the gate was still shut."
	page := noisyJPEG(t, 5)
	put(t, dir, map[string][]byte{"scan.jpg": page, "typed.txt": []byte(text)})
	j, _ := vlm.OpenJournal("")
	reading := evidence.Reading{Outcome: evidence.ReadText}
	for i, l := range strings.SplitAfter(text, ". ") {
		reading.Regions = append(reading.Regions, evidence.TextRegion{Order: i, Text: l})
	}
	if err := j.Keep("read|some engine|"+fmt.Sprintf("%x", sha256.Sum256(page)), kept{Reading: &reading}); err != nil {
		t.Fatal(err)
	}
	c := texts()
	c.Journal = j
	r := relateFolder(t, c, dir)
	if len(r.Relations) != 1 || r.Relations[0].Type != relate.SameText || r.Relations[0].Strength != relate.Possible || r.TextScan.Recognised != 1 {
		t.Errorf("%q, %+v", textTold(t, dir, r), r.TextScan)
	}
}

func TestTextSaysWhatItDidNotRead(t *testing.T) {
	dir := library(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, err := Relate(ctx, []string{dir}, texts())
	if err != nil {
		t.Fatal(err)
	}
	if r.Complete {
		t.Error("a cancelled run is called complete")
	}
	c := texts()
	c.TextLimits.Text = 100
	if r = relateFolder(t, c, dir); r.Complete || !slices.ContainsFunc(r.Incomplete, func(s string) bool { return strings.HasPrefix(s, "texts, ") }) {
		t.Errorf("incomplete %q", r.Incomplete)
	}
}

func TestTextAndDamagedWorkTogether(t *testing.T) {
	c := texts()
	c.Damaged = true
	r := relateFolder(t, c, library(t))
	if !r.Complete || len(r.Texts) != 1 {
		t.Errorf("complete %v %q, %d texts", r.Complete, r.Incomplete, len(r.Texts))
	}
}
