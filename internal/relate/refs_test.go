package relate_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

const (
	harbour = "Harbour Tools Ltd\n"
	mill    = "Millbrook Paper GmbH\n"
)

func groups(r relate.Result) (out []string) {
	for _, g := range r.SharedIDs {
		line := string(g.Type) + ": " + strings.Join(g.Files, " ") + " " + string(g.Strength)
		if g.Reading != nil {
			line += " / " + g.Reading.What + " " + string(g.Reading.Strength)
		}
		out = append(out, line)
	}
	return out
}

func TestReferencesHaveADirection(t *testing.T) {
	r := linked(t,
		stated("invoice", harbour+"Invoice\nInvoice number: INV-2024-0117\nPurchase order: PO-88213\nBill to: Novak & Sons Ltd"),
		stated("order", "Novak & Sons Ltd\nPurchase order\nPO number: PO-88213\nSupplier: Harbour Tools Ltd"),
		stated("delivery", harbour+"Delivery confirmation\nDelivery note no: DN-5521\nInvoice: INV-2024-0117"),
		stated("other", mill+"Invoice\nInvoice number: INV-2024-0900\nPurchase order: PO-99120"))
	check(t, "references", readings(r),
		"invoice refers-to order possible / same-transaction possible",
		"delivery refers-to invoice possible / same-transaction possible")
	check(t, "groups", groups(r))
	if e := r.Relations[0].Evidence[0]; e.Origin != relate.Stated || strings.Contains(e.What, "88213") {
		t.Errorf("%+v", e)
	}
}

func TestOneNumberOfTwoSuppliers(t *testing.T) {
	a := stated("a", harbour+"Invoice\nInvoice number: 00123")
	b := stated("b", mill+"Invoice\nInvoice number: 00123")
	r := linked(t, a, b)
	check(t, "no link", append(readings(r), groups(r)...))
	if r.Summary.References.Apart != 1 {
		t.Errorf("%+v", r.Summary.References)
	}
	// The organisation decides which one is meant.
	note := stated("note", mill+"Delivery note\nDelivery note no: DN-5521\nInvoice: 00123")
	check(t, "by organisation", readings(linked(t, a, b, note)), "note refers-to b possible / same-transaction possible")
	// Without one, nothing does.
	bare := stated("bare", "Delivery note\nDelivery note no: DN-5521\nInvoice: 00123")
	check(t, "ambiguous", readings(linked(t, a, b, bare)), "bare refers-to a|b insufficient")
	// And a short number alone is no link to somebody else's invoice.
	check(t, "another one's", readings(linked(t, a, note)))
	check(t, "unknown", readings(linked(t, a, bare)), "bare refers-to a insufficient")
}

func TestLongIDsOfStrangersAreInsufficient(t *testing.T) {
	r := linked(t, stated("a", harbour+"Invoice\nInvoice number: INV-2024-0117"),
		stated("b", mill+"Delivery note\nDelivery note no: DN-5521\nInvoice: INV-2024-0117"))
	check(t, "strangers", readings(r), "b refers-to a insufficient")
	if len(r.Relations[0].Conflicts) == 0 {
		t.Error("the contradiction is not told")
	}
}

func TestVersionsAreNotChosenBetween(t *testing.T) {
	b := body("report")
	r := linked(t,
		stated("r1.txt", "Report\nReport number: SR-104\nRevision 1\n"+b),
		stated("r2.txt", "Report\nReport number: SR-104\nRevision 2\n"+edited(b, 3, "x")),
		stated("letter", "Dear Ms Novak,\nplease find our answer to report SR-104 below."))
	got := readings(r)
	if !slices.Contains(got, "letter refers-to r1.txt|r2.txt insufficient") {
		t.Errorf("%q", got)
	}
	check(t, "one id, one document", groups(r))
}

func TestTwoFormatsAreOneTarget(t *testing.T) {
	text := harbour + "Invoice\nInvoice number: INV-2024-0117\nTotal due: 1,250.00\n" + body("terms")
	r := linked(t, stated("a.docx", text), stated("a.pdf", text), stated("c.rtf", strings.Replace(text, "Total due", "Totaldue", 1)),
		stated("letter", harbour+"Reminder\nWe wait for the payment of invoice INV-2024-0117."))
	if got := readings(r); !slices.Contains(got, "letter refers-to a.docx possible / same-transaction possible") {
		t.Errorf("%q", got)
	}
}

