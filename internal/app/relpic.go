package app

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/picprint"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

const (
	StagePictures Stage = "pictures" // decode every picture and describe it
	StageLooks    Stage = "looks"    // compare pictures that may be the same
)

const (
	pictureTime = 30 * time.Second // for one decode
	// pictureBase is what one picture takes besides its marks and its raster.
	pictureBase = 1024
	// mostPlanes views are kept, of at most planeBytes each.
	mostPlanes = 64
	planeBytes = 1 << 20
	// leastDecoding is room for the largest picture that is decoded at all.
	leastDecoding = 512
)

// testRasters lets a test make the memory for small copies scarce.
var testRasters *int

// PictureScan says where the comparison of pictures got its data from.
type PictureScan struct {
	Read   int `json:"read"`   // contents decoded in this run
	Reused int `json:"reused"` // hashes from the journal
	Again  int `json:"again"`  // decoded once more for a small copy or a closer look
	// Rasters is how many small copies fit into the memory limit at once.
	Rasters int `json:"rastersInMemory"`
	// DecodingMB bounds the estimated memory of all decoders together. It is
	// not part of the limit in Memory.
	DecodingMB int          `json:"decodingMb"`
	Gaps       []relate.Gap `json:"gaps,omitempty"`
}

// sight holds small copies of pictures while they are compared. It keeps them
// in memory only, as many as the limit allows, and decodes others again.
type sight struct {
	s     *relater
	ctx   context.Context
	scan  *PictureScan
	room  *space
	most  int // rasters
	marks bool

	readers chan *picprint.Reader
	planes  planes

	mu     sync.Mutex
	kept   map[int]*relate.Raster
	recent []int // the last used one is the last
	lost   map[int]bool
}

// space is a number of bytes that several workers share.
type space struct {
	mu   sync.Mutex
	cond *sync.Cond
	free int64
	all  int64
}

func newSpace(n int64) *space {
	s := &space{free: n, all: n}
	s.cond = sync.NewCond(&s.mu)
	return s
}

// take waits for room and returns what gives it back. More than there is
// counts as all of it, so that a large picture is decoded alone.
func (s *space) take(n int64) (release func()) {
	n = min(max(n, 0), s.all)
	s.mu.Lock()
	for s.free < n {
		s.cond.Wait()
	}
	s.free -= n
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		s.free += n
		s.mu.Unlock()
		s.cond.Broadcast()
	}
}

// viewed names one view of one picture.
type viewed struct {
	file int
	view relate.View
	w, h int
}

// planes keeps the last views, because a picture is often compared with
// several others in a row. Two workers that want the same one decode it once.
type planes struct {
	mu   sync.Mutex
	most int
	kept map[viewed]*view
	old  []viewed // the oldest is the first
}

type view struct {
	once  sync.Once
	plane *relate.Plane
}

func (p *planes) get(k viewed, make func() *relate.Plane) *relate.Plane {
	if p.most < 1 {
		return make()
	}
	p.mu.Lock()
	x := p.kept[k]
	if x == nil {
		if len(p.old) == p.most {
			delete(p.kept, p.old[0])
			p.old = p.old[1:]
		}
		x = &view{}
		p.kept[k] = x
		p.old = append(p.old, k)
	}
	p.mu.Unlock()
	x.once.Do(func() { x.plane = make() })
	return x.plane
}

func isPicture(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, 512)
	n, _ := f.Read(b)
	return imaging.Sniff(b[:n]) != ""
}

