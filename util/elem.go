// Package util contains helpers for reflection.
package util

import (
	"reflect"
)

// GetElemenType returns the type that pointers, slices, arrays and maps in t
// lead to. For a map, this is the type of its values.
func GetElemenType(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	return t
}

// Value follows all pointers of v, and creates the values of those that are
// nil.
func Value(v reflect.Value) reflect.Value {
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}
		v = v.Elem()
	}
	return v
}
