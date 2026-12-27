package codecs

import (
	"reflect"

	"github.com/vedadiyan/protolizer/metadata"
	"github.com/vedadiyan/protolizer/pdk"
)

type (
	// Reflected is implemented by generated message types. The depth is the number of
	// messages around this one. It is passed on to AppendMessage and ReadMessage.
	Reflected interface {
		// Encode appends the value of a field, without its tag, to out.
		Encode(field *metadata.Field, out []byte, depth int) ([]byte, error)
		// Decode reads the value of a field, whose tag was already read, from the front
		// of data, and returns the remaining data. It can also read further entries of a
		// list or a map. For a list of numbers, data has only the numbers, and all of
		// them are read.
		Decode(field *metadata.Field, data []byte, depth int) ([]byte, error)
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
)

// Marshal encodes v. Fields with zero values are left out. A nil pointer is
// encoded like an empty message.
func (*Static) Marshal(v Reflected) ([]byte, error) {
	buffer := _buffers.Get().(*[]byte)
	out, err := encodeFields(v, (*buffer)[:0], 0)
	return release(buffer, out, err)
}

// AppendMessage appends a nested message, with its length in front, to out. The depth is
// the one that was passed to Encode.
func (*Static) AppendMessage(out []byte, v Reflected, depth int) ([]byte, error) {
	start := len(out)
	out, err := encodeFields(v, append(out, 0), depth+1)
	if err != nil {
		return nil, err
	}
	return pdk.AppendLength(out, start), nil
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

	err := decodeFields(v, &typ, data[:len(data):len(data)], 0)
	if err == nil && used {
		removeEmptyLists(val.Elem(), &typ)
	}
	return err
}

// ReadMessage decodes the nested message at the front of data, which has its length in
// front, to v. It returns the remaining data. Fields that are not in the message keep
// their values. Bytes in v share the memory of data. The depth is the one that was passed
// to Decode.
func (*Static) ReadMessage(data []byte, v Reflected, depth int) ([]byte, error) {
	message, rest, err := pdk.ReadBytes(data)
	if err != nil {
		return nil, err
	}
	typ := v.Type()
	return rest, decodeFields(v, &typ, message, depth+1)
}

// encodeFields appends the fields of v to out.
func encodeFields(v Reflected, out []byte, depth int) ([]byte, error) {
	if depth > maxDepth {
		return nil, errTooDeep
	}
	if val := reflect.ValueOf(v); !val.IsValid() || val.Kind() == reflect.Pointer && val.IsNil() {
		return out, nil
	}
	typ := v.Type()
	for _, field := range typ.Fields {
		if v.IsZero(field) {
			continue
		}
		start := len(out)
		var err error
		if out, err = v.Encode(field, append(out, field.Tag...), depth); err != nil {
			return nil, err
		}
		if len(out) == start+len(field.Tag) {
			// An empty list or map has no entries, so it must not have a tag.
			out = out[:start]
		}
	}
	return out, nil
}

// resetFields sets the fields of a message to zero before decoding. Lists keep their
// memory, because generated code appends to them. It returns false if the message was new,
// so that there was nothing to do.
func resetFields(val reflect.Value, typ *metadata.Type) bool {
	lists, others := typ.Indexes()
	if areZero(val, others) && areZero(val, lists) {
		return false
	}
	for _, i := range lists {
		val.Field(i).SetLen(0)
	}
	for _, i := range others {
		val.Field(i).SetZero()
	}
	return true
}

// areZero returns whether the fields with the given indexes are zero. This is faster than
// IsZero for the whole struct, which reads the names of its fields.
func areZero(val reflect.Value, indexes []int) bool {
	for _, i := range indexes {
		if !val.Field(i).IsZero() {
			return false
		}
	}
	return true
}

// removeEmptyLists sets lists without items to nil, as they would be in a new
// message.
func removeEmptyLists(val reflect.Value, typ *metadata.Type) {
	lists, _ := typ.Indexes()
	for _, i := range lists {
		if list := val.Field(i); list.Len() == 0 {
			list.SetZero()
		}
	}
}

// decodeFields reads all fields in data to v.
func decodeFields(v Reflected, typ *metadata.Type, data []byte, depth int) error {
	if depth > maxDepth {
		return errTooDeep
	}
	layout, next := typ.Layout(), 0
	for len(data) != 0 {
		i, wireType, rest, err := layout.Find(data, next)
		if err != nil {
			return err
		}
		if i < 0 {
			data = rest
			continue
		}
		next = i + 1
		if data, err = decodeField(v, typ.Fields[i], layout.Form(i), rest, wireType, depth); err != nil {
			return err
		}
	}
	return nil
}

// decodeField reads the value of a field and returns the remaining data. Generated code
// gets only the numbers of a list of numbers, whether they are packed or not.
func decodeField(v Reflected, field *metadata.Field, form *metadata.Form, data []byte, wireType pdk.WireType, depth int) ([]byte, error) {
	if !form.Packable {
		return v.Decode(field, data, depth)
	}
	var values, rest []byte
	var err error
	if wireType == pdk.WireTypeLen {
		values, rest, err = pdk.ReadBytes(data)
	} else {
		_, rest, err = pdk.ReadNumber(wireType, data)
		values = data[:len(data)-len(rest)]
	}
	if err != nil {
		return nil, err
	}
	_, err = v.Decode(field, values, depth)
	return rest, err
}