// pictures decodes every picture once for each content.
func (s *relater) pictures(ctx context.Context) *sight {
	see := &sight{s: s, ctx: ctx, scan: &PictureScan{}, marks: s.Crops, kept: map[int]*relate.Raster{}, lost: map[int]bool{}, readers: make(chan *picprint.Reader, s.Workers)}
	for range s.Workers {
		see.readers <- picprint.NewReader()
	}
	s.out.PictureScan, s.unseen = see.scan, map[string]int{}
	identity := picprint.Identity()
	s.out.Versions["pictures"] = identity + "|" + relate.PicturesVersion
	s.unsupportedPictures()

	var which []int
	for i := range s.files {
		if u := &s.files[i]; u.Problem == "" && u.st != nil && u.Bytes > 0 && isPicture(u.Path) {
			which = append(which, i)
		}
	}
	changed := make([]bool, len(s.files))
	bare := slices.DeleteFunc(slices.Clone(which), func(i int) bool { return s.files[i].Content != "" })
	cause, rest := s.pool.each(ctx, StagePictures, bare, false, func() (func(int), func()) {
		return func(i int) {
			u := &s.files[i]
			sum, err := utils.Digest(ctx, u.Path)
			if err != nil || !u.still() {
				changed[i] = true
				return
			}
			u.Content, u.Alone = sum, false
		}, func() {}
	})
	if len(rest) > 0 {
		s.unseen[cause.String()] += len(rest)
	}
	seen := map[string]bool{}
	which = slices.DeleteFunc(which, func(i int) bool {
		c := s.files[i].Content
		if changed[i] {
			s.unseen["changed or could not be read"]++
		}
		if c == "" || seen[c] {
			return true
		}
		seen[c] = true
		return false
	})

	limit := int64(s.out.Memory.MB) << 20 / s.shares()
	each := int64(pictureBase)
	if see.marks {
		each += picprint.MostMarks * relate.MarkBytes
	}
	// At least a quarter is for small copies.
	if room := int(limit * 3 / 4 / each); len(which) > room {
		s.unseen["limit on memory for pictures"] += len(which) - room
		which = which[:room]
	}
	left := limit - each*int64(len(which))
	see.planes = planes{most: int(min(mostPlanes, left/8/planeBytes)), kept: map[viewed]*view{}}
	see.most = int((left - int64(see.planes.most)*planeBytes) / relate.RasterBytes)
	if testRasters != nil {
		see.most = *testRasters
	}
	see.scan.Rasters = see.most
	see.scan.DecodingMB = max(leastDecoding, s.out.Memory.MB/2)
	see.room = newSpace(int64(see.scan.DecodingMB) << 20)

	stage := "look|" + identity + "|"
	fresh := slices.DeleteFunc(slices.Clone(which), func(i int) bool {
		u := &s.files[i]
		var p relate.Picture
		if see.marks || s.Journal == nil || !s.Journal.Recall(stage+u.Content, &p) || p.Scheme != picprint.Scheme {
			return false // marks are never kept, so they are always read
		}
		see.scan.Reused++
		u.Picture = &p
		return true
	})
	cause, rest = s.pool.each(ctx, StagePictures, fresh, false, func() (func(int), func()) {
		r := <-see.readers
		return func(i int) {
			u := &s.files[i]
			p, err := see.read(r, i, see.marks)
			if err != nil || !u.still() {
				changed[i] = true
				return
			}
			// What had to be stopped may work next time.
			if s.Journal != nil && p.Picture.Outcome != relate.Failed && p.Picture.Outcome != relate.Plain {
				// A journal that cannot be written only costs a later run some time.
				_ = s.Journal.Keep(stage+u.Content, p.Picture)
			}
			p.Picture.Marks = p.Marks
			u.Picture = &p.Picture
			if p.Raster != nil {
				see.keep(i, p.Raster, false)
			}
		}, func() { see.readers <- r }
	})
	if len(rest) > 0 {
		s.unseen[cause.String()] += len(rest)
	}
	for _, i := range fresh {
		if changed[i] {
			why := "changed or could not be read"
			if ctx.Err() != nil {
				why = CauseCancelled.String()
			}
			s.unseen[why]++
		}
	}
	for _, i := range which {
		u := &s.files[i]
		if u.Picture == nil || u.Picture.Outcome == relate.Plain {
			continue
		}
		if p := u.Picture; p.Outcome != relate.Whole {
			see.scan.Gaps = append(see.scan.Gaps, relate.Gap{File: u.ID, Outcome: p.Outcome, Why: p.Why})
			if p.Outcome == relate.Limited || p.Outcome == relate.Failed {
				s.unseen["not decoded, "+p.Why]++
			}
		}
	}
	see.scan.Read = len(fresh) - len(rest)
	return see
}

// read decodes a file once there is room for it.
func (x *sight) read(r *picprint.Reader, i int, marks bool) (picprint.Print, error) {
	path := x.s.files[i].Path
	defer x.room.take(r.Need(x.ctx, path, pictureTime))()
	return r.Read(x.ctx, path, pictureTime, marks)
}

// keep holds a small copy. Without more, it is dropped when all room is used.
func (x *sight) keep(i int, r *relate.Raster, more bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if len(x.kept) >= x.most {
		if !more || len(x.recent) == 0 {
			return
		}
		delete(x.kept, x.recent[0])
		x.recent = x.recent[1:]
	}
	x.kept[i] = r
	x.recent = append(x.recent, i)
}

