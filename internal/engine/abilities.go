package engine

import (
	"context"
	"slices"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/contain"
	"github.com/djblackett/bootdev-hackathon/internal/reason"
)

// What a scan can do. The first group is always done, as later steps rest on
// it. The others can be chosen.
const (
	AbleNames       = "names"
	AbleText        = "text"
	AbleCopies      = "copies"
	AbleRelated     = "related"
	AbleVersions    = "versions"
	AbleCollections = "collections"

	AblePictures     = "pictures" // compare what pictures show
	AbleOCR          = "ocr"
	AblePages        = "pages" // pages of scanned PDFs, for AbleOCR
	AbleLabels       = "labels"
	AbleDescribe     = "describe"
	AbleRecover      = "recover"
	AbleTransactions = "transactions"
	AbleIdentifying  = "identifying"
)

// Standing of an ability on this computer.
const (
	StandAlways  = "always"
	StandReady   = "ready"
	StandMissing = "missing" // a program is not installed
	StandModel   = "model"   // files of a model are not installed
)

// Ability is something a scan can do, and whether it can be done here.
type Ability struct {
	ID       string `json:"id"`
	Standing string `json:"standing"`
	// On means that a scan with this configuration does it.
	On bool `json:"on"`
	// Depth means that the chosen profile never does it.
	Depth        bool   `json:"depth,omitempty"`
	Experimental bool   `json:"experimental,omitempty"`
	Detail       string `json:"detail,omitempty"` // what was found, or what is missing
	Device       string `json:"device,omitempty"`
}

// Abilities tells what a scan with this configuration does, what it could do,
// and what is missing here. It asks installed programs for their version at
// most. It loads no model, reads no file of a person, and uses no network.
func (e *Engine) Abilities(ctx context.Context, c Config) ([]Ability, error) {
	if _, err := e.Analysis(c); err != nil {
		return nil, err
	}
	out := []Ability{}
	for _, id := range []string{AbleNames, AbleText, AbleCopies, AbleRelated, AbleVersions, AbleCollections} {
		out = append(out, Ability{ID: id, Standing: StandAlways, On: true})
	}
	out = append(out, Ability{ID: AblePictures, Standing: StandReady, On: c.Job.ComparePictures})

	// Every part is looked for as if it were wanted.
	all := c
	all.Preferences.Without, all.Job.Require = nil, nil
	if all.Preferences.Profile == app.Fast {
		all.Preferences.Profile = app.Balanced
	}
	all.Preferences.Propose = app.ProposeGuesses
	s, err := e.Analysis(all)
	if err != nil {
		return nil, err
	}
	found := map[app.Part]app.Component{}
	for _, x := range s.Inspect(ctx) {
		found[x.Part] = x
	}
	mine, err := e.Analysis(c)
	if err != nil {
		return nil, err
	}
	on := func(p app.Part) bool { return !slices.Contains(c.Preferences.Without, p) }
	for _, x := range []struct {
		id    string
		part  app.Part
		model bool
		on    bool
	}{
		{AbleOCR, app.PartOCR, false, on(app.PartOCR)},
		{AblePages, app.PartPages, false, on(app.PartPages) && on(app.PartOCR)},
		{AbleLabels, app.PartLabels, true, on(app.PartLabels)},
		{AbleDescribe, app.PartDescribe, true, on(app.PartDescribe)},
	} {
		f := found[x.part]
		a := Ability{ID: x.id, Standing: StandReady, On: x.on, Detail: f.Detail, Device: f.Device}
		if f.State != "ready" {
			a.Standing, a.Device = StandMissing, ""
			if x.model {
				a.Standing = StandModel
			}
		}
		if x.part == app.PartDescribe {
			a.Depth = mine.Effort.Describe == reason.Never
			a.On = a.On && !a.Depth
		}
		out = append(out, a)
	}
	return append(out,
		Ability{ID: AbleRecover, Standing: StandReady, On: c.Job.RecoverDamaged},
		Ability{ID: AbleTransactions, Standing: StandReady, On: c.Experiments.Transactions, Experimental: true},
		Ability{ID: AbleIdentifying, Standing: StandReady, On: c.Experiments.Identifying, Experimental: true}), nil
}

// Reader is a process that opens files of a person during a scan.
type Reader struct {
	Name string `json:"name"`
	// Contained means that the system keeps it from everything but its file.
	// Limits of time and memory are not that.
	Contained bool `json:"contained"`
}

// Readers lists what opens files in a scan with this configuration. None is
// contained so far: containment exists for previews alone, see docs/m8e2.md.
// Whoever asks for contained work must not be given these without a word.
func Readers(c Config) []Reader {
	out := []Reader{{Name: "this program itself, for checksums"}, {Name: "formats, text and metadata"}, {Name: "pictures"}, {Name: "inside documents and archives"}, {Name: "text for comparison"}}
	on := func(p app.Part) bool { return !slices.Contains(c.Preferences.Without, p) }
	add := func(yes bool, name string) {
		if yes {
			out = append(out, Reader{Name: name})
		}
	}
	add(c.Job.ComparePictures, "pictures for comparison")
	add(on(app.PartOCR), "text recognition (Tesseract)")
	add(on(app.PartOCR) && on(app.PartPages), "pages of scanned PDFs (Poppler)")
	add(on(app.PartLabels), "picture labels (local model)")
	add(on(app.PartDescribe) && c.Preferences.Profile != app.Fast, "picture descriptions (local model)")
	add(c.Job.RecoverDamaged, "parts of damaged files")
	return out
}

// Containing says whether a person asked for contained mode.
func Containing() bool { return contain.Enabled() }
