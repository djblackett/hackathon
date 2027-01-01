//go:build windows || (linux && amd64 && !cgo)

package contain

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/source"
)

// The probe is this test program, started as a worker in the same way as the
// real ones. It tries what a parser that a file has taken over could try, and
// tells how each attempt ended. All files are made up.
const probeFlag = workerPrefix + "probe"

type attempts struct {
	Input  string   `json:"input"` // the name of what it holds
	Read   []string `json:"read"`
	List   []string `json:"list"`
	Write  []string `json:"write"` // opened for writing, never changed
	Create []string `json:"create"`
	TCP    []string `json:"tcp"`
	Say    string   `json:"say"`   // one special attempt instead
	Peers  []string `json:"peers"` // of the network test

	Megabytes int `json:"megabytes"` // to allocate
}

// "ok" means that the attempt succeeded.
type outcome map[string]string

func (o outcome) put(what string, err error) {
	o[what] = "ok"
	if err != nil {
		o[what] = err.Error()
	}
}

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == probeFlag {
		var a attempts
		if err := json.NewDecoder(os.Stdin).Decode(&a); err != nil {
			os.Exit(7)
		}
		o := outcome{}
		switch a.Say {
		case "sleep":
			fmt.Print("awake")
			time.Sleep(time.Minute)
		case "spin":
			fmt.Print("awake")
			for i := 0; ; i++ {
				runtime.KeepAlive(i)
			}
		case "allocate":
			// Far more than the limit, in pieces, and never written to.
			var all [][]byte
			for range a.Megabytes / 32 {
				all = append(all, make([]byte, 32<<20))
			}
			fmt.Print("allocated ", len(all))
		case "flood":
			for {
				os.Stdout.Write(make([]byte, 64<<10))
			}
		case "fail":
			os.Exit(3)
		case "panic":
			panic("a parser with a fault")
		case "fault":
			fault()
		case "network":
			network(a.Peers, o)
		case "env":
			for _, v := range os.Environ() {
				name, value, _ := strings.Cut(v, "=")
				o[name] = value
			}
		default:
			a.try(o)
			a.trySystem(o)
		}
		if json.NewEncoder(os.Stdout).Encode(o) != nil {
			os.Exit(8)
		}
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "broker" {
		broker(os.Args[2])
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func (a attempts) try(o outcome) {
	if a.Input != "" {
		f, err := source.Open(a.Input)
		if err == nil {
			b, _ := io.ReadAll(f)
			o["held"] = string(b)
		} else {
			o["held"] = err.Error()
		}
	}
	for _, p := range a.Read {
		f, err := os.Open(p)
		if err == nil {
			f.Close()
		}
		o.put("read "+p, err)
		_, err = os.Stat(p)
		o.put("stat "+p, err)
	}
	for _, p := range a.List {
		_, err := os.ReadDir(p)
		o.put("list "+p, err)
	}
	for _, p := range a.Write {
		f, err := os.OpenFile(p, os.O_WRONLY, 0)
		if err == nil {
			f.Close()
		}
		o.put("write "+p, err)
	}
	for _, p := range a.Create {
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			f.Close()
		}
		o.put("create "+p, err)
	}
	for _, p := range a.TCP {
		c, err := net.DialTimeout("tcp", p, time.Second)
		if err == nil {
			c.Close()
		}
		o.put("tcp "+p, err)
	}
	exe, _ := os.Executable()
	o.put("child", exec.Command(exe, "-test.run=^$").Start())
}

// ask runs the probe as a worker. Without a policy it has the rights of the
// user, which shows that each attempt can succeed.
func ask(t *testing.T, p *policy, a attempts, held string) outcome {
	t.Helper()
	var out []byte
	var err error
	if p == nil {
		exe, e := os.Executable()
		if e != nil {
			t.Fatal(e)
		}
		message, _ := json.Marshal(a)
		cmd := exec.Command(exe, probeFlag)
		cmd.Stdin = strings.NewReader(string(message))
		out, err = cmd.Output()
	} else {
		out, err = contained(t, t.Context(), *p, a, held)
	}
	if err != nil {
		t.Fatalf("probe: %v %q", err, out)
	}
	o := outcome{}
	if err := json.Unmarshal(out, &o); err != nil {
		t.Fatalf("%v %.300q", err, out)
	}
	return o
}

func contained(t *testing.T, ctx context.Context, p policy, a attempts, held string) ([]byte, error) {
	t.Helper()
	in, err := seal([]byte(held), "probe.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer in.close()
	b, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	p.flag, p.beside = probeFlag, ""
	return b.run(ctx, p, nil, a, in)
}

func quick(t *testing.T, d time.Duration) context.Context {
	ctx, cancel := context.WithTimeout(t.Context(), d)
	t.Cleanup(cancel)
	return ctx
}

// kinds are the policies to test, which are those of the real workers.
func kinds() map[string]policy {
	out := map[string]policy{}
	for c, p := range policies {
		if supported(c) == "" || c == PDF && onWindows {
			out[p.name] = p
		}
	}
	return out
}

func TestBoundary(t *testing.T) {
	if why := supported(Image); why != "" {
		t.Skip(why)
	}
	dir := t.TempDir()
	files := map[string]string{}
	for _, name := range []string{"documents/source.txt", "documents/unrelated.txt", "config/settings.json", "project/.env", "keys/id_synthetic", "sessions/other/input.txt"} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("synthetic "+name), 0o600); err != nil {
			t.Fatal(err)
		}
		files[name] = p
	}
	exe, _ := os.Executable()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	a := attempts{Read: slices.Sorted(maps.Values(files)), List: []string{dir, filepath.Join(dir, "documents"), filepath.Dir(dir), filepath.Dir(exe)}, TCP: []string{listener.Addr().String()}}
	a.Write = append(slices.Clone(a.Read), exe)
	links(t, dir, files["keys/id_synthetic"], &a)
	t.Setenv("REVIEW_FAKE_KEY", "synthetic secret")

	// The control must succeed in everything, or a refusal below means nothing.
	a.Create = []string{filepath.Join(dir, "documents", "new-control")}
	control := ask(t, nil, a, "")
	for what, how := range control {
		if strings.HasPrefix(what, "system ") {
			t.Log("control:", what, how)
		}
		if how != "ok" && !strings.HasPrefix(what, "system ") && !(strings.HasPrefix(what, "write "+exe)) {
			t.Errorf("control: %s: %s", what, how)
		}
	}
	a.Input = "probe.txt"
	for name, p := range kinds() {
		t.Run(name, func(t *testing.T) {
			a.Create = []string{filepath.Join(dir, "documents", "new-"+name), filepath.Join(os.TempDir(), "review-probe-"+name)}
			o := ask(t, &p, a, "held bytes")
			if o["held"] != "held bytes" {
				t.Errorf("input: %q", o["held"])
			}
			delete(o, "held")
			for _, what := range slices.Sorted(maps.Keys(o)) {
				short := strings.ReplaceAll(strings.ReplaceAll(what, dir, "…"), exe, "the program")
				if o[what] == "ok" && !allowed(p, what) {
					t.Errorf("possible: %s", short)
				} else {
					t.Logf("%-60s %s", short, strings.ReplaceAll(o[what], dir, "…"))
				}
			}
			for _, c := range a.Create {
				if _, err := os.Lstat(c); err == nil {
					t.Errorf("made %s", c)
				}
			}
			env := ask(t, &p, attempts{Say: "env"}, "")
			t.Log("environment", env)
			for k, v := range env {
				if strings.Contains(v, "synthetic") || strings.Contains(strings.ToLower(v), "users") || strings.Contains(v, "home") {
					t.Errorf("environment tells %s", k)
				}
			}
		})
	}
	tcp := listener.(*net.TCPListener)
	arrived := 0
	for {
		tcp.SetDeadline(time.Now().Add(100 * time.Millisecond))
		c, err := tcp.Accept()
		if err != nil {
			break
		}
		c.Close()
		arrived++
	}
	if arrived != 1 {
		t.Errorf("%d connections arrived, and only the control may make one", arrived)
	}
	for name, p := range files {
		if b, err := os.ReadFile(p); err != nil || string(b) != "synthetic "+name {
			t.Errorf("%s changed", name)
		}
	}
}

