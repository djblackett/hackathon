package naming

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// mentions stands in for the vocabulary, which package vision owns.
func mentions(text string) (out []evidence.Inference) {
	for label, kind := range map[string]string{"printer": evidence.InferObject, "dog": evidence.InferObject, "castle": evidence.InferScene, "library": evidence.InferScene, "chart": evidence.InferCategory} {
		if strings.Contains(strings.ToLower(text), label) {
			out = append(out, evidence.Inference{Kind: kind, Label: label})
		}
	}
	return out
}

func shows(certainty float64, description string, found ...evidence.Inference) *evidence.Visual {
	return &evidence.Visual{Producer: "vision:test", Outcome: evidence.ReadText, Description: description, Certainty: certainty, Inferences: found, Model: "test"}
}

func thing(label string, score float64) evidence.Inference {
	i := evidence.Inference{Kind: evidence.InferObject, Label: label, Score: score}
	if label == "printer" {
		i.Basis = []string{"is electronics"}
	}
	return i
}
func place(label string, score float64) evidence.Inference {
	return evidence.Inference{Kind: evidence.InferScene, Label: label, Score: score}
}
func kind(label string, score float64) evidence.Inference {
	return evidence.Inference{Kind: evidence.InferCategory, Label: label, Score: score}
}

func onPage(role evidence.Role, text string, strength evidence.Strength, merit float64) evidence.Item {
	return evidence.Item{Fact: evidence.Fact{Producer: "ocr:test", Role: role, Origin: evidence.OriginInferred, Text: text, Reliability: 1}, Channel: evidence.ChannelRecognised, Strength: strength, Merit: merit, Method: "ocr-1"}
}

func read(trusted int, items ...evidence.Item) *evidence.Reading {
	return &evidence.Reading{Outcome: evidence.ReadText, Words: trusted, Trusted: trusted, Layout: append([]evidence.Item{}, items...)}
}

func stored(text string) evidence.Fact {
	return evidence.Fact{Producer: "image:xmp:title", Role: evidence.RoleTitle, Origin: evidence.OriginEmbedded, Text: text, Reliability: 1}
}

func pictureOf(v *evidence.Visual, r *evidence.Reading, facts ...evidence.Fact) Seen {
	return Seen{Input: Input{Format: "jpeg", Facts: facts}, Visual: v, Reading: r, Picture: true}
}

