package naming

import (
	"encoding/csv"
	"encoding/json"
	"html"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/PuerkitoBio/goquery"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/extractors"
	"golang.org/x/text/unicode/norm"
)

const (
	maxFacts     = 64 // considered per file, from all producers
	maxLocal     = 40 // of which the built-in strategies may use this many
	maxFactBytes = 384
	textWindow   = 8192
)

// Input is the unified view of one file. Document stays exactly as M2 sees it,
// which keeps the frozen comparison and acceptance gate independent of the
// repairs made here. Text is the repaired body. Facts drive the naming.
type Input struct {
	Document
	Kind, Text string
	Facts      []evidence.Fact
	ends       string
}

// FromClient adapts the client's isolated parser output.
func FromClient(info extractors.ExtractedFileInfo, failed bool) Input {
	return FromClientReading(info, failed, nil)
}

// FromClientReading also considers how text recognition went. The recognised
// evidence itself is in the file's facts.
func FromClientReading(info extractors.ExtractedFileInfo, failed bool, r *evidence.Reading) Input {
	if r != nil && r.UnreadableText {
		info.RawContent, info.TextSamples, info.Observations = "", nil, withoutBlocks(info.Observations)
	}
	in := Input{Document: Client(info), Kind: kindOf(info.Observations, info.DetectedType)}
	in.Failed = failed
	in.ends = lineEnds(info.RawContent)
	in.Text = tidy(info.RawContent, in.ends)
	if in.Kind == "html" {
		// The parser flattens head and body. Drop the head's copy of the title
		// so that a title cannot corroborate itself.
		in.Text = strings.Replace(in.Text, tidy(info.Metadata["title"], ""), "", 1)
	}
	in.embedded(info.Metadata)
	in.samples(info.TextSamples)
	in.content()
	in.recovery(evidence.FileEvidence{Metadata: map[string]string{}, DetectedMIME: info.DetectedType})
	in.behindCover(r, info.Facts)
	in.external(info.Facts)
	return in
}

// withoutBlocks forgets page text that does not match what the page shows.
func withoutBlocks(o *evidence.Observations) *evidence.Observations {
	if o == nil {
		return nil
	}
	c := *o
	c.Blocks = nil
	return &c
}

// behindCover drops ordinary lines of stored text that starts after a scanned
// cover, when the cover shows a title. They come from the middle of the
// document, however often their words recur.
func (in *Input) behindCover(r *evidence.Reading, facts []evidence.Fact) {
	if r == nil || r.TextFrom < 2 || !slices.ContainsFunc(facts, func(f evidence.Fact) bool { return f.Role == evidence.RoleTitle }) {
		return
	}
	in.Facts = slices.DeleteFunc(in.Facts, func(f evidence.Fact) bool { return f.Role == evidence.RoleLine })
}

// FromRecovery adapts saved recovery evidence, which has shorter previews and
// no source labels on its text signals.
func FromRecovery(ev evidence.FileEvidence) Input {
	if ev.Reading != nil && ev.Reading.UnreadableText {
		ev.TextPreview, ev.TextSignals, ev.Observations = "", nil, withoutBlocks(ev.Observations)
	}
	in := Input{Document: Recovery(ev), Kind: kindOf(ev.Observations, ev.DetectedMIME)}
	in.ends = lineEnds(ev.TextPreview)
	in.Text = tidy(ev.TextPreview, in.ends)
	if in.Kind == "html" {
		in.page(ev.TextPreview)
	}
	in.embedded(ev.Metadata)
	for _, signal := range ev.TextSignals[:min(8, len(ev.TextSignals))] {
		copied := false
		for _, value := range ev.Metadata {
			copied = copied || strings.TrimSpace(value) == strings.TrimSpace(signal)
		}
		if copied {
			continue // already read as a stored property
		}
		f := evidence.Fact{Producer: "text-signal", Origin: evidence.OriginExtracted, Role: evidence.RoleLine, Text: tidy(signal, in.ends), Reliability: .75}
		switch in.Kind {
		case "markdown", "email":
			f.Role, f.Reliability = evidence.RoleHeading, 1
		case "xml":
			f.Role, f.Reliability = evidence.RoleTitle, .6
		case "csv", "html", "json", "text", "yaml":
			continue // content() reads these with more structure
		}
		if in.OCR != "" {
			f.Origin = evidence.OriginInferred
		}
		in.add(f)
	}
	in.content()
	in.recovery(ev)
	in.behindCover(ev.Reading, ev.Facts)
	in.external(ev.Facts)
	return in
}