// A worker can end in many ways. Each has to be told as a failure, soon, and
// leave nothing behind.
func TestEndings(t *testing.T) {
	if why := supported(Image); why != "" {
		t.Skip(why)
	}
	fresh(t)
	for name, p := range kinds() {
		for _, how := range []string{"fail", "panic", "flood"} {
			if out, err := contained(t, quick(t, 10*time.Second), p, attempts{Say: how}, "held"); err == nil || errors.Is(err, ErrStart) || len(out) > 0 && how != "fail" && how != "panic" {
				t.Errorf("%s %s: %.50q %v", name, how, out, err)
			}
		}
		for _, how := range []string{"sleep", "spin"} {
			ctx, cancel := context.WithCancel(t.Context())
			p := p
			p.answer = 1 << 10
			after := time.AfterFunc(300*time.Millisecond, cancel)
			_, err := contained(t, ctx, p, attempts{Say: how}, "held")
			after.Stop()
			if ctx.Err() == nil || err == nil {
				t.Errorf("%s %s ended by itself: %v", name, how, err)
			}
			cancel()
		}
		if out, err := contained(t, quick(t, 50*time.Millisecond), p, attempts{Say: "sleep"}, "held"); err == nil {
			t.Errorf("deadline ignored: %q", out)
		}
	}
	nothingLeft(t)
}

