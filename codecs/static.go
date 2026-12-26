package codecs

import (
	"bytes"
	"fmt"
	"reflect"
	"sync"

	aloc "github.com/vedadiyan/protolizer/memory"
	"github.com/vedadiyan/protolizer/metadata"
	"github.com/vedadiyan/protolizer/pdk"
	"github.com/vedadiyan/protolizer/util"
)

type (
	// Reflected is implemented by generated message types.
	Reflected interface {
		// Encode writes the value of a field, without its tag, to the buffer.
		Encode(*metadata.Field, *bytes.Buffer) error
		// Decode reads the value of a field, whose tag was already read, from the
		// buffer. It can also read further entries of a list or a map.
		Decode(*metadata.Field, *bytes.Buffer) error
		// Init prepares a new message, for example with default values.
		Init()
		// Type returns the description of the message type.
		Type() metadata.Type
		// IsZero returns whether a field has its zero value and is therefore not
		// encoded.
		IsZero(*metadata.Field) bool
	}
	// Static encodes and decodes types with generated code. It has no state and is
	// safe for concurrent use.
	Static struct{}
	// nesting counts the large messages that are being decoded inside each other.
	nesting struct {
		mut    sync.Mutex
		depths map[*bytes.Buffer]int
	}
)

// maxFlatLength is the length up to which the nesting of a message does not have
// to be counted. Every level takes at least two bytes, so a message of this length
// cannot have more than maxDepth levels.
const maxFlatLength = 2 * maxDepth

// _nesting belongs to the static codec. Nested messages are decoded from the same
// buffer as the message around them, so the buffer identifies them. The depth
// cannot be passed on, because it would have to go through generated code.
var _nesting = nesting{depths: make(map[*bytes.Buffer]int)}

// enter adds a level. It returns errTooDeep if there are already maxDepth of them.
func (n *nesting) enter(data *bytes.Buffer) error {
	n.mut.Lock()
	defer n.mut.Unlock()
	depth := n.depths[data]
	if depth == maxDepth {
		return errTooDeep
	}
	n.depths[data] = depth + 1
	return nil
}

// leave removes a level.
func (n *nesting) leave(data *bytes.Buffer) {
	n.mut.Lock()
	defer n.mut.Unlock()
	if n.depths[data] == 1 {
		delete(n.depths, data)
		return
	}
	n.depths[data]--
}

// _readers holds buffers for reading data that they do not own.
var _readers = sync.Pool{
	New: func() any {
		return new(bytes.Buffer)
	},
}

// Marshal encodes v. Fields with zero values are left out. A nil pointer is
// encoded like an empty message.
func (*Static) Marshal(v Reflected) ([]byte, error) {
	buffer := aloc.Alloc(0)
	defer aloc.Dealloc(buffer)
	if err := encodeFields(v, buffer); err != nil {
		return nil, err
	}

	return bytes.Clone(buffer.Bytes()), nil
}

// InlineMarshal encodes v to a buffer from the memory package. Pass the buffer to
// memory.Dealloc when it is no longer needed. The buffer is never nil.
func (*Static) InlineMarshal(v Reflected) (*bytes.Buffer, error) {
	buffer := aloc.Alloc(0)
	return buffer, encodeFields(v, buffer)
}

// Unmarshal decodes data to v. The previous content of the fields is replaced:
// fields that are not in data have the values set by Init. The memory of lists is
// used again. Fields that are unknown to the type are skipped. Fields of type
// bytes are not copied: they share the memory of data, so data must not be changed
// while v is in use.
//
// If v is a struct in which a generated type is embedded, its previous content is
// not removed.
func (*Static) Unmarshal(data []byte, v Reflected) error {
	typ := v.Type()
	val := reflect.ValueOf(v)
	used := false
	switch {
	case !typ.IsPointer(val.Type()):
		{
			// The message is embedded in another struct, whose fields are not known.
		}
	case typ.IsPlain():
		{
			val.Elem().SetZero()
		}
	default:
		{
			used = resetFields(val.Elem(), &typ)
		}
	}
	v.Init()

	buffer := _readers.Get().(*bytes.Buffer)
	*buffer = *bytes.NewBuffer(data[:len(data):len(data)])
	err := decodeBuffer(v, &typ, buffer)
	*buffer = bytes.Buffer{}
	_readers.Put(buffer)

	if err == nil && used {
		removeEmptyLists(val.Elem(), &typ)
	}
	return err
}

