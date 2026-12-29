package chunk

import (
	"bytes"
	"math/rand/v2"
	"testing"
	"testing/iotest"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

func random(seed uint64, n int) []byte {
	r := rand.NewChaCha8([32]byte{byte(seed)})
	b := make([]byte, n)
	r.Read(b)
	return b
}

func split(t *testing.T, b []byte) relate.Pieces {
	t.Helper()
	r, err := Split(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func shared(a, b relate.Pieces) (n int64) {
	has := map[[16]byte]bool{}
	for _, c := range b.Chunks {
		has[c.Sum] = true
	}
	for _, c := range a.Chunks {
		if has[c.Sum] {
			n += int64(c.Bytes)
		}
	}
	return n
}

func TestChunksCoverTheFileWithinTheirSizes(t *testing.T) {
	b := random(1, 1<<20)
	r := split(t, b)
	var total int64
	for i, c := range r.Chunks {
		total += int64(c.Bytes)
		if int(c.Bytes) > Largest || i < len(r.Chunks)-1 && int(c.Bytes) < Smallest {
			t.Errorf("chunk %d has %d bytes", i, c.Bytes)
		}
		if !c.Telling {
			t.Errorf("random chunk %d is not telling", i)
		}
	}
	if total != int64(len(b)) {
		t.Errorf("%d of %d bytes", total, len(b))
	}
	if average := total / int64(len(r.Chunks)); average < 6000 || average > 14000 {
		t.Errorf("average %d", average)
	}
	short, err := Split(iotest.OneByteReader(bytes.NewReader(b[:100000])))
	if err != nil || len(short.Chunks) == 0 || shared(short, r) < 80000 {
		t.Errorf("depends on how the bytes arrive: %v", err)
	}
}

func TestInsertedAndDeletedBytesDisturbOnlyNearby(t *testing.T) {
	b := random(2, 1<<20)
	whole := split(t, b)
	inserted := append(append(bytes.Clone(b[:300000]), random(3, 77)...), b[300000:]...)
	deleted := append(bytes.Clone(b[:500000]), b[500100:]...)
	for name, m := range map[string][]byte{"inserted": inserted, "deleted": deleted, "beginning lost": b[123457:]} {
		if n := shared(split(t, m), whole); n < int64(len(m))-3*Largest {
			t.Errorf("%s: only %d of %d shared", name, n, len(m))
		}
	}
}

func TestBlankAndRepetitiveChunksTellNothingAndZeroRunsAreListed(t *testing.T) {
	b := append(append(random(4, 100000), make([]byte, 50000)...), random(5, 100000)...)
	r := split(t, b)
	if len(r.Zeros) != 1 || r.Zeros[0].At != 100000 || r.Zeros[0].Bytes != 50000 {
		t.Errorf("zero runs %+v", r.Zeros)
	}
	for _, c := range split(t, bytes.Repeat([]byte("ab"), 100000)).Chunks {
		if c.Telling {
			t.Error("a repetitive chunk tells something")
		}
	}
	if z := split(t, make([]byte, 1<<20)); len(z.Zeros) != 1 || z.Zeros[0].Bytes != 1<<20 {
		t.Errorf("all zeros: %+v", z.Zeros)
	}
}

func BenchmarkSplit(b *testing.B) {
	data := random(6, 64<<20)
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		if _, err := Split(bytes.NewReader(data)); err != nil {
			b.Fatal(err)
		}
	}
}
