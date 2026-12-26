package codecs

import (
	"bytes"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/vedadiyan/protolizer/metadata"
	"github.com/vedadiyan/protolizer/pdk"
	"google.golang.org/protobuf/encoding/protowire"
)

type (
	wireItem struct {
		Id   int64  `protobuf:"varint,1,opt,name=id,proto3"`
		Name string `protobuf:"bytes,2,opt,name=name,proto3"`
	}

	wireMessage struct {
		Number  int64                `protobuf:"varint,1,opt,name=number,proto3"`
		Zigzag  int64                `protobuf:"zigzag64,2,opt,name=zigzag,proto3"`
		Data    []byte               `protobuf:"bytes,3,opt,name=data,proto3"`
		Item    *wireItem            `protobuf:"bytes,4,opt,name=item,proto3"`
		Items   []*wireItem          `protobuf:"bytes,5,rep,name=items,proto3"`
		Numbers []int32              `protobuf:"varint,6,rep,packed,name=numbers,proto3"`
		Blobs   [][]byte             `protobuf:"bytes,7,rep,name=blobs,proto3"`
		Strings map[string]string    `protobuf:"bytes,8,rep,name=strings,proto3" protobuf_key:"bytes,1,opt,name=key,proto3" protobuf_val:"bytes,2,opt,name=value,proto3"`
		Fixed   map[string]uint64    `protobuf:"bytes,9,rep,name=fixed,proto3" protobuf_key:"bytes,1,opt,name=key,proto3" protobuf_val:"fixed64,2,opt,name=value,proto3"`
		Nested  map[string]*wireItem `protobuf:"bytes,10,rep,name=nested,proto3" protobuf_key:"bytes,1,opt,name=key,proto3" protobuf_val:"bytes,2,opt,name=value,proto3"`
		Self    *wireMessage         `protobuf:"bytes,11,opt,name=self,proto3"`
	}

	// wireStatic is a type with code like that of the generator.
	wireStatic struct {
		Data    []byte  `protobuf:"bytes,1,opt,name=data,proto3"`
		Numbers []int64 `protobuf:"varint,2,rep,packed,name=numbers,proto3"`
	}
)

func (x *wireStatic) Init() {}

func (x *wireStatic) Type() metadata.Type {
	return *metadata.CaptureTypeFor[wireStatic]()
}

func (x *wireStatic) IsZero(f *metadata.Field) bool {
	if f.Tags.Protobuf.FieldNum == 1 {
		return len(x.Data) == 0
	}
	return x.Numbers == nil
}

func (x *wireStatic) Encode(f *metadata.Field, buffer *bytes.Buffer) error {
	if f.Tags.Protobuf.FieldNum == 1 {
		pdk.BytesInlineEncode(x.Data, buffer)
		return nil
	}
	if len(x.Numbers) == 0 {
		return nil
	}
	var packed bytes.Buffer
	for _, n := range x.Numbers {
		pdk.SignedNumberInlineEncoder(n, f.Tags.Protobuf.WireType, &packed)
	}
	pdk.BufferInlineEncode(&packed, buffer)
	return nil
}

func (x *wireStatic) Decode(f *metadata.Field, buffer *bytes.Buffer) error {
	data, err := pdk.BytesDecode(buffer)
	if err != nil {
		return err
	}
	if f.Tags.Protobuf.FieldNum == 1 {
		x.Data = data
		return nil
	}
	packed := bytes.NewBuffer(data)
	for packed.Len() != 0 {
		n, err := pdk.SignedNumberDecoder(f.Tags.Protobuf.WireType, packed)
		if err != nil {
			return err
		}
		x.Numbers = append(x.Numbers, n)
	}
	return nil
}

func init() {
	metadata.RegisterTypeFor[wireStatic]()
}

func newWireCodec() *Dynamic {
	d := NewDynamic()
	d.Register(reflect.TypeFor[wireMessage]())
	return d
}

// wireVarint appends a varint field.
func wireVarint(b []byte, field protowire.Number, v uint64) []byte {
	return protowire.AppendVarint(protowire.AppendTag(b, field, protowire.VarintType), v)
}

// wireBytes appends a length-prefixed field.
func wireBytes(b []byte, field protowire.Number, v []byte) []byte {
	return protowire.AppendBytes(protowire.AppendTag(b, field, protowire.BytesType), v)
}

