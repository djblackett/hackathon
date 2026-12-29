package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/analyzecmd"
)

func TestRelatePictures(t *testing.T) {
	dir, journal := t.TempDir(), filepath.Join(t.TempDir(), "journal")
	m := image.NewGray(image.Rect(0, 0, 400, 300))
	for y := range 300 {
		for x := range 400 {
			m.SetGray(x, y, color.Gray{Y: uint8(40 + (x*x/90+y*3+(x/37)*(y/29)*11)%170)})
		}
	}
	var a, b, c bytes.Buffer
	_ = png.Encode(&a, m)
	_ = (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&b, m)
	_ = jpeg.Encode(&c, m, &jpeg.Options{Quality: 90})
	for name, x := range map[string][]byte{"a.png": a.Bytes(), "b.png": b.Bytes(), "c.jpg": c.Bytes(), "d.jpg": c.Bytes()[:c.Len()*6/10]} {
		if err := os.WriteFile(filepath.Join(dir, name), x, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out, err := capture(t, "relate", "--crops", "--quiet", "--journal", journal, dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"have the same pixels, at full size [proven]", "look the same [possible]", "read as one picture, saved again [possible]", "looks much like", "read as a damaged copy [possible]", "same-pixels=1 same-look=1", "read=4 from-journal=0", "partial, truncated or damaged"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "read as  [") {
		t.Errorf("a reading has no name\n%s", out)
	}
	if out, err = capture(t, "relate", "--pictures", "--quiet", "--journal", journal, dir); err != nil || !strings.Contains(out, "read=0 from-journal=4") || !strings.Contains(out, "add --crops") {
		t.Errorf("%v\n%s", err, out)
	}
	if out, err = capture(t, "relate", "--pictures", "--quiet", "--budget", "1ns", dir); analyzecmd.ExitCode(err) != 3 || !strings.Contains(out, "incomplete: pictures, ") {
		t.Errorf("%v\n%s", err, out)
	}
	if _, err = capture(t, "relate", "--quiet", "--memory", "100", dir); err == nil {
		t.Error("--memory without a comparison that uses it")
	}
}
