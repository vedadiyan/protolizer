package codecs

import (
	"bytes"
	"math"
	"reflect"
	"testing"

	"github.com/vedadiyan/protolizer/metadata"
	"github.com/vedadiyan/protolizer/pdk"
	"google.golang.org/protobuf/encoding/protowire"
)

type (
	kindsMessage struct {
		Bool    bool              `protobuf:"varint,1,opt,name=bool,proto3"`
		Int     int32             `protobuf:"varint,2,opt,name=int,proto3"`
		Uint    uint32            `protobuf:"varint,3,opt,name=uint,proto3"`
		Fixed32 uint32            `protobuf:"fixed32,4,opt,name=fixed32,proto3"`
		Fixed64 uint64            `protobuf:"fixed64,5,opt,name=fixed64,proto3"`
		Signed  int32             `protobuf:"fixed32,6,opt,name=signed,proto3"`
		Zigzag  int32             `protobuf:"zigzag32,7,opt,name=zigzag,proto3"`
		Float   float32           `protobuf:"fixed32,8,opt,name=float,proto3"`
		Double  float64           `protobuf:"fixed64,9,opt,name=double,proto3"`
		String  string            `protobuf:"bytes,10,opt,name=string,proto3"`
		Bytes   []byte            `protobuf:"bytes,11,opt,name=bytes,proto3"`
		Array   [2]byte           `protobuf:"bytes,12,opt,name=array,proto3"`
		Numbers []int32           `protobuf:"varint,13,rep,packed,name=numbers,proto3"`
		Names   []string          `protobuf:"bytes,14,rep,name=names,proto3"`
		Map     map[string]uint32 `protobuf:"bytes,15,rep,name=map,proto3" protobuf_key:"bytes,1,opt,name=key" protobuf_val:"varint,2,opt,name=value"`
		Pair    [2]int32          `protobuf:"varint,16,rep,packed,name=pair,proto3"`
		Pointer *uint32           `protobuf:"varint,17,opt,name=pointer,proto3"`
	}

	unsupportedMessage struct {
		Channel chan int `protobuf:"bytes,1,opt,name=channel,proto3"`
	}

	endlessMessage struct {
		Next *endlessMessage `protobuf:"bytes,1,opt,name=next,proto3"`
	}
)

func kindsCodecs() (*Dynamic, *Typeless, *metadata.Type) {
	d := NewDynamic()
	d.Register(reflect.TypeFor[kindsMessage]())
	typ := metadata.CaptureTypeFor[kindsMessage]()
	tl := NewTypeless()
	tl.Register(typ)
	return d, tl, typ
}

func TestKinds(t *testing.T) {
	d, tl, typ := kindsCodecs()
	number := uint32(3)
	in := kindsMessage{
		Bool: true, Int: math.MinInt32, Uint: math.MaxUint32, Fixed32: 1, Fixed64: 2, Signed: -3, Zigzag: -4,
		Float: 1.5, Double: 2.5, String: "s", Bytes: []byte("b"), Array: [2]byte{1, 2}, Numbers: []int32{-1, 1},
		Names: []string{"", "n"}, Map: map[string]uint32{"k": 1}, Pair: [2]int32{5, 6}, Pointer: &number,
	}
	data, err := d.Marshal(&in)
	if err != nil {
		t.Fatal(err)
	}
	out := kindsMessage{Array: [2]byte{9, 9}, Pair: [2]int32{9, 9}}
	if err := d.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("got %+v, want %+v", out, in)
	}

	values, err := tl.Unmarshal(data, typ)
	if err != nil {
		t.Fatal(err)
	}
	got := values.(map[string]any)
	if got["Int"] != int64(math.MinInt32) || got["Zigzag"] != int64(-4) || got["Signed"] != int64(-3) || got["Uint"] != uint64(math.MaxUint32) {
		t.Fatalf("got %v", got)
	}
}

// Every value that is cut off must lead to an error, and never to a panic.
func TestTruncatedInput(t *testing.T) {
	d, tl, typ := kindsCodecs()
	number := uint32(300)
	in := kindsMessage{
		Bool: true, Int: 300, Uint: 300, Fixed32: 1, Fixed64: 2, Signed: -3, Zigzag: -400, Float: 1.5, Double: 2.5,
		String: "text", Bytes: []byte("bytes"), Array: [2]byte{1, 2}, Numbers: []int32{300, 1}, Names: []string{"name"},
		Map: map[string]uint32{"key": 300}, Pair: [2]int32{5, 6}, Pointer: &number,
	}
	for i := range reflect.TypeFor[kindsMessage]().NumField() {
		var single kindsMessage
		reflect.ValueOf(&single).Elem().Field(i).Set(reflect.ValueOf(in).Field(i))
		data, err := d.Marshal(&single)
		if err != nil {
			t.Fatal(err)
		}
		name := reflect.TypeFor[kindsMessage]().Field(i).Name
		for n := 1; n < len(data); n++ {
			if err := d.Unmarshal(data[:n], new(kindsMessage)); err == nil {
				t.Errorf("dynamic: %s: no error for %d of %d bytes", name, n, len(data))
			}
			if _, err := tl.Unmarshal(data[:n], typ); err == nil {
				t.Errorf("typeless: %s: no error for %d of %d bytes", name, n, len(data))
			}
		}
	}
}

