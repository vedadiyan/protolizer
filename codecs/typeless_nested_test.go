package codecs

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/vedadiyan/protolizer/metadata"
	"github.com/vedadiyan/protolizer/pdk"
)

type (
	treeItem struct {
		Sku   string `protobuf:"bytes,1,opt,name=sku,proto3"`
		Count int32  `protobuf:"varint,2,opt,name=count,proto3"`
	}

	tree struct {
		Name   string               `protobuf:"bytes,1,opt,name=name,proto3"`
		Item   *treeItem            `protobuf:"bytes,2,opt,name=item,proto3"`
		Plain  treeItem             `protobuf:"bytes,3,opt,name=plain,proto3"`
		Items  []*treeItem          `protobuf:"bytes,4,rep,name=items,proto3"`
		Values []treeItem           `protobuf:"bytes,5,rep,name=values,proto3"`
		Texts  map[string]*treeItem `protobuf:"bytes,6,rep,name=texts,proto3" protobuf_key:"bytes,1,opt,name=key" protobuf_val:"bytes,2,opt,name=value"`
		IDs    map[int32]treeItem   `protobuf:"bytes,7,rep,name=ids,proto3" protobuf_key:"varint,1,opt,name=key" protobuf_val:"bytes,2,opt,name=value"`
		Child  *tree                `protobuf:"bytes,8,opt,name=child,proto3"`
		Trees  []*tree              `protobuf:"bytes,9,rep,name=trees,proto3"`
		Note   *string              `protobuf:"bytes,10,opt,name=note,proto3,oneof"`
		Limit  *int32               `protobuf:"varint,11,opt,name=limit,proto3,oneof"`
		Raw    []byte               `protobuf:"bytes,12,opt,name=raw,proto3"`
	}

	numbers struct {
		I8   int8    `protobuf:"varint,1,opt,name=i8,proto3"`
		I16  int16   `protobuf:"varint,2,opt,name=i16,proto3"`
		I32  int32   `protobuf:"varint,3,opt,name=i32,proto3"`
		I64  int64   `protobuf:"varint,4,opt,name=i64,proto3"`
		S32  int32   `protobuf:"zigzag32,5,opt,name=s32,proto3"`
		S64  int64   `protobuf:"zigzag64,6,opt,name=s64,proto3"`
		U8   uint8   `protobuf:"varint,7,opt,name=u8,proto3"`
		U32  uint32  `protobuf:"varint,8,opt,name=u32,proto3"`
		U64  uint64  `protobuf:"varint,9,opt,name=u64,proto3"`
		F32  uint32  `protobuf:"fixed32,10,opt,name=f32,proto3"`
		F64  uint64  `protobuf:"fixed64,11,opt,name=f64,proto3"`
		SF32 int32   `protobuf:"fixed32,12,opt,name=sf32,proto3"`
		SF64 int64   `protobuf:"fixed64,13,opt,name=sf64,proto3"`
		Int  int     `protobuf:"fixed32,14,opt,name=int,proto3"`
		Uint uint    `protobuf:"fixed32,15,opt,name=uint,proto3"`
		L32  []int32 `protobuf:"zigzag32,16,rep,packed,name=l32,proto3"`
	}
)

// codecsFor returns a typeless and a dynamic codec for the same type.
func codecsFor[T any]() (*Typeless, *Dynamic, *metadata.Type) {
	d := NewDynamic()
	d.Register(reflect.TypeFor[T]())
	typ := metadata.CaptureTypeFor[T]()
	tl := NewTypeless()
	tl.Register(typ)
	return tl, d, typ
}

func newTree() (*tree, map[string]any) {
	text, zero := "", int32(0)
	item := func() map[string]any { return map[string]any{"Sku": "a", "Count": int64(-3)} }
	empty := map[string]any{}
	in := &tree{
		Name: "root", Item: &treeItem{Sku: "a", Count: -3}, Plain: treeItem{Sku: "a", Count: -3},
		Items: []*treeItem{{Sku: "a", Count: -3}, {}, {Sku: strings.Repeat("x", 300)}}, Values: []treeItem{{}, {Sku: "a", Count: -3}},
		Texts: map[string]*treeItem{"k": {Sku: "a", Count: -3}}, IDs: map[int32]treeItem{-1: {}},
		Child: &tree{Name: "child", Child: &tree{Raw: []byte{0, 1}}}, Trees: []*tree{{Trees: []*tree{{Name: "leaf"}}}, {}}, Note: &text, Limit: &zero,
	}
	out := map[string]any{
		"Name": "root", "Item": item(), "Plain": item(), "Items": []any{item(), empty, map[string]any{"Sku": strings.Repeat("x", 300)}}, "Values": []any{empty, item()},
		"Texts": map[any]any{"k": item()}, "IDs": map[any]any{int64(-1): empty},
		"Child": map[string]any{"Name": "child", "Child": map[string]any{"Raw": []byte{0, 1}}},
		"Trees": []any{map[string]any{"Trees": []any{map[string]any{"Name": "leaf"}}}, empty}, "Note": "", "Limit": int64(0),
	}
	return in, out
}

