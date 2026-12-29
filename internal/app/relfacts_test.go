package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/vlm"
)

func office(t *testing.T) string {
	dir := t.TempDir()
	terms := strings.Repeat("Payment is due thirty days after delivery, and late payments bear interest at the usual rate of the bank. ", 3) + "\n"
	manual := ""
	for i := range 12 {
		manual += "Chapter " + string(rune('A'+i)) + " tells how part " + strings.Repeat(string(rune('a'+i)), 5) + " is taken out, cleaned with " + strings.Repeat(string(rune('n'+i)), 4) + " and put back by one person.\n"
	}
	put(t, dir, map[string][]byte{
		"f1": []byte("Harbour Tools Ltd\nInvoice\nInvoice number: INV-2024-0117\nPurchase order: PO-88213\nBill to: Novak & Sons Ltd\n" + terms),
		"f2": []byte("Novak & Sons Ltd\nPurchase order\nPO number: PO-88213\nSupplier: Harbour Tools Ltd\nPlease deliver before noon.\n"),
		"f3": []byte("Pump Manual\nRevision 2\n" + manual),
		"f4": []byte("Pump Manual\nRevision 3\n" + strings.Replace(manual, "cleaned", "washed", 2)),
		"f5": []byte("Laboratory report\nReport number: SR-771\nPatient: A. Novak\nProject code: NB-2217\n"),
	})
	return dir
}

func facts() RelateScan {
	c := texts()
	c.Versions, c.References = true, true
	return c
}

func factsTold(t *testing.T, dir string, r Relations) (out []string) {
	t.Helper()
	names := map[string]string{}
	for _, f := range r.Files {
		names[f.ID] = filepath.Base(f.Path)
	}
	for _, x := range r.Relations {
		if x.Type == "refers-to" {
			out = append(out, names[x.From]+" refers-to "+names[x.To])
		}
	}
	for _, f := range r.Families {
		for _, s := range f.Steps {
			out = append(out, names[s.Earlier]+" before "+names[s.Later])
		}
	}
	return out
}

func TestFactsAreReportedWithoutValues(t *testing.T) {
	dir := office(t)
	before := tree(t, dir)
	r := relateFolder(t, facts(), dir)
	if got := factsTold(t, dir, r); !slices.Equal(got, []string{"f1 refers-to f2", "f3 before f4"}) || !r.Complete {
		t.Errorf("%q, %q", got, r.Incomplete)
	}
	if r.FactScan == nil || r.FactScan.Read != 5 || r.FactScan.Withheld != 1 || r.Versions["facts"] == "" {
		t.Errorf("%+v %v", r.FactScan, r.Versions)
	}
	b, _ := json.Marshal(r)
	for _, secret := range []string{"0117", "88213", "SR-771", "Harbour", "Novak", "novak", `"value"`, `"orgs"`, `"letters"`} {
		if bytes.Contains(b, []byte(secret)) {
			t.Errorf("the report holds %q", secret)
		}
	}
	// Hashes use a new key each time, and the result does not depend on it.
	again := relateFolder(t, facts(), dir)
	again.Millis = r.Millis
	if c, _ := json.Marshal(again); !bytes.Equal(b, c) {
		t.Errorf("two runs differ:\n%s\n%s", b, c)
	}
	if !slices.Equal(before, tree(t, dir)) {
		t.Error("the files changed")
	}
}

func TestWithoutTheOptionsThereAreNoFacts(t *testing.T) {
	b, _ := json.Marshal(relateFolder(t, texts(), office(t)))
	for _, word := range []string{`"factScan`, `"families`, `"sharedIds`, `"references`, `"facts`, "refers-to"} {
		if bytes.Contains(b, []byte(word)) {
			t.Errorf("the report mentions %q", word)
		}
	}
}

