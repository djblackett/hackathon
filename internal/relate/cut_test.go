package relate

import (
	"context"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// data is n bytes without long runs of zeros; equal seeds give equal beginnings.
func data(seed, n int) string {
	r := rand.New(rand.NewPCG(uint64(seed), 7))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.IntN(255) + 1)
	}
	return string(b)
}

type begun struct {
	name, content string
	end           End
}

var (
	early    = End{State: EndBroken, Why: "no end-of-image marker", Header: 100}
	complete = End{State: EndWhole, Header: 100}
	other    = End{State: EndUnchecked}
)

// start prepares files the way a reader would: heads first, then what Plan asks.
func start(t *testing.T, given ...begun) []File {
	t.Helper()
	files := make([]File, len(given))
	for i, g := range given {
		f := at(g.name, g.content)
		c := &Cut{Filled: int64(len(strings.TrimRight(g.content, "\x00")))}
		if len(g.content) >= 4096 {
			c.Head4 = sum(g.content[:4096])
		}
		if len(g.content) >= 65536 {
			c.Head64 = sum(g.content[:65536])
		}
		end := g.end
		c.End = &end
		f.Cut = c
		files[i] = f
	}
	asks, _ := Plan(files)
	for i, lengths := range asks {
		if c := files[i].Cut; c.Filled < files[i].Bytes {
			c.FilledSHA = sum(given[i].content[:c.Filled])
		}
		files[i].Cut.At = map[int64]string{}
		for _, n := range lengths {
			files[i].Cut.At[n] = sum(given[i].content[:n])
		}
	}
	return files
}

func readings(r Result) (out []string) {
	for _, x := range r.Relations {
		line := string(x.Strength) + " " + x.From + " " + string(x.Type) + " " + x.To
		if x.To == "" {
			line += strings.Join(x.Candidates, "+")
		}
		if x.Reading != nil {
			line += " / " + x.Reading.What + " " + string(x.Reading.Strength)
		}
		out = append(out, line)
	}
	return out
}

func TestCutOffCopyIsProvenAsBytesAndOnlyPossibleAsReading(t *testing.T) {
	whole := data(1, 40000)
	r := relateAll(t, start(t, begun{"a", whole[:20000], early}, begun{"b", whole, complete})...)
	same(t, "relations", readings(r), "proven a prefix-of b / cut-off possible")
	x := r.Relations[0]
	if !strings.Contains(x.Evidence[0].What, "20000") || !slices.ContainsFunc(x.Reading.Because, func(s string) bool { return strings.Contains(s, "suggests") }) {
		t.Errorf("evidence %q, because %q", x.Evidence[0].What, x.Reading.Because)
	}
	// The bytes cannot tell the file it was cut from apart from a later edit.
	if !slices.ContainsFunc(x.Reading.Because, func(s string) bool { return strings.Contains(s, "edit") }) {
		t.Errorf("because %q", x.Reading.Because)
	}
	if r.Summary.Readings[Possible] != 1 || r.Summary.Readings[Likely] != 0 || r.Limits[PrefixOf] == "" {
		t.Errorf("summary %v, limits %q", r.Summary.Readings, r.Limits[PrefixOf])
	}
}

func TestCompleteShorterFileIsNeverCalledCutOff(t *testing.T) {
	whole := data(1, 40000)
	r := relateAll(t, start(t, begun{"a", whole[:20000], complete}, begun{"b", whole, complete})...)
	same(t, "relations", readings(r), "proven a prefix-of b")
	if len(r.Relations[0].Limits) == 0 {
		t.Error("no note that the shorter file is complete")
	}
}

func TestDivergingCounterpartsDecideNothing(t *testing.T) {
	head := data(1, 20000)
	r := relateAll(t, start(t, begun{"a", head, early}, begun{"b", head + data(2, 9000), complete}, begun{"c", head + data(3, 9000), complete})...)
	same(t, "relations", readings(r), "proven a prefix-of b+c / cut-off insufficient")
	if r.Relations[0].Fits != 2 {
		t.Errorf("fits %d", r.Relations[0].Fits)
	}
}