func TestInvalidInput(t *testing.T) {
	d, tl, typ := kindsCodecs()
	entry := func(content ...byte) []byte { return wireBytes(nil, 15, content) }
	tests := map[string][]byte{
		"field number zero":     {0x00},
		"number too long":       append([]byte{0x10}, bytes.Repeat([]byte{0xff}, 11)...),
		"broken unknown field":  {0xa2, 0x06, 0x05},
		"broken packed item":    wireBytes(nil, 13, []byte{0x80}),
		"broken map key":        entry(0x0a, 9),
		"broken map value":      entry(0x10, 0x80),
		"broken map entry":      entry(0x18, 0x80),
		"invalid tag in an map": entry(0x00),
	}
	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			if err := d.Unmarshal(data, new(kindsMessage)); err == nil {
				t.Error("dynamic: expected an error")
			}
			if _, err := tl.Unmarshal(data, typ); err == nil {
				t.Error("typeless: expected an error")
			}
		})
	}

	for name, data := range map[string][]byte{
		"too many bytes": wireBytes(nil, 12, []byte{1, 2, 3}),
		"too many items": wireBytes(nil, 16, []byte{1, 2, 3}),
	} {
		if err := d.Unmarshal(data, new(kindsMessage)); err == nil {
			t.Errorf("%s for an array: expected an error", name)
		}
	}
}

// Unknown content of map entries and values with another wire type are skipped.
func TestSkippedInput(t *testing.T) {
	d, tl, typ := kindsCodecs()
	data := wireBytes(nil, 15, wireVarint(wireBytes(wireVarint(nil, 9, 1), 1, []byte("k")), 2, 5))
	data = wireBytes(data, 2, []byte("not a number"))
	data = wireVarint(data, 10, 5)
	var out kindsMessage
	if err := d.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if out.Map["k"] != 5 || out.Int != 0 || out.String != "" {
		t.Fatalf("got %+v", out)
	}
	values, err := tl.Unmarshal(data, typ)
	if err != nil {
		t.Fatal(err)
	}
	if got := values.(map[string]any)["Map"].(map[any]any)["k"]; got != uint64(5) {
		t.Fatalf("got %v", values)
	}
}

func TestUnsupportedValues(t *testing.T) {
	d, tl, typ := kindsCodecs()
	if _, err := d.Marshal(nil); err == nil {
		t.Error("nil: expected an error")
	}
	d.Register(reflect.TypeFor[int]())
	d.Register(reflect.TypeFor[unsupportedMessage]())
	if _, err := d.Marshal(&unsupportedMessage{Channel: make(chan int)}); err == nil {
		t.Error("channel: expected an error")
	}
	if err := d.Unmarshal(wireBytes(nil, 1, nil), new(unsupportedMessage)); err == nil {
		t.Error("channel: expected an error")
	}

	d.Register(reflect.TypeFor[endlessMessage]())
	endless := new(endlessMessage)
	endless.Next = endless
	if _, err := d.Marshal(endless); err == nil {
		t.Error("cycle: expected an error")
	}

	for _, name := range []string{"Bool", "Int", "Uint", "Fixed32", "Float", "Double", "String", "Bytes", "Numbers", "Names", "Map"} {
		if _, err := tl.Marshal(map[string]any{name: struct{ A int }{1}}, typ); err == nil {
			t.Errorf("%s: expected an error for a struct", name)
		}
	}
	for name, value := range map[string]any{
		"Numbers": []any{"text"}, "Names": []any{1}, "Map": map[any]any{"k": "text"},
	} {
		if _, err := tl.Marshal(map[string]any{name: value}, typ); err == nil {
			t.Errorf("%s: expected an error for an item", name)
		}
	}
	if _, err := tl.Marshal(map[string]any{"Map": map[any]any{1: uint32(1)}}, typ); err == nil {
		t.Error("expected an error for a key")
	}
	if _, err := tl.Marshal(map[string]any{"Numbers": []any{nil}}, typ); err == nil {
		t.Error("expected an error for a nil item")
	}
	if _, err := tl.Marshal(map[string]any{}, nil); err == nil {
		t.Error("expected an error without a type")
	}
}