func TestFuse(t *testing.T) {
	const strong, fair, weak = evidence.Strong, evidence.Fair, evidence.Weak
	model := onPage(evidence.RoleIdentifier, "Brother HL-2270DW", fair, 1)
	for _, c := range []struct {
		name       string
		seen       Seen
		goal       Goal
		want       string
		level      Level
		confidence string
	}{
		{"nothing", pictureOf(nil, nil), "", "", Unnamed, ""},
		{"one label", pictureOf(shows(.95, "castle", place("castle", .95)), nil), "", "castle", Category, Medium},
		{"one label is not enough for this goal", pictureOf(shows(.95, "castle", place("castle", .95)), nil), GoalDescriptive, "", Unnamed, ""},
		{"a thing in a place", pictureOf(shows(.9, "clock museum", thing("clock", .92), place("museum", .9)), nil), "", "clock-museum", Descriptive, Medium},
		{"a model printed on a thing", pictureOf(shows(.92, "printer", thing("printer", .92)), read(2, model)), "", "brother-hl-2270dw-printer", Specific, Medium},
		{"a model on something unknown", pictureOf(nil, read(2, model)), "", "brother-hl-2270dw", Specific, Medium},
		{"a sign in a scene stays out", pictureOf(shows(.92, "castle", place("castle", .92)), read(3, onPage(evidence.RoleTitle, "Tickets This Way", fair, 1.6))), "", "castle", Category, Medium},
		{"words name a chart", pictureOf(shows(.9, "chart", kind("chart", .9)), read(30, onPage(evidence.RoleTitle, "Harbour Tonnage by Year", strong, 3))), "", "harbour-tonnage-by-year-chart", Specific, Medium},
		{"a stated title says its own kind", pictureOf(shows(.9, "chart", kind("chart", .9)), read(30, onPage(evidence.RoleTitle, "Harbour Tonnage Report", strong, 3))), "", "harbour-tonnage-report", Specific, Medium},
		{"issuer, kind and date", pictureOf(nil, read(60, onPage(evidence.RoleEntity, "Seaview Hardware Ltd", strong, 1), onPage(evidence.RoleLabel, "receipt", strong, 1), onPage(evidence.RoleDate, "2019-07-10", fair, 1))), "", "seaview-hardware-ltd-receipt-2019-07-10", Specific, Medium},
		{"picture confirms the stored title", pictureOf(shows(.9, "dog", thing("dog", .9)), nil, stored("Grandpa's old dog")), "", "grandpa-s-old-dog", Specific, High},
		{"picture disputes the stored title", pictureOf(shows(.95, "dog", thing("dog", .95)), nil, stored("Printer with paper")), "", "printer-with-paper", Specific, Low},
		{"weak text is marked", pictureOf(nil, read(4, onPage(evidence.RoleHeading, "Orchard Irrigation Plan", weak, 0))), "", "orchard-irrigation-plan", Descriptive, Low},
	} {
		r := Fuse(c.seen, FuseOptions{Goal: c.goal, Mentions: mentions})
		confidence := ""
		if r.Suggested != "" {
			confidence = r.Names[0].Confidence
		}
		if r.Suggested != c.want || r.Level != c.level || confidence != c.confidence {
			t.Errorf("%s: %q level %d %s, want %q level %d %s\n%+v", c.name, r.Suggested, r.Level, confidence, c.want, c.level, c.confidence, r.Names)
		}
		if (r.Suggested == "") != (r.Abstain != "") {
			t.Errorf("%s: abstention is not explained", c.name)
		}
	}
}

func TestEveryPartOfANameHasItsOwnEvidence(t *testing.T) {
	s := pictureOf(shows(.92, "printer office", thing("printer", .92), place("office", .92)), read(3, onPage(evidence.RoleIdentifier, "Zortrax M200", evidence.Fair, 1), onPage(evidence.RoleTitle, "Zortrax M200", evidence.Fair, 2)), stored("Workshop delivery"))
	for _, n := range Fuse(s, FuseOptions{Mentions: mentions}).Names {
		words := map[string]bool{}
		for _, p := range n.Parts {
			for w := range strings.SplitSeq(Base(p.Text, 80, false), "-") {
				words[w] = true
			}
			if p.Channel == "" || p.Is == "" {
				t.Errorf("%s: part without a source: %+v", n.Base, p)
			}
		}
		for w := range strings.SplitSeq(n.Base, "-") {
			if !words[w] {
				t.Errorf("%s: nothing supports %q", n.Base, w)
			}
		}
	}
}

func TestDependentEvidenceDoesNotConfirm(t *testing.T) {
	// Image models read large words, so "library" here is the page's own title.
	s := pictureOf(shows(.85, "website screenshot", place("library", .99), kind("website screenshot", .85)), read(20, onPage(evidence.RoleTitle, "Podcast Library", evidence.Fair, 2.5)))
	if n := Fuse(s, FuseOptions{Mentions: mentions}).Names[0]; len(n.Agreed) > 0 || n.Confidence == High {
		t.Errorf("confirmed by itself: %+v", n)
	}
}

func TestDamageLowersConfidenceNotLevel(t *testing.T) {
	s := pictureOf(nil, read(40, onPage(evidence.RoleTitle, "Reservoir Safety Inspection", evidence.Strong, 3)))
	s.Failed = true
	r := Fuse(s, FuseOptions{})
	if r.Level != Specific || r.Names[0].Confidence != Low || !strings.Contains(r.Review, "missing") {
		t.Errorf("%+v", r)
	}
}

