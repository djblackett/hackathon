package utils

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

// PrivateJSON writes a report for its owner only. It replaces one only if
// update says so.
func PrivateJSON(path string, v any, update bool) error {
	return PrivateStream(path, func(w io.Writer) error { return EncodeJSON(w, v) }, update)
}

// EncodeJSON writes what json.MarshalIndent(v, "", " ") returns, and a newline.
// The lists of a report are written item by item. The package json would hold
// the complete text in memory more than once.
func EncodeJSON(w io.Writer, v any) error {
	out := bufio.NewWriterSize(w, 1<<16)
	at := reflect.ValueOf(v)
	for at.Kind() == reflect.Pointer && !at.IsNil() {
		at = at.Elem()
	}
	fields, ok := fieldsOf(at)
	if !ok {
		b, err := json.MarshalIndent(v, "", " ")
		if err != nil {
			return err
		}
		_, _ = out.Write(b)
	} else if err := encodeFields(out, fields); err != nil {
		return err
	}
	_ = out.WriteByte('\n')
	return out.Flush()
}

type jsonField struct {
	name  string
	value reflect.Value
}

// fieldsOf lists what json would write for a struct, in its order. It is false
// for anything out of the ordinary, which json then does alone.
func fieldsOf(v reflect.Value) (out []jsonField, ok bool) {
	if v.Kind() != reflect.Struct {
		return nil, false
	}
	marshals := reflect.TypeFor[json.Marshaler]()
	if t := v.Type(); t.Implements(marshals) || reflect.PointerTo(t).Implements(marshals) {
		return nil, false
	}
	names := map[string]bool{}
	for i := range v.NumField() {
		f := v.Type().Field(i)
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, option, _ := strings.Cut(tag, ",")
		if option != "" && option != "omitempty" {
			return nil, false
		}
		if f.Anonymous && name == "" {
			inner, ok := fieldsOf(v.Field(i))
			if !ok {
				return nil, false
			}
			for _, x := range inner {
				if names[x.name] {
					return nil, false
				}
				names[x.name] = true
			}
			out = append(out, inner...)
			continue
		}
		if !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		if names[name] {
			return nil, false
		}
		names[name] = true
		if option == "omitempty" && isEmpty(v.Field(i)) {
			continue
		}
		out = append(out, jsonField{name, v.Field(i)})
	}
	return out, true
}

func isEmpty(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Array, reflect.Map, reflect.Slice, reflect.String:
		return v.Len() == 0
	case reflect.Struct:
		return false
	}
	return v.IsZero()
}

func encodeFields(out *bufio.Writer, fields []jsonField) error {
	if len(fields) == 0 {
		_, err := out.WriteString("{}")
		return err
	}
	_ = out.WriteByte('{')
	for i, f := range fields {
		if i > 0 {
			_ = out.WriteByte(',')
		}
		name, err := json.Marshal(f.name)
		if err != nil {
			return err
		}
		_, _ = out.WriteString("\n ")
		_, _ = out.Write(name)
		_, _ = out.WriteString(": ")
		if err := encodeValue(out, f.value); err != nil {
			return err
		}
	}
	_, err := out.WriteString("\n}")
	return err
}

// reach returns a pointer where there is one, because a type can have a form of
// its own that only a pointer knows.
func reach(v reflect.Value) any {
	if v.CanAddr() {
		return v.Addr().Interface()
	}
	return v.Interface()
}

func encodeValue(out *bufio.Writer, v reflect.Value) error {
	// Lists of anything but structs may have a form of their own, as bytes do.
	kind := reflect.Invalid
	if v.Kind() == reflect.Slice {
		if kind = v.Type().Elem().Kind(); kind == reflect.Pointer {
			kind = v.Type().Elem().Elem().Kind()
		}
	}
	if kind != reflect.Struct || v.Len() == 0 || v.Type().Implements(reflect.TypeFor[json.Marshaler]()) {
		b, err := json.MarshalIndent(reach(v), " ", " ")
		if err != nil {
			return err
		}
		_, err = out.Write(b)
		return err
	}
	_ = out.WriteByte('[')
	for i := range v.Len() {
		if i > 0 {
			_ = out.WriteByte(',')
		}
		_, _ = out.WriteString("\n  ")
		b, err := json.MarshalIndent(reach(v.Index(i)), "  ", " ")
		if err != nil {
			return err
		}
		if _, err := out.Write(b); err != nil {
			return err
		}
	}
	_, err := out.WriteString("\n ]")
	return err
}

// PrivateStream writes a private file through a temporary one, so that a
// failure leaves nothing or the earlier file. It replaces one only if update
// says so.
func PrivateStream(path string, write func(io.Writer) error, update bool) error {
	if err := CheckPath(path); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".report-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = write(f)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if update {
		if err := CheckPath(path); err != nil {
			return err
		}
		return os.Rename(f.Name(), path)
	}
	return os.Link(f.Name(), path)
}
