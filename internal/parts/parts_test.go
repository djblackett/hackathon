package parts

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/parts/partstest"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

func TestMain(m *testing.M) {
	WorkerMain()
	os.Exit(m.Run())
}

var entry = partstest.E

func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func look(t *testing.T, data []byte, l Limits) relate.Inside {
	t.Helper()
	p := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return Inspect(context.Background(), p, l)
}

func has(in relate.Inside, data []byte) string {
	for _, p := range in.Parts {
		if p.Content == digest(data) && p.Bytes == int64(len(data)) {
			return p.At
		}
	}
	return ""
}

func TestContainers(t *testing.T) {
	picture, sheet, note := partstest.JPEG(1, "", nil), partstest.Xlsx("figures"), []byte("an ordinary note, kept in an archive")
	for _, c := range []struct {
		name  string
		data  []byte
		kind  string
		parts map[string][]byte // place and content
		n     int
	}{
		{"zip", partstest.Zip(entry("a/photo.jpg", picture), entry("note.txt", note), entry("again.txt", note)), "zip", map[string][]byte{"a/photo.jpg": picture, "note.txt": note}, 3},
		{"tar", partstest.Tar(entry("photo.jpg", picture), entry("note.txt", note)), "tar", map[string][]byte{"photo.jpg": picture, "note.txt": note}, 2},
		{"tar.gz", partstest.Gzip(partstest.Tar(entry("note.txt", note))), "tar.gz", map[string][]byte{"note.txt": note}, 1},
		{"gzip", partstest.Gzip(note), "gz", map[string][]byte{"the compressed content": note}, 1},
		{"docx", partstest.Docx("Minutes", entry("image1.jpeg", picture), entry("figures.xlsx", sheet)), "docx", map[string][]byte{"word/media/image1.jpeg": picture, "word/embeddings/figures.xlsx": sheet}, 2},
		{"pptx", partstest.Pptx("Slides", entry("image1.jpeg", picture)), "pptx", map[string][]byte{"ppt/media/image1.jpeg": picture}, 1},
		{"xlsx", partstest.Xlsx("Sheet", entry("image1.jpeg", picture)), "xlsx", map[string][]byte{"xl/media/image1.jpeg": picture}, 1},
		{"odt", partstest.Odt("Text", entry("1.jpg", picture)), "odt", map[string][]byte{"Pictures/1.jpg": picture}, 1},
		{"pdf", partstest.PDF("Page", [][]byte{picture, partstest.JPEG(2, "", nil)}, entry("note.txt", note)), "pdf", map[string][]byte{"object 6": picture, "object 8": partstest.JPEG(2, "", nil), "object 9": note}, 3},
		{"thumbnail", partstest.JPEG(3, "", picture), "jpeg", map[string][]byte{"EXIF thumbnail": picture}, 1},
	} {
		in := look(t, c.data, Defaults)
		if in.Kind != c.kind || in.Outcome != relate.Whole || len(in.Parts) != c.n || in.Version != Version {
			t.Errorf("%s: %+v", c.name, in)
		}
		for at, data := range c.parts {
			if got := has(in, data); got != at {
				t.Errorf("%s: %q found at %q in %+v", c.name, at, got, in.Parts)
			}
		}
	}
}

func TestNestingStopsAfterOneLevel(t *testing.T) {
	deep, note := partstest.JPEG(1, "", nil), []byte("a note at the first level")
	third := partstest.Zip(entry("deep.jpg", deep))
	second := partstest.Zip(entry("note.txt", note), entry("third.zip", third))
	in := look(t, partstest.Zip(entry("second.zip", second)), Defaults)
	if has(in, second) != "second.zip" || has(in, note) != "second.zip › note.txt" || has(in, third) != "second.zip › third.zip" || has(in, deep) != "" {
		t.Errorf("%+v", in.Parts)
	}
	if in.Outcome != relate.Partly || in.Skipped[skipDeep] != 1 {
		t.Errorf("%+v", in)
	}
	for _, p := range in.Parts {
		if (p.Within == 1) != strings.Contains(p.At, "›") {
			t.Errorf("%+v", p)
		}
	}
	// A picture in a document in an archive is one level down as well.
	in = look(t, partstest.Tar(entry("minutes.docx", partstest.Docx("Minutes", entry("image1.jpeg", deep)))), Defaults)
	if in.Outcome != relate.Whole || has(in, deep) != "minutes.docx › word/media/image1.jpeg" {
		t.Errorf("%+v", in)
	}
}