func TestProjectsAreContext(t *testing.T) {
	doc := func(name, id string, projects ...string) relate.File {
		text := harbour + "Report\nReport number: " + id + "\n"
		for _, p := range projects {
			text += "Project code: " + p + "\n"
		}
		return stated(name, text)
	}
	r := linked(t, doc("a", "SR-101", "NB-2217"), doc("b", "SR-102", "NB-2217", "KL-9004"), doc("c", "SR-103", "KL-9004"))
	check(t, "relations", readings(r))
	check(t, "groups", groups(r), "project: a b proven / same-project possible", "project: b c proven / same-project possible")
}

func TestAModelNumberIsOnlyASubject(t *testing.T) {
	r := linked(t, stated("a", harbour+"Manual\nModel: HX-2200"), stated("b", mill+"Quotation\nModel: HX-2200"))
	check(t, "groups", groups(r), "product: a b proven / same-subject insufficient")
}

func TestAnIDThatNobodyStatesAsItsOwn(t *testing.T) {
	r := linked(t, stated("a", harbour+"Invoice\nInvoice number: INV-2024-0117\nPurchase order: PO-88213"),
		stated("b", harbour+"Invoice\nInvoice number: INV-2024-0122\nPurchase order: PO-88213"))
	check(t, "groups", groups(r), "purchase order: a b proven / same-transaction possible")
	check(t, "relations", readings(r))
}

func TestACommonSourceIsNoLink(t *testing.T) {
	r := linked(t, stated("a", "Request for Comments: 7230\nsee RFC 5234"), stated("b", "Request for Comments: 7231\nsee RFC 5234"))
	check(t, "groups", append(groups(r), readings(r)...))
	if r.Summary.References.Unmatched != 2 {
		t.Errorf("%+v", r.Summary.References)
	}
}

func TestTwoDocumentsWithOneOwnID(t *testing.T) {
	r := linked(t, stated("a", harbour+"Invoice\nInvoice number: INV-2024-0117\nTotal due: 100.00"),
		stated("b", harbour+"Invoice\nInvoice number: INV-2024-0117\nTotal due: 9,100.00"))
	check(t, "groups", groups(r), "invoice: a b proven / same-id possible")
	if r.Summary.References.Apart != 0 {
		t.Errorf("%+v", r.Summary.References)
	}
}

func TestStatementsAboutReplacing(t *testing.T) {
	r := linked(t,
		stated("new", "Request for Comments: 7230\nObsoletes: 2616\nUpdates: 2817"),
		stated("old", "Request for Comments: 2616\nA protocol"),
		stated("changed", "Request for Comments: 2817\nAnother one"),
		stated("s1", "Report\nReport no: SR-104\nSuperseded by report SR-105"),
		stated("s2", "Report\nReport no: SR-105"))
	check(t, "relations", readings(r), "new says-it-replaces old possible", "new says-it-amends changed possible", "s2 says-it-replaces s1 possible")
}

func TestReferencesGrowWithFilesAndNotWithPairs(t *testing.T) {
	var files []relate.File
	for i := range 3000 {
		files = append(files, stated(fmt.Sprintf("i%04d", i), harbour+fmt.Sprintf("Invoice\nInvoice number: INV-2024-%05d\nPurchase order: PO-88213\nProject code: NB-2217", i)))
	}
	for i := range 3000 {
		files = append(files, stated(fmt.Sprintf("o%04d", i), harbour+"Purchase order\nPO number: PO-88213\nAmount: "+fmt.Sprint(i)))
	}
	r := linked(t, files...)
	if n := len(r.Relations); n != 3000 || len(r.Relations[0].Candidates) != 5 || r.Relations[0].Fits != 3000 {
		t.Errorf("%d relations", n)
	}
	if got := len(r.SharedIDs); got != 2 {
		t.Errorf("%d groups", got)
	}
}

func TestRecognisedIDsLowerEveryStrength(t *testing.T) {
	r := linked(t, stated("a", harbour+"Quotation\nProject code: NB-2217"), stated("b", harbour+"Receipt\nProject code: NB-2217", recognised))
	check(t, "groups", groups(r), "project: a b possible / same-project possible")
}

func TestFactsOfOtherKeysAreNotCompared(t *testing.T) {
	a, b := stated("a", harbour+"Receipt\nProject code: NB-2217"), stated("b", harbour+"Quotation\nProject code: NB-2217")
	b.Facts.Key = "another"
	r := linked(t, a, b)
	check(t, "groups", groups(r))
	if r.Summary.References.OtherRules != 1 {
		t.Errorf("%+v", r.Summary.References)
	}
}
