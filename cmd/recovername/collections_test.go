package main

import (
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/analyzecmd"
	"github.com/djblackett/bootdev-hackathon/internal/collect"
)

// answer runs a command with lines as its input.
func answer(t *testing.T, lines string, args ...string) (string, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "in")
	mustWriteFile(t, path, lines)
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = f
	defer func() { os.Stdin = old; f.Close() }()
	return capture(t, args...)
}

func prints(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	all, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range all {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		st, err2 := e.Info()
		if err != nil || err2 != nil {
			t.Fatal(err, err2)
		}
		sum := sha256.Sum256(b)
		out[e.Name()] = string(sum[:]) + st.ModTime().String() + st.Mode().String()
	}
	return out
}

func TestCollectionsWorkflow(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	defer analyzecmd.UseForTests(nil, nil)()
	dir, review := t.TempDir(), filepath.Join(t.TempDir(), "review")
	things := strings.Fields("bolt cable girder rivet pylon railing walkway lamp drain hinge anchor beam plate sensor gauge ladder")
	body := func(n string) string {
		text := "# Harbor Bridge Inspection Handbook\n\nVersion " + n + "\n\n"
		for i, x := range things {
			text += "The " + x + " near the " + things[(i*5+3)%16] + " was tested before the " + things[(i*7+1)%16] + ", and its " + things[(i*3+2)%16] + " was replaced by hand.\n\n"
		}
		return text + "End of the chapter about version " + n + ".\n"
	}
	mustWriteFile(t, filepath.Join(dir, "a.md"), body("1.0"))
	mustWriteFile(t, filepath.Join(dir, "b.md"), body("2.0"))
	mustWriteFile(t, filepath.Join(dir, "copy.md"), body("2.0"))
	mustWriteFile(t, filepath.Join(dir, "z.md"), "# Notes about bread\n\nFlour, water, salt and time are all that this loaf needs.\n")
	before := prints(t, dir)
	run := func(args ...string) (string, error) {
		return capture(t, append([]string{"collections", args[0], "--dir", review}, args[1:]...)...)
	}
	must := func(want string, args ...string) string {
		t.Helper()
		text, err := run(args...)
		if err != nil || !strings.Contains(text, want) {
			t.Fatalf("%v: %v, without %q\n%s", args, err, want, text)
		}
		return text
	}
	must("4 files with 3 different contents, 2 collections", "scan", "--quiet", "--vision-dir", t.TempDir(), dir)
	id := strings.Fields(must("versions-", "list", "--kind", "versions"))[0]
	must("equal-files-", "list", "--kind", "equal-files")
	must("notes-about-bread", "list", "--unassigned")
	must("states: version 2.0", "show", id)
	must("accepted", "accept", id[:12])
	must(`"bridge-handbook"`, "rename", "--name", "bridge-handbook", id)
	must("your choice", "show", strings.Fields(must("edited", "prefer", "--members", "2", id))[0])
	must("accepted=1", "list", "--state", "accepted")
	text := must("documents/bridge-handbook/", "plan", "--quiet")
	if !strings.Contains(text, "review/duplicates/") || !strings.Contains(text, "unsorted/documents/") {
		t.Fatal(text)
	}
	must("the plan is valid", "check", "--quiet")
	must("the plan is valid", "check", "--quiet", "--output", t.TempDir())

	// An edited plan is checked again.
	planned := filepath.Join(review, "plan.json")
	b, err := os.ReadFile(planned)
	if err != nil {
		t.Fatal(err)
	}
	var p collect.Plan
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	save := func(change func()) {
		change()
		b, _ := json.Marshal(p)
		if err := os.WriteFile(planned, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	save(func() { p.Items[0].Folder = "handbooks/bridges" })
	must("the plan is valid", "check", "--quiet")
	save(func() { p.Items[0].Folder = "../out" })
	if text, err := run("check", "--quiet"); analyzecmd.ExitCode(err) != 1 || !strings.Contains(text, "leads out") {
		t.Errorf("%v\n%s", err, text)
	}
	save(func() { p.Items[0].Folder = "handbooks" })
	if _, err := run("plan", "--quiet"); err == nil || !strings.Contains(err.Error(), "may hold your edits") {
		t.Errorf("an edited plan was replaced: %v", err)
	}
	if got := prints(t, dir); len(got) != len(before) {
		t.Fatal("files came or went")
	} else {
		for n := range before {
			if got[n] != before[n] {
				t.Errorf("%s was changed", n)
			}
		}
	}
	entries, err := os.ReadDir(review)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if st, err := e.Info(); err != nil || runtime.GOOS != "windows" && st.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s is not private", e.Name())
		}
	}

	// A decision survives another scan, until a file behind it changes.
	must("accepted=1", "scan", "--quiet", "--again", "--vision-dir", t.TempDir(), dir)
	mustWriteFile(t, filepath.Join(dir, "a.md"), body("1.1"))
	if text, err := run("check", "--quiet"); analyzecmd.ExitCode(err) != 1 || !strings.Contains(text, "a.md") {
		t.Errorf("%v\n%s", err, text)
	}
	if text, err := run("plan", "--quiet", "--again"); analyzecmd.ExitCode(err) != 3 || !strings.Contains(text, "no longer counts") {
		t.Errorf("%v\n%s", err, text)
	}
	must("a decision no longer counts", "scan", "--quiet", "--again", "--vision-dir", t.TempDir(), dir)
}

