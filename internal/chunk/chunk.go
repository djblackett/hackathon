// Package chunk cuts a stream into pieces whose boundaries depend on the bytes
// around them, so that bytes inserted or deleted in one place leave the pieces
// elsewhere as they were. It holds one piece at a time.
package chunk

import (
	"crypto/sha256"
	"encoding/binary"
	"io"
	"math/bits"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// Version names the boundaries and checksums. Results of different versions
// share nothing.
const Version = "chunks-1"

const (
	Smallest = 2 << 10
	Largest  = 64 << 10
	// A boundary falls where 13 bits of the rolling hash are zero, so pieces
	// average about 8 KB past the smallest.
	mask = uint64(1<<13-1) << 51
	// telling is the number of different byte values above which a piece says
	// something about its file. Blank and repetitive pieces do not.
	telling = 16
	// ZeroRun is the shortest run of zeros that is listed.
	ZeroRun  = 4096
	mostRuns = 32
)

// gear gives every byte value a fixed number for the rolling hash.
var gear = func() (t [256]uint64) {
	for i := range t {
		sum := sha256.Sum256([]byte{'g', byte(i)})
		t[i] = binary.LittleEndian.Uint64(sum[:])
	}
	return t
}()

// Split reads to the end.
func Split(r io.Reader) (out relate.Pieces, err error) {
	buf := make([]byte, 0, 4*Largest)
	var at, zeros int64 // position of buf[0], and zeros ending before it
	run := func(end int64) {
		if zeros >= ZeroRun && len(out.Zeros) < mostRuns {
			out.Zeros = append(out.Zeros, relate.Run{At: end - zeros, Bytes: zeros})
		}
		zeros = 0
	}
	for end := false; ; {
		for !end && len(buf) < Largest {
			n, err := r.Read(buf[len(buf):cap(buf)])
			buf = buf[:len(buf)+n]
			if err == io.EOF {
				end = true
			} else if err != nil {
				return relate.Pieces{}, err
			}
		}
		if len(buf) == 0 {
			run(at)
			return out, nil
		}
		n := boundary(buf)
		piece := buf[:n]
		var seen [4]uint64
		for i, b := range piece {
			seen[b>>6] |= 1 << (b & 63)
			if b == 0 {
				zeros++
			} else if zeros > 0 {
				run(at + int64(i))
			}
		}
		sum := sha256.Sum256(piece)
		values := bits.OnesCount64(seen[0]) + bits.OnesCount64(seen[1]) + bits.OnesCount64(seen[2]) + bits.OnesCount64(seen[3])
		out.Chunks = append(out.Chunks, relate.Piece{Sum: [16]byte(sum[:16]), Bytes: int32(n), Telling: values > telling})
		at += int64(n)
		buf = buf[:copy(buf, buf[n:])]
	}
}

// boundary is the length of the next piece.
func boundary(b []byte) int {
	n := min(len(b), Largest)
	var h uint64
	for i := Smallest - 64; i < n; i++ {
		if i < 0 {
			continue
		}
		h = h<<1 + gear[b[i]]
		if i >= Smallest && h&mask == 0 {
			return i + 1
		}
	}
	return n
}
