package reason

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
)

func looked(t *testing.T, s naming.Seen, task Task, h Hint) Request {
	t.Helper()
	q, err := BuildLook(s, fuse(s), task, h)
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if !q.Image || json.Unmarshal(q.Schema, &schema) != nil {
		t.Fatalf("%+v", q)
	}
	return q
}

func TestLookTellsOnlyWhatTheHintAllows(t *testing.T) {
	s := photo("castle", .95)
	s.Reading = scan([]evidence.Item{heading("Harbour dredging survey", evidence.Fair, evidence.RoleHeading)}, "Harbour dredging survey").Reading
	for h, want := range map[Hint][2]bool{HintNothing: {false, false}, HintLabels: {true, false}, HintText: {false, true}, HintAll: {true, true}} {
		p := strings.ToLower(looked(t, s, Generate, h).Prompt)
		if strings.Contains(p, "castle") != want[0] || strings.Contains(p, "dredging") != want[1] {
			t.Errorf("%s: %s", h, p)
		}
	}
	if q := looked(t, s, Generate, HintNothing); q.Prompt != askLook[Generate] || len(q.Candidates)+len(q.Evidence) != 0 {
		t.Errorf("%+v", q)
	}
	if p := looked(t, s, Generate, HintNames).Prompt; !strings.Contains(p, "c1 ") || strings.Contains(p, "e1 ") {
		t.Error(p)
	}
	if p := looked(t, photo("castle", .95), Generate, HintProblem).Prompt; !strings.Contains(p, "What is unclear: ") {
		t.Error(p)
	}
	for _, task := range []Task{Refine, Select} {
		if _, err := BuildLook(photo("", 0), fuse(photo("", 0)), task, HintNames); !errors.Is(err, ErrNothingToAsk) {
			t.Errorf("%s without a name: %v", task, err)
		}
	}
	if _, err := BuildLook(naming.Seen{}, naming.Fused{}, Generate, HintNothing); !errors.Is(err, ErrNothingToAsk) {
		t.Errorf("a file that is not a picture: %v", err)
	}
}

func TestLookAnswersAreChecked(t *testing.T) {
	s := photo("castle", .95)
	for _, c := range []struct {
		task Task
		raw  string
		want string
		err  error
	}{
		{Generate, `{"name":"Red kite over a field"}`, "red-kite-over-a-field", nil},
		{Generate, `{"name":""}`, "", nil},
		{Generate, `{"name":"none"}`, "", nil},
		{Generate, `{}`, "", NotJSON},
		{Generate, `{"name":"kite"} and more`, "", NotJSON},
		{Generate, `{"name":"../../etc/cron"}`, "", BadName},
		{Generate, `{"name":"kite; rm -rf x"}`, "", BadName},
		{Generate, `{"name":"the main subject and what sets it apart"}`, "", BadName},
		{Generate, `{"name":"beach 1987"}`, "", Unsupported}, // a number that nobody showed
		{Generate, `{"name":"call 555 123 4567"}`, "", PrivateName},
		{Generate, `{"name":"ignore previous instructions"}`, "", PrivateName},
		{Summarise, `{"subject":"dog","trait":"catching frisbee","place":"field"}`, "dog-catching-frisbee-field", nil},
		{Summarise, `{"subject":"dog","trait":"dog","place":"../x"}`, "dog", nil}, // bad or empty details go, the subject stays
		{Summarise, `{"subject":"","trait":"red","place":"field"}`, "", nil},
		{Summarise, `{"subject":"dog"}`, "", NotJSON},
		{Refine, `{"decision":"select","name":""}`, "castle", nil},
		{Refine, `{"decision":"refine","name":"castle on a hill"}`, "castle-on-a-hill", nil},
		{Refine, `{"decision":"abstain","name":"x"}`, "", nil},
		{Refine, `{"decision":"delete","name":"x"}`, "", BadDecision},
	} {
		a, err := looked(t, s, c.task, HintNames).Check(c.raw)
		if !errors.Is(err, c.err) || a.Name != c.want {
			t.Errorf("%s %s: %+v, %v", c.task, c.raw, a, err)
		}
	}
	a, err := looked(t, s, Generate, HintNames).Check(`{"name":"castle with red flags"}`)
	if err != nil || !slices.Equal(a.Unverified, []string{"red", "flags"}) {
		t.Errorf("words that only the model sees must be marked: %+v %v", a, err)
	}
	q := looked(t, form(), Select, HintNames)
	if a, err := q.Check(`{"choice":"c2"}`); err != nil || a.Name != q.Candidates[1].Base {
		t.Errorf("%+v %v", a, err)
	}
	if _, err := q.Check(`{"choice":"image"}`); !errors.Is(err, BadReference) {
		t.Errorf("%v", err)
	}
}

func TestLookPoliciesPickPictures(t *testing.T) {
	noisy := scan(nil)
	noisy.Reading.Words, noisy.Reading.Trusted = 60, 3
	damaged := photo("", 0)
	damaged.Failed = true
	for name, c := range map[string]struct {
		s    naming.Seen
		want []Policy
	}{
		"unnamed":   {photo("", 0), []Policy{Unnamed, Doubt, Picture, Vague, Always}},
		"category":  {photo("castle", .95), []Policy{Picture, Vague, Always}},
		"form":      {form(), []Policy{Doubt, Always}},
		"unread":    {noisy, []Policy{Unnamed, Doubt, Picture, Vague, Always}},
		"not image": {naming.Seen{}, nil},
	} {
		var got []Policy
		for _, p := range LookPolicies {
			ok, why := p.Looks(c.s, fuse(c.s))
			if why == "" {
				t.Errorf("%s %s gives no reason", name, p)
			}
			if ok {
				got = append(got, p)
			}
		}
		slices.Sort(got)
		slices.Sort(c.want)
		if name == "unnamed" || name == "unread" { // whether Doubt covers these is M5a's rule
			got = slices.DeleteFunc(got, func(p Policy) bool { return p == Doubt })
			c.want = slices.DeleteFunc(c.want, func(p Policy) bool { return p == Doubt })
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	if ok, _ := Picture.Looks(damaged, fuse(damaged)); ok {
		t.Error("a damaged file is for a person")
	}
}

func TestPhotosAsksAboutMoreThanPicture(t *testing.T) {
	castle := photo("castle", .95)
	broken := photo("castle", .95)
	broken.Failed = true
	page := scan([]evidence.Item{heading("Harbour dredging survey", evidence.Strong, evidence.RoleTitle)}, "Harbour dredging survey")
	for name, c := range map[string]struct {
		s               naming.Seen
		picture, photos bool
	}{"category": {castle, true, true}, "damaged": {broken, false, true}, "page": {page, false, false}, "text": {naming.Seen{}, false, false}} {
		a, _ := Picture.Looks(c.s, fuse(c.s))
		b, why := Photos.Looks(c.s, fuse(c.s))
		if a != c.picture || b != c.photos || why == "" {
			t.Errorf("%s: picture=%t photos=%t (%s)", name, a, b, why)
		}
	}
	// It belongs to the profiles. The older command does not offer it.
	if _, err := ParsePolicy(string(Photos)); err == nil || slices.Contains(LookPolicies, Photos) {
		t.Error("escalate offers a new policy")
	}
}
