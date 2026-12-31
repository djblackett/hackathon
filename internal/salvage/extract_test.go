package salvage

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

func sum(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func saved(t *testing.T, b []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "source")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func wanted(r evidence.Recovered) (out []Want) {
	for i, p := range r.Parts {
		out = append(out, Want{Index: i, ID: p.ID, From: p.From, To: p.To})
	}
	return out
}

func TestExtractWritesOnlyWholeParts(t *testing.T) {
	jpeg := "\xff\xd8\xff\xe0\x00\x04ab\xff\xd9"
	pdf := newDraft().stream(4, "/Type/XObject/Subtype/Image/Width 6/Height 4/Filter/DCTDecode", jpeg).
		stream(5, "/Type/XObject/Subtype/Image/Width 6/Height 4/Filter/DCTDecode", jpeg[:8]).
		stream(6, "/Type/EmbeddedFile/Filter/FlateDecode/Params<</CheckSum<900150983cd24fb0d6963f7d28e17f72>>>", packed("abc")).
		stream(7, "/Type/XObject/Subtype/Image/Width 6/Height 4/Filter[/FlateDecode/DCTDecode]", packed(jpeg)).Bytes()
	archive := new(box).add(member{name: "a.txt", data: prose}).add(member{name: "b.txt", data: prose, crc: u32(1)}).add(member{name: "c.txt", data: prose, method: 14}).
		add(member{name: "d.txt", data: prose, encrypted: true}).add(member{name: "e.txt", data: prose, stored: true, late: true}).Bytes()
	for _, c := range []struct {
		name string
		b    []byte
		want map[string]string
	}{
		{"pdf", pdf, map[string]string{"object 4 0": jpeg, "object 6 0": "abc", "object 7 0": jpeg}},
		{"zip", archive, map[string]string{"a.txt": prose, "e.txt": prose}},
	} {
		t.Run(c.name, func(t *testing.T) {
			path, dir := saved(t, c.b), t.TempDir()
			r := Read(t.Context(), path, Defaults)
			got, err := Extract(t.Context(), path, sum(c.b), dir, Defaults, wanted(r))
			if err != nil || len(got) != len(r.Parts) {
				t.Fatalf("%v %+v", err, got)
			}
			files, _ := os.ReadDir(dir)
			if len(files) != len(c.want) {
				t.Errorf("%d files were written, not %d", len(files), len(c.want))
			}
			for _, x := range got {
				want, whole := c.want[r.Parts[x.Index].ID]
				if whole != (x.Err == "") {
					t.Errorf("%s: %q", r.Parts[x.Index].ID, x.Err)
				}
				if !whole {
					continue
				}
				b, err := os.ReadFile(filepath.Join(dir, x.File))
				if err != nil || string(b) != want || x.SHA256 != sum(b) || x.Bytes != int64(len(b)) {
					t.Errorf("%s: %v %q %+v", r.Parts[x.Index].ID, err, b, x)
				}
			}
		})
	}
}

func TestPictureWithAGapIsNotConfirmed(t *testing.T) {
	head := "\xff\xd8\xff\xe1\x02\x02" + strings.Repeat("\x00", 512) + "\xff\xda\x00\x02"
	for data, want := range map[string]evidence.Check{strings.Repeat("ab", 400): evidence.CheckStructure, strings.Repeat("ab", 100) + strings.Repeat("\x00", 600) + "ab": evidence.CheckNone} {
		b := newDraft().stream(4, "/Type/XObject/Subtype/Image/Width 6/Height 4/Filter/DCTDecode", head+data+"\xff\xd9").Bytes()
		p := find(t.Context(), b, Defaults).Parts[0]
		if !p.Whole || p.Check != want || (want == evidence.CheckNone) != strings.Contains(strings.Join(p.Notes, ";"), "zeros") {
			t.Errorf("%+v", p)
		}
	}
}

func TestExtractRefusesAnotherFile(t *testing.T) {
	b := new(box).add(member{name: "a.txt", data: prose}).Bytes()
	path, dir := saved(t, b), t.TempDir()
	r := Read(t.Context(), path, Defaults)
	if _, err := Extract(t.Context(), path, sum([]byte("x")), dir, Defaults, wanted(r)); err == nil {
		t.Error("a changed source was used")
	}
	w := wanted(r)
	w[0].From++
	if got, err := Extract(t.Context(), path, sum(b), dir, Defaults, w); err != nil || got[0].Err == "" {
		t.Errorf("another part was taken: %v %+v", err, got)
	}
	if files, _ := os.ReadDir(dir); len(files) > 0 {
		t.Errorf("%v", files)
	}
}

type fullDisk struct {
	sink
	left *int
}

func (f fullDisk) Write(b []byte) (int, error) {
	if *f.left -= len(b); *f.left < 0 {
		return 0, errors.New("no space left on device")
	}
	return f.sink.Write(b)
}

func TestExtractWhenTheDiskIsFull(t *testing.T) {
	was := create
	defer func() { create = was }()
	left := len(prose) + 10
	create = func(p string) (sink, error) {
		f, err := was(p)
		return fullDisk{f, &left}, err
	}
	b := new(box).add(member{name: "a.txt", data: prose}).add(member{name: "b.txt", data: prose}).Bytes()
	path, dir := saved(t, b), t.TempDir()
	got, err := Extract(t.Context(), path, sum(b), dir, Defaults, wanted(Read(t.Context(), path, Defaults)))
	if err != nil || got[0].Err != "" || !strings.Contains(got[1].Err, "no space") {
		t.Fatalf("%v %+v", err, got)
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("an unfinished file was left: %v", files)
	}
}

func TestReaderWhoseProcessHangs(t *testing.T) {
	r := NewReader()
	r.parser.Command = []string{os.Args[0], "--internal-hang"}
	defer r.Close()
	b := new(box).add(member{name: "a.txt", data: prose}).Bytes()
	l := Defaults
	l.Time = -4900 * time.Millisecond // the reader waits five seconds longer than this
	if _, err := r.Extract(t.Context(), saved(t, b), sum(b), t.TempDir(), l, nil); err == nil || !strings.Contains(err.Error(), "stopped") {
		t.Errorf("%v", err)
	}
}

func TestReaderExtracts(t *testing.T) {
	b := new(box).add(member{name: "a.txt", data: prose}).Bytes()
	path, dir := saved(t, b), t.TempDir()
	r := NewReader()
	defer r.Close()
	found, err := r.Read(t.Context(), path, Defaults)
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.Extract(t.Context(), path, sum(b), dir, Defaults, wanted(found))
	if err != nil || len(got) != 1 || got[0].Err != "" {
		t.Errorf("%v %+v", err, got)
	}
}
