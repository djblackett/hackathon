package engine

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/collect"
)

// Review is the collections of a workspace as a person left them. It may be
// used by several goroutines.
type Review struct {
	w  Workspace
	mu sync.Mutex
	b  *collect.Book
	v  *collect.View
}

// OpenReview reads the collections and the decisions about them.
func (w Workspace) OpenReview() (*Review, error) {
	report, err := w.Collections()
	if err != nil {
		return nil, err
	}
	b, err := w.Book()
	if err != nil {
		return nil, err
	}
	return &Review{w: w, b: b, v: collect.Look(report, b, nil)}, nil
}

// View is the present state. It is replaced and not changed by a decision.
func (r *Review) View() *collect.View {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.v
}

// Progress counts what a person has decided.
type Progress struct {
	Accepted int `json:"accepted"`
	Rejected int `json:"rejected"`
	Left     int `json:"left"` // open on purpose
	Reviewed int `json:"reviewed"`
	Open     int `json:"open"`
	Stale    int `json:"stale"` // decisions that no longer count
}

func isOpen(i *collect.Item) bool {
	return i.State == collect.Undecided && !i.Reviewed && i.Into == ""
}

func (r *Review) Progress() Progress {
	v := r.View()
	p := Progress{Stale: len(v.Stale)}
	for _, i := range v.Items {
		switch i.State {
		case collect.Accepted:
			p.Accepted++
		case collect.Rejected:
			p.Rejected++
		case collect.Left:
			p.Left++
		}
		if i.Reviewed {
			p.Reviewed++
		}
		if isOpen(i) {
			p.Open++
		}
	}
	return p
}

// CollectionQuery chooses collections. The zero value means all.
type CollectionQuery struct {
	Kinds    []collect.Kind `json:"kinds,omitempty"`
	Strength string         `json:"strength,omitempty"` // proven, likely or possible
	State    string         `json:"state,omitempty"`    // open, accepted, rejected, left or reviewed
	Doubtful bool           `json:"doubtful,omitempty"` // with a contradiction or an undecided member
	Text     string         `json:"text,omitempty"`     // in the name or id
	// Anywhere looks for the text in paths and proposed names of members too.
	Anywhere bool `json:"anywhere,omitempty"`
	// Overlapping collections have members that are in others as well.
	Overlapping bool  `json:"overlapping,omitempty"`
	Named       *bool `json:"named,omitempty"` // with a title
	Sort        Sort  `json:"sort,omitempty"`  // name or files; otherwise the order of the report
	Descending  bool  `json:"descending,omitempty"`
}

var (
	strengths = []string{"proven", "likely", "possible"}
	states    = []string{"open", "accepted", "rejected", "left", "reviewed"}
)

func doubtful(i *collect.Item) bool {
	return len(i.Conflicts) > 0 || slices.ContainsFunc(i.Members, func(m collect.Member) bool { return m.Undecided || len(m.Against) > 0 })
}

// Items lists collections in the order of the report.
func (r *Review) Items(q CollectionQuery) ([]*collect.Item, error) {
	for _, k := range q.Kinds {
		if k != collect.Manual && !slices.Contains(collect.Kinds, k) {
			return nil, SettingError{"kind", fmt.Sprintf("can be manual, %s, not %q", strings.ReplaceAll(strings.Trim(fmt.Sprint(collect.Kinds), "[]"), " ", ", "), k)}
		}
	}
	if q.Strength != "" && !slices.Contains(strengths, q.Strength) {
		return nil, SettingError{"strength", fmt.Sprintf("can be proven, likely or possible, not %q", q.Strength)}
	}
	if q.State != "" && !slices.Contains(states, q.State) {
		return nil, SettingError{"state", fmt.Sprintf("can be open, accepted, rejected, left or reviewed, not %q", q.State)}
	}
	order, ok := map[Sort]func(a, b *collect.Item) int{
		"": nil, ByFiles: func(a, b *collect.Item) int { return a.Files - b.Files },
		ByName: func(a, b *collect.Item) int {
			if a.Neutral != b.Neutral { // an id is no name, so it comes last
				return strings.Compare(fmt.Sprint(a.Neutral), fmt.Sprint(b.Neutral))
			}
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		},
	}[q.Sort]
	if !ok {
		return nil, SettingError{"sort", "can be name or files"}
	}
	text, inside := strings.ToLower(q.Text), wanted(q.Text)
	v := r.View()
	member := func(m collect.Member) bool {
		f := v.File(m.File)
		return f != nil && (strings.Contains(wanted(f.Path), inside) || strings.Contains(strings.ToLower(f.Filename), inside))
	}
	var out []*collect.Item
	for _, i := range v.Items {
		switch {
		case len(q.Kinds) > 0 && !slices.Contains(q.Kinds, i.Kind),
			q.Strength != "" && string(i.Strength) != q.Strength,
			q.State == "open" && !isOpen(i),
			q.State == "reviewed" && !i.Reviewed,
			q.State != "" && q.State != "open" && q.State != "reviewed" && string(i.State) != q.State,
			q.Doubtful && !doubtful(i),
			q.Overlapping && !slices.ContainsFunc(i.Members, func(m collect.Member) bool { return m.Also > 0 }),
			!agrees(q.Named, !i.Neutral),
			text != "" && !strings.Contains(strings.ToLower(i.Name+"\n"+i.ID), text) && !(q.Anywhere && slices.ContainsFunc(i.Members, member)):
			continue
		}
		out = append(out, i)
	}
	sorted(out, order, q.Descending)
	return out, nil
}

