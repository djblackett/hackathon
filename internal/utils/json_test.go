package utils

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type jsonInner struct {
	Name  string   `json:"name"`
	Parts []string `json:"parts,omitempty"`
}

type jsonShared struct {
	Items []*jsonInner   `json:"items"`
	Count map[string]int `json:"count,omitempty"`
}

type jsonReport struct {
	Schema string `json:"schema"`
	hidden int
	jsonShared
	Skip   string      `json:"-"`
	Files  []jsonInner `json:"files"`
	None   []jsonInner `json:"none"`
	Gone   []jsonInner `json:"gone,omitempty"`
	Empty  []int       `json:"empty"`
	Maybe  *jsonInner  `json:"maybe,omitempty"`
	Always *jsonInner  `json:"always"`
	Zero   int         `json:"zero,omitempty"`
	Plain  bool
	Data   []byte    `json:"data"`
	When   time.Time `json:"when"`
}

type jsonSpecial struct {
	Made []jsonInner `json:"made,omitzero"`
}

type jsonOwn struct{ N int }

func (j *jsonOwn) MarshalJSON() ([]byte, error) { return json.Marshal(fmt.Sprint("n", j.N)) }

type jsonOwners struct {
	One jsonOwn   `json:"one"`
	All []jsonOwn `json:"all"`
}

type jsonTwice struct {
	jsonShared
	Items string `json:"items"`
}

func TestJSONIsWrittenInPiecesAsInOne(t *testing.T) {
	full := jsonReport{Schema: "x <&> \u2028", hidden: 1, jsonShared: jsonShared{Items: []*jsonInner{{Name: "a"}, nil, {Name: "b", Parts: []string{"1", "2"}}}, Count: map[string]int{"z": 1, "a": 2}},
		Files: []jsonInner{{Name: "ü"}, {Parts: []string{}}}, Empty: []int{}, Maybe: &jsonInner{}, Data: []byte("abc"), When: time.Unix(5, 0).UTC()}
	for _, v := range []any{full, &full, jsonReport{}, jsonShared{}, struct{}{}, jsonSpecial{}, jsonTwice{}, jsonOwners{All: []jsonOwn{{1}}}, &jsonOwners{All: []jsonOwn{{1}}}, []int{1}, map[string]int{"a": 1}, (*jsonReport)(nil)} {
		want, err := json.MarshalIndent(v, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		var got bytes.Buffer
		if err := EncodeJSON(&got, v); err != nil {
			t.Fatal(err)
		}
		if got.String() != string(want)+"\n" {
			t.Errorf("%T:\n%s\ninstead of\n%s", v, got.String(), want)
		}
	}
	if err := EncodeJSON(io.Discard, struct{ F func() }{}); err == nil {
		t.Error("something that has no JSON was written")
	}
}

type failing struct{ left int }

func (f *failing) Write(b []byte) (int, error) {
	if f.left -= len(b); f.left < 0 {
		return 0, errors.New("full")
	}
	return len(b), nil
}

func TestAFailedWriteLeavesNothing(t *testing.T) {
	if err := EncodeJSON(&failing{10}, jsonReport{Files: make([]jsonInner, 9000)}); err == nil {
		t.Error("the error of the writer was lost")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "report.json")
	if err := PrivateJSON(path, struct{ F func() }{}, false); err == nil {
		t.Error("no error")
	}
	if left, _ := os.ReadDir(dir); len(left) > 0 {
		t.Errorf("something was left: %v", left)
	}
	if err := PrivateJSON(path, jsonShared{}, false); err != nil {
		t.Fatal(err)
	}
	if err := PrivateJSON(path, jsonShared{}, false); err == nil {
		t.Error("a report was replaced without being told so")
	}
	b, _ := os.ReadFile(path)
	if !strings.HasSuffix(string(b), "}\n") {
		t.Errorf("%q", b)
	}
}
