package collect

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/borrow"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
)

const (
	nameBytes  = 60 // of a folder
	otherNames = 3
)

// Title is a title with the independent sources that state it.
type Title struct {
	Name    string `json:"name"`
	Sources int    `json:"sources"`
	Why     string `json:"why,omitempty"` // it was not chosen
}

var (
	// standardText names texts that unrelated projects share word by word.
	standardText = regexp.MustCompile(`(?i)\b(?:mit|bsd|isc|apache|mozilla|eclipse|gnu|lesser|affero|general public|creative commons|cc[- ](?:by|zero)|boost software|zlib|unlicense)\b.*\b(?:licen[cs]e|public domain|legal code|deed)\b|^(?:(?:the|software|open source|end user) )*licen[cs]e(?: agreement| terms)?$|contributor covenant|^our pledge$|\bcode of conduct\b|developer certificate of origin|^copyright\b|^terms (?:of|and) (?:use|service|conditions)|^privacy (?:policy|notice)|redistribution .*source.* binary forms|following (?:conditions are met|disclaimer)|permission is hereby granted|the software is provided|deal in the software|in the software without restriction|associated documentation files|substantial portions of the software|whom the software is furnished|redistributions? .*source|source and binary forms`)

	// heading names a part or a kind of many documents, and no subject.
	heading = regexp.MustCompile(`(?i)^(?:(?:a|an|the|our|some) )?(?:(?:simple|basic|quick|short|first|further|more|other) )*(?:(?:examples?|usage|installation|introduction|overview|getting started|quick ?start|release notes|change ?log|what'?s new|table of contents|contents|frequently asked questions|see also|special thanks|acknowledge?ments|references|requirements|prerequisites|command line options|purchase order|delivery (?:note|confirmation)|packing slip|order confirmation|credit note|statement of account|quotation|example \S+)(?: (?:to|of|for|and usage|and setup|guide))?)[:.]?$`)

	firm     = regexp.MustCompile(`(?i)\b(?:ltd|inc|llc|llp|gmbh|plc|limited|corp|corporation|company|sarl|pty|foundation|bank|clinic|hospital)\b`)
	person   = regexp.MustCompile(`\b(?:Mr|Mrs|Ms|Miss|Mx|Dr|Prof|Sir|Madame|Herr|Frau)\b\.?|\b\pL+['’]s\b|(?i:\b(?:by|dear|prepared for|attn|re)) \p{Lu}`)
	personal = regexp.MustCompile(`(?i)\b(?:cv|curriculum vitae|r[eé]sum[eé]|pay ?slip|salary|invoice|receipt|statement|diagnos[ie]s|patient|medical|birth|passport|testament|last will|letter|certificate|application|contract|agreement|tax return)\b`)
)

// identifying is a list of rules. It cannot recognise every name.
func identifying(text string) string {
	switch {
	case naming.Private(text) != "":
		return "it holds a number that may be private"
	case firm.MatchString(text):
		return "it seems to name an organisation"
	case person.MatchString(text):
		return "it seems to name a person"
	case personal.MatchString(text):
		return "papers of this kind are often about a person"
	}
	return ""
}

// said is a title that one content gives for itself.
type said struct {
	name   string
	key    string // to compare it with others
	inText bool   // the content itself shows it, not only a stored detail
	unfit  string // why it must not name a collection
}

// says returns the title of a content. Labels and descriptions of the picture
// models, file names and borrowed names never count.
func (b *builder) says(c int) (out said, ok bool) {
	for _, i := range b.contents[c] {
		if b.files[i].Table {
			continue // the first row names columns
		}
		for _, n := range b.files[i].Names {
			if n.Basis != "file" || n.Disputed || n.Confidence == naming.Low || n.Level < naming.Descriptive {
				continue
			}
			for _, p := range n.Parts {
				if p.Is != "title" || naming.Bare(p.Text) || naming.IsGenericTitle(p.Text) || heading.MatchString(strings.TrimSpace(p.Text)) {
					continue
				}
				text := p.Text
				if !b.opt.Identifying {
					text = borrow.Plain(text)
				}
				// What is left of a coloured symbol cannot be seen.
				base := strings.Trim(strings.ReplaceAll(naming.Base(text, nameBytes, b.opt.ASCII), "\ufe0f", ""), "-")
				if words := naming.KeyWords(base); len(words) < 2 {
					continue
				}
				out = said{name: base, key: strings.Join(naming.KeyWords(text), " "), inText: n.InText || p.Channel == evidence.ChannelContent}
				if !b.opt.Identifying {
					out.unfit = identifying(p.Text)
					if b.guarded(c) {
						out.unfit = "sensitive details were found in the file"
					}
				}
				return out, true
			}
		}
	}
	return out, false
}

