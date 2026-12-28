package reason

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

// Decision is what an answer amounts to.
type Decision string

const (
	Selected  Decision = "select"
	Refined   Decision = "refine"
	Generated Decision = "generate"
	Abstain   Decision = "abstain"
)

// Answer is a checked reply. It carries no confidence: a model's opinion of
// its own answer is not evidence.
type Answer struct {
	Decision Decision `json:"decision"`
	Name     string   `json:"name,omitempty"` // a filename stem; empty means no suggestion
	Evidence []string `json:"evidence,omitempty"`
	// Unsure lists words the model spelled differently from the data, such as
	// a corrected recognition error.
	Unsure []string `json:"unsure,omitempty"`
	// Unverified lists words that only the model claims to see in a picture.
	Unverified []string `json:"unverified,omitempty"`
}

// Problem is why an answer was refused. It never quotes the answer.
type Problem string

func (p Problem) Error() string { return "the answer was refused: " + string(p) }

const (
	NotJSON      Problem = "not a complete answer in the agreed form"
	BadDecision  Problem = "a decision this question does not allow"
	BadReference Problem = "it does not follow from the evidence it cites"
	BadName      Problem = "not a plain filename"
	PrivateName  Problem = "private or unsafe text"
	Unsupported  Problem = "words that are not in the evidence"
)

const maxAnswer = 2000

// Check turns a model's raw reply into an Answer, or refuses it. The reply is
// as untrusted as the file, whatever the schema promised.
func (q Request) Check(raw string) (Answer, error) {
	var a struct {
		Choice, Decision, Name, Subject, Detail, Trait, Place *string
		Evidence                                              []string
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(raw)))
	dec.DisallowUnknownFields()
	if len(raw) > maxAnswer || !utf8.ValidString(raw) || dec.Decode(&a) != nil {
		return Answer{}, NotJSON
	}
	if _, err := dec.Token(); err != io.EOF {
		return Answer{}, NotJSON
	}
	if q.look {
		return q.checkLook(lookAnswer{a.Choice, a.Decision, a.Name, a.Subject, a.Trait, a.Place})
	}
	if q.Image {
		if a.Name == nil {
			return Answer{}, NotJSON
		}
		if name := strings.TrimSpace(*a.Name); name != "" {
			return q.accept(Generated, name, []string{imageID})
		}
		return Answer{Decision: Abstain}, nil
	}
	if q.Task == Select {
		if a.Choice == nil {
			return Answer{}, NotJSON
		}
		if *a.Choice == none {
			return Answer{Decision: Abstain}, nil
		}
		for i, id := range q.ids() {
			if id == *a.Choice && i < len(q.Candidates) {
				return Answer{Decision: Selected, Name: q.Candidates[i].Base, Evidence: []string{id}}, nil
			}
		}
		return Answer{}, BadReference
	}
	if q.Task == Summarise {
		if a.Subject == nil {
			return Answer{}, NotJSON
		}
		subject := strings.TrimSpace(*a.Subject)
		if subject == "" {
			return Answer{Decision: Abstain}, nil
		}
		out, err := q.accept(Generated, subject, a.Evidence)
		if err != nil || a.Detail == nil || strings.TrimSpace(*a.Detail) == "" {
			return out, err
		}
		// The detail is a claim of its own. A bad one goes, the subject stays.
		if full, err := q.accept(Generated, subject+" "+strings.TrimSpace(*a.Detail), a.Evidence); err == nil {
			return full, nil
		}
		return out, nil
	}
	if a.Decision == nil {
		return Answer{}, NotJSON
	}
	decision := Decision(*a.Decision)
	switch {
	case decision == Abstain:
		return Answer{Decision: Abstain}, nil
	case decision == Selected && q.Task == Refine:
		return Answer{Decision: Selected, Name: q.Candidates[0].Base, Evidence: []string{"c1"}}, nil
	case decision != Refined && q.Task == Refine, decision != Generated && q.Task == Generate:
		return Answer{}, BadDecision
	case a.Name == nil:
		return Answer{}, NotJSON
	}
	return q.accept(decision, strings.TrimSpace(*a.Name), a.Evidence)
}

