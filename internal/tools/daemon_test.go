package tools

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestDaemonStopsAndExplains(t *testing.T) {
	if !Available("sh") {
		t.Skip("needs sh")
	}
	d, err := StartDaemon(false, []string{"WHO=me"}, "sh", "-c", "echo hello $WHO; sleep 60")
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(d.Log(), "hello me"); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("log %q", d.Log())
		}
	}
	start := time.Now()
	d.Stop()
	d.Stop() // harmless
	if time.Since(start) > 5*time.Second {
		t.Error("the program was not killed")
	}
}

func TestDaemonKeepsOnlyTheEndOfItsLog(t *testing.T) {
	var l tail
	for range 100 {
		_, _ = l.Write(make([]byte, 1000))
	}
	_, _ = l.Write([]byte("last"))
	if s := l.String(); len(s) != tailSize || !strings.HasSuffix(s, "last") {
		t.Errorf("%d bytes", len(s))
	}
}

func TestOfflineDaemonHasNoNetwork(t *testing.T) {
	if _, err := exec.LookPath("cat"); err != nil {
		t.Skip("needs cat")
	}
	d, err := StartDaemon(true, nil, "cat", "/proc/net/dev")
	if err != nil {
		t.Fatal(err)
	}
	if !d.Offline {
		t.Skip("this system allows no network namespaces")
	}
	<-d.Done()
	devices := 0
	for l := range strings.Lines(d.Log()) {
		if name, _, ok := strings.Cut(l, ":"); ok {
			if devices++; strings.TrimSpace(name) != "lo" {
				t.Errorf("device %q", name)
			}
		}
	}
	if devices == 0 {
		t.Errorf("nothing listed: %q", d.Log())
	}
}