func TestWireFormat(t *testing.T) {
	key := wireBytes(nil, 1, []byte("k"))
	value := wireBytes(nil, 2, []byte("v"))
	negative := int64(-5)
	item := wireBytes(wireVarint(nil, 1, 7), 2, []byte("x"))

	tests := []struct {
		name  string
		input []byte
		want  wireMessage
	}{
		{
			name:  "signed number is a plain varint",
			input: wireVarint(nil, 1, uint64(negative)),
			want:  wireMessage{Number: -5},
		},
		{
			name:  "zigzag number",
			input: wireVarint(nil, 2, protowire.EncodeZigZag(-5)),
			want:  wireMessage{Zigzag: -5},
		},
		{
			name:  "unknown fields are skipped",
			input: wireVarint(wireBytes(wireVarint(nil, 99, 1), 98, []byte("abc")), 1, 5),
			want:  wireMessage{Number: 5},
		},
		{
			name:  "unknown group is skipped",
			input: wireVarint(protowire.AppendTag(wireVarint(protowire.AppendTag(nil, 90, protowire.StartGroupType), 1, 3), 90, protowire.EndGroupType), 1, 5),
			want:  wireMessage{Number: 5},
		},
		{
			name:  "list that is not packed",
			input: wireVarint(wireVarint(nil, 6, 1), 6, 2),
			want:  wireMessage{Numbers: []int32{1, 2}},
		},
		{
			name:  "list of bytes",
			input: wireBytes(wireBytes(nil, 7, []byte("a")), 7, []byte("b")),
			want:  wireMessage{Blobs: [][]byte{[]byte("a"), []byte("b")}},
		},
		{
			name:  "map entries split by another field",
			input: wireBytes(wireVarint(wireBytes(nil, 8, append(bytes.Clone(key), value...)), 1, 5), 8, append(wireBytes(nil, 1, []byte("l")), value...)),
			want:  wireMessage{Number: 5, Strings: map[string]string{"k": "v", "l": "v"}},
		},
		{
			name:  "map value before key",
			input: wireBytes(nil, 8, append(bytes.Clone(value), key...)),
			want:  wireMessage{Strings: map[string]string{"k": "v"}},
		},
		{
			name:  "map entry without value",
			input: wireBytes(nil, 8, key),
			want:  wireMessage{Strings: map[string]string{"k": ""}},
		},
		{
			name:  "map of fixed numbers",
			input: wireBytes(nil, 9, protowire.AppendFixed64(protowire.AppendTag(bytes.Clone(key), 2, protowire.Fixed64Type), 9)),
			want:  wireMessage{Fixed: map[string]uint64{"k": 9}},
		},
		{
			name:  "map of messages",
			input: wireBytes(nil, 10, wireBytes(bytes.Clone(key), 2, item)),
			want:  wireMessage{Nested: map[string]*wireItem{"k": {Id: 7, Name: "x"}}},
		},
		{
			name:  "message in itself",
			input: wireBytes(nil, 11, wireVarint(nil, 1, 5)),
			want:  wireMessage{Self: &wireMessage{Number: 5}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := newWireCodec()
			var got wireMessage
			if err := d.Unmarshal(tt.input, &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}

			data, err := d.Marshal(&got)
			if err != nil {
				t.Fatal(err)
			}
			var again wireMessage
			if err := d.Unmarshal(data, &again); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(again, tt.want) {
				t.Fatalf("after a round trip: got %+v, want %+v", again, tt.want)
			}
		})
	}
}

func TestWireBrokenListItem(t *testing.T) {
	var out wireMessage
	if err := newWireCodec().Unmarshal(wireBytes(nil, 5, []byte{0x12, 0x7f}), &out); err == nil {
		t.Fatal("expected an error for a broken item")
	}
}

func TestWireNilMessages(t *testing.T) {
	d := newWireCodec()
	if data, err := d.Marshal((*wireMessage)(nil)); err != nil || len(data) != 0 {
		t.Fatalf("got %x, %v", data, err)
	}
	data, err := d.Marshal(&wireMessage{Items: []*wireItem{{Id: 1}, nil}, Nested: map[string]*wireItem{"k": nil}})
	if err != nil {
		t.Fatal(err)
	}
	var out wireMessage
	if err := d.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 2 || len(out.Nested) != 1 {
		t.Fatalf("got %+v", out)
	}
}

func TestWireEmptyCollections(t *testing.T) {
	data, err := newWireCodec().Marshal(&wireMessage{Items: []*wireItem{}, Numbers: []int32{}, Strings: map[string]string{}})
	if err != nil || len(data) != 0 {
		t.Fatalf("got %x, %v", data, err)
	}
	data, err = new(Static).Marshal(&wireStatic{Numbers: []int64{}})
	if err != nil || len(data) != 0 {
		t.Fatalf("static: got %x, %v", data, err)
	}
}

func TestWireDecodeTwice(t *testing.T) {
	d := newWireCodec()
	in := wireMessage{Numbers: []int32{1, 2}, Blobs: [][]byte{[]byte("a")}, Strings: map[string]string{"k": "v"}}
	data, err := d.Marshal(&in)
	if err != nil {
		t.Fatal(err)
	}
	out := wireMessage{Number: 9, Strings: map[string]string{"old": "old"}}
	for range 2 {
		if err := d.Unmarshal(data, &out); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(out, in) {
			t.Fatalf("got %+v, want %+v", out, in)
		}
	}
}

