// Command probe names the files of a recorded report with every method under
// comparison. It reads "recovername vision --ocr --always --json" on standard
// input, so all methods see exactly the same evidence. Evaluation only.
package main

import (
	"encoding/json"
	"io"
	"log"
	"os"
	"slices"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
)

type name struct {
	Base  string  `json:"base"`
	Class string  `json:"class"`
	From  string  `json:"from"`
	Rank  float64 `json:"rank"`

	Level      int           `json:"level,omitempty"`
	Confidence string        `json:"confidence,omitempty"`
	Parts      []naming.Part `json:"parts,omitempty"`
	Agreed     int           `json:"agreed,omitempty"`
	Conflicts  []string      `json:"conflicts,omitempty"`
}

type row struct {
	Path    string              `json:"path"`
	Methods map[string][]name   `json:"methods"`
	Actions map[string]string   `json:"actions"`
	Steps   map[string][]string `json:"steps"` // what each policy asked for, in order
	Millis  map[string]int64    `json:"millis"`
	Held    []string            `json:"held,omitempty"`
}

func unified(ev evidence.FileEvidence) ([]name, string) {
	r := naming.Unify(naming.FromRecovery(ev), 80, false)
	var out []name
	for _, p := range r.Pool {
		out = append(out, name{Base: p.Base, Class: string(p.Class), From: p.Support[0].Producer, Rank: p.Rank})
	}
	return out, r.Action
}

func fused(ev evidence.FileEvidence, goal naming.Goal) ([]name, naming.Fused) {
	r := naming.Fuse(naming.See(ev), naming.FuseOptions{Goal: goal, Mentions: vision.Mentions})
	var out []name
	for _, n := range r.Names {
		class := string(naming.Informative)
		if n.Level == naming.Category {
			class = string(naming.Generic)
		}
		out = append(out, name{Base: n.Base, Class: class, From: string(n.Parts[0].Channel), Rank: n.Merit, Level: int(n.Level), Confidence: n.Confidence, Parts: n.Parts, Agreed: len(n.Agreed), Conflicts: n.Conflicts})
	}
	return out, r
}

// fallback takes the first source that says anything, in a fixed order.
func fallback(native, read []name, v *evidence.Visual) []name {
	if len(native) > 0 {
		return native[:1]
	}
	if len(read) > 0 {
		return read[:1]
	}
	if v != nil && v.Description != "" {
		class := string(naming.Generic)
		if v.Grade == evidence.VisualDescriptive {
			class = string(naming.Informative)
		}
		return []name{{Base: strings.ReplaceAll(v.Description, " ", "-"), Class: class, From: v.Producer}}
	}
	return nil
}

// policies decide when to stop looking for evidence.
var policies = map[string]func(naming.Seen, naming.Fused) naming.Step{
	// The product: stop when the name is good enough.
	"enough": func(_ naming.Seen, f naming.Fused) naming.Step { return f.More.Step },
	// Stop as soon as anything can be suggested.
	"any": func(_ naming.Seen, f naming.Fused) naming.Step {
		if f.Suggested != "" {
			return naming.StepNone
		}
		return f.More.Step
	},
	// The same test of quality, but text comes before recognition.
	"read-first": func(s naming.Seen, f naming.Fused) naming.Step {
		if !s.Picture || naming.Enough(f) {
			return f.More.Step
		}
		if s.Reading == nil {
			return naming.StepRead
		}
		return naming.StepLook
	},
}

func without(ev evidence.FileEvidence, prefixes ...string) evidence.FileEvidence {
	ev.Facts = slices.DeleteFunc(slices.Clone(ev.Facts), func(f evidence.Fact) bool {
		return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(f.Producer, p) })
	})
	return ev
}

func main() {
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		log.Fatal(err)
	}
	var in struct{ Files []evidence.FileEvidence }
	if err := json.Unmarshal(raw, &in); err != nil {
		log.Fatal(err)
	}
	enc := json.NewEncoder(os.Stdout)
	for _, ev := range in.Files {
		r := row{Path: ev.Path, Methods: map[string][]name{}, Actions: map[string]string{}, Millis: map[string]int64{}, Steps: map[string][]string{}}
		put := func(m string, ev evidence.FileEvidence) { r.Methods[m], r.Actions[m] = unified(ev) }
		text := without(ev, "vision")
		text.Visual = nil
		bare := without(text, "ocr:", "pdf-text")
		bare.Reading = nil
		put("m3.5", bare)
		put("m4b1", text)
		if _, named := app.NamedWithoutVision(naming.FromRecovery(text), text.Reading); named || ev.Visual == nil {
			put("m4b2", text)
		} else {
			put("m4b2", ev)
		}
		r.Methods["fallback"] = fallback(r.Methods["m3.5"], r.Methods["m4b1"], ev.Visual)
		for _, g := range []naming.Goal{naming.GoalRecovery, naming.GoalDescriptive, naming.GoalSpecific} {
			names, f := fused(ev, g)
			m := "fusion"
			if g != naming.GoalRecovery {
				m += ":" + string(g)
			}
			r.Methods[m], r.Actions[m] = names, f.Suggested
			r.Held = f.Withheld
		}
		for policy, next := range policies {
			now, m := bare, "routed"
			if policy != "enough" {
				m += ":" + policy
			}
			steps := []string{}
			for {
				names, f := fused(now, naming.GoalRecovery)
				r.Methods[m], r.Actions[m] = names, f.Suggested
				step := next(naming.See(now), f)
				if step == naming.StepLook && ev.Visual != nil && now.Visual == nil {
					now.Visual = ev.Visual
				} else if step == naming.StepRead && ev.Reading != nil && now.Reading == nil {
					now.Reading, now.Facts = ev.Reading, without(ev, "vision").Facts
				} else {
					break
				}
				steps = append(steps, string(step))
			}
			r.Steps[policy] = steps
		}
		if ev.Reading != nil {
			r.Millis["read"] = ev.Reading.Millis
		}
		if ev.Visual != nil {
			r.Millis["look"] = ev.Visual.Millis
		}
		if err := enc.Encode(r); err != nil {
			log.Fatal(err)
		}
	}
}
