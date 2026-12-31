package naming

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// Seen is everything known about one file, however many steps have run.
type Seen struct {
	Input
	Reading *evidence.Reading
	Visual  *evidence.Visual
	Picture bool
	// Stored holds raw properties. Only a few dates are read from it here.
	Stored map[string]string
}

// See adapts saved recovery evidence.
func See(ev evidence.FileEvidence) Seen {
	return Seen{Input: FromRecovery(ev), Reading: ev.Reading, Visual: ev.Visual, Picture: strings.HasPrefix(ev.DetectedMIME, "image/") || ev.Visual != nil && ev.Visual.Outcome != "", Stored: ev.Metadata}
}

// items lists the evidence behind a fused name, with each source judged by its
// own rules. The strengths are not comparable numbers, only an order of trust.
func (s Seen) items() []evidence.Item {
	var out []evidence.Item
	for _, f := range s.Facts[:min(maxFacts, len(s.Facts))] {
		if strings.HasPrefix(f.Producer, "vision") || strings.HasPrefix(f.Producer, "ocr:") && s.Reading != nil && s.Reading.Layout != nil {
			continue // read below, with their own measures
		}
		out = append(out, itemOf(f))
	}
	if s.Reading != nil {
		for _, i := range s.Reading.Layout {
			if s.unmarked(i) {
				i.Strength = evidence.Weak
			}
			out = append(out, i)
		}
	}
	if v := s.Visual; v != nil {
		for _, i := range v.Inferences {
			role := map[string]evidence.Role{evidence.InferObject: evidence.RoleEntity, evidence.InferScene: evidence.RoleEntity, evidence.InferCategory: evidence.RoleLabel}[i.Kind]
			if role == "" {
				continue
			}
			strength := evidence.Weak
			if i.Score >= .9 {
				strength = evidence.Strong
			} else if i.Score >= .8 {
				strength = evidence.Fair
			}
			out = append(out, evidence.Item{
				Fact:    evidence.Fact{Producer: v.Producer, Role: role, Origin: evidence.OriginInferred, Text: i.Label, Note: i.Kind},
				Channel: evidence.ChannelSeen, Strength: strength, Measure: fmt.Sprintf("calibrated label score %.2f", i.Score), Merit: i.Score, Method: v.Model + " " + v.Vocabulary, Place: placeOf(i),
			})
		}
	}
	out = append(out, s.dates()...)
	for i := range out {
		if out[i].Unfit == "" {
			out[i].Unfit = s.unfit(out[i])
		}
	}
	return out
}

// unmarked reports words on a picture that nothing but their place speaks for.
// Some line is always the first, so that makes it legible and not a title.
func (s Seen) unmarked(i evidence.Item) bool {
	return s.Picture && len(i.Why) > 0 && (i.Role == evidence.RoleTitle || i.Role == evidence.RoleHeading) &&
		!slices.ContainsFunc(i.Why, func(w string) bool { return w != evidence.WhyTop && w != evidence.WhyNearTop })
}

func placeOf(i evidence.Inference) *evidence.Place {
	if i.Region == nil && i.Page == 0 {
		return nil
	}
	return &evidence.Place{Page: i.Page, Box: i.Region}
}

// itemOf judges a plain Fact by where it came from.
func itemOf(f evidence.Fact) evidence.Item {
	i := evidence.Item{Fact: f, Channel: evidence.ChannelContent, Strength: evidence.Fair}
	if f.Reliability > 0 {
		i.Measure = fmt.Sprintf("producer weight %.2f", f.Reliability)
	}
	switch f.Origin {
	case evidence.OriginEmbedded:
		i.Channel = evidence.ChannelStored
	case evidence.OriginFilesystem:
		i.Channel, i.Strength, i.Unfit = evidence.ChannelOutside, evidence.Weak, "recovery often invents or loses names and dates kept outside the file"
	case evidence.OriginComponent:
		i.Channel, i.Strength, i.Unfit = evidence.ChannelOutside, evidence.Weak, "it describes a file inside this one"
	case evidence.OriginInferred:
		i.Strength = evidence.Weak
		if strings.HasPrefix(f.Producer, "ocr") {
			i.Channel = evidence.ChannelRecognised
		}
	case evidence.OriginExtracted:
		if (f.Role == evidence.RoleTitle || f.Role == evidence.RoleHeading) && f.Reliability >= .8 {
			i.Strength = evidence.Strong
		}
	}
	if f.Partial {
		i.Strength = min(i.Strength, evidence.Fair)
	}
	return i
}