// Both codecs must agree on nested messages.
func TestTypelessNested(t *testing.T) {
	tl, d, typ := codecsFor[tree]()
	in, fields := newTree()
	want, err := d.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := tl.Unmarshal(want, typ)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, any(fields)) {
		t.Errorf("got  %v\nwant %v", got, fields)
	}
	data, err := tl.Marshal(fields, typ)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, want) {
		t.Errorf("got  %x\nwant %x", data, want)
	}

	// Maps and lists can also have types of their own.
	type named map[string]any
	data, err = tl.Marshal(map[string]any{
		"Item": named{"Sku": "a"}, "Items": []map[string]any{{"Sku": "a"}, nil}, "Texts": map[string]named{"k": {"Sku": "a"}}, "Child": &map[string]any{"Name": "b"}, "Trees": []any{nil},
	}, typ)
	if err != nil {
		t.Fatal(err)
	}
	var out tree
	if err := d.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	a := &treeItem{Sku: "a"}
	if !reflect.DeepEqual(out, tree{Item: a, Items: []*treeItem{a, {}}, Texts: map[string]*treeItem{"k": a}, Child: &tree{Name: "b"}, Trees: []*tree{{}}}) {
		t.Errorf("got %+v", out)
	}
}

// A field that is set to its zero value is not the same as one that is missing.
func TestTypelessPresence(t *testing.T) {
	tl, _, typ := codecsFor[tree]()
	for _, test := range []struct {
		in   map[string]any
		want string
	}{
		{map[string]any{"Note": ""}, "\x52\x00"},
		{map[string]any{"Limit": int64(0)}, "\x58\x00"},
		{map[string]any{"Item": map[string]any{}}, "\x12\x00"},
		{map[string]any{"Item": map[string]any(nil), "Note": nil, "Limit": (*int32)(nil), "Raw": []byte(nil)}, ""},
		{map[string]any{"Raw": []byte{}}, ""},
		{map[string]any{"Name": "", "Item": nil, "Items": []any{}, "Texts": map[any]any{}, "Raw": []byte(nil)}, ""},
	} {
		if data, err := tl.Marshal(test.in, typ); err != nil || string(data) != test.want {
			t.Errorf("%v: got %x, %v, want %x", test.in, data, err, test.want)
		}
	}
}

func TestTypelessNumbers(t *testing.T) {
	tl, d, typ := codecsFor[numbers]()
	for _, in := range []numbers{
		{I8: math.MinInt8, I16: math.MinInt16, I32: math.MinInt32, I64: math.MinInt64, S32: math.MinInt32, S64: math.MinInt64, SF32: math.MinInt32, SF64: math.MinInt64, Int: math.MinInt32, L32: []int32{math.MinInt32, -1, 0, math.MaxInt32}},
		{I8: math.MaxInt8, I16: math.MaxInt16, I32: math.MaxInt32, I64: math.MaxInt64, S32: math.MaxInt32, S64: math.MaxInt64, U8: math.MaxUint8, U32: math.MaxUint32, U64: math.MaxUint64, F32: math.MaxUint32, F64: math.MaxUint64, SF32: math.MaxInt32, SF64: math.MaxInt64, Uint: math.MaxUint32},
	} {
		want, err := d.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		fields, err := tl.Unmarshal(want, typ)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := tl.Marshal(fields.(map[string]any), typ); err != nil || !bytes.Equal(got, want) {
			t.Errorf("got %x, %v, want %x", got, err, want)
		}
	}

	// An integer that is too large for a field is cut to its size when it is decoded.
	large := "\x81\x80\x80\x80\x80\x20"
	data := []byte("\x18" + large + "\x28" + large + "\x40" + large + "\x08" + "\x80\x01")
	got, err := tl.Unmarshal(data, typ)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]any{"I32": int64(1), "S32": int64(-1), "U32": uint64(1), "I8": int64(-128)}; !reflect.DeepEqual(got, any(want)) {
		t.Errorf("got %v, want %v", got, want)
	}
	var out numbers
	if err := d.Unmarshal(data, &out); err != nil || out.I32 != 1 || out.S32 != -1 || out.U32 != 1 || out.I8 != -128 {
		t.Errorf("the dynamic codec has another result: %+v, %v", out, err)
	}

	for name, value := range map[string]any{
		"I8": 128, "I16": -32769, "I32": int64(1) << 31, "S32": int64(-1)<<31 - 1, "SF32": int64(1) << 31, "Int": int64(1) << 32,
		"U8": uint(256), "U32": uint64(1) << 32, "F32": uint64(1) << 32, "Uint": uint64(1) << 32, "L32": []int64{1 << 31},
	} {
		if data, err := tl.Marshal(map[string]any{name: value}, typ); err == nil || !strings.Contains(err.Error(), "does not fit") {
			t.Errorf("%s: got %x, %v", name, data, err)
		}
	}
}