// accept applies every rule about names to text a model wrote.
func (q Request) accept(d Decision, name string, cited []string) (Answer, error) {
	if !plain(name) {
		return Answer{}, BadName
	}
	if naming.Private(name) != "" || orders.MatchString(strings.ReplaceAll(name, "-", " ")) {
		return Answer{}, PrivateName
	}
	base := naming.Base(name, 80, false)
	if base == "" || !utils.ValidName(base) || !strings.ContainsFunc(base, unicode.IsLetter) {
		return Answer{}, BadName
	}
	out := Answer{Decision: d, Name: base, Evidence: cited}
	if err := q.support(&out); err != nil {
		return Answer{}, err
	}
	return out, nil
}

// light matches the punctuation of ordinary titles that could be mistaken for
// part of a path: "Meeting: agenda", "job 5543/2895" and "S/L trial".
var light = regexp.MustCompile(`(\p{L}|\d):( |$)|(\d)/(\d)|\b(\p{L})/(\p{L})\b`)

// plain allows what a title may hold: letters, digits, spaces and light
// punctuation. Separators, quotes and shell characters end the check here,
// rather than being cleaned into something that looks harmless.
func plain(name string) bool {
	if name == "" || len(name) > 160 || strings.Contains(name, "..") {
		return false
	}
	name = light.ReplaceAllString(name, "$1$3$5 $4$6")
	for i, r := range name {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), unicode.IsMark(r), r == ' ', strings.ContainsRune("-_,'’()&#", r):
		case r == '.' && (i+1 == len(name) || name[i+1] == ' ' || i > 0 && unicode.IsDigit(rune(name[i-1])) && unicode.IsDigit(rune(name[i+1]))):
		default:
			return false
		}
	}
	return true
}

// support checks that every word of a name was shown to the model, and that
// the cited evidence has something to do with it.
func (q Request) support(a *Answer) error {
	shown, cited := map[string]bool{}, map[string]bool{}
	learn := func(id, text string) {
		for _, w := range naming.KeyWords(text) {
			shown[fold(w)] = true
			if slices.Contains(a.Evidence, id) {
				cited[fold(w)] = true
			}
		}
	}
	ids := q.ids()
	for i, c := range q.Candidates {
		learn(ids[i], c.Base)
	}
	for _, e := range q.Evidence {
		learn(e.ID, e.Text)
	}
	if len(a.Evidence) == 0 || slices.ContainsFunc(a.Evidence, func(id string) bool { return !slices.Contains(ids, id) }) {
		return BadReference
	}
	image := q.Image && slices.Contains(a.Evidence, imageID)
	follows := image
	for _, w := range naming.KeyWords(a.Name) {
		word, changed := nearest(fold(w), shown)
		switch {
		case word == "" && image && !strings.ContainsFunc(w, unicode.IsDigit):
			a.Unverified = append(a.Unverified, w)
		case word == "":
			return Unsupported
		case changed:
			a.Unsure = append(a.Unsure, w)
		}
		follows = follows || word != "" && cited[word]
	}
	if !follows {
		return BadReference
	}
	return nil
}

// fold ignores case, accents and a plural ending.
func fold(w string) string {
	w = strings.Map(func(r rune) rune {
		if unicode.IsMark(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFKD.String(w))
	if len(w) > 3 && !strings.HasSuffix(w, "ss") {
		w = strings.TrimSuffix(w, "s")
	}
	return w
}

// nearest finds a word that was shown, allowing one wrong letter in a longer
// word. Recognition makes such errors. Numbers must be exact.
func nearest(w string, shown map[string]bool) (string, bool) {
	if shown[w] {
		return w, false
	}
	if utf8.RuneCountInString(w) < 6 || strings.ContainsFunc(w, unicode.IsDigit) {
		return "", false
	}
	best := ""
	for s := range shown {
		if !strings.ContainsFunc(s, unicode.IsDigit) && oneEdit(w, s) && (best == "" || s < best) {
			best = s
		}
	}
	return best, best != ""
}

// oneEdit reports that one insertion, deletion or replacement turns a into b.
func oneEdit(a, b string) bool {
	x, y := []rune(a), []rune(b)
	if len(x) > len(y) {
		x, y = y, x
	}
	if len(y)-len(x) > 1 {
		return false
	}
	i := 0
	for i < len(x) && x[i] == y[i] {
		i++
	}
	if len(x) == len(y) {
		return i == len(x) || slices.Equal(x[i+1:], y[i+1:])
	}
	return slices.Equal(x[i:], y[i+1:])
}
