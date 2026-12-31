package app

import (
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// Compacted is a Combination that states every offer once, in Offers. The files
// name them by their place in it. Nothing is left out.
type Compacted struct {
	Schema     string               `json:"schema"`
	Note       string               `json:"note"`
	Rules      map[string]string    `json:"rules"`
	Analyses   []Source             `json:"analyses"`
	Relations  *Source              `json:"relations,omitempty"`
	Complete   bool                 `json:"complete"`
	Incomplete []string             `json:"incomplete,omitempty"`
	Gains      Gains                `json:"summary"`
	Offers     []*evidence.Borrowed `json:"offers"`
	Files      []CompactedFile      `json:"files"`
	Others     []RelatedFile        `json:"others"`
	Left       []relate.Gap         `json:"left,omitempty"`
	Millis     int64                `json:"millis"`
}

// CompactedFile is a CombinedFile whose offers are numbers.
type CompactedFile struct {
	CombinedFile
	Borrowed []int `json:"borrowed,omitempty"`
}

// Compact returns the smaller form. Thousands of files can be offered the same
// few names with the same evidence.
func (c *Combination) Compact() Compacted {
	out := Compacted{Schema: CompactSchema, Note: c.Note, Rules: c.Rules, Analyses: c.Analyses, Relations: c.Relations, Complete: c.Complete, Incomplete: c.Incomplete,
		Gains: c.Gains, Offers: []*evidence.Borrowed{}, Files: make([]CompactedFile, len(c.Files)), Others: c.Others, Left: c.Left, Millis: c.Millis}
	at := map[*evidence.Borrowed]int{}
	for i, f := range c.Files {
		x := CompactedFile{CombinedFile: f}
		for _, b := range f.Borrowed {
			n, ok := at[b]
			if !ok {
				n = len(out.Offers)
				at[b], out.Offers = n, append(out.Offers, b)
			}
			x.Borrowed = append(x.Borrowed, n)
		}
		out.Files[i] = x
	}
	return out
}

// CombinedHead is what a report of combine says besides its files.
type CombinedHead struct {
	Schema     string
	Complete   bool
	Incomplete []string
	Gains      Gains
}
