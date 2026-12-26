package codecs

import (
	"encoding/binary"
	"fmt"
	"maps"
	"reflect"
	"sync"
	"sync/atomic"

	"github.com/vedadiyan/protolizer/metadata"
	"github.com/vedadiyan/protolizer/pdk"
	"github.com/vedadiyan/protolizer/util"
)

type (
	// Dynamic encodes and decodes struct types with reflection. It is safe for
	// concurrent use.
	Dynamic struct {
		types atomic.Pointer[map[reflect.Type]*message]
		mut   sync.Mutex
	}

	// message encodes and decodes a struct type.
	message struct {
		fields  []field
		numbers map[int]int
	}

	// field encodes and decodes a field of a struct type. The functions for encoding
	// also write the tag, and those for decoding expect that it was already read.
	field struct {
		index    int
		number   int
		wireType pdk.WireType
		packable bool
		encode   func(out []byte, v reflect.Value, depth int) ([]byte, error)
		decode   func(data []byte, wireType pdk.WireType, v reflect.Value, reset bool, depth int) ([]byte, error)
	}

	// value encodes and decodes a single value without its tag. If reset is set, the
	// target holds an old value that must be replaced completely.
	value struct {
		wireType pdk.WireType
		encode   func(out []byte, v reflect.Value, depth int) ([]byte, error)
		decode   func(data []byte, v reflect.Value, reset bool, depth int) ([]byte, error)
	}
)

// _buffers holds buffers for encoding.
var _buffers = sync.Pool{
	New: func() any {
		return new([]byte)
	},
}

// maxPooledSize is the capacity up to which a buffer is kept for later messages.
const maxPooledSize = 1 << 20

// NewDynamic returns a Dynamic without registered types.
func NewDynamic() *Dynamic {
	out := new(Dynamic)
	out.types.Store(&map[reflect.Type]*message{})
	return out
}

// Marshal encodes v, which must be a registered struct or a pointer to one.
// Fields with zero values are left out. A nil pointer is encoded like an empty
// message.
func (d *Dynamic) Marshal(v any) ([]byte, error) {
	val := reflect.ValueOf(v)
	if !val.IsValid() {
		return nil, fmt.Errorf("value is nil")
	}
	typ := val.Type()
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	m, ok := (*d.types.Load())[typ]
	if !ok {
		return nil, fmt.Errorf("type %T has not been registered", v)
	}
	for val.Kind() == reflect.Pointer {
		if val.IsNil() {
			return []byte{}, nil
		}
		val = val.Elem()
	}

	buffer := _buffers.Get().(*[]byte)
	out, err := m.encode((*buffer)[:0], val, 0)
	if err != nil {
		_buffers.Put(buffer)
		return nil, err
	}
	res := make([]byte, len(out))
	copy(res, out)
	if cap(out) <= maxPooledSize {
		*buffer = out
	}
	_buffers.Put(buffer)
	return res, nil
}

// Unmarshal decodes data to v, which must be a pointer to a registered struct.
//
// The previous content of the fields is replaced, but the memory of lists and
// pointers in v is used again where possible. Fields that are unknown to the type
// are skipped. Fields of type bytes are not copied: they share the memory of data,
// so data must not be changed while v is in use.
func (d *Dynamic) Unmarshal(data []byte, v any) error {
	val := reflect.ValueOf(v)
	if val.Kind() != reflect.Pointer || val.IsNil() {
		return fmt.Errorf("value is not mutable")
	}
	val = util.Value(val)
	m, ok := (*d.types.Load())[val.Type()]
	if !ok {
		return fmt.Errorf("type %T has not been registered", v)
	}
	return m.decode(data, val, true, 0)
}

// Register prepares the codec for a struct type and the struct types of its
// fields. Other types are ignored. It panics if a protobuf tag is invalid.
func (d *Dynamic) Register(t reflect.Type) {
	elemType := util.GetElemenType(t)
	if elemType.Kind() != reflect.Struct {
		return
	}
	metadata.RegisterType(elemType)

	d.mut.Lock()
	defer d.mut.Unlock()

	current := *d.types.Load()
	if _, ok := current[elemType]; ok {
		return
	}
	next := maps.Clone(current)
	addMessage(next, elemType)
	d.types.Store(&next)
}