func (in *Input) add(f evidence.Fact) {
	f.Text = strings.Join(strings.Fields(f.Text), " ")
	if len(f.Text) > maxFactBytes {
		f.Text, f.Partial = evidence.Clip(f.Text, maxFactBytes), true
	}
	if f.Text == "" || len(in.Facts) >= maxLocal {
		return
	}
	for _, old := range in.Facts {
		if old.Text == f.Text && old.Origin == f.Origin && old.Role == f.Role {
			return
		}
	}
	in.Facts = append(in.Facts, f)
}

func (in *Input) external(facts []evidence.Fact) {
	in.Facts = append(in.Facts, facts[:min(maxFacts-maxLocal, len(facts))]...)
}

func kindOf(o *evidence.Observations, format string) string {
	if o != nil && o.Format != "" {
		return o.Format
	}
	for _, kind := range []string{"html", "csv", "json", "markdown", "xml", "pdf", "image", "rfc822"} {
		if strings.Contains(format, kind) {
			return strings.Replace(kind, "rfc822", "email", 1)
		}
	}
	return strings.TrimPrefix(strings.TrimSuffix(format, "/plain"), "application/")
}

// lineEnds finds letters a decoder substituted for the newline glyph. PDF
// fonts often map it to U+FFFD, or to a letter from another script that then
// clings to the last word of many lines.
func lineEnds(text string) string {
	ends, filled := map[rune]int{}, 0
	for line := range strings.SplitSeq(evidence.Clip(text, 64<<10), "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		filled++
		last, size := utf8.DecodeLastRuneInString(line)
		before, _ := utf8.DecodeLastRuneInString(line[:len(line)-size])
		if unicode.IsLetter(last) && !unicode.Is(unicode.Latin, last) && unicode.Is(unicode.Latin, before) {
			ends[last]++
		}
	}
	for r, n := range ends {
		if n >= 3 && n*7 >= filled {
			return "\ufffd" + string(r)
		}
	}
	return "\ufffd"
}

// tidy removes those line endings and normalises ligatures. Damage inside a
// word is left alone, so the word is still rejected later.
func tidy(text, ends string) string {
	lines := strings.Split(evidence.Clip(text, 64<<10), "\n")
	for i, line := range lines {
		words := strings.Fields(line)
		for j, word := range words {
			words[j] = strings.Trim(word, "\ufffd")
		}
		lines[i] = strings.TrimRight(strings.TrimSpace(strings.Join(words, " ")), ends)
	}
	return norm.NFKC.String(strings.Join(lines, "\n"))
}

var storedFile = regexp.MustCompile(`(?i)\.(docx?|xlsx?|pptx?|od[tsp]|rtf|pdf|txt|tex|indd|html?)$`)

// embedded reads properties stored inside the file. Names, folders and
// timestamps reported by tools about the filesystem are excluded here.
func (in *Input) embedded(metadata map[string]string) {
	keys := make([]string, 0, len(metadata))
	for key := range metadata {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		space, field := "", strings.ToLower(key)
		if i := strings.LastIndex(field, ":"); i >= 0 {
			space, field = field[:i], field[i+1:]
		}
		if space == "file" || space == "system" || space == "composite" {
			continue
		}
		f := evidence.Fact{Producer: "property:" + key, Role: evidence.RoleTitle, Origin: evidence.OriginEmbedded, Reliability: 1, Text: tidy(metadata[key], "")}
		switch field {
		case "title", "og_title", "work_title", "movement_title", "objectname":
		case "subject", "project", "name":
			if in.Kind == "json" || in.Kind == "yaml" || in.Kind == "email" {
				continue // copied from the content, which is read separately
			}
			f.Reliability = .8
		case "description", "og_description", "imagedescription":
			f.Role, f.Reliability = evidence.RoleLine, .75
			if in.Kind == "image" {
				f.Role = evidence.RoleTitle
			}
		default:
			continue
		}
		if storedFile.MatchString(f.Text) {
			f.Text, f.Partial, f.Reliability, f.Note = storedFile.ReplaceAllString(f.Text, ""), true, .6, "looks like an earlier file name"
		}
		if in.Kind == "html" && f.Role == evidence.RoleTitle {
			f.Text = in.withoutSite(f.Text)
		}
		in.add(f)
	}
}

