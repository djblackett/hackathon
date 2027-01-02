package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/collect"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/preview"
	"github.com/djblackett/bootdev-hackathon/internal/resources"
	"github.com/djblackett/bootdev-hackathon/internal/vision/visiontest"
	"github.com/djblackett/bootdev-hackathon/internal/vlm/vlmtest"
)

func TestMain(m *testing.M) {
	WorkerMain()
	pretend()
	visiontest.Main()
	vlmtest.Main()
	os.Exit(m.Run())
}

func plenty(context.Context) resources.Free {
	return resources.Free{Memory: 1 << 20, Commit: 1 << 20, Disk: 1 << 20, GPU: resources.Unknown}
}

// without is an engine on a computer without any optional part.
func without(t *testing.T) *Engine {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	return New(Models{Vision: t.TempDir(), VLM: t.TempDir()}.Substitute(nil, nil, plenty))
}

func picture(t *testing.T) []byte {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, 320, 200))
	for y := range 200 {
		for x := range 320 {
			m.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(2 * y), uint8(x ^ y), 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// broken is an archive whose directory is gone.
func broken(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, name := range slices.Sorted(func(yield func(string) bool) {
		for n := range files {
			if !yield(n) {
				return
			}
		}
	}) {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(files[name]); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()[:bytes.LastIndex(b.Bytes(), []byte("PK\x01\x02"))-40]
}

type place struct {
	files string
	w     Workspace
	want  map[string]string // digests of the sources
}

func (p place) at(name string) string { return filepath.Join(p.files, name) }

func digests(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		out[path] = fmt.Sprintf("%x", sha256.Sum256(b))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func recovered(t *testing.T) place {
	t.Helper()
	dir := t.TempDir()
	p := place{files: filepath.Join(dir, "files"), w: At(filepath.Join(dir, "review"))}
	words := strings.Repeat("The regional survey counted every household twice and compared the results with older records. ", 12)
	html := "<!doctype html><html><head><title>Regional Population Report</title></head><body><h1>Regional Population Report</h1><p>" + words + "</p></body></html>"
	pic := picture(t)
	for name, b := range map[string][]byte{
		"a/report.html": []byte(html), "a/report-copy.html": []byte(html), "f0001": []byte("<!doctype html><html><body><div>Regional Population Report</div><p>" + words + "</p></body></html>"),
		"IMG_1.png": pic, "cut.png": pic[:len(pic)/2], "letters.zip": broken(t, map[string][]byte{"notes/one.txt": []byte("The first note."), "pic.png": pic, "z-last.txt": bytes.Repeat([]byte("lost "), 40)}),
		"noise.bin": {0, 1, 2, 0xff},
	} {
		if err := os.MkdirAll(filepath.Dir(p.at(name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p.at(name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p.want = digests(t, p.files)
	t.Cleanup(func() {
		if got := digests(t, p.files); !mapsEqual(got, p.want) {
			t.Errorf("the sources were changed: %v", got)
		}
	})
	return p
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func scanned(t *testing.T, e *Engine, p place, change func(*Request)) Status {
	t.Helper()
	q := Request{Workspace: p.w, Roots: []string{p.files}, Config: Defaults()}
	if change != nil {
		change(&q)
	}
	x, err := e.Scan(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := x.Result(); err != nil {
		t.Fatal(err)
	}
	return x.Status()
}

var all = Window{Limit: 100}

func paths[T any](t *testing.T, p Page[T], of func(T) string) []string {
	t.Helper()
	out := make([]string, len(p.Items))
	for i, x := range p.Items {
		out[i] = filepath.ToSlash(filepath.Base(of(x)))
	}
	return out
}

func yes(b bool) *bool { return &b }

// The whole workflow of a person, without the command line and without any
// optional part.
func TestFromFilesToAPlan(t *testing.T) {
	e, p := without(t), recovered(t)
	s := scanned(t, e, p, nil)
	if s.State != Completed || !slices.Equal(s.Finished, reports) || len(s.Limits) == 0 {
		t.Fatalf("%+v", s)
	}
	for _, x := range s.Steps {
		if x.State != "done" {
			t.Errorf("%+v", x)
		}
	}
	if _, err := os.Lstat(p.w.unfinished().Dir); !os.IsNotExist(err) {
		t.Error("the working folder is still there")
	}
	r, err := p.w.Record()
	if err != nil || r.Status.State != Completed || !slices.Equal(r.Roots, []string{p.files}) || !reflect.DeepEqual(r.Config.Preferences, Defaults().Preferences) {
		t.Errorf("%v %+v", err, r)
	}

	c, err := p.w.OpenCatalog()
	if err != nil {
		t.Fatal(err)
	}
	find := func(q FileQuery) []string {
		t.Helper()
		q.Window = all
		x, err := c.Files(q)
		if err != nil {
			t.Fatal(err)
		}
		return paths(t, x, func(f FileRow) string { return f.Path })
	}
	for name, q := range map[string]struct {
		q    FileQuery
		want []string
	}{
		"everything":  {FileQuery{}, []string{"IMG_1.png", "report-copy.html", "report.html", "cut.png", "f0001", "letters.zip", "noise.bin"}},
		"old name":    {FileQuery{Text: "img_"}, []string{"IMG_1.png"}},
		"new name":    {FileQuery{Text: "Regional-Pop"}, []string{"report-copy.html", "report.html", "f0001"}},
		"pictures":    {FileQuery{Types: []string{"images"}}, []string{"IMG_1.png", "cut.png"}},
		"damaged":     {FileQuery{Damaged: yes(true), Types: []string{"images"}}, []string{"cut.png"}},
		"copied":      {FileQuery{Copied: yes(true)}, []string{"report-copy.html", "report.html"}},
		"by size":     {FileQuery{Sort: BySize, Types: []string{"documents"}, Descending: true, Text: "files/a/"}, []string{"report.html", "report-copy.html"}},
		"from others": {FileQuery{Borrowed: yes(true)}, []string{"f0001"}},
	} {
		if got := find(q.q); !slices.Equal(got, q.want) && len(got)+len(q.want) > 0 {
			t.Errorf("%s: %q instead of %q", name, got, q.want)
		}
	}
	page, err := c.Files(FileQuery{Window: Window{Offset: 5, Limit: 5}})
	if err != nil || page.Total != 7 || len(page.Items) != 2 || page.Offset != 5 {
		t.Errorf("%v %+v", err, page)
	}
	if f := c.Facets(); f.Files != 7 || f.Types["images"] != 2 || f.Copied != 2 {
		t.Errorf("%+v", f)
	}
	if _, err := c.Files(FileQuery{Sort: "luck", Window: all}); !errors.As(err, new(SettingError)) {
		t.Error("an unknown order was accepted")
	}
	if _, err := c.Files(FileQuery{}); !errors.As(err, new(SettingError)) {
		t.Error("a page without a size was accepted")
	}

	doc, _ := c.Files(FileQuery{Text: "f0001", Window: all})
	d, err := c.File(doc.Items[0].ID)
	if err != nil || d.Analysis.Path != p.at("f0001") || len(d.Collections) == 0 || len(d.Analysis.Stages) == 0 {
		t.Fatalf("%v %+v", err, d)
	}
	dup, err := c.Duplicates(CopyQuery{Window: all})
	if err != nil || dup.Total != 1 || dup.Items[0].Files != 2 || dup.Items[0].Extra != dup.Items[0].Bytes {
		t.Fatalf("%v %+v", err, dup)
	}
	if others, err := c.Copies(dup.Items[0].ID, all); err != nil || others.Total != 1 {
		t.Errorf("%v %+v", err, others)
	}

	groups, err := c.Collections(CollectionQuery{}, all)
	if err != nil || groups.Total == 0 {
		t.Fatalf("%v %+v", err, groups)
	}
	g := groups.Items[0]
	members, err := c.Members(g.ID, all)
	if err != nil || members.Total != g.Members || members.Items[0].File.Path == "" {
		t.Fatalf("%v %+v", err, members)
	}
	in, err := c.Files(FileQuery{Collection: g.ID, Window: all})
	if err != nil || in.Total != g.Members {
		t.Errorf("%v %+v", err, in)
	}
	now = func() time.Time { return time.Unix(0, 0) }
	defer func() { now = time.Now }()
	if dropped, err := c.Review().Decide([]string{g.ID}, Change{Do: DoAccept}); err != nil || len(dropped) > 0 {
		t.Fatal(dropped, err)
	}
	if got, _ := c.Collections(CollectionQuery{State: "accepted"}, all); got.Total != 1 || c.Review().Progress().Accepted != 1 {
		t.Errorf("%+v", got)
	}

	before := digests(t, p.w.Dir)
	plan, err := PreparePlan(t.Context(), PlanRequest{Workspace: p.w, Verify: app.VerifyChecksum, Workers: 2})
	if err != nil || len(plan.Plan.Items) != 7 {
		t.Fatalf("%v %+v", err, plan)
	}
	after := digests(t, p.w.Dir)
	delete(after, p.w.File(app.PlanFile))
	if !mapsEqual(before, after) {
		t.Error("preparing a plan changed something else")
	}
	if _, err := PreparePlan(t.Context(), PlanRequest{Workspace: p.w, Verify: app.VerifySize, Workers: 2}); !errors.Is(err, ErrExists) {
		t.Errorf("a plan was replaced without being told so: %v", err)
	}
	v, err := CheckPlan(t.Context(), PlanCheck{Workspace: p.w, Verify: app.VerifySize, Workers: 2, Output: filepath.Join(p.files, "..", "new")})
	if err != nil || v.Files != 7 || len(v.Wrong) > 0 {
		t.Errorf("%v %+v", err, v)
	}
	if _, err := os.Lstat(filepath.Join(p.files, "..", "new")); !os.IsNotExist(err) {
		t.Error("checking a plan made its folder")
	}
}

func TestScanRefusesWhatWouldGoWrongLater(t *testing.T) {
	e, p := without(t), recovered(t)
	q := Request{Workspace: p.w, Roots: []string{p.files}, Config: Defaults()}
	bad := func(name string, change func(*Request)) {
		t.Helper()
		x := q
		change(&x)
		if _, err := e.Scan(t.Context(), x); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	bad("no files", func(q *Request) { q.Roots = nil })
	bad("a missing file", func(q *Request) { q.Roots = []string{p.at("gone")} })
	bad("a workspace among the files", func(q *Request) { q.Workspace = At(p.at("review")) })
	bad("no workers", func(q *Request) { q.Config.Preferences.Workers = 0 })
	bad("too little memory", func(q *Request) { q.Config.Job.Memory = 5 })
	if _, err := os.Lstat(p.w.Dir); !os.IsNotExist(err) {
		t.Error("a refused scan left a folder")
	}
	scanned(t, e, p, nil)
	if _, err := e.Scan(t.Context(), q); !errors.Is(err, ErrExists) {
		t.Errorf("a finished scan was replaced: %v", err)
	}
	release, err := p.w.hold(jobLock)
	if err != nil {
		t.Fatal(err)
	}
	q.Replace = true
	if _, err := e.Scan(t.Context(), q); !errors.Is(err, ErrBusy) {
		t.Errorf("two scans in one folder: %v", err)
	}
	release()
	scanned(t, e, p, func(q *Request) { q.Replace = true })
}

// A cancelled scan replaces nothing, keeps what it finished, and goes on.
func TestACancelledScanGoesOn(t *testing.T) {
	e, p := without(t), recovered(t)
	scanned(t, e, p, nil)
	r, err := p.w.OpenReview()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Decide([]string{r.View().Items[0].ID}, Change{Do: DoAccept}); err != nil {
		t.Fatal(err)
	}
	old := map[string]string{}
	for _, n := range append(slices.Clone(reports), app.DecisionsFile) {
		b, _ := os.ReadFile(p.w.File(n))
		old[n] = string(b)
	}
	x, err := e.Scan(t.Context(), Request{Workspace: p.w, Roots: []string{p.files}, Config: Defaults(), Replace: true})
	if err != nil {
		t.Fatal(err)
	}
	changes, stop := x.Watch()
	defer stop()
	for s := range changes {
		if slices.Contains(s.Finished, app.NamesFile) || s.State.Final() {
			break
		}
	}
	x.Cancel()
	if _, err := x.Result(); !errors.Is(err, ErrCancelled) {
		t.Skipf("the scan was faster than its cancellation: %v", err)
	}
	for n, want := range old {
		if b, _ := os.ReadFile(p.w.File(n)); string(b) != want {
			t.Errorf("a cancelled scan changed %s", n)
		}
	}
	if r, err := p.w.Record(); err != nil || r.Status.State != Cancelled {
		t.Errorf("%v %+v", err, r)
	}
	c, err := p.w.OpenUnfinished()
	if err != nil || len(c.rows) != 7 {
		t.Fatalf("the finished analysis is lost: %v", err)
	}
	waitUnlocked(t, p.w)
	scanned(t, e, p, func(q *Request) { q.Replace = true })
	if r, err = p.w.OpenReview(); err != nil || r.Progress().Accepted != 1 {
		t.Errorf("the decision is lost: %v", err)
	}
}

func waitUnlocked(t *testing.T, w Workspace) {
	t.Helper()
	release, err := w.patiently(jobLock)
	if err != nil {
		t.Fatal(err)
	}
	release()
}

func TestAnInterruptedScanIsNoticed(t *testing.T) {
	w := At(t.TempDir())
	if _, err := w.Record(); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
	if err := w.keep(Record{Status: Status{State: Running}}); err != nil {
		t.Fatal(err)
	}
	release, err := w.hold(jobLock)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := w.Record(); err != nil || r.Status.State != Running {
		t.Errorf("a scan in another program: %v %+v", err, r)
	}
	release() // as the system does when a program ends
	if r, err := w.Record(); err != nil || r.Status.State != Interrupted {
		t.Errorf("%v %+v", err, r)
	}
	if err := os.WriteFile(w.File(JobFile), []byte(`{"schema":"job-9"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Record(); err == nil {
		t.Error("an unknown form was read")
	}
}

func TestTwoWindowsDoNotLoseDecisions(t *testing.T) {
	e, p := without(t), recovered(t)
	scanned(t, e, p, nil)
	a, err := p.w.OpenReview()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := p.w.OpenReview()
	items := a.View().Items
	if len(items) < 2 {
		t.Fatalf("two collections are needed, not %d", len(items))
	}
	if _, err := a.Decide([]string{items[0].ID}, Change{Do: DoAccept}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Decide([]string{items[1].ID}, Change{Do: DoReject}); err != nil {
		t.Fatal(err)
	}
	if q := b.Progress(); q.Accepted != 1 || q.Rejected != 1 {
		t.Errorf("%+v", q)
	}
	// All or nothing.
	if _, err := a.Decide([]string{items[1].ID, "nothing"}, Change{Do: DoAccept}); err == nil {
		t.Error("an unknown collection was accepted")
	}
	if q, _ := p.w.OpenReview(); q.Progress() != b.Progress() {
		t.Errorf("%+v", q.Progress())
	}
	for _, c := range []Change{{Do: "delete"}, {Do: DoPrefer}, {Do: DoRemove}, {Do: DoRename, Name: "../x"}} {
		if _, err := a.Decide([]string{items[0].ID}, c); err == nil {
			t.Errorf("%+v was accepted", c)
		}
	}
	if err := a.Reset([]string{items[0].ID, items[1].ID}); err != nil || a.Progress().Accepted != 0 {
		t.Errorf("%v %+v", err, a.Progress())
	}
	if _, err := a.Items(CollectionQuery{Kinds: []collect.Kind{"x"}}); !errors.As(err, new(SettingError)) {
		t.Error("an unknown kind was accepted")
	}
}

func TestExportNeedsAnApproval(t *testing.T) {
	e, p := without(t), recovered(t)
	out := filepath.Join(filepath.Dir(p.files), "parts")
	x, err := e.PreviewRecovery(t.Context(), PartsRequest{Roots: []string{p.files}, Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	seen, err := x.Result()
	if err != nil || seen.Tally.Artifacts < 2 {
		t.Fatalf("%v %+v", err, seen)
	}
	rows, err := Artifacts(&seen, ArtifactQuery{Kinds: []string{app.KindPicture}, Window: all})
	if err != nil || rows.Total != 1 || rows.Items[0].Completeness != app.CompleteWhole || rows.Items[0].Integrity != evidence.IntegritySum {
		t.Fatalf("%v %+v", err, rows)
	}
	if none, _ := Artifacts(&seen, ArtifactQuery{Text: "nothing like this", Window: all}); none.Total != 0 {
		t.Errorf("%+v", none)
	}
	if _, err := Approve(seen, out, func(*app.RescueSource, *app.Artifact) bool { return false }); err == nil {
		t.Error("an approval of nothing")
	}
	pick := func(_ *app.RescueSource, a *app.Artifact) bool { return a.Kind == app.KindPicture }
	if _, err := Approve(seen, "parts", pick); err == nil {
		t.Error("an unclear destination was accepted")
	}
	inside, err := Approve(seen, p.at("parts"), pick)
	if err != nil {
		t.Fatal(err)
	}
	if x, err := e.Export(t.Context(), []string{p.files}, inside, 2); err == nil {
		if _, err := x.Result(); err == nil {
			t.Error("parts were written among the sources")
		}
	}
	a, err := Approve(seen, out, pick)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		t.Fatal("something was written before the export")
	}
	x, err = e.Export(t.Context(), []string{p.files}, a, 2)
	if err != nil {
		t.Fatal(err)
	}
	done, err := x.Result()
	if err != nil || done.Tally.Written != 1 || len(Unwritten(&done)) != 0 || x.Status().State != Completed {
		t.Fatalf("%v %+v", err, done)
	}
	if x, err = e.Export(t.Context(), []string{p.files}, a, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := x.Result(); err == nil {
		t.Error("an export replaced an earlier one")
	}
	if _, err := Approve(done, out+"2", pick); err == nil {
		t.Error("an export passed for a preview")
	}
}

func TestPreviewsAreHarmless(t *testing.T) {
	e, p := without(t), recovered(t)
	scanned(t, e, p, nil)
	c, err := p.w.OpenCatalog()
	if err != nil {
		t.Fatal(err)
	}
	id := func(name string) string {
		t.Helper()
		x, err := c.Files(FileQuery{Text: name, Window: all})
		if err != nil || x.Total == 0 {
			t.Fatal(name, err)
		}
		return x.Items[0].ID
	}
	if x, err := c.Picture(t.Context(), id("IMG_1"), 100); err != nil || x.Status != preview.Whole || x.Width != 100 {
		t.Errorf("%v %+v", err, x)
	}
	if x, err := c.Picture(t.Context(), id("cut.png"), 100); err != nil || x.Status != preview.Partial || x.Why == "" {
		t.Errorf("%v %+v", err, x)
	}
	if x, err := c.Picture(t.Context(), id("noise"), 100); err != nil || x.Status != preview.None {
		t.Errorf("%v %+v", err, x)
	}
	if x, err := c.Text(t.Context(), id("report.html")); err != nil || !strings.Contains(x.Text, "The regional survey") || x.Origin != Stored {
		t.Errorf("%v %+v", err, x)
	}
	if x, err := c.Text(t.Context(), id("noise")); err != nil || x.Status != "none" || x.Why == "" {
		t.Errorf("%v %+v", err, x)
	}
	for _, id := range []string{"", "../../etc/passwd", p.at("noise.bin")} {
		if _, err := c.Text(t.Context(), id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
	x, err := e.Surviving(t.Context(), c, id("letters"))
	if err != nil {
		t.Fatal(err)
	}
	if r, err := x.Result(); err != nil || r.Tally.Artifacts < 2 || r.Output != "" {
		t.Errorf("%v %+v", err, r)
	}
	// A file that was replaced since the scan isn't shown as the old one.
	other := id("noise")
	if err := os.WriteFile(p.at("noise.bin"), []byte{9, 9, 9, 9}, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Text(t.Context(), other); err == nil {
		t.Error("a changed file was shown")
	}
	if err := os.WriteFile(p.at("noise.bin"), []byte{0, 1, 2, 0xff}, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, n := harmless("a\u202Eb\x1b[31m\x00\tc\r\n"); got != "ab[31m\tc\n" || n != 3 {
		t.Errorf("%q, %d", got, n)
	}
}

func TestCheckWritesNothing(t *testing.T) {
	e, p := without(t), recovered(t)
	x, err := e.Check(t.Context(), []string{p.files}, Defaults())
	if err != nil {
		t.Fatal(err)
	}
	a, err := x.Result()
	if err != nil || a.Estimate == nil || a.Estimate.Files != 7 {
		t.Fatalf("%v %+v", err, a)
	}
	parts, err := e.Parts(t.Context(), Defaults())
	if err != nil || len(parts) != len(app.Parts) {
		t.Errorf("%v %+v", err, parts)
	}
	if d := e.Device(t.Context()); d.Processors < 1 || d.Free.Memory != 1<<20 {
		t.Errorf("%+v", d)
	}
}

func TestSettingsNameWhatIsWrong(t *testing.T) {
	five := 5
	for setting, change := range map[string]func(*Config, *Models){
		"nameBytes": func(c *Config, _ *Models) { c.Preferences.NameBytes = 81 }, "workers": func(c *Config, _ *Models) { c.Preferences.Workers = 33 },
		"device": func(c *Config, _ *Models) { c.Preferences.Device = "cloud" }, "keepFree": func(c *Config, _ *Models) { c.Preferences.KeepFree = 1 },
		"budget": func(c *Config, _ *Models) { c.Job.Budget = -1 }, "pictures": func(c *Config, _ *Models) { c.Job.Pictures = &five },
		"ocrCommand": func(_ *Config, m *Models) { m.OCR = "x" }, "require": func(c *Config, _ *Models) { c.Job.Require = []app.Part{"cloud"} },
		"keepGpuFree": func(c *Config, _ *Models) { c.Preferences.KeepGPU = -1 },
	} {
		c, m := Defaults(), Models{}
		change(&c, &m)
		_, err := New(m).Analysis(c)
		var s SettingError
		if !errors.As(err, &s) || s.Setting != setting {
			t.Errorf("%s: %v", setting, err)
		}
	}
	c := Defaults()
	c.Preferences.Profile = "x"
	if _, err := New(Models{}).Analysis(c); err == nil {
		t.Error("an unknown profile was accepted")
	}
	c = Defaults()
	c.Preferences.Profile, c.Job.Pictures, c.Job.Pages = app.Balanced, &five, &five
	if s, err := New(Models{}).Analysis(c); err != nil || s.Effort.Pictures != 5 || s.Effort.Pages != 5 {
		t.Errorf("%v %+v", err, s.Effort)
	}
}

// Reports of an earlier version, without job.json, can be opened. Those with
// other rules are refused.
func TestOldReportsAreReadOrRefused(t *testing.T) {
	e, p := without(t), recovered(t)
	scanned(t, e, p, nil)
	if err := os.Remove(p.w.File(JobFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.w.OpenCatalog(); err != nil {
		t.Fatal(err)
	}
	for name, replace := range map[string][2]string{
		app.NamesFile: {app.AnalysisSchema, "analysis-9"}, app.RelationsFile: {"relations-1", "relations-9"}, app.CombinedFileIn: {app.CompactSchema, "combination-9"}, app.CollectionsFile: {collect.Version, "collect-0"},
	} {
		old, err := os.ReadFile(p.w.File(name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p.w.File(name), []byte(strings.Replace(string(old), replace[0], replace[1], 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := p.w.OpenCatalog(); err == nil {
			t.Errorf("%s in another form was read", name)
		}
		if err := os.WriteFile(p.w.File(name), old, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(p.w.File(app.CombinedFileIn)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.w.OpenCatalog(); err != nil {
		t.Errorf("a report that is optional is missing: %v", err)
	}
	if _, err := At(t.TempDir()).OpenCatalog(); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
}

// The engine must stay free of flags, output and everything that changes
// sources. What it may do to files is listed here by name.
func TestTheEngineCannotTouchSources(t *testing.T) {
	allowed := map[string][]string{
		"os": {"Lstat", "SameFile", "FileInfo", "ModeSymlink", "ModeIrregular", "ReadFile", "ReadDir", "OpenFile", "O_RDONLY", "O_RDWR", "O_CREATE", "ErrNotExist", "ErrExist", "Remove", "Rename", "Mkdir", "MkdirAll"},
		// Remove and Rename are only for reports, in workspace.go and scan.go, and
		// folders are made only for them, in library.go.
		"utils": {"CheckPath", "PrivateJSON", "Lock", "LockShared", "Unlock", "InCloud", "VolumeOf", "Volume", "VolumeNetwork", "VolumeLocal", "VolumeRemovable"},
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range f.Imports {
			path := strings.Trim(i.Path.Value, `"`)
			if slices.Contains([]string{"net", "net/http", "os/exec", "flag", "io", "log"}, path) || strings.Contains(path, "urfave") || strings.HasSuffix(path, "internal/ai") || strings.HasSuffix(path, "internal/plan") || strings.HasSuffix(path, "internal/report") {
				t.Errorf("%s imports %s", name, path)
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			x, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			p, ok := x.X.(*ast.Ident)
			if !ok {
				return true
			}
			if list, ok := allowed[p.Name]; ok && p.Obj == nil && !slices.Contains(list, x.Sel.Name) {
				t.Errorf("%s uses %s.%s", name, p.Name, x.Sel.Name)
			}
			if p.Name == "os" && (x.Sel.Name == "Remove" || x.Sel.Name == "Rename") && name != "workspace.go" && name != "scan.go" {
				t.Errorf("%s uses os.%s", name, x.Sel.Name)
			}
			if p.Name == "os" && strings.HasPrefix(x.Sel.Name, "Mkdir") && name != "library.go" {
				t.Errorf("%s uses os.%s", name, x.Sel.Name)
			}
			if p.Name == "fmt" && strings.HasPrefix(x.Sel.Name, "Print") {
				t.Errorf("%s prints", name)
			}
			return true
		})
	}
	for _, a := range Actions() {
		if (a.Needs == "") != strings.HasPrefix(a.Touches, "nothing") {
			t.Errorf("%+v", a)
		}
	}
}

// The picture models take part only in a profile that asks for them, and the
// default never describes any.
func TestModelsFollowTheProfile(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	golden, err := filepath.Abs("../vision/testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	dir, state := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f1.png"), picture(t), 0o600); err != nil {
		t.Fatal(err)
	}
	e := New(Models{}.Substitute(visiontest.Command(exe, golden, "castle"), vlmtest.Command(exe, state, `{"name":"castle on green hill"}`, ""), plenty))
	for _, want := range []struct {
		profile app.Profile
		asked   int
		name    string
	}{{Defaults().Preferences.Profile, 0, "castle"}, {app.Balanced, 1, "castle-on-green-hill"}} {
		c := Defaults()
		c.Preferences.Profile = want.profile
		w := At(filepath.Join(t.TempDir(), "review"))
		x, err := e.Scan(t.Context(), Request{Workspace: w, Roots: []string{dir}, Config: c})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := x.Result(); err != nil {
			t.Fatal(err)
		}
		if got := len(vlmtest.Requests(state)); got != want.asked {
			t.Errorf("%s: %d requests to the model, not %d", want.profile, got, want.asked)
		}
		cat, err := w.OpenCatalog()
		if err != nil {
			t.Fatal(err)
		}
		if p, _ := cat.Files(FileQuery{Text: want.name, Window: all}); p.Total != 1 {
			t.Errorf("%s: %+v", want.profile, p)
		}
	}
}