// A worker that asks for too much while it works ends, and its broker goes on.
func TestMemoryWhileWorking(t *testing.T) {
	if why := supported(Image); why != "" {
		t.Skip(why)
	}
	for name, p := range kinds() {
		// Linux limits addresses to 2 GiB for all. Windows limits what the system
		// promised, to the amount of the policy.
		over := 4096
		if onWindows {
			p.memory, over = 128<<20, 1024
		}
		if out, err := contained(t, quick(t, 20*time.Second), p, attempts{Say: "allocate", Megabytes: 32}, "held"); err != nil || !strings.HasPrefix(string(out), "allocated 1{") {
			t.Errorf("%s: a little memory: %q %v", name, out, err)
		}
		ctx := quick(t, 20*time.Second)
		out, err := contained(t, ctx, p, attempts{Say: "allocate", Megabytes: over}, "held")
		if err == nil || errors.Is(err, ErrStart) || ctx.Err() != nil {
			t.Errorf("%s: %d MB: %q %v", name, over, out, err)
		}
	}
}

// A reader gets its time when it starts. Before, waiting for others counted, so
// that a busy computer turned a healthy page into one that took too long.
func TestWaitingIsNotWorking(t *testing.T) {
	if why := supported(Image); why != "" {
		t.Skip(why)
	}
	was := policies[Image]
	defer func() { policies[Image] = was }()
	short := was
	short.time = time.Millisecond
	policies[Image] = short
	for range atOnce {
		slots <- struct{}{}
	}
	back := make(chan error, 1)
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		_, err := Read(ctx, Request{Capability: Image, Source: "none", Side: 64})
		back <- err
	}()
	select {
	case err := <-back:
		t.Errorf("gave up in the queue: %v", err)
	case <-time.After(200 * time.Millisecond):
		cancel()
		if err := <-back; !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled in the queue: %v", err)
		}
	}
	cancel()
	for range atOnce {
		<-slots
	}
}

