package engine

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/collect"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// Orders of groups and of the care that a name needs. Words with a rank are
// ordered by that rank and never by their letters.
const (
	ByFirm     Sort = "strength"  // of the relation: proven, likely, possible
	ByKind     Sort = "kind"      // reasons, in the order of collect.Kinds
	ByDoubt    Sort = "doubts"    // groups with a contradiction or an undecided member
	ByDecision Sort = "decision"  // open, looked at, left open, rejected, accepted
	ByStated   Sort = "order"     // of versions: none, partial, complete
	ByConflict Sort = "conflicts" // how many contradictions
	ByTotal    Sort = "total"     // size of all copies
	ByExtra    Sort = "extra"     // size of all copies but one
	ByNamed    Sort = "named"     // copies with a name of their own
	ByCare     Sort = "review"    // none, confirm, check
)

var cares = []app.Care{app.CareNone, app.CareConfirm, app.CareCheck}

// firm ranks a strength, the strongest highest. It is no measure of how useful a
// group is.
func firm(s relate.Strength) int {
	if i := slices.Index(firmness, s); i >= 0 {
		return len(firmness) - i
	}
	return 0
}

// standing is the place of one group in a sorted list. Only number and text turn round with the
// direction. Among equals the larger group comes first, then those with a title,
// then the title and the id, so that pages never depend on chance.
type standing[T any] struct {
	of       T
	number   int64
	text     string
	nameless bool // has no answer to this column, and comes last either way
	files    int
	untitled bool
	title    string
	id       string
}

func stand[T any](all []T, down bool, of func(T) standing[T]) []T {
	list := make([]standing[T], len(all))
	for i, x := range all {
		list[i] = of(x)
		list[i].of = x
	}
	last := func(a, b bool) int {
		switch {
		case a == b:
			return 0
		case a:
			return 1
		}
		return -1
	}
	slices.SortFunc(list, func(a, b standing[T]) int {
		by := cmp.Or(cmp.Compare(a.number, b.number), strings.Compare(a.text, b.text))
		if down {
			by = -by
		}
		return cmp.Or(last(a.nameless, b.nameless), by, cmp.Compare(b.files, a.files), last(a.untitled, b.untitled), strings.Compare(a.title, b.title), strings.Compare(a.id, b.id))
	})
	out := make([]T, len(list))
	for i := range list {
		out[i] = list[i].of
	}
	return out
}

// wrongSort names the orders that a list knows.
func wrongSort[V any](s Sort, known map[Sort]V) error {
	var names []string
	for _, k := range slices.Sorted(maps.Keys(known)) {
		names = append(names, string(k))
	}
	return SettingError{"sort", fmt.Sprintf("can be %s, not %q", strings.Join(names, ", "), s)}
}

func bit(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// shared returns the words that the proposed names of all these files begin
// with, or nothing. It tells groups without a title apart and is no title: nobody
// stated it. Names that came from other files don't count.
func (c *Catalog) shared(files []string) string {
	var words []string
	for n, id := range files {
		i, ok := c.at[id]
		if !ok || c.rows[i].Proposed == "" || c.rows[i].Borrowed {
			return ""
		}
		name := c.rows[i].Proposed
		if dot := strings.LastIndexByte(name, '.'); dot > 0 {
			name = name[:dot]
		}
		own := strings.Split(name, "-")
		if n == 0 {
			words = own
			continue
		}
		same := 0
		for same < min(len(words), len(own)) && words[same] == own[same] {
			same++
		}
		words = words[:same]
		if len(words) < 2 {
			return ""
		}
	}
	for len(words) > 0 && slices.Contains([]string{"version", "revision", "rev", "v", "draft"}, words[len(words)-1]) {
		words = words[:len(words)-1] // what follows it differs, so it says nothing
	}
	if len(files) < 2 || len(words) < 2 {
		return ""
	}
	return strings.Join(words[:min(len(words), mostWords)], "-")
}

const mostWords = 8 // of a label

func membersOf(i *collect.Item) []string {
	ids := make([]string, len(i.Members))
	for n, m := range i.Members {
		ids[n] = m.File
	}
	return ids
}

// collectionOrders are the columns of a list of collections.
var collectionOrders = map[Sort]func(*collect.Item, *standing[*collect.Item]){
	ByName: func(i *collect.Item, s *standing[*collect.Item]) {
		s.text, s.nameless = strings.ToLower(s.title), s.untitled
	},
	ByFiles: func(i *collect.Item, s *standing[*collect.Item]) { s.number = int64(i.Files) },
	ByFirm:  func(i *collect.Item, s *standing[*collect.Item]) { s.number = int64(firm(i.Strength)) },
	ByKind: func(i *collect.Item, s *standing[*collect.Item]) {
		s.number = int64(slices.Index(collect.Kinds, i.Kind))
	},
	ByDoubt: func(i *collect.Item, s *standing[*collect.Item]) { s.number = bit(doubtful(i)) },
	ByDecision: func(i *collect.Item, s *standing[*collect.Item]) {
		s.number = int64(slices.Index([]collect.State{collect.Left, collect.Rejected, collect.Accepted}, i.State)) + 2
		if i.State == collect.Undecided {
			s.number = bit(!isOpen(i))
		}
	},
}

// tells is what tells a collection apart in a list: its title, or the path of
// the file to open first.
func tells(v *collect.View, i *collect.Item) (title string, untitled bool) {
	if !i.Neutral {
		return strings.ToLower(i.Name), false
	}
	if f := v.File(cmp.Or(i.Prefer, i.Collection.Look)); f != nil {
		return strings.ToLower(f.Path), true
	}
	return "", true
}
