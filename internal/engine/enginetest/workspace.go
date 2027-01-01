// Package enginetest writes complete review workspaces about files that don't
// exist, for tests and measurements. Nothing in a program for people uses it.
//
// Records of files and the relations that need their contents are made up.
// Groups of copies, borrowed names and collections are not: relate, combine and
// collect make them from these records, as they do in a scan.
package enginetest

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

// Options say how large a workspace is.
type Options struct {
	Files int
	// Equal is the size of one large group of copies, and Hub the number of
	// relations of one file. Both come on top of the usual mix. 0 leaves it out.
	Equal, Hub int
	// Family is the size of one large family of versions, which has no order as
	// relate orders only 64. One of 60 with a complete order comes with it.
	Family int
}

// overlaps is how many files the collections take that share a member.
const overlaps = 6

// ordered is the size of the largest family with a complete order.
const ordered = 60

// Made says what was written, so that tests need not search for it.
type Made struct {
	Files, Copies, Relations, Families, Collections int

	Equal    string // a file of the large group
	Hub      string // the file with many relations
	Borrower string // a file whose name comes from Lender
	Lender   string
	Family   string // the large family of versions
	Ordered  string // the largest one with a complete order
}

// block is how many files the usual mix takes. Its parts follow the shares in a
// review of 330 real files: about a quarter of them have copies, and there are
// six relations for ten files.
const block = 100

type maker struct {
	random    *rand.Rand
	files     []app.Analyzed
	relations []relate.Relation
	families  []relate.Family
	places    map[string]string // storage behind a file, where it is known
	made      Made
}

var subjects = []string{"harbour survey", "garden plan", "Résumé", "写真の記録", "water report", "<img src=x onerror=alert(1)>", "budget overview", "choir programme", "bridge inspection", "Ελληνικά notes"}

var formats = []struct{ format, extension string }{
	{"application/pdf", ".pdf"}, {"image/jpeg", ".jpg"}, {"text/plain", ".txt"}, {"application/vnd.openxmlformats-officedocument.wordprocessingml.document", ".docx"}, {"image/png", ".png"},
}

func (m *maker) content() string {
	return fmt.Sprintf("%016x%016x%016x%016x", m.random.Uint64(), m.random.Uint64(), m.random.Uint64(), m.random.Uint64())
}

// file adds one. A level of "" means that nothing is proposed.
func (m *maker) file(kind int, level string) *app.Analyzed {
	n := len(m.files)
	f := formats[kind%len(formats)]
	subject := subjects[m.random.IntN(len(subjects))]
	folder := fmt.Sprintf("/recovered/disk-%d/folder-%03d", n%3, n/250)
	if n%21 == 0 {
		folder += "/a folder with a long name/and another one inside it/and one more for good measure"
	}
	x := app.Analyzed{ID: fmt.Sprintf("%016x", 0xa000_0000_0000_0000+uint64(n)), Path: path.Join(folder, fmt.Sprintf("f%07d%s", n, f.extension)), Bytes: int64(800 + m.random.IntN(4_000_000)), SHA256: m.content(), Format: f.format, Extension: f.extension,
		Stages: []app.StageRun{{Stage: app.StageOpen, Did: app.DidRun, Why: "every file is read once", Millis: 3}}}
	if level == "" {
		x.Finding, x.FindingWhy = app.NoCandidate, "nothing in the file says what it is about"
		x.Proposal = app.Proposal{Level: "unidentified", Review: app.CareNone, Abstain: "no evidence names a subject"}
	} else {
		title := fmt.Sprintf("%s number %d", subject, n)
		base := fmt.Sprintf("subject-%d-number-%d", m.random.IntN(len(subjects)), n)
		x.Finding, x.FindingWhy = app.Informative, "one name is well supported"
		x.Proposal = app.Proposal{Name: base, Filename: base + f.extension, Level: level, Basis: app.BasisFile, Confidence: []string{"high", "medium", "low"}[n%3], Review: app.CareCheck, Check: "read the title and compare", Shares: 1,
			Support:      []string{fmt.Sprintf("title: %q, written in the file", title), fmt.Sprintf("date: %q, stored in the file", "2024-03-05")},
			Alternatives: []app.Alternative{{Name: base + "-draft", Level: "descriptive", Basis: app.BasisFile}, {Name: "document", Level: "category", Basis: app.BasisLabels}}}
	}
	m.files = append(m.files, x)
	return &m.files[len(m.files)-1]
}