func TestLimitsStopHostileContainers(t *testing.T) {
	zeros := make([]byte, 40<<20)
	small := Defaults
	small.Entries, small.Total, small.Entry = 3, 1<<20, 700<<10
	many := make([]partstest.Entry, 10)
	for i := range many {
		many[i] = entry(fmt.Sprint("f", i), []byte(strings.Repeat("x", i+1)))
	}
	half := make([]byte, 600<<10)
	for i := range half {
		half[i] = byte(i * i >> 7)
	}
	other := append([]byte("different"), half...)
	short := Defaults
	short.Time = -1 // over before it begins, however coarse the clock
	for _, c := range []struct {
		name    string
		data    []byte
		limits  Limits
		outcome relate.Outcome
		why     string
		skipped string
		parts   int
	}{
		{"expands too far for its size", partstest.Zip(entry("bomb", zeros), entry("note", []byte("fine"))), Defaults, relate.Partly, "", skipRatio, 1},
		{"compressed stream that expands too far", partstest.Gzip(zeros), Defaults, relate.Partly, "", skipRatio, 0},
		{"tar that expands too far", partstest.Gzip(partstest.Tar(entry("bomb", zeros), entry("note", []byte("fine")))), Defaults, relate.Limited, "expand", "", 0},
		{"too many entries", partstest.Zip(many...), small, relate.Limited, "3 components", "", 3},
		{"too many entries in a tar", partstest.Tar(many...), small, relate.Limited, "3 components", "", 3},
		{"one large entry", partstest.Zip(entry("a", append(other, half...)), entry("b", []byte("fine"))), small, relate.Partly, "", skipLarge, 1},
		{"too much in total", partstest.Zip(entry("a", half), entry("b", other)), small, relate.Limited, "1 MB", "", 1},
		{"no time", partstest.Zip(many...), short, relate.Limited, "time", "", 0},
		{"encrypted", partstest.Locked(entry("a", half)), Defaults, relate.Encrypted, "", skipLocked, 0},
		{"cut in half", partstest.Zip(entry("a", half), entry("b", other))[:900], Defaults, relate.Damaged, "", "", 0},
		{"cut tar", partstest.Tar(entry("a", []byte("whole")), entry("b", half))[:4096], Defaults, relate.Damaged, "", "", 1},
		{"cut gzip", partstest.Gzip(half)[:300], Defaults, relate.Damaged, "", "", 0},
		{"not a zip after all", []byte("PK\x03\x04 and nothing that follows"), Defaults, relate.Damaged, "", "", 0},
		{"another archive", []byte("7z\xbc\xaf\x27\x1c and so on"), Defaults, relate.Unsupported, "7z", "", 0},
		{"encrypted pdf", bytes.Replace(partstest.PDF("x", [][]byte{partstest.JPEG(1, "", nil)}), []byte("/Root 1 0 R"), []byte("/Root 1 0 R /Encrypt 9 0 R"), 1), Defaults, relate.Encrypted, "", "", 0},
		{"plain text", []byte("nothing to see"), Defaults, relate.Plain, "", "", 0},
		{"empty", nil, Defaults, relate.Plain, "", "", 0},
	} {
		begin := time.Now()
		in := look(t, c.data, c.limits)
		if in.Outcome != c.outcome || !strings.Contains(in.Why, c.why) || len(in.Parts) != c.parts || c.skipped != "" && in.Skipped[c.skipped] != 1 {
			t.Errorf("%s: %+v", c.name, in)
		}
		if took := time.Since(begin); took > 5*time.Second {
			t.Errorf("%s took %s", c.name, took)
		}
	}
}

