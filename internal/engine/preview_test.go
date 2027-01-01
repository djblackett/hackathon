package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/contain"
	"github.com/djblackett/bootdev-hackathon/internal/engine/enginetest/corpus"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/parts/partstest"
	"github.com/djblackett/bootdev-hackathon/internal/preview"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

// pretend makes this program a renderer when it is started under the name of
// one. What it does wrong depends on the name of the file.
func pretend() {
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if name != "pdftoppm" && name != "pdfinfo" {
		return
	}
	file := filepath.Base(os.Args[len(os.Args)-1])
	if name == "pdfinfo" {
		fmt.Print("Title: x\nPages: 7\nPages:          3\n")
		os.Exit(0)
	}
	kind, _, _ := strings.Cut(file, ".")
	page := func(w, h, n int) {
		fmt.Printf("P6\n%d %d\n255\n", w, h)
		_, _ = os.Stdout.Write(bytes.Repeat([]byte{200, 100, 50}, n))
	}
	switch kind {
	case "hang":
		time.Sleep(time.Minute)
	case "crash":
		page(40, 50, 100)
		os.Exit(3)
	case "flood":
		for range 1 << 12 {
			page(1000, 1000, 1000)
		}
	case "large":
		page(5000, 10, 50_000)
	case "short":
		page(40, 50, 1999)
	case "nothing":
	case "other":
		fmt.Print("<html><script>alert(1)</script>")
	case "warn":
		fmt.Fprintln(os.Stderr, "Syntax Error: something from the file")
		page(40, 50, 2000)
	default:
		page(40, 50, 2000)
	}
	os.Exit(0)
}

