package codecs

import (
	"encoding/binary"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/vedadiyan/protolizer/metadata"
	"github.com/vedadiyan/protolizer/pdk"
)

type (
	// Typeless encodes and decodes maps with the description of a type. A nested message
	// is a map too. It is safe for concurrent use.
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

	// typelessReference leads to the message of a field. If it is not known when the
	// field is created, it is searched by its name when it is needed.
	typelessReference struct {
		codec  *Typeless
		name   string
		target atomic.Pointer[typelessMessage]
	}

	// typelessField encodes and decodes a value in a map. The functions for encoding
	// also write the tag, and those for decoding expect that it was already read. The
	// old value is passed to decode if the field occurs again. If presence is set, a
	// value that is zero is not the same as one that is missing.
	typelessField struct {
		name     string
		number   int
		wireType pdk.WireType
		packable bool
		presence bool
		encode   func(out []byte, v reflect.Value, depth int) ([]byte, error)
		decode   func(data []byte, wireType pdk.WireType, old any, depth int) (any, []byte, error)
	}

	// typelessValue encodes and decodes a single value without its tag. The value zero
	// is used if a part of a map entry is missing, and is nil for a message. Only a
	// message uses the old value, to which it is added.
	typelessValue struct {
		wireType pdk.WireType
		zero     any
		encode   func(out []byte, v reflect.Value, depth int) ([]byte, error)
		decode   func(data []byte, old any, depth int) (any, []byte, error)
	}
)

