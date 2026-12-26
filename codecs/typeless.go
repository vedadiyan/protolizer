package codecs

import (
	"encoding/binary"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/vedadiyan/protolizer/metadata"
	"github.com/vedadiyan/protolizer/pdk"
)

type (
	// Typeless encodes and decodes maps with the description of a type. It does not
	// support nested messages. It is safe for concurrent use.
	Typeless struct {
		types atomic.Pointer[typelessTypes]
		mut   sync.Mutex
	}

	// typelessTypes holds the registered types. A type is found by its description
	// or, if that is another copy, by its name.
	typelessTypes struct {
		types map[*metadata.Type]*typelessMessage
		names map[string]*typelessMessage
	}

	// typelessMessage encodes and decodes a map.
	typelessMessage struct {
		fields  []typelessField
		numbers map[int]int
	}

	// typelessField encodes and decodes a value in a map. The functions for encoding
	// also write the tag, and those for decoding expect that it was already read. The
	// old value is passed to decode if the field occurs again.
	typelessField struct {
		name     string
		number   int
		wireType pdk.WireType
		packable bool
		encode   func(out []byte, v reflect.Value) ([]byte, error)
		decode   func(data []byte, wireType pdk.WireType, old any) (any, []byte, error)
	}

	// typelessValue encodes and decodes a single value without its tag. The value zero
	// is used if a part of a map entry is missing.
	typelessValue struct {
		wireType pdk.WireType
		zero     any
		encode   func(out []byte, v reflect.Value) ([]byte, error)
		decode   func(data []byte) (any, []byte, error)
	}
)

// NewTypeless returns a Typeless without registered types.
func NewTypeless() *Typeless {
	out := new(Typeless)
	out.types.Store(&typelessTypes{
		types: make(map[*metadata.Type]*typelessMessage),
		names: make(map[string]*typelessMessage),
	})
	return out
}

// Marshal encodes a map from the Go names of the fields to their values. The
// values must have the kinds given by the registered type t, but lists and maps
// can also have the types returned by Unmarshal. Fields that are missing or zero
// are left out.
func (tl *Typeless) Marshal(v map[string]any, t *metadata.Type) ([]byte, error) {
	m, ok := tl.find(t)
	if !ok {
		return nil, fmt.Errorf("type %s has not been registered", typelessName(t))
	}

	buffer := _buffers.Get().(*[]byte)
	defer _buffers.Put(buffer)
	out, err := m.encode((*buffer)[:0], v)
	if err != nil {
		return nil, err
	}
	res := make([]byte, len(out))
	copy(res, out)
	if cap(out) <= maxPooledSize {
		*buffer = out
	}
	return res, nil
}

// Unmarshal decodes data to a map[string]any from the Go names of the fields to
// their values. Integers are returned as int64 or uint64, lists as []any, and maps
// as map[any]any. Fields that are unknown to the registered type t are skipped.
// Bytes are not copied: they share the memory of data, so data must not be changed
// while the result is in use.
func (tl *Typeless) Unmarshal(data []byte, t *metadata.Type) (any, error) {
	m, ok := tl.find(t)
	if !ok {
		return nil, fmt.Errorf("type %s has not been registered", typelessName(t))
	}
	return m.decode(data)
}

// Register prepares the codec for a type. If several types have the same name,
// they can only be used with the description that was registered.
func (tl *Typeless) Register(t *metadata.Type) {
	m := newTypelessMessage(t)

	tl.mut.Lock()
	defer tl.mut.Unlock()
	current := tl.types.Load()
	next := &typelessTypes{types: maps.Clone(current.types), names: maps.Clone(current.names)}
	next.types[t] = m
	next.names[t.Name] = m
	tl.types.Store(next)
}

// find returns the message for a description.
func (tl *Typeless) find(t *metadata.Type) (*typelessMessage, bool) {
	if t == nil {
		return nil, false
	}
	types := tl.types.Load()
	if m, ok := types.types[t]; ok {
		return m, true
	}
	m, ok := types.names[t.Name]
	return m, ok
}

// typelessName returns the name of a type for error messages.
func typelessName(t *metadata.Type) string {
	if t == nil {
		return "<nil>"
	}
	return t.Name
}

