package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/picprint"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
)

func seeing() RelateScan { return RelateScan{Pictures: true, Crops: true, Workers: 4} }

// scenery is a made-up photograph.
func scenery(w, h int, scene uint64) *image.NRGBA {
	r := rand.New(rand.NewPCG(scene, 7))
	var k [12][4]float64
	for i := range k {
		f := 2 * math.Pow(1.5, float64(i))
		k[i] = [4]float64{f * (r.Float64()*2 - 1), f * (r.Float64()*2 - 1), 7 * r.Float64(), 35 / math.Pow(1.2, float64(i))}
	}
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			v := 128.0
			for _, c := range k {
				v += c[3] * math.Sin(c[0]*float64(x)/float64(w)+c[1]*float64(y)/float64(h)+c[2])
			}
			v = max(0, min(255, v+4*r.NormFloat64()))
			m.SetNRGBA(x, y, color.NRGBA{uint8(v), uint8(v * .8), uint8(255 - v), 255})
		}
	}
	return m
}

func asJPEG(m image.Image, q int) []byte {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, m, &jpeg.Options{Quality: q})
	return b.Bytes()
}

func asPNG(m image.Image, l png.CompressionLevel) []byte {
	var b bytes.Buffer
	_ = (&png.Encoder{CompressionLevel: l}).Encode(&b, m)
	return b.Bytes()
}

// gallery holds one of each relation of pictures.
func gallery(t *testing.T) string {
	dir := t.TempDir()
	m, whole := scenery(700, 500, 1), asJPEG(scenery(600, 450, 3), 90)
	put(t, dir, map[string][]byte{
		"a/one.png": asPNG(m, png.BestSpeed), "a/packed.png": asPNG(m, png.NoCompression), "b/f1": asJPEG(m, 85),
		"b/part.jpg":  asJPEG(m.SubImage(image.Rect(60, 40, 560, 420)), 88),
		"c/other.jpg": asJPEG(scenery(700, 500, 2), 90), "c/whole.jpg": whole, "c/cut.jpg": whole[:len(whole)*6/10], "c/whole2.jpg": whole,
		"d/notes.txt": []byte("no picture"), "d/broken.png": append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 60)...),
	})
	return dir
}

func seen(t *testing.T, dir string, r Relations) (out []string) {
	t.Helper()
	out = told(t, dir, r)
	paths := map[string]string{}
	for _, f := range r.Files {
		name, _ := filepath.Rel(dir, f.Path)
		paths[f.ID] = filepath.ToSlash(name)
	}
	for _, g := range r.Pictures {
		line := string(g.Strength) + " " + g.Same
		for _, id := range g.Files {
			line += " " + paths[id]
		}
		out = append(out, line)
	}
	return out
}

func TestPicturesOfAFolder(t *testing.T) {
	dir := gallery(t)
	before := tree(t, dir)
	r := relateFolder(t, seeing(), dir)
	if !slices.Equal(before, tree(t, dir)) {
		t.Error("a file was changed")
	}
	same(t, seen(t, dir, r),
		"copies c/whole.jpg c/whole2.jpg",
		"possible c/cut.jpg looks-like c/whole.jpg",
		"possible b/part.jpg shows-part-of a/one.png",
		"proven pixels a/one.png a/packed.png",
		"possible look a/one.png b/f1")
	s := r.PictureScan
	if !r.Complete || s == nil || s.Read != 8 || s.Reused != 0 || s.Rasters < 8 || s.DecodingMB == 0 || r.Memory == nil || r.Versions["pictures"] == "" {
		t.Errorf("%q %+v %+v", r.Incomplete, s, r.Versions)
	}
	if n := slices.IndexFunc(s.Gaps, func(g relate.Gap) bool { return g.Outcome == relate.Damaged }); n < 0 || len(s.Gaps) != 2 {
		t.Errorf("%+v", s.Gaps)
	}
}

func TestWithoutTheFlagNothingIsSaidAboutPictures(t *testing.T) {
	dir := gallery(t)
	b, _ := json.Marshal(relateFolder(t, RelateScan{Workers: 4}, dir))
	for _, word := range []string{`"pictures":`, `"pictureScan`, `"picture":`, "looks-like", "same-pixels", "--crops"} {
		if bytes.Contains(b, []byte(word)) {
			t.Errorf("the default report mentions %q", word)
		}
	}
	if _, err := Relate(context.Background(), []string{dir}, RelateScan{Crops: true, Workers: 1}); err == nil {
		t.Error("crops without pictures")
	}
}