func TestDamagedEntryIsNoPart(t *testing.T) {
	data := bytes.Repeat([]byte("stored content "), 40)
	b := partstest.Zip(entry("a", data), entry("b", []byte("fine")))
	b[bytes.Index(b, []byte("PK\x03\x04"))+40] ^= 0xff
	if in := look(t, b, Defaults); in.Outcome != relate.Partly || in.Skipped[skipDamaged] != 1 || len(in.Parts) != 1 {
		t.Errorf("%+v", in)
	}
}

func TestStoredNamesStayHarmlessText(t *testing.T) {
	in := look(t, partstest.Zip(entry("../../etc/passwd\x1b[31m\n", []byte("x")), entry("/abs/"+strings.Repeat("n", 5000), []byte("y")), entry("\u202egnp.exe", []byte("z"))), Defaults)
	if len(in.Parts) != 3 {
		t.Fatalf("%+v", in)
	}
	for _, p := range in.Parts {
		if len(p.At) > 240 || strings.ContainsAny(p.At, "\x1b\n\u202e") || p.At == "" {
			t.Errorf("%q", p.At)
		}
	}
}

func TestOfficeBoilerplateIsNoPart(t *testing.T) {
	if in := look(t, partstest.Docx("only text"), Defaults); in.Outcome != relate.Plain && len(in.Parts) != 0 {
		t.Errorf("%+v", in)
	}
}

func TestStatementsInFiles(t *testing.T) {
	const doc, inst = "xmp.did:0123456789", "xmp.iid:abcdefghij"
	photo := look(t, partstest.JPEG(1, partstest.XMP(doc, inst, "xmp.did:source-doc", "", ""), nil), Defaults)
	if photo.Document != doc || photo.Instance != inst || len(photo.Claims) != 1 || photo.Claims[0].Type != relate.DerivedFrom || photo.Claims[0].Document != "xmp.did:source-doc" {
		t.Errorf("%+v", photo)
	}
	sum := strings.Repeat("ab", 32)
	for _, c := range []struct {
		name, data string
		kind       string
		want       []relate.Claim
	}{
		{"sidecar", partstest.XMP(doc, inst, "", "", "IMG_1.CR2"), "xmp", []relate.Claim{{Type: relate.Describes, Document: doc, Instance: inst, Name: "IMG_1.CR2"}}},
		{"darktable names its picture", `<?xml version="1.0"?><x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description xmlns:xmpMM="http://ns.adobe.com/xap/1.0/mm/" xmpMM:DerivedFrom="IMG_2.NEF"/></rdf:RDF></x:xmpmeta>`, "xmp", []relate.Claim{{Type: relate.Describes, Name: "IMG_2.NEF"}}},
		{"checksums", sum + "  holiday.jpg\n" + strings.ToUpper(sum) + " *b/other.jpg\n\n# note\n", "checksums", []relate.Claim{{Type: relate.Lists, Content: sum, Name: "holiday.jpg"}, {Type: relate.Lists, Content: sum, Name: "other.jpg"}}},
		{"checksums in the other style", "SHA256 (holiday.jpg) = " + sum + "\n", "checksums", []relate.Claim{{Type: relate.Lists, Content: sum, Name: "holiday.jpg"}}},
		{"a text that quotes a checksum", "The checksum is\n" + sum + "  holiday.jpg\n", "", nil},
		{"cue sheet", "\ufeffTITLE \"Disc\"\r\nFILE \"C:\\rip\\Track 1.wav\" WAVE\r\n  TRACK 01 AUDIO\r\nFILE t2.wav WAVE\r\n  TRACK 02 AUDIO\r\n", "cue", []relate.Claim{{Type: relate.Mentions, Name: "Track 1.wav"}, {Type: relate.Mentions, Name: "t2.wav"}}},
		{"a sentence with FILE in it", "FILE \"report\" WAVE\n", "", nil},
		{"subtitles", "[Script Info]\nTitle: x\nVideo File: ../show/episode 1.mkv\nAudio File: ?audio\n[Events]\nVideo File: no.mkv\n", "ass", []relate.Claim{{Type: relate.Mentions, Name: "episode 1.mkv"}}},
		{"thumbnail", string(partstest.PNGText(1, "Thumb::URI", "file:///home/x/My%20Pictures/a%20b.png", "Thumb::Size", "4711")), "png", []relate.Claim{{Type: relate.PreviewOf, Name: "a b.png", Bytes: 4711}}},
		{"an id that is too short to mean anything", partstest.XMP("1", "", "", "", ""), "", nil},
	} {
		in := look(t, []byte(c.data), Defaults)
		for i := range in.Claims {
			if in.Claims[i].At == "" {
				t.Errorf("%s: no place", c.name)
			}
			in.Claims[i].At = ""
		}
		if in.Kind != c.kind && c.kind != "" || !slices.Equal(in.Claims, c.want) {
			t.Errorf("%s: %+v", c.name, in)
		}
		if len(c.want) == 0 && in.Outcome != relate.Plain {
			t.Errorf("%s: %+v", c.name, in)
		}
	}
}

