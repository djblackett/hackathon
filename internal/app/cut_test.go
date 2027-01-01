package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/resources"
)

func noisyJPEG(t *testing.T, seed uint64) []byte {
	t.Helper()
	r := rand.New(rand.NewPCG(seed, 3))
	m := image.NewRGBA(image.Rect(0, 0, 300, 300))
	for i := range m.Pix {
		m.Pix[i] = byte(r.Uint32())
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func cuts(t *testing.T) string {
	dir := t.TempDir()
	one, two := noisyJPEG(t, 1), noisyJPEG(t, 2)
	log := bytes.Repeat([]byte("a line of a log that grows\n"), 4000)
	put(t, dir, map[string][]byte{
		"intact/holiday.jpg":  one,
		"found/f0001":         one[:len(one)/2],
		"found/f0002.jpg":     append(bytes.Clone(one[:len(one)/3]), make([]byte, 3000)...),
		"intact/motion.jpg":   append(bytes.Clone(two), bytes.Repeat([]byte("video"), 2000)...),
		"found/still.jpg":     two,
		"logs/old.log":        log[:80000],
		"logs/new.log":        log,
		"found/unrelated.jpg": noisyJPEG(t, 3),
		"found/short.jpg":     one[:3000],
	})
	return dir
}

func damaged() RelateScan { return RelateScan{Damaged: true, Workers: 4} }

func cutTold(t *testing.T, dir string, r Relations) (out []string) {
	t.Helper()
	names := map[string]string{}
	for _, f := range r.Files {
		rel, _ := filepath.Rel(dir, f.Path)
		names[f.ID] = filepath.ToSlash(rel)
	}
	for _, x := range r.Relations {
		line := names[x.From] + " " + string(x.Type) + " " + names[x.To]
		if x.Reading != nil {
			line += " / " + x.Reading.What + " " + string(x.Reading.Strength)
		}
		out = append(out, line)
	}
	slices.Sort(out)
	return out
}

func TestDamagedFindsCutOffCopiesAndChangesNothing(t *testing.T) {
	dir := cuts(t)
	before := tree(t, dir)
	r := relateFolder(t, damaged(), dir)
	got := cutTold(t, dir, r)
	want := []string{
		"found/f0001 prefix-of intact/holiday.jpg / cut-off possible",
		"found/f0002.jpg padded-prefix-of intact/holiday.jpg / cut-off possible",
		"found/still.jpg prefix-of intact/motion.jpg",
		"logs/old.log prefix-of logs/new.log / cut-off possible",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if !slices.Equal(before, tree(t, dir)) {
		t.Error("the files changed")
	}
	if !r.Complete || r.Versions["damaged"] == "" || slices.ContainsFunc(r.Unsupported, func(s string) bool { return strings.HasPrefix(s, "cut or damaged") }) {
		t.Errorf("complete %v %q, unsupported %q", r.Complete, r.Incomplete, r.Unsupported)
	}
	// The same input gives the same report.
	again := relateFolder(t, damaged(), dir)
	again.Millis = r.Millis
	a, _ := json.Marshal(r)
	b, _ := json.Marshal(again)
	if !bytes.Equal(a, b) {
		t.Error("two runs differ")
	}
}

func TestWithoutTheFlagNothingIsNew(t *testing.T) {
	dir := cuts(t)
	r := relateFolder(t, RelateScan{Workers: 4}, dir)
	b, _ := json.Marshal(r)
	for _, word := range []string{"prefix", "cut-off", "readings", `"damaged"`, "reading\""} {
		if bytes.Contains(b, []byte(word)) {
			t.Errorf("the default report mentions %q", word)
		}
	}
	if len(r.Relations) != 0 {
		t.Errorf("relations %v", r.Relations)
	}
}

func TestDamagedConfirmsAReportAgainstTheFiles(t *testing.T) {
	dir := cuts(t)
	report := filepath.Join(t.TempDir(), "a.json")
	var files []map[string]any
	paths, err := inputs(t.Context(), []string{dir}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		content, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, map[string]any{"id": p, "path": p, "bytes": len(content), "sha256": fmt.Sprintf("%x", sha256.Sum256(content))})
	}
	b, _ := json.Marshal(map[string]any{"schema": AnalysisSchema, "complete": true, "files": files})
	if err := os.WriteFile(report, b, 0o600); err != nil {
		t.Fatal(err)
	}
	c := damaged()
	c.Reports = []string{report}
	r, err := Relate(context.Background(), nil, c)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(r.Relations); n != 4 {
		t.Errorf("%d relations from a report: %q", n, cutTold(t, dir, r))
	}
}

func TestDamagedSaysWhatItDidNotExamine(t *testing.T) {
	dir := cuts(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, err := Relate(ctx, []string{dir}, damaged())
	if err != nil {
		t.Fatal(err)
	}
	if r.Complete || !slices.ContainsFunc(r.Incomplete, func(s string) bool { return strings.HasPrefix(s, "cut-off copies") }) {
		t.Errorf("incomplete %q", r.Incomplete)
	}
}

func TestDamagedDoesNotFollowLinks(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	one := noisyJPEG(t, 1)
	put(t, outside, map[string][]byte{"whole.jpg": one})
	put(t, dir, map[string][]byte{"part": one[:len(one)/2]})
	if err := os.Symlink(filepath.Join(outside, "whole.jpg"), filepath.Join(dir, "link.jpg")); err != nil {
		t.Skip("no symbolic links here")
	}
	r := relateFolder(t, damaged(), dir)
	for _, x := range r.Relations {
		if x.Type == relate.PrefixOf {
			t.Errorf("a link was followed: %+v", x)
		}
	}
}

func TestDamagedFindsHolesAndFragments(t *testing.T) {
	dir := t.TempDir()
	r := rand.NewChaCha8([32]byte{9})
	whole := make([]byte, 600_000)
	r.Read(whole)
	holed := bytes.Clone(whole)
	clear(holed[200_000:240_000])
	other := make([]byte, 300_000)
	r.Read(other)
	put(t, dir, map[string][]byte{
		"intact/disk.img": whole,
		"found/f1":        holed,
		"found/f2":        whole[250_123:400_000],
		"found/other":     other,
		"copy/disk.img":   whole,
	})
	before := tree(t, dir)
	got := relateFolder(t, damaged(), dir)
	told := cutTold(t, dir, got)
	want := []string{
		"found/f1 shares-segments copy/disk.img / damaged-copy possible",
		"found/f2 shares-segments copy/disk.img / fragment possible",
	}
	if !slices.Equal(told, want) {
		t.Errorf("got %q\nwant %q", told, want)
	}
	if !slices.Equal(before, tree(t, dir)) || !got.Complete {
		t.Errorf("changed or incomplete: %q", got.Incomplete)
	}
	b, _ := json.Marshal(got)
	for _, secret := range []string{fmt.Sprintf("%x", sha256.Sum256(whole[:8192]))[:32], `"Sum"`, `"Chunks"`} {
		if bytes.Contains(b, []byte(secret)) {
			t.Errorf("the report holds %q", secret)
		}
	}
}

func TestPartsStayWithinTheMemoryBudget(t *testing.T) {
	dir := t.TempDir()
	r := rand.NewChaCha8([32]byte{4})
	for _, name := range []string{"a", "b", "c"} {
		b := make([]byte, 20<<20)
		r.Read(b)
		put(t, dir, map[string][]byte{name: b})
	}
	c := damaged()
	c.Memory = 1 // room for about 5,000 parts, and each file counts as 2,561
	got := relateFolder(t, c, dir)
	if got.Complete || !slices.ContainsFunc(got.Incomplete, func(s string) bool { return strings.Contains(s, "memory for parts") && strings.HasSuffix(s, "1 files") }) {
		t.Errorf("complete %v, incomplete %q", got.Complete, got.Incomplete)
	}
	c.Memory = 0
	if got = relateFolder(t, c, dir); !got.Complete || got.Memory == nil || got.Memory.MB != DefaultMemory {
		t.Errorf("the default budget: %q, %+v", got.Incomplete, got.Memory)
	}
}

func TestTheMemoryBudgetLeavesRoomForOtherPrograms(t *testing.T) {
	for _, x := range []struct {
		asked int
		free  resources.Free
		want  int
	}{
		{512, resources.Free{Memory: 9000, Commit: resources.Unknown}, 512},
		{512, resources.Free{Memory: 9000, Commit: 2300}, 252},
		{8000, resources.Free{Memory: 6000, Commit: 9000}, 3952},
		{512, resources.Free{Memory: 500, Commit: 500}, leastMemory},
		{512, resources.Free{Memory: resources.Unknown, Commit: resources.Unknown}, 512},
	} {
		if got := affordable(x.asked, x.free); got != x.want {
			t.Errorf("%d MB asked with %+v: %d, want %d", x.asked, x.free, got, x.want)
		}
	}
}

// How much memory is free changes what the report says about memory. Whether it
// changes the findings is another question, which the report has to answer.
func TestFreeMemoryChangesNoFindingsOfASmallFolder(t *testing.T) {
	dir := collection(t)
	one := func(free int) (string, *Memory) {
		c := damaged()
		c.Free = func(context.Context) resources.Free {
			return resources.Free{Memory: free, Commit: free, Disk: resources.Unknown, GPU: resources.Unknown}
		}
		r := relateFolder(t, c, dir)
		m := r.Memory
		r.Millis, r.Memory = 0, nil
		b, _ := json.Marshal(r)
		return string(b), m
	}
	a, roomy := one(1 << 20)
	b, tight := one(1)
	if roomy.MB != DefaultMemory || roomy.Asked != 0 || tight.MB != leastMemory || tight.Asked != DefaultMemory {
		t.Errorf("%+v %+v", roomy, tight)
	}
	if a != b {
		t.Errorf("\n%s\n%s", a, b)
	}
}
