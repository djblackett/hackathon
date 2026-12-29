package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/analyzecmd"
)

// papers is a folder with one text in two formats, and three filled-in forms.
func papers(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	put := func(name string, b []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, ext := range []string{"docx", "rtf"} {
		b, err := os.ReadFile("../../internal/doctext/testdata/survey." + ext)
		if err != nil {
			t.Fatal(err)
		}
		put("f"+ext, b)
	}
	for i, v := range [][4]string{{"Ada Fenwick", "4711", "120.00", "3 May 2026"}, {"Peter Falk", "4712", "88.50", "9 June 2026"}, {"Ivo Brandt", "4713", "1,410.25", "11 July 2026"}} {
		put("form"+string(rune('a'+i))+".txt", []byte("Parking permit of the harbour town. Name of the holder: "+v[0]+". Number of the permit: "+v[1]+
			". The holder may leave one car behind the old boat shed on working days. Fee paid at the counter: "+v[2]+" and valid until "+v[3]+
			". Please keep this paper behind the front window where the warden can read it, and return it when you move away."))
	}
	return dir
}

func TestRelateTextFromTheCommandLine(t *testing.T) {
	dir := papers(t)
	journal := filepath.Join(t.TempDir(), "journal")
	out, err := capture(t, "relate", "--text", "--quiet", "--journal", journal, dir)
	if err != nil {
		t.Fatal(err, out)
	}
	for _, want := range []string{"2 files with the same words", "as docx, rtf [proven]", "read as the same document in another format [possible]", "3 documents of one form", "from-journal=0", "No file was changed"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	out, err = capture(t, "relate", "--text", "--quiet", "--json", "--journal", journal, dir)
	var r struct {
		Complete bool
		TextScan struct{ Read, Reused int }
		Texts    []struct{ Files []string }
	}
	if err != nil || json.Unmarshal([]byte(out), &r) != nil || !r.Complete || r.TextScan.Reused != 5 || r.TextScan.Read != 0 || len(r.Texts) != 1 {
		t.Errorf("%v %+v", err, r)
	}
	if out, err = capture(t, "relate", "--quiet", dir); err != nil || strings.Contains(out, "text") {
		t.Errorf("without the flag: %v\n%s", err, out)
	}
}

func TestRelateRefusesFlagsWithoutUse(t *testing.T) {
	dir := papers(t)
	for _, x := range [][]string{{"--max-text", "3"}, {"--memory", "100"}, {"--journal", "x"}, {"--text", "--memory", "10"}, {"--text", "--max-text", "0"}, {"--text", "--max-entries", "4"}} {
		if out, err := capture(t, append(append([]string{"relate", "--quiet"}, x...), dir)...); err == nil {
			t.Errorf("%q was accepted\n%s", x, out)
		}
	}
	out, err := capture(t, "relate", "--quiet", "--text", "--budget", "1ns", dir)
	var incomplete analyzecmd.Incomplete
	if !errors.As(err, &incomplete) || !strings.Contains(out, "incomplete:") {
		t.Errorf("a run out of time gave %v\n%s", err, out)
	}
}