// withoutSite drops a trailing site name when the page itself repeats the rest.
func (in *Input) withoutSite(title string) string {
	for _, sep := range []string{" - ", " | ", " – ", " — "} {
		if first, _, ok := strings.Cut(title, sep); ok && len(keyTerms(first)) >= 2 && containsPhrase(in.Text, first) {
			return first
		}
	}
	return title
}

func (in *Input) samples(samples []extractors.TextSample) {
	if in.isCalendar() {
		return // event descriptions can parse as YAML titles
	}
	for _, s := range samples[:min(32, len(samples))] {
		src := strings.ToLower(s.Source)
		f := evidence.Fact{Producer: s.Source, Role: evidence.RoleHeading, Origin: evidence.OriginExtracted, Reliability: 1, Text: tidy(s.Text, in.ends)}
		switch {
		case strings.Contains(src, "filename"), strings.Contains(src, "properties"), strings.Contains(src, "creator"), strings.Contains(src, "author"),
			strings.Contains(src, "description") && in.Kind == "html", src == "content", src == "text-summary", src == "office-text", src == "short-text-note",
			src == "first-meaningful-line", src == "html-title", src == "html-og-title", src == "media-timestamp", src == "media-date":
			continue
		case src == "ocr":
			f.Role, f.Origin = evidence.RoleLine, evidence.OriginInferred
		case src == "csv-headers", src == "office-headers":
			f.Role = evidence.RoleHeader
		case src == "office-sheet-name":
			// Spreadsheets cap sheet names at 31 characters.
			f.Reliability, f.Partial = .85, utf8.RuneCountInString(s.Text) >= 31
		case strings.HasSuffix(src, "-title-field"), src == "xml-title", src == "notebook-title", strings.HasPrefix(src, "musicxml-") && strings.HasSuffix(src, "title"):
			f.Role, f.Reliability = evidence.RoleTitle, .6
		case src == "office-slide-title", src == "email-subject", src == "html-h1", strings.Contains(src, "heading"):
		case strings.Contains(src, "title"), strings.Contains(src, "subject"), strings.Contains(src, "exif"), src == "media-tags":
			f.Role, f.Origin = evidence.RoleTitle, evidence.OriginEmbedded
		case strings.Contains(src, "keys"), strings.Contains(src, "structured"), src == "xml-root", src == "musicxml-parts":
			f.Role = evidence.RoleLabel
		default:
			f.Role, f.Reliability = evidence.RoleLine, .75
		}
		in.add(f)
	}
}

// content reads the body according to its format.
func (in *Input) content() {
	if in.Observations != nil {
		in.layout(in.Observations.Blocks)
	}
	switch {
	case in.isCalendar():
		in.calendar()
	case in.Kind == "csv":
		in.table()
	case in.Kind == "json":
		if title := jsonTitle(in.Text); title != "" {
			in.add(evidence.Fact{Producer: "json-title", Role: evidence.RoleTitle, Origin: evidence.OriginExtracted, Reliability: .6, Text: html.UnescapeString(title)})
		}
	case in.Kind == "html", in.Kind == "xml":
	case isSource(in.Text):
		in.Kind = "source"
		in.source()
	default:
		in.lines()
	}
}

