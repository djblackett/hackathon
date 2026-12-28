package ocr

import (
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// row is one recognised line of a page 1000 wide. Every word is certain.
func row(text string, x, y, height float64) line {
	l := line{text: text, x0: x, y0: y, x1: x + height*0.55*float64(len(text)), y1: y + height, height: height, confidence: 96}
	word := ""
	for _, r := range text + " " {
		if r != ' ' {
			word += string(r)
			continue
		}
		if word != "" {
			l.words++
			if trusted(word, l.confidence) {
				l.trusted++
			}
			word = ""
		}
	}
	return l
}

func body(y float64) []line {
	return []line{
		row("The committee met in March to compare the measurements with earlier years", 60, y, 20),
		row("and agreed which of the repairs should come first during the summer months", 60, y+30, 20),
		row("because the budget covers only two of them before the autumn storms arrive.", 60, y+60, 20),
		row("Costs were checked against three quotations and will be reviewed again soon.", 60, y+90, 20),
	}
}

func TestLayoutFindsTheSubject(t *testing.T) {
	for _, c := range []struct {
		name string
		top  []line
		want string
	}{
		{"largest line", []line{row("Harbour Dredging Survey", 60, 60, 40)}, "Harbour Dredging Survey"},
		{"not an instruction above it", []line{row("Please return by Friday", 60, 40, 30), row("Orchard Irrigation Plan", 60, 140, 34)}, "Orchard Irrigation Plan"},
		{"a wrapped title is one phrase", []line{row("Allotment Water Budget and", 60, 60, 40), row("Irrigation Schedule", 60, 108, 40)}, "Allotment Water Budget and Irrigation Schedule"},
		{"a declared subject", []line{row("Dear members of the council", 60, 60, 20), row("Subject: Playground Resurfacing Proposal", 60, 120, 20)}, "Playground Resurfacing Proposal"},
	} {
		found := layout(append(c.top, body(400)...), "test", 1, affine{1, 0, 0, 0, 1, 0}, false)
		if len(found) == 0 || found[0].Text != c.want {
			t.Errorf("%s: %+v", c.name, found)
			continue
		}
		i := found[0]
		if i.Channel != evidence.ChannelRecognised || i.Origin != evidence.OriginInferred || i.Measure == "" || i.Method != Version || i.Place == nil || i.Place.Page != 1 || len(i.Why) == 0 {
			t.Errorf("%s: incomplete provenance %+v", c.name, i)
		}
	}
}

func TestLayoutDetails(t *testing.T) {
	page := append([]line{
		row("Seaview Hardware Ltd", 60, 40, 30), row("RECEIPT", 60, 100, 24),
		row("Date: 2019-07-10", 60, 160, 20), row("Reference: BR-3037", 60, 200, 20),
	}, body(400)...)
	got := map[evidence.Role]string{}
	for _, i := range layout(page, "test", 1, affine{1, 0, 0, 0, 1, 0}, false) {
		if i.Role != evidence.RoleHeading && i.Role != evidence.RoleTitle {
			got[i.Role] = i.Text
		}
	}
	for role, want := range map[evidence.Role]string{evidence.RoleEntity: "Seaview Hardware Ltd", evidence.RoleLabel: "receipt", evidence.RoleDate: "2019-07-10", evidence.RoleIdentifier: "BR-3037"} {
		if got[role] != want {
			t.Errorf("%s: %q, want %q", role, got[role], want)
		}
	}
}

func TestLayoutDoubtsDamagedPages(t *testing.T) {
	page := append([]line{row("Harbour Dredging Survey", 60, 60, 40)}, body(400)...)
	for _, i := range layout(page, "test", 1, affine{1, 0, 0, 0, 1, 0}, true) {
		if i.Strength == evidence.Strong && i.Role == evidence.RoleTitle || !i.Partial {
			t.Errorf("%+v", i)
		}
	}
	if got := layout(nil, "test", 1, affine{}, false); got != nil {
		t.Errorf("an empty page gave %+v", got)
	}
}
