package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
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

func chunk(kind string, data []byte) []byte {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	b = append(append(b, kind...), data...)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[4:]))
}

// pdf is a whole document of one page.
func pdf(box, more string) []byte {
	page := "BT /F1 24 Tf 20 100 Td (A survey of quiet harbours) Tj ET"
	b := []byte("%PDF-1.4\n")
	var at []int
	for i, x := range []string{
		"<</Type/Catalog/Pages 2 0 R" + more + ">>", "<</Type/Pages/Kids[3 0 R]/Count 1>>",
		"<</Type/Page/Parent 2 0 R/MediaBox[" + box + "]/Contents 4 0 R/Resources<</Font<</F1 5 0 R>>>>>>",
		fmt.Sprintf("<</Length %d>>stream\n%s\nendstream", len(page), page), "<</Type/Font/Subtype/Type1/BaseFont/Helvetica/Encoding/WinAnsiEncoding>>",
	} {
		at = append(at, len(b))
		b = fmt.Appendf(b, "%d 0 obj%s endobj\n", i+1, x)
	}
	index := len(b)
	b = append(b, "xref\n0 6\n0000000000 65535 f \n"...)
	for _, n := range at {
		b = fmt.Appendf(b, "%010d 00000 n \n", n)
	}
	return fmt.Appendf(b, "trailer<</Size 6/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", index)
}

func hostile(t *testing.T) map[string][]byte {
	t.Helper()
	whole := picture(t)
	m := image.NewPaletted(image.Rect(0, 0, 40, 40), color.Palette{color.Black, color.White})
	g := gif.GIF{}
	for range 300 {
		g.Image, g.Delay = append(g.Image, m), append(g.Delay, 1)
	}
	var moving, photo, bomb bytes.Buffer
	if err := gif.EncodeAll(&moving, &g); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, 300, 200)), nil); err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(&bomb)
	for name, n := range map[string]int{"[Content_Types].xml": 10, "word/document.xml": 300 << 20} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if name[0] == '[' {
			_, _ = io.WriteString(w, `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`)
			continue
		}
		_, _ = io.WriteString(w, `<w:document xmlns:w="x"><w:body><w:p><w:r><w:t>`)
		block := bytes.Repeat([]byte("a "), 1<<19)
		for range n >> 20 {
			_, _ = w.Write(block)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	head := func(w, h uint32) []byte {
		b := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, w), h)
		return append([]byte("\x89PNG\r\n\x1a\n"), chunk("IHDR", append(b, 8, 6, 0, 0, 0))...)
	}
	script := `<script>document.title="taken"; fetch("http://127.0.0.1:9/")</script>`
	return map[string][]byte{
		"empty.png": {}, "words.png": []byte("This is a plain note about the harbour."), "picture.txt": whole, "picture.pdf": whole,
		"cut.png": whole[:len(whole)/3], "cut.jpg": photo.Bytes()[:photo.Len()-40], "flipped.png": append(bytes.Clone(whole[:60]), bytes.Repeat([]byte{0xa5}, len(whole)-60)...),
		"enormous.png": append(head(60_000, 60_000), chunk("IDAT", []byte{0x78, 0x9c})...), "overflow.png": head(0xffffffff, 0xffffffff), "zero.png": head(0, 0),
		"moving.gif": moving.Bytes(), "drawing.svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)">` + script + `<text>A drawn harbour</text></svg>`),
		"page.html": []byte("<!doctype html><html><body onload=alert(1)>" + script + "<p>The harbour page</p></body></html>"),
		"bomb.docx": bomb.Bytes(), "deep.xml": []byte("<?xml version=\"1.0\"?>" + strings.Repeat("<a>", 200_000)), "entities.xml": []byte(`<?xml version="1.0"?><!DOCTYPE a [<!ENTITY b "` + strings.Repeat("c", 1000) + `"><!ENTITY d "` + strings.Repeat("&b;", 1000) + `"><!ENTITY x SYSTEM "file:///etc/passwd">]><a>` + strings.Repeat("&d;", 1000) + `&x;</a>`),
		"deep.json": []byte(strings.Repeat("[", 300_000)), "line.txt": bytes.Repeat([]byte("harbour "), 1<<19), "marks.txt": []byte("invoice \u202Efdp.exe\u202C and a\u0301" + strings.Repeat("\u0301", 5000) + " zero\u200Bwidth"),
		"sixteen.txt": append([]byte{0xff, 0xfe}, bytes.Repeat([]byte{'h', 0, 'i', 0, ' ', 0}, 200)...), "zeros.txt": append([]byte("A note"), make([]byte, 5000)...),
		"script.pdf": pdf("0 0 300 200", "/OpenAction<</S/JavaScript/JS(app.alert(1))>>"), "giant.pdf": pdf("0 0 9000000 9000000", ""), "cut.pdf": pdf("0 0 300 200", "")[:400],
		"circle.pdf": bytes.Replace(pdf("0 0 300 200", ""), []byte("/Kids[3 0 R]"), []byte("/Kids[2 0 R]"), 1), "noise.pdf": append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte{7, 9, 250, 3}, 20_000)...),
	}
}

// Whatever a file holds, asking for a preview ends in time, changes nothing and
// gives a small new picture, plain text or a reason.
func TestHostileFilesArePreviewed(t *testing.T) {
	files := hostile(t)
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
		files[name+".pdf"] = pdf("0 0 300 200", "")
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
		"note.txt": []byte("The harbour was quiet.\r\nNobody came."), "paper.pdf": pdf("0 0 300 200", ""),
		"long.txt": bytes.Repeat([]byte("The harbour was quiet. "), 10_000),
		"lost.pdf": pdf("0 0 300 200", "")[:400],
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