// newTypelessMessage returns the functions for a type.
func newTypelessMessage(t *metadata.Type) *typelessMessage {
	out := &typelessMessage{numbers: make(map[int]int)}
	for _, f := range t.Fields {
		field := newTypelessField(f)
		field.name = f.Name
		field.number = f.Tags.Protobuf.FieldNum
		out.numbers[field.number] = len(out.fields)
		out.fields = append(out.fields, field)
	}
	return out
}

// encode appends the fields in the map.
func (m *typelessMessage) encode(out []byte, in map[string]any) ([]byte, error) {
	for i := range m.fields {
		f := &m.fields[i]
		v, ok := in[f.name]
		if !ok || v == nil {
			continue
		}
		val := concrete(reflect.ValueOf(v))
		if !val.IsValid() || reflect.TypeOf(v).Kind() != reflect.Pointer && val.IsZero() {
			continue
		}
		var err error
		if out, err = f.encode(out, val); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// decode returns all fields in data.
func (m *typelessMessage) decode(data []byte) (map[string]any, error) {
	out := make(map[string]any)
	next := 0
	for len(data) != 0 {
		number, wireType, rest, err := readTag(data)
		if err != nil {
			return nil, err
		}
		i, ok := next, true
		if i >= len(m.fields) || m.fields[i].number != number {
			i, ok = m.numbers[number]
		}
		if !ok || !m.fields[i].accepts(wireType) {
			if data, err = skipValue(rest, number, wireType); err != nil {
				return nil, err
			}
			continue
		}
		next = i + 1

		f := &m.fields[i]
		var value any
		if value, data, err = f.decode(rest, wireType, out[f.name]); err != nil {
			return nil, err
		}
		out[f.name] = value
	}
	return out, nil
}

// accepts returns whether the field can be decoded from a value with the given
// wire type. Lists of numbers can be packed or not.
func (f *typelessField) accepts(wireType pdk.WireType) bool {
	return wireType == f.wireType || f.packable && wireType == pdk.WireTypeLen
}

// newTypelessField returns the functions for a field.
func newTypelessField(f *metadata.Field) typelessField {
	tags := f.Tags
	number := tags.Protobuf.FieldNum
	switch {
	case f.Kind == reflect.Map:
		{
			return newTypelessMap(newTag(number, pdk.WireTypeLen),
				newTypelessValue(f.Key, tags.MapKey), newTypelessValue(f.Index, tags.MapValue))
		}
	case (f.Kind == reflect.Slice || f.Kind == reflect.Array) && f.Index != reflect.Uint8:
		{
			item := newTypelessValue(f.Index, tags.Protobuf.WireType)
			tag := newTag(number, pdk.WireTypeLen)
			if item.wireType != pdk.WireTypeLen {
				return newTypelessPackedList(tag, item)
			}
			return newTypelessList(tag, item)
		}
	}

	val := newTypelessValue(f.Kind, tags.Protobuf.WireType)
	tag := newTag(number, val.wireType)
	return typelessField{
		wireType: val.wireType,
		encode: func(out []byte, v reflect.Value) ([]byte, error) {
			return val.encode(append(out, tag...), v)
		},
		decode: func(data []byte, _ pdk.WireType, _ any) (any, []byte, error) {
			return val.decode(data)
		},
	}
}

// newTypelessPackedList returns the functions for a list of numbers.
func newTypelessPackedList(tag []byte, item typelessValue) typelessField {
	return typelessField{
		wireType: item.wireType,
		packable: true,
		encode: func(out []byte, v reflect.Value) ([]byte, error) {
			n, err := listLength(v)
			if err != nil || n == 0 {
				return out, err
			}
			out = append(out, tag...)
			start := len(out)
			out = append(out, 0)
			for i := range n {
				if out, err = item.encode(out, concrete(v.Index(i))); err != nil {
					return nil, err
				}
			}
			return appendLength(out, start), nil
		},
		decode: func(data []byte, wireType pdk.WireType, old any) (any, []byte, error) {
			values, n := data, 1
			var err error
			if wireType == pdk.WireTypeLen {
				if values, data, err = readBytes(data); err != nil {
					return nil, nil, err
				}
				n = countPacked(item.wireType, values)
			}
			out := growList(old, n)
			for range n {
				var value any
				if value, values, err = item.decode(values); err != nil {
					return nil, nil, err
				}
				out = append(out, value)
			}
			if wireType != pdk.WireTypeLen {
				return out, values, nil
			}
			return out, data, nil
		},
	}
}

// newTypelessList returns the functions for a list whose items have a tag each.
func newTypelessList(tag []byte, item typelessValue) typelessField {
	return typelessField{
		wireType: pdk.WireTypeLen,
		encode: func(out []byte, v reflect.Value) ([]byte, error) {
			n, err := listLength(v)
			if err != nil {
				return nil, err
			}
			for i := range n {
				if out, err = item.encode(append(out, tag...), concrete(v.Index(i))); err != nil {
					return nil, err
				}
			}
			return out, nil
		},
		decode: func(data []byte, _ pdk.WireType, old any) (any, []byte, error) {
			n := pdk.CountEntries(tag, data)
			out := growList(old, n)
			for i := range n {
				if i != 0 {
					data = data[len(tag):]
				}
				value, rest, err := item.decode(data)
				if err != nil {
					return nil, nil, err
				}
				out = append(out, value)
				data = rest
			}
			return out, data, nil
		},
	}
}

// newTypelessMap returns the functions for a map.
func newTypelessMap(tag []byte, key typelessValue, val typelessValue) typelessField {
	keyTag, valueTag := newTag(1, key.wireType), newTag(2, val.wireType)
	return typelessField{
		wireType: pdk.WireTypeLen,
		encode: func(out []byte, v reflect.Value) ([]byte, error) {
			if v.Kind() != reflect.Map {
				return nil, fmt.Errorf("expected a map but got %s", v.Type())
			}
			var err error
			for iter := v.MapRange(); iter.Next(); {
				out = append(out, tag...)
				start := len(out)
				out = append(append(out, 0), keyTag...)
				if out, err = key.encode(out, concrete(iter.Key())); err != nil {
					return nil, err
				}
				if out, err = val.encode(append(out, valueTag...), concrete(iter.Value())); err != nil {
					return nil, err
				}
				out = appendLength(out, start)
			}
			return out, nil
		},
		decode: func(data []byte, _ pdk.WireType, old any) (any, []byte, error) {
			n := pdk.CountEntries(tag, data)
			out, ok := old.(map[any]any)
			if !ok {
				out = make(map[any]any, n)
			}
			for i := range n {
				if i != 0 {
					data = data[len(tag):]
				}
				entry, rest, err := readBytes(data)
				if err != nil {
					return nil, nil, err
				}
				k, v, err := decodeTypelessEntry(entry, key, val)
				if err != nil {
					return nil, nil, err
				}
				out[k] = v
				data = rest
			}
			return out, data, nil
		},
	}
}

// decodeTypelessEntry returns the key and the value of a map entry. They can be
// missing or in any order.
func decodeTypelessEntry(entry []byte, key typelessValue, val typelessValue) (any, any, error) {
	k, v := key.zero, val.zero
	for len(entry) != 0 {
		number, wireType, rest, err := readTag(entry)
		if err != nil {
			return nil, nil, err
		}
		switch {
		case number == 1 && wireType == key.wireType:
			{
				k, entry, err = key.decode(rest)
			}
		case number == 2 && wireType == val.wireType:
			{
				v, entry, err = val.decode(rest)
			}
		default:
			{
				entry, err = skipValue(rest, number, wireType)
			}
		}
		if err != nil {
			return nil, nil, err
		}
	}
	return k, v, nil
}

// newTypelessValue returns the functions for a single value of the given kind. The
// format is the wire type given by the protobuf tag. A slice stands for bytes.
func newTypelessValue(kind reflect.Kind, format pdk.WireType) typelessValue {
	switch kind {
	case reflect.Bool:
		{
			return typelessValue{
				wireType: pdk.WireTypeVarint,
				zero:     false,
				encode: func(out []byte, v reflect.Value) ([]byte, error) {
					if v.Kind() != reflect.Bool {
						return nil, unexpectedKind(kind, v)
					}
					if v.Bool() {
						return append(out, 1), nil
					}
					return append(out, 0), nil
				},
				decode: func(data []byte) (any, []byte, error) {
					bits, rest, err := readUvarint(data)
					return bits != 0, rest, err
				},
			}
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		{
			format = numberFormat(format)
			wireType := encodedType(format)
			return typelessValue{
				wireType: wireType,
				zero:     int64(0),
				encode: func(out []byte, v reflect.Value) ([]byte, error) {
					if !v.IsValid() || !v.CanInt() {
						return nil, unexpectedKind(kind, v)
					}
					return appendNumber(out, wireType, fromSigned(format, v.Int())), nil
				},
				decode: func(data []byte) (any, []byte, error) {
					bits, rest, err := readNumber(wireType, data)
					return toSigned(format, bits), rest, err
				},
			}
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		{
			wireType := encodedType(numberFormat(format))
			return typelessValue{
				wireType: wireType,
				zero:     uint64(0),
				encode: func(out []byte, v reflect.Value) ([]byte, error) {
					if !v.IsValid() || !v.CanUint() {
						return nil, unexpectedKind(kind, v)
					}
					return appendNumber(out, wireType, v.Uint()), nil
				},
				decode: func(data []byte) (any, []byte, error) {
					bits, rest, err := readNumber(wireType, data)
					return bits, rest, err
				},
			}
		}
	case reflect.Float32:
		{
			return typelessValue{
				wireType: pdk.WireTypeI32,
				zero:     float32(0),
				encode: func(out []byte, v reflect.Value) ([]byte, error) {
					if !v.IsValid() || !v.CanFloat() {
						return nil, unexpectedKind(kind, v)
					}
					return appendFloat32(out, float32(v.Float())), nil
				},
				decode: func(data []byte) (any, []byte, error) {
					f, rest, err := readFloat32(data)
					return f, rest, err
				},
			}
		}
	case reflect.Float64:
		{
			return typelessValue{
				wireType: pdk.WireTypeI64,
				zero:     float64(0),
				encode: func(out []byte, v reflect.Value) ([]byte, error) {
					if !v.IsValid() || !v.CanFloat() {
						return nil, unexpectedKind(kind, v)
					}
					return appendFloat64(out, v.Float()), nil
				},
				decode: func(data []byte) (any, []byte, error) {
					f, rest, err := readFloat64(data)
					return f, rest, err
				},
			}
		}
	case reflect.String:
		{
			return typelessValue{
				wireType: pdk.WireTypeLen,
				zero:     "",
				encode: func(out []byte, v reflect.Value) ([]byte, error) {
					if v.Kind() != reflect.String {
						return nil, unexpectedKind(kind, v)
					}
					s := v.String()
					return append(binary.AppendUvarint(out, uint64(len(s))), s...), nil
				},
				decode: func(data []byte) (any, []byte, error) {
					content, rest, err := readBytes(data)
					return string(content), rest, err
				},
			}
		}
	case reflect.Slice, reflect.Array:
		{
			return typelessValue{
				wireType: pdk.WireTypeLen,
				zero:     []byte(nil),
				encode: func(out []byte, v reflect.Value) ([]byte, error) {
					if v.Kind() != reflect.Slice || v.Type().Elem().Kind() != reflect.Uint8 {
						return nil, unexpectedKind(kind, v)
					}
					return append(binary.AppendUvarint(out, uint64(v.Len())), v.Bytes()...), nil
				},
				decode: func(data []byte) (any, []byte, error) {
					content, rest, err := readBytes(data)
					return content, rest, err
				},
			}
		}
	}

	return typelessValue{
		wireType: pdk.WireTypeLen,
		encode: func([]byte, reflect.Value) ([]byte, error) {
			return nil, fmt.Errorf("typeless coded does not support %ss", kind)
		},
		decode: func([]byte) (any, []byte, error) {
			return nil, nil, fmt.Errorf("typeless coded does not support %ss", kind)
		},
	}
}

// concrete follows the pointers and interfaces of v.
func concrete(v reflect.Value) reflect.Value {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		v = v.Elem()
	}
	return v
}

// listLength returns the length of a list, or an error if v is not a list.
func listLength(v reflect.Value) (int, error) {
	if v.Kind() != reflect.Slice && v.Kind() != reflect.Array {
		return 0, fmt.Errorf("expected a list but got %s", v.Type())
	}
	return v.Len(), nil
}

// growList returns the list old, or a new one, with room for n more items.
func growList(old any, n int) []any {
	out, ok := old.([]any)
	if !ok {
		return make([]any, 0, n)
	}
	return slices.Grow(out, n)
}

// unexpectedKind returns the error for a value of the wrong kind.
func unexpectedKind(kind reflect.Kind, v reflect.Value) error {
	if !v.IsValid() {
		return fmt.Errorf("expected %s but got nil", kind)
	}
	return fmt.Errorf("expected %s but got %s", kind, v.Type())
}