// Hashes may be kept. Small copies, marks and anything else that shows a
// picture may not be written anywhere.
func TestNoPictureIsWrittenAnywhere(t *testing.T) {
	dir, path := gallery(t), filepath.Join(t.TempDir(), "journal")
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	t.Setenv("TMP", temp)
	run := func(crops bool) Relations {
		j, err := vlm.OpenJournal(path)
		if err != nil {
			t.Fatal(err)
		}
		defer j.Close()
		c := seeing()
		c.Journal, c.Crops = j, crops
		return relateFolder(t, c, dir)
	}
	withCrops, first, second := run(true), run(false), run(false)
	if withCrops.PictureScan.Read != 8 || first.PictureScan.Read != 0 || second.PictureScan.Reused != 8 {
		t.Errorf("%+v %+v %+v", withCrops.PictureScan, first.PictureScan, second.PictureScan)
	}
	first.Millis, second.Millis = 0, 0
	first.PictureScan.Again, second.PictureScan.Again = 0, 0
	a, _ := json.Marshal(first)
	b, _ := json.Marshal(second)
	if !bytes.Equal(a, b) {
		t.Errorf("another report from the journal\n%s\n%s", a, b)
	}
	kept, _ := os.ReadFile(path)
	all, _ := json.Marshal(withCrops)
	if !bytes.Contains(kept, []byte(`"looks"`)) {
		t.Fatal("no hashes in the journal")
	}
	r := picprint.NewReader()
	defer r.Close()
	p, err := r.Read(t.Context(), filepath.Join(dir, "a", "one.png"), time.Minute, true)
	if err != nil || p.Raster == nil || len(p.Marks) == 0 {
		t.Fatal("no raster to look for")
	}
	for name, where := range map[string][]byte{"journal": kept, "report": all} {
		low := strings.ToLower(string(where))
		for _, word := range []string{`"luma"`, `"cb"`, `"raster"`, `"marks"`} {
			if strings.Contains(low, word) {
				t.Errorf("the %s has a field %s", name, word)
			}
		}
		// Any run of the small copy, plain or as the workers send it.
		for at := 0; at+24 <= len(p.Raster.Luma); at += 24 {
			if row := p.Raster.Luma[at : at+24]; bytes.Contains(where, row) || bytes.Contains(where, []byte(base64.StdEncoding.EncodeToString(row))) {
				t.Fatalf("the %s holds part of the small copy", name)
			}
		}
	}
	// One picture takes less than its small copy would, by far.
	if most := 3000 * 8; len(kept) > most {
		t.Errorf("the journal has %d bytes", len(kept))
	}
	if left, _ := os.ReadDir(temp); len(left) != 0 {
		t.Errorf("temporary files: %v", left)
	}
}

func TestPicturesWithLittleMemoryGiveTheSameResult(t *testing.T) {
	dir := t.TempDir()
	files := map[string][]byte{}
	for k := range 12 {
		m := scenery(360, 270, uint64(20+k))
		n := string(rune('a' + k))
		files[n+"1.png"], files[n+"2.jpg"] = asPNG(m, png.BestSpeed), asJPEG(m, 85)
	}
	put(t, dir, files)
	want := relateFolder(t, seeing(), dir)
	if len(want.Pictures) != 12 {
		t.Fatalf("%d groups", len(want.Pictures))
	}
	small := 5
	testRasters = &small
	defer func() { testRasters = nil }()
	got := relateFolder(t, seeing(), dir)
	if got.PictureScan.Rasters != 5 || got.PictureScan.Again <= want.PictureScan.Again || !got.Complete {
		t.Errorf("%+v %q", got.PictureScan, got.Incomplete)
	}
	same(t, seen(t, dir, got), seen(t, dir, want)...)
}

func TestPicturesStopAtTheBudget(t *testing.T) {
	c := seeing()
	c.Budget = time.Nanosecond
	r := relateFolder(t, c, gallery(t))
	if r.Complete || !slices.ContainsFunc(r.Incomplete, func(s string) bool { return strings.HasPrefix(s, "pictures, ") }) {
		t.Errorf("%v %q", r.Complete, r.Incomplete)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r, err := Relate(ctx, []string{gallery(t)}, seeing()); err == nil && r.Complete {
		t.Error("a cancelled run is complete")
	}
}

func TestSpaceLetsLargeOnesInAlone(t *testing.T) {
	s := newSpace(100)
	a := s.take(60)
	in := make(chan func())
	go func() { in <- s.take(1000) }()
	select {
	case <-in:
		t.Fatal("more was let in than there is room for")
	case <-time.After(20 * time.Millisecond):
	}
	a()
	b := <-in
	if s.free != 0 {
		t.Errorf("%d left", s.free)
	}
	b()
	if s.free != 100 {
		t.Errorf("%d left", s.free)
	}
}

func TestViewsAreDecodedOnceAndForgotten(t *testing.T) {
	p, made := planes{most: 2, kept: map[viewed]*view{}}, atomic.Int32{}
	get := func(i int) {
		if got := p.get(viewed{file: i}, func() *relate.Plane { made.Add(1); return &relate.Plane{W: i} }); got.W != i {
			t.Errorf("%d instead of %d", got.W, i)
		}
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() { get(1) })
	}
	wg.Wait()
	get(2)
	get(1)
	if made.Load() != 2 {
		t.Errorf("decoded %d times", made.Load())
	}
	get(3) // 1 is the oldest
	get(1)
	if made.Load() != 4 || len(p.kept) != 2 {
		t.Errorf("decoded %d times, %d kept", made.Load(), len(p.kept))
	}
}
