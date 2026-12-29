package docfacts

import (
	"regexp"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// label is a word that says what kind of id follows. The order matters: longer
// names come before the shorter ones they contain.
type label struct {
	pattern string
	id      relate.IDType
}

var labels = []label{
	{`purchase orders?|p\.o\.|po|bons? de commande`, relate.IDPurchase},
	{`credit (?:note|memo)s?|avoirs?`, relate.IDCredit},
	{`delivery (?:note|confirmation|receipt)s?|packing slips?|desp?patch notes?|bons? de livraison|deliver(?:y|ies)|shipments?|consignments?`, relate.IDDelivery},
	{`requests? for comments?|rfc`, relate.IDPublication},
	{`isbn(?:-1[03])?|doi`, relate.IDPublication},
	{`(?:tax |sales |commercial |proforma |pro forma )?invoices?|factures?`, relate.IDInvoice},
	{`sales orders?|work orders?|orders?|commandes?`, relate.IDOrder},
	{`quotations?|quotes?|estimates?|devis`, relate.IDQuote},
	{`receipts?|reçus?`, relate.IDReceipt},
	{`contracts?|agreements?|contrats?`, relate.IDContract},
	{`reports?|rapports?`, relate.IDReport},
	{`documents?|doc`, relate.IDDocument},
	{`projects?|projets?`, relate.IDProject},
	{`models?|products?|part|sku|modèles?|produits?`, relate.IDProduct},
	{`cases?|claims?|applications?|dossiers?|tickets?`, relate.IDCase},
	{`transactions?|payments?|remittances?`, relate.IDTransaction},
	{`references?|références?|ref|réf`, relate.IDReference},
}

const (
	qualifier = `(?:numbers?|numéros?|num|nos?\.?|nr\.?|n[°º]|ids?|codes?|references?|ref\.?)`
	value     = `[\p{L}\d][\p{L}\d]*(?:[-_./][\p{L}\d]+)*`
)

var (
	// labelled finds a label, whatever says that a value follows, and the value.
	labelled = func() *regexp.Regexp {
		var all []string
		for _, l := range labels {
			all = append(all, "("+l.pattern+")")
		}
		return regexp.MustCompile(`(?i)(?:^|[^\p{L}\d-])(?:` + strings.Join(all, "|") + `)\b\.?((?:\s*` + qualifier + `(?:[^\p{L}\d-]|$))?)(\s*[:#]*\s*)(` + value + `)`)
	}()
	// bare is a label at the end of a cell, with the value in the next one.
	bare = regexp.MustCompile(`(?i)^(?:(?:our|your)\s+)?[\p{L}. ]{2,30}(?:` + qualifier + `|ref\.?|référence|reference|[:#])\s*[:#]*$`)
	// further values after the first one of a list
	further  = regexp.MustCompile(`(?i)^\s*(?:,|;|&|and\b|et\b)(?:\s*and\b)?\s*(?:rfc\s*#?\s*)?(` + value + `)`)
	oneValue = regexp.MustCompile(`^#?\s*` + value + `$`)
	// written ids name their own type
	written  = regexp.MustCompile(`(?:^|[^\p{L}\d])\[?RFC[ -]?#?(\d{2,5})\b`)
	draftID  = regexp.MustCompile(`(?:^|[^\p{L}\d-])(draft-[a-z0-9]+(?:-[a-z0-9]+)+)-(\d\d)(?:\.txt)?\b`)
	reviseID = regexp.MustCompile(`(?i)^(.*\d.*)[-_./ ](?:rev|r|v)\.?(\d{1,3})$`)

	// private words before a value mean that it is about a person or an account.
	private = regexp.MustCompile(`(?i)\b(?:accounts?|comptes?|acct|card|carte|visa|mastercard|iban|bic|swift|routing|sort code|passports?|passeports?|licen[cs]e|permis|ssn|social security|sécurité sociale|sin|nas|nino|nhs|national|tax|vat|tva|siret|siren|ein|tin|passwords?|passcode|mot de passe|pin|secret|token|api|key|birth|naissance|dob|patients?|medical|health|insurance|assurance|members?|customers?|clients?|employees?|staff|student|phones?|tel|téléphone|mobile|fax|e-?mail|login|user(?:name)?)\b`)
	// personal words anywhere mean that a document is about a person.
	personal = regexp.MustCompile(`(?i)\b(?:patient|diagnosis|diagnosed|medical record|date of birth|date de naissance|social security|passport n|medication|prescription|next of kin|blood type)\b`)

	backward = regexp.MustCompile(`(?i)\b(?:your|votre|vos|against|under|for|per|see|in|with|of|to|from|on|regarding|re|relat\w+|concern\w+|cover\w+|pursuant|original|previous|customer|pour|selon|voir)\s*(?:the|our|a|an|la|le)?\s*$`)

	verbs = []struct {
		pattern *regexp.Regexp
		verb    relate.Verb
	}{
		{regexp.MustCompile(`(?i)\b(?:superseded|replaced|obsoleted|remplacé[es]*)\s+(?:by|par)\b`), relate.ReplacedBy},
		{regexp.MustCompile(`(?i)\b(?:supersedes?|superseding|replaces?|replacing|obsoletes?|cancels and replaces|annule et remplace|remplace)\b`), relate.Replaces},
		{regexp.MustCompile(`(?i)\b(?:amends?|amending|amendment (?:no\.? ?\d+ )?to|addendum to|updates?|modifies|modifie)\b`), relate.Amends},
	}
	numbersOnly = regexp.MustCompile(`^(?i)(?:obsoletes|updates|replaces)\s*:\s*(?:rfcs?[\s#-]*)?#?(\d{1,5})\b`)
	// speaker is what stands before a verb when a document speaks of itself.
	speaker = regexp.MustCompile(`(?i)^\W*$|\b(?:this|the present|the attached|ce|cette|le présent|la présente)\s+(?:[\p{L}-]+\s+){1,3}(?:hereby\s+|also\s+|formally\s+)?$|^\W*(?:it|and|which)\s+(?:hereby\s+|also\s+)?$`)
)

// kinds of documents that a title announces, with the type of their own id. The
// first match counts, so what is about an invoice comes before the invoice.
var kinds = []struct {
	pattern *regexp.Regexp
	name    string
	own     relate.IDType
}{
	{regexp.MustCompile(`(?i)\b(?:payment )?reminder\b|\bremittance advice\b|\bstatement\b|\brelevé\b|\brappel\b`), "letter", ""},
	{regexp.MustCompile(`(?i)\b(?:change|revision|supersession) notice\b|\bamendment\b|\baddendum\b|\bavenant\b`), "notice", ""},
	{regexp.MustCompile(`(?i)\bpurchase order\b|\bbon de commande\b`), "purchase order", relate.IDPurchase},
	{regexp.MustCompile(`(?i)\bcredit (?:note|memo)\b|\bfacture d'avoir\b`), "credit note", relate.IDCredit},
	{regexp.MustCompile(`(?i)\bdelivery (?:note|confirmation|receipt)\b|\bproof of delivery\b|\bpacking slip\b|\bdesp?patch note\b|\bbon de livraison\b`), "delivery", relate.IDDelivery},
	{regexp.MustCompile(`(?i)\border confirmation\b|\bsales order\b|\bwork order\b`), "order", relate.IDOrder},
	{regexp.MustCompile(`(?i)\binvoice\b|\bfacture\b`), "invoice", relate.IDInvoice},
	{regexp.MustCompile(`(?i)\bquotation\b|\bquote\b|\bestimate\b|\bdevis\b`), "quotation", relate.IDQuote},
	{regexp.MustCompile(`(?i)\breceipt\b|\breçu\b`), "receipt", relate.IDReceipt},
	{regexp.MustCompile(`(?i)\bcontract\b|\bagreement\b|\bcontrat\b`), "contract", relate.IDContract},
	{regexp.MustCompile(`(?i)\breport\b|\brapport\b`), "report", relate.IDReport},
}

// legal forms make a name one of an organisation. Without such a word a name
// may be a person's, and is not used at all.
var (
	legal = map[string]string{"ltd": "ltd", "limited": "ltd", "inc": "inc", "incorporated": "inc", "llc": "llc", "llp": "llp", "plc": "plc", "corp": "corp", "corporation": "corp", "gmbh": "gmbh", "ag": "ag", "sarl": "sarl", "sas": "sas", "bv": "bv", "pty": "pty", "co": "co", "company": "co",
		"university": "", "université": "", "institute": "", "institut": "", "ministry": "", "ministère": "", "department": "", "council": "", "agency": "", "agence": "", "foundation": "", "fondation": "", "association": "", "committee": "", "laboratory": "", "laboratories": "", "office": "", "bank": "", "group": "", "partners": "", "services": "", "industries": "", "supplies": ""}
	orgLabel = regexp.MustCompile(`(?i)^(supplier|vendor|seller|issued by|issuer|from|publisher|published by|fournisseur|vendeur|émetteur|buyer|purchaser|ordered by|customer|client|bill to|sold to|ship to|deliver to|acheteur|prepared for)\s*:\s*(.+)$`)
	inText   = regexp.MustCompile(`(?:\p{Lu}[\p{L}\d'’.-]*(?:\s+(?:&|and|et|of|de)\s+|\s+)){1,5}(?:Ltd|Limited|Inc|Incorporated|LLC|LLP|PLC|plc|Corp|Corporation|GmbH|AG|SARL|SAS|BV|Company)\b`)
	capital  = regexp.MustCompile(`^\p{Lu}`)
	// opening words of a sentence have a capital and are no part of a name.
	opening = map[string]bool{"the": true, "dear": true, "from": true, "to": true, "for": true, "by": true, "with": true, "at": true, "in": true, "our": true, "your": true, "between": true, "and": true, "please": true, "contact": true, "this": true, "that": true, "when": true, "if": true, "as": true, "since": true, "copyright": true, "signed": true, "on": true, "of": true, "under": true, "le": true, "la": true, "les": true, "de": true, "par": true, "pour": true, "chez": true, "avec": true, "entre": true, "et": true}
)

var (
	stampAt = regexp.MustCompile(`(?i)(^|[\s,;(\[–|-])(version|ver\.|révision|revision|rev\.?|édition|edition|issue|draft|v)\s*(?:no\.?|number|n°)?\s*[:#]?\s*(\d{1,3}(?:\.\d{1,4}){0,3}|[A-Z])\)?$`)
	ordinal = regexp.MustCompile(`(?i)\b(?:(first|second|third|fourth|fifth|sixth|seventh|eighth|ninth|tenth)|(\d{1,2})(?:st|nd|rd|th))\s+(?:\w+\s+)?edition\b`)
	oldOne  = regexp.MustCompile(`(?i)\b(?:supersedes|replaces|obsoletes|annule et remplace|remplace)\b.{0,40}?\b(version|révision|revision|rev\.?|édition|edition|issue|draft)\s*(?:no\.?|number|n°)?\s*[:#]?\s*(\d{1,3}(?:\.\d{1,4}){0,3}|[A-Z])\b`)
	history = regexp.MustCompile(`(?i)^(?:\d+\.?\s*)?(?:(?:revision|version|document|change|amendment) (?:history|log|record)|change ?log|historique des (?:versions|révisions))\W*$`)
	inTable = regexp.MustCompile(`(?i)^(v|version|rev\.?|revision)?\s*(\d{1,3}(?:\.\d{1,4}){1,3}|\d{1,2}|[A-Z])(?:\s|$)`)
	status  = regexp.MustCompile(`(?i)^(?:(?:document )?status\s*:?\s*|\(|\[)?(draft|final|revised|brouillon|provisoire|définitif|révisé)(?: version| copy| document)?\W*$`)
	classes = map[string]string{"version": "version", "ver.": "version", "v": "version", "revision": "revision", "révision": "revision", "rev": "revision", "rev.": "revision", "edition": "edition", "édition": "edition", "issue": "edition", "draft": "draft"}
	places  = []string{"first", "second", "third", "fourth", "fifth", "sixth", "seventh", "eighth", "ninth", "tenth"}
)

const months = `jan(?:uary|vier)?|feb(?:ruary)?|février|mar(?:ch|s)?|apr(?:il)?|avril|may|mai|june?|juin|july?|juillet|aug(?:ust)?|août|sep(?:t(?:ember|embre)?)?|oct(?:ober|obre)?|nov(?:ember|embre)?|dec(?:ember)?|décembre`

var (
	aDay     = `(?:(\d{4})-(\d{1,2})-(\d{1,2})|(\d{1,2})(?:st|nd|rd|th|er)?\s+(` + months + `)\.?,?\s+(\d{4})|(` + months + `)\.?\s+(\d{1,2})(?:st|nd|rd|th)?,?\s+(\d{4})|(` + months + `)\.?\s+(\d{4})|(\d{1,2})[/.](\d{1,2})[/.](\d{4}))`
	onlyDay  = regexp.MustCompile(`(?i)^` + aDay + `$`)
	labelDay = regexp.MustCompile(`(?i)^(date of issue|issue date|date issued|issued|published|publication date|effective|effective date|effective from|dated?|date de publication|publié le|last updated|updated|last revised|revised|revision date|last modified|mis à jour le)(?:\s+on)?\s*:?\s*` + aDay + `$`)
	renewed  = regexp.MustCompile(`(?i)updated|revised|revision|modified|mis à jour`)
)
