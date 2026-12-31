package vlm

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/ai"
	"github.com/djblackett/bootdev-hackathon/internal/imaging/pixel"
)

type counting struct {
	n   int
	err error
}

func (c *counting) Ask(context.Context, ai.Prompt) (ai.Reply, error) {
	c.n++
	return ai.Reply{Text: "answer", In: 7}, c.err
}

func journal(t *testing.T, path string) *Journal {
	t.Helper()
	j, err := OpenJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { j.Close() })
	return j
}

func TestJournalSparesFinishedWork(t *testing.T) {
	path := filepath.Join(t.TempDir(), "j")
	m := &counting{}
	j := journal(t, path)
	r := &Remembering{Model: m, Journal: j, Settings: "a"}
	other := question
	other.Images = [][]byte{{9}}
	for _, p := range []ai.Prompt{question, question, other} { // the second is a copy of the first picture
		if a, err := r.Ask(t.Context(), p); err != nil || a.Text != "answer" || a.In != 7 {
			t.Fatalf("%+v %v", a, err)
		}
	}
	if m.n != 2 || r.Reused != 1 {
		t.Errorf("asked %d, reused %d", m.n, r.Reused)
	}
	if j.Finished("run") {
		t.Error("an unfinished run counts as finished")
	}
	if err := j.End("run", 3); err != nil || !j.Finished("run") || j.Finished("other run") {
		t.Errorf("%v", err)
	}
	j.Close()

	j = journal(t, path)
	if !j.Finished("run") || j.Answers() != 2 || j.Damaged != 0 {
		t.Errorf("%d answers, %d damaged", j.Answers(), j.Damaged)
	}
	// Any change of model, settings, prompt or picture asks again.
	changed := question
	changed.User += "!"
	for _, r := range []struct {
		settings string
		p        ai.Prompt
	}{{"a", question}, {"b", question}, {"a", changed}} {
		if _, err := (&Remembering{Model: m, Journal: j, Settings: r.settings}).Ask(t.Context(), r.p); err != nil {
			t.Fatal(err)
		}
	}
	if m.n != 4 {
		t.Errorf("asked %d", m.n)
	}
	if j.Finished("run") {
		t.Error("the run still counts as finished after more work")
	}
	if st, _ := os.Stat(path); os.PathSeparator == '/' && st.Mode().Perm() != 0o600 {
		t.Errorf("%v", st.Mode())
	}
}

func TestJournalSurvivesACrash(t *testing.T) {
	path := filepath.Join(t.TempDir(), "j")
	m := &counting{}
	j := journal(t, path)
	if _, err := (&Remembering{Model: m, Journal: j}).Ask(t.Context(), question); err != nil {
		t.Fatal(err)
	}
	whole, _ := os.ReadFile(path)
	j.Close()
	lost := question
	lost.User = "cut off"
	for name, tail := range map[string]string{"torn line": `{"entry":{"key":"x","sta`, "zero bytes": strings.Repeat("\x00", 4096), "altered": strings.Replace(string(whole), "answer", "ANSWER", 1)} {
		if err := os.WriteFile(path, append(bytes.Clone(whole), tail...), 0o600); err != nil {
			t.Fatal(err)
		}
		j := journal(t, path)
		if j.Damaged == 0 || j.Answers() != 1 {
			t.Errorf("%s: %d damaged, %d answers", name, j.Damaged, j.Answers())
		}
		r := &Remembering{Model: m, Journal: j}
		if a, err := r.Ask(t.Context(), question); err != nil || a.Text != "answer" || r.Reused != 1 {
			t.Errorf("%s: %+v %v", name, a, err)
		}
		if _, err := r.Ask(t.Context(), lost); err != nil {
			t.Error(err)
		}
		j.Close()
		j = journal(t, path)
		if j.Answers() != 2 {
			t.Errorf("%s: what was written after the damage is lost", name)
		}
		j.Close()
	}
}

func TestJournalRecognisesInterruptedRequests(t *testing.T) {
	path := filepath.Join(t.TempDir(), "j")
	j := journal(t, path)
	m := &counting{}
	r := &Remembering{Model: m, Journal: j}
	key := Key("", question)
	begin := func() {
		if err := j.write(Entry{Key: key, State: Begun}); err != nil {
			t.Fatal(err)
		}
	}
	begin()
	if j.Interrupted(key) != 1 || j.Pending() != 1 {
		t.Error("not noticed")
	}
	begin()
	var lasting Lasting
	if _, err := r.Ask(t.Context(), question); !errors.As(err, &lasting) || m.n != 0 {
		t.Errorf("a request that stopped two runs was tried again: %v", err)
	}

	// Stopping on purpose, or for lack of memory, does not count against it.
	other := question
	other.User = "other"
	for _, err := range []error{context.Canceled, ErrShort, ErrGone} {
		m.err = err
		if _, got := r.Ask(t.Context(), other); !errors.Is(got, err) {
			t.Errorf("%v", got)
		}
	}
	m.err = nil
	if _, err := r.Ask(t.Context(), other); err != nil {
		t.Error(err)
	}
	// A lasting failure is remembered, so a resumed run does not repeat it.
	third := question
	third.User = "third"
	m.err = TimedOut
	n := m.n
	for range 2 {
		if _, err := r.Ask(t.Context(), third); !errors.Is(err, TimedOut) {
			t.Errorf("%v", err)
		}
	}
	if m.n != n+1 {
		t.Errorf("asked %d times", m.n-n)
	}
}

func TestJournalRefusesOtherFilesAndSecondRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes")
	if err := os.WriteFile(path, []byte("my notes\nsecond line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenJournal(path); err == nil {
		t.Error("another file was taken for a journal")
	}
	if b, _ := os.ReadFile(path); string(b) != "my notes\nsecond line\n" {
		t.Error("another file was changed")
	}
	path += ".journal"
	_ = journal(t, path)
	if _, err := OpenJournal(path); err == nil {
		t.Error("two runs share a journal")
	}
}

func TestPicturesAreShrunkUprightAndBare(t *testing.T) {
	m := image.NewRGBA(image.Rect(0, 0, 900, 300))
	for y := range 300 {
		for x := range 900 {
			m.Set(x, y, color.RGBA{uint8(x / 4), uint8(y / 2), uint8(x ^ y), 255})
		}
	}
	path := filepath.Join(t.TempDir(), "p.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, m); err != nil {
		t.Fatal(err)
	}
	f.Close()
	p := NewPreparer(450)
	defer p.Close()
	b, err := p.Prepare(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	c, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil || c.Width != 450 || c.Height != 150 {
		t.Errorf("%+v %v", c, err)
	}
	text := filepath.Join(t.TempDir(), "p.txt")
	if err := os.WriteFile(text, []byte("not a picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{text, path + ".missing"} {
		if _, err := p.Prepare(t.Context(), bad); !errors.Is(err, ErrSkipped) {
			t.Errorf("%v", err)
		}
	}

	// Two pixels, red on the left: the red one must end up where EXIF says.
	two := pixel.Reduced{W: 2, H: 1, RGB: []uint8{255, 0, 0, 0, 0, 255}}
	for orientation, at := range map[int]image.Point{1: {0, 0}, 2: {1, 0}, 3: {1, 0}, 4: {0, 0}, 5: {0, 0}, 6: {0, 0}, 7: {0, 1}, 8: {0, 1}} {
		out := pixel.Upright(two, orientation)
		if r, _, _, _ := out.At(at.X, at.Y).RGBA(); r == 0 || orientation >= 5 != (out.Bounds().Dy() == 2) {
			t.Errorf("orientation %d: %v", orientation, out)
		}
	}
}

func TestJournalKeepsOtherWork(t *testing.T) {
	path := filepath.Join(t.TempDir(), "j")
	type work struct{ Words []string }
	j := journal(t, path)
	var got work
	if j.Recall("a", &got) {
		t.Error("unknown work was found")
	}
	for key, w := range map[string]work{"a": {[]string{"one"}}, "b": {[]string{"two"}}, "big": {[]string{strings.Repeat("x", 2<<20)}}} {
		if err := j.Keep(key, w); err != nil {
			t.Fatal(key, err)
		}
	}
	if err := j.Keep("a", work{[]string{"newer"}}); err != nil {
		t.Fatal(err)
	}
	check := func(j *Journal) {
		t.Helper()
		var a, b, big work
		if !j.Recall("a", &a) || a.Words[0] != "newer" || !j.Recall("b", &b) || b.Words[0] != "two" || j.Recall("big", &big) || j.Kept() != 2 || j.Answers() != 0 {
			t.Errorf("%v %v kept=%d answers=%d", a, b, j.Kept(), j.Answers())
		}
	}
	check(j)
	j.Close()

	// A crash leaves half a line. What came before is still good.
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("0000 {\"key\":\"c\",\"sta"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	j = journal(t, path)
	check(j)
	if j.Damaged != 1 {
		t.Errorf("%d damaged lines", j.Damaged)
	}
	if err := j.Keep("c", work{[]string{"three"}}); err != nil || !j.Recall("c", &got) || got.Words[0] != "three" {
		t.Errorf("%v %v", got, err)
	}
	// Without a file, work is not kept, and nothing fails.
	if j = journal(t, ""); j.Keep("a", got) != nil {
		t.Error("a run without a journal failed")
	}
}
