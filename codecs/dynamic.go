package codecs

import (
	"fmt"
	"maps"
	"math"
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
		metadata.Layout
		fields []field
	}

	// field encodes and decodes a field of a struct type. The functions for encoding
	// also write the tag, and those for decoding expect that it was already read.
	field struct {
		index  int
		encode func(out []byte, v reflect.Value, depth int) ([]byte, error)
		decode func(data []byte, wireType pdk.WireType, v reflect.Value, reset bool, depth int) ([]byte, error)
	}

	// value encodes and decodes a single value without its tag. The functions for decoding
	// have the same form as the ones of a field, so that a field can use them directly. If reset is set, the
	// target holds an old value that must be replaced completely.
	value struct {
		wireType pdk.WireType
		// merges is set if decoding adds to the old value instead of replacing it.
		merges bool
		encode func(out []byte, v reflect.Value, depth int) ([]byte, error)
		decode func(data []byte, wireType pdk.WireType, v reflect.Value, reset bool, depth int) ([]byte, error)
	}
)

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
	return release(buffer, out, err)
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
	m := &message{}
	types[t] = m

	for _, f := range metadata.CaptureType(t).Fields {
		structField := t.FieldByIndex(f.FieldIndex)
		if !structField.IsExported() {
			continue
		}
		out, form := newField(types, structField.Type, f)
		out.index = f.FieldIndex[0]
		m.Add(f.Tags.Protobuf.FieldNum, form)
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
		i, wireType, rest, err := m.Find(data, next)
		if err != nil {
			return err
		}
		if i < 0 {
			data = rest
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

// newField returns the functions for a field of type t, and how it is encoded.
func newField(types map[reflect.Type]*message, t reflect.Type, f *metadata.Field) (field, metadata.Form) {
	tags := f.Tags
	number := int32(tags.Protobuf.FieldNum)
	switch {
	case t.Kind() == reflect.Map:
		{
			return newMap(pdk.AppendTag(nil, number, pdk.WireTypeLen), t,
				newValue(types, t.Key(), tags.MapKey), newValue(types, t.Elem(), tags.MapValue))
		}
	case (t.Kind() == reflect.Slice || t.Kind() == reflect.Array) && t.Elem().Kind() != reflect.Uint8:
		{
			item := newValue(types, t.Elem(), tags.Protobuf.WireType)
			tag := pdk.AppendTag(nil, number, pdk.WireTypeLen)
			if item.wireType != pdk.WireTypeLen {
				return newPackedList(tag, item)
			}
			return newList(tag, item)
		}
	}

	val := newValue(types, t, tags.Protobuf.WireType)
	tag := pdk.AppendTag(nil, number, val.wireType)
	return field{
		encode: func(out []byte, v reflect.Value, depth int) ([]byte, error) {
			return val.encode(append(out, tag...), v, depth)
		},
		decode: val.decode,
	}, metadata.Form{Tag: tag, WireType: val.wireType}
}

// newPackedList returns the functions for a list of numbers, which are written one
// after the other behind a single tag, and how it is encoded.
func newPackedList(tag []byte, item value) (field, metadata.Form) {
	return field{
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
			return pdk.AppendLength(out, start), nil
		},
		decode: func(data []byte, wireType pdk.WireType, v reflect.Value, reset bool, depth int) ([]byte, error) {
			values, n := data, 1
			var err error
			if wireType == pdk.WireTypeLen {
				if values, data, err = pdk.ReadBytes(data); err != nil {
					return nil, err
				}
				n = pdk.CountPacked(item.wireType, values)
			}
			start, err := prepareList(v, n, reset, item.merges)
			if err != nil {
				return nil, err
			}
			for i := range n {
				if values, err = item.decode(values, item.wireType, v.Index(start+i), false, depth); err != nil {
					dropItems(v, start+i)
					return nil, err
				}
			}
			if wireType != pdk.WireTypeLen {
				return values, nil
			}
			return data, nil
		},
	}, metadata.Form{Tag: tag, WireType: item.wireType, Packable: true}
}

// newList returns the functions for a list whose items have a tag each, and how it is encoded.
func newList(tag []byte, item value) (field, metadata.Form) {
	return field{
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
			start, err := prepareList(v, n, reset, item.merges)
			if err != nil {
				return nil, err
			}
			for i := range n {
				if i != 0 {
					data = data[len(tag):]
				}
				if data, err = item.decode(data, item.wireType, v.Index(start+i), false, depth); err != nil {
					dropItems(v, start+i)
					return nil, err
				}
			}
			return data, nil
		},
	}, metadata.Form{Tag: tag, WireType: pdk.WireTypeLen}
}

// prepareList makes room for n more items and returns the index of the first one.
// An array is always filled from the start. If clear is set, the items are zero.
func prepareList(v reflect.Value, n int, reset bool, clear bool) (int, error) {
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
	extend(v, n, clear)
	return start, nil
}

// dropItems removes the items from n on. They have not been decoded, so they can hold
// values that were in use before.
func dropItems(v reflect.Value, n int) {
	if v.Kind() == reflect.Slice {
		v.SetLen(n)
	}
}