// A message that occurs again is added to the first one.
func TestTypelessMerge(t *testing.T) {
	tl, d, typ := codecsFor[tree]()
	data := []byte("\x12\x03\x0a\x01a" + "\x12\x02\x10\x05" + "\x32\x00" + "\x32\x0c\x0a\x01k\x12\x03\x0a\x01b\x12\x02\x10\x07")
	got, err := tl.Unmarshal(data, typ)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"Item": map[string]any{"Sku": "a", "Count": int64(5)}, "Texts": map[any]any{"": map[string]any{}, "k": map[string]any{"Sku": "b", "Count": int64(7)}}}
	if !reflect.DeepEqual(got, any(want)) {
		t.Errorf("got %v, want %v", got, want)
	}
	var out tree
	if err := d.Unmarshal(data, &out); err != nil || *out.Item != (treeItem{"a", 5}) || *out.Texts["k"] != (treeItem{"b", 7}) {
		t.Errorf("the dynamic codec has another result: %+v, %v", out, err)
	}
}

func TestTypelessNestedErrors(t *testing.T) {
	tl, _, typ := codecsFor[tree]()
	for _, in := range []map[string]any{
		{"Item": "a"}, {"Item": map[string]string{"Sku": "a"}}, {"Item": map[string]any{"Count": "a"}}, {"Items": []any{1}}, {"Items": map[string]any{}, "Texts": []any{1}}, {"Texts": map[string]any{"a": 1}}, {"Items": "a"},
	} {
		if data, err := tl.Marshal(in, typ); err == nil {
			t.Errorf("%v: got %x", in, data)
		}
	}
	for _, data := range []string{"\x12", "\x12\x02\x0a", "\x12\x01\x0a", "\x22\x02\x0a\x05", "\x32\x02\x12\x05", "\x42\x01\x42", "\x12\x01\x00"} {
		if got, err := tl.Unmarshal([]byte(data), typ); err == nil {
			t.Errorf("%x: got %v", data, got)
		}
	}
}

