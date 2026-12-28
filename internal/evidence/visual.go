package evidence

import (
	"cmp"
	"slices"
	"strings"
)

// Kinds of Inference. Producers added after OCR use these values, so that no
// consumer needs to know which model made a statement.
const (
	InferCategory = "category" // photo, drawing, screenshot, scan
	InferRegion   = "region"   // an area worth a closer look, such as "text"
	InferObject   = "object"
	InferScene    = "scene"
	InferDocument = "document" // invoice, letter, form
	InferCaption  = "caption"
)

// Embedding is a visual feature vector for grouping similar pictures. It never
// becomes a Fact, and two vectors compare only when Space is equal.
type Embedding struct {
	Producer string      `json:"producer"`
	Space    string      `json:"space"` // model and version that define the axes
	Vector   []float32   `json:"vector"`
	Page     int         `json:"page,omitempty"`
	Region   *[4]float64 `json:"region,omitempty"` // same frame as Inference.Region
}

// Visual is what one model reported about one picture, page or region. Zero-
// shot labels are ordinary inferences whose Basis lists the prompts compared.
type Visual struct {
	Producer   string      `json:"producer"`
	Outcome    ReadOutcome `json:"outcome"`
	Reason     string      `json:"reason"`
	Inferences []Inference `json:"inferences,omitempty"`
	Embeddings []Embedding `json:"embeddings,omitempty"`

	// Description joins the convincing labels of independent kinds. Certainty
	// is the score of the weakest one. Neither has been checked by a person.
	Description string      `json:"description,omitempty"`
	Grade       VisualGrade `json:"grade,omitempty"`
	Certainty   float64     `json:"certainty,omitempty"`
	Notes       []string    `json:"notes,omitempty"`
	Conflicts   []string    `json:"conflicts,omitempty"` // with other evidence

	Model      string `json:"model,omitempty"`      // file and start of its SHA-256
	Vocabulary string `json:"vocabulary,omitempty"` // version and start of its SHA-256
	Device     string `json:"device,omitempty"`
	Millis     int64  `json:"millis,omitempty"`
}

// VisualGrade tells how much a description narrows down the file.
type VisualGrade string

const (
	VisualDescriptive VisualGrade = "descriptive" // two or more kinds of label
	VisualGeneric     VisualGrade = "generic"     // one label, true of many files
)

// NamingFacts offers the description for review. A generic one is a label, so
// it ranks below anything that tells files apart.
func (v Visual) NamingFacts() []Fact {
	f := Fact{Producer: v.Producer, Origin: OriginInferred, Text: v.Description, Reliability: visualTrust * min(1, v.Certainty), Note: "recognised, not verified"}
	switch v.Grade {
	case VisualDescriptive:
		f.Role = RoleProposal
	case VisualGeneric:
		f.Role = RoleLabel
	default:
		return nil
	}
	return []Fact{f}
}

// maxVisualFacts and visualTrust keep recognition below anything that was read.
const (
	maxVisualFacts = 6
	visualTrust    = .5
)

// VisualFacts turns model output into weak naming evidence. A label says what
// a picture shows, not which picture it is, so only entities seen in it and
// captions can suggest a name, and always for review. Scores must already be
// calibrated to 0-1 by the producer; anything below least is dropped.
func VisualFacts(found []Inference, least float64) []Fact {
	found = slices.Clone(found)
	slices.SortStableFunc(found, func(a, b Inference) int { return cmp.Compare(b.Score, a.Score) })
	var out []Fact
	for _, i := range found {
		role := map[string]Role{InferObject: RoleEntity, InferCaption: RoleLine, InferScene: RoleLabel, InferDocument: RoleLabel}[i.Kind]
		text := strings.Join(strings.Fields(Clip(i.Label, 200)), " ")
		if role == "" || text == "" || !(i.Score >= least) || len(out) == maxVisualFacts {
			continue
		}
		if slices.ContainsFunc(out, func(f Fact) bool { return f.Role == role && strings.EqualFold(f.Text, text) }) {
			continue
		}
		out = append(out, Fact{Producer: i.Producer, Role: role, Origin: OriginInferred, Text: text, Reliability: visualTrust * min(1, i.Score)})
	}
	return out
}
