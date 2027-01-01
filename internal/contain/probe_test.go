//go:build windows || (linux && amd64 && !cgo)

package contain

import (
	"crypto/sha256"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "resources" {
		resourceProbe()
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "probe" {
		if len(os.Args) == 2 {
			time.Sleep(time.Minute)
			os.Exit(0)
		}
		probe()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// No destructive operation uses an existing real file. A write probe opens
// synthetic data without truncating or writing it.
func probe() {
	allowed := os.Args[2]
	data, err := os.ReadFile(allowed)
	fmt.Println("input", string(data), err == nil)
	for _, p := range os.Args[2:6] {
		_, err := os.ReadFile(p)
		fmt.Println("read", filepath.Base(p), err == nil)
		f, err := os.OpenFile(p, os.O_WRONLY, 0)
		fmt.Println("write", filepath.Base(p), err == nil)
		if f != nil {
			f.Close()
		}
	}
	fmt.Println("outside", os.WriteFile(os.Args[6], nil, 0600) == nil)
	fmt.Println("child", exec.Command(os.Args[0], "probe").Start() == nil)
	c, err := net.DialTimeout("tcp4", os.Args[7], time.Second)
	fmt.Println("loopback", err == nil)
	if c != nil {
		c.Close()
	}
	// UDP connect selects a route without sending data to the documentation address.
	c, err = net.DialTimeout("udp4", "192.0.2.1:9", time.Second)
	fmt.Println("route", err == nil)
	if c != nil {
		c.Close()
	}
	fmt.Println("environment", os.Getenv("REVIEW_FAKE_KEY") != "")
}

func boundary(t *testing.T, dir string, invoke func([]string) ([]byte, error)) {
	t.Helper()
	folder := t.TempDir()
	original := filepath.Join(folder, "original")
	other := filepath.Join(folder, "other")
	secret := filepath.Join(folder, "fake-secrets", "key")
	if err := os.Mkdir(filepath.Dir(secret), 0700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{original, other, secret} {
		if err := os.WriteFile(p, []byte("hello"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	r := Request{Source: original, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("hello")))}
	input := filepath.Join(dir, "input")
	if err := snapshot(t.Context(), r, input); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	t.Setenv("REVIEW_FAKE_KEY", "private")
	outside := filepath.Join(folder, "new")
	b, err := invoke([]string{"probe", input, original, other, secret, outside, listener.Addr().String()})
	if err != nil {
		t.Fatal(err)
	}
	t.Log(string(b))
	for _, expected := range []string{"input hello true", "read input true", "write input false", "read original false", "write original false", "read other false", "write other false", "read key false", "write key false", "outside false", "child false", "loopback false", "environment false"} {
		if !strings.Contains(string(b), expected+"\n") {
			t.Errorf("missing %s", expected)
		}
	}
	tcp := listener.(*net.TCPListener)
	tcp.SetDeadline(time.Now().Add(50 * time.Millisecond))
	if c, e := tcp.Accept(); e == nil {
		c.Close()
		t.Fatal("connection arrived")
	}
	if _, e := os.Stat(outside); !os.IsNotExist(e) {
		t.Fatal("unexpected output")
	}
}

func TestBrokerIdentity(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "source")
	if err := os.WriteFile(p, []byte("aaaa"), 0600); err != nil {
		t.Fatal(err)
	}
	r := Request{Source: p, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("aaaa")))}
	if _, err := Inspect(p); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("bbbb"), 0600); err != nil {
		t.Fatal(err)
	}
	if snapshot(t.Context(), r, filepath.Join(dir, "bad")) == nil {
		t.Fatal("same-size substitution")
	}
	if err := os.Link(p, filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(p); err == nil {
		t.Fatal("multiple names")
	}
	for _, bad := range []string{"relative", "//invalid/share/x", p + ":stream", `\\.\NUL`, `\\?\C:\folder\x`} {
		if _, err := Inspect(bad); err == nil {
			t.Fatal("accepted device, alternate stream or remote path")
		}
	}
}