// UnmarshalFromBuffer decodes a nested message, which starts with its length, to
// v. Fields that are not in the message keep their values. Bytes in v share the
// memory of data. Messages that are nested too deeply lead to an error.
func (*Static) UnmarshalFromBuffer(v Reflected, data *bytes.Buffer) error {
	typ := v.Type()
	l, err := pdk.UvarintDecode(data)
	if err != nil {
		return err
	}
	if l > uint64(data.Len()) {
		return errTruncated
	}
	// The buffer is limited to the message while it is decoded, so that its lists
	// cannot continue in the message around it.
	message := data.Next(int(l))
	if l > maxFlatLength && typ.IsRecursive() {
		if err := _nesting.enter(data); err != nil {
			return err
		}
		defer _nesting.leave(data)
	}
	rest := *data
	*data = *bytes.NewBuffer(message[:len(message):len(message)])
	err = decodeBuffer(v, &typ, data)
	*data = rest
	return err
}

// encodeFields appends the fields of v to a buffer.
func encodeFields(v Reflected, buffer *bytes.Buffer) error {
	if val := reflect.ValueOf(v); !val.IsValid() || val.Kind() == reflect.Pointer && val.IsNil() {
		return nil
	}
	typ := v.Type()
	for _, field := range typ.Fields {
		if v.IsZero(field) {
			continue
		}
		start := buffer.Len()
		if len(field.Tag) == 1 {
			buffer.WriteByte(field.Tag[0])
		} else {
			util.IgnoreReturn(buffer.Write(field.Tag))
		}
		if err := v.Encode(field, buffer); err != nil {
			return err
		}
		if buffer.Len() == start+len(field.Tag) {
			// An empty list or map has no entries, so it must not have a tag.
			buffer.Truncate(start)
		}
	}
	return nil
}

// resetFields sets the fields of a message to zero before decoding. Lists keep their
// memory, because generated code appends to them. It returns whether lists were
// reset.
func resetFields(val reflect.Value, typ *metadata.Type) bool {
	if val.IsZero() {
		return false
	}
	for _, f := range typ.Fields {
		field := val.Field(f.FieldIndex[0])
		if !field.CanSet() {
			continue
		}
		if f.Kind == reflect.Slice && !f.IsPointer && f.Index != reflect.Uint8 && field.Len() != 0 {
			field.SetLen(0)
			continue
		}
		field.SetZero()
	}
	return true
}

// removeEmptyLists sets lists without items to nil, as they would be in a new
// message.
func removeEmptyLists(val reflect.Value, typ *metadata.Type) {
	for _, f := range typ.Fields {
		if f.Kind != reflect.Slice || f.IsPointer || f.Index == reflect.Uint8 {
			continue
		}
		if field := val.Field(f.FieldIndex[0]); field.CanSet() && field.Len() == 0 {
			field.SetZero()
		}
	}
}

// decodeBuffer reads fields to v until the buffer is empty.
func decodeBuffer(v Reflected, typ *metadata.Type, buffer *bytes.Buffer) error {
	next := 0
	for buffer.Len() != 0 {
		var number int32
		var wireType pdk.WireType
		var err error
		if b := buffer.Bytes()[0]; b >= 8 && b < 0x80 {
			number, wireType = int32(b>>3), pdk.WireType(b&7)
			buffer.Next(1)
		} else if number, wireType, err = pdk.TagDecode(buffer); err != nil {
			return err
		}

		// Fields are usually in order, so the search can start with the next one.
		var field *metadata.Field
		if next < len(typ.Fields) && typ.Fields[next].Tags.Protobuf.FieldNum == int(number) {
			field = typ.Fields[next]
			next++
		} else {
			field = typ.FieldsIndexer[int(number)]
		}

		switch {
		case field == nil:
			{
				err = pdk.Skip(buffer, number, wireType)
			}
		case len(field.Tag) == 0 || pdk.WireType(field.Tag[0]&7) == wireType:
			{
				err = v.Decode(field, buffer)
			}
		case field.Kind == reflect.Slice && field.Tags.Protobuf.WireType != pdk.WireTypeLen:
			{
				err = decodeUnpacked(v, field, buffer, number, wireType)
			}
		default:
			{
				err = pdk.Skip(buffer, number, wireType)
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// decodeUnpacked reads an item of a list of numbers that is not packed. Generated
// code expects a packed list, so it is given one with a single item.
func decodeUnpacked(v Reflected, field *metadata.Field, buffer *bytes.Buffer, number int32, wireType pdk.WireType) error {
	n, err := pdk.ValueLength(buffer.Bytes(), number, wireType)
	if err != nil {
		return err
	}
	item := buffer.Next(n)
	if wireType != encodedType(field.Tags.Protobuf.WireType) {
		return nil
	}
	packed := aloc.Alloc(0)
	defer aloc.Dealloc(packed)
	pdk.BytesInlineEncode(item, packed)
	if err := v.Decode(field, packed); err != nil {
		return fmt.Errorf("invalid item in field %s: %w", field.Name, err)
	}
	return nil
}