func TestReadingsAreNotInheritedAlongAChain(t *testing.T) {
	whole := data(1, 60000)
	// b is complete in itself, like an earlier revision of a PDF.
	r := relateAll(t, start(t, begun{"a", whole[:20000], early}, begun{"b", whole[:40000], complete}, begun{"c", whole, complete})...)
	same(t, "relations", readings(r), "proven a prefix-of c / cut-off possible", "proven b prefix-of c")
	if !slices.ContainsFunc(r.Relations[0].Limits, func(s string) bool { return strings.Contains(s, "shorter") }) {
		t.Errorf("limits of a: %q", r.Relations[0].Limits)
	}
	// Both damaged: each is judged against the longest, and a is not said to be
	// a cut-off copy of b.
	r = relateAll(t, start(t, begun{"a", whole[:20000], early}, begun{"b", whole[:40000], early}, begun{"c", whole, complete})...)
	same(t, "relations", readings(r), "proven a prefix-of c / cut-off possible", "proven b prefix-of c / cut-off possible")
}

func TestZerosAtTheEndAreNotCalledAPrefix(t *testing.T) {
	whole := data(1, 40000)
	padded := whole[:20000] + strings.Repeat("\x00", 4576)
	r := relateAll(t, start(t, begun{"a", padded, early}, begun{"b", whole, complete})...)
	same(t, "padded", readings(r), "proven a padded-prefix-of b / cut-off possible")
	if w := r.Relations[0].Evidence[0].What; !strings.Contains(w, "20000") || !strings.Contains(w, "4576 zero") {
		t.Errorf("evidence %q", w)
	}
	// A complete file may end in zeros. The bytes are stated, nothing is read.
	r = relateAll(t, start(t, begun{"a", padded, complete}, begun{"b", whole, complete})...)
	same(t, "complete", readings(r), "proven a padded-prefix-of b")
	// An exact prefix is preferred over one that leaves zeros out.
	r = relateAll(t, start(t, begun{"a", padded, early}, begun{"b", padded + data(2, 100), complete}, begun{"c", whole, complete})...)
	same(t, "exact", readings(r), "proven a prefix-of b / cut-off possible")
	// Fewer zeros than any tool pads with are part of the content.
	r = relateAll(t, start(t, begun{"a", whole[:20000] + "\x00\x00", early}, begun{"b", whole, complete})...)
	same(t, "two zeros", readings(r))
}

func TestShortBlankAndHeaderOnlyFilesSayNothing(t *testing.T) {
	whole := data(1, 40000)
	blank := strings.Repeat("\x00", 30000)
	r := relateAll(t, start(t, begun{"a", whole[:4095], early}, begun{"b", whole, complete}, begun{"c", blank, other}, begun{"d", blank + data(2, 9), other})...)
	same(t, "relations", readings(r))
	inHeader := End{State: EndBroken, Why: "no end-of-image marker", Header: 6000}
	r = relateAll(t, start(t, begun{"a", whole[:8000], inHeader}, begun{"b", whole, complete})...)
	same(t, "header only", readings(r), "proven a prefix-of b")
}

func TestWithoutPictureDataOrACheckMoreBytesAreNeeded(t *testing.T) {
	whole := data(1, 200000)
	zipped := End{State: EndBroken, Why: "no directory at the end of the archive"}
	for n, want := range map[int]string{8192: "", 70000: " / cut-off possible"} {
		r := relateAll(t, start(t, begun{"a", whole[:n], zipped}, begun{"b", whole, complete})...)
		same(t, "zip "+strconv.Itoa(n), readings(r), "proven a prefix-of b"+want)
	}
	for n, want := range map[int]string{8192: "", 70000: " / cut-off possible"} {
		r := relateAll(t, start(t, begun{"a", whole[:n], other}, begun{"b", whole, other})...)
		same(t, "unchecked "+strconv.Itoa(n), readings(r), "proven a prefix-of b"+want)
	}
}

func TestEqualBeginningsAloneRelateNothing(t *testing.T) {
	head := data(1, 70000)
	r := relateAll(t, start(t, begun{"a", head + data(2, 100), early}, begun{"b", head + data(3, 500), complete})...)
	same(t, "relations", readings(r))
}

