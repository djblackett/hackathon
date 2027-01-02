package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/engine/enginetest/corpus"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

func symlink(t *testing.T, to, from string) {
	t.Helper()
	if err := os.Symlink(to, from); err != nil {
		t.Skip("no links here:", err)
	}
}

// spare is a copy of the recovered files that a test may change.
func spare(t *testing.T) place {
	t.Helper()
	from, dir := recovered(t), t.TempDir()
	p := place{files: filepath.Join(dir, "files"), w: At(filepath.Join(dir, "review"))}
	if err := os.CopyFS(p.files, os.DirFS(from.files)); err != nil {
		t.Fatal(err)
	}
	return p
}

// Counting opens nothing, follows nothing and says what a scan will leave out.
func TestSurvey(t *testing.T) {
	e, p := without(t), spare(t)
	before := digests(t, p.files)
	x, err := e.Survey(t.Context(), []string{p.files, p.files})
	if err != nil {
		t.Fatal(err)
	}
	s, err := x.Result()
	if err != nil || s.Files != len(before) || s.Bytes == 0 || s.Largest == 0 || s.Links+s.Special+s.Closed+s.Cloud+s.Reviews != 0 {
		t.Fatalf("%+v %v", s, err)
	}
	if !mapsEqual(before, digests(t, p.files)) {
		t.Error("counting changed a file")
	}
	old := p.at("old review")
	if err := os.Mkdir(old, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{JobFile, JournalFile} {
		if err := os.WriteFile(filepath.Join(old, name), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// The second folder is in the first and counts once.
	x, err = e.Survey(t.Context(), []string{p.files, old})
	if err != nil {
		t.Fatal(err)
	}
	if s, err = x.Result(); err != nil || s.Reviews != 1 || s.Files != len(before)+2 {
		t.Errorf("%+v %v", s, err)
	}
	symlink(t, p.files, p.at("round"))
	symlink(t, p.at("nowhere"), p.at("dangling"))
	x, err = e.Survey(t.Context(), []string{p.files})
	if err != nil {
		t.Fatal(err)
	}
	if s, err = x.Result(); err != nil || s.Links != 2 || s.Files != len(before)+2 {
		t.Errorf("a circle of links: %+v %v", s, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	x, err = e.Survey(ctx, []string{p.files})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := x.Result(); !errors.Is(err, ErrCancelled) {
		t.Errorf("%v", err)
	}
}

func TestLook(t *testing.T) {
	dir := t.TempDir()
	if p := Look(dir); p.Problem != "" || p.Volume == "" {
		t.Errorf("%+v", p)
	}
	file := filepath.Join(dir, "x")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{file, filepath.Join(dir, "gone"), "relative", ""} {
		if Look(bad).Problem == "" {
			t.Errorf("%q was accepted", bad)
		}
	}
	if runtime.GOOS == "windows" { // the top of a share, without asking for it
		for _, share := range []string{`\\nobody.invalid\x`, `\\nobody.invalid\x\`, `C:\`} {
			if !straight(share) {
				t.Errorf("%s is no link", share)
			}
		}
		if utils.VolumeOf(`\\nobody.invalid\x`) != utils.VolumeNetwork {
			t.Error("a share")
		}
	}
	real := filepath.Join(dir, "real")
	if err := os.MkdirAll(filepath.Join(real, "below"), 0o700); err != nil {
		t.Fatal(err)
	}
	symlink(t, real, filepath.Join(dir, "link"))
	for _, bad := range []string{"link", filepath.Join("link", "below")} {
		if p := Look(filepath.Join(dir, bad)); !strings.Contains(p.Problem, "ink") {
			t.Errorf("%+v", p)
		}
	}
}

// A careful scan says why it left a file alone, and counts as it goes.
func TestACarefulScan(t *testing.T) {
	e, p := without(t), spare(t)
	if err := os.WriteFile(p.at("again.bin"), must(os.ReadFile(p.at("noise.bin"))), 0o600); err != nil {
		t.Fatal(err)
	}
	symlink(t, p.at("noise.bin"), p.at("link.bin"))
	c := Defaults()
	c.Job.Careful = true
	c.Preferences.Without = []app.Part{app.PartOCR, app.PartLabels}
	x, err := e.Scan(t.Context(), Request{Workspace: p.w, Roots: []string{p.files}, Config: c})
	if err != nil {
		t.Fatal(err)
	}
	changes, stop := x.Watch()
	defer stop()
	for s := range changes {
		if s.Stage != app.StageList && s.Done > s.Total {
			t.Errorf("%d of %d files at %s", s.Done, s.Total, s.Stage)
		}
		if n := s.Counts; n.Opened+n.Failed+n.LeftOut > n.Found {
			t.Errorf("%+v", n)
		}
	}
	s := x.Wait()
	if n := s.Counts; n.Found != 9 || n.LeftOut != 1 || n.Opened+n.Failed != 8 {
		t.Errorf("%+v", n)
	}
	cat, err := p.w.OpenCatalog()
	if err != nil {
		t.Fatal(err)
	}
	o := cat.Overview()
	if len(o.Refusals) == 0 || !slices.ContainsFunc(o.Refusals, func(r Reason) bool { return strings.Contains(r.Why, "link") && r.Files == 1 }) {
		t.Errorf("%+v", o.Refusals)
	}
	for _, r := range o.Refusals {
		if q, err := cat.Files(FileQuery{Reasons: []string{r.Why}, Window: all}); err != nil || q.Total != r.Files {
			t.Errorf("%q leads to %d files, not %d: %v", r.Why, q.Total, r.Files, err)
		}
	}
	for _, x := range cat.Head().Components {
		if (x.Part == app.PartOCR || x.Part == app.PartLabels) && x.State != "not-used" {
			t.Errorf("%+v", x)
		}
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

func TestPartsThatAreTurnedOff(t *testing.T) {
	c := Defaults()
	for _, bad := range [][]app.Part{{"cloud"}, {app.PartOCR}} {
		c.Preferences.Without, c.Job.Require = bad, []app.Part{app.PartOCR}
		if _, err := New(Models{}).Analysis(c); !errors.As(err, new(SettingError)) {
			t.Errorf("%v: %v", bad, err)
		}
	}
	find := func(c Config) map[string]Ability {
		all, err := without(t).Abilities(t.Context(), c)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]Ability{}
		for _, a := range all {
			out[a.ID] = a
		}
		return out
	}
	c = Defaults()
	c.Preferences.Without = []app.Part{app.PartOCR}
	a := find(c)
	if x := a[AbleOCR]; x.On || x.Standing != StandMissing || x.Detail == "" {
		t.Errorf("%+v", x)
	}
	if x := a[AblePages]; x.On {
		t.Errorf("pages without recognition: %+v", x)
	}
	if x := a[AbleDescribe]; x.On || !x.Depth || x.Standing != StandModel {
		t.Errorf("%+v", x)
	}
	if x := a[AbleNames]; !x.On || x.Standing != StandAlways {
		t.Errorf("%+v", x)
	}
	c.Preferences.Profile = app.Balanced
	if x := find(c)[AbleDescribe]; !x.On || x.Depth {
		t.Errorf("%+v", x)
	}
	for _, r := range Readers(c) {
		if r.Contained {
			t.Errorf("%s is called contained, and no reader of a scan is", r.Name)
		}
	}
}

// The results never get among the files, never into a folder that exists, and
// two programs never get the same one.
func TestReserve(t *testing.T) {
	parent, source := filepath.Join(t.TempDir(), "kept"), filepath.Join(t.TempDir(), "My: files")
	if runtime.GOOS == "windows" {
		source = filepath.Join(filepath.Dir(source), "My files")
	}
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 1, 2, 3, 0, 0, 0, time.UTC)
	seen := map[string]bool{}
	got := make(chan string, 8)
	for range cap(got) {
		go func() {
			w, err := Reserve(parent, []string{source}, now)
			if err != nil {
				t.Error(err)
			}
			got <- w.Dir
		}()
	}
	for range cap(got) {
		seen[<-got] = true
	}
	if len(seen) != cap(got) {
		t.Errorf("%d folders for %d scans: %v", len(seen), cap(got), seen)
	}
	for dir := range seen {
		if name := filepath.Base(dir); !strings.HasPrefix(name, "2027-01-02 My") || strings.ContainsAny(name, `:*?"<>|`) {
			t.Error(name)
		}
		At(dir).Abandon()
		if _, err := os.Lstat(dir); !os.IsNotExist(err) {
			t.Error("an empty folder stays")
		}
	}
	if _, err := Reserve(filepath.Join(source, "results"), []string{source}, now); err == nil {
		t.Error("the results are among the files")
	}
	if left, _ := os.ReadDir(source); len(left) > 0 {
		t.Errorf("something was made among the files: %v", left)
	}
	w, err := Reserve(parent, []string{source}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.File("x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if w.Abandon(); len(must2(os.ReadDir(w.Dir))) != 1 {
		t.Error("a folder in use was removed")
	}
	if got := Title([]string{strings.Repeat("ö", 90), "b"}, now); len([]rune(got)) > 70 {
		t.Error(got)
	}
}

func must2[T any](x T, err error) T {
	if err != nil {
		panic(err)
	}
	return x
}

func TestRecent(t *testing.T) {
	l := Library{filepath.Join(t.TempDir(), "app")}
	if len(l.Recent()) != 0 {
		t.Error("something was there")
	}
	now := time.Now()
	done := make(chan error, 40)
	dirs := make([]string, cap(done))
	for i := range dirs {
		dirs[i] = filepath.Join(l.Dir, strings.Repeat("x", i+1))
	}
	for _, d := range dirs[:5] { // several windows at once
		go func() { done <- l.Remember(At(d), now) }()
	}
	for range 5 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if len(l.Recent()) != 5 {
		t.Errorf("an entry is lost: %v", l.Recent())
	}
	for _, d := range append(dirs, dirs[3]) {
		if err := l.Remember(At(d), now); err != nil {
			t.Fatal(err)
		}
	}
	all := l.Recent()
	if len(all) != mostRecent || all[0].Dir != dirs[3] || all[1].Dir != dirs[39] {
		t.Errorf("%d %+v", len(all), all[:2])
	}
	if err := l.Forget(dirs[3]); err != nil || l.Recent()[0].Dir != dirs[39] {
		t.Error(err, l.Recent()[0])
	}
	list := filepath.Join(l.Dir, recentFile)
	if err := os.WriteFile(list, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := l.Remember(At(dirs[0]), now); err != nil || len(l.Recent()) != 1 {
		t.Errorf("a damaged list: %v %v", err, l.Recent())
	}
	later := `{"schema":"recent-9","visits":[]}`
	if err := os.WriteFile(list, []byte(later), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := l.Remember(At(dirs[0]), now); err == nil || string(must(os.ReadFile(list))) != later {
		t.Error("the list of a later version was replaced")
	}
}

func TestGlanceWritesNothing(t *testing.T) {
	w := At(filepath.Join(t.TempDir(), "w"))
	if g := w.Glance(); g.Problem == "" {
		t.Errorf("%+v", g)
	}
	if err := w.Make(); err != nil {
		t.Fatal(err)
	}
	if g := w.Glance(); g.Problem == "" {
		t.Errorf("%+v", g)
	}
	if err := w.keep(Record{Roots: []string{"/x"}, Status: Status{State: Running, Counts: app.Counts{Found: 7}}}); err != nil {
		t.Fatal(err)
	}
	if g := w.Glance(); g.Problem != "" || g.State != Interrupted || g.Found != 7 || g.Result || g.Part {
		t.Errorf("%+v", g)
	}
	if all := must2(os.ReadDir(w.Dir)); len(all) != 1 {
		t.Errorf("something was written: %v", all)
	}
	release, err := w.hold(jobLock)
	if err != nil {
		t.Fatal(err)
	}
	if g := w.Glance(); g.State != Running {
		t.Errorf("a scan in another window: %+v", g)
	}
	release()
	if err := os.WriteFile(w.File(JobFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if g := w.Glance(); g.Problem == "" || g.State != "" {
		t.Errorf("%+v", g)
	}
}

// Two windows, or two questions of one, may look at the same moment. None may
// take another look for a scan that runs.
func TestLooksDoNotDisturbEachOther(t *testing.T) {
	w := At(filepath.Join(t.TempDir(), "w"))
	if err := w.Make(); err != nil {
		t.Fatal(err)
	}
	if err := w.keep(Record{Roots: []string{"/x"}, Status: Status{State: Running}}); err != nil {
		t.Fatal(err)
	}
	release, err := w.hold(jobLock) // leaves the lock behind, as a scan does
	if err != nil {
		t.Fatal(err)
	}
	release()
	var wrong atomic.Int32
	var wait sync.WaitGroup
	for range 8 {
		wait.Go(func() {
			for range 200 {
				if r, err := w.Record(); w.Glance().State != Interrupted || err != nil || r.Status.State != Interrupted {
					wrong.Add(1)
				}
			}
		})
	}
	wait.Wait()
	if n := wrong.Load(); n > 0 {
		t.Errorf("%d of 1600 looks found a scan that isn't there", n)
	}
}

// until cancels a scan when it gets somewhere, and returns how it ended.
func until(t *testing.T, x *Job, there func(Status) bool) Status {
	t.Helper()
	changes, stop := x.Watch()
	defer stop()
	for s := range changes {
		if there(s) {
			x.Cancel()
			break
		}
	}
	return x.Wait()
}

// A scan can be stopped in every step. It keeps what it finished, and goes on
// with the same folders and settings to the same result.
func TestStoppingInEveryStep(t *testing.T) {
	e, p := without(t), recovered(t)
	before := digests(t, p.files)
	c := Defaults()
	c.Job.RecoverDamaged = true
	whole := p
	whole.w = At(filepath.Join(t.TempDir(), "whole"))
	scanned(t, e, whole, func(q *Request) { q.Config = c })
	want := must2(whole.w.OpenCatalog()).Overview()
	for _, step := range []string{"", StepAnalyze, StepRelate, StepCombine, StepCollect} {
		w := At(filepath.Join(t.TempDir(), "w"))
		q := Request{Workspace: w, Roots: []string{p.files}, Config: c}
		x, err := e.Scan(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		s := until(t, x.Job, func(s Status) bool {
			return step == "" || slices.ContainsFunc(s.Steps, func(x Step) bool { return x.Name == step && x.State == "running" })
		})
		if s.State != Cancelled && s.State != Completed || s.Saving || s.State == Cancelled && s.CancelRequested.IsZero() {
			t.Errorf("%q: %+v", step, s)
		}
		if s.State == Completed {
			t.Logf("%q was over before it could be stopped", step)
			continue
		}
		if w.Scanned() || w.Glance().State != Cancelled {
			t.Errorf("%q: a stopped scan left results: %+v", step, w.Glance())
		}
		r, err := e.Resumption(t.Context(), w)
		if err != nil || r.Problem != "" || r.Replaces || !slices.Equal(r.Roots, q.Roots) || !r.Config.Job.RecoverDamaged {
			t.Fatalf("%q: %+v %v", step, r, err)
		}
		if x, err = e.Scan(t.Context(), Request{Workspace: w, Roots: r.Roots, Config: r.Config, Replace: r.Replaces}); err != nil {
			t.Fatal(err)
		}
		if _, err := x.Result(); err != nil {
			t.Fatalf("%q: %v", step, err)
		}
		if got := must2(w.OpenCatalog()).Overview(); got.Own != want.Own || got.Damaged != want.Damaged || got.Equal != want.Equal || got.Related.Files != want.Related.Files || got.Collections.All != want.Collections.All {
			t.Errorf("%q: going on gave %+v, not %+v", step, got, want)
		}
		if r, _ := e.Resumption(t.Context(), w); r.Problem == "" {
			t.Errorf("%q: a finished scan goes on", step)
		}
	}
	if !mapsEqual(before, digests(t, p.files)) {
		t.Error("a source changed")
	}
}

// collected writes the made-up collection, which reaches more stages than the
// few recovered files.
func collected(t *testing.T, sets int) place {
	t.Helper()
	dir := t.TempDir()
	p := place{files: filepath.Join(dir, "files"), w: At(filepath.Join(dir, "review"))}
	for name, b := range must2(corpus.Collection(sets)) {
		path := filepath.Join(p.files, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

// readers lists the processes that this one started, on Linux.
func readers(t *testing.T) (out []int) {
	t.Helper()
	if runtime.GOOS != "linux" {
		return nil
	}
	for _, e := range must2(os.ReadDir("/proc")) {
		id, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, _ := os.ReadFile("/proc/" + e.Name() + "/stat")
		_, rest, _ := strings.Cut(string(b), ") ")
		if f := strings.Fields(rest); len(f) > 1 && f[1] == strconv.Itoa(os.Getpid()) {
			out = append(out, id)
		}
	}
	return out
}

// The same for each stage, as every one has its own workers.
func TestStoppingInEveryStage(t *testing.T) {
	e, p := without(t), collected(t, 2)
	before := digests(t, p.files)
	c := Defaults()
	c.Job.RecoverDamaged, c.Job.Careful = true, true
	c.Preferences.Workers = 2
	scan := func(w Workspace) *Job {
		x, err := e.Scan(t.Context(), Request{Workspace: w, Roots: []string{p.files}, Config: c})
		if err != nil {
			t.Fatal(err)
		}
		return x.Job
	}
	stages := []app.Stage{}
	whole := scan(p.w)
	changes, stop := whole.Watch()
	for s := range changes {
		if s.Stage != "" && !slices.Contains(stages, s.Stage) {
			stages = append(stages, s.Stage)
		}
	}
	stop()
	if s := whole.Wait(); !s.State.Final() || whole.Err() != nil {
		t.Fatal(whole.Err())
	}
	if len(stages) < 8 {
		t.Errorf("only %v", stages)
	}
	want := must2(p.w.OpenCatalog()).Overview()
	stopped := 0
	for _, stage := range stages {
		w := At(filepath.Join(t.TempDir(), "w"))
		x := scan(w)
		s := until(t, x, func(s Status) bool { return s.Stage == stage })
		if left := readers(t); len(left) > 0 {
			t.Errorf("%s: processes are left: %v", stage, left)
		}
		if s.State != Cancelled {
			t.Logf("%s was over before it could be stopped: %s", stage, s.State)
			continue
		}
		stopped++
		if took := s.Ended.Sub(s.CancelRequested); took > 10*time.Second {
			t.Errorf("%s: stopping took %s", stage, took)
		}
		if w.Scanned() {
			t.Errorf("%s: a stopped scan left results", stage)
		}
		x = scan(w)
		if x.Wait(); x.Err() != nil {
			t.Fatalf("%s: %v", stage, x.Err())
		}
		if got := must2(w.OpenCatalog()).Overview(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: going on gave\n%+v, not\n%+v", stage, got, want)
		}
	}
	if stopped < len(stages)/2 {
		t.Errorf("only %d of %v could be stopped", stopped, stages)
	}
	if !mapsEqual(before, digests(t, p.files)) {
		t.Error("a source changed")
	}
}

// A reader that dies costs its file at most, and is said.
func TestReadersThatDie(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("finds processes in /proc")
	}
	e, p := without(t), collected(t, 8)
	x, err := e.Scan(t.Context(), Request{Workspace: p.w, Roots: []string{p.files}, Config: Defaults()})
	if err != nil {
		t.Fatal(err)
	}
	killed := 0
	for s := x.Status(); !s.State.Final() && killed < 6; s = x.Status() {
		for _, id := range readers(t) {
			if r, err := os.FindProcess(id); err == nil && r.Kill() == nil {
				killed++
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := x.Result(); err != nil {
		t.Fatal(err)
	}
	s, o := x.Status(), must2(p.w.OpenCatalog()).Overview()
	if killed == 0 || o.Files != 128 || s.Counts.Opened+s.Counts.Failed != 128 || len(readers(t)) > 0 {
		t.Errorf("%d killed: %+v %+v", killed, s, o)
	}
	t.Logf("%d readers killed: %d files with errors, %d unreadable", killed, s.Counts.Failed, o.Unreadable)
}

func TestResumption(t *testing.T) {
	e, p := without(t), recovered(t)
	if _, err := e.Resumption(t.Context(), p.w); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
	if err := p.w.Make(); err != nil {
		t.Fatal(err)
	}
	r := Record{Roots: []string{p.files}, Config: Defaults(), Status: Status{Kind: "scan", State: Running}, Parts: []app.Part{app.PartOCR}}
	look := func(change func(*Record)) Resumption {
		t.Helper()
		x := r
		change(&x)
		if err := p.w.keep(x); err != nil {
			t.Fatal(err)
		}
		out, err := e.Resumption(t.Context(), p.w)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if x := look(func(*Record) {}); x.Problem != "" || !slices.Equal(x.Lost, []app.Part{app.PartOCR}) {
		t.Errorf("a part that is gone: %+v", x)
	}
	for name, change := range map[string]func(*Record){
		"no folders":       func(r *Record) { r.Roots = nil },
		"a missing folder": func(r *Record) { r.Roots = []string{p.at("gone")} },
		"other settings":   func(r *Record) { r.Config.Preferences.Workers = 99 },
		"finished":         func(r *Record) { r.Status.State = Completed },
		"another job":      func(r *Record) { r.Status.Kind = "group" },
	} {
		if look(change).Problem == "" {
			t.Errorf("%s: it would go on", name)
		}
	}
	if runtime.GOOS == "windows" { // named, and not asked for
		far := `\\nobody.invalid\x`
		if x := look(func(r *Record) { r.Roots = []string{far} }); x.Problem != "" || !slices.Equal(x.Far, []string{far}) {
			t.Errorf("%+v", x)
		}
	}
	release, err := p.w.hold(jobLock)
	if err != nil {
		t.Fatal(err)
	}
	if look(func(*Record) {}).Problem == "" {
		t.Error("it goes on twice at once")
	}
	release()

	// A journal that is none is refused, and stays as it was.
	junk := []byte("this is no journal\n")
	if err := os.WriteFile(p.w.File(JournalFile), junk, 0o600); err != nil {
		t.Fatal(err)
	}
	x, err := e.Scan(t.Context(), Request{Workspace: p.w, Roots: []string{p.files}, Config: Defaults()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := x.Result(); !errors.Is(err, ErrJournal) || string(must(os.ReadFile(p.w.File(JournalFile)))) != string(junk) {
		t.Errorf("%v", err)
	}
}

// Finished work is taken from the journal, but only for files that are the same.
func TestGoingOnReadsChangedFilesAgain(t *testing.T) {
	e, p := without(t), spare(t)
	s := scanned(t, e, p, nil)
	if s.Kept != 0 {
		t.Errorf("a first scan found %d results", s.Kept)
	}
	if err := os.WriteFile(p.at("noise.bin"), []byte("# Harbour report\n\nThe harbour was quiet, and the boats stayed in.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s = scanned(t, e, p, func(q *Request) { q.Replace = true })
	if s.Kept == 0 {
		t.Error("nothing was kept")
	}
	c := must2(p.w.OpenCatalog())
	f, err := c.Files(FileQuery{Text: "noise.bin", Window: all})
	if err != nil || f.Total != 1 || f.Items[0].Proposed == "" {
		t.Errorf("the changed file was not read again: %+v %v", f, err)
	}
}

// A source that goes away is no folder of unreadable files, and replaces nothing.
func TestASourceThatGoesAway(t *testing.T) {
	e, p := without(t), spare(t)
	scanned(t, e, p, nil)
	old := must(os.ReadFile(p.w.File(app.NamesFile)))
	away := p.files + " away"
	c := Defaults()
	c.Job.Careful = true
	x, err := e.Scan(t.Context(), Request{Workspace: p.w, Roots: []string{p.files}, Config: c, Replace: true})
	if err != nil {
		t.Fatal(err)
	}
	gone := false
	changes, stop := x.Watch()
	defer stop()
	for s := range changes {
		// Windows refuses this while a file is open.
		if !gone && s.Stage != "" && os.Rename(p.files, away) == nil {
			gone = true
		}
	}
	if s := x.Wait(); gone && (s.State != Failed || !errors.Is(x.Err(), ErrSourceGone)) {
		t.Errorf("%+v", s)
	}
	if !gone {
		t.Skip("the folder could not be taken away")
	}
	if string(must(os.ReadFile(p.w.File(app.NamesFile)))) != string(old) {
		t.Error("the earlier report was replaced")
	}
	if r, err := e.Resumption(t.Context(), p.w); err != nil || r.Problem == "" {
		t.Errorf("%+v %v", r, err)
	}
	if err := os.Rename(away, p.files); err != nil {
		t.Fatal(err)
	}
	if r, err := e.Resumption(t.Context(), p.w); err != nil || r.Problem != "" || !r.Replaces {
		t.Errorf("%+v %v", r, err)
	}
}

func TestRecordedLocations(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(t.TempDir(), "alias")
	join(t, dir, link)
	if RecordedLocal(link) || RecordedLocal(filepath.Join(link, "missing")) || At(link).LocalRecord() {
		t.Fatal("accepted a linked parent or workspace")
	}
	if !At(dir).LocalRecord() {
		t.Fatal("ordinary local folder refused")
	}
	join(t, t.TempDir(), filepath.Join(dir, UnfinishedDir))
	if At(dir).LocalRecord() {
		t.Fatal("accepted linked unfinished results")
	}
}

// A blocked output path must not turn partial reports into a complete review.
func TestBlockedReportPublication(t *testing.T) {
	p := spare(t)
	if err := p.w.Make(); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p.w.File(app.RelationsFile), 0700); err != nil {
		t.Fatal(err)
	}
	task, err := without(t).Scan(t.Context(), Request{Workspace: p.w, Roots: []string{p.files}, Config: Defaults()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := task.Result(); err == nil || task.Status().State != Failed || p.w.Scanned() || p.w.Glance().Result {
		t.Fatalf("blocked publication: %v, %+v", err, p.w.Glance())
	}
}