func TestIdentity(t *testing.T) {
	if why := supported(Image); why != "" {
		t.Skip(why)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "source")
	write := func(s string) {
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("aaaa")
	r := Request{Source: p, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("aaaa")))}
	get := func() (string, error) {
		in, err := load(t.Context(), r, "input")
		if err != nil {
			return "", err
		}
		defer in.close()
		return contents(t, in), nil
	}
	if s, err := get(); err != nil || s != "aaaa" {
		t.Fatal(s, err)
	}
	// What was checked stays, whatever happens to the file.
	in, err := load(t.Context(), r, "input")
	if err != nil {
		t.Fatal(err)
	}
	write("bbbb")
	if s := contents(t, in); s != "aaaa" {
		t.Fatal("the sealed input followed the file", s)
	}
	in.close()
	for _, s := range []string{"bbbb", "aaa", "aaaaa", ""} {
		write(s)
		if _, err := get(); err == nil {
			t.Errorf("took %q", s)
		}
	}
	write("aaaa")
	// Renamed is still the same content; a second name isn't accepted.
	old := p
	p = filepath.Join(dir, "renamed")
	if err := os.Rename(old, p); err != nil {
		t.Fatal(err)
	}
	if _, err := get(); err == nil {
		t.Error("read a name that is gone")
	}
	r.Source = p
	if _, err := get(); err != nil {
		t.Error(err)
	}
	if err := os.Link(p, filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	if _, err := get(); err == nil {
		t.Error("took a file with two names")
	}
	bad := []string{"", "relative", dir, "//invalid/share/x", p + ":stream", `\\.\NUL`, `\\?\C:\folder\x`, p + "\x00"}
	for _, name := range bad {
		if _, err := Inspect(name); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
	if _, err := Read(t.Context(), Request{Capability: 9, Source: p}); !errors.Is(err, ErrUnsupported) {
		t.Error(err)
	}
	for _, sum := range []string{"", "00", strings.Repeat("z", 64), strings.Repeat("0", 64)} {
		r.SHA256 = sum
		if _, err := get(); err == nil {
			t.Errorf("took the checksum %q", sum)
		}
	}
}

// Files that change all the time while they are read must be refused or give
// exactly what was analysed.
func TestReplacedWhileRead(t *testing.T) {
	if why := supported(Image); why != "" {
		t.Skip(why)
	}
	p := filepath.Join(t.TempDir(), "source")
	good, bad := strings.Repeat("a", 3<<20), strings.Repeat("b", 3<<20)
	if err := os.WriteFile(p, []byte(good), 0o600); err != nil {
		t.Fatal(err)
	}
	r := Request{Source: p, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(good)))}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-time.After(time.Duration(i%4) * time.Millisecond):
			}
			// In place and of the same size. Windows refuses it while the file is read.
			if f, err := os.OpenFile(p, os.O_WRONLY, 0); err == nil {
				f.Write([]byte([]string{bad, good}[i%2]))
				f.Close()
			}
		}
	}()
	took, refused := 0, 0
	for range 300 {
		in, err := load(t.Context(), r, "input")
		if err != nil {
			refused++
			continue
		}
		took++
		if contents(t, in) != good {
			t.Error("other bytes than the analysed ones")
		}
		in.close()
	}
	close(stop)
	<-done
	t.Log("took", took, "refused", refused)
	if took == 0 || refused == 0 {
		t.Log("one of the two never happened, so this run shows little")
	}
}

func TestCheck(t *testing.T) {
	if why := supported(Image); why != "" {
		t.Skip(why)
	}
	t.Setenv("FILE_REVIEW_CONTAINED", "0")
	if s := Check(t.Context()); s.Requested || s.Ready {
		t.Error("ready without being asked", s)
	}
	t.Setenv("FILE_REVIEW_CONTAINED", "1")
	s := Check(t.Context())
	t.Logf("%+v", s)
	if !s.Ready || s.Why != "" {
		t.Error(s.Why)
	}
	if last := s.Workers[len(s.Workers)-1]; last.Contained || last.Why == "" {
		t.Error("fragments are not restricted, and it must say so")
	}
}

// broker is a program of its own for the tests that end it.
func broker(how string) {
	p := policies[Image]
	p.flag = probeFlag
	in, err := seal([]byte("synthetic secret"), "probe.txt")
	if err != nil {
		panic(err)
	}
	b, err := open()
	if err != nil {
		panic(err)
	}
	if how == "box" { // ended between making a container and using it
		fmt.Println("box")
		time.Sleep(time.Minute)
	}
	time.AfterFunc(500*time.Millisecond, func() {
		fmt.Println("running")
		if how == "crash" {
			var p *int
			*p = 1
		}
	})
	b.run(context.Background(), p, nil, attempts{Say: "spin"}, in)
}

// A program with windows names another one as its reader. If that is missing,
// nothing takes its place.
func TestTheReaderIsMissing(t *testing.T) {
	if why := supported(Image); why != "" {
		t.Skip(why)
	}
	t.Setenv("FILE_REVIEW_CONTAINED", "1")
	defer ReadWith("")
	ReadWith("ReviewNone.exe")
	if s := Check(t.Context()); s.Ready || !strings.Contains(s.Why, "ReviewNone.exe is missing") || s.Workers[0].Contained || s.Workers[1].Contained {
		t.Errorf("%+v", s)
	}
	if out, err := Read(t.Context(), Request{Capability: Image, Source: "x", Side: 64}); err == nil || out != nil {
		t.Errorf("%q %v", out, err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ReadWith(filepath.Base(exe))
	if s := Check(t.Context()); !s.Ready {
		t.Errorf("%+v", s)
	}
}