func TestDamagedCounterpartIsNoted(t *testing.T) {
	whole := data(1, 40000)
	r := relateAll(t, start(t, begun{"a", whole[:20000], early}, begun{"b", whole, early})...)
	same(t, "relations", readings(r), "proven a prefix-of b / cut-off possible")
	if !slices.ContainsFunc(r.Relations[0].Limits, func(s string) bool { return strings.Contains(s, "not complete either") }) {
		t.Errorf("limits %q", r.Relations[0].Limits)
	}
}

func TestCopiesShareOnePrefixRelation(t *testing.T) {
	whole := data(1, 40000)
	r := relateAll(t, start(t, begun{"a", whole[:20000], early}, begun{"b", whole[:20000], early}, begun{"c", whole, complete})...)
	same(t, "relations", readings(r), "proven a prefix-of c / cut-off possible")
	if r.Relations[0].FromCopies == "" {
		t.Error("the group of copies is not named")
	}
}

func TestLengthsAgainstOneBeginningAreBounded(t *testing.T) {
	whole := data(1, 10000)
	var given []begun
	for i := range 1200 {
		given = append(given, begun{"f" + strconv.Itoa(i), whole[:5000+i], early})
	}
	files := start(t, given...)
	asks, skipped := Plan(files)
	longest := 0
	for _, lengths := range asks {
		longest = max(longest, len(lengths))
	}
	if longest != 1000 || skipped != 199 { // the longest has nothing to be part of
		t.Errorf("%d lengths asked, %d skipped", longest, skipped)
	}
}

func TestPrefixRelationsDoNotDependOnOrderOfMaps(t *testing.T) {
	head := data(1, 20000)
	var first []string
	for range 20 {
		r, err := Relate(context.Background(), start(t, begun{"a", head, early}, begun{"b", head + data(2, 9000), complete}, begun{"c", head + data(3, 9000), complete}, begun{"d", head[:8000], early}))
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = readings(r)
		}
		same(t, "again", readings(r), first...)
	}
}

// beginnings makes signatures without content. heads says how many different
// first bytes there are.
func beginnings(n, heads int) []File {
	files := make([]File, n)
	for i := range files {
		name, bytes := strconv.Itoa(i), int64(MinCut+i)
		files[i] = File{ID: name, Path: name, Bytes: bytes, Content: sum(name), Cut: &Cut{Head4: sum("head" + strconv.Itoa(i%heads)), Filled: bytes}}
	}
	return files
}

func BenchmarkPrefixes(b *testing.B) {
	for name, heads := range map[string]func(int) int{
		"own-beginnings": func(n int) int { return n },
		"pairs":          func(n int) int { return n / 2 },
		"groups-of-100":  func(n int) int { return n / 100 },
		"one-beginning":  func(int) int { return 1 },
	} {
		for _, n := range []int{1000, 10000, 100000} {
			b.Run(name+"/"+strconv.Itoa(n), func(b *testing.B) {
				b.ReportAllocs()
				var skipped, asked int
				for b.Loop() {
					files := beginnings(n, heads(n))
					asks, left := Plan(files)
					skipped, asked = left, 0
					for i, lengths := range asks {
						asked += len(lengths)
						files[i].Cut.At = make(map[int64]string, len(lengths))
						for _, l := range lengths {
							// Every length asked leads to the file of that length.
							files[i].Cut.At[l] = files[l-MinCut].Content
						}
					}
					Matched(files)
					if _, err := Relate(context.Background(), files); err != nil {
						b.Fatal(err)
					}
				}
				b.ReportMetric(float64(skipped), "skipped")
				b.ReportMetric(float64(asked), "hashes")
			})
		}
	}
}

func TestAFailedStructuralCheckIsSaidAndNothingIsRead(t *testing.T) {
	whole := data(1, 200000)
	failed := End{State: EndUnchecked, Header: -1, Why: "the structural check did not finish"}
	r := relateAll(t, start(t, begun{"a", whole[:100000], failed}, begun{"b", whole, complete})...)
	same(t, "relations", readings(r), "proven a prefix-of b")
	if !slices.ContainsFunc(r.Relations[0].Limits, func(s string) bool { return strings.Contains(s, "did not finish") }) {
		t.Errorf("limits %q", r.Relations[0].Limits)
	}
}
