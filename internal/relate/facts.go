package relate

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Facts is what a document says about itself and about other documents. Ids
// and organisations are hashes made with a secret key, see package docfacts.
// Short ids are easy to guess for somebody who has the key, so this is private
// like a signature and never reported.
type Facts struct {
	Scheme string `json:"scheme"`
	Key    string `json:"key"` // which key was used, not the key

	Kind   string     `json:"kind,omitempty"`   // invoice, report and so on, as its title says
	Issuer uint64     `json:"issuer,omitempty"` // the organisation that issued it, 0 when unknown
	Orgs   []uint64   `json:"orgs,omitempty"`   // organisations it names, ascending
	IDs    []StatedID `json:"ids,omitempty"`
	// Rivals is set when it states two different ids of its own of one type.
	Rivals bool `json:"rivals,omitempty"`
	// Dropped counts ids beyond the limit for one document.
	Dropped int `json:"dropped,omitempty"`
	// Withheld is set when something here may be a personal or otherwise
	// sensitive number. Such a record is used for one run and never kept.
	Withheld bool `json:"withheld,omitempty"`

	Versions []Stamp `json:"versions,omitempty"` // of this document
	Replaces []Stamp `json:"replaces,omitempty"` // versions of itself that it says it replaces
	History  []Stamp `json:"history,omitempty"`  // from its table of versions
	Dates    []Day   `json:"dates,omitempty"`    // of issue or revision
	Status   uint8   `json:"status,omitempty"`   // see Draft

	// Letters are sums over all letters, and Numbers over all numbers of two
	// and more digits, so that neither order nor word breaks matter. A second
	// value leaves a title page out. Small counts the numbers 0 to 9.
	Letters []uint64   `json:"letters,omitempty"`
	Numbers uint64     `json:"numbers,omitempty"`
	Small   [10]uint16 `json:"small"`

	// Pages are hashes of the words of each page, 0 for one with few words.
	Pages []uint64 `json:"pages,omitempty"`

	// What the file stores beside the text.
	Saved   int64    `json:"saved,omitempty"`   // seconds since 1970
	Edits   int      `json:"edits,omitempty"`   // how often it was saved
	Marks   []uint64 `json:"marks,omitempty"`   // ids of editing sessions, ascending
	Earlier []string `json:"earlier,omitempty"` // SHA-256 of earlier states of a PDF inside it

	Recognised bool `json:"recognised,omitempty"`
	Whole      bool `json:"whole"` // all of the text was read
}

// StatedID is one labelled id.
type StatedID struct {
	Type  IDType `json:"type"`
	Value uint64 `json:"value"`
	Role  Role   `json:"role"`
	Verb  Verb   `json:"verb,omitempty"` // of a reference
	At    string `json:"at"`             // title block or text
	// Weak ids are so short that unrelated documents often share them.
	Weak bool `json:"weak,omitempty"`
}

// IDType is what a label says about an id. Ids of two types are never equal.
type IDType string

const (
	IDInvoice     IDType = "invoice"
	IDPurchase    IDType = "purchase order"
	IDOrder       IDType = "order"
	IDDelivery    IDType = "delivery"
	IDQuote       IDType = "quotation"
	IDReceipt     IDType = "receipt"
	IDCredit      IDType = "credit note"
	IDContract    IDType = "contract"
	IDReport      IDType = "report"
	IDDocument    IDType = "document"
	IDPublication IDType = "publication"
	IDReference   IDType = "reference" // a label that does not say of what
	IDProject     IDType = "project"
	IDProduct     IDType = "product"
	IDCase        IDType = "case"        // may be about a person, so never kept
	IDTransaction IDType = "transaction" // may be about an account, so never kept
)

// Context reports an id that many documents share by its nature, so that none
// of them is the one it means.
func (t IDType) Context() bool { return t == IDProject || t == IDProduct }

// Role says whose id it is.
type Role uint8

const (
	Unsure Role = iota // the document does not show whether the id is its own
	Own
	Refers
)

// Verb is what a document says it does to another one.
type Verb uint8

const (
	Names Verb = iota
	Replaces
	Amends
	ReplacedBy
)

// Stamp is a stated version. Only stamps of one class and scheme have an order.
type Stamp struct {
	Class  string `json:"class"`  // version, revision, edition or draft
	Number []int  `json:"number"` // 3.2 is 3, 2 and C is -3
}

// String is how the document would say it: "version 3.2" or "revision C".
func (s Stamp) String() string {
	if len(s.Number) == 0 {
		return ""
	}
	var parts []string
	for i, n := range s.Number {
		if i == 0 && n < 0 {
			if n < -26 {
				return ""
			}
			parts = append(parts, string(rune('A'-n-1)))
			continue
		}
		parts = append(parts, strconv.Itoa(n))
	}
	return s.Class + " " + strings.Join(parts, ".")
}

func (s Stamp) comparable(t Stamp) bool {
	return s.Class == t.Class && len(s.Number) > 0 && len(t.Number) > 0 && (s.Number[0] < 0) == (t.Number[0] < 0)
}

// before compares stamps that are comparable. 3 and 3.0 are equal.
func (s Stamp) compare(t Stamp) int {
	a, b := slices.Clone(s.Number), slices.Clone(t.Number)
	for len(a) < len(b) {
		a = append(a, 0)
	}
	for len(b) < len(a) {
		b = append(b, 0)
	}
	if a[0] < 0 {
		a, b = b, a
	}
	return slices.Compare(a, b)
}

// Day is a stated date. Day is 0 when only the month is known.
type Day struct {
	Label string `json:"label"` // issued or revised
	Year  int    `json:"year"`
	Month int    `json:"month"`
	Day   int    `json:"day,omitempty"`
}

// String leaves out a day that is not known.
func (d Day) String() string {
	if d.Day == 0 {
		return fmt.Sprintf("%04d-%02d", d.Year, d.Month)
	}
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day)
}

// compare returns 0 when the order is not known.
func (d Day) compare(e Day) int {
	a, b := []int{d.Year, d.Month, d.Day}, []int{e.Year, e.Month, e.Day}
	if d.Day == 0 || e.Day == 0 {
		a, b = a[:2], b[:2]
	}
	return slices.Compare(a, b)
}

// What a title block says about the state of a document.
const (
	Draft   uint8 = 1
	Revised uint8 = 2
	Final   uint8 = 3
)

// idMemory is what one id costs, with its places in the index.
const idMemory = 112

// Thin lowers a record to a size by leaving ids out, those of the document
// itself last. What is left out is counted.
func (s *Facts) Thin(most int64) {
	if over := s.Size() - most; over > 0 {
		s.Marks, s.Pages = nil, slices.Clone(s.Pages[:min(len(s.Pages), int(most/32))])
		if over = s.Size() - most; over > 0 {
			n := max(0, len(s.IDs)-int((over+idMemory-1)/idMemory))
			s.Dropped += len(s.IDs) - n
			s.IDs = slices.Clone(s.IDs[:n])
		}
	}
}

// Size is roughly what a record holds in memory.
func (s *Facts) Size() int64 {
	const fixed, id, stamp, sum = 560, idMemory, 64, 80 // sizes of the types on 64-bit systems
	return int64(fixed + 8*(len(s.Orgs)+len(s.Letters)+len(s.Pages)+len(s.Marks)) + id*len(s.IDs) + sum*len(s.Earlier) + stamp*(len(s.Versions)+len(s.Replaces)+len(s.History)+len(s.Dates)))
}

// Comparable reports whether two records were made by the same rules and key.
func (s *Facts) Comparable(t *Facts) bool { return s.Scheme == t.Scheme && s.Key == t.Key }
