package docfacts

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/textprint"
)

var key = bytes.Repeat([]byte{3}, 32)

func document(lines ...string) textprint.Document {
	d := textprint.Document{Format: "txt", Class: textprint.Prose, Outcome: relate.Whole, Pages: 1}
	for _, l := range lines {
		d.Blocks = append(d.Blocks, textprint.Block{Text: l, Page: 1})
	}
	return d
}

func facts(lines ...string) relate.Facts { return Read(document(lines...), key) }

var roles = map[relate.Role]string{relate.Own: "own", relate.Refers: "refers", relate.Unsure: "unsure"}
var verbNames = map[relate.Verb]string{relate.Names: "", relate.Replaces: " replaces", relate.Amends: " amends", relate.ReplacedBy: " replaced-by"}

// told lists ids in words. The value is found by hashing the guesses again,
// which is also what somebody with the key could do.
func told(s relate.Facts, guesses ...string) (out []string) {
	for _, id := range s.IDs {
		value := "?"
		for _, g := range guesses {
			if Seal(g, key) == id.Value {
				value = g
			}
		}
		line := roles[id.Role] + verbNames[id.Verb] + " " + string(id.Type) + " " + value
		if id.Weak {
			line += " weak"
		}
		out = append(out, line)
	}
	slices.Sort(out)
	return out
}

