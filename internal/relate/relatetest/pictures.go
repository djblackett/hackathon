package relatetest

import (
	"math/bits"
	"runtime"
	"slices"
	"sync"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// Workloads of pictures. They have hashes and no pixels, so they measure the
// search for candidates and not the comparisons.
const (
	Apart  Workload = "pictures-apart"  // all different, a tenth with one near twin
	Pixels Workload = "pictures-pixels" // one picture in files that differ
	Near   Workload = "pictures-near"   // hashes that differ in one or two bits
	Saved  Workload = "pictures-saved"  // one picture that was saved again and again
)

// PictureWorkloads lists them all.
var PictureWorkloads = []Workload{Apart, Pixels, Near, Saved}

// Shown says whether a workload is one of pictures.
func (w Workload) Shown() bool { return slices.Contains(PictureWorkloads, w) }

func mix(n uint64) uint64 {
	n = (n ^ n>>30) * 0xbf58476d1ce4e5b9
	n = (n ^ n>>27) * 0x94d049bb133111eb
	return n ^ n>>31
}

// Pictures makes up n pictures and what stands behind them.
func Pictures(w Workload, n int) ([]relate.File, relate.Sight) {
	files := make([]relate.File, n)
	for i := range files {
		p := &relate.Picture{Scheme: "test", Outcome: relate.Whole, Width: 1600, Height: 1200, Turned: 1, Frames: 1, Known: [4]float32{0, 0, 1, 1}, Pixels: sum("pixels", i), Looks: new([8]relate.Look)}
		from := uint64(0)
		switch w {
		case Apart:
			if from = uint64(i); i%10 == 9 {
				from--
			}
		case Pixels:
			p.Pixels = sum("pixels", 0)
		}
		for t := range p.Looks {
			p.Looks[t] = relate.Look{P: mix(from*16 + uint64(t) + 1), D: mix(from*16 + uint64(t) + 9)}
			if w == Near {
				p.Looks[t].P ^= 1<<(mix(uint64(i))%64) | 1<<(mix(uint64(i)+7)%64)
			}
		}
		files[i] = file(i, sum(string(w), i))
		files[i].Picture = p
	}
	s := &sight{}
	if w == Saved || w == Apart {
		s.raster = &relate.Raster{Luma: waves(relate.RasterSide, relate.RasterSide), Cb: make([]uint8, relate.ChromaSide*relate.ChromaSide), Cr: make([]uint8, relate.ChromaSide*relate.ChromaSide)}
		s.plane = &relate.Plane{W: 64, H: 48, Luma: waves(64, 48)}
	}
	return files, s
}

func waves(w, h int) []uint8 {
	p := make([]uint8, w*h)
	for i := range p {
		p[i] = uint8(60 + bits.OnesCount(uint(i%w*7^i/w*5))*20)
	}
	return p
}

// sight shows one picture behind every file, or none.
type sight struct {
	raster *relate.Raster
	plane  *relate.Plane
}

func (s *sight) Raster(int) *relate.Raster { return s.raster }
func (s *sight) Fetch([]int)               {}

// Detail returns less than was asked for, so that decoding is left out.
func (s *sight) Detail(int, relate.View, int, int) *relate.Plane { return s.plane }

func (s *sight) Each(n int, do func(int)) int {
	var wg sync.WaitGroup
	workers := min(runtime.GOMAXPROCS(0), n)
	for g := range workers {
		wg.Go(func() {
			for k := g; k < n; k += workers {
				do(k)
			}
		})
	}
	wg.Wait()
	return 0
}
