package tools

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The tests start this program itself, because every system has other tools.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "say":
			fmt.Print(os.Args[2])
			return
		case "repeat":
			_, _ = io.Copy(os.Stdout, os.Stdin)
			return
		case "wait":
			time.Sleep(time.Minute)
			return
		case "family", "crash": // starts another one that holds the same output
			child := exec.Command(os.Args[0], "wait")
			child.Stdout = os.Stdout
			var l leash
			if os.Args[1] == "crash" {
				isolate(child)
			}
			if err := child.Start(); err != nil {
				fmt.Println(err)
				return
			}
			if os.Args[1] == "crash" {
				if err := l.adopt(child, 0); err != nil {
					fmt.Println(err)
				}
				fmt.Println("ready")
				os.Exit(7) // without ending the child
			}
			fmt.Println("ready")
			time.Sleep(time.Minute)
			return
		case "greedy": // for as many megabytes
			n, _ := strconv.Atoi(os.Args[2])
			var all [][]byte
			for range n / 10 {
				all = append(all, make([]byte, 10<<20))
			}
			fmt.Print(len(all))
			return
		}
	}
	os.Exit(m.Run())
}

func self(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

func TestRunCapturesStdout(t *testing.T) {
	got, err := Run(context.Background(), 30*time.Second, self(t), "say", "hello")
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Stdout) != "hello" {
		t.Fatalf("stdout = %q", got.Stdout)
	}
}

func TestRunTimesOut(t *testing.T) {
	begin := time.Now()
	_, err := Run(context.Background(), 50*time.Millisecond, self(t), "wait")
	if err == nil || time.Since(begin) > 30*time.Second {
		t.Fatalf("no timeout after %s: %v", time.Since(begin), err)
	}
}

func TestCommandInputAndLimit(t *testing.T) {
	input := bytes.Repeat([]byte("page"), 1000)
	got, err := Command{Name: self(t), Args: []string{"repeat"}, Input: input, Limit: 5000}.Run(t.Context(), 30*time.Second)
	if err != nil || !bytes.Equal(got.Stdout, input) {
		t.Fatalf("%d bytes, %v", len(got.Stdout), err)
	}
	if _, err := (Command{Name: self(t), Args: []string{"repeat"}, Input: input, Limit: 100}).Run(t.Context(), 30*time.Second); err == nil {
		t.Fatal("output above the limit was accepted")
	}
}

// What a program started ends with it, whether it is stopped or stops by
// itself. The output stays open as long as one of them lives.
func TestDescendantsEnd(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		t.Skip("nothing ends them here")
	}
	for _, kind := range []string{"family", "crash"} {
		t.Run(kind, func(t *testing.T) {
			cmd := exec.Command(self(t), kind)
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			isolate(cmd)
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			var l leash
			if kind == "family" {
				if err := l.adopt(cmd, 0); err != nil {
					t.Fatal(err)
				}
			}
			r := bufio.NewReader(out)
			if line, err := r.ReadString('\n'); err != nil || line != "ready\n" {
				t.Fatalf("%q, %v", line, err)
			}
			begin := time.Now()
			if kind == "family" {
				l.end(cmd)
			}
			if _, err := io.Copy(io.Discard, r); err != nil {
				t.Fatal(err)
			}
			if took := time.Since(begin); took > 20*time.Second {
				t.Errorf("the other process lived on for %s", took)
			}
			_ = cmd.Wait()
			l.drop()
		})
	}
}

func TestMemoryOfACommandHasALimit(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		t.Skip("there is no limit here")
	}
	// Linux counts addresses, of which a Go program reserves a lot at once.
	limit := uint64(200 << 20)
	if runtime.GOOS == "linux" {
		limit = 2 << 30
	}
	run := func(memory, wanted uint64) error {
		_, err := Command{Name: self(t), Args: []string{"greedy", strconv.Itoa(int(wanted >> 20))}, Memory: memory}.Run(t.Context(), 30*time.Second)
		return err
	}
	begin := time.Now()
	if run(limit, 2*limit) == nil {
		t.Error("twice as much fitted into the limit")
	}
	if took := time.Since(begin); took > 20*time.Second {
		t.Errorf("only the time limit ended it, after %s", took)
	}
	if err := run(limit, 50<<20); err != nil {
		t.Error("within the limit:", err)
	}
	if err := run(0, 2*limit); err != nil {
		t.Error("without a limit:", err)
	}
}

// Programs that end at once are no failure, however fast they are and however
// many run side by side.
func TestShortCommands(t *testing.T) {
	var all sync.WaitGroup
	for range 8 {
		all.Go(func() {
			for range 5 {
				if got, err := Run(t.Context(), 30*time.Second, self(t), "say", "x"); err != nil || string(got.Stdout) != "x" {
					t.Errorf("%q, %v", got.Stdout, err)
				}
			}
		})
	}
	all.Wait()
}

func TestParserEndsAndStartsAgain(t *testing.T) {
	t.Run("itself", func(t *testing.T) { endAndStart(t, Parser{Flag: "repeat", Answer: 1000}) })
	t.Run("another", func(t *testing.T) { endAndStart(t, Parser{Command: []string{self(t), "repeat"}, Answer: 1000}) })
}

func endAndStart(t *testing.T, p Parser) {
	defer p.Close()
	for i := range 20 {
		var got string
		if err := p.Call(t.Context(), 30*time.Second, "hello", &got); err != nil || got != "hello" {
			t.Fatalf("%d: %q, %v", i, got, err)
		}
		// The limit is for one answer, and a parser that broke it is gone.
		if i%3 == 0 {
			if err := p.Call(t.Context(), 30*time.Second, strings.Repeat("x", 2000), &got); err == nil {
				t.Fatal("an answer above the limit was accepted")
			}
		}
		// A cancelled call must not end the process that answers the next one.
		ctx, stop := context.WithCancel(t.Context())
		go stop()
		_ = p.Call(ctx, 30*time.Second, "x", &got)
	}
}
