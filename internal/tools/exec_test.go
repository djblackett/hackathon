package tools

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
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
