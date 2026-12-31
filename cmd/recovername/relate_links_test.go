package main

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/analyzecmd"
)

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestVersionsAndReferencesOnTheCommandLine(t *testing.T) {
	dir, private := t.TempDir(), t.TempDir()
	manual := ""
	for i := range 12 {
		manual += fmt.Sprintf("Chapter %c tells how part %s is taken out, cleaned with a dry cloth and put back by one person.\n", 'A'+i, strings.Repeat(string(rune('a'+i)), 5))
	}
	write(t, dir, "f1.txt", "Harbour Tools Ltd\nInvoice\nInvoice number: INV-2024-0117\nPurchase order: PO-88213\nBill to: Novak & Sons Ltd\n")
	write(t, dir, "f2.txt", "Novak & Sons Ltd\nPurchase order\nPO number: PO-88213\nSupplier: Harbour Tools Ltd\n")
	write(t, dir, "f3.txt", "Pump Manual\nRevision 3\n"+manual)
	write(t, dir, "f4.txt", "Pump Manual\nRevision 2\n"+strings.Replace(manual, "dry", "wet", 2))
	out, err := capture(t, "relate", "--quiet", "--versions", "--references", dir)
	if err != nil || !regexp.MustCompile(`(?s)f4\.txt.*earlier than.*f3\.txt|f3\.txt.*later than.*f4\.txt`).MatchString(out) || !regexp.MustCompile(`f1\.txt.*names.*f2\.txt`).MatchString(strings.ReplaceAll(out, "\n", " ")) {
		t.Errorf("%v\n%s", err, out)
	}
	if strings.Contains(out, "88213") {
		t.Error("the listing quotes an id")
	}
	journal, key := filepath.Join(private, "journal"), filepath.Join(private, "ids.key")
	for _, args := range [][]string{{"--keep-ids", key}, {"--references", "--keep-ids", key}, {"--references", "--journal", journal, "--keep-ids", journal}, {"--forget-ids"}} {
		if out, err := capture(t, append(append([]string{"relate", "--quiet"}, args...), dir)...); err == nil {
			t.Errorf("%q was accepted:\n%s", args, out)
		}
	}
	args := []string{"relate", "--quiet", "--references", "--journal", journal, "--keep-ids", key, dir}
	if out, err := capture(t, args...); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if b, _ := os.ReadFile(journal); !strings.Contains(string(b), `"facts|`) {
		t.Error("nothing was kept")
	}
	if out, err := capture(t, "relate", "--journal", journal, "--forget-ids"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if b, _ := os.ReadFile(journal); strings.Contains(string(b), `"facts|`) || !strings.Contains(string(b), `"text|`) {
		t.Error("the ids are still there, or more than the ids is gone")
	}
}

// Long texts are sampled, and of very many similar ones only some are checked.
// Both must not change from one run to the next.
func TestTwoRunsGiveOneReport(t *testing.T) {
	dir := t.TempDir()
	say := func(seed uint64, n int) string {
		r, b := rand.New(rand.NewPCG(seed, 1)), strings.Builder{}
		for range n {
			fmt.Fprintf(&b, "%c%c%c%c ", 'a'+r.IntN(26), 'a'+r.IntN(26), 'a'+r.IntN(26), 'a'+r.IntN(26))
		}
		return b.String()
	}
	for i := range 90 {
		text := ""
		for part := range 12 {
			text += say(uint64((i*7+part*part)%40), 350) + "\n"
		}
		write(t, dir, fmt.Sprintf("f%02d.txt", i), text+say(uint64(1000+i), 300))
	}
	told := func() string {
		out, err := capture(t, "relate", "--quiet", "--versions", "--json", dir)
		var r map[string]any
		if e := json.Unmarshal([]byte(out), &r); e != nil || err != nil && analyzecmd.ExitCode(err) != 3 {
			t.Fatal(err, e)
		}
		delete(r, "millis")
		delete(r, "memory") // the limit goes down when other programs leave little free
		b, _ := json.Marshal(r)
		return string(b)
	}
	if first := told(); first != told() {
		t.Error("two runs over the same files differ")
	}
}
