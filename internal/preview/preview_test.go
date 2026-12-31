package preview

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	WorkerMain()
	os.Exit(m.Run())
}

func wide(t *testing.T, w, h int) []byte {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), uint8(x * y), 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestPicturesAreShownSmall(t *testing.T) {
	r := NewReader()
	defer r.Close()
	whole := wide(t, 600, 300)
	for name, c := range map[string]struct {
		data   []byte
		side   int
		w, h   int
		status Status
	}{
		"whole":    {whole, 200, 200, 100, Whole},
		"small":    {wide(t, 30, 10), 200, 30, 10, Whole},
		"cut":      {whole[:len(whole)/2], 200, 200, 52, Partial}, // only the rows that are there
		"no image": {[]byte("<svg onload=alert(1)>"), 200, 0, 0, None},
		"broken":   {whole[:40], 200, 0, 0, None},
	} {
		path := filepath.Join(t.TempDir(), "x")
		if err := os.WriteFile(path, c.data, 0o600); err != nil {
			t.Fatal(err)
		}
		p, err := r.Picture(t.Context(), path, c.side)
		if err != nil {
			t.Fatal(name, err)
		}
		if p.Status != c.status || p.Width != c.w || p.Height != c.h || (p.Status == None) != (p.JPEG == nil) || (p.Status != Whole) != (p.Why != "") {
			t.Errorf("%s: %s %dx%d %q", name, p.Status, p.Width, p.Height, p.Why)
		}
		if p.JPEG == nil {
			continue
		}
		m, err := jpeg.Decode(bytes.NewReader(p.JPEG))
		if err != nil || m.Bounds().Dx() != c.w || m.Bounds().Dy() != c.h {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAPreviewHasLimits(t *testing.T) {
	r := NewReader()
	defer r.Close()
	for _, side := range []int{0, 15, 2049} {
		if _, err := r.Picture(t.Context(), "x", side); err == nil {
			t.Errorf("a side of %d was accepted", side)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := r.Picture(ctx, "x", 100); err == nil {
		t.Error("a cancelled request was answered")
	}
}
