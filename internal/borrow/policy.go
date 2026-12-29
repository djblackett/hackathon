// Package borrow decides what one file's evidence may say about another file
// that relate found to be related, and proposes names from it. It works on
// finished reports: it opens no file, starts no program and uses no network,
// and a test enforces that.
//
// Evidence is borrowed, never a file name. Every borrowed statement crosses one
// relation at most, is marked with its origin, and never raises confidence.
package borrow

import (
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// Version names the rules below. It changes when the same reports would give
// other names.
const Version = "borrow-1"

// rule is what one kind of relation justifies.
type rule struct {
	// verified relations rest on an equality that was checked completely. Their
	// evidence may be proposed. That of all others is only an alternative.
	verified bool
	// from lists the channels of the source whose statements hold for the target
	// as well, and maybe those that may hold.
	from, maybe []evidence.Channel
	// exact keeps numbers, dates and ids. They are what tells versions and
	// copies of a form apart, so nothing uncertain may carry them.
	exact bool
	least naming.Level // of the source's name
	// word marks an unverified name, after "possible".
	word string
	// shown wants something in the target itself that shows the same subject.
	shown bool
	limit string // what the name does not say
}

const (
	content    = evidence.ChannelContent
	stored     = evidence.ChannelStored
	recognised = evidence.ChannelRecognised
	seen       = evidence.ChannelSeen
)

var everything = []evidence.Channel{content, stored, recognised, seen}

// equalities are the relations whose members all share one thing, so that any
// of them can stand for the others.
var equalities = map[relate.Type]rule{
	relate.SameContent: {verified: true, from: everything, exact: true, least: naming.Category,
		limit: "equal bytes say nothing about names, folders and times outside the files"},
	relate.SamePixels: {verified: true, from: []evidence.Channel{seen, recognised}, exact: true, least: naming.Category,
		limit: "only what the picture shows was taken over; date, place, camera and author can differ between the files"},
	relate.SameText: {verified: true, from: []evidence.Channel{content}, maybe: []evidence.Channel{stored}, exact: true, least: naming.Descriptive, word: "copy",
		limit: "equal words say nothing about pictures, layout and stored details, which can differ"},
}

// readings are the uncertain relations that may lend, by what relate reads
// into them. All others lend nothing, see refusals.
var readings = map[string]rule{
	"cut-off": {from: everything, least: naming.Descriptive, word: "cut-off copy",
		limit: "the longer file can be a later edit that begins the same way"},
	"damaged-copy": {from: everything, least: naming.Descriptive, word: "damaged copy",
		limit: "the other file can be damaged too, or a later edit"},
	"fragment": {from: everything, least: naming.Descriptive, word: "fragment",
		limit: "a whole file packed into a larger one looks the same"},
	"converted": {from: []evidence.Channel{content}, least: naming.Descriptive, word: "copy",
		limit: "a small edit saved in another format looks the same"},
	"revised":  versionRule,
	"versions": versionRule,
	"extracted": {from: []evidence.Channel{content, stored}, least: naming.Descriptive, word: "pages",
		limit: "both can come from a third document"},
	"part-of": {from: []evidence.Channel{content}, least: naming.Descriptive, word: "part",
		limit: "an earlier draft looks the same as a part"},
	"picture-of": {from: []evidence.Channel{content, stored}, least: naming.Descriptive, word: "picture",
		limit: "the picture may show another version that is not here"},
	"saved-again": {from: []evidence.Channel{seen}, least: naming.Category, word: "copy",
		limit: "a second photograph from the same spot looks the same"},
	"same-page": {from: []evidence.Channel{recognised}, least: naming.Descriptive, word: "copy",
		limit: "a changed word may not be visible, so this can be another revision"},
	"damaged-picture": {from: []evidence.Channel{seen, recognised}, least: naming.Descriptive, word: "damaged copy",
		limit: "what is missing was not seen and may have been different"},
	"cropped": {from: []evidence.Channel{seen}, least: naming.Descriptive, word: "crop", shown: true,
		limit: "the crop need not show all that the name says"},
}

var versionRule = rule{from: []evidence.Channel{content, stored}, least: naming.Descriptive, word: "version",
	limit: "version numbers and dates of the other document were not taken over"}

// refusals say why a relation lends nothing, by reading or else by type.
var refusals = map[string]string{
	"common-source":  "both files are damaged, and the file they may come from is not here",
	"related":        "equal parts alone do not say that two files are about the same thing",
	"same-template":  "documents of one form share its wording and not their subject",
	"quotation":      "a common passage stands in many unrelated documents",
	"other-document": "each states another number as its own, so they are two documents",
	"unclear":        "the relation fits more than one explanation",
	"separate-shots": "two photographs can show different moments and subjects",
	"same-layout":    "pages that look alike can be different documents",
	"one-place":      "what differs may be the subject",
	"changed":        "what differs may be the subject",
	"variant":        "pictures in other colours can mean something else",

	string(relate.Holds):          "a file inside another has a subject of its own",
	string(relate.Lists):          "a list of checksums is not about what the files contain",
	string(relate.Describes):      "a sidecar is matched by stored ids, which can be copied or forged",
	string(relate.PreviewOf):      "a preview is matched by stored details, which can fit by chance",
	string(relate.DerivedFrom):    "a derived file can show something else",
	string(relate.Mentions):       "only a file name fits",
	string(relate.RefersTo):       "a reference connects two documents that are about different things",
	string(relate.SaysNewer):      "a reference connects two documents, and the newer one can have another title",
	string(relate.SaysAmend):      "an amendment is another document than what it changes",
	string(relate.PrefixOf):       "the shorter file is complete in itself or too short to be read as cut off",
	string(relate.PaddedOf):       "the shorter file is complete in itself or too short to be read as cut off",
	string(relate.OverlapsText):   "some common text does not make one document of two",
	string(relate.TextWithin):     "some common text does not make one document of two",
	string(relate.SharesPassage):  "a common passage stands in many unrelated documents",
	string(relate.PagesOf):        "equal pages alone do not say where they come from",
	string(relate.LooksLike):      "pictures that look alike can show different subjects",
	string(relate.ShowsPart):      "a part need not show the subject of the whole",
	string(relate.SharesSegments): "equal parts alone do not say that two files are about the same thing",
}

const (
	whySeveral = "several different files fit equally well, and nothing decides between them"
	whyBody    = "the common text does not include the beginning of the longer one, where its title stands"
	whyContra  = "the documents contradict one another about what they are"
	whyShort   = "so little is equal that it can be chance"
	whyWeak    = "the counterpart has no well supported name that this relation lets cross"
)