var (
	published = regexp.MustCompile(`(?i)^(?:.*[:_])?(?:pubdate|publication_?date|published(?:_time)?|issued|date_?issued|dc:date|citation_(?:publication_)?date)$|^dc:date$`)
	madeOn    = regexp.MustCompile(`(?i)(?:^|:)creat(?:ion|e)_?date$|^created$`)
	anyDate   = regexp.MustCompile(`(?:D:)?((?:19|20)\d\d)(?:[-:/]?(\d\d))?(?:[-:/]?(\d\d))?`)
	isoAny    = regexp.MustCompile(`\b(?:19|20)\d\d-\d\d-\d\d\b`)
	isoStart  = regexp.MustCompile(`^\d{4}-\d\d-\d\d\b`)
)

// dates adds the few stored dates whose meaning is known. A creation date says
// when software wrote the file, so it needs the visible text to agree.
func (s Seen) dates() []evidence.Item {
	var out []evidence.Item
	add := func(producer, text, note string, strength evidence.Strength) {
		out = append(out, evidence.Item{Fact: evidence.Fact{Producer: producer, Role: evidence.RoleDate, Origin: evidence.OriginEmbedded, Text: text, Note: note}, Channel: evidence.ChannelStored, Strength: strength})
	}
	keys := make([]string, 0, len(s.Stored))
	for k := range s.Stored {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		m := anyDate.FindStringSubmatch(s.Stored[k])
		if m == nil {
			continue
		}
		whole := m[1]
		if m[2] != "" && m[3] != "" {
			whole += "-" + m[2] + "-" + m[3]
			if !plausibleDay(whole) {
				continue
			}
		}
		switch {
		case published.MatchString(k):
			add("property:"+k, whole, "publication date", evidence.Fair)
		case madeOn.MatchString(k) && slices.Contains(terms(evidence.Clip(s.Text, textWindow)), m[1]):
			add("property:"+k, m[1], "creation year, also in the text", evidence.Fair)
		}
	}
	for _, f := range s.Facts {
		if d := isoStart.FindString(f.Text); d != "" && (f.Producer == "camera" || f.Producer == "image:camera") && plausibleDay(d) {
			add(f.Producer, d, "capture date", evidence.Fair)
			break
		}
	}
	return out
}

// plausibleDay rejects impossible dates and the ones devices start from.
func plausibleDay(d string) bool {
	t, err := time.Parse(time.DateOnly, d)
	return err == nil && t.Year() >= 1995 && t.Before(time.Now().AddDate(0, 0, 2)) && !(t.Month() == 1 && t.Day() == 1)
}

var (
	privateLabel = regexp.MustCompile(`(?i)\b(?:account|compte|acct|card|carte|visa|mastercard|iban|swift|passport|passeport|driv\w+ licen[cs]e|permis de conduire|licen[cs]e (?:no|number|num[ée]ro)|ssn|social security|sin|nas|nino|password|passcode|mot de passe|pin|birth|naissance|dob|patient|member|insurance|tax id|national id)\b`)
	privateValue = regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b|\b[A-Z]{2}\d{2}(?: ?[A-Z0-9]{4}){3,}\b|(?:\d[ -]?){9,}|\+\d[\d ()-]{7,}|@`)
	cameraName   = regexp.MustCompile(`(?i)^(?:dsc[nf_]?|img|image|pict?|p|photo|screenshot|screen shot|scan|mvi|vid|cimg|sam|gopr|wp|pxl|whatsapp image)[ _-]*\d[\d _-]*$|^(?:olympus|konica|sony|samsung|minolta)?\s*(?:digital camera|dsc)$|^created with\b|^(?:default|none|untitled|empty)$`)
)

const (
	unfitNumber = "looks like a personal number, phone or address"
	unfitField  = "a private field with its value"
)

// unfit is the naming policy: some text is evidence but never belongs in a
// name. The reason never repeats the text.
func (s Seen) unfit(i evidence.Item) string {
	switch {
	case privateValue.MatchString(isoAny.ReplaceAllString(i.Text, " ")):
		return unfitNumber
	case privateLabel.MatchString(i.Text) && strings.ContainsFunc(i.Text, unicode.IsDigit) && i.Role != evidence.RoleLabel:
		return unfitField
	case i.Channel == evidence.ChannelStored && cameraName.MatchString(strings.TrimSpace(i.Text)):
		return "a default written by a device or program"
	}
	if i.Role == evidence.RoleIdentifier && len(i.Text) >= 3 {
		for line := range strings.SplitSeq(evidence.Clip(s.Text, textWindow), "\n") {
			if strings.Contains(line, i.Text) && privateLabel.MatchString(line) {
				return unfitField
			}
		}
	}
	return ""
}
