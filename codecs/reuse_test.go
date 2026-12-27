package codecs

import (
	"reflect"
	"testing"
)

type reused struct {
	Numbers  []int32     `protobuf:"varint,1,rep,packed,name=numbers,proto3"`
	Pointers []*int32    `protobuf:"varint,2,rep,packed,name=pointers,proto3"`
	Texts    []string    `protobuf:"bytes,3,rep,name=texts,proto3"`
	Items    []treeItem  `protobuf:"bytes,4,rep,name=items,proto3"`
	Nested   []*treeItem `protobuf:"bytes,5,rep,name=nested,proto3"`
}

// A message that is used again must not keep anything, and must not change values that
// somebody still holds.
func TestDynamicReuse(t *testing.T) {
	d := NewDynamic()
	d.Register(reflect.TypeFor[reused]())
	seven := int32(7)
	first := reused{Numbers: []int32{1, 2, 3}, Pointers: []*int32{&seven, &seven}, Texts: []string{"a", "b", "c"}, Items: []treeItem{{"a", 1}, {"b", 2}}, Nested: []*treeItem{{"a", 1}, {"b", 2}}}
	second := reused{Numbers: []int32{0, 9}, Pointers: []*int32{new(int32)}, Texts: []string{"", "z"}, Items: []treeItem{{}, {"", 5}}, Nested: []*treeItem{{}}}
	var out reused
	var held reused
	for i, in := range []reused{first, second, first, second} {
		data, err := d.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Unmarshal(data, &out); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(out, in) {
			t.Errorf("%d: got %+v, want %+v", i, out, in)
		}
		if i == 0 {
			held.Pointers, held.Nested = []*int32{out.Pointers[0]}, []*treeItem{out.Nested[0]}
		}
	}
	if *held.Pointers[0] != 7 || *held.Nested[0] != (treeItem{"a", 1}) {
		t.Errorf("old values have changed: %d, %+v", *held.Pointers[0], *held.Nested[0])
	}
}

// After an error, a message must not show values of the one before it.
func TestDynamicReuseError(t *testing.T) {
	d := NewDynamic()
	d.Register(reflect.TypeFor[reused]())
	for _, data := range []string{"\x0a\x03\x05\x06\x80", "\x1a\x01x\x1a\x09y"} {
		out := reused{Numbers: []int32{1, 2, 3}, Texts: []string{"secret 1", "secret 2", "secret 3"}}
		if err := d.Unmarshal([]byte(data), &out); err == nil {
			t.Fatalf("%x: no error", data)
		}
		for _, text := range out.Texts {
			if len(text) > 1 && data[0] == 0x1a {
				t.Errorf("%x: got %q", data, text)
			}
		}
		if data[0] == 0x0a && !reflect.DeepEqual(out.Numbers, []int32{5, 6}) {
			t.Errorf("%x: got %v", data, out.Numbers)
		}
	}
}