// newMap returns the functions for a map, and how it is encoded. Each entry is a message with the key as
// field 1 and the value as field 2.
func newMap(tag []byte, t reflect.Type, key value, val value) (field, metadata.Form) {
	keyTag, valueTag := pdk.AppendTag(nil, 1, key.wireType), pdk.AppendTag(nil, 2, val.wireType)
	keyType, valueType := t.Key(), t.Elem()

	return field{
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
				out = pdk.AppendLength(out, start)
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
				entry, rest, err := pdk.ReadBytes(data)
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
	}, metadata.Form{Tag: tag, WireType: pdk.WireTypeLen}
}

// decodeEntry reads the key and the value of a map entry. They can be missing or
// in any order.
func decodeEntry(entry []byte, key value, val value, k reflect.Value, e reflect.Value, depth int) error {
	hasValue := false
	for len(entry) != 0 {
		number, wireType, rest, err := pdk.ReadTag(entry)
		if err != nil {
			return err
		}
		switch {
		case number == 1 && wireType == key.wireType:
			{
				entry, err = key.decode(rest, wireType, k, false, depth)
			}
		case number == 2 && wireType == val.wireType:
			{
				entry, err = val.decode(rest, wireType, e, false, depth)
				hasValue = true
			}
		default:
			{
				entry, err = pdk.SkipValue(rest, number, wireType)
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
					return pdk.AppendBool(out, v.Bool()), nil
				},
				decode: func(data []byte, _ pdk.WireType, v reflect.Value, _ bool, _ int) ([]byte, error) {
					bits, rest, err := pdk.ReadUvarint(data)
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
			wireType := format.Encoded()
			mask := signedMask(format, t.Kind())
			return value{
				wireType: wireType,
				encode: func(out []byte, v reflect.Value, _ int) ([]byte, error) {
					return pdk.AppendNumber(out, wireType, pdk.FromSigned(format, v.Int())), nil
				},
				decode: func(data []byte, _ pdk.WireType, v reflect.Value, _ bool, _ int) ([]byte, error) {
					bits, rest, err := pdk.ReadNumber(wireType, data)
					if err != nil {
						return nil, err
					}
					v.SetInt(pdk.ToSigned(format, bits&mask))
					return rest, nil
				},
			}
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		{
			wireType := numberFormat(format).Encoded()
			return value{
				wireType: wireType,
				encode: func(out []byte, v reflect.Value, _ int) ([]byte, error) {
					return pdk.AppendNumber(out, wireType, v.Uint()), nil
				},
				decode: func(data []byte, _ pdk.WireType, v reflect.Value, _ bool, _ int) ([]byte, error) {
					bits, rest, err := pdk.ReadNumber(wireType, data)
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
					return pdk.AppendFloat32(out, float32(v.Float())), nil
				},
				decode: func(data []byte, _ pdk.WireType, v reflect.Value, _ bool, _ int) ([]byte, error) {
					f, rest, err := pdk.ReadFloat32(data)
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
					return pdk.AppendFloat64(out, v.Float()), nil
				},
				decode: func(data []byte, _ pdk.WireType, v reflect.Value, _ bool, _ int) ([]byte, error) {
					f, rest, err := pdk.ReadFloat64(data)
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
					return pdk.AppendBytes(out, s), nil
				},
				decode: func(data []byte, _ pdk.WireType, v reflect.Value, _ bool, _ int) ([]byte, error) {
					content, rest, err := pdk.ReadBytes(data)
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
		decode: func([]byte, pdk.WireType, reflect.Value, bool, int) ([]byte, error) {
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
			out = pdk.AppendUvarint(out, uint64(n))
			if v.Kind() == reflect.Slice {
				return append(out, v.Bytes()...), nil
			}
			for i := range n {
				out = append(out, byte(v.Index(i).Uint()))
			}
			return out, nil
		},
		decode: func(data []byte, _ pdk.WireType, v reflect.Value, _ bool, _ int) ([]byte, error) {
			content, rest, err := pdk.ReadBytes(data)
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
		merges:   true,
		encode: func(out []byte, v reflect.Value, depth int) ([]byte, error) {
			if v.IsNil() {
				return elem.encode(out, zero, depth)
			}
			return elem.encode(out, v.Elem(), depth)
		},
		decode: func(data []byte, wireType pdk.WireType, v reflect.Value, reset bool, depth int) ([]byte, error) {
			if v.IsNil() {
				v.Set(reflect.New(t.Elem()))
				reset = false
			}
			return elem.decode(data, wireType, v.Elem(), reset, depth)
		},
	}
}

// newNested returns the functions for a message in another message.
func newNested(m *message) value {
	return value{
		wireType: pdk.WireTypeLen,
		merges:   true,
		encode: func(out []byte, v reflect.Value, depth int) ([]byte, error) {
			start := len(out)
			out, err := m.encode(append(out, 0), v, depth+1)
			if err != nil {
				return nil, err
			}
			return pdk.AppendLength(out, start), nil
		},
		decode: func(data []byte, _ pdk.WireType, v reflect.Value, reset bool, depth int) ([]byte, error) {
			content, rest, err := pdk.ReadBytes(data)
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

// signedMask returns the bits that are used of a number of the given kind. Zigzag
// numbers must be cut to their size before they are converted.
func signedMask(wireType pdk.WireType, kind reflect.Kind) uint64 {
	if wireType == pdk.WireTypeZigzag && kind == reflect.Int32 {
		return math.MaxUint32
	}
	return math.MaxUint64
}