func TestIDsAreKeptOnlyOnRequestAndApartFromTheirKey(t *testing.T) {
	dir, private := office(t), t.TempDir()
	path, keyPath := filepath.Join(private, "journal"), filepath.Join(private, "ids.key")
	run := func(change func(*RelateScan)) Relations {
		t.Helper()
		j, err := vlm.OpenJournal(path)
		if err != nil {
			t.Fatal(err)
		}
		defer j.Close()
		c := facts()
		c.Journal = j
		if change != nil {
			change(&c)
		}
		return relateFolder(t, c, dir)
	}
	journal := func() []byte { b, _ := os.ReadFile(path); return b }
	keep := func(c *RelateScan) {
		key, err := IDKey(keyPath)
		if err != nil {
			t.Fatal(err)
		}
		c.IDKey = key
	}
	run(nil)
	if bytes.Contains(journal(), []byte("facts|")) || !bytes.Contains(journal(), []byte("text|")) {
		t.Error("ids are kept without being asked for")
	}
	first := run(keep)
	if s := first.FactScan; s.Read != 5 || s.Kept != 4 || s.Withheld != 1 {
		t.Errorf("%+v", s)
	}
	key, _ := os.ReadFile(keyPath)
	if st, _ := os.Stat(keyPath); len(key) < 64 || st.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("the key: %d bytes, %v", len(key), st.Mode())
	}
	// The digits of an id can stand inside a hash by chance, so look for all of it.
	ids := regexp.MustCompile(`(?i)(^|[^0-9])(88213|SR-?771|INV-?2024|2024-?0117|NB-?2217)([^0-9]|$)`)
	if b := journal(); bytes.Contains(b, bytes.TrimSpace(key)) || ids.Match(b) || bytes.Count(b, []byte(`"facts|`)) != 4 {
		t.Error("the journal holds the key, an id or a record that may be about a person")
	}
	second := run(keep)
	if s := second.FactScan; s.Read != 1 || s.Reused != 4 {
		t.Errorf("%+v", s)
	}
	if got := factsTold(t, dir, second); !slices.Equal(got, factsTold(t, dir, first)) {
		t.Errorf("%q", got)
	}
	// Another key makes the old records useless, and they are not compared.
	keyPath = filepath.Join(private, "other.key")
	if s := run(keep).FactScan; s.Reused != 0 || s.OtherRules != 4 {
		t.Errorf("%+v", s)
	}
	j, _ := vlm.OpenJournal(path)
	if n, err := ForgetIDs(j); err != nil || n != 8 {
		t.Errorf("%d %v", n, err)
	}
	j.Close()
	if b := journal(); bytes.Contains(b, []byte("facts|")) || !bytes.Contains(b, []byte("text|")) {
		t.Error("ids are left, or signatures are gone")
	}
}

func TestIDKeysAreChecked(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad")
	_ = os.WriteFile(bad, []byte("not a key"), 0o600)
	if _, err := IDKey(bad); err == nil {
		t.Error("anything is taken for a key")
	}
	if os.PathSeparator == '/' {
		p := filepath.Join(dir, "open")
		if _, err := IDKey(p); err != nil {
			t.Fatal(err)
		}
		_ = os.Chmod(p, 0o644)
		if _, err := IDKey(p); err == nil {
			t.Error("a key that others can read is used")
		}
	}
}

func TestIDsBeyondTheLimitAreCounted(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("Statement\n")
	for i := range 400 {
		b.WriteString("see invoice INV-2024-" + string(rune('A'+i%26)) + string(rune('A'+i/26)) + "77\n")
	}
	put(t, dir, map[string][]byte{"many": []byte(b.String())})
	r := relateFolder(t, facts(), dir)
	if r.Complete || !slices.ContainsFunc(r.Incomplete, func(s string) bool { return strings.HasPrefix(s, "ids, ") }) {
		t.Errorf("%q", r.Incomplete)
	}
}

// Sampling depends on the key, so a run without a journal must not draw one.
func TestSameFilesGiveTheSameKey(t *testing.T) {
	files := func(sizes ...int64) *relater {
		s := &relater{pool: &pipeline{}}
		for i, n := range sizes {
			u := relatedUnit{}
			u.Path, u.Bytes, u.Content = fmt.Sprint(i), n, fmt.Sprint("sum ", n)
			s.files = append(s.files, u)
		}
		return s
	}
	a := files(3, 1, 2).key()
	if b := files(2, 3, 1).key(); len(a) != 32 || !bytes.Equal(a, b) {
		t.Error("the same files gave two keys")
	}
	if b := files(3, 1).key(); bytes.Equal(a, b) {
		t.Error("other files gave the same key")
	}
	s := files(3, 1, 2)
	var err error
	if s.Journal, err = vlm.OpenJournal(filepath.Join(t.TempDir(), "journal")); err != nil {
		t.Fatal(err)
	}
	defer s.Journal.Close()
	if b := s.key(); bytes.Equal(a, b) || !bytes.Equal(b, s.key()) {
		t.Error("a journal keeps what is hashed with its key, so the key has to be random")
	}
}