// shown scans files and opens what was found.
func shown(t *testing.T, files map[string][]byte) (*Catalog, place, func(name string) string) {
	t.Helper()
	dir := t.TempDir()
	p := place{files: filepath.Join(dir, "files"), w: At(filepath.Join(dir, "review"))}
	for name, b := range files {
		if err := os.MkdirAll(filepath.Dir(p.at(name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p.at(name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	path := os.Getenv("PATH")
	scanned(t, without(t), p, nil)
	t.Setenv("PATH", path)
	c, err := p.w.OpenCatalog()
	if err != nil {
		t.Fatal(err)
	}
	return c, p, func(name string) string {
		t.Helper()
		for _, f := range c.rows {
			if f.Path == p.at(name) {
				return f.ID
			}
		}
		t.Fatalf("%s is not in the review", name)
		return ""
	}
}

// Whatever a file holds, asking for a preview ends in time, changes nothing and
// gives a small new picture, plain text or a reason.
func TestHostileFilesArePreviewed(t *testing.T) {
	files := corpus.Hostile()
	c, p, id := shown(t, files)
	temporary := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, temporary)
	}
	sources, reports := digests(t, p.files), digests(t, p.w.Dir)
	for name := range files {
		t.Run(name, func(t *testing.T) {
			id := id(name)
			for kind, ask := range map[string]func() (Image, error){
				"picture": func() (Image, error) { return c.Picture(t.Context(), id, 200) },
				"page":    func() (Image, error) { return c.Page(t.Context(), id, 1, 200) },
			} {
				x, err := ask()
				var no Refusal
				if err != nil && !errors.As(err, &no) {
					t.Errorf("%s: %v", kind, err)
				}
				if err != nil {
					t.Logf("%s: %v", kind, err)
					continue
				}
				t.Logf("%s: %s %s %dx%d", kind, x.Status, x.Why, x.Width, x.Height)
				if x.Status == preview.None && (x.Why == "" || x.JPEG != nil) || x.Status != preview.Whole && x.Why == "" {
					t.Errorf("%s: %+v", kind, x)
				}
				if x.Status != preview.None {
					m, err := jpeg.Decode(bytes.NewReader(x.JPEG))
					if err != nil || max(m.Bounds().Dx(), m.Bounds().Dy()) > 200 {
						t.Errorf("%s: %v", kind, err)
					}
				}
			}
			x, err := c.Text(t.Context(), id)
			var no Refusal
			if err != nil && !errors.As(err, &no) {
				t.Errorf("text: %v", err)
			}
			if err == nil && (x.Status == ShowText) != (x.Text != "" || x.Pieces != nil) || len(x.Text) > mostExcerpt || x.Status == "none" && x.Why == "" {
				t.Errorf("text: %+v", x)
			}
			t.Logf("text: %v %s %s %q… %d bytes, %d pieces, %q", err, x.Status, x.Origin, x.Text[:min(len(x.Text), 40)], len(x.Text), len(x.Pieces), x.Limits)
		})
	}
	if x, err := c.Picture(t.Context(), id("moving.gif"), 200); err != nil || x.Frames != 300 || x.StoredWidth != 40 {
		t.Errorf("%v, %d pictures", err, x.Frames)
	}
	if x, err := c.Text(t.Context(), id("bomb.docx")); err != nil || x.Origin != Extracted || !x.Partial {
		t.Errorf("%v, %s", err, x.Origin)
	}
	if left := digests(t, temporary); len(left) != 0 || !mapsEqual(digests(t, p.files), sources) || !mapsEqual(digests(t, p.w.Dir), reports) {
		t.Errorf("something changed, or was left behind: %v", left)
	}
}

// A renderer that misbehaves gives a reason and no picture, and none is left.
func TestRendererIsNotTrusted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Poppler backend only")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	dir, files := t.TempDir(), map[string][]byte{}
	for _, name := range []string{"pdftoppm", "pdfinfo"} {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]preview.Status{"good": preview.Whole, "warn": preview.Partial, "crash": preview.None, "flood": preview.None, "large": preview.None, "short": preview.None, "nothing": preview.None, "other": preview.None}
	for name := range want {
		files[name+".pdf"] = corpus.PDF("0 0 300 200", "", 1)
	}
	files["hang.pdf"] = files["good.pdf"]
	c, _, id := shown(t, files)
	t.Setenv("PATH", t.TempDir())
	if x, err := c.Page(t.Context(), id("good.pdf"), 1, 100); err != nil || x.Status != preview.None || !strings.Contains(x.Why, "not installed") {
		t.Errorf("%v %+v", err, x)
	}
	t.Setenv("PATH", dir)
	for name, want := range want {
		x, err := c.Page(t.Context(), id(name+".pdf"), 2, 100)
		if err != nil || x.Status != want || x.Pages != 3 || want == preview.Whole && (x.Page != 2 || x.Width != 40) {
			t.Errorf("%s: %v %+v", name, err, x)
		}
	}
	if x, err := c.Page(t.Context(), id("good.pdf"), 4, 100); err != nil || x.Status != preview.None || x.Pages != 3 {
		t.Errorf("%v %+v", err, x)
	}
	ctx, stop := context.WithTimeout(t.Context(), time.Second)
	defer stop()
	begin := time.Now()
	if _, err := c.Page(ctx, id("hang.pdf"), 1, 100); !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
	if took := time.Since(begin); took > 5*time.Second {
		t.Errorf("a cancelled page took %s", took)
	}
	// On Windows a program that still runs can't be removed.
	if runtime.GOOS == "windows" {
		if err := os.Remove(filepath.Join(dir, "pdftoppm.exe")); err != nil {
			t.Errorf("the renderer still runs: %v", err)
		}
	}
}

func TestTextSaysWhereItComesFrom(t *testing.T) {
	c, p, id := shown(t, map[string][]byte{
		"note.txt": []byte("The harbour was quiet.\r\nNobody came."), "paper.pdf": corpus.PDF("0 0 300 200", "", 1),
		"long.txt": bytes.Repeat([]byte("The harbour was quiet. "), 10_000),
		"lost.pdf": corpus.PDF("0 0 300 200", "", 1)[:400],
	})
	for name, want := range map[string]Origin{"note.txt": Stored, "long.txt": Stored, "paper.pdf": TextLayer} {
		x, err := c.Text(t.Context(), id(name))
		if err != nil || x.Origin != want || x.Partial != (name == "long.txt") || x.Compared != WholeFile {
			t.Errorf("%s: %v %+v", name, err, x)
		}
	}
	x, err := c.Text(t.Context(), id("lost.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if x.Status != ShowText || (x.Origin != Fragments || !x.Partial || len(x.Limits) == 0) {
		t.Errorf("%+v", x)
	}
	// Recognised text comes from the report and is kept apart.
	b, err := os.ReadFile(p.w.File(app.NamesFile))
	if err != nil {
		t.Fatal(err)
	}
	var a app.Analysis
	if err := json.Unmarshal(b, &a); err != nil {
		t.Fatal(err)
	}
	for i := range a.Files {
		a.Files[i].Evidence = &app.Suggestion{FileEvidence: evidence.FileEvidence{Reading: &evidence.Reading{Regions: []evidence.TextRegion{{Page: 1, Text: "QUAYS"}, {Page: 1, Text: "and\u202E boats"}, {Page: 3, Text: " "}, {Page: 4, Text: "end"}}}}}
	}
	if err := utils.PrivateJSON(p.w.File(app.NamesFile), a, true); err != nil {
		t.Fatal(err)
	}
	if c, err = p.w.OpenCatalog(); err != nil {
		t.Fatal(err)
	}
	x, err = c.Text(t.Context(), id("note.txt"))
	if want := []Recognised{{1, "QUAYS\nand boats"}, {4, "end"}}; err != nil || !slices.Equal(x.Recognised, want) || x.Text != "The harbour was quiet.\nNobody came." || x.LeftOut != 1 {
		t.Errorf("%v %+v", err, x)
	}
}

func TestPlacesThatAreNotOpened(t *testing.T) {
	for path, want := range map[string]bool{
		`C:\Users\x\a.txt`: true, `c:/Users/x/a.txt`: true, `Z:\scans\über 1.pdf`: true, `C:\a`: true, `C:\aux-files\console.txt`: true,
		`\\server\share\a.txt`: false, `//server/share/a.txt`: false, `\\?\C:\a.txt`: false, `\\.\pipe\x`: false, `\??\C:\a`: false, `C:a.txt`: false, `C:\`: false, `a.txt`: false, `\a.txt`: false, `/home/a`: false, "": false,
		`C:\a.txt:stream`: false, `C:\x\..\a.txt`: false, `C:\x\.\a`: false, `C:\x\\a`: false, `C:\a.txt.`: false, `C:\a `: false, `C:\x\NUL`: false, `C:\x\com1.txt`: false, `C:\CON \a`: false, `C:\a*`: false, "C:\\a\x00b": false, `1:\a`: false,
	} {
		if got := onThisComputer(path, true); got != want {
			t.Errorf("Windows: %q: %t", path, got)
		}
	}
	for path, want := range map[string]bool{"/home/x/a.txt": true, "/home/x/a:b.txt": true, "/a/../b": false, "a": false, "/a//b": false, "//server/a": false, "/a\nb": false, "": false} {
		if got := onThisComputer(path, false); runtime.GOOS != "windows" && got != want {
			t.Errorf("Linux: %q: %t", path, got)
		}
	}
	// Nothing is asked of the system for such a path, so this takes no time.
	c, p, id := shown(t, map[string][]byte{"note.txt": []byte("The harbour was quiet.")})
	n := c.at[id("note.txt")]
	for _, path := range []string{`\\192.0.2.1\share\note.txt`, "//192.0.2.1/share/note.txt", p.at("note.txt") + "\x00"} {
		c.rows[n].Path = path
		begin := time.Now()
		if _, err := c.Text(t.Context(), c.rows[n].ID); err == nil || strings.Contains(err.Error(), "note") || time.Since(begin) > time.Second {
			t.Errorf("%q: %v after %s", path, err, time.Since(begin))
		}
	}
}

// A folder that became a link is not followed, wherever it leads.
func TestLinkedFoldersAreNotFollowed(t *testing.T) {
	c, p, id := shown(t, map[string][]byte{"a/b/note.txt": []byte("The harbour was quiet.")})
	if !straight(p.at("a/b/note.txt")) || !straight(p.at("a/missing/note.txt")) {
		t.Error("a folder passed for a link")
	}
	if err := os.Rename(p.at("a"), p.at("z")); err != nil {
		t.Fatal(err)
	}
	join(t, p.at("z"), p.at("a"))
	var no Refusal
	if x, err := c.Text(t.Context(), id("a/b/note.txt")); !errors.As(err, &no) || !strings.Contains(no.Why, "link") {
		t.Errorf("%v %+v", err, x)
	}
	if err := os.Remove(p.at("a")); err != nil {
		t.Fatal(err)
	}
}

// join makes a link to a folder, or on Windows a junction, which needs no
// privilege.
func join(t *testing.T, to, at string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", at, to).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return
	}
	if err := os.Symlink(to, at); err != nil {
		t.Fatal(err)
	}
}

// A file that changed, went away or became something else is never shown as the
// one that was analysed.
func TestExchangedFilesAreNotShown(t *testing.T) {
	note := []byte("The harbour was quiet.")
	for name, change := range map[string]func(t *testing.T, path string){
		"changed": func(t *testing.T, path string) { put(t, path, []byte("The harbour was QUIET.")) },
		"longer":  func(t *testing.T, path string) { put(t, path, append(bytes.Clone(note), '!')) },
		"gone":    func(t *testing.T, path string) { take(t, path) },
		"folder": func(t *testing.T, path string) {
			take(t, path)
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
		},
		"link": func(t *testing.T, path string) {
			put(t, path+"-2", note)
			take(t, path)
			if err := os.Symlink(path+"-2", path); err != nil {
				t.Skip("links need a privilege here")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			c, p, id := shown(t, map[string][]byte{"note.txt": note})
			change(t, p.at("note.txt"))
			var no Refusal
			if x, err := c.Text(t.Context(), id("note.txt")); !errors.As(err, &no) || strings.Contains(no.Why, "note.txt") {
				t.Errorf("%v %+v", err, x)
			}
			if x, err := c.Picture(t.Context(), id("note.txt"), 100); !errors.As(err, &no) {
				t.Errorf("%v %+v", err, x)
			}
		})
	}
	// While it is read.
	c, p, id := shown(t, map[string][]byte{"note.txt": note})
	s, err := c.source(t.Context(), id("note.txt"))
	if err != nil || s.still() != nil {
		t.Fatal(err, s.still())
	}
	put(t, p.at("new"), note)
	if err := os.Rename(p.at("new"), p.at("note.txt")); err != nil {
		t.Fatal(err)
	}
	if s.still() == nil {
		t.Error("a new file with the same words passed for the old one")
	}
}

func put(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func take(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

func TestContainedCatalog(t *testing.T) {
	t.Setenv("FILE_REVIEW_CONTAINED", "0")
	c, p, id := shown(t, map[string][]byte{"picture.jpg": picture(t), "note.txt": []byte("The harbour was quiet."), "paper.pdf": corpus.PDF("0 0 300 200", "", 2)})
	before := digests(t, p.files)
	for _, mode := range []string{"0", "1"} {
		t.Setenv("FILE_REVIEW_CONTAINED", mode)
		if runtime.GOOS != "windows" && mode == "1" && os.Getenv("CHECK_LANDLOCK") == "" {
			if _, e := contain.Inspect(p.at("note.txt")); e == nil {
				t.Skip("opt in to Landlock integration with CHECK_LANDLOCK=1")
			}
			if _, err := c.Picture(t.Context(), id("picture.jpg"), 200); err == nil {
				t.Fatal("unrestricted image")
			}
			if _, err := c.Text(t.Context(), id("note.txt")); err == nil {
				t.Fatal("unrestricted document")
			}
			return
		}
		for i := range 3 {
			start := time.Now()
			x, err := c.Picture(t.Context(), id("picture.jpg"), 200)
			if err != nil || len(x.JPEG) == 0 {
				t.Errorf("picture %v %s", err, x.Why)
			}
			pic := time.Since(start)
			start = time.Now()
			for _, name := range []string{"note.txt", "paper.pdf"} {
				a, err := c.Text(t.Context(), id(name))
				if err != nil || a.Text == "" {
					t.Errorf("%s: %v %s", name, err, a.Why)
				}
			}
			doc := time.Since(start)
			if runtime.GOOS != "windows" {
				t.Log("mode", mode, "picture", pic, "two texts", doc)
				if mode == "1" {
					if _, err := c.Page(t.Context(), id("paper.pdf"), 1, 300); err == nil {
						t.Fatal("uncontained Poppler")
					}
				}
			} else {
				exe, _ := os.Executable()
				if _, err := os.Stat(filepath.Join(filepath.Dir(exe), "ReviewPdf.exe")); err != nil {
					t.Log("PDF helper missing")
					continue
				}
				start = time.Now()
				x, err = c.Page(t.Context(), id("paper.pdf"), 1+i%2, 300)
				if err != nil || len(x.JPEG) == 0 {
					t.Errorf("page %v %s", err, x.Why)
				}
				t.Log("mode", mode, "image", pic, "two texts", doc, "page", time.Since(start))
			}
		}
	}
	if !reflect.DeepEqual(before, digests(t, p.files)) {
		t.Fatal("source changed")
	}
}

// The restricted readers hold the file in memory and open no path. What they
// show has to be what the ordinary ones show, for broken files too.
func TestContainedReadersShowTheSame(t *testing.T) {
	t.Setenv("FILE_REVIEW_CONTAINED", "1")
	if r := Containment(t.Context()); !r.Ready {
		t.Skip("no restricted readers here: ", r.Why)
	}
	t.Setenv("FILE_REVIEW_CONTAINED", "0")
	files := corpus.Ordinary()
	maps.Copy(files, corpus.Hostile())
	files["letter.docx"] = partstest.Docx("The harbour office writes again.")
	files["archive.zip"] = partstest.Zip(partstest.E("a.txt", []byte("one")))
	files["table.csv"] = []byte("harbour,ships\nnorth,3\n")
	files["old.rtf"] = []byte(`{\rtf1\ansi The harbour master.}`)
	c, p, id := shown(t, files)
	before := digests(t, p.files)
	same, refused := 0, 0
	for name := range files {
		key := id(name)
		t.Setenv("FILE_REVIEW_CONTAINED", "0")
		picture, pictureErr := c.Picture(t.Context(), key, 300)
		text, textErr := c.Text(t.Context(), key)
		t.Setenv("FILE_REVIEW_CONTAINED", "1")
		picture2, pictureErr2 := c.Picture(t.Context(), key, 300)
		text2, textErr2 := c.Text(t.Context(), key)
		if runtime.GOOS == "windows" {
			page2, err2 := c.Page(t.Context(), key, 1, 300)
			t.Setenv("FILE_REVIEW_CONTAINED", "0")
			page, err := c.Page(t.Context(), key, 1, 300)
			page2.Contained = false
			if fmt.Sprint(err) != fmt.Sprint(err2) || !reflect.DeepEqual(page, page2) {
				t.Errorf("%s: another page: %v, contained %v; %s %q, contained %s %q", name, err, err2, page.Status, page.Why, page2.Status, page2.Why)
			}
		}
		if (pictureErr == nil) != (pictureErr2 == nil) || (textErr == nil) != (textErr2 == nil) {
			t.Errorf("%s: picture %v, contained %v; text %v, contained %v", name, pictureErr, pictureErr2, textErr, textErr2)
			continue
		}
		if picture.Contained || text.Contained || pictureErr2 == nil && !picture2.Contained || textErr2 == nil && !text2.Contained {
			t.Errorf("%s: a preview does not say how it was made", name)
		}
		picture2.Contained, text2.Contained = false, false
		if !reflect.DeepEqual(picture, picture2) {
			t.Errorf("%s: another picture: %d and %d bytes, %q %q", name, len(picture.JPEG), len(picture2.JPEG), picture.Why, picture2.Why)
		}
		if text.Origin == Fragments || strings.HasPrefix(text2.Why, "Recovery of fragments") {
			refused++ // documented: contained mode has no reader for fragments
			if text2.Text != "" || len(text2.Pieces) > 0 || text2.Why == "" {
				t.Errorf("%s: fragments without a restricted reader: %+v", name, text2)
			}
			continue
		}
		if !reflect.DeepEqual(text, text2) {
			t.Errorf("%s: another text:\n%.300q\n%.300q", name, fmt.Sprint(text), fmt.Sprint(text2))
		}
		same++
	}
	t.Log("same", same, "without fragments", refused)
	if same < 20 || !reflect.DeepEqual(before, digests(t, p.files)) {
		t.Errorf("%d files compared, or a source changed", same)
	}
}
