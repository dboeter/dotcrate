package ui

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/dboeter/dotcrate/internal/textfmt"
)

// walk calls fn for every struct field reachable from v, with the
// struct type that declares it, and descends through pointers, slices,
// maps and nested structs.
func walk(v reflect.Value, fn func(owner reflect.Type, f reflect.StructField, v reflect.Value)) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			walk(v.Elem(), fn)
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			walk(v.Index(i), fn)
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			walk(v.MapIndex(k), fn)
		}
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[time.Time]() {
			v.Set(reflect.ValueOf(time.Date(2026, 12, 12, 9, 30, 0, 0, time.UTC)))
			return
		}
		for i := range v.NumField() {
			fn(v.Type(), v.Type().Field(i), v.Field(i))
			walk(v.Field(i), fn)
		}
	}
}

// leafStrings returns the strings a field holds itself: the string, the
// elements of a list of strings, the values of a map of strings, or the
// string a pointer names. Strings inside a nested struct belong to that
// struct's fields.
func leafStrings(v reflect.Value) []string {
	switch v.Kind() {
	case reflect.String:
		return []string{v.String()}
	case reflect.Pointer:
		if !v.IsNil() {
			return leafStrings(v.Elem())
		}
	case reflect.Slice:
		var out []string
		for i := range v.Len() {
			if v.Index(i).Kind() == reflect.String {
				out = append(out, v.Index(i).String())
			}
		}
		return out
	case reflect.Map:
		var out []string
		for _, k := range v.MapKeys() {
			if v.MapIndex(k).Kind() == reflect.String {
				out = append(out, v.MapIndex(k).String())
			}
		}
		return out
	}
	return nil
}

// mapKeys returns a map field's string keys.
func mapKeys(v reflect.Value) []string {
	if v.Kind() != reflect.Map || v.Type().Key().Kind() != reflect.String {
		return nil
	}
	var out []string
	for _, k := range v.MapKeys() {
		out = append(out, k.String())
	}
	return out
}

// checkEscaped fails for every string under v that could change what
// the page shows: a one-line field must be a fixed point of EscapeLine,
// a text:"multi" field of Escape. A text:"raw" field is not shown.
func checkEscaped(t *testing.T, v any) {
	t.Helper()
	walk(reflect.ValueOf(v), func(owner reflect.Type, f reflect.StructField, v reflect.Value) {
		for _, k := range mapKeys(v) {
			if textfmt.EscapeLine(k) != k {
				t.Errorf("%s.%s: map key %q is not escaped as one line", owner.Name(), f.Name, k)
			}
		}
		for _, s := range leafStrings(v) {
			switch f.Tag.Get("text") {
			case "raw":
			case "multi":
				if textfmt.Escape(s) != s {
					t.Errorf("%s.%s: %q is not escaped", owner.Name(), f.Name, s)
				}
			default:
				if textfmt.EscapeLine(s) != s {
					t.Errorf("%s.%s: %q is not escaped as one line", owner.Name(), f.Name, s)
				}
			}
		}
	})
}

// checkNoNil fails for every nil list or map under v: a response writes
// an empty list as [], never as null (gui.md, API types).
func checkNoNil(t *testing.T, v any) {
	t.Helper()
	walk(reflect.ValueOf(v), func(owner reflect.Type, f reflect.StructField, v reflect.Value) {
		if (v.Kind() == reflect.Slice || v.Kind() == reflect.Map) && v.IsNil() {
			t.Errorf("%s.%s is nil and would serialise as null", owner.Name(), f.Name)
		}
	})
}

// fill sets every field under v to a non-zero value: each string to s,
// each number to 1, each bool to true, each list and map to one entry.
func fill(v reflect.Value, s string) {
	switch v.Kind() {
	case reflect.String:
		v.SetString(s)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int64:
		v.SetInt(1)
	case reflect.Uint8:
		v.SetUint(0x1b) // DiffLine.Op: an escape character where an op belongs
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(v.Index(0), s)
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
		key, val := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fill(key, s)
		fill(val, s)
		v.SetMapIndex(key, val)
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[time.Time]() {
			v.Set(reflect.ValueOf(time.Date(2026, 12, 12, 9, 30, 0, 0, time.UTC)))
			return
		}
		for i := range v.NumField() {
			fill(v.Field(i), s)
		}
	default:
		panic("fill: no rule for " + v.Kind().String())
	}
}

// filled returns a T whose every field holds s or another non-zero
// value.
func filled[T any](s string) T {
	var v T
	fill(reflect.ValueOf(&v).Elem(), s)
	return v
}

// enumOf splits a field's enum tag into its values; ok is false when
// the field has none.
func enumOf(f reflect.StructField) (values []string, ok bool) {
	tag, ok := f.Tag.Lookup("enum")
	if !ok {
		return nil, false
	}
	return strings.Split(tag, "|"), true
}