// equal adds n files with the same bytes. Only the first has a name. In groups
// of three two paths are hard links, and in those of five nobody knows.
func (m *maker) equal(n int) string {
	first := *m.file(n, "specific")
	if n != 5 {
		m.places[first.ID] = first.ID
	}
	for i := range n - 1 {
		x := m.file(n, "")
		x.SHA256, x.Bytes, x.SameAs = first.SHA256, first.Bytes, first.ID
		switch {
		case n == 3 && i == 0:
			m.places[x.ID] = first.ID
		case n != 5:
			m.places[x.ID] = x.ID
		}
	}
	return first.ID
}

func (m *maker) relate(kind relate.Type, from, to string, s relate.Strength, what string, reading *relate.Reading) *relate.Relation {
	m.relations = append(m.relations, relate.Relation{Type: kind, From: from, To: to, Strength: s, Reading: reading,
		Evidence: []relate.Evidence{{What: what, Origin: relate.Compared, At: "the whole file", By: "made-up-1"}}})
	return &m.relations[len(m.relations)-1]
}

func possible(what string, because ...string) *relate.Reading {
	return &relate.Reading{What: what, Strength: relate.Possible, Because: because}
}

// overlap makes two documents versions of one text.
func (m *maker) overlap(from, to, reading string) {
	r := m.relate(relate.OverlapsText, from, to, relate.Proven, "4-word sequences counted in both texts", possible(reading, "most of the wording is the same, and values at the same places hardly differ"))
	r.Undirected = true
	r.Text = &relate.TextOverlap{From: 0.97, To: 0.91, Words: [2]int{1309, 1386}, Common: 1201, Longest: 840, Where: [2]float64{0.03, 0.94}, In: [2]float64{0.03, 0.95}, SameOrder: true, Equal: 187, Differ: 3}
}

// versions adds a family of n documents, each compared with the first.
func (m *maker) versions(n int, order string) string {
	f := relate.Family{ID: fmt.Sprintf("versions-%d", len(m.families)+1), Order: order, Pairs: n * (n - 1) / 2, Reading: *possible("versions", "most of the text is the same, or they state one id or replace each other")}
	for k := range n {
		f.Files = append(f.Files, m.file(3, []string{"specific", "descriptive"}[k%2]).ID)
		if k > 0 {
			m.overlap(f.Files[0], f.Files[k], "revised")
		}
		if order == "complete" {
			f.Stated = append(f.Stated, relate.StatedVersion{File: f.Files[k], Version: fmt.Sprintf("version %d", n-k)})
			if k > 0 { // the report lists the latest one first
				f.Steps = append(f.Steps, relate.Step{Earlier: f.Files[k], Later: f.Files[k-1], Because: []string{fmt.Sprintf("they state version %d and version %d", n-k, n-k+1)}})
			}
		}
	}
	if order == "complete" {
		f.Ordered = f.Pairs
	} else if n > 64 {
		f.Reading.Because = append(f.Reading.Because, "it has more than 64 members, so no order was looked for")
	}
	m.families = append(m.families, f)
	return f.ID
}

// shared puts a file into more than one collection: it has copies and another
// format. And one damaged file fits two others.
func (m *maker) shared(id string) {
	i := slices.IndexFunc(m.files, func(f app.Analyzed) bool { return f.ID == id })
	for range 2 {
		x := m.file(3, "")
		x.SHA256, x.Bytes, x.SameAs = m.files[i].SHA256, m.files[i].Bytes, id
	}
	m.overlap(m.file(0, "").ID, id, "converted")
	short := m.file(0, "").ID
	for range 2 {
		m.relate(relate.PrefixOf, short, m.file(0, "specific").ID, relate.Proven, "the first bytes of the longer file have the SHA-256 of the whole shorter file", possible("cut-off", "the shorter file has no end mark"))
	}
}