func TestWireStatic(t *testing.T) {
	s := new(Static)
	input := wireVarint(wireVarint(wireVarint(wireBytes(nil, 1, []byte("abc")), 99, 1), 2, 1), 2, 2)
	out := wireStatic{Data: []byte("old"), Numbers: []int64{9}}
	want := wireStatic{Data: []byte("abc"), Numbers: []int64{1, 2}}
	for range 2 {
		if err := s.Unmarshal(input, &out); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(out, want) {
			t.Fatalf("got %+v, want %+v", out, want)
		}
	}
	if err := s.Unmarshal(nil, &out); err != nil || out.Data != nil || out.Numbers != nil {
		t.Fatalf("got %+v, %v", out, err)
	}
	if data, err := s.Marshal((*wireStatic)(nil)); err != nil || len(data) != 0 {
		t.Fatalf("got %x, %v", data, err)
	}
}

// Bytes must not be in a buffer that is used for another message.
func TestWireStaticBytesAreNotReused(t *testing.T) {
	s := new(Static)
	var first, second wireStatic
	if err := s.Unmarshal(wireBytes(nil, 1, []byte("first")), &first); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		if err := s.Unmarshal(wireBytes(nil, 1, []byte("other")), &second); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Marshal(&second); err != nil {
			t.Fatal(err)
		}
	}
	if string(first.Data) != "first" {
		t.Fatalf("got %q", first.Data)
	}
}

// Appending to bytes must not overwrite the data that follows them.
func TestWireBytesCapacity(t *testing.T) {
	input := wireBytes(wireBytes(nil, 7, []byte("a")), 7, []byte("b"))
	var out wireMessage
	if err := newWireCodec().Unmarshal(input, &out); err != nil {
		t.Fatal(err)
	}
	_ = append(out.Blobs[0], "xxxx"...)
	if string(out.Blobs[1]) != "b" {
		t.Fatalf("got %q", out.Blobs[1])
	}
}

func TestWireConcurrent(t *testing.T) {
	d := NewDynamic()
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d.Register(reflect.TypeFor[wireMessage]())
			name := fmt.Sprint("client", i)
			in := wireMessage{Strings: map[string]string{name: name}, Items: []*wireItem{{Id: int64(i), Name: name}}}
			for range 500 {
				data, err := d.Marshal(&in)
				if err != nil {
					t.Error(err)
					return
				}
				var out wireMessage
				if err := d.Unmarshal(data, &out); err != nil || !reflect.DeepEqual(in, out) {
					t.Errorf("got %+v, %v", out, err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

// wireDefault is a type with a default value.
type wireDefault struct {
	Data    []byte  `protobuf:"bytes,1,opt,name=data,proto3"`
	Numbers []int64 `protobuf:"varint,2,rep,packed,name=numbers,proto3"`
}

func (x *wireDefault) Init() { x.Data = []byte("default") }

func (x *wireDefault) Type() metadata.Type {
	return *metadata.CaptureTypeFor[wireDefault]()
}

func (x *wireDefault) IsZero(f *metadata.Field) bool { return (*wireStatic)(x).IsZero(f) }

func (x *wireDefault) Encode(f *metadata.Field, buffer *bytes.Buffer) error {
	return (*wireStatic)(x).Encode(f, buffer)
}

func (x *wireDefault) Decode(f *metadata.Field, buffer *bytes.Buffer) error {
	return (*wireStatic)(x).Decode(f, buffer)
}

func TestWireStaticDefaults(t *testing.T) {
	metadata.RegisterTypeFor[wireDefault]()
	s := new(Static)
	out := &wireDefault{Data: []byte("old"), Numbers: []int64{9}}
	if err := s.Unmarshal(wireVarint(nil, 2, 1), out); err != nil {
		t.Fatal(err)
	}
	if string(out.Data) != "default" || !reflect.DeepEqual(out.Numbers, []int64{1}) {
		t.Fatalf("got %+v, want the default", out)
	}
	if err := s.Unmarshal(wireBytes(nil, 1, []byte("new")), out); err != nil {
		t.Fatal(err)
	}
	if string(out.Data) != "new" || out.Numbers != nil {
		t.Fatalf("got %+v", out)
	}
}

// The fields around an embedded message must not be changed.
func TestWireStaticEmbedded(t *testing.T) {
	out := &struct {
		Other string
		*wireStatic
	}{"other", new(wireStatic)}
	if err := new(Static).Unmarshal(wireBytes(nil, 1, []byte("new")), out); err != nil {
		t.Fatal(err)
	}
	if out.Other != "other" || string(out.Data) != "new" {
		t.Fatalf("got %+v", out)
	}
}