// layout joins the most prominent text on the first page into whole headings.
func (in *Input) layout(blocks []evidence.Block) {
	type run struct {
		text  string
		size  float64
		lines int
	}
	var runs []run
	var prev evidence.Block
	marked := false
	blocks = blocks[:min(32, len(blocks))]
	for _, b := range blocks {
		marked = marked || strings.TrimRight(b.Text, in.ends) != b.Text
	}
	open := true // the previous run of glyphs reached the end of its line
	for _, b := range blocks {
		text := tidy(b.Text, in.ends)
		if b.Page != 1 || text == "" {
			continue
		}
		joined := false
		if n := len(runs); n > 0 && b.FontSize > 0 && max(b.FontSize, prev.FontSize) <= 1.02*min(b.FontSize, prev.FontSize) {
			last := &runs[n-1]
			switch drop := prev.Y - b.Y; {
			case drop > -1 && drop < 1:
				if open || !marked {
					last.text += " "
				}
				last.text += text
				joined = true
			case drop > 0 && drop <= 2.2*b.FontSize:
				first, _ := utf8.DecodeRuneInString(text)
				if !strings.HasSuffix(last.text, "-") {
					last.text += " "
				} else if unicode.IsLower(first) {
					last.text = strings.TrimSuffix(last.text, "-")
				}
				last.text += text
				last.lines++
				joined = true
			}
		}
		if !joined {
			runs = append(runs, run{text, b.FontSize, 1})
		}
		prev, open = b, strings.TrimRight(b.Text, in.ends) != b.Text
	}
	slices.SortStableFunc(runs, func(a, b run) int {
		if a.size > b.size {
			return -1
		}
		if a.size < b.size {
			return 1
		}
		return 0
	})
	var sizes []float64
	for _, b := range blocks {
		if b.Page == 1 {
			sizes = append(sizes, b.FontSize)
		}
	}
	slices.Sort(sizes)
	found := false
	for _, r := range runs {
		// More lines than this is a paragraph, not a heading.
		if r.size <= 0 || r.lines > 6 || classify(evidence.RoleHeading, r.text) != Informative || !usable(r.text) {
			continue
		}
		f := evidence.Fact{Producer: "page-layout", Role: evidence.RoleHeading, Origin: evidence.OriginExtracted, Reliability: 1, Text: r.text}
		if found {
			f.Reliability = .4
			in.add(f)
			return
		}
		if r.size >= 1.15*sizes[len(sizes)/2] {
			f.Role = evidence.RoleTitle // visibly set apart from the body
		}
		in.add(f)
		found = true
	}
}

var labelled = regexp.MustCompile(`(?i)^(?:subject|project|module|title|report|name|work|topic)\s*[:=]\s*(.+)$`)
var identifierLine = regexp.MustCompile(`(?i)^(?:invoice|order|reference|ref|case|contract|purchase order|po|account)(?:\s+(?:number|no|id))?\s*[.:#]+\s*([a-z0-9][a-z0-9/-]*\d[a-z0-9/-]*)$`)
var dateLine = regexp.MustCompile(`(?i)^(?:date|dated|issued|issue date|invoice date|meeting date)\s*:\s*(\d{4}-\d\d-\d\d)\b`)

func (in *Input) lines() {
	origin := evidence.OriginExtracted
	if in.OCR != "" {
		origin = evidence.OriginInferred
	}
	seen := 0
	for line := range strings.SplitSeq(evidence.Clip(in.Text, textWindow), "\n") {
		if seen++; seen > 16 {
			break
		}
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		f := evidence.Fact{Producer: "text-line", Role: evidence.RoleLine, Origin: origin, Text: line, Reliability: 1 - float64(seen-1)*.05}
		if m := identifierLine.FindStringSubmatch(line); m != nil {
			f.Producer, f.Role, f.Text = "labelled-field", evidence.RoleIdentifier, m[1]
		} else if m := dateLine.FindStringSubmatch(line); m != nil {
			f.Producer, f.Role, f.Text = "labelled-field", evidence.RoleDate, m[1]
		} else if m := labelled.FindStringSubmatch(line); m != nil {
			f.Producer, f.Role, f.Text, f.Reliability = "labelled-field", evidence.RoleTitle, m[1], f.Reliability*.6
		} else if strings.HasPrefix(line, "#") {
			f.Producer, f.Role, f.Text, f.Reliability = "text-heading", evidence.RoleHeading, strings.TrimLeft(line, "# "), 1
		} else if strings.ContainsAny(line, "{}<>") || utf8.RuneCountInString(line) > 100 || len(strings.Fields(line)) > 20 {
			continue // prose or markup
		}
		in.add(f)
	}
}