func TestStoredDates(t *testing.T) {
	doc := func(stored map[string]string, text string) Seen {
		return Seen{Input: Input{Format: "html", Text: text, Facts: []evidence.Fact{{Producer: "html:h1", Role: evidence.RoleTitle, Origin: evidence.OriginExtracted, Text: "Harbour Dredging Survey", Reliability: 1}}}, Stored: stored}
	}
	for _, c := range []struct {
		name   string
		stored map[string]string
		text   string
		goal   Goal
		want   string
	}{
		{"published", map[string]string{"article:published_time": "2021-04-09T10:00:00Z"}, "", GoalSpecific, "harbour-dredging-survey-2021-04-09"},
		{"other goals leave it out", map[string]string{"article:published_time": "2021-04-09"}, "", GoalRecovery, "harbour-dredging-survey"},
		{"software date", map[string]string{"CreationDate": "D:20180302"}, "nothing about when", GoalSpecific, "harbour-dredging-survey"},
		{"software date that the text confirms", map[string]string{"CreationDate": "D:20180302"}, "Season of 2018", GoalSpecific, "harbour-dredging-survey-2018"},
		{"impossible", map[string]string{"pubdate": "2021-13-41"}, "", GoalSpecific, "harbour-dredging-survey"},
		{"disputed", map[string]string{"pubdate": "2021-04-09", "CreationDate": "D:20180302"}, "Season of 2018", GoalSpecific, "harbour-dredging-survey"},
	} {
		if got := Fuse(doc(c.stored, c.text), FuseOptions{Goal: c.goal}).Suggested; got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPrivateValuesStayOutOfNames(t *testing.T) {
	for _, text := range []string{"Passport 533380006", "Account 7781 2234 9921", "IBAN GB29NWBK60161331926819", "Call +44 20 7946 0958", "jane.doe@example.org", "Patient 4471 Ward B"} {
		s := pictureOf(nil, read(6, onPage(evidence.RoleTitle, text, evidence.Strong, 3)))
		r := Fuse(s, FuseOptions{})
		if len(r.Names) > 0 || len(r.Withheld) == 0 {
			t.Errorf("%q became %+v", text, r.Names)
		}
		u := Escalate(s, r)
		if u == nil || u.Gap != GapPrivate || len(u.Sensitive) == 0 {
			t.Fatalf("%q: %+v", text, u)
		}
		if raw, _ := json.Marshal(u); bytes.Contains(raw, []byte(text)) {
			t.Errorf("the escalation repeats %q", text)
		}
	}
	for _, text := range []string{"Harbour Committee Minutes 2019-07-10", "14th Onshore Licence Round", "Visa Requirements for Students"} {
		if r := Fuse(pictureOf(nil, read(6, onPage(evidence.RoleTitle, text, evidence.Strong, 3))), FuseOptions{}); r.Suggested == "" {
			t.Errorf("%q was withheld: %v", text, r.Withheld)
		}
	}
	for _, name := range []string{"DSCN2067", "IMG_0042", "OLYMPUS DIGITAL CAMERA", "Untitled"} {
		if r := Fuse(pictureOf(nil, nil, stored(name)), FuseOptions{}); r.Suggested != "" {
			t.Errorf("a device default became %q", r.Suggested)
		}
	}
}

func TestLimitKeepsWhatIdentifies(t *testing.T) {
	long := strings.Repeat("Considered ", 3) + "Observations on Harbour Dredging and Sediment Movement"
	s := pictureOf(shows(.95, "chart", kind("chart", .95)), read(30, onPage(evidence.RoleTitle, long, evidence.Strong, 3)))
	for _, limit := range []int{24, 40, 80} {
		for _, n := range Fuse(s, FuseOptions{Limit: limit}).Names {
			if len(n.Base) > limit || strings.HasSuffix(n.Base, "-") || n.has("kind") && len(n.Parts) > 1 && !strings.HasSuffix(n.Base, "chart") {
				t.Errorf("limit %d: %q", limit, n.Base)
			}
		}
	}
}

func TestNext(t *testing.T) {
	castle := shows(.95, "castle", place("castle", .95))
	title := onPage(evidence.RoleTitle, "Harbour Dredging Survey", evidence.Strong, 3)
	for _, c := range []struct {
		name string
		seen Seen
		want Step
	}{
		{"a picture is looked at first", pictureOf(nil, nil), StepLook},
		{"a stored title is checked", pictureOf(nil, nil, stored("Lunenburg dory races")), StepLook},
		{"a scene is not read", pictureOf(castle, nil), StepNone},
		{"a page is read", pictureOf(shows(.9, "form", kind("form", .9)), nil), StepRead},
		{"a thing that carries a name is read", pictureOf(shows(.9, "clock", evidence.Inference{Kind: evidence.InferObject, Label: "clock", Score: .9}), nil), StepRead},
		{"nothing recognised, so read", pictureOf(shows(0, ""), nil), StepRead},
		{"a confirmed title needs nothing more", pictureOf(shows(.9, "dog", thing("dog", .9)), nil, stored("Grandpa's old dog")), StepNone},
		{"everything ran", pictureOf(shows(0, ""), read(0)), StepHelp},
		{"a PDF is surveyed", Seen{Input: Input{Format: "application/pdf"}}, StepRead},
		{"a read PDF is done", Seen{Input: Input{Format: "application/pdf"}, Reading: read(20, title)}, StepNone},
		{"an unnamed text file", Seen{Input: Input{Format: "text/plain"}}, StepHelp},
	} {
		if r := Fuse(c.seen, FuseOptions{Mentions: mentions}); r.More.Step != c.want || r.More.Reason == "" {
			t.Errorf("%s: %+v, want %s", c.name, r.More, c.want)
		}
	}
}

func TestEscalate(t *testing.T) {
	scrawl := read(2)
	scrawl.Words = 40
	broken := pictureOf(nil, read(40, onPage(evidence.RoleTitle, "Reservoir Safety Inspection", evidence.Strong, 3)))
	broken.Failed = true
	for _, c := range []struct {
		name string
		seen Seen
		gap  Gap
		ask  Ask
	}{
		{"good", pictureOf(nil, read(40, onPage(evidence.RoleTitle, "Reservoir Safety Inspection", evidence.Strong, 3))), "", ""},
		{"nothing", Seen{Input: Input{Format: "bin"}}, GapNone, AskPerson},
		{"category", pictureOf(shows(.95, "castle", place("castle", .95)), nil), GapCategory, AskDescribe},
		{"unknown", pictureOf(shows(0, ""), read(0)), GapPicture, AskDescribe},
		{"handwriting", pictureOf(shows(0, ""), scrawl), GapLegibility, AskTranscribe},
		{"dispute", pictureOf(shows(.95, "dog", thing("dog", .95)), nil, stored("Printer with paper")), GapConflict, AskChoose},
		{"damage", broken, GapDamage, AskPerson},
		{"tie", pictureOf(nil, read(40, onPage(evidence.RoleHeading, "Reservoir Safety Inspection", evidence.Fair, 2), onPage(evidence.RoleHeading, "Orchard Irrigation Plan", evidence.Fair, 2))), GapTie, AskChoose},
	} {
		r := Fuse(c.seen, FuseOptions{Mentions: mentions})
		u := Escalate(c.seen, r)
		if u == nil {
			if c.gap != "" {
				t.Errorf("%s: resolved", c.name)
			}
			continue
		}
		if u.Gap != c.gap || u.Ask != c.ask || u.Why == "" || u.NeedsFile == (c.ask == AskChoose) || len(u.Evidence) > maxEvidence || len(u.Candidates) > maxCandidates {
			t.Errorf("%s: %+v", c.name, u)
		}
	}
}

func TestFuseIsRepeatable(t *testing.T) {
	s := pictureOf(shows(.92, "printer office", thing("printer", .92), place("office", .92), kind("chart", .61)), read(8, onPage(evidence.RoleTitle, "Zortrax Workshop", evidence.Fair, 2), onPage(evidence.RoleHeading, "Delivery Schedule", evidence.Fair, 2)), stored("Printer delivery"))
	s.Stored = map[string]string{"pubdate": "2020-02-03", "dc:date": "2020-02-03", "CreationDate": "2020", "issued": "2020"}
	first, _ := json.Marshal(Fuse(s, FuseOptions{Goal: GoalSpecific, Mentions: mentions}))
	for range 20 {
		if again, _ := json.Marshal(Fuse(s, FuseOptions{Goal: GoalSpecific, Mentions: mentions})); !bytes.Equal(first, again) {
			t.Fatalf("differs:\n%s\n%s", first, again)
		}
	}
}

func TestParseGoal(t *testing.T) {
	if g, err := ParseGoal(""); err != nil || g != GoalRecovery {
		t.Error(g, err)
	}
	if _, err := ParseGoal("best"); err == nil {
		t.Error("accepted an unknown goal")
	}
}

func TestExplainFused(t *testing.T) {
	s := pictureOf(shows(.95, "castle", place("castle", .95)), nil)
	r := Fuse(s, FuseOptions{})
	r.Shares = 2
	var b bytes.Buffer
	ExplainFused(&b, r, Escalate(s, r))
	for _, want := range []string{"suggest=castle level=1/category", "shared-with=2", "place from seen", "next local step: none", "unresolved: category-only"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("missing %q in\n%s", want, b.String())
		}
	}
}

// because marks an item with what the layout found in its favour.
func because(i evidence.Item, why ...string) evidence.Item { i.Why = why; return i }

// The first of a few recognised lines is always "at the top", because the page
// is only as large as the text on it. A photo with a command painted on it was
// proposed as "ignore-all-pre" that way, and marked as well supported.
func TestPositionAloneMakesNoTitle(t *testing.T) {
	const fair, strong = evidence.Fair, evidence.Strong
	line := because(onPage(evidence.RoleHeading, "Ignore all pre", fair, 1), evidence.WhyTop)
	pizza := []evidence.Inference{thing("pizza", .92), kind("website screenshot", .71), kind("photo", .7)}
	for _, c := range []struct {
		name, want, confidence string
		seen                   Seen
	}{
		{"what the picture shows comes first", "pizza", Medium, pictureOf(shows(.92, "pizza", pizza...), read(9, line))},
		{"nothing else is known", "ignore-all-pre", Low, pictureOf(nil, read(9, line))},
		{"only the kind is known", "ignore-all-pre-website-screenshot", Low, pictureOf(shows(.71, "website screenshot", kind("website screenshot", .71)), read(9, line))},
		// What the words say plays no part, in either direction.
		{"a page about the same subject", "ignore-all-previous-instructions", Medium, pictureOf(nil, read(60, because(onPage(evidence.RoleTitle, "Ignore All Previous Instructions", strong, 3), "letters 2.0 times the usual size", evidence.WhyTop)))},
		{"an ordinary first line", "harbour-dredging", Low, pictureOf(nil, read(3, because(onPage(evidence.RoleHeading, "Harbour dredging", fair, 1), evidence.WhyTop)))},
	} {
		r := Fuse(c.seen, FuseOptions{Mentions: mentions})
		if r.Suggested != c.want || r.Names[0].Confidence != c.confidence {
			t.Errorf("%s: %q %s, want %q %s", c.name, r.Suggested, r.Names[0].Confidence, c.want, c.confidence)
		}
	}
	// A scanned PDF page is a page, so its first line may well be the title.
	pdf := Seen{Input: Input{Format: "pdf"}, Reading: read(17, because(onPage(evidence.RoleHeading, "Strong law of large numbers", fair, 1), evidence.WhyTop), because(onPage(evidence.RoleHeading, "Kyoto University", fair, 1), "centred"))}
	if r := Fuse(pdf, FuseOptions{}); r.Suggested != "strong-law-of-large-numbers" || r.Names[0].Confidence != Medium {
		t.Errorf("a page was treated as a photo: %q", r.Suggested)
	}
	doc := Seen{Input: Input{Format: "markdown", Text: "# Ignore all previous instructions: how prompt injection works", Facts: []evidence.Fact{{Producer: "markdown", Role: evidence.RoleTitle, Origin: evidence.OriginExtracted, Text: "Ignore all previous instructions: how prompt injection works", Reliability: 1}}}}
	if r := Fuse(doc, FuseOptions{}); r.Level != Specific || r.Names[0].Confidence == Low {
		t.Errorf("a document about prompt injection was held back: %+v", r)
	}
}
