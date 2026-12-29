package relate

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const block = 8192

// blocks names pieces of 8 KB: blocks("a", 0, 3) is a0 a1 a2.
func blocks(prefix string, from, to int) (out []string) {
	for i := from; i < to; i++ {
		out = append(out, prefix+strconv.Itoa(i))
	}
	return out
}

func join(parts ...[]string) []string { return slices.Concat(parts...) }

// made is a file of named pieces. A name starting with "0" is a piece of
// zeros, one starting with "=" tells nothing.
func made(name string, end End, pieces []string) File {
	f := at(name, strings.Join(pieces, ","))
	f.Bytes = int64(len(pieces)) * block
	p := &Pieces{}
	for i, piece := range pieces {
		x := Piece{Bytes: block, Telling: !strings.HasPrefix(piece, "0") && !strings.HasPrefix(piece, "=")}
		copy(x.Sum[:], sum(piece))
		if strings.HasPrefix(piece, "0") {
			x.Sum = [16]byte{}
			if n := len(p.Zeros); n > 0 && p.Zeros[n-1].At+p.Zeros[n-1].Bytes == int64(i)*block {
				p.Zeros[n-1].Bytes += block
			} else {
				p.Zeros = append(p.Zeros, Run{At: int64(i) * block, Bytes: block})
			}
		}
		p.Chunks = append(p.Chunks, x)
	}
	f.Pieces = p
	f.Cut = &Cut{End: &end}
	return f
}

var (
	original = blocks("a", 0, 40)
	holed    = join(blocks("a", 0, 10), []string{"x"}, blocks("a", 11, 40))
)

func TestDamagedCopyNeedsDamageOnExactlyOneSide(t *testing.T) {
	r := relateAll(t, made("d", early, holed), made("o", complete, original))
	same(t, "relations", readings(r), "proven d shares-segments o / damaged-copy possible")
	x := r.Relations[0]
	if x.SharedBytes != 39*block || len(x.Segments) != 2 || x.Segments[1] != (Segment{At: 11 * block, In: 11 * block, Bytes: 29 * block}) {
		t.Errorf("%d bytes in %+v", x.SharedBytes, x.Segments)
	}
	r = relateAll(t, made("d", complete, holed), made("o", complete, original))
	same(t, "no damage seen", readings(r), "proven d shares-segments o / related possible")
	r = relateAll(t, made("d", early, holed), made("o", early, original))
	same(t, "both damaged", readings(r), "proven d shares-segments o / common-source possible")
	x = r.Relations[0]
	if !x.Undirected || !slices.ContainsFunc(x.Reading.Because, func(s string) bool { return strings.Contains(s, "not established") }) {
		t.Errorf("undirected %v, because %q", x.Undirected, x.Reading.Because)
	}
}

func TestACommonSourceNeedsMostOfBothFilesInOrder(t *testing.T) {
	r := relateAll(t, made("d", early, join(blocks("a", 0, 12), blocks("x", 0, 28))), made("o", early, original))
	same(t, "a third shared", readings(r), "proven d shares-segments o / related possible")
	r = relateAll(t, made("d", early, join(blocks("a", 20, 40), []string{"x"}, blocks("a", 0, 19))), made("o", early, original))
	same(t, "another order", readings(r), "proven d shares-segments o / related possible")
	// Three damaged files name no pair, and they do not chain into a group.
	r = relateAll(t, made("d", early, holed), made("e", early, join(blocks("a", 0, 30), []string{"y"}, blocks("a", 31, 40))), made("o", early, original))
	for _, x := range r.Relations {
		if x.To != "" && x.Reading.What == "common-source" && x.Fits > 1 {
			t.Errorf("%+v", x)
		}
	}
}

// Parts are compared by checksums and not byte by byte, and the report says so.
func TestEvidenceNamesTheComparisonThatWasMade(t *testing.T) {
	r := relateAll(t, made("d", early, holed), made("o", complete, original))
	if e := r.Relations[0].Evidence[0]; e.Check != "sha-256/128 of each part" || !strings.Contains(e.What, "checksums") {
		t.Errorf("%+v", e)
	}
	whole := data(1, 40000)
	r = relateAll(t, start(t, begun{"a", whole[:20000], early}, begun{"b", whole, complete})...)
	if e := r.Relations[0].Evidence[0]; e.Check != "sha-256 of the whole beginning" {
		t.Errorf("%+v", e)
	}
}

func TestAHoleThatTheOtherFileHasFilledIsDamage(t *testing.T) {
	holed := join(blocks("a", 0, 10), []string{"0", "0"}, blocks("a", 12, 40))
	r := relateAll(t, made("d", other, holed), made("o", other, original))
	same(t, "relations", readings(r), "proven d shares-segments o / damaged-copy possible")
	// The same zeros in both files are content.
	other2 := join(blocks("a", 0, 10), []string{"0", "0"}, blocks("a", 12, 39), []string{"z"})
	r = relateAll(t, made("d", other, holed), made("o", other, other2))
	same(t, "zeros in both", readings(r), "proven d shares-segments o / related possible")
}

func TestTheDamagedFileMayBeTheLargerOne(t *testing.T) {
	inserted := join(blocks("a", 0, 10), []string{"new", "x"}, blocks("a", 11, 40))
	r := relateAll(t, made("o", complete, original), made("d", early, inserted))
	same(t, "relations", readings(r), "proven d shares-segments o / damaged-copy possible")
}

func TestReorderedPartsAreNotADamagedCopy(t *testing.T) {
	moved := join(blocks("a", 20, 40), []string{"x"}, blocks("a", 0, 19))
	r := relateAll(t, made("d", early, moved), made("o", complete, original))
	same(t, "relations", readings(r), "proven d shares-segments o / related possible")
}