// table uses whole column names, then a value shared by every sampled row.
func (in *Input) table() {
	r := csv.NewReader(strings.NewReader(in.Text))
	r.FieldsPerRecord, r.LazyQuotes = -1, true
	header, err := r.Read()
	if err != nil {
		return
	}
	in.add(evidence.Fact{Producer: "csv-headers", Role: evidence.RoleHeader, Origin: evidence.OriginExtracted, Reliability: 1, Text: strings.Join(header, " ")})
	var shared []string
	rows := 0
	for ; rows < 50; rows++ {
		row, err := r.Read()
		if err != nil {
			break
		}
		if rows == 0 {
			shared = slices.Clone(row)
		}
		for i := range shared {
			if i >= len(row) || row[i] != shared[i] {
				shared[i] = ""
			}
		}
	}
	for _, value := range shared {
		if rows >= 3 && len(keyTerms(value)) >= 2 {
			in.add(evidence.Fact{Producer: "table-value", Role: evidence.RoleEntity, Origin: evidence.OriginExtracted, Reliability: 1, Text: value, Note: "same in every sampled row"})
			return
		}
	}
}

func (in *Input) isCalendar() bool {
	return strings.HasPrefix(strings.TrimSpace(in.Text), "BEGIN:VCALENDAR")
}

func (in *Input) calendar() {
	var names []string
	for line := range strings.SplitSeq(in.Text, "\n") {
		key, value, _ := strings.Cut(strings.TrimSpace(line), ":")
		value = strings.TrimSpace(value)
		switch key, _, _ = strings.Cut(key, ";"); key {
		case "X-WR-CALNAME":
			in.add(evidence.Fact{Producer: "calendar-name", Role: evidence.RoleHeading, Origin: evidence.OriginExtracted, Reliability: 1, Text: value})
		case "SUMMARY":
			if value != "" && !slices.Contains(names, value) {
				names = append(names, value)
			}
		}
	}
	if len(names) == 0 {
		return
	}
	f := evidence.Fact{Producer: "calendar-event", Role: evidence.RoleHeading, Origin: evidence.OriginExtracted, Reliability: 1, Text: names[0]}
	if len(names) > 1 {
		f.Partial, f.Reliability, f.Note = true, .8, "first of several events"
	}
	in.add(f)
}

// jsonTitle finds a declared title near the top of a document. Token parsing
// also works on a preview cut off mid-file.
func jsonTitle(text string) string {
	type level struct {
		array, value bool
		key          string
	}
	var stack []level
	dec := json.NewDecoder(strings.NewReader(text))
	best := ""
	for {
		token, err := dec.Token()
		if err != nil {
			return best
		}
		if d, ok := token.(json.Delim); ok && (d == '}' || d == ']') {
			stack = stack[:len(stack)-1]
			token = nil
		} else if ok {
			stack = append(stack, level{array: d == '['})
			continue
		}
		if len(stack) == 0 {
			return best
		}
		here := &stack[len(stack)-1]
		if here.array {
			continue
		}
		if !here.value {
			// A closing delimiter ends the value of the enclosing key.
			if key, ok := token.(string); ok {
				here.key, here.value = key, true
			}
			continue
		}
		here.value = false
		value, ok := token.(string)
		if !ok || strings.TrimSpace(value) == "" {
			continue
		}
		var path []string
		for _, l := range stack {
			if !l.array {
				path = append(path, strings.ToLower(l.key))
			}
		}
		leaf := path[len(path)-1]
		declared := slices.Contains([]string{"title", "name", "subject", "headline"}, leaf)
		switch {
		case len(path) == 1 && (leaf == "title" || leaf == "headline"), len(path) == 2 && path[0] == "title" && leaf == "rendered":
			return value
		case best == "" && declared && (len(path) == 1 || len(path) == 2 && slices.Contains([]string{"info", "metadata", "meta", "header"}, path[0])):
			best = value
		}
	}
}

var comment = regexp.MustCompile(`^\s*(?://+!?|/\*+|\*+/?|#+!?|--+|;+)\s?`)
var codeLine = regexp.MustCompile(`^\s*(?://|/\*|#include|#!|import\b|from \S+ import|package \w+[\w.]*;?$|func |def |class |fn |pub |use \w|using |namespace |public |private |const |var |let )|[{};]\s*$`)
var packageDecl = regexp.MustCompile(`^(?:package|namespace|module)\s+([\w.:]+)\s*[;{]?\s*$`)
var typeDecl = regexp.MustCompile(`^(?:export |default |public |pub |abstract |final |static )*(?:class|interface|struct|enum|trait|type|func|fn|def)\s+([A-Z]\w+)`)
var legal = regexp.MustCompile(`(?i)copyright|licen[cs]e|all rights reserved|spdx|governed by|^go:\w|^\+build|generated by|do not edit`)
var fileDoc = regexp.MustCompile(`(?i)^(?:package|module|command|class|namespace)\s+|^this (?:file|module|package|script|program)\s+(?:is|contains|implements|provides|defines)?\s*`)
var codeLabel = regexp.MustCompile(`(?i)^(?:project|module|title|name)\s*:\s*([\pL\d][^{}()\[\];,"'=]*\s[^{}()\[\];,"'=]*)$`)
var sentenceEnd = regexp.MustCompile(`[.!?:](?:\s|$)`)
var camel = regexp.MustCompile(`([\p{Ll}\d])(\p{Lu})`)

