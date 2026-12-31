package salvage

import (
	"bytes"
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

func TestMain(m *testing.M) {
	WorkerMain()
	if len(os.Args) == 2 && os.Args[1] == "--internal-hang" {
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func hostilePDFs() map[string][]byte {
	page := "<</Type/Page/Parent 2 0 R/Contents 11 0 R/Resources<</Font<</F1 12 0 R>>/XObject<</X 13 0 R>>>>>>"
	zeros := packed(strings.Repeat("\x00", 100<<20))
	manyStreams := newDraft()
	for i := range 40 {
		manyStreams.stream(i+1, "/Filter/FlateDecode", packed("BT ("+strings.Repeat("A", 20<<20)+") Tj ET"))
	}
	return map[string][]byte{
		"deep lists":           append(newDraft().Bytes(), "1 0 obj "+strings.Repeat("[", 1<<20)...),
		"deep dictionaries":    append(newDraft().Bytes(), "1 0 obj "+strings.Repeat("<</A", 1<<19)...),
		"open string":          append(newDraft().Bytes(), "1 0 obj "+strings.Repeat("(", 1<<20)...),
		"many marks":           append(newDraft().Bytes(), strings.Repeat("1 0 obj ", 1<<19)...),
		"many open strings":    append(newDraft().Bytes(), strings.Repeat("1 0 obj (\n", 1<<18)...),
		"many open streams":    append(newDraft().Bytes(), strings.Repeat("1 0 obj <<>> stream\n", 1<<18)...),
		"references in a ring": newDraft().object(1, "2 0 R").object(2, "1 0 R").object(3, "<</Type/Page/Contents 1 0 R/Resources 2 0 R>>").Bytes(),
		"pages in a ring":      newDraft().object(1, "<</Type/Catalog/Pages 2 0 R>>").object(2, "<</Type/Pages/Parent 2 0 R/Kids[2 0 R 2 0 R 10 0 R]>>").object(10, page).Bytes(),
		"forms in a ring": newDraft().object(10, page).stream(11, "", strings.Repeat("/X Do ", 1000)).
			stream(13, "/Type/XObject/Subtype/Form/Resources<</XObject<</X 13 0 R>>>>", strings.Repeat("/X Do ", 1000)).Bytes(),
		"packed zeros":        newDraft().object(10, page).stream(11, "/Filter/FlateDecode", zeros).Bytes(),
		"packed twice":        newDraft().object(10, page).stream(11, "/Filter[/FlateDecode/FlateDecode]", packed(zeros)).Bytes(),
		"many filters":        newDraft().object(10, page).stream(11, "/Filter["+strings.Repeat("/ASCIIHexDecode", 1<<16)+"]", "00").Bytes(),
		"large text":          manyStreams.Bytes(),
		"wrong length":        newDraft().object(10, page).stream(11, "/Length 99999999999999999999/Filter/FlateDecode", "abc").Bytes(),
		"negative length":     newDraft().stream(11, "/Length -5", "abc").Bytes(),
		"predictor":           newDraft().object(10, page).stream(11, "/Filter/FlateDecode/DecodeParms<</Predictor 15/Columns 2147483647/Colors 2147483647/BitsPerComponent 2147483647>>", packed("abc")).Bytes(),
		"predictor below 0":   newDraft().object(10, page).stream(11, "/Filter/FlateDecode/DecodeParms<</Predictor 12/Columns -7/Colors -1/BitsPerComponent -8>>", packed("abc")).Bytes(),
		"object stream":       newDraft().stream(5, "/Type/ObjStm/N 2147483647/First 9/Filter/FlateDecode", packed("1 99999999 2 -5 <<>>")).Bytes(),
		"letter table":        newDraft().object(10, page).object(12, "<</Type/Font/Subtype/Type0/ToUnicode 14 0 R/DescendantFonts[<</W[0 2147483647 5 1 [2 3] -99999 99999 7]>>]>>").stream(14, "", "beginbfrange <00000000> <FFFFFFFF> <0041> <0000> <FFFF> <0041> "+strings.Repeat("<0000> <FFFF> <0041> ", 1000)).stream(11, "", "/F1 9 Tf (abc) Tj").Bytes(),
		"differences":         newDraft().object(10, page).object(12, "<</Type/Font/Encoding<</Differences[-5/a 255/b/c/d 1e300/e -1e300/f]>>/FirstChar -2147483648/Widths[1 2 3]>>").stream(11, "", "/F1 9 Tf (abc) Tj").Bytes(),
		"numbers":             newDraft().object(10, page).stream(11, "", "1e308 1e308 1e308 1e308 1e308 1e308 cm 1e308 Tz /F1 1e308 Tf (abc) Tj -1e308 0 Td (abc) Tj").Bytes(),
		"open picture":        newDraft().object(10, page).stream(11, "", "BI ID "+strings.Repeat("E", 1<<20)).Bytes(),
		"many kept states":    newDraft().object(10, page).stream(11, "", strings.Repeat("q ", 1<<20)).Bytes(),
		"names beyond a byte": newDraft().object(1, "<</#ZZ#0#/A#>>").Bytes(),
	}
}

// Whatever a file holds, reading it ends soon, stays within its limits and
// never crashes.
func TestHostilePDFsEndSoon(t *testing.T) {
	l := Defaults
	l.Time = 3 * time.Second
	for n, b := range hostilePDFs() {
		t.Run(n, func(t *testing.T) {
			t.Parallel()
			begin := time.Now()
			r := find(t.Context(), b, l)
			if took := time.Since(begin); took > l.Time+2*time.Second {
				t.Errorf("took %s", took)
			}
			size := 0
			for _, x := range r.Text {
				size += len(x.Text)
			}
			if size > l.Text+4096 || len(r.Parts) > l.Listed {
				t.Errorf("%d bytes of text, %d parts", size, len(r.Parts))
			}
		})
	}
}

// sound checks what must hold for every result.
func sound(t *testing.T, b []byte, r evidence.Recovered) {
	t.Helper()
	for _, p := range r.Parts {
		if p.From < 0 || p.To < p.From || p.To > int64(len(b)) {
			t.Fatalf("%s lies outside the file: %d to %d of %d", p.ID, p.From, p.To, len(b))
		}
		if p.Check == evidence.CheckFailed && p.Whole {
			t.Fatalf("a part that contradicts its checksum passes for whole: %+v", p)
		}
	}
	for _, x := range r.Text {
		if x.Part == "" || x.Letters != evidence.LettersStated && x.Letters != evidence.LettersAssumed {
			t.Fatalf("text without a source: %+v", x)
		}
	}
}

func damage(b []byte, r *rand.Rand) []byte {
	b = bytes.Clone(b)
	for range 1 + r.IntN(4) {
		if len(b) < 4 {
			return b
		}
		at := r.IntN(len(b))
		n := min(len(b)-at, 1+r.IntN(1+len(b)/8))
		switch r.IntN(5) {
		case 0:
			b = b[:at]
		case 1:
			b = append(b[:at:at], b[at+n:]...)
		case 2:
			clear(b[at : at+n])
		case 3:
			for i := range min(n, 32) {
				b[at+i] = byte(r.Uint32())
			}
		case 4:
			b = append(b[:at+n:at+n], b[at:]...)
		}
	}
	return b
}

func seeds() [][]byte {
	titled := newDraft().object(1, "<</Type/Catalog/Pages 2 0 R>>").object(2, "<</Type/Pages/Count 2/Kids[10 0 R 20 0 R]>>").page(10, "Harbour Safety Review", plainFont).page(20, "Second Chapter", plainFont)
	titled.object(3, "<</Title(Harbour Annual Report)/Producer(X)>>").stream(4, "/Type/XObject/Subtype/Image/Width 640/Height 480/Filter/DCTDecode", "\xff\xd8\xff\xe0\x00\x04ab\xff\xd9")
	titled.stream(6, "/Type/EmbeddedFile/Params<</CheckSum<900150983cd24fb0d6963f7d28e17f72>>>", "abc")
	table := newDraft().object(10, "<</Type/Page/Contents 11 0 R/Resources<</Font<</F1 12 0 R>>>>>>").object(12, "<</Type/Font/Subtype/Type0/Encoding/Identity-H/ToUnicode 13 0 R/DescendantFonts[<</W[36[600 600]]/DW 500>>]>>")
	table.stream(13, "", "beginbfchar <0003> <0020> endbfchar beginbfrange <0024> <003D> <0041> endbfrange").stream(11, "", "BT /F1 10 Tf 1 0 0 1 72 700 Tm [<0024> -20 <0025>] TJ ET")
	word := new(box).add(member{name: "[Content_Types].xml", data: contentTypes}).add(member{name: "word/document.xml", data: wordText("Heading1|Closing the Pier", prose), late: true}).add(member{name: "docProps/core.xml", data: coreTitle, wide: true}).add(member{name: "word/media/a.bin", data: prose, stored: true})
	return [][]byte{titled.Bytes(), table.Bytes(), word.whole()}
}

func TestRandomDamage(t *testing.T) {
	for i, b := range seeds() {
		for part := range 6 {
			t.Run(fmt.Sprint(i, part), func(t *testing.T) {
				t.Parallel()
				r := rand.New(rand.NewPCG(uint64(part), uint64(i)))
				for range 250 {
					d := damage(b, r)
					sound(t, d, find(t.Context(), d, Defaults))
				}
			})
		}
	}
}

func FuzzFind(f *testing.F) {
	for _, b := range seeds() {
		f.Add(b)
	}
	l := Defaults
	l.Total, l.Part, l.Time = 8<<20, 4<<20, 2*time.Second
	f.Fuzz(func(t *testing.T, b []byte) { sound(t, b, find(t.Context(), b, l)) })
}

func TestReader(t *testing.T) {
	dir := t.TempDir()
	put := func(n string, b []byte) string {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	good := put("good", seeds()[0])
	r := NewReader()
	defer r.Close()
	if x, err := r.Read(t.Context(), good, Defaults); err != nil || x.Outcome != evidence.RecoveredSome {
		t.Fatalf("%+v %v", x, err)
	}
	small := Defaults
	small.Read = 100
	if x, _ := r.Read(t.Context(), good, small); x.Outcome != evidence.RecoveredFailed || !strings.Contains(x.Why, "larger") {
		t.Errorf("%+v", x)
	}
	link := filepath.Join(dir, "link")
	if os.Symlink(good, link) == nil {
		if x, _ := r.Read(t.Context(), link, Defaults); x.Outcome != evidence.RecoveredFailed {
			t.Errorf("a link was followed: %+v", x.Outcome)
		}
	}
	// A parser that gets stuck is stopped, and the next file gets a new one.
	var ring bytes.Buffer
	ring.WriteString("%PDF-1.4\n")
	for i := range 200_000 {
		fmt.Fprintf(&ring, "%d 0 obj [%d 0 R] endobj\n", i+1, i)
	}
	stuck := Defaults
	stuck.Time = -5*time.Second + time.Millisecond // so that the Reader stops it almost at once
	if x, err := r.Read(t.Context(), put("slow", ring.Bytes()), stuck); err != nil || x.Outcome != evidence.RecoveredFailed {
		t.Errorf("%+v %v", x, err)
	}
	if x, err := r.Read(t.Context(), good, Defaults); err != nil || x.Outcome != evidence.RecoveredSome {
		t.Errorf("after a stopped parser: %+v %v", x, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := r.Read(ctx, good, Defaults); err == nil {
		t.Error("cancellation is not reported")
	}
}