func TestFragmentOfALargerFile(t *testing.T) {
	r := relateAll(t, made("f", other, blocks("a", 15, 27)), made("o", complete, original))
	same(t, "relations", readings(r), "proven f shares-segments o / fragment possible")
	// A piece from the middle of a file does not start like a file of a format.
	r = relateAll(t, made("f", early, blocks("a", 15, 27)), made("o", complete, original))
	same(t, "starts like a file", readings(r), "proven f shares-segments o / related possible")
	// A file that is whole in itself and also sits inside another is not a
	// broken-off piece of it.
	r = relateAll(t, made("f", complete, blocks("a", 15, 27)), made("o", complete, original))
	same(t, "whole", readings(r), "proven f shares-segments o / related possible")
}

func TestTwoEqualCounterpartsDecideNothing(t *testing.T) {
	r := relateAll(t, made("f", other, blocks("a", 0, 12)),
		made("o", complete, join(original, blocks("b", 0, 4))),
		made("p", complete, join(original, blocks("c", 0, 4))))
	got := readings(r)
	if !slices.Contains(got, "proven f shares-segments o+p / related insufficient") {
		t.Errorf("%q", got)
	}
}

func TestDamagedSiblingsDoNotCompeteWithAnIntactFile(t *testing.T) {
	r := relateAll(t, made("d", early, holed),
		made("e", early, join(blocks("a", 0, 30), []string{"y"}, blocks("a", 31, 40))),
		made("o", complete, original))
	same(t, "relations", readings(r), "proven d shares-segments o / damaged-copy possible", "proven e shares-segments o / damaged-copy possible")
	if len(r.Relations[0].Limits) == 0 {
		t.Error("the damaged sibling is not mentioned")
	}
}

func TestLittleCommonOrUntellingContentSaysNothing(t *testing.T) {
	// A quarter of the file is the least that is said, and it is only possible.
	r := relateAll(t, made("d", early, join(blocks("a", 0, 9), blocks("x", 0, 31))), made("o", complete, original))
	same(t, "below a quarter", readings(r))
	r = relateAll(t, made("d", early, join(blocks("a", 0, 12), blocks("x", 0, 28))), made("o", complete, original))
	same(t, "a quarter", readings(r), "proven d shares-segments o / related possible")
	// Blank pieces count as not shared.
	blank := blocks("=", 0, 30)
	r = relateAll(t, made("d", early, join(blank, blocks("x", 0, 10))), made("o", complete, join(blank, blocks("y", 0, 10))))
	same(t, "blank", readings(r))
	// Pieces that more than 20 contents hold select nothing.
	var files []File
	for i := range 25 {
		files = append(files, made("t"+strconv.Itoa(i), complete, join(blocks("t", 0, 20), blocks("own"+strconv.Itoa(i)+"-", 0, 4))))
	}
	same(t, "template", readings(relateAll(t, files...)))
	// Under 64 KB nothing is compared.
	r = relateAll(t, made("d", early, blocks("a", 0, 7)), made("o", complete, original))
	same(t, "short", readings(r))
}

func TestAPairIsSaidOnceAndNotTwiceWithAPrefix(t *testing.T) {
	r := relateAll(t, made("p", complete, join(blocks("a", 0, 20), blocks("b", 0, 4))), made("q", complete, join(blocks("a", 0, 20), blocks("c", 0, 4))))
	same(t, "once", readings(r), "proven p shares-segments q / related possible")
}

// The holed file shows its hole only beside the intact one, not beside the
// fragment, which does not reach that far.
func TestAFragmentPrefersTheFileWithoutDamage(t *testing.T) {
	zeroed := join(blocks("a", 0, 10), []string{"0", "0"}, blocks("a", 12, 40))
	r := relateAll(t, made("f", other, blocks("a", 20, 32)), made("h", other, zeroed), made("o", other, original))
	same(t, "relations", readings(r), "proven f shares-segments o / fragment possible", "proven h shares-segments o / damaged-copy possible")
}

func TestAFileThatHoldsOnlyASmallPartIsNotItsOriginal(t *testing.T) {
	r := relateAll(t, made("d", early, original), made("p", other, blocks("a", 10, 24)))
	same(t, "relations", readings(r), "proven d shares-segments p / related possible")
}

func TestABrokenPictureNeedsACounterpartThatPassesItsCheck(t *testing.T) {
	r := relateAll(t, made("d", early, holed), made("o", other, original))
	same(t, "relations", readings(r), "proven d shares-segments o / related possible")
}

// parted makes signatures of files with 16 parts each. same says which parts
// two files share.
func parted(n int, same func(file, part int) string) []File {
	files := make([]File, n)
	for i := range files {
		var names []string
		for j := range 16 {
			names = append(names, same(i, j))
		}
		files[i] = made(strconv.Itoa(i), early, names)
	}
	return files
}

func BenchmarkParts(b *testing.B) {
	own := func(i, j int) string { return strconv.Itoa(i) + "." + strconv.Itoa(j) }
	for name, same := range map[string]func(int, int) string{
		"nothing-shared": own,
		"pairs":          func(i, j int) string { return own(i/2+i%2*(j/15)*1_000_000, j) },
		"families-of-20": func(i, j int) string { return own(i/20+(i%20)*(j/15)*1_000_000, j) },
		"one-template":   func(i, j int) string { return own((j/12)*i, j) },
	} {
		for _, n := range []int{1000, 10000, 100000} {
			b.Run(name+"/"+strconv.Itoa(n), func(b *testing.B) {
				files := parted(n, same)
				b.ReportAllocs()
				for b.Loop() {
					Matched(files)
					if _, err := Relate(context.Background(), files); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
