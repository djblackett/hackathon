package tools

import (
	"bytes"
	"context"
	"testing"
	"time"
)

func TestRunCapturesStdout(t *testing.T) {
	got, err := Run(context.Background(), time.Second, "printf", "hello")
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Stdout) != "hello" {
		t.Fatalf("stdout = %q", got.Stdout)
	}
}

func TestRunTimesOut(t *testing.T) {
	_, err := Run(context.Background(), time.Millisecond, "sleep", "1")
	if err == nil {
		t.Fatal("expected timeout error")
	}
}

func TestCommandInputAndLimit(t *testing.T) {
	if !Available("cat") {
		t.Skip("needs cat")
	}
	input := bytes.Repeat([]byte("page"), 1000)
	got, err := Command{Name: "cat", Input: input, Limit: 5000}.Run(t.Context(), 10*time.Second)
	if err != nil || !bytes.Equal(got.Stdout, input) {
		t.Fatalf("%d bytes, %v", len(got.Stdout), err)
	}
	if _, err := (Command{Name: "cat", Input: input, Limit: 100}).Run(t.Context(), 10*time.Second); err == nil {
		t.Fatal("output above the limit was accepted")
	}
}