func TestStaticErrors(t *testing.T) {
	s := new(Static)
	for name, data := range map[string][]byte{
		"tag":           {0x80},
		"unknown field": {0xa2, 0x06, 0x05},
		"list item":     {0x10, 0x80},
		"packed list":   wireBytes(nil, 2, []byte{0x80}),
	} {
		if err := s.Unmarshal(data, new(wireStatic)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	for name, data := range map[string][]byte{
		"list with another number": protowire.AppendFixed32(protowire.AppendTag(nil, 2, protowire.Fixed32Type), 1),
		"number in place of bytes": wireVarint(nil, 1, 1),
	} {
		out := new(wireStatic)
		if err := s.Unmarshal(data, out); err != nil || out.Data != nil || out.Numbers != nil {
			t.Errorf("%s: got %+v, %v", name, out, err)
		}
	}
	for name, data := range map[string][]byte{"no length": nil, "short": {5, 1}} {
		if err := s.UnmarshalFromBuffer(new(wireStatic), bytes.NewBuffer(data)); err == nil {
			t.Errorf("nested, %s: expected an error", name)
		}
	}
	buffer := bytes.NewBuffer(append([]byte{4, 0x0a, 2, 'o', 'k'}, "rest"...))
	out := new(wireStatic)
	if err := s.UnmarshalFromBuffer(out, buffer); err != nil || string(out.Data) != "ok" || buffer.String() != "rest" {
		t.Errorf("nested: got %+v, %v, %q left", out, err, buffer)
	}
}

// deepStatic is a type that contains itself, with code like that of the generator.
type deepStatic struct {
	Next *deepStatic `protobuf:"bytes,1,opt,name=next,proto3"`
	Data []byte      `protobuf:"bytes,2,opt,name=data,proto3"`
}

func (x *deepStatic) Init() {}

func (x *deepStatic) Type() metadata.Type { return *metadata.CaptureTypeFor[deepStatic]() }

func (x *deepStatic) IsZero(f *metadata.Field) bool {
	if f.Tags.Protobuf.FieldNum == 1 {
		return x.Next == nil
	}
	return len(x.Data) == 0
}

func (x *deepStatic) Encode(f *metadata.Field, buffer *bytes.Buffer) error {
	if f.Tags.Protobuf.FieldNum == 2 {
		pdk.BytesInlineEncode(x.Data, buffer)
		return nil
	}
	data, err := new(Static).InlineMarshal(x.Next)
	pdk.BufferInlineEncode(data, buffer)
	return err
}

func (x *deepStatic) Decode(f *metadata.Field, buffer *bytes.Buffer) (err error) {
	if f.Tags.Protobuf.FieldNum == 2 {
		x.Data, err = pdk.BytesDecode(buffer)
		return err
	}
	x.Next = new(deepStatic)
	return new(Static).UnmarshalFromBuffer(x.Next, buffer)
}

// nested returns a message with the given number of messages in each other.
func nested(levels int, content []byte) []byte {
	// The message is created from its end, because the content comes last.
	length := len(content)
	headers := make([][]byte, levels)
	size := length
	for i := range headers {
		headers[i] = protowire.AppendVarint(protowire.AppendTag(nil, 1, protowire.BytesType), uint64(length))
		length += len(headers[i])
		size += len(headers[i])
	}
	out := make([]byte, 0, size)
	for i := levels - 1; i >= 0; i-- {
		out = append(out, headers[i]...)
	}
	return append(out, content...)
}

func TestStaticNesting(t *testing.T) {
	metadata.RegisterTypeFor[deepStatic]()
	if !metadata.CaptureTypeFor[deepStatic]().IsRecursive() || metadata.CaptureTypeFor[wireStatic]().IsRecursive() {
		t.Fatal("IsRecursive() is wrong")
	}
	s := new(Static)
	large := wireBytes(nil, 2, make([]byte, 3*maxFlatLength))
	tests := []struct {
		name    string
		data    []byte
		wantErr bool
	}{
		{"small messages", nested(maxDepth/2, nil), false},
		{"large messages", nested(maxDepth, large), false},
		{"one level too many", nested(maxDepth+1, large), true},
		{"far too many", nested(3_000_000, nil), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			for range 2 {
				out := new(deepStatic)
				if err := s.Unmarshal(tt.data, out); (err != nil) != tt.wantErr {
					t.Fatalf("got %v, want an error: %t", err, tt.wantErr)
				}
			}
		})
	}
	t.Cleanup(func() {
		if n := len(_nesting.depths); n != 0 {
			t.Errorf("%d buffers are still counted", n)
		}
	})
}
