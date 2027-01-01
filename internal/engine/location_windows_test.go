package engine

import (
	"errors"
	"strings"
	"syscall"
	"testing"
)

// Reading a file that is only in a cloud would fetch it.
func TestFilesInTheCloudStayThere(t *testing.T) {
	c, p, id := shown(t, map[string][]byte{"note.txt": []byte("The harbour was quiet.")})
	name, err := syscall.UTF16PtrFromString(p.at("note.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.SetFileAttributes(name, 0x1000); err != nil { // offline
		t.Fatal(err)
	}
	var no Refusal
	if x, err := c.Text(t.Context(), id("note.txt")); !errors.As(err, &no) || !strings.Contains(no.Why, "cloud") {
		t.Errorf("%v %+v", err, x)
	}
}