// addMessage returns the message for a struct type. If it does not exist yet, it
// is added to types together with those of its fields.
func addMessage(types map[reflect.Type]*message, t reflect.Type) *message {
	if m, ok := types[t]; ok {
		return m
	}
	m := &message{numbers: make(map[int]int)}
	types[t] = m

	for _, f := range metadata.CaptureType(t).Fields {
		structField := t.FieldByIndex(f.FieldIndex)
		if !structField.IsExported() {
			continue
		}
		out := newField(types, structField.Type, f)
		out.index = f.FieldIndex[0]
		out.number = f.Tags.Protobuf.FieldNum
		m.numbers[out.number] = len(m.fields)
		m.fields = append(m.fields, out)
	}

	for i := range t.NumField() {
		elemType := util.GetElemenType(t.Field(i).Type)
		if elemType.Kind() == reflect.Struct {
			addMessage(types, elemType)
		}
	}
	return m
}

// encode appends the fields of v.
func (m *message) encode(out []byte, v reflect.Value, depth int) ([]byte, error) {
	if depth > maxDepth {
		return nil, errTooDeep
	}
	var err error
	for i := range m.fields {
		f := &m.fields[i]
		fieldValue := v.Field(f.index)
		if fieldValue.IsZero() {
			continue
		}
		if out, err = f.encode(out, fieldValue, depth); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// decode reads all fields in data to v. If reset is set, v can hold an old value,
// and fields that are not in data are set to zero.
func (m *message) decode(data []byte, v reflect.Value, reset bool, depth int) error {
	if depth > maxDepth {
		return errTooDeep
	}

	var bits [2]uint64
	seen := bits[:]
	if len(m.fields) > len(bits)*64 {
		seen = make([]uint64, (len(m.fields)+63)/64)
	}

	next := 0
	for len(data) != 0 {
		number, wireType, rest, err := readTag(data)
		if err != nil {
			return err
		}

		// Fields are usually in order, so the search can start with the next one.
		i, ok := next, true
		if i >= len(m.fields) || m.fields[i].number != number {
			i, ok = m.numbers[number]
		}
		if !ok || !m.fields[i].accepts(wireType) {
			if data, err = skipValue(rest, number, wireType); err != nil {
				return err
			}
			continue
		}
		next = i + 1

		first := seen[i/64]&(1<<(i%64)) == 0
		seen[i/64] |= 1 << (i % 64)
		f := &m.fields[i]
		if data, err = f.decode(rest, wireType, v.Field(f.index), reset && first, depth); err != nil {
			return err
		}
	}

	if reset {
		for i := range m.fields {
			if seen[i/64]&(1<<(i%64)) == 0 {
				v.Field(m.fields[i].index).SetZero()
			}
		}
	}
	return nil
}

// accepts returns whether the field can be decoded from a value with the given
// wire type. Lists of numbers can be packed or not.
func (f *field) accepts(wireType pdk.WireType) bool {
	return wireType == f.wireType || f.packable && wireType == pdk.WireTypeLen
}

// newField returns the functions for a field of type t.
func newField(types map[reflect.Type]*message, t reflect.Type, f *metadata.Field) field {
	tags := f.Tags
	switch {
	case t.Kind() == reflect.Map:
		{
			return newMap(newTag(tags.Protobuf.FieldNum, pdk.WireTypeLen), t,
				newValue(types, t.Key(), tags.MapKey), newValue(types, t.Elem(), tags.MapValue))
		}
	case (t.Kind() == reflect.Slice || t.Kind() == reflect.Array) && t.Elem().Kind() != reflect.Uint8:
		{
			item := newValue(types, t.Elem(), tags.Protobuf.WireType)
			tag := newTag(tags.Protobuf.FieldNum, pdk.WireTypeLen)
			if item.wireType != pdk.WireTypeLen {
				return newPackedList(tag, item)
			}
			return newList(tag, item)
		}
	}

	val := newValue(types, t, tags.Protobuf.WireType)
	tag := newTag(tags.Protobuf.FieldNum, val.wireType)
	return field{
		wireType: val.wireType,
		encode: func(out []byte, v reflect.Value, depth int) ([]byte, error) {
			return val.encode(append(out, tag...), v, depth)
		},
		decode: func(data []byte, _ pdk.WireType, v reflect.Value, reset bool, depth int) ([]byte, error) {
			return val.decode(data, v, reset, depth)
		},
	}
}

// newPackedList returns the functions for a list of numbers, which are written one
// after the other behind a single tag.
func newPackedList(tag []byte, item value) field {
	return field{
		wireType: item.wireType,
		packable: true,
		encode: func(out []byte, v reflect.Value, depth int) ([]byte, error) {
			n := v.Len()
			if n == 0 {
				return out, nil
			}
			out = append(out, tag...)
			start := len(out)
			out = append(out, 0)
			var err error
			for i := range n {
				if out, err = item.encode(out, v.Index(i), depth); err != nil {
					return nil, err
				}
			}
			return appendLength(out, start), nil
		},
		decode: func(data []byte, wireType pdk.WireType, v reflect.Value, reset bool, depth int) ([]byte, error) {
			values, n := data, 1
			var err error
			if wireType == pdk.WireTypeLen {
				if values, data, err = readBytes(data); err != nil {
					return nil, err
				}
				n = countPacked(item.wireType, values)
			}
			start, err := prepareList(v, n, reset)
			if err != nil {
				return nil, err
			}
			for i := range n {
				if values, err = item.decode(values, v.Index(start+i), false, depth); err != nil {
					return nil, err
				}
			}
			if wireType != pdk.WireTypeLen {
				return values, nil
			}
			return data, nil
		},
	}
}

// newList returns the functions for a list whose items have a tag each.
func newList(tag []byte, item value) field {
	return field{
		wireType: pdk.WireTypeLen,
		encode: func(out []byte, v reflect.Value, depth int) ([]byte, error) {
			var err error
			for i := range v.Len() {
				if out, err = item.encode(append(out, tag...), v.Index(i), depth); err != nil {
					return nil, err
				}
			}
			return out, nil
		},
		decode: func(data []byte, _ pdk.WireType, v reflect.Value, reset bool, depth int) ([]byte, error) {
			n := pdk.CountEntries(tag, data)
			start, err := prepareList(v, n, reset)
			if err != nil {
				return nil, err
			}
			for i := range n {
				if i != 0 {
					data = data[len(tag):]
				}
				if data, err = item.decode(data, v.Index(start+i), false, depth); err != nil {
					return nil, err
				}
			}
			return data, nil
		},
	}
}

// prepareList makes room for n more items and returns the index of the first one.
// An array is always filled from the start.
func prepareList(v reflect.Value, n int, reset bool) (int, error) {
	if v.Kind() == reflect.Array {
		if n > v.Len() {
			return 0, fmt.Errorf("%d items do not fit in %s", n, v.Type())
		}
		v.SetZero()
		return 0, nil
	}
	if reset {
		v.SetLen(0)
	}
	start := v.Len()
	extend(v, n)
	return start, nil
}

// newMap returns the functions for a map. Each entry is a message with the key as
// field 1 and the value as field 2.
func newMap(tag []byte, t reflect.Type, key value, val value) field {
	keyTag, valueTag := newTag(1, key.wireType), newTag(2, val.wireType)
	keyType, valueType := t.Key(), t.Elem()

	return field{
		wireType: pdk.WireTypeLen,
		encode: func(out []byte, v reflect.Value, depth int) ([]byte, error) {
			if v.Len() == 0 {
				return out, nil
			}
			var err error
			k, e := reflect.New(keyType).Elem(), reflect.New(valueType).Elem()
			for iter := v.MapRange(); iter.Next(); {
				k.SetIterKey(iter)
				e.SetIterValue(iter)
				out = append(out, tag...)
				start := len(out)
				out = append(append(out, 0), keyTag...)
				if out, err = key.encode(out, k, depth); err != nil {
					return nil, err
				}
				if out, err = val.encode(append(out, valueTag...), e, depth); err != nil {
					return nil, err
				}
				out = appendLength(out, start)
			}
			return out, nil
		},
		decode: func(data []byte, _ pdk.WireType, v reflect.Value, reset bool, depth int) ([]byte, error) {
			n := pdk.CountEntries(tag, data)
			if reset || v.IsNil() {
				v.Set(reflect.MakeMapWithSize(t, n))
			}
			k, e := reflect.New(keyType).Elem(), reflect.New(valueType).Elem()
			for i := range n {
				if i != 0 {
					data = data[len(tag):]
					k.SetZero()
					e.SetZero()
				}
				entry, rest, err := readBytes(data)
				if err != nil {
					return nil, err
				}
				if err := decodeEntry(entry, key, val, k, e, depth); err != nil {
					return nil, err
				}
				v.SetMapIndex(k, e)
				data = rest
			}
			return data, nil
		},
	}
}

// decodeEntry reads the key and the value of a map entry. They can be missing or
// in any order.
func decodeEntry(entry []byte, key value, val value, k reflect.Value, e reflect.Value, depth int) error {
	hasValue := false
	for len(entry) != 0 {
		number, wireType, rest, err := readTag(entry)
		if err != nil {
			return err
		}
		switch {
		case number == 1 && wireType == key.wireType:
			{
				entry, err = key.decode(rest, k, false, depth)
			}
		case number == 2 && wireType == val.wireType:
			{
				entry, err = val.decode(rest, e, false, depth)
				hasValue = true
			}
		default:
			{
				entry, err = skipValue(rest, number, wireType)
			}
		}
		if err != nil {
			return err
		}
	}
	if !hasValue && e.Kind() == reflect.Pointer {
		util.Value(e)
	}
	return nil
}

// newValue returns the functions for a single value of type t. The format is the
// wire type given by the protobuf tag.
func newValue(types map[reflect.Type]*message, t reflect.Type, format pdk.WireType) value {
	switch t.Kind() {
	case reflect.Pointer:
		{
			return newPointer(t, newValue(types, t.Elem(), format))
		}
	case reflect.Struct:
		{
			return newNested(addMessage(types, t))
		}
	case reflect.Bool:
		{
			return value{
				wireType: pdk.WireTypeVarint,
				encode: func(out []byte, v reflect.Value, _ int) ([]byte, error) {
					if v.Bool() {
						return append(out, 1), nil
					}
					return append(out, 0), nil
				},
				decode: func(data []byte, v reflect.Value, _ bool, _ int) ([]byte, error) {
					bits, rest, err := readUvarint(data)
					if err != nil {
						return nil, err
					}
					v.SetBool(bits != 0)
					return rest, nil
				},
			}
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		{
			format = numberFormat(format)
			wireType := encodedType(format)
			mask := signedMask(format, t.Kind())
			return value{
				wireType: wireType,
				encode: func(out []byte, v reflect.Value, _ int) ([]byte, error) {
					return appendNumber(out, wireType, fromSigned(format, v.Int())), nil
				},
				decode: func(data []byte, v reflect.Value, _ bool, _ int) ([]byte, error) {
					bits, rest, err := readNumber(wireType, data)
					if err != nil {
						return nil, err
					}
					v.SetInt(toSigned(format, bits&mask))
					return rest, nil
				},
			}
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		{
			wireType := encodedType(numberFormat(format))
			return value{
				wireType: wireType,
				encode: func(out []byte, v reflect.Value, _ int) ([]byte, error) {
					return appendNumber(out, wireType, v.Uint()), nil
				},
				decode: func(data []byte, v reflect.Value, _ bool, _ int) ([]byte, error) {
					bits, rest, err := readNumber(wireType, data)
					if err != nil {
						return nil, err
					}
					v.SetUint(bits)
					return rest, nil
				},
			}
		}
	case reflect.Float32:
		{
			return value{
				wireType: pdk.WireTypeI32,
				encode: func(out []byte, v reflect.Value, _ int) ([]byte, error) {
					return appendFloat32(out, float32(v.Float())), nil
				},
				decode: func(data []byte, v reflect.Value, _ bool, _ int) ([]byte, error) {
					f, rest, err := readFloat32(data)
					if err != nil {
						return nil, err
					}
					v.SetFloat(float64(f))
					return rest, nil
				},
			}
		}
	case reflect.Float64:
		{
			return value{
				wireType: pdk.WireTypeI64,
				encode: func(out []byte, v reflect.Value, _ int) ([]byte, error) {
					return appendFloat64(out, v.Float()), nil
				},
				decode: func(data []byte, v reflect.Value, _ bool, _ int) ([]byte, error) {
					f, rest, err := readFloat64(data)
					if err != nil {
						return nil, err
					}
					v.SetFloat(f)
					return rest, nil
				},
			}
		}
	case reflect.String:
		{
			return value{
				wireType: pdk.WireTypeLen,
				encode: func(out []byte, v reflect.Value, _ int) ([]byte, error) {
					s := v.String()
					return append(binary.AppendUvarint(out, uint64(len(s))), s...), nil
				},
				decode: func(data []byte, v reflect.Value, _ bool, _ int) ([]byte, error) {
					content, rest, err := readBytes(data)
					if err != nil {
						return nil, err
					}
					v.SetString(string(content))
					return rest, nil
				},
			}
		}
	case reflect.Slice, reflect.Array:
		{
			if t.Elem().Kind() == reflect.Uint8 {
				return newBytes(t)
			}
		}
	}

	return value{
		wireType: pdk.WireTypeLen,
		encode: func([]byte, reflect.Value, int) ([]byte, error) {
			return nil, fmt.Errorf("type %s is not supported", t)
		},
		decode: func([]byte, reflect.Value, bool, int) ([]byte, error) {
			return nil, fmt.Errorf("type %s is not supported", t)
		},
	}
}

// newBytes returns the functions for a slice or an array of bytes.
func newBytes(t reflect.Type) value {
	return value{
		wireType: pdk.WireTypeLen,
		encode: func(out []byte, v reflect.Value, _ int) ([]byte, error) {
			n := v.Len()
			out = binary.AppendUvarint(out, uint64(n))
			if v.Kind() == reflect.Slice {
				return append(out, v.Bytes()...), nil
			}
			for i := range n {
				out = append(out, byte(v.Index(i).Uint()))
			}
			return out, nil
		},
		decode: func(data []byte, v reflect.Value, _ bool, _ int) ([]byte, error) {
			content, rest, err := readBytes(data)
			if err != nil {
				return nil, err
			}
			if v.Kind() == reflect.Slice {
				v.SetBytes(content)
				return rest, nil
			}
			if len(content) > v.Len() {
				return nil, fmt.Errorf("%d bytes do not fit in %s", len(content), t)
			}
			v.SetZero()
			reflect.Copy(v, reflect.ValueOf(content))
			return rest, nil
		},
	}
}

// newPointer returns the functions for a pointer. A nil pointer is encoded like
// the zero value of its type.
func newPointer(t reflect.Type, elem value) value {
	zero := reflect.Zero(t.Elem())
	return value{
		wireType: elem.wireType,
		encode: func(out []byte, v reflect.Value, depth int) ([]byte, error) {
			if v.IsNil() {
				return elem.encode(out, zero, depth)
			}
			return elem.encode(out, v.Elem(), depth)
		},
		decode: func(data []byte, v reflect.Value, reset bool, depth int) ([]byte, error) {
			if v.IsNil() {
				v.Set(reflect.New(t.Elem()))
				reset = false
			}
			return elem.decode(data, v.Elem(), reset, depth)
		},
	}
}

// newNested returns the functions for a message in another message.
func newNested(m *message) value {
	return value{
		wireType: pdk.WireTypeLen,
		encode: func(out []byte, v reflect.Value, depth int) ([]byte, error) {
			start := len(out)
			out, err := m.encode(append(out, 0), v, depth+1)
			if err != nil {
				return nil, err
			}
			return appendLength(out, start), nil
		},
		decode: func(data []byte, v reflect.Value, reset bool, depth int) ([]byte, error) {
			content, rest, err := readBytes(data)
			if err != nil {
				return nil, err
			}
			return rest, m.decode(content, v, reset, depth+1)
		},
	}
}

// numberFormat returns the wire type for an integer. A tag that does not name one
// stands for a varint.
func numberFormat(format pdk.WireType) pdk.WireType {
	switch format {
	case pdk.WireTypeI32, pdk.WireTypeI64, pdk.WireTypeZigzag:
		{
			return format
		}
	}
	return pdk.WireTypeVarint
}

// newTag returns an encoded tag.
func newTag(number int, wireType pdk.WireType) []byte {
	return binary.AppendUvarint(nil, uint64(number)<<3|uint64(wireType))
}
