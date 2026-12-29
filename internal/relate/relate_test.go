package relate

import (
	"context"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// sum stands in for a checksum: equal text, equal content.
func sum(content string) string {
	h := uint64(14695981039346656037)
	for _, b := range []byte(content) {
		h = (h ^ uint64(b)) * 1099511628211
	}
	return fmt.Sprintf("%016x%016x%016x%016x", h, h*3, h*5, h*7)
}

func at(p, content string) File {
	return File{ID: p, Path: p, Name: path.Base(p), Folder: path.Dir(p), Bytes: int64(len(content)), Content: sum(content)}
}

func holding(f File, parts ...string) File {
	f.Inside = &Inside{Version: "parts-1", Kind: "zip", Outcome: Whole}
	for i, p := range parts {
		f.Inside.Parts = append(f.Inside.Parts, Part{Content: sum(p), Bytes: int64(len(p)), At: fmt.Sprintf("entry %d", i+1)})
	}
	return f
}

func claiming(f File, claims ...Claim) File {
	f.Inside = &Inside{Version: "parts-1", Kind: "xmp", Outcome: Whole, Claims: claims}
	for i := range claims {
		claims[i].At = "line 1"
	}
	return f
}

func stating(f File, document, instance string) File {
	f.Inside = &Inside{Version: "parts-1", Kind: "jpeg", Outcome: Whole, Document: document, Instance: instance}
	return f
}

func relateAll(t *testing.T, files ...File) Result {
	t.Helper()
	r, err := Relate(context.Background(), files)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func groups(r Result) (out []string) {
	for _, g := range r.Copies {
		out = append(out, strings.Join(g.Files, " "))
	}
	return out
}

func relations(r Result) (out []string) {
	for _, x := range r.Relations {
		out = append(out, strings.TrimSpace(fmt.Sprintf("%s %s %s %s", x.Strength, x.From, x.Type, x.To)))
	}
	return out
}

func same(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

const pictureBytes = "picture, long enough that nobody would call it equal by chance alone"

func TestCopiesAreEqualBytesOnly(t *testing.T) {
	r := relateAll(t,
		at("a/holiday.jpg", pictureBytes), at("b/f0012.doc", pictureBytes), at("c/f0099", pictureBytes),
		at("a/report.txt", "one report"), at("b/report.txt", "another report"),
		File{ID: "d/lost", Path: "d/lost", Name: "lost", Bytes: 5, Problem: "unreadable"})
	same(t, "groups", groups(r), "a/holiday.jpg b/f0012.doc c/f0099")
	g := r.Copies[0]
	if g.Names != 3 || g.Extensions != 3 || g.Folders != 3 || g.Bytes != int64(len(pictureBytes)) || g.Spare != 2*g.Bytes || g.SHA256 != "" {
		t.Errorf("%+v", g)
	}
	if s := r.Summary; s.Files != 6 || s.Unique != 2 || s.Groups != 1 || s.Instances != 3 || s.Extra != 2 || s.Unread != 1 || s.Spare != g.Spare {
		t.Errorf("%+v", s)
	}
	if len(r.Unread) != 1 || r.Unread[0].File != "d/lost" || r.Unread[0].Why != "unreadable" {
		t.Errorf("%+v", r.Unread)
	}
}

func TestOneChecksumWithTwoSizesIsNoCopy(t *testing.T) {
	a, b := at("a", pictureBytes), at("b", pictureBytes)
	b.Bytes++
	c := at("c", pictureBytes)
	c.Content = "not a checksum"
	r := relateAll(t, a, b, c)
	if len(r.Copies) != 0 || r.Summary.Unread != 1 {
		t.Errorf("%+v", r)
	}
}

func TestEmptyFilesAreReportedApart(t *testing.T) {
	r := relateAll(t, at("a", ""), at("b", ""), holding(at("c.zip", "zip bytes"), "", "x"))
	if len(r.Copies) != 0 || len(r.Relations) != 0 || !slices.Equal(r.Empty, []string{"a", "b"}) || r.Summary.Empty != 2 || r.Summary.Spare != 0 || r.Summary.Unique != 1 {
		t.Errorf("%+v", r)
	}
}

func TestLinkedPathsAreNotSpareBytes(t *testing.T) {
	a, b, c := at("a", pictureBytes), at("b", pictureBytes), at("c", pictureBytes)
	n := a.Bytes
	if r := relateAll(t, a, b, c); r.Copies[0].Reclaimable != nil || r.Copies[0].Stored != 0 || r.Summary.Reclaimable != nil {
		t.Errorf("storage is claimed to be known: %+v", r.Copies[0])
	}
	a.Place, b.Place, c.Place = "1:7", "1:9", "1:7"
	r := relateAll(t, a, b, c)
	g := r.Copies[0]
	if g.Stored != 2 || g.Spare != 2*n || g.Reclaimable == nil || *g.Reclaimable != n || !reflect.DeepEqual(g.Linked, [][]string{{"a", "c"}}) || r.Summary.Linked != 1 || *r.Summary.Reclaimable != n {
		t.Errorf("%+v", g)
	}
	// One path that nobody looked at makes the sum unknown again.
	b.Place = ""
	if g := relateAll(t, a, b, c).Copies[0]; g.Reclaimable != nil || g.Stored != 0 || len(g.Linked) != 1 {
		t.Errorf("%+v", g)
	}
}

func TestTheFileToLookAtIsNoOriginal(t *testing.T) {
	a, b, c := at("a.doc", pictureBytes), at("b.JPEG", pictureBytes), at("c.jpg", pictureBytes)
	for _, f := range []*File{&a, &b, &c} {
		f.Usual = "jpg"
	}
	b.Modified, c.Modified = time.Unix(1e9, 0), time.Unix(2e9, 0)
	g := relateAll(t, a, b, c).Copies[0]
	if g.Look != "b.JPEG" || !strings.Contains(g.LookWhy, "extension") || !g.Times {
		t.Errorf("%+v", g)
	}
	if !strings.Contains(strings.Join(g.Notes, " "), "extension") {
		t.Errorf("%q", g.Notes)
	}
	bare := at("d", pictureBytes)
	bare.Usual = "jpg"
	if notes := relateAll(t, c, bare).Copies[0].Notes; !slices.Equal(notes, []string{"1 without an extension"}) {
		t.Errorf("%q", notes)
	}
	if r := relateAll(t, a, b, c); !strings.Contains(r.Limits[SameContent], "original") {
		t.Errorf("%q", r.Limits)
	}
	// Any text may have any extension, so that decides nothing.
	d, e := at("d.log", "some text"), at("e.txt", "some text")
	d.Usual, e.Usual = "txt", "txt"
	if g := relateAll(t, d, e).Copies[0]; g.Look != "d.log" || strings.Contains(strings.Join(g.Notes, " "), "suit") {
		t.Errorf("%+v", g)
	}
}

func TestEmbeddedCopies(t *testing.T) {
	r := relateAll(t,
		holding(at("a.docx", "document"), pictureBytes, pictureBytes, "some other part that no file has"),
		holding(at("b.docx", "document"), pictureBytes, pictureBytes, "some other part that no file has"), // a copy of a.docx
		at("f1.jpg", pictureBytes), at("f2", pictureBytes), at("unrelated.jpg", "other"))
	same(t, "relations", relations(r), "proven a.docx holds f1.jpg")
	x := r.Relations[0]
	if x.FromCopies != r.Copies[0].ID || x.ToCopies != r.Copies[1].ID || len(x.Evidence) != 1 || x.Evidence[0].At != "entry 1" || x.Evidence[0].More != 1 || x.Evidence[0].Origin != Compared || x.Evidence[0].By == "" || !strings.Contains(r.Limits[Holds], "first") {
		t.Errorf("%+v", x)
	}
	if len(r.Shared) != 0 {
		t.Errorf("copies of one document share everything, which says nothing new: %+v", r.Shared)
	}
	if s := r.Summary; s.Looked != 1 || s.Parts != 3 || s.Relations[Holds][Proven] != 1 {
		t.Errorf("%+v", s)
	}
}

func TestAFileInSeveralRelationsKeepsThemApart(t *testing.T) {
	r := relateAll(t,
		holding(at("a.zip", "archive"), pictureBytes),
		stating(at("b.jpg", pictureBytes), "doc", ""), stating(at("c.jpg", pictureBytes), "doc", ""),
		claiming(at("d.xmp", "sidecar"), Claim{Type: Describes, Document: "doc"}))
	same(t, "groups", groups(r), "b.jpg c.jpg")
	same(t, "relations", relations(r), "proven a.zip holds b.jpg", "likely d.xmp describes b.jpg")
}

func TestSharedPartsWithoutAFileOfTheirOwn(t *testing.T) {
	r := relateAll(t, holding(at("a.docx", "1"), pictureBytes), holding(at("b.pptx", "2"), pictureBytes, "tiny"), holding(at("c.zip", "3"), "tiny"))
	if len(r.Relations) != 0 || len(r.Shared) != 1 || len(r.Shared[0].In) != 2 || r.Shared[0].In[1] != (Where{File: "b.pptx", At: "entry 1"}) {
		t.Errorf("%+v", r)
	}
}

func TestPartsOfAPartThatIsAFileAreNotShared(t *testing.T) {
	const inner = "inner document"
	outer := holding(at("a.zip", "outer"), inner, pictureBytes)
	outer.Inside.Parts[1].Within = 1
	r := relateAll(t, outer, holding(at("b.docx", inner), pictureBytes))
	same(t, "relations", relations(r), "proven a.zip holds b.docx")
	if len(r.Shared) != 0 { // it follows from the relation
		t.Errorf("%+v", r.Shared)
	}
}

func TestAnArchiveIsNoRelationOfItself(t *testing.T) {
	if r := relateAll(t, holding(at("quine.zip", "quine"), "quine")); len(r.Relations) != 0 {
		t.Errorf("%+v", r.Relations)
	}
}

func TestFewEqualBytesAreMarked(t *testing.T) {
	r := relateAll(t, holding(at("a.zip", "archive"), "1\n"), at("b.txt", "1\n"))
	if len(r.Relations) != 1 || !strings.Contains(strings.Join(r.Relations[0].Limits, " "), "chance") {
		t.Errorf("%+v", r.Relations)
	}
}

func TestStatements(t *testing.T) {
	photo := stating(at("photo.jpg", pictureBytes), "doc", "one")
	other := stating(at("other.jpg", "another picture"), "doc", "two")
	for _, c := range []struct {
		name     string
		files    []File
		want     []string
		conflict string
	}{
		{"a checksum can be verified", []File{at("f1", pictureBytes), claiming(at("sums", "s"), Claim{Type: Lists, Content: sum(pictureBytes), Name: "holiday.jpg"})}, []string{"proven sums lists f1"}, ""},
		{"a checksum of nothing here", []File{at("f1", "x"), claiming(at("sums", "s"), Claim{Type: Lists, Content: sum(pictureBytes)})}, nil, ""},
		{"an id that fits one file", []File{photo, claiming(at("s.xmp", "s"), Claim{Type: Describes, Document: "doc"})}, []string{"likely s.xmp describes photo.jpg"}, ""},
		{"both ids fit", []File{photo, other, claiming(at("s.xmp", "s"), Claim{Type: Describes, Document: "doc", Instance: "two"})}, []string{"likely s.xmp describes other.jpg"}, ""},
		{"an id that fits two files", []File{photo, other, claiming(at("s.xmp", "s"), Claim{Type: Describes, Document: "doc"})}, []string{"insufficient s.xmp describes"}, ""},
		{"a name decides between them", []File{photo, other, claiming(at("s.xmp", "s"), Claim{Type: Describes, Document: "doc", Name: "PHOTO.JPG"})}, []string{"likely s.xmp describes photo.jpg"}, ""},
		{"a name against the id", []File{photo, at("wrong.jpg", "w"), claiming(at("s.xmp", "s"), Claim{Type: Describes, Document: "doc", Name: "wrong.jpg"})}, []string{"possible s.xmp describes photo.jpg"}, "name"},
		{"saved again since", []File{photo, claiming(at("s.xmp", "s"), Claim{Type: Describes, Document: "doc", Instance: "three"})}, []string{"possible s.xmp describes photo.jpg"}, "saved"},
		{"a name alone", []File{at("x/Track 1.wav", "w"), claiming(at("disc.cue", "c"), Claim{Type: Mentions, Name: "track 1.WAV"})}, []string{"possible disc.cue mentions x/Track 1.wav"}, ""},
		{"a name of two contents", []File{at("x/t.wav", "1"), at("y/t.wav", "2"), claiming(at("disc.cue", "c"), Claim{Type: Mentions, Name: "t.wav"})}, []string{"insufficient disc.cue mentions"}, ""},
		{"a name of two copies", []File{at("x/t.wav", "1"), at("y/t.wav", "1"), claiming(at("disc.cue", "c"), Claim{Type: Mentions, Name: "t.wav"})}, []string{"possible disc.cue mentions x/t.wav"}, ""},
		{"name and size", []File{at("x/p.png", "12345"), claiming(at("t.png", "t"), Claim{Type: PreviewOf, Name: "p.png", Bytes: 5})}, []string{"likely t.png preview-of x/p.png"}, ""},
		{"size decides", []File{at("x/p.png", "12345"), at("y/p.png", "123"), claiming(at("t.png", "t"), Claim{Type: PreviewOf, Name: "p.png", Bytes: 5})}, []string{"likely t.png preview-of x/p.png"}, ""},
		{"size disagrees", []File{at("x/p.png", "123"), claiming(at("t.png", "t"), Claim{Type: PreviewOf, Name: "p.png", Bytes: 5})}, []string{"possible t.png preview-of x/p.png"}, "size"},
		{"size alone", []File{at("x/q.png", "12345"), claiming(at("t.png", "t"), Claim{Type: PreviewOf, Name: "p.png", Bytes: 5})}, nil, ""},
		{"sidecars do not describe each other", []File{claiming(at("a.xmp", "a"), Claim{Type: Describes, Document: "doc"}), claiming(at("b.xmp", "b"), Claim{Type: Describes, Document: "doc"})}, nil, ""},
		{"a file is not derived from itself", []File{func() File {
			f := stating(at("a.jpg", "a"), "doc", "one")
			f.Inside.Claims = []Claim{{Type: DerivedFrom, At: "xmp", Document: "doc", Instance: "one"}}
			return f
		}()}, nil, ""},
		{"a stated source", []File{photo, claiming(at("export.jpg", "e"), Claim{Type: DerivedFrom, Document: "doc", Instance: "one"})}, []string{"likely export.jpg derived-from photo.jpg"}, ""},
		{"an empty statement", []File{photo, at("noname", "n"), claiming(at("s.xmp", "s"), Claim{Type: Describes})}, nil, ""},
	} {
		r := relateAll(t, c.files...)
		got := relations(r)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
			continue
		}
		unmatched := 0
		for _, n := range r.Summary.Unmatched {
			unmatched += n
		}
		if (len(got) == 0) != (unmatched > 0) {
			t.Errorf("%s: %d statements unmatched", c.name, unmatched)
		}
		for _, x := range r.Relations {
			if text := strings.Join(x.Conflicts, " "); (c.conflict == "") != (text == "") || !strings.Contains(text, c.conflict) {
				t.Errorf("%s: conflicts %q, want %q", c.name, text, c.conflict)
			}
			if (x.Strength == Insufficient) != (x.To == "" && x.Fits > 1 && len(x.Candidates) > 1) {
				t.Errorf("%s: %+v", c.name, x)
			}
			for _, e := range x.Evidence {
				if e.What == "" || e.Origin == "" || e.At == "" || e.By == "" {
					t.Errorf("%s: incomplete evidence %+v", c.name, e)
				}
			}
			if len(x.Evidence) == 0 || r.Limits[x.Type] == "" {
				t.Errorf("%s: unexplained: %+v", c.name, x)
			}
			// Ids are private, even as keyed hashes.
			if b, _ := json.Marshal(x); strings.Contains(string(b), `"doc"`) || strings.Contains(string(b), sum(pictureBytes)) {
				t.Errorf("%s: %s", c.name, b)
			}
		}
	}
}

// A is related to B and B to C. Nothing may join A with C.
func TestOnlyCopiesChain(t *testing.T) {
	r := relateAll(t,
		stating(at("a.jpg", "a"), "A", ""),
		func() File {
			f := stating(at("b.jpg", "b"), "B", "")
			f.Inside.Claims = []Claim{{Type: DerivedFrom, At: "xmp", Document: "A"}}
			return f
		}(),
		claiming(at("c.jpg", "c"), Claim{Type: DerivedFrom, Document: "B"}))
	same(t, "relations", relations(r), "likely b.jpg derived-from a.jpg", "likely c.jpg derived-from b.jpg")
	if len(r.Copies) != 0 {
		t.Errorf("%+v", r.Copies)
	}
}

func TestIncompleteLooksAreListed(t *testing.T) {
	locked := at("locked.zip", "l")
	locked.Inside = &Inside{Version: "parts-1", Kind: "zip", Outcome: Encrypted, Skipped: map[string]int{"encrypted": 3}}
	r := relateAll(t, locked, holding(at("fine.zip", "f"), "x"))
	if len(r.Partly) != 1 || r.Partly[0].File != "locked.zip" || r.Partly[0].Outcome != Encrypted || r.Partly[0].Skipped["encrypted"] != 3 || r.Summary.Outcomes[Encrypted] != 1 {
		t.Errorf("%+v", r)
	}
}

// Records may grow with the files and components, never with their product.
func TestLargeGroupsStayCompact(t *testing.T) {
	const n = 20000
	files := make([]File, 0, 2*n)
	for i := range n {
		files = append(files, at(fmt.Sprintf("a/%05d", i), pictureBytes), holding(at(fmt.Sprintf("b/%05d.zip", i), fmt.Sprint("zip", i)), pictureBytes))
	}
	r := relateAll(t, files...)
	if len(r.Copies) != 1 || len(r.Copies[0].Files) != n || len(r.Relations) != n {
		t.Fatalf("%d groups, %d relations", len(r.Copies), len(r.Relations))
	}
	// An id that everybody claims is no evidence, and takes one record each.
	for i := range files {
		files[i] = stating(files[i], "same", "")
		files[i].Inside.Claims = []Claim{{Type: DerivedFrom, At: "xmp", Document: "same"}}
	}
	r = relateAll(t, files...)
	if len(r.Relations) > 2*n || len(r.Relations) > 0 && len(r.Relations[0].Candidates) > 5 {
		t.Fatalf("%d relations", len(r.Relations))
	}
}

func TestEngineHasNoCapabilities(t *testing.T) {
	pkgs, err := parser.ParseDir(token.NewFileSet(), ".", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for name, f := range pkgs["relate"].Files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		for _, i := range f.Imports {
			switch p := strings.Trim(i.Path.Value, `"`); p {
			case "context", "cmp", "maps", "math/bits", "sync", "sync/atomic", "slices", "strings", "time", "fmt", "strconv", "math", "errors", "crypto/sha256", "encoding/base64", "encoding/binary", "encoding/json":
			default:
				t.Errorf("%s imports %s", name, p)
			}
		}
	}
}