// codeLines yields each line and whether it is part of a comment.
func codeLines(text string, yield func(line string, note bool) bool) {
	block := false
	for line := range strings.SplitSeq(text, "\n") {
		opens, closes := strings.LastIndex(line, "/*"), strings.LastIndex(line, "*/")
		mark := comment.FindString(line)
		note := block || mark != "" && !strings.HasPrefix(line, "#include")
		if opens >= 0 && (note || strings.HasPrefix(strings.TrimSpace(line), "/*")) {
			block = true
		}
		if closes > opens || closes >= 0 && opens < 0 {
			block = false
		}
		if note {
			line = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line[len(mark):]), "*/"))
		}
		if !yield(line, note) {
			return
		}
	}
}

func isSource(text string) bool {
	if strings.HasPrefix(strings.TrimSpace(text), "# ") {
		return false // a Markdown heading, or a script too ambiguous to judge
	}
	code, notes, total, clause := 0, 0, 0, false
	codeLines(evidence.Clip(text, textWindow), func(line string, note bool) bool {
		if strings.TrimSpace(line) != "" {
			total++
			if note {
				notes++
			} else if codeLine.MatchString(line) {
				code++
				clause = clause || packageDecl.MatchString(line)
			}
		}
		return total < 60
	})
	// Long file comments can fill the whole window without any statements.
	slashes := strings.HasPrefix(strings.TrimSpace(text), "//") || strings.HasPrefix(strings.TrimSpace(text), "/*")
	return code+notes >= 2 && (clause && slashes || (code+notes)*2 >= total && (code > 0 || slashes))
}

// source separates declarations and file documentation from licence text,
// imports and ordinary statements.
func (in *Input) source() {
	var paragraph []string
	before, doc, scope, name := true, "", "", ""
	flush := func() {
		text := strings.TrimSpace(strings.Join(paragraph, " "))
		paragraph = nil
		if text == "" {
			return
		}
		if legal.MatchString(text) {
			in.add(evidence.Fact{Producer: "source-licence", Role: evidence.RoleLabel, Origin: evidence.OriginExtracted, Reliability: .5, Text: firstSentence(text)})
			return
		}
		if doc != "" || !before && !fileDoc.MatchString(text) {
			return // documents one declaration, not the file
		}
		text = fileDoc.ReplaceAllString(firstSentence(text), "")
		if n := len(strings.Fields(text)); n >= 3 && n <= 30 {
			doc = text
		}
	}
	codeLines(evidence.Clip(in.Text, 32<<10), func(line string, note bool) bool {
		if m := codeLabel.FindStringSubmatch(line); m != nil {
			in.add(evidence.Fact{Producer: "labelled-field", Role: evidence.RoleTitle, Origin: evidence.OriginExtracted, Reliability: .6, Text: m[1]})
			return true
		}
		if note && line != "" {
			paragraph = append(paragraph, line)
			return true
		}
		flush()
		if note || strings.TrimSpace(line) == "" {
			return true
		}
		if m := packageDecl.FindStringSubmatch(line); m != nil && scope == "" {
			scope = m[1]
		}
		if m := typeDecl.FindStringSubmatch(line); m != nil && name == "" {
			name = camel.ReplaceAllString(m[1], "$1 $2")
		}
		before = false
		return true
	})
	flush()
	// A dotted scope is a location. The type it contains is the subject.
	scope = strings.ReplaceAll(scope, "_", " ")
	if !strings.ContainsAny(scope, ".:") || name == "" {
		scope = scope[strings.LastIndexAny(scope, ".:")+1:]
		name = strings.TrimSpace(scope + " " + name)
	} else {
		scope = ""
	}
	if doc != "" {
		if scope != "" && !containsPhrase(doc, scope) {
			doc = scope + " " + doc
		}
		in.add(evidence.Fact{Producer: "source-doc", Role: evidence.RoleHeading, Origin: evidence.OriginExtracted, Reliability: .9, Text: doc})
	}
	in.add(evidence.Fact{Producer: "source-name", Role: evidence.RoleName, Origin: evidence.OriginExtracted, Reliability: 1, Text: name})
}