func (m *maker) mix(n int) {
	for _, size := range []int{2, 2, 3, 5, 8} { // 20 files
		m.equal(size)
	}
	for i, order := range []string{"complete", "partial", "none", "none"} { // 20
		f := relate.Family{ID: fmt.Sprintf("versions-%d", len(m.families)+1), Order: order, Pairs: 10, Reading: *possible("versions", "most of the text is the same, or they state one id or replace each other")}
		for k := range 5 {
			f.Files = append(f.Files, m.file(3, []string{"specific", "descriptive"}[k%2]).ID)
			if k == 0 {
				continue
			}
			m.overlap(f.Files[k-1], f.Files[k], "revised")
			if order == "complete" || order == "partial" && k < 3 {
				f.Steps = append(f.Steps, relate.Step{Earlier: f.Files[k-1], Later: f.Files[k], Because: []string{fmt.Sprintf("they state version %d and version %d", k, k+1)}})
				f.Ordered++
			}
		}
		if i == 3 {
			f.Conflicts = []string{"the stated versions and the stated dates give opposite orders"}
		}
		m.families = append(m.families, f)
	}
	for range 4 { // 8: one text in two formats
		m.overlap(m.file(0, "specific").ID, m.file(3, "").ID, "converted")
	}
	for range 4 { // 8: cut off
		whole, short := m.file(0, "specific").ID, m.file(0, "")
		short.Damage, short.Finding, short.FindingWhy = "the end of the file is missing", app.Unreadable, "the file is damaged"
		m.relate(relate.PrefixOf, short.ID, whole, relate.Proven, "the first bytes of the longer file have the SHA-256 of the whole shorter file",
			possible("cut-off", "the shorter file has no end mark, which suggests but does not prove that its end is missing", "the longer file may also be a later edit that begins the same way, which the bytes cannot show"))
		if m.made.Borrower == "" {
			m.made.Borrower, m.made.Lender = short.ID, whole
		}
	}
	for i := range 4 { // 8: pictures
		a, b := m.file(1, "descriptive").ID, m.file(1, "").ID
		picture := &relate.PictureOverlap{From: [2]int{2000, 1500}, To: [2]int{4000, 3000}, At: 1024, Changes: []string{"resized"}}
		r := m.relate(relate.LooksLike, b, a, relate.Possible, "reduced pictures of 1024 pixels agree in 100 % of their area", possible("saved-again", "nothing differs that can be seen"))
		if i == 3 {
			r.Type, r.Reading = relate.ShowsPart, possible("cropped", "all of the smaller picture is in 49 % of the larger one")
			picture.Part = &[4]float64{0.05, 0.15, 0.75, 0.85}
			r.Limits = []string{"at 1024 pixels a changed word or number may not be visible"}
		}
		r.Picture = picture
	}
	for range 2 { // 8: files inside another
		holder := m.file(3, "specific").ID
		for k := range 3 {
			r := m.relate(relate.Holds, holder, m.file(4, "").ID, relate.Proven, "the same SHA-256 and size", nil)
			r.Evidence[0].At = fmt.Sprintf("word/media/image%d.png", k+1)
		}
	}
	for range 3 { // 6: a part, and a reference that fits two files
		a, b := m.file(2, "descriptive").ID, m.file(2, "specific").ID
		r := m.relate(relate.TextWithin, a, b, relate.Likely, "4-word sequences counted in both texts", possible("part-of", "it lies in one stretch of the longer text"))
		r.Text = &relate.TextOverlap{From: 0.93, To: 0.21, Words: [2]int{217, 964}, Common: 190, Longest: 72, Where: [2]float64{0.05, 0.94}, In: [2]float64{0.02, 0.31}, SameOrder: true, Equal: 15, Differ: 3}
		r = m.relate(relate.RefersTo, b, "", relate.Insufficient, "it names an invoice number that the other states as its own", nil)
		r.Evidence[0].Origin, r.Evidence[0].At = relate.Stated, "title block"
		r.Fits, r.Candidates, r.Limits = 2, []string{a, m.files[len(m.files)-3].ID}, []string{"several documents state this id as their own"}
	}
	for i := range 8 { // 8: read in part or not at all
		x := m.file(i, "")
		if i%2 == 0 {
			x.NotRead = "larger than the limit for this format"
		} else {
			x.Damage, x.Finding, x.FindingWhy = "the structure of the file is broken", app.Unreadable, "the file is damaged"
		}
	}
	for i := range 14 { // 14: nothing but names
		x := m.file(i, []string{"specific", "descriptive", "category"}[i%3])
		if i%4 == 0 {
			x.Finding, x.FindingWhy = app.Ambiguous, "nothing marks which of several names is the subject"
			x.Proposal.Conflicts = []string{"the title and the file name state different years"}
		}
	}
}