func TestIDsAndWhoseTheyAre(t *testing.T) {
	for _, c := range []struct {
		name  string
		lines []string
		want  []string
	}{
		{"an invoice states its own number and refers to an order",
			[]string{"Harbour Tools Ltd", "INVOICE", "Invoice number: INV-2024-0117", "Purchase order: PO-88213", "Total due: 1,250.00"},
			[]string{"own invoice INV-2024-0117", "refers purchase order PO-88213"}},
		{"the same labels in the order itself",
			[]string{"Purchase Order", "PO Number: PO-88213", "Supplier: Harbour Tools Ltd"},
			[]string{"own purchase order PO-88213"}},
		{"a title with its number",
			[]string{"Invoice #A-20331", "Date: 3 March 2024"},
			[]string{"own invoice A-20331"}},
		{"label and value in two cells",
			[]string{"Delivery note", "Delivery note no.", "DN-5521", "Invoice no.", "INV-2024-0117"},
			[]string{"own delivery DN-5521", "refers invoice INV-2024-0117"}},
		{"an id that begins with NO",
			[]string{"Delivery note", "These goods were delivered for invoice NO-2025-9722."},
			[]string{"refers invoice NO-2025-9722"}},
		{"a reference inside a sentence",
			[]string{"Dear Ms Novak,", "We have received your payment for invoice INV-2024-0117, thank you."},
			[]string{"refers invoice INV-2024-0117"}},
		{"several references after one label",
			[]string{"Statement", "Invoices: A-20331, A-20340 and A-20352"},
			[]string{"refers invoice A-20331", "refers invoice A-20340", "refers invoice A-20352"}},
		{"a document that does not say what it is",
			[]string{"Harbour Tools Ltd", "Invoice number: INV-2024-0117"},
			[]string{"unsure invoice INV-2024-0117"}},
		{"your reference and ours",
			[]string{"Our ref: HT/2291/B", "Your ref: 77-A-310", "Dear Sir,"},
			[]string{"own reference HT/2291/B", "refers reference 77-A-310"}},
		{"a project is context and nobody's own id",
			[]string{"Site report", "Report number: SR-104", "Project code: NB-2217"},
			[]string{"own report SR-104", "unsure project NB-2217"}},
		{"a report replaces another one",
			[]string{"Report", "Report no: SR-105", "This report supersedes report SR-104."},
			[]string{"own report SR-105", "refers replaces report SR-104"}},
		{"being replaced is the other direction",
			[]string{"Report", "Report no: SR-104", "Superseded by report SR-105"},
			[]string{"own report SR-104", "refers replaced-by report SR-105"}},
		{"a change to a contract",
			[]string{"Amendment", "This document amends contract C-7710-2."},
			[]string{"refers amends contract C-7710-2"}},
		{"RFC headers",
			[]string{"Network Working Group                  A. Writer", "Request for Comments: 7230             Example", "Obsoletes: 2145, 2616", "Updates: 2817", "Some Title", "as described in RFC 5234 and [RFC3986]"},
			[]string{"own publication RFC7230", "refers amends publication RFC2817", "refers publication RFC3986", "refers publication RFC5234", "refers replaces publication RFC2145", "refers replaces publication RFC2616"}},
		{"tabs inside a line are no columns",
			[]string{"Request\tfor Comments: 1632\t  Livermore", "Obsoletes: RFC #331\t\t\tA. Writer"},
			[]string{"own publication RFC1632", "refers replaces publication RFC331"}},
		{"what the text tells about others is no statement about itself",
			[]string{"Request for Comments: 9580", "That format itself replaces RFC 1991, and RFC 4880 updates RFC 2440.", "This memo obsoletes RFC 5581."},
			[]string{"own publication RFC9580", "refers publication RFC1991", "refers publication RFC2440", "refers publication RFC4880", "refers replaces publication RFC5581"}},
		{"French",
			[]string{"FACTURE", "Facture n° : F-2024-331", "Bon de commande n° BC-7781"},
			[]string{"own invoice F-2024-331", "refers purchase order BC-7781"}},
		{"an old way to number a document",
			[]string{"Network Working Group      P. Writer", "Requests for Comments 1384      A College"},
			[]string{"own publication RFC1384"}},
		{"a short number is weak",
			[]string{"Invoice", "Invoice number: 00123"},
			[]string{"own invoice 00123 weak"}},
	} {
		var guesses []string
		for _, w := range c.want {
			f := strings.Fields(strings.TrimSuffix(w, " weak"))
			guesses = append(guesses, f[len(f)-1])
		}
		slices.Sort(c.want)
		if got := told(facts(c.lines...), guesses...); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestNumbersThatIdentifyNothing(t *testing.T) {
	for _, line := range []string{
		"PO Box 1234, Kingsbury", "Total due: 1,250.00", "Invoice date: 2024-03-05", "Invoice of 2024", "Page 12 of 40", "Order 66 was given",
		"in order to reach 500 people", "Phone: +44 20 7946 0958", "Item 4 of the report", "Report 2023", "The document has 412 words", "Invoice total: 4,250",
		"Form 1040", "Section 12.4", "a report on 15 rivers", "Invoice period: 01/2024", "Model railway, 1:87", "case SHA384: return x;", "It is required in new applications. RSASSA-PKCS1 is", "Architectures, Protocols and Applications 234-244, 1994",
	} {
		if got := facts("Invoice", line).IDs; len(got) != 0 {
			t.Errorf("%q gives %+v", line, got)
		}
	}
}

func TestSensitiveNumbersAreNeverTaken(t *testing.T) {
	for _, line := range []string{
		"Account number: 40021977", "Customer account no. AC-20331", "Card number: 4111 1111 1111 1111", "Invoice reference: 4111111111111111", "IBAN: DE89370400440532013000",
		"Reference: DE89370400440532013000", "Passport number: X1234567", "Patient ID: P-20331", "Document number: 078-05-1120", "Password reference: hunter22",
		"Social security number: 078051120", "Driving licence no: AB-20331", "Member number: M-20331", "API key ID: AKIA20331ABCD", "Reference: sk_" + "live_9f8a7b6c5d4e3f2a1b0c9d8e7f6a5b4c",
		"Tax ID: 12-3456789", "Employee number: E-20331", "NHS number: 943 476 5919",
		"Orders: 1-800-338-6887", "Order: 800-338-6887", "Purchase order: 020-7946-0958", "Reference: 0207.946.0958", "Order no. 0033-1-70-18-99-00",
	} {
		s := facts("Report", line)
		if len(s.IDs) != 0 {
			t.Errorf("%q gives %+v", line, s.IDs)
		}
	}
}

func TestUncertainRecordsAreMarkedAndMustNotBeKept(t *testing.T) {
	for _, c := range []struct {
		line string
		held bool
	}{
		{"Report number: SR-104", false},
		{"Case number: C-20331", true},
		{"Application no: A-20331", true},
		{"Transaction ID: T-20331", true},
		{"Invoice number: 2024-0001-0002", true},
		{"Report number: 2024000117", true}, // nine and more digits can be anything
		{"Document ID: 6f1b0c9e-52aa-4a2e-9c0e-1f2d3c4b5a69", true},
	} {
		s := facts("Report", c.line)
		if len(s.IDs) != 1 || s.Withheld != c.held {
			t.Errorf("%q: %d ids, withheld %v", c.line, len(s.IDs), s.Withheld)
		}
	}
	// An ordinary number in a document about a person.
	if s := facts("Laboratory report", "Report number: SR-104", "Patient: A. Novak", "Date of birth: 3 March 1961"); len(s.IDs) != 1 || !s.Withheld {
		t.Errorf("a report about a patient: %+v", s)
	}
}

func TestDistinctionsInIDsAreKept(t *testing.T) {
	v := func(s string) uint64 { return facts("Invoice", "Invoice number: "+s).IDs[0].Value }
	for _, p := range [][2]string{{"00123-A", "123-A"}, {"A-1234", "A1234"}, {"A/1234", "A-1234"}, {"A-12.34", "A-1234"}} {
		if v(p[0]) == v(p[1]) {
			t.Errorf("%q and %q are taken for one id", p[0], p[1])
		}
	}
	if v("inv-2024-7") != v("INV\u20112024\u20117") {
		t.Error("case and kinds of hyphens matter")
	}
	a, b := facts("Invoice", "Invoice number: A-20331"), facts("Purchase order", "Purchase order number: A-20331")
	if a.IDs[0].Type == b.IDs[0].Type {
		t.Error("types are mixed up")
	}
}

func TestTwoOwnIDsContradict(t *testing.T) {
	s := facts("Invoice", "Invoice number: A-20331", "Invoice number: A-20999")
	if !s.Rivals || slices.ContainsFunc(s.IDs, func(i relate.StatedID) bool { return i.Role == relate.Own }) {
		t.Errorf("%+v", s)
	}
}

func TestIssuers(t *testing.T) {
	a := facts("Harbour Tools Ltd", "Invoice", "Invoice number: 00123", "Bill to: Novak & Sons Limited")
	b := facts("Invoice", "Supplier: Harbour Tools Limited", "Invoice number: 00123")
	c := facts("Harbor Tools Inc", "Invoice", "Invoice number: 00123")
	d := facts("Purchase order", "Buyer: Novak & Sons Ltd", "Supplier: Harbour Tools Ltd", "PO number: 7712-A")
	if a.Issuer == 0 || a.Issuer != b.Issuer || a.Issuer == c.Issuer || d.Issuer == a.Issuer || d.Issuer == 0 {
		t.Errorf("issuers %x %x %x %x", a.Issuer, b.Issuer, c.Issuer, d.Issuer)
	}
	if !slices.Contains(d.Orgs, a.Issuer) || !slices.Contains(a.Orgs, d.Issuer) {
		t.Errorf("each names the other: %x %x", a.Orgs, d.Orgs)
	}
	// A person is not an organisation, and is not kept in any form.
	if p := facts("Invoice", "Supplier: Ada Novak", "Bill to: Ben Brandt"); p.Issuer != 0 || len(p.Orgs) != 0 {
		t.Errorf("a person is taken for an organisation: %+v", p)
	}
}

func stamps(all []relate.Stamp) (out []string) {
	for _, s := range all {
		b, _ := json.Marshal(s.Number)
		out = append(out, s.Class+string(b))
	}
	return out
}

// Firms often share the end of a name, such as a place.
func TestPartOfANameIsNoOrganisation(t *testing.T) {
	a := facts("Hoffman Ashford Limited", "Invoice", "Invoice number: 4711")
	b := facts("Abbott Ashford Limited", "Delivery note", "The goods of Abbott Ashford Limited were left at the gate.")
	if common := slices.ContainsFunc(a.Orgs, func(h uint64) bool { return slices.Contains(b.Orgs, h) }); common || len(b.Orgs) != 1 {
		t.Errorf("%x and %x", a.Orgs, b.Orgs)
	}
	if c := facts("The Abbott Ashford Limited", "Invoice"); c.Issuer != b.Issuer {
		t.Error("an article makes it another firm")
	}
	// The first word of a sentence is no part of the name.
	for _, line := range []string{"The Abbott Ashford Limited sent it.", "Dear Abbott Ashford Limited, thank you.", "From Abbott Ashford Limited we got it."} {
		if c := facts("Letter", line); !slices.Contains(c.Orgs, b.Issuer) {
			t.Errorf("%q: %x, want %x", line, c.Orgs, b.Issuer)
		}
	}
}

func TestStatedVersions(t *testing.T) {
	for _, c := range []struct {
		lines []string
		want  string
	}{
		{[]string{"Maintenance Manual", "Version 3.2"}, "version[3,2]"},
		{[]string{"Maintenance Manual, Revision C"}, "revision[-3]"},
		{[]string{"Maintenance Manual", "Rev. 4", "March 2024"}, "revision[4]"},
		{[]string{"Maintenance Manual v1.10"}, "version[1,10]"},
		{[]string{"Handbook", "Second edition"}, "edition[2]"},
		{[]string{"Handbook", "3rd edition"}, "edition[3]"},
		{[]string{"Strategy", "Draft 2"}, "draft[2]"},
		{[]string{"HTTPBIS Working Group", "draft-ietf-example-core-07"}, "draft[7]"},
		{[]string{"Manual", "This program needs Python version 3.10 or later."}, ""},
		{[]string{"Manual", "Version 3 March 2024"}, ""},
		{[]string{"Manual", "Version 1.0", "Version 2.0"}, ""}, // which one is it?
		{[]string{"Manual", "Revision A new way of working"}, ""},
	} {
		if got := strings.Join(stamps(facts(c.lines...).Versions), " "); got != c.want {
			t.Errorf("%q: got %q, want %q", c.lines, got, c.want)
		}
	}
	s := facts("Manual", "Revision 4", "This revision supersedes revision 3.")
	if got := strings.Join(stamps(s.Replaces), " "); got != "revision[3]" {
		t.Errorf("replaces %q", got)
	}
	s = facts("Manual", "Version 1.2", "Revision history", "1.0", "2024-01-05", "First issue", "1.1", "2024-02-09", "New figures", "1.2", "2024-03-01", "Corrections")
	if got := strings.Join(stamps(s.History), " "); got != "version[1,0] version[1,1] version[1,2]" {
		t.Errorf("history %q", got)
	}
}

func TestStatedDates(t *testing.T) {
	for _, c := range []struct {
		lines []string
		want  string
	}{
		{[]string{"Manual", "Date: 5 March 2024"}, "issued 2024-3-5"},
		{[]string{"Manual", "Last updated: 2024-03-05"}, "revised 2024-3-5"},
		{[]string{"Manual", "Published March 5, 2024"}, "issued 2024-3-5"},
		{[]string{"Manual", "March 2024"}, "issued 2024-3-0"},
		{[]string{"Working Group              A. Writer", "Intended status: Informational          March 5, 2019", "Expires: September 6, 2019"}, "issued 2019-3-5"},
		{[]string{"Manual", "Date: 25/03/2024"}, "issued 2024-3-25"},
		{[]string{"Manual", "Date: 03/05/2024"}, ""}, // March or May
		{[]string{"Manual", "Due date: 5 March 2024"}, ""},
		{[]string{"Manual", "Date of birth: 5 March 1961"}, ""},
		{[]string{"Manual", "The bridge opened on 5 March 1961."}, ""},
	} {
		got := ""
		for _, d := range facts(c.lines...).Dates {
			got += strings.TrimSpace(strings.Join([]string{d.Label, join(d)}, " "))
		}
		if got != c.want {
			t.Errorf("%q: got %q, want %q", c.lines, got, c.want)
		}
	}
}

func join(d relate.Day) string {
	b, _ := json.Marshal([]int{d.Year, d.Month, d.Day})
	return strings.ReplaceAll(strings.Trim(string(b), "[]"), ",", "-")
}

func TestStatus(t *testing.T) {
	for line, want := range map[string]uint8{"DRAFT": relate.Draft, "Status: Final": relate.Final, "Revised": relate.Revised, "Final results of the season": 0, "Draft horses": 0} {
		if got := facts("Budget", line).Status; got != want {
			t.Errorf("%q: %d", line, got)
		}
	}
}

func TestLettersIgnoreOrderAndWordBreaksAndNothingElse(t *testing.T) {
	a := facts("Users may upload 25 files.", "Name Price", "Storage 40")
	same := []relate.Facts{
		facts("Usersmay upload 25 files.", "Storage 40", "Name Price"),
		facts("1. Users may upload 25 files.", "2. Name Price", "3. Storage 40"),
	}
	for i, b := range same {
		if a.Letters[0] != b.Letters[0] || a.Numbers != b.Numbers {
			t.Errorf("%d: differs", i)
		}
	}
	for _, l := range []string{"Users may upload 35 files.", "Users may not upload 25 files."} {
		if b := facts(l, "Name Price", "Storage 40"); a.Letters[0] == b.Letters[0] && a.Numbers == b.Numbers {
			t.Errorf("%q looks the same", l)
		}
	}
	// The title page that an EPUB gets is left out of the second value.
	book := document("My Book", "Users may upload 25 files.", "Name Price", "Storage 40")
	book.Format = "epub"
	for i := range book.Blocks[1:] {
		book.Blocks[i+1].Page = 2
	}
	if b := Read(book, key); len(b.Letters) != 2 || b.Letters[1] != a.Letters[0] {
		t.Errorf("%x, %x", b.Letters, a.Letters)
	}
}

func TestPagesAreHashedWithTheirHeaders(t *testing.T) {
	long := strings.Repeat("some words on this page ", 6)
	d := document("x")
	d.PageTexts = []string{"Header\n" + long + "one", "short", "Header\n" + long + "three"}
	s := Read(d, key)
	one := document("x")
	one.PageTexts = []string{"header " + long + "three"}
	if p := Read(one, key).Pages; len(s.Pages) != 3 || s.Pages[1] != 0 || s.Pages[0] == s.Pages[2] || len(p) != 1 || p[0] != s.Pages[2] {
		t.Errorf("%x, %x", s.Pages, p)
	}
}

func TestFactsAreBoundedAndHoldNoText(t *testing.T) {
	var lines []string
	for i := range 3000 {
		lines = append(lines, "See invoice INV-"+strings.Repeat("7", 1+i%4)+string(rune('A'+i%26))+string(rune('A'+i/26%26))+string(rune('A'+i/676))+"-55 of Harbour Tools Ltd")
	}
	s := facts(append([]string{"Report", "Report number: SR-104"}, lines...)...)
	if len(s.IDs) != MostIDs || s.Dropped == 0 || !slices.ContainsFunc(s.IDs, func(i relate.StatedID) bool { return i.Role == relate.Own }) {
		t.Errorf("%d ids, %d dropped", len(s.IDs), s.Dropped)
	}
	b, _ := json.Marshal(s)
	for _, w := range []string{"SR-104", "Harbour", "harbour", "INV"} {
		if bytes.Contains(b, []byte(w)) {
			t.Errorf("the record holds %q", w)
		}
	}
	other := Read(document("Report", "Report number: SR-104"), bytes.Repeat([]byte{4}, 32))
	if other.Key == s.Key || other.IDs[0].Value == s.IDs[0].Value {
		t.Error("the key changes nothing")
	}
}

func TestTouchesNothingOutside(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(f)
		for _, bad := range []string{`"os"`, `"net`, `"os/exec"`, `"io/fs"`} {
			if bytes.Contains(b, []byte(bad)) {
				t.Errorf("%s imports %s", f, bad)
			}
		}
	}
}