func TestSealedIdsCompareOnlyWithTheSameKey(t *testing.T) {
	make := func(key string) relate.Inside {
		in := relate.Inside{Document: "xmp.did:1", Instance: "xmp.did:1", Claims: []relate.Claim{{Type: relate.Describes, Document: "xmp.did:1", Name: "a.jpg"}, {Type: relate.Mentions, Name: "a.jpg"}}}
		Seal(&in, []byte(key))
		return in
	}
	a, b, c := make("one"), make("one"), make("two")
	if a.Document != b.Document || a.Document != a.Claims[0].Document || a.Document == c.Document || a.Document == a.Instance || strings.Contains(a.Document, "xmp") || a.Claims[0].Name != "a.jpg" || a.Claims[1].Document != "" {
		t.Errorf("%+v %+v", a, c)
	}
}

func TestWorkerIsStoppedAndReplaced(t *testing.T) {
	w := NewReader()
	defer w.Close()
	p := filepath.Join(t.TempDir(), "a.zip")
	data := []byte("a note")
	if err := os.WriteFile(p, partstest.Zip(entry("note", data)), 0o600); err != nil {
		t.Fatal(err)
	}
	in, err := w.Read(context.Background(), p, Defaults)
	if err != nil || has(in, data) == "" {
		t.Fatalf("%+v %v", in, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := w.Read(ctx, p, Defaults); err == nil {
		t.Error("cancellation was ignored")
	}
	if in, err := w.Read(context.Background(), filepath.Join(t.TempDir(), "gone"), Defaults); err != nil || in.Outcome != relate.Failed {
		t.Errorf("%+v %v", in, err)
	}
	if in, err = w.Read(context.Background(), p, Defaults); err != nil || in.Outcome != relate.Whole {
		t.Errorf("%+v %v", in, err)
	}
}

func FuzzInspect(f *testing.F) {
	note := entry("note.txt", []byte("a note in an archive"))
	for _, b := range [][]byte{partstest.Zip(note), partstest.Tar(note), partstest.Gzip(partstest.Tar(note)), partstest.PDF("x", [][]byte{partstest.JPEG(1, "", nil)}, note), partstest.JPEG(1, partstest.XMP("xmp.did:12345", "", "", "", ""), partstest.JPEG(2, "", nil)), []byte(partstest.XMP("xmp.did:12345", "", "xmp.did:54321", "", "")), partstest.PNGText(1, "Thumb::URI", "file:///a.png"), []byte("[Script Info]\nVideo File: a.mkv")} {
		f.Add(b)
	}
	l := Defaults
	l.Total, l.Entry, l.Nested, l.Time = 4<<20, 1<<20, 1<<20, 2*time.Second
	f.Fuzz(func(t *testing.T, b []byte) {
		in := inspect(context.Background(), bytes.NewReader(b), int64(len(b)), l)
		if in.Outcome == "" || len(in.Parts) > l.Entries {
			t.Errorf("%+v", in)
		}
		for _, p := range in.Parts {
			if len(p.Content) != 64 || p.At == "" || p.Bytes > l.Entry {
				t.Errorf("%+v", p)
			}
		}
	})
}
