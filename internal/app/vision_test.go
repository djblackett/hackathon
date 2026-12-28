package app

import (
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
)

func TestRecognitionOnlyWhereNothingNamesThePicture(t *testing.T) {
	title := evidence.Fact{Producer: "image:xmp:title", Role: evidence.RoleTitle, Origin: evidence.OriginEmbedded, Text: "Lunenburg Dory Races", Reliability: 1}
	camera := evidence.Fact{Producer: "image:camera", Role: evidence.RoleLabel, Origin: evidence.OriginEmbedded, Text: "2024-05-01 Canon EOS", Reliability: 1}
	read := evidence.Fact{Producer: "ocr:test", Role: evidence.RoleTitle, Origin: evidence.OriginInferred, Text: "Harbour Lighting Review", Reliability: .9}
	page := &evidence.Reading{Outcome: evidence.ReadText, Trusted: 40}
	sign := &evidence.Reading{Outcome: evidence.ReadText, Trusted: 3}
	for _, c := range []struct {
		name    string
		facts   []evidence.Fact
		reading *evidence.Reading
		named   bool
	}{
		{"nothing", nil, nil, false},
		{"stored title", []evidence.Fact{title}, nil, true},
		{"camera label", []evidence.Fact{camera}, nil, false},
		{"a page of text", []evidence.Fact{read}, page, true},
		{"a few words", []evidence.Fact{read}, sign, false},
		{"title beside a few words", []evidence.Fact{read, title}, sign, true},
	} {
		in := naming.FromRecovery(evidence.FileEvidence{DetectedMIME: "image/jpeg", Facts: c.facts, Reading: c.reading})
		if why, named := NamedWithoutVision(in, c.reading); named != c.named || named != (why != "") {
			t.Errorf("%s: %q %t", c.name, why, named)
		}
	}
}
