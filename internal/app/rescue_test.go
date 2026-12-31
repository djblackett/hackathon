package app

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/salvage"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

const tinyJPEG = "\xff\xd8\xff\xe0\x00\x04ab\xff\xd9"

type stored struct{ name, data string }

// cutArchive is a ZIP file without its directory.
func cutArchive(t *testing.T, all ...stored) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, e := range all {
		w, err := z.Create(e.name)
		if err == nil {
			_, err = w.Write([]byte(e.data))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()[:bytes.Index(b.Bytes(), []byte("PK\x01\x02"))]
}

func written(t *testing.T, dir string) (out []string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			p, err = filepath.Rel(dir, p)
			out = append(out, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

type rescueCase struct {
	in, out string
	files   map[string][]byte
}

func rescueFiles(t *testing.T, files map[string][]byte) rescueCase {
	t.Helper()
	dir := t.TempDir()
	c := rescueCase{filepath.Join(dir, "in"), filepath.Join(dir, "out"), files}
	for n, b := range files {
		p := filepath.Join(c.in, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for n, b := range files {
			if now, err := os.ReadFile(filepath.Join(c.in, n)); err != nil || !bytes.Equal(now, b) {
				t.Errorf("the source %s was changed: %v", n, err)
			}
		}
		if found := written(t, c.in); len(found) != len(files) {
			t.Errorf("files appeared beside the sources: %v", found)
		}
	})
	return c
}

func (c rescueCase) run(t *testing.T, s RecoverScan) Rescue {
	t.Helper()
	s.Workers = 2
	r, err := Recover(t.Context(), []string{c.in}, s)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func states(r Rescue) (out []string) {
	for _, s := range r.Sources {
		for _, a := range s.Artifacts {
			out = append(out, string(a.State))
		}
	}
	return out
}

func damagedSet(t *testing.T) map[string][]byte {
	whole, content := paper("Harbour Safety Review")
	return map[string][]byte{
		"plans.zip":  cutArchive(t, stored{"trip/photo.jpg", tinyJPEG}, stored{"../../etc/pass wd.txt", "one"}, stored{"pass wd.txt", "two"}, stored{"C:\\x\\run.exe", "MZ not run"}, stored{"empty/", ""}),
		"paper.pdf":  whole[:content],
		"whole.pdf":  whole,
		"letter.txt": []byte("A letter that is complete."),
	}
}

func TestRecoverPreviewWritesNothing(t *testing.T) {
	c := rescueFiles(t, damagedSet(t))
	r := c.run(t, RecoverScan{})
	if _, err := os.Lstat(c.out); !os.IsNotExist(err) {
		t.Error("a preview made a folder")
	}
	if len(r.Sources) != 2 || !r.Complete || r.Output != "" || r.Tally.Files != 4 {
		t.Fatalf("%+v", r)
	}
	for _, s := range states(r) {
		if s != string(ArtifactPlanned) {
			t.Errorf("state %q in a preview", s)
		}
	}
	for _, s := range r.Sources {
		for _, a := range s.Artifacts {
			if a.File == "" || a.Bytes == 0 || a.Completeness == "" || a.Check == "" || a.Procedure == "" || a.SHA256 != "" {
				t.Errorf("%+v", a)
			}
		}
	}
}

func TestRecoverExportsWithAManifest(t *testing.T) {
	c := rescueFiles(t, damagedSet(t))
	plan := c.run(t, RecoverScan{})
	r := c.run(t, RecoverScan{Output: c.out})
	if !r.Complete || r.Tally.Failed != 0 || r.Tally.Written != 5 {
		t.Fatalf("%+v %v", r.Tally, r.Incomplete)
	}
	listed := []string{RescueReport}
	for i, s := range r.Sources {
		b, err := os.ReadFile(filepath.Join(c.out, s.Folder, ManifestName))
		if err != nil {
			t.Fatal(err)
		}
		var m Manifest
		if err := json.Unmarshal(b, &m); err != nil || m.Schema != ManifestSchema || m.Source.SHA256 != digest(c.files[filepath.Base(s.Path)]) || m.Source.Path != s.Path || len(m.Source.Artifacts) != len(s.Artifacts) {
			t.Fatalf("%v %+v", err, m)
		}
		listed = append(listed, filepath.Join(s.Folder, ManifestName))
		for j, a := range s.Artifacts {
			if a.File != plan.Sources[i].Artifacts[j].File || s.Folder != plan.Sources[i].Folder {
				t.Errorf("the preview promised %s, not %s", plan.Sources[i].Artifacts[j].File, a.File)
			}
			listed = append(listed, filepath.Join(s.Folder, a.File))
			got, err := os.ReadFile(filepath.Join(c.out, s.Folder, a.File))
			if err != nil || digest(got) != a.SHA256 || int64(len(got)) != a.Bytes || a.State != ArtifactWritten || m.Source.Artifacts[j].SHA256 != a.SHA256 {
				t.Errorf("%v %+v", err, a)
			}
			if !utils.ValidName(a.File) || strings.ContainsAny(a.File, "/\\") {
				t.Errorf("unsafe name %q", a.File)
			}
			switch a.Part {
			case "trip/photo.jpg":
				if string(got) != tinyJPEG || filepath.Ext(a.File) != ".jpg" || a.Kind != "picture" || !strings.HasPrefix(a.Expected, "crc32 ") {
					t.Errorf("%+v", a)
				}
			case "C:\\x\\run.exe":
				if filepath.Ext(a.File) != ".bin" {
					t.Errorf("a program kept its extension: %s", a.File)
				}
			}
		}
	}
	slices.Sort(listed)
	if on := written(t, c.out); len(on) != len(listed) {
		t.Errorf("the folder holds %v, not %v", on, listed)
	}
}

func TestRecoveredTextIsMarkedAsDerived(t *testing.T) {
	whole, content := paper("Harbour Safety Review", "Harbour Closing Plan")
	c := rescueFiles(t, map[string][]byte{"paper.pdf": whole[:content]})
	r := c.run(t, RecoverScan{Output: c.out})
	if len(r.Sources) != 1 || len(r.Sources[0].Artifacts) != 1 {
		t.Fatalf("%+v", r)
	}
	s := r.Sources[0]
	a := s.Artifacts[0]
	b, _ := os.ReadFile(filepath.Join(c.out, s.Folder, a.File))
	if a.Kind != KindText || !strings.Contains(a.Procedure, "derived") || a.Completeness != CompletePartly || !strings.Contains(string(b), "Harbour Closing Plan") {
		t.Fatalf("%+v %s", a, b)
	}
	lines := strings.Split(string(b), "\n")
	old := false
	for _, x := range a.Sections {
		text := strings.Join(lines[x.From-1:x.To], "\n")
		if x.Old {
			old = strings.Contains(text, "Harbour Safety Review")
		} else if strings.Contains(text, "Harbour Safety Review") {
			t.Error("text that was replaced is not marked")
		}
	}
	if !old {
		t.Errorf("%+v", a.Sections)
	}
}

func TestRecoverRefusesADestination(t *testing.T) {
	c := rescueFiles(t, map[string][]byte{"plans.zip": cutArchive(t, stored{"a.txt", "one"})})
	here := t.TempDir()
	if err := os.Symlink(here, filepath.Join(here, "link")); err != nil {
		t.Skip(err)
	}
	for name, out := range map[string]string{"existing": here, "inside the sources": filepath.Join(c.in, "new"), "through a link": filepath.Join(here, "link", "new"), "no folder above it": filepath.Join(here, "a", "b"), "device": filepath.Join(here, "con")} {
		if _, err := Recover(t.Context(), []string{c.in}, RecoverScan{Workers: 1, Output: out}); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if left := written(t, here); len(left) > 1 {
		t.Errorf("%v", left)
	}
}

func TestRecoverIsDeterministicAndKeepsCopiesOnce(t *testing.T) {
	z := cutArchive(t, stored{"a/x.txt", "one"}, stored{"b/x.txt", "two"}, stored{"A-X.txt", "three"}, stored{"a/x.txt", "four"})
	c := rescueFiles(t, map[string][]byte{"1.zip": z, "2/copy.zip": z})
	first := c.run(t, RecoverScan{Output: c.out})
	if len(first.Sources) != 1 || len(first.Sources[0].Copies) != 1 || first.Tally.Written != 4 {
		t.Fatalf("%+v", first)
	}
	seen := map[string]bool{}
	for _, a := range first.Sources[0].Artifacts {
		if k := strings.ToLower(a.File); seen[k] {
			t.Errorf("two files are called %s", a.File)
		} else {
			seen[k] = true
		}
	}
	second := c.run(t, RecoverScan{Output: c.out + "2"})
	a, _ := json.Marshal(first.Sources)
	b, _ := json.Marshal(second.Sources)
	if !bytes.Equal(a, b) {
		t.Errorf("%s\n%s", a, b)
	}
}

// meddler stands between the export and the parser process.
type meddler struct {
	rescuer
	before func(path, dir string) error
}

func (m meddler) Extract(ctx context.Context, path, digest, dir string, l salvage.Limits, w []salvage.Want) ([]salvage.Extracted, error) {
	if err := m.before(path, dir); err != nil {
		return nil, err
	}
	return m.rescuer.Extract(ctx, path, digest, dir, l, w)
}

func meddle(t *testing.T, before func(path, dir string) error) {
	was := newRescuer
	newRescuer = func() rescuer { return meddler{was(), before} }
	t.Cleanup(func() { newRescuer = was })
}

func TestRecoverWhenOneFileFails(t *testing.T) {
	meddle(t, func(path, dir string) error {
		if filepath.Base(path) == "bad.zip" {
			_ = os.WriteFile(filepath.Join(dir, "part-000000"), []byte("half"), 0o600)
			return errors.New("the parser had to be stopped")
		}
		return nil
	})
	c := rescueFiles(t, map[string][]byte{"bad.zip": cutArchive(t, stored{"a.txt", "one"}), "good.zip": cutArchive(t, stored{"b.txt", "two"})})
	r := c.run(t, RecoverScan{Output: c.out})
	if r.Complete || r.Tally.Written != 1 || r.Tally.Failed != 1 {
		t.Fatalf("%+v", r)
	}
	for _, f := range written(t, c.out) {
		if strings.Contains(f, "partial") || strings.Contains(f, "part-0") {
			t.Errorf("unfinished work was left: %s", f)
		}
	}
	for _, s := range r.Sources {
		if a := s.Artifacts[0]; filepath.Base(s.Path) == "bad.zip" && (a.State != ArtifactFailed || a.Why == "" || a.SHA256 != "") {
			t.Errorf("%+v", a)
		}
	}
}

func TestRecoverNoticesAChangedSource(t *testing.T) {
	z := cutArchive(t, stored{"a.txt", "one"})
	c := rescueFiles(t, map[string][]byte{"a.zip": z})
	meddle(t, func(path, _ string) error { return os.WriteFile(path, append(slices.Clone(z), 'x'), 0o600) })
	r := c.run(t, RecoverScan{Output: c.out})
	if r.Complete || r.Tally.Written != 0 || !strings.Contains(r.Sources[0].Artifacts[0].Why, "changed") {
		t.Errorf("%+v", r)
	}
	if err := os.WriteFile(filepath.Join(c.in, "a.zip"), z, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRecoverNeverReplacesWhatAppears(t *testing.T) {
	c := rescueFiles(t, map[string][]byte{"a.zip": cutArchive(t, stored{"a.txt", "one"}, stored{"b.txt", "two"})})
	plan := c.run(t, RecoverScan{}).Sources[0]
	at := filepath.Join(c.out, plan.Folder, plan.Artifacts[0].File)
	meddle(t, func(_, _ string) error { return os.WriteFile(at, []byte("someone else's"), 0o600) })
	r := c.run(t, RecoverScan{Output: c.out})
	if b, _ := os.ReadFile(at); string(b) != "someone else's" {
		t.Errorf("a file was replaced: %q", b)
	}
	if got := states(r); r.Complete || !slices.Equal(got, []string{string(ArtifactFailed), string(ArtifactWritten)}) {
		t.Errorf("%v", got)
	}
}

func TestRecoverStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	meddle(t, func(path, _ string) error {
		if filepath.Base(path) == "b.zip" {
			cancel()
			return ctx.Err()
		}
		return nil
	})
	c := rescueFiles(t, map[string][]byte{"a.zip": cutArchive(t, stored{"a.txt", "one"}), "b.zip": cutArchive(t, stored{"b.txt", "two"}), "c.zip": cutArchive(t, stored{"c.txt", "three"})})
	r, err := Recover(ctx, []string{c.in}, RecoverScan{Workers: 1, Output: c.out})
	if err != nil || r.Complete || r.Tally.Written != 1 || r.Tally.Failed != 1 || len(r.Sources) != 3 {
		t.Fatalf("%v %+v", err, r)
	}
	if on := written(t, c.out); len(on) != 3 { // one part, its manifest and the report
		t.Errorf("%v", on)
	}
}

func TestRecoverLeavesSpaceOnTheDisk(t *testing.T) {
	c := rescueFiles(t, map[string][]byte{"a.zip": cutArchive(t, stored{"a.txt", "one"})})
	r := c.run(t, RecoverScan{Output: c.out, Disk: func(context.Context, string) int { return 100 }})
	if r.Complete || r.Tally.Written != 0 || !strings.Contains(r.Sources[0].Artifacts[0].Why, "space") {
		t.Errorf("%+v", r)
	}
}

func TestRecoverKinds(t *testing.T) {
	whole := packedParts(t, "word/document.xml", `<w:document xmlns:w="w"><w:p><w:r><w:t>Harbour Safety Review</w:t></w:r></w:p></w:document>`, "word/media/image1.jpeg", tinyJPEG, "word/embeddings/table.xlsx", "PK\x03\x04 and more")
	c := rescueFiles(t, map[string][]byte{"a.docx": whole[:bytes.Index(whole, []byte("PK\x01\x02"))]})
	if r := c.run(t, RecoverScan{Kinds: []string{KindText}}); len(r.Sources) != 1 || len(r.Sources[0].Artifacts) != 1 || r.Sources[0].Artifacts[0].Kind != KindText {
		t.Errorf("%+v", r.Sources)
	}
	some, all := c.run(t, RecoverScan{}), c.run(t, RecoverScan{Kinds: Kinds})
	if n, m := len(some.Sources[0].Artifacts), len(all.Sources[0].Artifacts); n >= m || len(some.Sources[0].Left) == 0 {
		t.Errorf("%d and %d artifacts, left %+v", n, m, some.Sources[0].Left)
	}
	if _, err := Recover(t.Context(), []string{c.in}, RecoverScan{Workers: 1, Kinds: []string{"programs"}}); err == nil {
		t.Error("an unknown kind was accepted")
	}
}

func TestExportedNamesKeepTheEndOfAPath(t *testing.T) {
	for id, want := range map[string]string{"word/media/image1.jpeg": "word-media-image1.jpg", strings.Repeat("a long folder name ", 9) + "/docs/LICENSE": "docs-license.bin", "a/" + strings.Repeat("x", 90) + ".txt": strings.Repeat("x", 60) + ".txt"} {
		format := ""
		if strings.HasSuffix(want, "jpg") {
			format = "jpeg"
		}
		if got := artifactName(id, format, 1); got != want {
			t.Errorf("%q gives %q, not %q", id, got, want)
		}
	}
}

func TestExportedNamesAreSafeEverywhere(t *testing.T) {
	for id, format := range map[string]string{"../../x": "jpeg", "con.txt": "", "aux": "png", "a\x00b\x1b[31m.txt": "", "naïve 報告.docx": "zip", strings.Repeat("a/", 500) + "b.pdf": "pdf", "..": "", "x.exe": "", "NUL .": "", "a:b|c?.csv": ""} {
		n := artifactName(id, format, 77)
		if !utils.ValidName(n) || strings.ContainsAny(n, " /\\") || len(n) > 80 {
			t.Errorf("%q gives %q", id, n)
		}
	}
}

func TestOnlyApprovedPartsAreWritten(t *testing.T) {
	c := rescueFiles(t, damagedSet(t))
	seen := c.run(t, RecoverScan{})
	zip := filepath.Join(c.in, "plans.zip")
	var file string
	for _, s := range seen.Sources {
		if s.Path == zip {
			file = s.Artifacts[0].File
		}
	}
	run := func(name string, a []Approved) Rescue {
		t.Helper()
		r, err := Recover(t.Context(), []string{c.in}, RecoverScan{Output: c.out + name, Workers: 2, Approved: a})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := run("1", []Approved{{Path: zip, SHA256: digest(c.files["plans.zip"]), Files: []string{file}}})
	if !r.Complete || r.Tally.Written != 1 || r.Tally.Artifacts != 1 || len(r.Sources) != 1 || !slices.ContainsFunc(r.Sources[0].Left, func(l Leftover) bool { return l.Why == notApproved && l.Count > 0 }) {
		t.Fatalf("%+v", r)
	}
	if got := written(t, c.out+"1"); len(got) != 3 { // the part, its manifest and the report
		t.Errorf("%q", got)
	}
	for name, a := range map[string]Approved{
		"2": {Path: zip, SHA256: digest([]byte("other")), Files: []string{file}}, "3": {Path: zip, SHA256: digest(c.files["plans.zip"]), Files: []string{file, "elsewhere.txt"}},
		"4": {Path: filepath.Join(c.in, "gone.zip"), SHA256: digest(c.files["plans.zip"]), Files: []string{file}},
	} {
		r := run(name, []Approved{a})
		want := 0
		if name == "3" {
			want = 1
		}
		if r.Complete || r.Tally.Written != want {
			t.Errorf("%s: %+v", name, r)
		}
	}
	if _, err := Recover(t.Context(), []string{c.in}, RecoverScan{Output: c.out + "5", Workers: 2, Approved: []Approved{}}); err == nil {
		t.Error("an approval of nothing started an export")
	}
	if _, err := os.Lstat(c.out + "5"); !os.IsNotExist(err) {
		t.Error("a folder was made for nothing")
	}
}
