package borrow

import (
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

func title(text string, c evidence.Channel) Name {
	parts := []naming.Part{{Is: "title", Text: text, Channel: c}}
	return Name{Base: naming.Compose(parts, 80, false), Level: naming.Descriptive, Basis: basisFile, Confidence: naming.High, Parts: parts}
}

func label(base string) Name {
	return Name{Base: base, Level: naming.Descriptive, Basis: basisLabels, Confidence: naming.Medium}
}

func generic(base string) Name {
	return Name{Base: base, Level: naming.Category, Basis: basisFile, Confidence: naming.Medium, Parts: []naming.Part{{Is: "kind", Text: base, Channel: content}}}
}

func file(id string, names ...Name) File {
	return File{ID: id, Content: "c-" + id, Names: names, Named: len(names) > 0}
}

func link(from, to string, t relate.Type, reading string) relate.Relation {
	r := relate.Relation{From: from, To: to, Type: t, Strength: relate.Proven}
	if reading != "" {
		r.Reading = &relate.Reading{What: reading, Strength: relate.Possible}
	}
	return r
}

func family(files ...string) relate.Family {
	return relate.Family{ID: "versions-1", Files: files, Reading: relate.Reading{What: "versions", Strength: relate.Possible}}
}

func text(files ...string) relate.TextGroup {
	return relate.TextGroup{ID: "text-1", Same: "characters", Files: files, Words: 500, Strength: relate.Proven}
}

func of(t *testing.T, r Result, id string) Outcome {
	t.Helper()
	for _, o := range r.Files {
		if o.File == id {
			return o
		}
	}
	t.Fatalf("nothing about %s in %+v", id, r)
	return Outcome{}
}

func names(o Outcome, uses ...evidence.Use) (out []string) {
	for _, b := range o.Borrowed {
		if slices.Contains(uses, b.Use) {
			out = append(out, b.Name)
		}
	}
	return out
}

func same(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func offered(o Outcome) []string {
	return names(o, evidence.UseProposed, evidence.UseAlternative)
}

var population = title("Regional Population Report", content)

func TestSameTextNamesAnotherFormat(t *testing.T) {
	r := Combine([]File{file("pdf", population), file("docx")}, relate.Result{Texts: []relate.TextGroup{text("pdf", "docx")}}, Options{})
	o := of(t, r, "docx")
	same(t, names(o, evidence.UseProposed), "regional-population-report")
	b := o.Borrowed[0]
	if o.Decision != New || !b.Verified || b.Source != "pdf" || b.Link != "text-1" || b.Strength != "proven" || len(b.Claims) != 1 || b.Claims[0].From != content || b.Limits == nil {
		t.Fatalf("%+v", o)
	}
	// The source itself learns nothing.
	if len(r.Files) != 1 {
		t.Fatalf("%+v", r.Files)
	}
}

func TestStoredTitleOfSameTextIsUncertain(t *testing.T) {
	r := Combine([]File{file("a", title("Regional Population Report", stored)), file("b")}, relate.Result{Texts: []relate.TextGroup{text("a", "b")}}, Options{})
	same(t, names(of(t, r, "b"), evidence.UseAlternative), "regional-population-report-possible-copy")
	if got := of(t, r, "b"); len(names(got, evidence.UseProposed)) > 0 {
		t.Fatal(got)
	}
}

func TestStoredTitleInTheTextIsVerified(t *testing.T) {
	r := relate.Result{Texts: []relate.TextGroup{text("a", "b")}}
	n := title("Regional Population Report", stored)
	n.InText = true
	same(t, names(of(t, Combine([]File{file("a", n), file("b")}, r, Options{}), "b"), evidence.UseProposed), population.Base)
	n = title("Regional Population Report 2023", stored)
	n.InText = true
	same(t, names(of(t, Combine([]File{file("a", n), file("b")}, r, Options{}), "b"), evidence.UseProposed))
}

func TestCrossingOfChannels(t *testing.T) {
	mixed := Name{Base: "harbor-seagull-2019-05-04", Level: naming.Specific, Basis: basisFile, Confidence: naming.High, Parts: []naming.Part{
		{Is: "thing", Text: "harbor seagull", Channel: seen}, {Is: "date", Text: "2019-05-04", Channel: stored}, {Is: "place", Text: "Lisbon", Channel: stored}}}
	pixels := relate.Result{Pictures: []relate.PictureGroup{{ID: "pixels-1", Same: "pixels", Files: []string{"a", "b"}, Strength: relate.Proven}}}
	o := of(t, Combine([]File{file("a", mixed), file("b")}, pixels, Options{}), "b")
	same(t, names(o, evidence.UseProposed), "harbor-seagull")
	if o.Borrowed[0].LeftOut == nil {
		t.Fatal("what stayed behind is not told")
	}
	// Equal bytes carry everything.
	b := file("b")
	b.Content = "c-a"
	o = of(t, Combine([]File{file("a", mixed), b}, relate.Result{}, Options{}), "b")
	same(t, names(o, evidence.UseProposed), mixed.Base)
	// Stored details alone name nothing for equal pixels.
	o = of(t, Combine([]File{file("a", title("Holiday Pictures Lisbon", stored)), file("b")}, pixels, Options{}), "b")
	same(t, offered(o))
	// A plain picture says too little.
	pixels.Pictures[0].Notes = []string{relate.NotePlain}
	o = of(t, Combine([]File{file("a", mixed), file("b")}, pixels, Options{}), "b")
	same(t, offered(o))
	if o.Refused[0].Why != whyShort {
		t.Fatal(o.Refused)
	}
}

func TestUncertainStaysMarkedAndWithoutNumbers(t *testing.T) {
	full := Name{Base: "harbor-bridge-inspection-revision-3-ref-88120", Level: naming.Specific, Basis: basisFile, Confidence: naming.High, Parts: []naming.Part{
		{Is: "title", Text: "Harbor Bridge Inspection Revision 3", Channel: content}, {Is: "identifier", Text: "REF-88120", Channel: content}, {Is: "date", Text: "2024-02-01", Channel: content}}}
	for reading, want := range map[string]string{"cut-off": "harbor-bridge-inspection-possible-cut-off-copy", "damaged-copy": "harbor-bridge-inspection-possible-damaged-copy", "fragment": "harbor-bridge-inspection-possible-fragment"} {
		o := of(t, Combine([]File{file("full", full), file("part")}, relate.Result{Relations: []relate.Relation{link("part", "full", relate.PrefixOf, reading)}}, Options{}), "part")
		same(t, offered(o), want)
		b := o.Borrowed[0]
		if o.Decision != Alternates || b.Verified || b.Use != evidence.UseAlternative || b.Strength != "possible" || !slices.Contains(b.LeftOut, "numbers and dates") {
			t.Fatalf("%s: %+v", reading, o)
		}
	}
	// On request, none of these.
	r := Combine([]File{file("full", full), file("part")}, relate.Result{Relations: []relate.Relation{link("part", "full", relate.PrefixOf, "cut-off")}}, Options{VerifiedOnly: true})
	if len(r.Files) != 0 {
		t.Fatalf("%+v", r.Files)
	}
	// The whole file learns nothing from its part.
	r = Combine([]File{file("full"), file("part", full)}, relate.Result{Relations: []relate.Relation{link("part", "full", relate.PrefixOf, "cut-off")}}, Options{})
	if len(r.Files) != 0 {
		t.Fatalf("%+v", r.Files)
	}
}

func TestPlain(t *testing.T) {
	for in, want := range map[string]string{
		"Harbor Bridge Inspection, revision C": "Harbor Bridge Inspection", "Budget v2.1 final": "Budget", "Draft: Harbor plan 2024": "Harbor plan", "Edition 3 of the atlas": "of the atlas",
		"Finalists and draftsmen": "Finalists and draftsmen", "Revision of the statutes": "Revision of the statutes", "Issue tracker guide": "Issue tracker guide", "Harbor plan": "Harbor plan", "2024-03-01": "",
	} {
		if got, changed := plain(in); got != want || changed != (in != want) {
			t.Errorf("%q: %q %v", in, got, changed)
		}
	}
}

func TestNothingCrossesTheseRelations(t *testing.T) {
	for _, x := range []struct {
		t       relate.Type
		reading string
	}{{relate.RefersTo, "same-transaction"}, {relate.RefersTo, ""}, {relate.OverlapsText, "same-template"}, {relate.SharesPassage, "quotation"}, {relate.Mentions, ""}, {relate.Describes, ""},
		{relate.PreviewOf, ""}, {relate.DerivedFrom, ""}, {relate.Holds, ""}, {relate.Lists, ""}, {relate.SharesSegments, "common-source"}, {relate.SharesSegments, "related"}, {relate.PrefixOf, ""},
		{relate.LooksLike, "separate-shots"}, {relate.LooksLike, "same-layout"}, {relate.LooksLike, "one-place"}, {relate.LooksLike, "changed"}, {relate.LooksLike, "unclear"}, {relate.OverlapsText, "other-document"}, {"invented", "invented"}} {
		r := link("a", "b", x.t, x.reading)
		r.Undirected = true
		got := Combine([]File{file("a", population), file("b")}, relate.Result{Relations: []relate.Relation{r}}, Options{})
		o := of(t, got, "b")
		if len(o.Borrowed) > 0 || o.Decision != Unresolved || len(o.Refused) != 1 || o.Refused[0].Why == "" {
			t.Errorf("%s %s: %+v", x.t, x.reading, o)
		}
		n := 0
		for _, k := range got.Summary.Refused {
			n += k
		}
		if n != 1 {
			t.Errorf("%s %s: %v relations refused", x.t, x.reading, got.Summary.Refused)
		}
	}
	groups := relate.Result{
		Templates: []relate.TemplateGroup{{ID: "form-1", Files: []string{"a", "b"}, Reading: relate.Reading{What: "same-template"}}},
		SharedIDs: []relate.SharedID{{ID: "id-1", Files: []string{"a", "b"}}},
	}
	o := of(t, Combine([]File{file("a", population), file("b")}, groups, Options{}), "b")
	if len(o.Borrowed) != 0 || len(o.Refused) != 2 {
		t.Fatalf("%+v", o)
	}
}

func TestOwnEvidenceComesFirst(t *testing.T) {
	own := title("Annual Budget Overview", content)
	// Uncertain and different: rejected, and told.
	o := of(t, Combine([]File{file("full", population), file("part", own)}, relate.Result{Relations: []relate.Relation{link("part", "full", relate.PrefixOf, "cut-off")}}, Options{}), "part")
	same(t, offered(o))
	if o.Decision != Kept || len(o.Borrowed) != 1 || len(o.Borrowed[0].Conflicts) == 0 {
		t.Fatalf("%+v", o)
	}
	// Verified and different: both are shown, and neither is chosen.
	b := file("b", own)
	b.Content = "c-a"
	r := Combine([]File{file("a", population), b}, relate.Result{}, Options{})
	for id, want := range map[string]string{"a": own.Base, "b": population.Base} {
		o := of(t, r, id)
		same(t, names(o, evidence.UseAlternative), want)
		if len(names(o, evidence.UseProposed)) > 0 || len(o.Borrowed[0].Conflicts) == 0 {
			t.Fatalf("%+v", o)
		}
	}
	// A plain category is refined by a verified name.
	o = of(t, Combine([]File{file("a", population), file("b", generic("report"))}, relate.Result{Texts: []relate.TextGroup{text("a", "b")}}, Options{}), "b")
	same(t, names(o, evidence.UseProposed), population.Base)
	if o.Decision != Refined {
		t.Fatal(o.Decision)
	}
	// Labels that contradict the document stand beside it.
	o = of(t, Combine([]File{file("a", population), file("b", label("red-bicycle"))}, relate.Result{Texts: []relate.TextGroup{text("a", "b")}}, Options{}), "b")
	if o.Decision != Alternates || len(o.Borrowed[0].Conflicts) == 0 {
		t.Fatalf("%+v", o)
	}
}

func TestAgreementIsNoConfirmation(t *testing.T) {
	r := Combine([]File{file("a", population), file("b", population)}, relate.Result{Texts: []relate.TextGroup{text("a", "b")}}, Options{})
	if len(r.Files) != 0 || r.Summary.Agree != 2 || r.Summary.Decisions[Kept] != 2 {
		t.Fatalf("%+v", r)
	}
	if j, _ := json.Marshal(r); strings.Contains(string(j), "confirm") {
		t.Fatal(string(j))
	}
}

// A chain of uncertain relations, also a closed one, must not carry a name
// further than one step.
func TestNothingTravelsAlongChains(t *testing.T) {
	files := []File{file("a", population), file("b"), file("c"), file("d")}
	r := relate.Result{Relations: []relate.Relation{link("b", "a", relate.PrefixOf, "cut-off"), link("c", "b", relate.PrefixOf, "cut-off"), link("d", "c", relate.SharesSegments, "fragment"), link("a", "d", relate.SharesSegments, "fragment")}}
	got := Combine(files, r, Options{})
	same(t, offered(of(t, got, "b")), "regional-population-report-possible-cut-off-copy")
	for _, id := range []string{"c", "d"} {
		if o := of(t, got, id); len(o.Borrowed) > 0 || o.Decision != Unresolved {
			t.Fatalf("%+v", o)
		}
	}
	// Nor along two kinds: text to d, whose only name would be borrowed.
	r.Texts = []relate.TextGroup{text("b", "c")}
	if o := of(t, Combine(files, r, Options{}), "c"); len(o.Borrowed) > 0 {
		t.Fatalf("%+v", o)
	}
}

func TestRepetitionAddsNothing(t *testing.T) {
	files := []File{file("target")}
	var links []relate.Relation
	var texts []string
	for i := range 6 {
		id := fmt.Sprint("s", i)
		files, texts = append(files, file(id, population)), append(texts, id)
		links = append(links, link("target", id, relate.PrefixOf, "cut-off"))
	}
	one := of(t, Combine(files, relate.Result{Relations: links[:1]}, Options{}), "target")
	many := of(t, Combine(files, relate.Result{Relations: links, Texts: []relate.TextGroup{text(texts...)}}, Options{}), "target")
	// The six have one text, so they are one origin.
	if len(many.Borrowed) != 1 || many.Borrowed[0].Use != one.Borrowed[0].Use || many.Borrowed[0].Reliability != one.Borrowed[0].Reliability || many.Borrowed[0].Origin != "text-1" || len(many.Borrowed[0].Limits) != len(one.Borrowed[0].Limits) {
		t.Fatalf("%+v\n%+v", one, many)
	}
	// Independent ones are counted and change nothing else.
	loose := of(t, Combine(files, relate.Result{Relations: links}, Options{}), "target")
	if b := loose.Borrowed[0]; b.Use != evidence.UseAlternative || b.Strength != "possible" || !strings.Contains(b.Limits[len(b.Limits)-1], "does not make it more certain") {
		t.Fatalf("%+v", b)
	}
}

func TestWeakNamesAreNeverProposed(t *testing.T) {
	weak := population
	weak.Confidence = naming.Low
	r := relate.Result{Texts: []relate.TextGroup{text("a", "b")}}
	o := of(t, Combine([]File{file("a", weak), file("b")}, r, Options{}), "b")
	same(t, names(o, evidence.UseProposed))
	same(t, names(o, evidence.UseAlternative), population.Base)
	// Nor do they compete with what a file says itself.
	other := title("Annual Budget Overview", content)
	other.Confidence = naming.Low
	same(t, offered(of(t, Combine([]File{file("a", weak), file("b", other)}, r, Options{}), "b")))
	// A better supported member of the group comes first.
	files := []File{file("a", weak), file("c", other), file("d", title("Harbor Bridge Inspection", content)), file("b")}
	o = of(t, Combine(files, relate.Result{Texts: []relate.TextGroup{text("a", "b", "c", "d")}}, Options{}), "b")
	same(t, names(o, evidence.UseProposed), "harbor-bridge-inspection")
	// Doubtful labels and disputed names stay where they are.
	bad := label("snow-leopard")
	bad.Confidence = naming.Low
	weak.Disputed = true
	for _, n := range []Name{bad, weak} {
		b := file("b")
		b.Content = "c-a"
		same(t, offered(of(t, Combine([]File{file("a", n), b}, relate.Result{}, Options{}), "b")))
	}
}

func TestSeveralCounterparts(t *testing.T) {
	files := []File{file("a", population), file("b", title("Harbor Bridge Inspection", content)), file("part")}
	r := relate.Result{Relations: []relate.Relation{link("part", "a", relate.PrefixOf, "cut-off"), link("part", "b", relate.PrefixOf, "cut-off")}}
	got := Combine(files, r, Options{})
	o := of(t, got, "part")
	if o.Decision != Ambiguous || len(offered(o)) != 2 {
		t.Fatalf("%+v", o)
	}
	for _, b := range o.Borrowed {
		if !slices.Contains(b.Conflicts, whySplit) {
			t.Fatalf("%+v", b)
		}
	}
	// relate says itself that several fit.
	x := link("part", "", relate.PrefixOf, "")
	x.Fits, x.Strength = 4, relate.Insufficient
	got = Combine(files, relate.Result{Relations: []relate.Relation{x}}, Options{})
	if o := of(t, got, "part"); len(o.Borrowed) > 0 || o.Refused[0].Files != 4 || o.Refused[0].Why != whySeveral || got.Summary.Several != 1 {
		t.Fatalf("%+v", o)
	}
}

// One wrong name must not take over a collection.
func TestOneWrongNameStaysContained(t *testing.T) {
	wrong := population
	wrong.Confidence = naming.Low
	files, ids := []File{file("wrong", wrong)}, []string{"wrong"}
	for i := range 20 {
		id := fmt.Sprint("f", i)
		files, ids = append(files, file(id, title(fmt.Sprint("Subject ", string(rune('a'+i)), " overview handbook"), content))), append(ids, id)
	}
	got := Combine(files, relate.Result{Families: []relate.Family{family(ids...)}}, Options{})
	for _, o := range got.Files {
		same(t, offered(o))
	}
	// Conflicting names within equal bytes are weighed, not counted.
	files = []File{file("x", label("snow-leopard")), file("y", label("snow-leopard")), file("z", title("Harbor Bridge Inspection", content)), file("w")}
	for i := range files {
		files[i].Content = "same"
	}
	got = Combine(files, relate.Result{}, Options{})
	same(t, names(of(t, got, "w"), evidence.UseProposed), "harbor-bridge-inspection")
	same(t, names(of(t, got, "w"), evidence.UseAlternative), "snow-leopard")
}

func TestPrivateDetailsStay(t *testing.T) {
	card := title("Letter about card 4111 1111 1111 1111", content)
	for _, r := range []relate.Result{{Texts: []relate.TextGroup{text("a", "b")}}, {Relations: []relate.Relation{link("b", "a", relate.PrefixOf, "cut-off")}}} {
		got := Combine([]File{file("a", card), file("b")}, r, Options{})
		if j, _ := json.Marshal(got); strings.Contains(string(j), "4111") {
			t.Fatal(string(j))
		}
	}
	// Who a document belongs to stays with it, unless the text is the same.
	bill := Name{Base: "invoice-ada-abbott-roof-repair", Level: naming.Specific, Basis: basisFile, Confidence: naming.High, Parts: []naming.Part{
		{Is: "kind", Text: "invoice", Channel: content}, {Is: "owner", Text: "Ada Abbott", Channel: content}, {Is: "title", Text: "Roof repair", Channel: content}}}
	same(t, offered(of(t, Combine([]File{file("a", bill), file("b")}, relate.Result{Relations: []relate.Relation{link("b", "a", relate.PrefixOf, "cut-off")}}, Options{}), "b")), "invoice-roof-repair-possible-cut-off-copy")
	same(t, offered(of(t, Combine([]File{file("a", bill), file("b")}, relate.Result{Texts: []relate.TextGroup{text("a", "b")}}, Options{}), "b")), bill.Base)
	// A file with details that analyze kept back lends along equality only.
	a := file("a", population)
	a.Guarded = true
	got := Combine([]File{a, file("b")}, relate.Result{Relations: []relate.Relation{link("b", "a", relate.PrefixOf, "cut-off")}}, Options{})
	same(t, offered(of(t, got, "b")))
	got = Combine([]File{a, file("b")}, relate.Result{Texts: []relate.TextGroup{text("a", "b")}}, Options{})
	same(t, offered(of(t, got, "b")), population.Base)
}

func TestVersions(t *testing.T) {
	files := []File{file("one", population), file("two", population), file("none")}
	f := family("one", "two", "none")
	f.Stated = []relate.StatedVersion{{File: "one", Version: "revision 1"}, {File: "two", Version: "revision 2"}}
	got := Combine(files, relate.Result{Families: []relate.Family{f}}, Options{})
	for id, want := range map[string]string{"one": "regional-population-report-revision-1", "two": "regional-population-report-revision-2"} {
		if a := of(t, got, id).Apart; a == nil || a.Name != want {
			t.Fatalf("%+v", a)
		}
	}
	same(t, offered(of(t, got, "none")), "regional-population-report-possible-version")
	// Without a statement there is no number.
	f.Stated = nil
	got = Combine(files, relate.Result{Families: []relate.Family{f}}, Options{})
	if len(got.Files) != 1 {
		t.Fatalf("%+v", got.Files)
	}
	// Contradictory families lend nothing.
	f.Conflicts = []string{"two orders"}
	got = Combine(files, relate.Result{Families: []relate.Family{f}}, Options{})
	same(t, offered(of(t, got, "none")))
}

func TestCropNeedsToShowTheSubject(t *testing.T) {
	x := relate.Result{Relations: []relate.Relation{link("crop", "whole", relate.ShowsPart, "cropped")}}
	whole := file("whole", label("snow-leopard-on-rock"))
	same(t, offered(of(t, Combine([]File{whole, file("crop")}, x, Options{}), "crop")))
	same(t, offered(of(t, Combine([]File{whole, file("crop", label("grey-rock"))}, x, Options{}), "crop")), "snow-leopard-on-rock-possible-crop")
	same(t, offered(of(t, Combine([]File{whole, file("crop", label("blue-sky"))}, x, Options{}), "crop")))
}

func TestLabels(t *testing.T) {
	kinds := map[string][]string{"cow": {"is animal"}, "animal": nil, "truck": nil}
	opt := Options{Mentions: func(s string) (out []evidence.Inference) {
		for _, w := range strings.Fields(s) {
			if basis, ok := kinds[w]; ok {
				out = append(out, evidence.Inference{Kind: evidence.InferObject, Label: w, Basis: basis})
			}
		}
		return out
	}}
	r := relate.Result{Pictures: []relate.PictureGroup{{ID: "looks-1", Same: "look", Files: []string{"a", "b"}, Reading: &relate.Reading{What: "saved-again", Strength: relate.Possible}}}}
	for _, x := range [][3]string{{"animal", "cow", "cow-possible-copy"}, {"cow", "animal", ""}, {"truck", "cow", ""}, {"", "cow", "cow-possible-copy"}} {
		b := file("b")
		if x[0] != "" {
			b = file("b", label(x[0]))
		}
		var want []string
		if x[2] != "" {
			want = []string{x[2]}
		}
		var got []string
		for _, o := range Combine([]File{file("a", label(x[1])), b}, r, opt).Files {
			if o.File == "b" {
				got = offered(o)
			}
		}
		same(t, got, want...)
	}
}

func TestAFileBorrowsNothingFromItself(t *testing.T) {
	a := file("a", population, label("bar-chart"))
	b := a
	b.ID = "b"
	if got := Combine([]File{a, b}, relate.Result{}, Options{}); len(got.Files) != 0 {
		t.Fatalf("%+v", got.Files)
	}
}

func TestPartNeedsTheBeginning(t *testing.T) {
	x := link("part", "whole", relate.TextWithin, "part-of")
	for at, want := range map[float64]int{0: 1, .4: 0} {
		x.Text = &relate.TextOverlap{In: [2]float64{at, .6}}
		o := of(t, Combine([]File{file("whole", population), file("part")}, relate.Result{Relations: []relate.Relation{x}}, Options{}), "part")
		if len(offered(o)) != want {
			t.Fatalf("at %v: %+v", at, o)
		}
	}
}

func TestSameInputSameResult(t *testing.T) {
	files, r := crowd(300)
	want, _ := json.Marshal(Combine(files, r, Options{}))
	for range 5 {
		if got, _ := json.Marshal(Combine(files, r, Options{})); string(got) != string(want) {
			t.Fatal("the result changed")
		}
	}
	before, _ := json.Marshal(files)
	Combine(files, r, Options{})
	if after, _ := json.Marshal(files); !reflect.DeepEqual(before, after) {
		t.Fatal("the evidence of the files was changed")
	}
}

// crowd is one large family, one large text group, large sets of copies and a
// hub to which everything points.
func crowd(n int) ([]File, relate.Result) {
	var files []File
	var ids []string
	var r relate.Result
	for i := range n {
		id := fmt.Sprintf("%06d", i)
		f := file(id)
		if i%3 == 0 {
			f = file(id, title(fmt.Sprintf("Subject %c%c handbook", 'a'+i%26, 'a'+i/26%26), content))
		}
		if i%5 == 0 {
			f.Content = fmt.Sprint("copy", i%7)
		}
		files, ids = append(files, f), append(ids, id)
		r.Relations = append(r.Relations, link(id, "000000", relate.PrefixOf, "cut-off"))
	}
	r.Texts = []relate.TextGroup{text(ids...)}
	r.Families = []relate.Family{family(ids...)}
	return files, r
}

func BenchmarkCombine(b *testing.B) {
	for _, n := range []int{1000, 10000, 100000} {
		files, r := crowd(n)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				Combine(files, r, Options{})
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(n), "ns/file")
		})
	}
}