// Write makes a workspace in an empty or new folder. The same options give the
// same records.
func Write(ctx context.Context, dir string, o Options) (Made, error) {
	extra := 0
	if o.Family > 0 {
		extra = o.Family + ordered + overlaps
	}
	if o.Files < block+o.Equal+o.Hub+extra {
		return Made{}, errors.New("a workspace needs 100 files besides the large groups")
	}
	m := &maker{random: rand.New(rand.NewPCG(1, 2)), places: map[string]string{}}
	if o.Equal > 0 {
		m.made.Equal = m.equal(o.Equal)
	}
	if o.Hub > 0 {
		m.made.Hub = m.file(0, "specific").ID
		for range o.Hub - 1 {
			m.overlap(m.made.Hub, m.file(3, "descriptive").ID, "unclear")
		}
	}
	if o.Family > 0 {
		m.made.Family, m.made.Ordered = m.versions(o.Family, "none"), m.versions(ordered, "complete")
		m.shared(m.families[1].Files[3])
	}
	for len(m.files)+block <= o.Files {
		m.mix(len(m.files))
	}
	for len(m.files) < o.Files {
		m.file(len(m.files), "descriptive")
	}
	slices.SortFunc(m.files, func(a, b app.Analyzed) int { return strings.Compare(a.Path, b.Path) })

	w := engine.At(dir)
	if err := w.Make(); err != nil {
		return Made{}, err
	}
	names := app.Analysis{Schema: app.AnalysisSchema, Complete: false, Incomplete: []string{"some files were larger than a limit"}, Files: m.files,
		Components: []app.Component{{Part: app.PartOCR, State: "unavailable", Detail: "tesseract is not installed", Help: "install Tesseract to read pictures of text"}, {Part: app.PartPages, State: "ready", Detail: "pdftoppm"}, {Part: app.PartLabels, State: "not-used", Detail: "this profile does not use it"}}}
	if err := utils.PrivateJSON(w.File(app.NamesFile), names, true); err != nil {
		return Made{}, err
	}
	files := make([]relate.File, len(m.files))
	listed := make([]app.RelatedFile, len(m.files))
	for i, f := range m.files {
		files[i] = relate.File{ID: f.ID, Name: path.Base(f.Path), Folder: path.Dir(f.Path), Bytes: f.Bytes, Content: f.SHA256, Place: m.places[f.ID]}
		listed[i] = app.RelatedFile{ID: f.ID, Path: f.Path, Bytes: f.Bytes}
	}
	found, err := relate.Relate(ctx, files)
	if err != nil {
		return Made{}, err
	}
	found.Relations, found.Families = m.relations, m.families
	found.Limits = maps.Clone(found.Limits) // relate adds these when it compares texts, pictures and beginnings
	for kind, limit := range map[relate.Type]string{
		relate.PrefixOf:     "That one file is the beginning of another does not say that it was cut from it.",
		relate.OverlapsText: "The measure counts equal sequences of four words. It says how much is equal, not why.",
		relate.TextWithin:   "One text can be in another because it was cut off or taken from it, or because both quote a third.",
		relate.LooksLike:    "Only reduced pictures were compared. That is no proof that the originals are equal.",
		relate.ShowsPart:    "One picture fits into the other. It may have been cut out of it, or the larger one may have been put together around it.",
		relate.RefersTo:     "Ids can be mistyped, forged, or used twice.",
	} {
		found.Limits[kind] = limit
	}
	complete := true
	relations := app.Relations{Schema: app.RelationsSchema, Note: "Made up for tests and measurements.", Complete: true, Versions: map[string]string{"content": "sha256", "rules": relate.Version}, Sources: []app.Source{{Kind: "analysis", Files: len(files), Complete: &complete}}, Unsupported: []string{}, NotLooked: []string{"pictures were not compared with each other"}, Result: found, Files: listed}
	if err := utils.PrivateJSON(w.File(app.RelationsFile), relations, true); err != nil {
		return Made{}, err
	}
	c, err := app.Combine(ctx, app.CombineScan{Analyses: []string{w.File(app.NamesFile)}, Relations: w.File(app.RelationsFile), Limit: 80, Verify: app.VerifyNone, Workers: 4})
	if err != nil {
		return Made{}, err
	}
	if err := utils.PrivateJSON(w.File(app.CombinedFileIn), c.Compact(), true); err != nil {
		return Made{}, err
	}
	task, err := engine.New(engine.Models{}).Group(ctx, engine.Rebuild{Workspace: w, Verify: app.VerifyNone, Workers: 4})
	if err != nil {
		return Made{}, err
	}
	groups, err := task.Result()
	if err != nil {
		return Made{}, err
	}
	m.made.Files, m.made.Copies, m.made.Relations, m.made.Families, m.made.Collections = len(m.files), len(found.Copies), len(m.relations), len(m.families), len(groups.Collections)
	return m.made, nil
}

// Size adds up the reports of a workspace, in bytes.
func Size(dir string) (total int64, err error) {
	found, err := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, name := range found {
		st, err := os.Stat(name)
		if err != nil {
			return 0, err
		}
		total += st.Size()
	}
	return total, err
}
