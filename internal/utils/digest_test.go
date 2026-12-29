package utils

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func written(t *testing.T, b []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func hexSum(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func TestDigestAtHashesBeginnings(t *testing.T) {
	b := bytes.Repeat([]byte("0123456789"), 30000)
	all, at, err := DigestAt(context.Background(), written(t, b), []int64{1, 4096, 70000, 250000})
	if err != nil {
		t.Fatal(err)
	}
	if all != hexSum(b) || len(at) != 4 {
		t.Fatalf("%s %d", all, len(at))
	}
	for n, h := range at {
		if h != hexSum(b[:n]) {
			t.Errorf("at %d", n)
		}
	}
	if _, _, err := DigestAt(context.Background(), written(t, b), []int64{int64(len(b)) + 1}); err == nil {
		t.Error("a length past the end was accepted")
	}
}

func TestBeginningsMeasuresHeadsAndTrailingZeros(t *testing.T) {
	b := append(bytes.Repeat([]byte{5}, 100000), make([]byte, 200000)...)
	head4, head64, filled, err := Beginnings(context.Background(), written(t, b), 4096, 65536)
	if err != nil {
		t.Fatal(err)
	}
	if head4 != hexSum(b[:4096]) || head64 != hexSum(b[:65536]) || filled != 100000 {
		t.Errorf("%s %s %d", head4, head64, filled)
	}
	head4, head64, filled, err = Beginnings(context.Background(), written(t, make([]byte, 5000)), 4096, 65536)
	if err != nil || head4 == "" || head64 != "" || filled != 0 {
		t.Errorf("%q %q %d %v", head4, head64, filled, err)
	}
}
