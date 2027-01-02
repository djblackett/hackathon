package bridge

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/engine/enginetest/corpus"
)

// table is a desk with folders that the dialogs return in turn.
type table struct {
	*Desk
	r      *Review
	source string
	base   string // of this program
	next   []string
	quits  int
	demo   string
	looks  []string
}

func desk(t *testing.T, sets int) *table {
	t.Helper()
	t.Setenv("PATH", t.TempDir()) // no optional programs
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	x := &table{source: filepath.Join(dir, "My files"), base: filepath.Join(dir, "app")}
	all, err := corpus.Collection(sets)
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range all {
		path := filepath.Join(x.source, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w := watch(t, x.source)
	t.Cleanup(func() { unchanged(t, w, "the whole test") })
	x.open(t)
	return x
}

// open starts the program again.
func (x *table) open(t *testing.T) {
	t.Helper()
	ask := func() (string, error) {
		if len(x.next) == 0 {
			return "", nil
		}
		dir := x.next[0]
		x.next = x.next[1:]
		return dir, nil
	}
	x.r = New(ask)
	d := NewDesk(x.r, engine.New(engine.Models{}), engine.Library{Dir: x.base}, Dialogs{Source: ask, Place: ask, Quit: func() { x.quits++ }, Demo: x.demo, Appearance: func(s string) { x.looks = append(x.looks, s) }})
	x.Desk = d
	t.Cleanup(func() { d.ServiceShutdown() })
}

func (x *table) choose(t *testing.T, dirs ...string) {
	t.Helper()
	for i, dir := range dirs {
		x.next = []string{dir}
		if s, err := x.ChooseSource(i > 0); err != nil || s == nil {
			t.Fatal(s, err)
		}
	}
}

func (x *table) begin(t *testing.T) Progress {
	t.Helper()
	p, err := x.Begin(usual(), false)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// wait follows a job as the page does and checks what it may never say.
func (x *table) wait(t *testing.T, id int, until func(Progress) bool) Progress {
	t.Helper()
	stage, done := app.Stage(""), 0
	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		p, err := x.Progress(id)
		if err != nil {
			t.Fatal(err)
		}
		if p.Job != id || p.Total > 0 && p.Done > p.Total || p.Stage == stage && p.Done < done || p.Over != p.State.Final() {
			t.Errorf("%+v", p)
		}
		stage, done = p.Stage, p.Done
		if until(p) {
			return p
		}
		if p.Over {
			t.Fatalf("over too early: %+v", p)
		}
	}
	t.Fatal("too slow")
	return Progress{}
}

func over(p Progress) bool { return p.Over }

// From the first start of the program to its results, and back to them later.
func TestFirstUse(t *testing.T) {
	x := desk(t, 3)
	h := x.Home()
	if len(h.Recent) != 0 || h.Job != 0 || h.Contained || h.Settings.OCR || h.Settings.Labels || h.Settings.Describe || h.Settings.Recover || h.Settings.Depth != app.Fast {
		t.Errorf("%+v", h)
	}
	if _, err := os.Lstat(x.base); !os.IsNotExist(err) {
		t.Error("the first look made a folder")
	}
	if c, err := x.Check(h.Settings); err != nil || len(c.Problems) == 0 {
		t.Errorf("an empty selection: %+v %v", c, err)
	}
	if _, err := x.Begin(h.Settings, false); err == nil {
		t.Error("an empty selection was started")
	}
	if s, err := x.ChooseSource(false); s != nil || err != nil {
		t.Error("a cancelled dialog", s, err)
	}
	x.choose(t, x.source)
	count, err := x.Count()
	if err != nil {
		t.Fatal(err)
	}
	for count.Running {
		if count, err = x.Counting(count.ID); err != nil {
			t.Fatal(err)
		}
	}
	if !count.Whole || count.Found.Files != 48 {
		t.Errorf("%+v", count)
	}
	c, err := x.Check(h.Settings)
	if err != nil || len(c.Problems) > 0 || len(c.Roots) != 1 || !c.Place.Usual || c.NeededMB < 1 || c.FreeDiskMB < 1 || len(c.Abilities) == 0 || len(c.Readers) == 0 {
		t.Errorf("%+v %v", c, err)
	}
	if _, err := os.Lstat(x.base); !os.IsNotExist(err) {
		t.Error("something was written before the start")
	}
	p := x.begin(t)
	if _, err := x.Begin(h.Settings, false); !errors.Is(err, errBusy) {
		t.Errorf("a second analysis at once: %v", err)
	}
	if _, err := x.Count(); !errors.Is(err, errBusy) {
		t.Errorf("%v", err)
	}
	p = x.wait(t, p.Job, over)
	if p.State != engine.Completed && p.State != engine.Warned || !p.Results || p.Part || p.GoOn || p.Counts.Opened+p.Counts.Failed != 48 || p.Problem != "" || p.LeftSeconds != -1 {
		t.Errorf("%+v", p)
	}
	s, err := x.Results(p.Job)
	if err != nil || s.Partial || len(s.Roots) != 1 || s.Place != p.Place {
		t.Fatalf("%+v %v", s, err)
	}
	o, err := x.r.Overview(s.Session)
	if err != nil || o.Files != 48 || o.Equal.Groups < 6 || o.Related == nil || o.Related.Families < 3 || o.Collections == nil || o.Damaged < 3 {
		t.Errorf("%+v %v", o, err)
	}
	if filepath.Dir(p.Place) != filepath.Join(x.base, "Analyses") {
		t.Error(p.Place)
	}

	// Another start of the program finds it again.
	x.open(t)
	h = x.Home()
	if len(h.Recent) != 1 || !h.Recent[0].CanOpen || h.Recent[0].CanGoOn || h.Recent[0].Found != 48 || h.Recent[0].Title != filepath.Base(p.Place) {
		t.Fatalf("%+v", h.Recent)
	}
	id := h.Recent[0].ID
	if s, err := x.OpenKnown(id, false); err != nil || !s.Complete {
		t.Errorf("%+v %v", s, err)
	}
	if g, err := x.LookAtKnown(id); err != nil || g.Problem == "" {
		t.Errorf("a finished analysis goes on: %+v %v", g, err)
	}
	if _, err := x.GoOn(id, false); err == nil {
		t.Error("a finished analysis goes on")
	}
	if err := x.Forget(id); err != nil || len(x.Home().Recent) != 0 {
		t.Error("it is still listed", err)
	}
	if _, err := os.Lstat(filepath.Join(p.Place, app.NamesFile)); err != nil {
		t.Error("forgetting deleted results:", err)
	}
	// Opening it with the dialog lists it again.
	x.next = []string{p.Place}
	if _, err := x.r.Open(); err != nil || len(x.Home().Recent) != 1 {
		t.Error(err)
	}
}

func TestStopAndGoOn(t *testing.T) {
	x := desk(t, 12)
	x.choose(t, x.source)
	p := x.begin(t)
	x.wait(t, p.Job, func(p Progress) bool { return p.Stage == app.StageOpen && p.Done > 20 })
	if err := x.Stop(p.Job + 1); err == nil {
		t.Error("another number stopped it")
	}
	if err := x.Stop(p.Job); err != nil {
		t.Fatal(err)
	}
	if q, _ := x.Progress(p.Job); !q.Over && q.State != engine.Cancelling {
		t.Errorf("it says %s while it stops", q.State)
	}
	p = x.wait(t, p.Job, over)
	if p.State != engine.Cancelled || p.Results || !p.Part || !p.GoOn || p.Problem != "" {
		t.Errorf("%+v", p)
	}
	s, err := x.Results(p.Job)
	if err != nil || !s.Partial || s.Complete || s.State != engine.Cancelled {
		t.Fatalf("%+v %v", s, err)
	}
	o, err := x.r.Overview(s.Session)
	if err != nil || o.Files != 192 || o.NotExamined == 0 || o.NotExamined == 192 || o.Related != nil {
		t.Errorf("%+v %v", o, err)
	}
	page, err := x.r.Files(s.Session, engine.FileQuery{Window: first(1)})
	if err != nil || len(page.Items) != 1 {
		t.Fatal(err)
	}
	if _, err := x.r.Inspect(s.Session, page.Items[0].ID); err != nil {
		t.Error(err)
	}

	x.open(t)
	h := x.Home()
	if len(h.Recent) != 1 || h.Recent[0].CanOpen || !h.Recent[0].CanPart || !h.Recent[0].CanGoOn || h.Recent[0].State != engine.Cancelled {
		t.Fatalf("%+v", h.Recent)
	}
	g, err := x.LookAtKnown(h.Recent[0].ID)
	if err != nil || g.Problem != "" || len(g.Roots) != 1 || len(g.Abilities) == 0 {
		t.Fatalf("%+v %v", g, err)
	}
	p, err = x.GoOn(g.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if p = x.wait(t, p.Job, over); !p.Results || p.Counts.Found != 192 {
		t.Errorf("%+v", p)
	}
	if left, _ := os.ReadDir(filepath.Dir(p.Place)); len(left) != 1 {
		t.Errorf("going on made another folder: %v", left)
	}
}

// Two programs share the list, never a folder, and never one analysis.
func TestTwoWindows(t *testing.T) {
	x := desk(t, 6)
	y := &table{source: x.source, base: x.base}
	y.open(t)
	x.choose(t, x.source)
	y.choose(t, y.source)
	p, q := x.begin(t), y.begin(t)
	if p.Place == q.Place {
		t.Fatal("both work in", p.Place)
	}
	h := y.Home()
	if len(h.Recent) != 2 {
		t.Fatalf("%+v", h.Recent)
	}
	for _, r := range h.Recent {
		if r.Dir != p.Place {
			continue
		}
		if r.State.Final() || r.CanGoOn || r.Here {
			t.Errorf("the analysis of the other window: %+v", r)
		}
		if g, err := y.LookAtKnown(r.ID); err != nil || g.Problem == "" {
			t.Errorf("%+v %v", g, err)
		}
	}
	if p, q = x.wait(t, p.Job, over), y.wait(t, q.Job, over); !p.Results || !q.Results {
		t.Errorf("%+v %+v", p, q)
	}
}

// What the page sends is checked as if a stranger had sent it.
func TestDeskRefuses(t *testing.T) {
	x := desk(t, 1)
	for name, change := range map[string]func(*Settings){
		"depth": func(s *Settings) { s.Depth = "endless" }, "workers": func(s *Settings) { s.Workers = 1000 }, "memory": func(s *Settings) { s.MemoryMB = 1 },
		"time": func(s *Settings) { s.Minutes = -1 }, "languages": func(s *Settings) { s.Languages = "eng --tessdata-dir /x" }, "no workers": func(s *Settings) { s.Workers = 0 },
		"free": func(s *Settings) { s.KeepFreeMB = 0 },
	} {
		s := usual()
		change(&s)
		x.choose(t, x.source)
		if _, err := x.Begin(s, false); err == nil {
			t.Errorf("%s was accepted", name)
		} else if strings.Contains(err.Error(), x.base) || strings.Contains(err.Error(), x.source) {
			t.Error("tells a path:", err)
		}
	}
	if left, _ := os.ReadDir(filepath.Join(x.base, "Analyses")); len(left) > 0 {
		t.Errorf("a refused analysis left %v", left)
	}
	// Places that don't work.
	file := filepath.Join(x.source, "set-0000", "list.json")
	for _, bad := range []string{file, filepath.Join(x.source, "gone")} {
		x.choose(t, bad)
		if c, err := x.Check(usual()); err != nil || len(c.Problems) == 0 {
			t.Errorf("%q: %+v %v", bad, c.Problems, err)
		}
		if _, err := x.Begin(usual(), false); err == nil {
			t.Errorf("%q was started", bad)
		}
	}
	x.choose(t, x.source)
	x.next = []string{filepath.Join(x.source, "set-0000")}
	if s, err := x.ChoosePlace(); err != nil || s.Place.Problem == "" || s.Place.Usual {
		t.Errorf("results among the files: %+v %v", s, err)
	}
	if _, err := x.Begin(usual(), false); err == nil {
		t.Error("results among the files")
	}
	if s := x.UsualPlace(); s.Place.Problem != "" || !s.Place.Usual {
		t.Errorf("%+v", s.Place)
	}
	// Removing needs the path that the page saw.
	if s := x.Remove(0, "other"); len(s.Roots) != 1 {
		t.Error("removed something else")
	}
	if s := x.Remove(0, x.source); len(s.Roots) != 0 {
		t.Error("not removed")
	}
	for _, id := range []int{-1, 0, 1, 99} {
		_, e1 := x.Progress(id)
		_, e2 := x.Results(id)
		_, e3 := x.OpenKnown(id, false)
		_, e4 := x.GoOn(id, false)
		_, e5 := x.LookAtKnown(id)
		_, e6 := x.Counting(id)
		for i, err := range []error{e1, e2, e3, e4, e5, e6, x.Stop(id), x.Forget(id)} {
			if err == nil {
				t.Errorf("call %d took the number %d", i, id)
			}
		}
	}
	// No method takes a path to open. Remove only compares one.
	for m := range reflect.TypeFor[*Desk]().Methods() {
		for i := 1; i < m.Type.NumIn(); i++ {
			if m.Type.In(i).Kind() == reflect.String && m.Name != "Remove" {
				t.Errorf("%s takes a text", m.Name)
			}
		}
	}
}

// A folder that says it was interrupted could have been written by anyone.
func TestAForgedRecord(t *testing.T) {
	x := desk(t, 1)
	dir := filepath.Join(t.TempDir(), "sent by somebody")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(x.source, link); err != nil {
		t.Skip(err)
	}
	b, err := json.Marshal(engine.Record{Schema: engine.JobSchema, Roots: []string{link}, Config: engine.Defaults(), Status: engine.Status{Kind: "scan", State: engine.Cancelled}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, engine.JobFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := x.library.Remember(engine.At(dir), time.Now()); err != nil {
		t.Fatal(err)
	}
	id := x.Home().Recent[0].ID
	if _, err := x.GoOn(id, false); err == nil {
		t.Error("it followed a link")
	}
	// Settings that the page could not have sent, and less care than it takes.
	rewrite := func(change func(*engine.Record)) {
		c := engine.Record{Schema: engine.JobSchema, Roots: []string{x.source}, Config: engine.Defaults(), Status: engine.Status{Kind: "scan", State: engine.Cancelled}}
		change(&c)
		b, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, engine.JobFile), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rewrite(func(*engine.Record) {})
	if _, err := x.GoOn(id, false); err == nil {
		t.Fatal("resumed without showing the folders")
	}
	if _, err := x.LookAtKnown(id); err != nil {
		t.Fatal(err)
	}
	rewrite(func(r *engine.Record) { r.Config.Preferences.Languages = "../../x" })
	if _, err := x.GoOn(id, false); !errors.Is(err, errSettings) {
		t.Error(err)
	}
	rewrite(func(r *engine.Record) { r.Roots = []string{t.TempDir()} })
	if _, err := x.GoOn(id, false); err == nil {
		t.Fatal("resumed with different folders")
	}
	rewrite(func(*engine.Record) {})
	if _, err := x.LookAtKnown(id); err != nil {
		t.Fatal(err)
	}
	p, err := x.GoOn(id, false)
	if err != nil || !x.job.conf.Job.Careful {
		t.Fatal(p, err)
	}
	x.wait(t, p.Job, over)
}

// One drive that does not answer says nothing about the others.
func TestASlowDrive(t *testing.T) {
	x := desk(t, 1)
	look := x.glance
	release := make(chan struct{})
	defer close(release)
	x.glance = func(dir string) engine.Glance {
		if strings.HasSuffix(dir, "slow") {
			<-release
		}
		return look(dir)
	}
	for _, name := range []string{"a", "b", "slow"} { // the last is asked first
		if err := x.library.Remember(engine.At(filepath.Join(x.base, name)), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	begin := time.Now()
	for _, r := range x.Home().Recent {
		if slow := r.Problem == "Its drive does not answer."; slow != (r.Title == "slow") {
			t.Errorf("%+v", r)
		}
	}
	if took := time.Since(begin); took > 2*glanceTime {
		t.Error(took)
	}
}

// Contained mode covers previews. An analysis says so and waits for a word.
func TestContainedModeIsNoPromise(t *testing.T) {
	t.Setenv("FILE_REVIEW_CONTAINED", "1")
	x := desk(t, 1)
	x.choose(t, x.source)
	c, err := x.Check(usual())
	if err != nil || !c.Contained {
		t.Fatalf("%+v %v", c, err)
	}
	for _, r := range c.Readers {
		if r.Contained {
			t.Errorf("%+v", r)
		}
	}
	if _, err := x.Begin(usual(), false); !errors.Is(err, errTrust) {
		t.Errorf("%v", err)
	}
	p, err := x.Begin(usual(), true)
	if err != nil {
		t.Fatal(err)
	}
	x.wait(t, p.Job, over)
}

func TestClosing(t *testing.T) {
	x := desk(t, 10)
	if !MayClose(x.Desk) {
		t.Error("an idle window stays open")
	}
	now := time.Now()
	x.now = func() time.Time { return now }
	x.choose(t, x.source)
	p := x.begin(t)
	if MayClose(x.Desk) {
		t.Error("closed without a question")
	}
	now = now.Add(time.Second)
	if q, _ := x.Progress(p.Job); !q.Closing {
		t.Error("the page doesn't hear of it")
	}
	now = now.Add(time.Minute)
	if MayClose(x.Desk) {
		t.Error("closed while the question is shown")
	}
	x.AnswerClosing(false)
	if q, _ := x.Progress(p.Job); q.Closing || q.Over || x.quits != 0 {
		t.Errorf("%+v", q)
	}
	// A page that does not answer does not hold the window.
	now = now.Add(time.Second)
	if MayClose(x.Desk) {
		t.Error("closed without a question")
	}
	now = now.Add(time.Minute)
	if !MayClose(x.Desk) {
		t.Error("a page that hangs keeps the window open")
	}
	x.AnswerClosing(true)
	if q, _ := x.Progress(p.Job); !q.Over || x.quits != 1 {
		t.Errorf("%+v", q)
	}
	if !MayClose(x.Desk) {
		t.Error("it stays open after its work")
	}
}

// The end of the program stops the work first.
func TestShutdownStopsTheJob(t *testing.T) {
	x := desk(t, 10)
	x.choose(t, x.source)
	p := x.begin(t)
	x.wait(t, p.Job, func(p Progress) bool { return p.Done > 5 })
	if err := x.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if g := engine.At(p.Place).Glance(); g.State != engine.Cancelled {
		t.Errorf("%+v", g)
	}
}
