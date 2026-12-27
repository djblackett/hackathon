package imaging

import (
	"math/bits"
	"strconv"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// Distances out of 64 bits. Both hashes must agree. See docs/m4a.md for how
// often unrelated pictures fall inside these limits.
const (
	nearPHash = 8
	nearDHash = 10
)

// fingerprint is the comparable part of an analysis.
type fingerprint struct {
	p, d uint64
	w, h int
}

// fingerprintOf returns false for pictures that are too plain or incomplete to compare.
func fingerprintOf(a evidence.ImageAnalysis) (f fingerprint, ok bool) {
	if a.Observed == nil || a.Observed.Pixels == nil {
		return f, false
	}
	o := a.Observed.Pixels
	if a.Status != evidence.ImageDecoded && o.RecoveredRows != a.Observed.Height {
		return f, false
	}
	p, err := strconv.ParseUint(o.PHash, 16, 64)
	d, bad := strconv.ParseUint(o.DHash, 16, 64)
	return fingerprint{p, d, o.Width, o.Height}, err == nil && bad == nil
}

func (f fingerprint) near(g fingerprint) bool {
	// Reduced copies keep the proportions of the original.
	x, y := f.w*g.h, g.w*f.h
	if d := max(x, y) - min(x, y); d*20 > max(x, y) {
		return false
	}
	return bits.OnesCount64(f.p^g.p) <= nearPHash && bits.OnesCount64(f.d^g.d) <= nearDHash
}

// Similar reports whether two pictures look like copies of one original, for
// example after resizing or re-encoding. It says nothing about which is better.
func Similar(a, b evidence.ImageAnalysis) bool {
	f, ok := fingerprintOf(a)
	g, also := fingerprintOf(b)
	return ok && also && f.near(g)
}