func TestCollectionsReview(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	defer analyzecmd.UseForTests(nil, nil)()
	dir, review := t.TempDir(), filepath.Join(t.TempDir(), "review")
	for _, n := range []string{"a", "b", "c", "d"} {
		mustWriteFile(t, filepath.Join(dir, n+".txt"), "a list of many words that says something about "+string("xxyy"[n[0]-'a']))
	}
	if text, err := capture(t, "collections", "scan", "--quiet", "--dir", review, "--vision-dir", t.TempDir(), dir); err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	text, err := answer(t, "hello\nx 9\nn a/b\nn lists\np 2\nd\na\nr\n", "collections", "review", "--dir", review)
	for _, want := range []string{"2 collections to look at", "is no member", "cannot be used as a name", `"lists"`, "2 decided"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing", want)
		}
	}
	if err != nil || t.Failed() {
		t.Fatalf("%v\n%s", err, text)
	}
	if text, err := capture(t, "collections", "list", "--dir", review); err != nil || !strings.Contains(text, "accepted=1 rejected=1") || !strings.Contains(text, "to-review=0") {
		t.Fatalf("%v\n%s", err, text)
	}
	if text, err := answer(t, "", "collections", "review", "--dir", review, "--state", "accepted"); err != nil || !strings.Contains(text, "1 collections") {
		t.Errorf("%v\n%s", err, text)
	}
	for _, bad := range [][]string{{"scan"}, {"scan", dir}, {"scan", "--again", "--dir", filepath.Join(dir, "review"), dir}, {"scan", "--again", filepath.Join(dir, "none")}, {"build", dir}, {"build", "--verify", "x"},
		{"list", "x"}, {"list", "--kind", "x"}, {"list", "--strength", "x"}, {"list", "--state", "x"}, {"list", "--limit", "0"}, {"show"}, {"show", "none"}, {"accept"}, {"accept", "equal-files"}, {"rename", "--name", "CON", "equal"},
		{"remove", "equal"}, {"merge", "equal"}, {"reset", "none"}, {"plan", "x"}, {"plan", "--verify", "none"}, {"plan", "--workers", "0"}, {"check"}, {"check", "--plan", filepath.Join(dir, "a.txt")}} {
		args := []string{"collections", bad[0], "--dir", review}
		if text, err := capture(t, append(args, bad[1:]...)...); analyzecmd.ExitCode(err) != 1 {
			t.Errorf("%v: %v\n%s", bad, err, text)
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, "review")); err == nil {
		t.Error("a review folder was made among the files")
	}
}
