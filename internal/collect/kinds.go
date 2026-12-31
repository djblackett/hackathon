// Package collect turns the relations of finished reports into collections that
// a person can review, applies the person's decisions, and proposes folders. It
// opens no file, starts no program and uses no network, and a test enforces that.
//
// Every kind of collection rests on one kind of relation and has its own rule
// for who belongs. Nothing passes from one kind to another, so a logo, a form or
// a licence text cannot join what is otherwise unrelated. Being in a collection
// is no evidence for anything.
package collect

import "github.com/djblackett/bootdev-hackathon/internal/relate"

// Version names the rules below. It changes when the same reports would give
// other collections.
const Version = "collect-1"

// Kind is the reason why a collection exists.
type Kind string

const (
	Files       Kind = "equal-files"
	Pixels      Kind = "equal-pictures"
	Text        Kind = "equal-text"
	Versions    Kind = "versions"
	Renditions  Kind = "renditions"
	Damaged     Kind = "damaged"
	Siblings    Kind = "damaged-siblings"
	Pictures    Kind = "pictures"
	Embedded    Kind = "embedded"
	References  Kind = "references"
	Project     Kind = "stated-project"
	Transaction Kind = "transaction"
	Manual      Kind = "manual"
)

// Kinds in the order of a listing.
var Kinds = []Kind{Project, Transaction, Versions, Renditions, Damaged, Siblings, Pictures, Embedded, References, Text, Pixels, Files}

type rule struct {
	why, limit string
	// single kinds describe one content, so its own title names the collection.
	// The others need a title that several independent members state.
	single bool
	// exclusive kinds should hold a file once. One that fits two is undecided.
	exclusive bool
	// rank orders kinds for a folder, the lowest first. 0 suggests no folder.
	rank int
}

var rules = map[Kind]rule{
	Manual:      {why: "a person put these together", rank: 1},
	Project:     {why: "all of them state one project number and name one organisation", limit: "a number can be mistyped or reused, and nothing else was compared", rank: 2},
	Transaction: {why: "they name each other's order, invoice or delivery number, and a common organisation", limit: "numbers can be mistyped, forged or used twice; tested on made-up papers only", exclusive: true, rank: 3},
	Versions:    {why: "each has much of its text in common with the first one", limit: "copies of one form with few differing values can look like versions", exclusive: true, rank: 4},
	Renditions:  {why: "each is a part, a picture, a preview or another format of one document", limit: "both can come from a third document", single: true, exclusive: true, rank: 5},
	Damaged:     {why: "each seems to be a damaged, cut-off or partial copy of one file", limit: "a later edit that begins the same way looks the same", single: true, exclusive: true},
	Siblings:    {why: "all of them are damaged, and they may come from one file that is not here", limit: "that common source is a guess, and nothing here is intact"},
	Pictures:    {why: "each looks like one picture that was saved again, or a part of it", limit: "a second photograph from the same spot looks the same", single: true, exclusive: true, rank: 6},
	Embedded:    {why: "one file holds the others, byte for byte", limit: "this does not say which came first, or that they belong to one project", single: true, rank: 7},
	References:  {why: "each names the number of one document, or says that it replaces or changes it", limit: "a reference does not make two documents one subject", single: true},
	Text:        {why: "all have the same words in the same order", limit: "pictures, layout, tables and stored details can differ", single: true, exclusive: true, rank: 8},
	Pixels:      {why: "every pixel is equal at full size", limit: "stored dates, places and colour profiles can differ", single: true, exclusive: true},
	Files:       {why: "all have the same bytes", limit: "this does not say which one is the original or which one to keep", single: true, exclusive: true},
}

// Why and Limit explain a kind.
func (k Kind) Why() string   { return rules[k].why }
func (k Kind) Limit() string { return rules[k].limit }

const (
	mostHolders   = 5  // unrelated files that hold a component before it says nothing
	mostReferrers = 20 // documents that refer to one before it says nothing
	mostInDeal    = 40 // documents of one transaction
	mostNumbers   = 3  // shared numbers of one file before it is a list of them
	fewBytes      = 32
	mostListed    = 20 // files listed of common material
)

// readings places a relation that relate could interpret. The second file of
// the relation is the one that the others are compared with.
var readings = map[string]Kind{
	"cut-off": Damaged, "damaged-copy": Damaged, "fragment": Damaged, "damaged-picture": Damaged,
	"common-source": Siblings,
	"converted":     Renditions, "extracted": Renditions, "part-of": Renditions, "picture-of": Renditions,
	"revised": Versions, "versions": Versions,
	"saved-again": Pictures, "same-page": Pictures, "cropped": Pictures,
}

// types places relations that need no reading.
var types = map[relate.Type]Kind{
	relate.Describes: Renditions, relate.PreviewOf: Renditions, relate.DerivedFrom: Renditions,
	relate.RefersTo: References, relate.SaysNewer: References, relate.SaysAmend: References,
	relate.SameText: Text, relate.PagesOf: Renditions,
}

func strength(s relate.Strength) int {
	switch s {
	case relate.Proven:
		return 3
	case relate.Likely:
		return 2
	case relate.Possible:
		return 1
	}
	return 0
}