func (x *sight) have(i int) (*relate.Raster, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	r := x.kept[i]
	return r, r != nil || x.lost[i]
}

// Fetch decodes those that are missing. It drops the oldest others.
func (x *sight) Fetch(files []int) {
	var missing []int
	wanted := map[int]bool{}
	for _, i := range files {
		if _, ok := x.have(i); !ok {
			missing = append(missing, i)
		}
		wanted[i] = true
	}
	if len(missing) == 0 || len(wanted) > x.most {
		return // Raster gets them one by one
	}
	x.mu.Lock()
	// What is needed now is the last to go.
	old := slices.DeleteFunc(slices.Clone(x.recent), func(i int) bool { return wanted[i] })
	x.recent = append(old, slices.DeleteFunc(x.recent, func(i int) bool { return !wanted[i] })...)
	x.mu.Unlock()
	x.s.pool.each(x.ctx, "", missing, false, func() (func(int), func()) {
		r := <-x.readers
		return func(i int) { x.load(r, i) }, func() { x.readers <- r }
	})
}

func (x *sight) load(r *picprint.Reader, i int) *relate.Raster {
	p, err := x.read(r, i, false)
	if err != nil || p.Raster == nil || !x.s.files[i].still() {
		x.mu.Lock()
		x.lost[i] = true
		x.mu.Unlock()
		return nil
	}
	x.mu.Lock()
	x.scan.Again++
	x.mu.Unlock()
	x.keep(i, p.Raster, true)
	return p.Raster
}

func (x *sight) Raster(i int) *relate.Raster {
	if r, ok := x.have(i); ok {
		return r
	}
	if x.s.pool.gate.enter(x.ctx, false) != CauseNone {
		return nil
	}
	r := <-x.readers
	defer func() { x.readers <- r }()
	return x.load(r, i)
}

func (x *sight) Detail(i int, v relate.View, w, h int) *relate.Plane {
	return x.planes.get(viewed{i, v, w, h}, func() *relate.Plane { return x.detail(i, v, w, h) })
}

func (x *sight) detail(i int, v relate.View, w, h int) *relate.Plane {
	r := <-x.readers
	defer func() { x.readers <- r }()
	path := x.s.files[i].Path
	defer x.room.take(r.Need(x.ctx, path, pictureTime))()
	p := r.Detail(x.ctx, path, pictureTime, v, w, h)
	if p == nil || !x.s.files[i].still() {
		return nil
	}
	x.mu.Lock()
	x.scan.Again++
	x.mu.Unlock()
	return p
}

func (x *sight) Each(n int, do func(k int)) (skipped int) {
	which := make([]int, n)
	for k := range which {
		which[k] = k
	}
	cause, rest := x.s.pool.each(x.ctx, StageLooks, which, false, func() (func(int), func()) { return do, func() {} })
	if len(rest) > 0 {
		x.s.stoppedLooks = cause
	}
	return len(rest)
}

func (x *sight) close() {
	for range cap(x.readers) {
		(<-x.readers).Close()
	}
	x.kept, x.planes.kept = nil, nil
}

func (s *relater) unsupportedPictures() {
	s.out.Unsupported = slices.Clone(s.out.Unsupported)
	s.out.Unsupported[0] = "pictures in HEIC, AVIF and camera raw formats, later frames of animations, and copies that were stretched or turned by a few degrees"
	if !s.Crops {
		s.out.NotLooked = append(s.out.NotLooked, "pictures that are part of another; add --crops")
	}
}

func (s *relater) incompletePictures() {
	r := &s.out
	for why, n := range s.unseen {
		r.Incomplete = append(r.Incomplete, fmt.Sprintf("pictures, %s: %d files", strings.TrimSuffix(why, ", "), n))
	}
	p := r.Summary.Pictures
	if p == nil {
		return
	}
	say := func(why string, n int) {
		if n > 0 {
			r.Incomplete = append(r.Incomplete, fmt.Sprintf("pictures, %s: %d", why, n))
		}
	}
	say("more similar ones than are checked for one picture", p.Crowded)
	why := s.stoppedLooks.String()
	if why == "" {
		why = "limit"
	}
	say(why, p.Skipped)
	say("could not be read again for a comparison", p.Unread)
}