func TestEngineHasNoCapabilities(t *testing.T) {
	pkgs, err := parser.ParseDir(token.NewFileSet(), ".", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for name, f := range pkgs["borrow"].Files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		for _, i := range f.Imports {
			switch p := strings.Trim(i.Path.Value, `"`); p {
			case "cmp", "regexp", "slices", "strconv", "strings", "unicode",
				"github.com/djblackett/bootdev-hackathon/internal/evidence", "github.com/djblackett/bootdev-hackathon/internal/naming", "github.com/djblackett/bootdev-hackathon/internal/relate":
			default:
				t.Errorf("%s imports %s", name, p)
			}
		}
	}
}

func TestTheSameOfferIsKeptOnce(t *testing.T) {
	var files []File
	var ids []string
	for i := range 40 {
		id := fmt.Sprintf("f%02d", i)
		f := file(id)
		if i < 3 {
			f = file(id, title("Survey of the Northern District "+string(rune('A'+i))+"x", content))
		}
		files, ids = append(files, f), append(ids, id)
	}
	r := Combine(files, relate.Result{Texts: []relate.TextGroup{text(ids...)}}, Options{Filename: func(file, name string) string {
		if file == "f39" {
			return name + ".txt"
		}
		return name + ".pdf"
	}})
	a, b, other := of(t, r, "f10"), of(t, r, "f20"), of(t, r, "f39")
	if len(a.Borrowed) == 0 || len(a.Borrowed) != len(b.Borrowed) {
		t.Fatalf("%+v", a)
	}
	for i := range a.Borrowed {
		if a.Borrowed[i] != b.Borrowed[i] {
			t.Errorf("offer %d is held twice", i)
		}
		if a.Borrowed[i].Filename != a.Borrowed[i].Name+".pdf" || other.Borrowed[i].Filename != a.Borrowed[i].Name+".txt" {
			t.Errorf("wrong names: %q and %q", a.Borrowed[i].Filename, other.Borrowed[i].Filename)
		}
	}
}

// A field that is added later must take part, or files would share an entry
// that says something else.
func TestSamenessCoversEveryField(t *testing.T) {
	seen := map[string]string{sameness(evidence.Borrowed{}): "nothing"}
	v := reflect.TypeFor[evidence.Borrowed]()
	for i := range v.NumField() {
		var b evidence.Borrowed
		switch f := reflect.ValueOf(&b).Elem().Field(i); f.Kind() {
		case reflect.String:
			f.SetString("x")
		case reflect.Bool:
			f.SetBool(true)
		case reflect.Slice:
			f.Set(reflect.MakeSlice(f.Type(), 1, 1))
		default:
			t.Fatalf("a field of the kind %s", f.Kind())
		}
		key := sameness(b)
		if other := seen[key]; other != "" {
			t.Errorf("%s makes no difference to %s", v.Field(i).Name, other)
		}
		seen[key] = v.Field(i).Name
	}
}
