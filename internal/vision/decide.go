package vision

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// score rates every concept from 0 to 1. Three numbers matter:
//
//	near    similarity of the best match in the concept's branch
//	lift    how far that is above what an average picture scores
//	margin  how far it is above the best unrelated concept of the same facet
//
// The weights were fitted on labelled tuning pictures. A broader concept never
// scores below a narrower one. evaluation/vision/decide.py is the same code.
func (p *pack) score(vector []float32) ([]float64, error) {
	if len(vector) != p.Dimension {
		return nil, errors.New("the model returned a vector of the wrong size")
	}
	v := slices.Clone(vector)
	if !normalise(v) {
		return nil, errors.New("the model returned an unusable vector")
	}
	n := len(p.Concepts)
	similar, near, out := make([]float64, n), make([]float64, n), make([]float64, n)
	for i, u := range p.unit {
		sum := float32(0)
		for k, x := range u {
			sum += x * v[k]
		}
		similar[i] = float64(sum)
	}
	for i, c := range p.Concepts {
		lift, rival := math.Inf(-1), math.Inf(-1)
		near[i] = math.Inf(-1)
		for _, j := range c.below {
			near[i] = max(near[i], similar[j])
			lift = max(lift, similar[j]-p.Background[j])
		}
		for _, j := range c.rival {
			rival = max(rival, similar[j])
		}
		if len(c.rival) == 0 {
			rival = 0
		}
		w := p.Weights
		out[i] = 1 / (1 + math.Exp(-(w[0] + 100*(w[1]*near[i]+w[2]*lift+w[3]*(near[i]-rival)))))
	}
	// Lift has a small negative weight, so make the promise above exact.
	for i, c := range p.Concepts {
		for _, a := range c.above {
			out[a] = max(out[a], out[i])
		}
	}
	return out, nil
}

// best returns the facet's best leaf and its narrowest accepted ancestor,
// which is -1 when even the broadest one is doubtful.
func (p *pack) best(scores []float64, facet string, least float64) (leaf, accepted int) {
	leaf, accepted = -1, -1
	for i, c := range p.Concepts {
		if c.Facet == facet && c.leaf() && (leaf < 0 || scores[i] > scores[leaf]) {
			leaf = i
		}
	}
	if leaf < 0 {
		return
	}
	for _, i := range p.Concepts[leaf].above {
		if scores[i] >= least {
			return leaf, i
		}
	}
	return
}

// depicts reports whether the picture shows a place or thing. A chart or a
// page of text does not. Content is kept unless such a medium clearly leads.
func (p *pack) depicts(scores []float64) bool {
	const doubt = .2
	shows, other := 0.0, 0.0
	for i, c := range p.Concepts {
		if c.Facet == "medium" && c.leaf() {
			if c.Depicts {
				shows = max(shows, scores[i])
			} else {
				other = max(other, scores[i])
			}
		}
	}
	return shows >= other-doubt
}

// repeats reports that a scene already implies the subject, as a swimming pool
// implies swimming and a bedroom a bed.
func repeats(subject, scene string) bool {
	for s := range strings.FieldsSeq(subject) {
		if !slices.ContainsFunc(strings.Fields(scene), func(w string) bool { return strings.HasPrefix(w, s) }) {
			return false
		}
	}
	return true
}

const maxLabels = 8

var facetKind = map[string]string{"medium": evidence.InferCategory, "subject": evidence.InferObject, "scene": evidence.InferScene}

// judge turns scores into labels and a description, or abstains.
func (p *pack) judge(scores []float64, v *evidence.Visual) {
	order := make([]int, 0, 16)
	for i, c := range p.Concepts {
		// Only the narrowest accepted concept of a branch is listed.
		narrower := slices.ContainsFunc(c.below, func(j int) bool { return j != i && scores[j] >= p.List })
		if scores[i] >= p.List && !narrower {
			order = append(order, i)
		}
	}
	slices.SortStableFunc(order, func(a, b int) int {
		if scores[a] > scores[b] {
			return -1
		} else if scores[a] < scores[b] {
			return 1
		}
		return 0
	})
	for _, i := range order[:min(len(order), maxLabels)] {
		c := p.Concepts[i]
		var basis []string
		for _, j := range c.above[1:] {
			basis = append(basis, "is "+p.Concepts[j].Name)
		}
		v.Inferences = append(v.Inferences, evidence.Inference{Producer: v.Producer, Kind: facetKind[c.Facet], Label: c.Name, Score: round(scores[i]), Basis: basis})
	}

	_, medium := p.best(scores, "medium", p.Say)
	var parts []int
	if p.depicts(scores) {
		for _, facet := range []string{"subject", "scene"} {
			if _, i := p.best(scores, facet, p.Say); i >= 0 {
				parts = append(parts, i)
			}
		}
		if len(parts) == 2 && repeats(p.Concepts[parts[0]].Name, p.Concepts[parts[1]].Name) {
			parts = parts[1:]
		}
	} else {
		v.Notes = append(v.Notes, "content is not described for this kind of picture")
	}
	if medium >= 0 {
		parts = append(parts, medium)
	}
	parts = slices.DeleteFunc(parts, func(i int) bool { return p.Concepts[i].Use == "silent" })
	if specific := slices.DeleteFunc(slices.Clone(parts), func(i int) bool { return p.Concepts[i].Use == "broad" }); len(specific) > 0 {
		parts = specific
	}
	var said []string
	v.Certainty = 0
	for k, i := range parts {
		said = append(said, p.Concepts[i].Name)
		if k == 0 || scores[i] < v.Certainty {
			v.Certainty = round(scores[i])
		}
	}
	v.Description = strings.Join(said, " ")
	switch len(parts) {
	case 0:
		v.Grade, v.Outcome, v.Reason = "", evidence.ReadAbandoned, "nothing in the vocabulary stood out"
		if len(order) > 0 {
			v.Reason = fmt.Sprintf("no label that says something reached %.2f", p.Say)
		}
	case 1:
		v.Grade, v.Outcome, v.Reason = evidence.VisualGeneric, evidence.ReadText, "one label was convincing"
	default:
		v.Grade, v.Outcome, v.Reason = evidence.VisualDescriptive, evidence.ReadText, "several independent labels were convincing"
	}
}

func round(x float64) float64 { return math.Round(x*100) / 100 }

// disagreements compares the model with what was measured. Agreement is not
// proof, so only conflicts are recorded.
func disagreements(a evidence.ImageAnalysis, found []evidence.Inference) []string {
	at := slices.IndexFunc(found, func(i evidence.Inference) bool { return i.Kind == evidence.InferCategory })
	if at < 0 {
		return nil
	}
	seen := found[at]
	flat := seen.Label == "document page" || slices.Contains(seen.Basis, "is document page") || slices.Contains(seen.Basis, "is screenshot")
	var out []string
	for _, m := range a.Inferred {
		if m.Kind == evidence.InferCategory && (m.Label == "photographic" && flat || m.Label != "photographic" && seen.Label == "photo") {
			out = append(out, fmt.Sprintf("measurements suggest %s but the model suggests %s", m.Label, seen.Label))
		}
	}
	return out
}