// Do is what a person can say about a collection.
type Do string

const (
	DoAccept   Do = "accept"   // the files belong together as stated
	DoReject   Do = "reject"   // they do not
	DoLeave    Do = "leave"    // open on purpose
	DoReviewed Do = "reviewed" // looked at, without a decision
	DoRename   Do = "rename"   // of the collection and its folder in a plan; no file
	DoRemove   Do = "remove"   // take members out of the collection; no file is removed
	DoSplit    Do = "split"
	DoPrefer   Do = "prefer" // the member to open first; the others are kept
)

// Change is one decision. It changes decisions.json and nothing else: no file
// is named, moved or deleted because of it.
type Change struct {
	Do      Do       `json:"do"`
	Members []string `json:"members,omitempty"` // file ids, for remove, split and prefer
	Name    string   `json:"name,omitempty"`    // for rename and split
}

func (c Change) edit() (func(*collect.Item, *collect.Decision) error, error) {
	switch c.Do {
	case DoAccept:
		return collect.Decide(collect.Accepted), nil
	case DoReject:
		return collect.Decide(collect.Rejected), nil
	case DoLeave:
		return collect.Decide(collect.Left), nil
	case DoReviewed:
		return func(_ *collect.Item, d *collect.Decision) error { d.Reviewed = true; return nil }, nil
	case DoRename:
		return collect.Rename(c.Name), nil
	case DoRemove:
		return collect.Remove(c.Members), nil
	case DoSplit:
		return collect.Split(c.Members, c.Name), nil
	case DoPrefer:
		if len(c.Members) != 1 {
			return nil, SettingError{"members", "must name one file to prefer"}
		}
		return collect.Prefer(c.Members[0]), nil
	}
	return nil, SettingError{"do", fmt.Sprintf("knows no %q", c.Do)}
}

// now is replaced in tests.
var now = time.Now

func stamp() string { return now().UTC().Format(time.RFC3339) }

// change reads the decisions again, because another window or program may have
// added some, changes them, and keeps all or nothing.
func (r *Review) change(do func(v *collect.View, b *collect.Book) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	release, err := r.w.patiently(decisionsLock)
	if err != nil {
		return err
	}
	defer release()
	b, err := r.w.Book()
	if err != nil {
		return err
	}
	if err := do(collect.Look(r.v.Report, b, nil), b); err != nil {
		return err
	}
	if err := r.w.Keep(b); err != nil {
		return err
	}
	r.b, r.v = b, collect.Look(r.v.Report, b, nil)
	return nil
}

// Decide records one decision about each of the collections, or about none if
// one of them is refused. Dropped lists those whose earlier decision was about
// other files or relations and was forgotten.
func (r *Review) Decide(ids []string, c Change) (dropped []string, err error) {
	if len(ids) == 0 {
		return nil, SettingError{"collections", "are needed"}
	}
	edit, err := c.edit()
	if err != nil {
		return nil, err
	}
	err = r.change(func(v *collect.View, b *collect.Book) error {
		for _, id := range ids {
			x, err := v.Find(id)
			if err != nil {
				return err
			}
			old, err := v.Edit(b, x.ID, stamp(), edit)
			if err != nil {
				return err
			}
			if old {
				dropped = append(dropped, x.ID)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return dropped, nil
}

// Merge puts collections together and returns the id of the new one.
func (r *Review) Merge(ids []string, name string) (id string, err error) {
	err = r.change(func(v *collect.View, b *collect.Book) error {
		id, err = v.Merge(b, ids, name, stamp())
		return err
	})
	return id, err
}

// Reset forgets decisions, also those about collections that are gone.
func (r *Review) Reset(ids []string) error {
	if len(ids) == 0 {
		return SettingError{"collections", "are needed"}
	}
	return r.change(func(v *collect.View, b *collect.Book) error {
		for _, id := range ids {
			// A decision about something that is not found any more has its full id.
			if x, err := v.Find(id); err == nil {
				id = x.ID
			}
			if !b.Reset(id) {
				return fmt.Errorf("there is no decision about %q", id)
			}
		}
		return nil
	})
}