func (b *builder) guarded(c int) bool {
	return slices.ContainsFunc(b.contents[c], func(i int) bool { return b.files[i].Guarded })
}

// standard reports that most of these files are a text such as a licence.
func (b *builder) standard(cs []int) bool {
	n := 0
	for _, c := range cs {
		if slices.ContainsFunc(b.first(c).Names, func(n borrow.Name) bool {
			return slices.ContainsFunc(n.Parts, func(p naming.Part) bool {
				return (p.Is == "title" || p.Is == "description") && standardText.MatchString(p.Text)
			})
		}) {
			n++
		}
	}
	return 2*n > len(cs)
}

// name chooses a title, or leaves the id. A collection that describes one
// content takes the title of that content. Any other needs a title that two
// independent members state, and more of them than any other title.
func (b *builder) name(x *Collection) {
	x.Name, x.Neutral = x.ID, true
	if rules[x.Kind].single {
		c := x.contents[0]
		t, ok := b.says(c)
		if x.Kind == Text { // the words are the same, so any member can tell
			for _, d := range x.contents[1:min(len(x.contents), 32)] {
				if ok && t.inText {
					break
				}
				t, ok = b.says(d)
			}
		}
		switch {
		case !ok:
			x.NameWhy = "the file that it is about has no well supported title of its own"
		case t.unfit != "":
			x.NameWhy = "its title is left out, because " + t.unfit
		case !t.inText:
			x.NameWhy = "the title is only stored beside the content, where it is often wrong"
			x.OtherName = []Title{{Name: t.name, Sources: 1, Why: "only stored, and not in the text"}}
		default:
			x.Name, x.Neutral, x.NameWhy = t.name, false, "the title in the text of the file that it is about; one source"
		}
		return
	}
	type tally struct {
		Title
		order int
	}
	by, units, unfit := map[string]*tally{}, map[int]bool{}, ""
	var stored []Title // a program may have put the same one into every file
	for _, c := range x.contents {
		if units[b.unit[c]] {
			continue // the same words or picture say the same again
		}
		t, ok := b.says(c)
		if !ok {
			continue
		}
		units[b.unit[c]] = true
		if !t.inText {
			stored = append(stored, Title{Name: t.name, Sources: 1, Why: "only stored, and not in the text"})
			continue
		}
		if t.unfit != "" {
			unfit = t.unfit
			continue
		}
		if by[t.key] == nil {
			by[t.key] = &tally{Title: Title{Name: t.name}, order: len(by)}
		}
		by[t.key].Sources++
	}
	var all []*tally
	for _, t := range by {
		all = append(all, t)
	}
	slices.SortFunc(all, func(a, b *tally) int { return cmp.Or(cmp.Compare(b.Sources, a.Sources), cmp.Compare(a.order, b.order)) })
	why := ""
	switch {
	case len(all) == 0 && unfit != "":
		x.NameWhy = "titles are left out, because " + unfit
	case len(all) == 0:
		x.NameWhy = "no member has a well supported title of its own"
	case all[0].Sources < 2:
		x.NameWhy, why = "no two independent members state the same title", "one member only"
	case len(all) > 1 && all[1].Sources == all[0].Sources:
		x.NameWhy, why = "two titles have equal support", "another has equal support"
	case 2*all[0].Sources <= len(units):
		x.NameWhy, why = "no title is stated by most members that have one", "stated by a minority"
	default:
		x.Name, x.Neutral, x.NameWhy = all[0].Name, false, fmt.Sprintf("the title that %d of %d independent members with a title state", all[0].Sources, len(units))
		all, why = all[1:], "stated by fewer members"
	}
	for _, t := range all[:min(len(all), otherNames)] {
		t.Why = why
		x.OtherName = append(x.OtherName, t.Title)
	}
	if len(x.OtherName) == 0 && len(stored) > 0 {
		x.OtherName = stored[:1]
	}
}

// distinct takes titles away that collections of one kind share although they
// are about different documents. Such a title is a heading or a mistake that
// was made alike in each of them, and would suggest that they belong together.
func (b *builder) distinct() {
	about := map[string]map[string]bool{}
	key := func(x *Collection) string { return string(x.Kind) + " " + x.Name }
	for _, x := range b.all {
		if !x.Neutral {
			if about[key(x)] == nil {
				about[key(x)] = map[string]bool{}
			}
			about[key(x)][b.source(x.contents[0])] = true
		}
	}
	for _, x := range b.all {
		if n := len(about[key(x)]); !x.Neutral && n > 1 {
			why := fmt.Sprintf("%d collections of this kind would get this title", n)
			x.OtherName = append([]Title{{Name: x.Name, Sources: 1, Why: why}}, x.OtherName...)
			x.Name, x.Neutral, x.NameWhy = x.ID, true, "its title does not tell it from others: "+why
		}
	}
}
