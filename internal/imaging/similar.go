package imaging

import (
	"math/bits"
	"slices"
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

// Fingerprints returns the perceptual hashes of a completely decoded picture,
// or nothing when it is too plain or too damaged to compare.
func Fingerprints(a evidence.ImageAnalysis) (phash, dhash string) {
	if _, ok := fingerprintOf(a); !ok {
		return "", ""
	}
	return a.Observed.Pixels.PHash, a.Observed.Pixels.DHash
}

// Alike groups pictures that look like copies of one original, in order. Each
// is compared with the first member only, so that a chain of small differences
// cannot join unrelated pictures. Nil entries are skipped.
func Alike(pictures []*evidence.ImageAnalysis) (groups [][]int) {
	type cluster struct {
		first   fingerprint
		members []int
	}
	var all []cluster
	for n, a := range pictures {
		if a == nil {
			continue
		}
		f, ok := fingerprintOf(*a)
		if !ok {
			continue
		}
		if i := slices.IndexFunc(all, func(c cluster) bool { return c.first.near(f) }); i >= 0 {
			all[i].members = append(all[i].members, n)
		} else {
			all = append(all, cluster{f, []int{n}})
		}
	}
	for _, c := range all {
		if len(c.members) > 1 {
			groups = append(groups, c.members)
		}
	}
	return groups
}