func firstSentence(text string) string {
	if m := sentenceEnd.FindStringIndex(text); m != nil {
		return text[:m[0]]
	}
	return text
}

// page reads a saved HTML preview. Only the bounded evidence text is parsed.
func (in *Input) page(source string) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(evidence.Clip(source, 64<<10)))
	if err != nil {
		return
	}
	title := doc.Find("title").First().Text()
	heading := doc.Find("h1").First().Text()
	og, _ := doc.Find(`meta[property="og:title"], meta[name="og:title"]`).First().Attr("content")
	doc.Find("head, script, style").Remove()
	doc.Find("h1, h2, h3, h4, p, div, li, td, th, br").AfterHtml("\n") // keep words apart
	in.Text = tidy(doc.Text(), "")
	in.add(evidence.Fact{Producer: "html-h1", Role: evidence.RoleHeading, Origin: evidence.OriginExtracted, Reliability: 1, Text: heading})
	for _, t := range []string{title, og} {
		in.add(evidence.Fact{Producer: "html-title", Role: evidence.RoleTitle, Origin: evidence.OriginEmbedded, Reliability: 1, Text: in.withoutSite(strings.Join(strings.Fields(t), " "))})
	}
}

// recovery reuses the M1 text-signal heuristic as a last resort. It sees only
// text that passed the checks here, never a stored title, which is already a
// fact of its own and may conflict. M1's dates are omitted because they can
// come from any property or passage.
func (in *Input) recovery(ev evidence.FileEvidence) {
	view := ev
	view.Metadata, view.TextSignals = map[string]string{}, nil
	for _, key := range []string{"ocr", "ocr_quality", "ocr_word_count"} {
		if v := ev.Metadata[key]; v != "" {
			view.Metadata[key] = v
		}
	}
	var safe []string
	for line := range strings.SplitSeq(evidence.Clip(in.Text, 2000), "\n") {
		if !strings.ContainsRune(line, '\ufffd') && !technical.MatchString(line) && !linkLike.MatchString(line) && !legal.MatchString(line) && !boilerplate.MatchString(line) {
			safe = append(safe, line)
		}
	}
	view.TextPreview = strings.Join(safe, "\n")
	words := map[string]bool{}
	for _, w := range terms(view.TextPreview) {
		words[w] = true
	}
	for _, f := range in.Facts {
		if f.Origin != evidence.OriginEmbedded && f.Role != evidence.RoleIdentifier && f.Role != evidence.RoleDate && f.Role != evidence.RoleLabel && usable(f.Text) {
			view.TextSignals = []string{f.Text}
			for _, w := range terms(f.Text) {
				words[w] = true
			}
			break
		}
	}
	// Markup, code and serialized data read as words but describe structure.
	if !slices.Contains([]string{"json", "xml", "html", "source"}, in.Kind) && !in.isCalendar() {
		name := strongestTextSignal(view)
		f := evidence.Fact{Producer: "recovery", Role: evidence.RoleProposal, Origin: evidence.OriginInferred, Reliability: .3, Text: strings.ReplaceAll(name, "-", " ")}
		altered := slices.ContainsFunc(terms(name), func(w string) bool { return !words[w] })
		if altered {
			f.Partial, f.Reliability, f.Note = true, .2, "ASCII conversion or a classifier changed the words"
		}
		if !altered || len(in.Facts) == 0 {
			in.add(f)
		}
	}
	if ev.Image != nil {
		// Useful for sorting pictures, but it says nothing about the subject.
		text := normalizeDateOnly(ev.Image.TakenAt) + " " + ev.Image.CameraMake + " " + ev.Image.CameraModel
		in.add(evidence.Fact{Producer: "camera", Role: evidence.RoleLabel, Origin: evidence.OriginEmbedded, Reliability: 1, Text: text})
	}
}