// Messages from strangers and maps that contain themselves must not exhaust the
// stack.
func TestTypelessDepth(t *testing.T) {
	tl, _, typ := codecsFor[tree]()
	cyclic := map[string]any{}
	cyclic["Child"] = cyclic
	if _, err := tl.Marshal(cyclic, typ); !errors.Is(err, errTooDeep) {
		t.Errorf("got %v", err)
	}
	nested := func(levels int) []byte {
		in := map[string]any{}
		for range levels {
			in = map[string]any{"Child": in}
		}
		data, err := tl.Marshal(in, typ)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	data := nested(maxDepth)
	if _, err := tl.Unmarshal(data, typ); err != nil {
		t.Errorf("got %v", err)
	}
	data = append([]byte{0x42}, append(appendUvarintForTest(uint64(len(data))), data...)...)
	if _, err := tl.Unmarshal(data, typ); !errors.Is(err, errTooDeep) {
		t.Errorf("got %v", err)
	}
}

func appendUvarintForTest(n uint64) []byte {
	buffer := new(bytes.Buffer)
	pdk.UvarintInlineEncode(n, buffer)
	return buffer.Bytes()
}

// describe returns a description that does not belong to a Go type.
func describe(name string, fields ...*metadata.Field) *metadata.Type {
	for i, f := range fields {
		f.Tags = &metadata.Tags{Protobuf: &metadata.ProtobufInfo{WireType: pdk.WireTypeLen, FieldNum: i + 1}, MapKey: pdk.WireTypeLen, MapValue: pdk.WireTypeLen}
	}
	return &metadata.Type{Name: name, Fields: fields}
}

// Descriptions can also come from another place than Go, such as a .proto file.
func TestTypelessWithoutGoType(t *testing.T) {
	root := describe("a.Root",
		&metadata.Field{Name: "node", Kind: reflect.Struct, TypeName: "a.Node", IsPointer: true},
		&metadata.Field{Name: "nodes", Kind: reflect.Slice, Index: reflect.Struct, IndexType: "a.Node"},
		&metadata.Field{Name: "map", Kind: reflect.Map, Key: reflect.String, Index: reflect.Struct, IndexType: "a.Node"},
	)
	node := describe("a.Node",
		&metadata.Field{Name: "text", Kind: reflect.String},
		&metadata.Field{Name: "root", Kind: reflect.Struct, TypeName: "a.Root", IsPointer: true},
	)
	in := map[string]any{
		"node":  map[string]any{"text": "a", "root": map[string]any{"node": map[string]any{"text": "b"}}},
		"nodes": []any{map[string]any{"text": "c"}}, "map": map[any]any{"k": map[string]any{"text": "d"}},
	}
	tl := NewTypeless()
	tl.Register(root)
	if _, err := tl.Marshal(in, root); err == nil || err.Error() != "type a.Node has not been registered" {
		t.Errorf("got %v", err)
	}
	if _, err := tl.Unmarshal([]byte("\x0a\x00"), root); err == nil || err.Error() != "type a.Node has not been registered" {
		t.Errorf("got %v", err)
	}
	tl.Register(node)
	data, err := tl.Marshal(in, root)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := tl.Unmarshal(data, root); err != nil || !reflect.DeepEqual(got, any(in)) {
		t.Errorf("got %v, %v", got, err)
	}

	// A name of the metadata package can be used without registering it here.
	metadata.RegisterTypeFor[treeItem]()
	mixed := describe("a.Mixed", &metadata.Field{Name: "item", Kind: reflect.Struct, TypeName: "codecs.treeItem"})
	tl.Register(mixed)
	if data, err := tl.Marshal(map[string]any{"item": map[string]any{"Sku": "a"}}, mixed); err != nil || string(data) != "\x0a\x03\x0a\x01a" {
		t.Errorf("got %x, %v", data, err)
	}
}

func TestTypelessConcurrent(t *testing.T) {
	_, fields := newTree()
	metadata.RegisterTypeFor[tree]()
	typ := metadata.CaptureTypeFor[tree]()
	root := describe("a.List", &metadata.Field{Name: "trees", Kind: reflect.Slice, Index: reflect.Struct, IndexType: "codecs.tree"})
	tl := NewTypeless()
	tl.Register(root)
	var group sync.WaitGroup
	for i := range 8 {
		group.Add(1)
		go func() {
			defer group.Done()
			for n := range 50 {
				tl.Register(describe(fmt.Sprintf("a.Other%d.%d", i, n)))
				data, err := tl.Marshal(map[string]any{"trees": []any{fields}}, root)
				if err != nil {
					t.Error(err)
					return
				}
				if got, err := tl.Unmarshal(data, root); err != nil || !reflect.DeepEqual(got, any(map[string]any{"trees": []any{fields}})) {
					t.Errorf("got %v, %v", got, err)
				}
				tl.Register(typ)
			}
		}()
	}
	group.Wait()
}

// Whatever the dynamic codec reads, the typeless one must read too, with the same
// meaning.
func FuzzTypeless(f *testing.F) {
	tl, d, typ := codecsFor[tree]()
	in, _ := newTree()
	data, err := d.Marshal(in)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(data)
	f.Add([]byte("\x12\x03\x0a\x01a\x12\x02\x10\x05"))
	f.Fuzz(func(t *testing.T, data []byte) {
		var want tree
		wantErr := d.Unmarshal(data, &want)
		fields, err := tl.Unmarshal(data, typ)
		if (err == nil) != (wantErr == nil) {
			t.Fatalf("got %v, want %v", err, wantErr)
		}
		if err != nil {
			return
		}
		again, err := tl.Marshal(fields.(map[string]any), typ)
		if err != nil {
			t.Fatal(err)
		}
		var got tree
		if err := d.Unmarshal(again, &got); err != nil {
			t.Fatal(err)
		}
		normal := func(v *tree) string {
			out := new(bytes.Buffer)
			print(out, reflect.ValueOf(v))
			return out.String()
		}
		if a, b := normal(&got), normal(&want); a != b {
			t.Fatalf("got  %s\nwant %s", a, b)
		}
	})
}

// print writes a value without a difference between nil and empty lists.
func print(out *bytes.Buffer, v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		{
			if v.IsNil() {
				out.WriteString("nil")
				return
			}
			out.WriteByte('&')
			print(out, v.Elem())
		}
	case reflect.Struct:
		{
			out.WriteByte('{')
			for i := range v.NumField() {
				print(out, v.Field(i))
				out.WriteByte(' ')
			}
			out.WriteByte('}')
		}
	case reflect.Slice:
		{
			out.WriteByte('[')
			for i := range v.Len() {
				print(out, v.Index(i))
				out.WriteByte(' ')
			}
			out.WriteByte(']')
		}
	case reflect.Map:
		{
			entries := make(map[string]string)
			for iter := v.MapRange(); iter.Next(); {
				value := new(bytes.Buffer)
				print(value, iter.Value())
				entries[fmt.Sprintf("%#v", iter.Key())] = value.String()
			}
			fmt.Fprint(out, entries)
		}
	default:
		{
			fmt.Fprintf(out, "%#v", v)
		}
	}
}