// _fieldsType is the type of a message in a map.
var _fieldsType = reflect.TypeFor[map[string]any]()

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
// can also have the types returned by Unmarshal. A nested message is a map with
// string keys, and nil stands for an empty one in a list or a map. Fields that are
// missing or nil are left out, as are those that are zero, unless the field is a
// pointer in Go. An integer that does not fit in the field is an error.
func (tl *Typeless) Marshal(v map[string]any, t *metadata.Type) ([]byte, error) {
	m, ok := tl.find(t)
	if !ok {
		return nil, fmt.Errorf("type %s has not been registered", typelessName(t))
	}

	buffer := _buffers.Get().(*[]byte)
	defer _buffers.Put(buffer)
	out, err := m.encode((*buffer)[:0], v, 0)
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
// as map[any]any, and nested messages as map[string]any. Fields that are unknown to the registered type t are skipped.
// Bytes are not copied: they share the memory of data, so data must not be changed
// while the result is in use.
func (tl *Typeless) Unmarshal(data []byte, t *metadata.Type) (any, error) {
	m, ok := tl.find(t)
	if !ok {
		return nil, fmt.Errorf("type %s has not been registered", typelessName(t))
	}
	out := make(map[string]any)
	if err := m.decode(data, out, 0); err != nil {
		return nil, err
	}
	return out, nil
}

// Register prepares the codec for a type. If several types have the same name,
// they can only be used with the description that was registered.
//
// The types of nested messages are registered too if t was created from a Go type.
// Otherwise, for example after an import, they must be registered under the names in
// the fields of t, before or after it. A type that is missing is taken from the
// metadata package, or leads to an error once it is needed.
func (tl *Typeless) Register(t *metadata.Type) {
	tl.mut.Lock()
	defer tl.mut.Unlock()
	current := tl.types.Load()
	next := &typelessTypes{types: maps.Clone(current.types), names: maps.Clone(current.names)}
	next.names[t.Name] = tl.add(next, t)
	tl.types.Store(next)
}

// add returns the message for a description. If it does not exist yet, it is added
// to types together with those of its fields.
func (tl *Typeless) add(types *typelessTypes, t *metadata.Type) *typelessMessage {
	if m, ok := types.types[t]; ok {
		return m
	}
	m := &typelessMessage{numbers: make(map[int]int)}
	types.types[t] = m
	if _, ok := types.names[t.Name]; !ok {
		types.names[t.Name] = m
	}
	for _, f := range t.Fields {
		field := newTypelessField(f, tl.newReference(types, t, f))
		field.name = f.Name
		field.number = f.Tags.Protobuf.FieldNum
		field.presence = f.IsPointer
		m.numbers[field.number] = len(m.fields)
		m.fields = append(m.fields, field)
	}
	return m
}

// newReference returns the message of a field, or nil if the field has another type.
func (tl *Typeless) newReference(types *typelessTypes, t *metadata.Type, f *metadata.Field) *typelessReference {
	kind, name := f.Kind, f.TypeName
	if kind == reflect.Slice || kind == reflect.Array || kind == reflect.Map {
		kind, name = f.Index, f.IndexType
	}
	if kind != reflect.Struct {
		return nil
	}
	out := &typelessReference{codec: tl, name: name}
	if nested := t.MessageOf(f); nested != nil {
		out.target.Store(tl.add(types, nested))
	}
	return out
}

// message returns the message that the reference leads to.
func (r *typelessReference) message() (*typelessMessage, error) {
	if m := r.target.Load(); m != nil {
		return m, nil
	}
	m, ok := r.codec.types.Load().names[r.name]
	if !ok {
		t := metadata.CaptureTypeByName(r.name)
		if t == nil {
			return nil, fmt.Errorf("type %s has not been registered", r.name)
		}
		r.codec.Register(t)
		m, _ = r.codec.find(t)
	}
	r.target.Store(m)
	return m, nil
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

// encode appends the fields in the map.
func (m *typelessMessage) encode(out []byte, in map[string]any, depth int) ([]byte, error) {
	if depth > maxDepth {
		return nil, errTooDeep
	}
	for i := range m.fields {
		f := &m.fields[i]
		v, ok := in[f.name]
		if !ok || v == nil {
			continue
		}
		val := reflect.ValueOf(v)
		if val.Kind() == reflect.Pointer {
			if val = concrete(val); !val.IsValid() {
				continue
			}
		} else if isEmpty(val) && (!f.presence || isNil(val)) {
			continue
		}
		var err error
		if out, err = f.encode(out, val, depth); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// isEmpty returns whether v is zero or a list without items.
func isEmpty(v reflect.Value) bool {
	if v.Kind() == reflect.Slice {
		return v.Len() == 0
	}
	return v.IsZero()
}

// isNil returns whether v is a list or a map that does not exist.
func isNil(v reflect.Value) bool {
	return (v.Kind() == reflect.Map || v.Kind() == reflect.Slice) && v.IsNil()
}

// decode adds all fields in data to out.
func (m *typelessMessage) decode(data []byte, out map[string]any, depth int) error {
	if depth > maxDepth {
		return errTooDeep
	}
	next := 0
	for len(data) != 0 {
		number, wireType, rest, err := readTag(data)
		if err != nil {
			return err
		}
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

		f := &m.fields[i]
		var value any
		if value, data, err = f.decode(rest, wireType, out[f.name], depth); err != nil {
			return err
		}
		out[f.name] = value
	}
	return nil
}

// accepts returns whether the field can be decoded from a value with the given
// wire type. Lists of numbers can be packed or not.
func (f *typelessField) accepts(wireType pdk.WireType) bool {
	return wireType == f.wireType || f.packable && wireType == pdk.WireTypeLen
}

// newTypelessField returns the functions for a field. The reference leads to its
// message, if it has one.
func newTypelessField(f *metadata.Field, ref *typelessReference) typelessField {
	tags := f.Tags
	number := tags.Protobuf.FieldNum
	switch {
	case f.Kind == reflect.Map:
		{
			return newTypelessMap(newTag(number, pdk.WireTypeLen),
				newTypelessValue(f.Key, tags.MapKey, nil), newTypelessValue(f.Index, tags.MapValue, ref))
		}
	case (f.Kind == reflect.Slice || f.Kind == reflect.Array) && f.Index != reflect.Uint8:
		{
			item := newTypelessValue(f.Index, tags.Protobuf.WireType, ref)
			tag := newTag(number, pdk.WireTypeLen)
			if item.wireType != pdk.WireTypeLen {
				return newTypelessPackedList(tag, item)
			}
			return newTypelessList(tag, item)
		}
	}

	val := newTypelessValue(f.Kind, tags.Protobuf.WireType, ref)
	tag := newTag(number, val.wireType)
	return typelessField{
		wireType: val.wireType,
		encode: func(out []byte, v reflect.Value, depth int) ([]byte, error) {
			return val.encode(append(out, tag...), v, depth)
		},
		decode: func(data []byte, _ pdk.WireType, old any, depth int) (any, []byte, error) {
			return val.decode(data, old, depth)
		},
	}
}

// newTypelessPackedList returns the functions for a list of numbers.
func newTypelessPackedList(tag []byte, item typelessValue) typelessField {
	return typelessField{
		wireType: item.wireType,
		packable: true,
		encode: func(out []byte, v reflect.Value, depth int) ([]byte, error) {
			n, err := listLength(v)
			if err != nil || n == 0 {
				return out, err
			}
			out = append(out, tag...)
			start := len(out)
			out = append(out, 0)
			for i := range n {
				if out, err = item.encode(out, concrete(v.Index(i)), depth); err != nil {
					return nil, err
				}
			}
			return appendLength(out, start), nil
		},
		decode: func(data []byte, wireType pdk.WireType, old any, depth int) (any, []byte, error) {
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
				if value, values, err = item.decode(values, nil, depth); err != nil {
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
		encode: func(out []byte, v reflect.Value, depth int) ([]byte, error) {
			n, err := listLength(v)
			if err != nil {
				return nil, err
			}
			for i := range n {
				if out, err = item.encode(append(out, tag...), concrete(v.Index(i)), depth); err != nil {
					return nil, err
				}
			}
			return out, nil
		},
		decode: func(data []byte, _ pdk.WireType, old any, depth int) (any, []byte, error) {
			n := pdk.CountEntries(tag, data)
			out := growList(old, n)
			for i := range n {
				if i != 0 {
					data = data[len(tag):]
				}
				value, rest, err := item.decode(data, nil, depth)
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
		encode: func(out []byte, v reflect.Value, depth int) ([]byte, error) {
			if v.Kind() != reflect.Map {
				return nil, fmt.Errorf("expected a map but got %s", v.Type())
			}
			var err error
			for iter := v.MapRange(); iter.Next(); {
				out = append(out, tag...)
				start := len(out)
				out = append(append(out, 0), keyTag...)
				if out, err = key.encode(out, concrete(iter.Key()), depth); err != nil {
					return nil, err
				}
				if out, err = val.encode(append(out, valueTag...), concrete(iter.Value()), depth); err != nil {
					return nil, err
				}
				out = appendLength(out, start)
			}
			return out, nil
		},
		decode: func(data []byte, _ pdk.WireType, old any, depth int) (any, []byte, error) {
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
				k, v, err := decodeTypelessEntry(entry, key, val, depth)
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
func decodeTypelessEntry(entry []byte, key typelessValue, val typelessValue, depth int) (any, any, error) {
	k, v := key.zero, val.zero
	for len(entry) != 0 {
		number, wireType, rest, err := readTag(entry)
		if err != nil {
			return nil, nil, err
		}
		switch {
		case number == 1 && wireType == key.wireType:
			{
				k, entry, err = key.decode(rest, nil, depth)
			}
		case number == 2 && wireType == val.wireType:
			{
				v, entry, err = val.decode(rest, v, depth)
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
	if v == nil {
		v = make(map[string]any)
	}
	return k, v, nil
}

// newTypelessValue returns the functions for a single value of the given kind. The
// format is the wire type given by the protobuf tag. A slice stands for bytes. The
// reference leads to the message if the kind is a struct.
func newTypelessValue(kind reflect.Kind, format pdk.WireType, ref *typelessReference) typelessValue {
	switch kind {
	case reflect.Struct:
		{
			return newTypelessNested(ref)
		}
	case reflect.Bool:
		{
			return typelessValue{
				wireType: pdk.WireTypeVarint,
				zero:     false,
				encode: func(out []byte, v reflect.Value, _ int) ([]byte, error) {
					if v.Kind() != reflect.Bool {
						return nil, unexpectedKind(kind, v)
					}
					if v.Bool() {
						return append(out, 1), nil
					}
					return append(out, 0), nil
				},
				decode: func(data []byte, _ any, _ int) (any, []byte, error) {
					bits, rest, err := readUvarint(data)
					return bits != 0, rest, err
				},
			}
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		{
			return newTypelessSigned(kind, numberFormat(format))
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		{
			return newTypelessUnsigned(kind, encodedType(numberFormat(format)))
		}
	case reflect.Float32:
		{
			return typelessValue{
				wireType: pdk.WireTypeI32,
				zero:     float32(0),
				encode: func(out []byte, v reflect.Value, _ int) ([]byte, error) {
					if !v.IsValid() || !v.CanFloat() {
						return nil, unexpectedKind(kind, v)
					}
					return appendFloat32(out, float32(v.Float())), nil
				},
				decode: func(data []byte, _ any, _ int) (any, []byte, error) {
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
				encode: func(out []byte, v reflect.Value, _ int) ([]byte, error) {
					if !v.IsValid() || !v.CanFloat() {
						return nil, unexpectedKind(kind, v)
					}
					return appendFloat64(out, v.Float()), nil
				},
				decode: func(data []byte, _ any, _ int) (any, []byte, error) {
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
				encode: func(out []byte, v reflect.Value, _ int) ([]byte, error) {
					if v.Kind() != reflect.String {
						return nil, unexpectedKind(kind, v)
					}
					s := v.String()
					return append(binary.AppendUvarint(out, uint64(len(s))), s...), nil
				},
				decode: func(data []byte, _ any, _ int) (any, []byte, error) {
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
				encode: func(out []byte, v reflect.Value, _ int) ([]byte, error) {
					if v.Kind() != reflect.Slice || v.Type().Elem().Kind() != reflect.Uint8 {
						return nil, unexpectedKind(kind, v)
					}
					return append(binary.AppendUvarint(out, uint64(v.Len())), v.Bytes()...), nil
				},
				decode: func(data []byte, _ any, _ int) (any, []byte, error) {
					content, rest, err := readBytes(data)
					return content, rest, err
				},
			}
		}
	}

	return typelessValue{
		wireType: pdk.WireTypeLen,
		encode: func([]byte, reflect.Value, int) ([]byte, error) {
			return nil, fmt.Errorf("typeless codec does not support %ss", kind)
		},
		decode: func([]byte, any, int) (any, []byte, error) {
			return nil, nil, fmt.Errorf("typeless codec does not support %ss", kind)
		},
	}
}

// newTypelessSigned returns the functions for a signed integer.
func newTypelessSigned(kind reflect.Kind, format pdk.WireType) typelessValue {
	wireType, shift := encodedType(format), unusedBits(kind)
	lowest, largest := int64(math.MinInt64)>>shift, int64(math.MaxInt64)>>shift
	if wireType == pdk.WireTypeI32 && shift == 0 {
		// The Go type can be larger than the field, which can also be unsigned.
		lowest, largest = math.MinInt32, math.MaxUint32
	}
	out := typelessValue{
		wireType: wireType,
		zero:     int64(0),
		encode: func(out []byte, v reflect.Value, _ int) ([]byte, error) {
			if !v.IsValid() || !v.CanInt() {
				return nil, unexpectedKind(kind, v)
			}
			n := v.Int()
			if n < lowest || n > largest {
				return nil, fmt.Errorf("%d does not fit in %s", n, kind)
			}
			return appendNumber(out, wireType, fromSigned(format, n)), nil
		},
	}
	if shift == 0 && format == pdk.WireTypeVarint {
		out.decode = func(data []byte, _ any, _ int) (any, []byte, error) {
			bits, rest, err := readUvarint(data)
			return int64(bits), rest, err
		}
		return out
	}
	if shift == 0 {
		out.decode = func(data []byte, _ any, _ int) (any, []byte, error) {
			bits, rest, err := readNumber(wireType, data)
			return toSigned(format, bits), rest, err
		}
		return out
	}
	mask := signedMask(format, kind)
	out.decode = func(data []byte, _ any, _ int) (any, []byte, error) {
		bits, rest, err := readNumber(wireType, data)
		return toSigned(format, bits&mask) << shift >> shift, rest, err
	}
	return out
}

// newTypelessUnsigned returns the functions for an unsigned integer.
func newTypelessUnsigned(kind reflect.Kind, wireType pdk.WireType) typelessValue {
	largest := uint64(math.MaxUint64) >> unusedBits(kind)
	limit := largest
	if wireType == pdk.WireTypeI32 {
		limit = min(limit, math.MaxUint32)
	}
	return typelessValue{
		wireType: wireType,
		zero:     uint64(0),
		encode: func(out []byte, v reflect.Value, _ int) ([]byte, error) {
			if !v.IsValid() || !v.CanUint() {
				return nil, unexpectedKind(kind, v)
			}
			n := v.Uint()
			if n > limit {
				return nil, fmt.Errorf("%d does not fit in %s", n, kind)
			}
			return appendNumber(out, wireType, n), nil
		},
		decode: func(data []byte, _ any, _ int) (any, []byte, error) {
			bits, rest, err := readNumber(wireType, data)
			return bits & largest, rest, err
		},
	}
}

// newTypelessNested returns the functions for a message in another message.
func newTypelessNested(ref *typelessReference) typelessValue {
	return typelessValue{
		wireType: pdk.WireTypeLen,
		encode: func(out []byte, v reflect.Value, depth int) ([]byte, error) {
			m, err := ref.message()
			if err != nil {
				return nil, err
			}
			fields, err := toFields(v)
			if err != nil {
				return nil, err
			}
			start := len(out)
			if out, err = m.encode(append(out, 0), fields, depth+1); err != nil {
				return nil, err
			}
			return appendLength(out, start), nil
		},
		decode: func(data []byte, old any, depth int) (any, []byte, error) {
			m, err := ref.message()
			if err != nil {
				return nil, nil, err
			}
			content, rest, err := readBytes(data)
			if err != nil {
				return nil, nil, err
			}
			out, ok := old.(map[string]any)
			if !ok {
				out = make(map[string]any, min(len(m.fields), len(content)/2))
			}
			return out, rest, m.decode(content, out, depth+1)
		},
	}
}

// toFields returns the fields of a nested message.
func toFields(v reflect.Value) (map[string]any, error) {
	if !v.IsValid() {
		return nil, nil
	}
	if fields, ok := v.Interface().(map[string]any); ok {
		return fields, nil
	}
	if v.Kind() != reflect.Map || !v.CanConvert(_fieldsType) {
		return nil, fmt.Errorf("expected %s for a message but got %s", _fieldsType, v.Type())
	}
	return v.Convert(_fieldsType).Interface().(map[string]any), nil
}

// unusedBits returns how many bits of 64 a number of the given kind does not have.
func unusedBits(kind reflect.Kind) int {
	switch kind {
	case reflect.Int8, reflect.Uint8:
		{
			return 56
		}
	case reflect.Int16, reflect.Uint16:
		{
			return 48
		}
	case reflect.Int32, reflect.Uint32:
		{
			return 32
		}
	}
	return 0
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
