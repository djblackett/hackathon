package app

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/djblackett/bootdev-hackathon/internal/chunk"
	"github.com/djblackett/bootdev-hackathon/internal/parts"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

const StageBeginnings Stage = "beginnings" // hashes of the first bytes of files

func (s *relater) signatures() []relate.File {
	files := make([]relate.File, len(s.files))
	for i, f := range s.files {
		files[i] = f.File
	}
	return files
}

// still says whether a file is the one that was listed.
func (u *relatedUnit) still() bool {
	st, err := os.Lstat(u.Path)
	return err == nil && u.st != nil && os.SameFile(st, u.st) && st.Size() == u.st.Size() && st.ModTime().Equal(u.st.ModTime())
}

// beginnings reads what relate needs to find cut-off copies. Every file gives
// its first bytes. Only those that share them are read completely, once, and
// only those that turn out to be a beginning have their structure checked. A
// file that is left out keeps whatever else is known about it.
func (s *relater) beginnings(ctx context.Context) {
	s.missed = map[string]int{}
	run := func(stage Stage, which []int, worker func() (func(int), func())) {
		cause, rest := s.pool.each(ctx, stage, which, false, worker)
		if len(rest) > 0 {
			s.missed[cause.String()] += len(rest)
		}
	}
	plain := func(do func(int)) func() (func(int), func()) {
		return func() (func(int), func()) { return do, func() {} }
	}
	failed := make([]string, len(s.files)) // written by one worker each
	fail := func(i int) {
		if ctx.Err() != nil {
			failed[i] = CauseCancelled.String()
		} else {
			failed[i] = "changed or could not be read"
		}
	}

	var which []int
	for i := range s.files {
		if u := &s.files[i]; u.Problem == "" && u.st != nil && u.Bytes >= relate.MinCut {
			which = append(which, i)
		}
	}
	run(StageBeginnings, which, plain(func(i int) {
		u := &s.files[i]
		head4, head64, filled, err := utils.Beginnings(ctx, u.Path, relate.MinCut, relate.LongHead)
		if err != nil || !u.still() {
			fail(i)
			return
		}
		u.Cut = &relate.Cut{Head4: head4, Head64: head64, Filled: filled}
	}))

	asks, skipped := relate.Plan(s.signatures())
	if skipped > 0 {
		s.missed["limit on beginnings"] += skipped
	}
	which = which[:0]
	for i := range s.files {
		if _, ok := asks[i]; ok {
			which = append(which, i)
		}
	}
	run(StageBeginnings, which, plain(func(i int) {
		u := &s.files[i]
		lengths := asks[i]
		padded := u.Cut.Padded(u.Bytes) && u.Cut.Filled >= relate.MinCut
		if padded {
			lengths = withLength(lengths, u.Cut.Filled)
		}
		sum, at, err := utils.DigestAt(ctx, u.Path, lengths)
		if err != nil || !u.still() || u.Content != "" && u.Content != sum {
			fail(i)
			return
		}
		u.Content, u.Alone = sum, false
		if padded {
			u.Cut.FilledSHA = at[u.Cut.Filled]
		}
		u.Cut.At = at
	}))

	s.pieces(ctx, run, fail, plain)
	s.shapes(ctx, run)
	for _, why := range failed {
		if why != "" {
			s.missed[why]++
		}
	}
}

// What one part costs while files are compared, measured at 170 to 200 bytes,
// and the length that is counted as one part. Parts are longer on average.
const (
	partMemory = 200
	partLength = 8 << 10
)

// pieces cuts every larger file into parts, once for each content.
func (s *relater) pieces(ctx context.Context, run func(Stage, []int, func() (func(int), func())), fail func(int), plain func(func(int)) func() (func(int), func())) {
	var which []int
	seen := map[string]bool{}
	room := int64(s.out.Memory.MB) << 20 / partMemory / s.shares()
	for i := range s.files {
		u := &s.files[i]
		if u.Problem != "" || u.st == nil || u.Bytes < relate.MinPieced || seen[u.Content] {
			continue
		}
		if u.Content != "" {
			seen[u.Content] = true
		}
		// Files past the limit, in the order of their paths, are left out.
		if room -= u.Bytes/partLength + 1; room < 0 {
			s.missed["limit on memory for parts"]++
			continue
		}
		which = append(which, i)
	}
	run(StageBeginnings, which, plain(func(i int) {
		u := &s.files[i]
		var cut relate.Pieces
		sum := sha256.New()
		err := utils.ReadUnchanged(ctx, u.Path, func(r io.Reader) (err error) {
			cut, err = chunk.Split(io.TeeReader(r, sum))
			return err
		})
		content := fmt.Sprintf("%x", sum.Sum(nil))
		if err != nil || !u.still() || u.Content != "" && u.Content != content {
			fail(i)
			return
		}
		u.Content, u.Alone, u.Pieces = content, false, &cut
	}))
}

// shapes checks the structure of the files that are part of a relation, one of
// each content.
func (s *relater) shapes(ctx context.Context, run func(Stage, []int, func() (func(int), func()))) {
	matched := relate.Matched(s.signatures())
	seen := map[string]bool{}
	var which []int
	for _, i := range matched {
		if c := s.files[i].Content; !seen[c] {
			seen[c] = true
			which = append(which, i)
		}
	}
	ends := make([]*relate.End, len(s.files))
	run(StageBeginnings, which, func() (func(int), func()) {
		reader := parts.NewReader()
		return func(i int) {
			if end, err := reader.Shape(ctx, s.files[i].Path); err == nil && s.files[i].still() {
				ends[i] = &end
			}
		}, reader.Close
	})
	for _, i := range which {
		if ends[i] == nil || ends[i].State == relate.EndUnchecked && ends[i].Why != "" {
			s.missed["structure not checked"]++
		}
	}
	byContent := map[string]*relate.End{}
	for _, i := range which {
		byContent[s.files[i].Content] = ends[i]
	}
	for _, i := range matched {
		u := &s.files[i]
		if u.Cut == nil {
			continue
		}
		if u.Cut.End = byContent[u.Content]; u.Cut.End == nil {
			// Without the check nothing can be read into the bytes.
			u.Cut.End = &relate.End{State: relate.EndUnchecked, Header: -1, Why: "the structural check did not finish"}
		}
	}
}

// withLength adds n to ascending lengths, leaving the given slice as it is.
func withLength(lengths []int64, n int64) []int64 {
	at, found := slices.BinarySearch(lengths, n)
	if found {
		return lengths
	}
	return slices.Insert(slices.Clip(lengths), at, n)
}
