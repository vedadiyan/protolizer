package codecs

import (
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
		metadata.Layout
		fields []typelessField
	}

	// typelessReference leads to the message of a field. If it is not known when the
	// field is created, it is searched by its name when it is needed.
	typelessReference struct {
		codec  *Typeless
		name   string
		target atomic.Pointer[typelessMessage]
	}

	// typelessCodec encodes and decodes a value. The codec of a list or a map also writes
	// the tags, and expects that the first one was already read. The old value is passed
	// to decode if the field occurs again. Lists, maps and messages add to it.
	typelessCodec interface {
		encoder
		decode(data []byte, wireType pdk.WireType, old any, depth int) (any, []byte, error)
	}

	// typelessField encodes and decodes a value in a map. If presence is set, a value
	// that is zero is not the same as one that is missing.
	typelessField struct {
		name     string
		presence bool
		// tag is written in front of the value. It is nil for lists and maps.
		tag   []byte
		codec typelessCodec
	}

	// typelessValue encodes and decodes a single value without its tag. The value zero
	// is used if a part of a map entry is missing, and is nil for a message.
	typelessValue struct {
		wireType pdk.WireType
		zero     any
		codec    typelessCodec
	}

	// typelessPackedList is a list of numbers, which are written one after the other
	// behind a single tag.
	typelessPackedList struct {
		tag  []byte
		item typelessValue
	}

	// typelessTaggedList is a list whose items have a tag each.
	typelessTaggedList struct {
		tag  []byte
		item typelessValue
	}

	// typelessEntries is a map. Each entry is a message with the key as field 1 and the
	// value as field 2.
	typelessEntries struct {
		tag      []byte
		keyTag   []byte
		valueTag []byte
		key      typelessValue
		val      typelessValue
	}

	// typelessBool is a bool.
	typelessBool struct{}

	// typelessSigned is a signed integer. Shift is the number of bits of 64 that it does
	// not have, and plain is set for a varint that uses all of them.
	typelessSigned struct {
		kind     reflect.Kind
		format   pdk.WireType
		wireType pdk.WireType
		lowest   int64
		largest  int64
		mask     uint64
		shift    int
		plain    bool
	}

	// typelessUnsigned is an unsigned integer.
	typelessUnsigned struct {
		kind     reflect.Kind
		wireType pdk.WireType
		largest  uint64
		limit    uint64
	}

	// typelessFloat32 is a number with single precision.
	typelessFloat32 struct{}

	// typelessFloat64 is a number with double precision.
	typelessFloat64 struct{}

	// typelessString is a text.
	typelessString struct{}

	// typelessBytes is a slice or an array of bytes.
	typelessBytes struct{ kind reflect.Kind }

	// typelessNested is a message in another message.
	typelessNested struct{ ref *typelessReference }

	// typelessUnsupported is a value of a kind that has no form in protobuf.
	typelessUnsupported reflect.Kind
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
	out, err := m.encode((*buffer)[:0], v, 0)
	return release(buffer, out, err)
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
	m := &typelessMessage{}
	types.types[t] = m
	if _, ok := types.names[t.Name]; !ok {
		types.names[t.Name] = m
	}
	for _, f := range t.Fields {
		field, form := newTypelessField(f, tl.newReference(types, t, f))
		field.name = f.Name
		field.presence = f.IsPointer
		m.Add(f.Tags.Protobuf.FieldNum, form)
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
		if out, err = f.codec.encode(append(out, f.tag...), val, depth); err != nil {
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
		i, wireType, rest, err := m.Find(data, next)
		if err != nil {
			return err
		}
		if i < 0 {
			data = rest
			continue
		}
		next = i + 1

		f := &m.fields[i]
		var value any
		if value, data, err = f.codec.decode(rest, wireType, out[f.name], depth); err != nil {
			return err
		}
		out[f.name] = value
	}
	return nil
}

// newTypelessField returns the codec for a field, and how it is encoded. The reference leads to its
// message, if it has one.
func newTypelessField(f *metadata.Field, ref *typelessReference) (typelessField, metadata.Form) {
	tags := f.Tags
	number := int32(tags.Protobuf.FieldNum)
	switch {
	case f.Kind == reflect.Map:
		{
			return newTypelessMap(pdk.AppendTag(nil, number, pdk.WireTypeLen),
				newTypelessValue(f.Key, tags.MapKey, nil), newTypelessValue(f.Index, tags.MapValue, ref))
		}
	case (f.Kind == reflect.Slice || f.Kind == reflect.Array) && f.Index != reflect.Uint8:
		{
			item := newTypelessValue(f.Index, tags.Protobuf.WireType, ref)
			tag := pdk.AppendTag(nil, number, pdk.WireTypeLen)
			if item.wireType != pdk.WireTypeLen {
				return newTypelessPackedList(tag, item)
			}
			return newTypelessList(tag, item)
		}
	}

	val := newTypelessValue(f.Kind, tags.Protobuf.WireType, ref)
	tag := pdk.AppendTag(nil, number, val.wireType)
	return typelessField{tag: tag, codec: val.codec}, metadata.Form{Tag: tag, WireType: val.wireType}
}

// newTypelessPackedList returns a list of numbers, and how it is encoded.
func newTypelessPackedList(tag []byte, item typelessValue) (typelessField, metadata.Form) {
	return typelessField{codec: &typelessPackedList{tag: tag, item: item}}, metadata.Form{Tag: tag, WireType: item.wireType, Packable: true}
}

// encode appends the tag and all items.
func (l *typelessPackedList) encode(out []byte, v reflect.Value, depth int) ([]byte, error) {
	n, err := listLength(v)
	if err != nil || n == 0 {
		return out, err
	}
	out = append(out, l.tag...)
	start := len(out)
	out = append(out, 0)
	for i := range n {
		if out, err = l.item.codec.encode(out, concrete(v.Index(i)), depth); err != nil {
			return nil, err
		}
	}
	return pdk.AppendLength(out, start), nil
}

// decode reads the items, which can also have a tag each.
func (l *typelessPackedList) decode(data []byte, wireType pdk.WireType, old any, depth int) (any, []byte, error) {
	values, n := data, 1
	var err error
	if wireType == pdk.WireTypeLen {
		if values, data, err = pdk.ReadBytes(data); err != nil {
			return nil, nil, err
		}
		n = pdk.CountPacked(l.item.wireType, values)
	}
	out := growList(old, n)
	for range n {
		var value any
		if value, values, err = l.item.codec.decode(values, l.item.wireType, nil, depth); err != nil {
			return nil, nil, err
		}
		out = append(out, value)
	}
	if wireType != pdk.WireTypeLen {
		return out, values, nil
	}
	return out, data, nil
}

// newTypelessList returns a list whose items have a tag each, and how it is encoded.
func newTypelessList(tag []byte, item typelessValue) (typelessField, metadata.Form) {
	return typelessField{codec: &typelessTaggedList{tag: tag, item: item}}, metadata.Form{Tag: tag, WireType: pdk.WireTypeLen}
}

// encode appends every item with the tag.
func (l *typelessTaggedList) encode(out []byte, v reflect.Value, depth int) ([]byte, error) {
	n, err := listLength(v)
	if err != nil {
		return nil, err
	}
	for i := range n {
		if out, err = l.item.codec.encode(append(out, l.tag...), concrete(v.Index(i)), depth); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// decode reads the items until another tag comes.
func (l *typelessTaggedList) decode(data []byte, _ pdk.WireType, old any, depth int) (any, []byte, error) {
	n := pdk.CountEntries(l.tag, data)
	out := growList(old, n)
	for i := range n {
		if i != 0 {
			data = data[len(l.tag):]
		}
		value, rest, err := l.item.codec.decode(data, l.item.wireType, nil, depth)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, value)
		data = rest
	}
	return out, data, nil
}

// newTypelessMap returns a map, and how it is encoded.
func newTypelessMap(tag []byte, key typelessValue, val typelessValue) (typelessField, metadata.Form) {
	return typelessField{codec: &typelessEntries{
		tag:      tag,
		keyTag:   pdk.AppendTag(nil, 1, key.wireType),
		valueTag: pdk.AppendTag(nil, 2, val.wireType),
		key:      key,
		val:      val,
	}}, metadata.Form{Tag: tag, WireType: pdk.WireTypeLen}
}

// encode appends every entry with the tag.
func (m *typelessEntries) encode(out []byte, v reflect.Value, depth int) ([]byte, error) {
	if v.Kind() != reflect.Map {
		return nil, fmt.Errorf("expected a map but got %s", v.Type())
	}
	var err error
	for iter := v.MapRange(); iter.Next(); {
		out = append(out, m.tag...)
		start := len(out)
		out = append(append(out, 0), m.keyTag...)
		if out, err = m.key.codec.encode(out, concrete(iter.Key()), depth); err != nil {
			return nil, err
		}
		if out, err = m.val.codec.encode(append(out, m.valueTag...), concrete(iter.Value()), depth); err != nil {
			return nil, err
		}
		out = pdk.AppendLength(out, start)
	}
	return out, nil
}

// decode reads the entries until another tag comes.
func (m *typelessEntries) decode(data []byte, _ pdk.WireType, old any, depth int) (any, []byte, error) {
	n := pdk.CountEntries(m.tag, data)
	out, ok := old.(map[any]any)
	if !ok {
		out = make(map[any]any, n)
	}
	for i := range n {
		if i != 0 {
			data = data[len(m.tag):]
		}
		entry, rest, err := pdk.ReadBytes(data)
		if err != nil {
			return nil, nil, err
		}
		k, v, err := decodeTypelessEntry(entry, m.key, m.val, depth)
		if err != nil {
			return nil, nil, err
		}
		out[k] = v
		data = rest
	}
	return out, data, nil
}

// decodeTypelessEntry returns the key and the value of a map entry. They can be
// missing or in any order.
func decodeTypelessEntry(entry []byte, key typelessValue, val typelessValue, depth int) (any, any, error) {
	k, v := key.zero, val.zero
	for len(entry) != 0 {
		number, wireType, rest, err := pdk.ReadTag(entry)
		if err != nil {
			return nil, nil, err
		}
		switch {
		case number == 1 && wireType == key.wireType:
			{
				k, entry, err = key.codec.decode(rest, wireType, nil, depth)
			}
		case number == 2 && wireType == val.wireType:
			{
				v, entry, err = val.codec.decode(rest, wireType, v, depth)
			}
		default:
			{
				entry, err = pdk.SkipValue(rest, number, wireType)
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

// newTypelessValue returns the codec for a single value of the given kind. The format is
// the wire type given by the protobuf tag. A slice stands for bytes. The reference leads
// to the message if the kind is a struct.
func newTypelessValue(kind reflect.Kind, format pdk.WireType, ref *typelessReference) typelessValue {
	switch kind {
	case reflect.Struct:
		{
			return typelessValue{wireType: pdk.WireTypeLen, codec: &typelessNested{ref: ref}}
		}
	case reflect.Bool:
		{
			return typelessValue{wireType: pdk.WireTypeVarint, zero: false, codec: &typelessBool{}}
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		{
			return newTypelessSigned(kind, numberFormat(format))
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		{
			return newTypelessUnsigned(kind, numberFormat(format).Encoded())
		}
	case reflect.Float32:
		{
			return typelessValue{wireType: pdk.WireTypeI32, zero: float32(0), codec: &typelessFloat32{}}
		}
	case reflect.Float64:
		{
			return typelessValue{wireType: pdk.WireTypeI64, zero: float64(0), codec: &typelessFloat64{}}
		}
	case reflect.String:
		{
			return typelessValue{wireType: pdk.WireTypeLen, zero: "", codec: &typelessString{}}
		}
	case reflect.Slice, reflect.Array:
		{
			return typelessValue{wireType: pdk.WireTypeLen, zero: []byte(nil), codec: &typelessBytes{kind: kind}}
		}
	}
	return typelessValue{wireType: pdk.WireTypeLen, codec: typelessUnsupported(kind)}
}

// encode appends a bool.
func (*typelessBool) encode(out []byte, v reflect.Value, _ int) ([]byte, error) {
	if v.Kind() != reflect.Bool {
		return nil, unexpectedKind(reflect.Bool, v)
	}
	return pdk.AppendBool(out, v.Bool()), nil
}

// decode reads a bool.
func (*typelessBool) decode(data []byte, _ pdk.WireType, _ any, _ int) (any, []byte, error) {
	bits, rest, err := pdk.ReadUvarint(data)
	return bits != 0, rest, err
}

// newTypelessSigned returns the codec for a signed integer.
func newTypelessSigned(kind reflect.Kind, format pdk.WireType) typelessValue {
	codec := &typelessSigned{kind: kind, format: format, wireType: format.Encoded(), mask: signedMask(format, kind), shift: unusedBits(kind)}
	codec.lowest, codec.largest = int64(math.MinInt64)>>codec.shift, int64(math.MaxInt64)>>codec.shift
	if codec.wireType == pdk.WireTypeI32 && codec.shift == 0 {
		// The Go type can be larger than the field, which can also be unsigned.
		codec.lowest, codec.largest = math.MinInt32, math.MaxUint32
	}
	codec.plain = codec.shift == 0 && format == pdk.WireTypeVarint
	return typelessValue{wireType: codec.wireType, zero: int64(0), codec: codec}
}

// encode appends a signed integer.
func (i *typelessSigned) encode(out []byte, v reflect.Value, _ int) ([]byte, error) {
	if !v.IsValid() || !v.CanInt() {
		return nil, unexpectedKind(i.kind, v)
	}
	n := v.Int()
	if n < i.lowest || n > i.largest {
		return nil, fmt.Errorf("%d does not fit in %s", n, i.kind)
	}
	return pdk.AppendNumber(out, i.wireType, pdk.FromSigned(i.format, n)), nil
}

// decode reads a signed integer.
func (i *typelessSigned) decode(data []byte, _ pdk.WireType, _ any, _ int) (any, []byte, error) {
	if i.plain {
		bits, rest, err := pdk.ReadUvarint(data)
		return int64(bits), rest, err
	}
	bits, rest, err := pdk.ReadNumber(i.wireType, data)
	return pdk.ToSigned(i.format, bits&i.mask) << i.shift >> i.shift, rest, err
}

// newTypelessUnsigned returns the codec for an unsigned integer.
func newTypelessUnsigned(kind reflect.Kind, wireType pdk.WireType) typelessValue {
	largest := uint64(math.MaxUint64) >> unusedBits(kind)
	limit := largest
	if wireType == pdk.WireTypeI32 {
		limit = min(limit, math.MaxUint32)
	}
	return typelessValue{wireType: wireType, zero: uint64(0), codec: &typelessUnsigned{kind: kind, wireType: wireType, largest: largest, limit: limit}}
}

// encode appends an unsigned integer.
func (i *typelessUnsigned) encode(out []byte, v reflect.Value, _ int) ([]byte, error) {
	if !v.IsValid() || !v.CanUint() {
		return nil, unexpectedKind(i.kind, v)
	}
	n := v.Uint()
	if n > i.limit {
		return nil, fmt.Errorf("%d does not fit in %s", n, i.kind)
	}
	return pdk.AppendNumber(out, i.wireType, n), nil
}

// decode reads an unsigned integer.
func (i *typelessUnsigned) decode(data []byte, _ pdk.WireType, _ any, _ int) (any, []byte, error) {
	bits, rest, err := pdk.ReadNumber(i.wireType, data)
	return bits & i.largest, rest, err
}

// encode appends a number.
func (*typelessFloat32) encode(out []byte, v reflect.Value, _ int) ([]byte, error) {
	if !v.IsValid() || !v.CanFloat() {
		return nil, unexpectedKind(reflect.Float32, v)
	}
	return pdk.AppendFloat32(out, float32(v.Float())), nil
}

// decode reads a number.
func (*typelessFloat32) decode(data []byte, _ pdk.WireType, _ any, _ int) (any, []byte, error) {
	f, rest, err := pdk.ReadFloat32(data)
	return f, rest, err
}

// encode appends a number.
func (*typelessFloat64) encode(out []byte, v reflect.Value, _ int) ([]byte, error) {
	if !v.IsValid() || !v.CanFloat() {
		return nil, unexpectedKind(reflect.Float64, v)
	}
	return pdk.AppendFloat64(out, v.Float()), nil
}

// decode reads a number.
func (*typelessFloat64) decode(data []byte, _ pdk.WireType, _ any, _ int) (any, []byte, error) {
	f, rest, err := pdk.ReadFloat64(data)
	return f, rest, err
}

// encode appends a text.
func (*typelessString) encode(out []byte, v reflect.Value, _ int) ([]byte, error) {
	if v.Kind() != reflect.String {
		return nil, unexpectedKind(reflect.String, v)
	}
	s := v.String()
	return pdk.AppendBytes(out, s), nil
}

// decode reads a text.
func (*typelessString) decode(data []byte, _ pdk.WireType, _ any, _ int) (any, []byte, error) {
	content, rest, err := pdk.ReadBytes(data)
	return string(content), rest, err
}

// encode appends bytes.
func (b *typelessBytes) encode(out []byte, v reflect.Value, _ int) ([]byte, error) {
	if v.Kind() != reflect.Slice || v.Type().Elem().Kind() != reflect.Uint8 {
		return nil, unexpectedKind(b.kind, v)
	}
	return pdk.AppendBytes(out, v.Bytes()), nil
}

// decode reads bytes.
func (b *typelessBytes) decode(data []byte, _ pdk.WireType, _ any, _ int) (any, []byte, error) {
	content, rest, err := pdk.ReadBytes(data)
	return content, rest, err
}

// encode appends the message with its length.
func (n *typelessNested) encode(out []byte, v reflect.Value, depth int) ([]byte, error) {
	m, err := n.ref.message()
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
	return pdk.AppendLength(out, start), nil
}

// decode reads the message, and adds it to the old one.
func (n *typelessNested) decode(data []byte, _ pdk.WireType, old any, depth int) (any, []byte, error) {
	m, err := n.ref.message()
	if err != nil {
		return nil, nil, err
	}
	content, rest, err := pdk.ReadBytes(data)
	if err != nil {
		return nil, nil, err
	}
	out, ok := old.(map[string]any)
	if !ok {
		out = make(map[string]any, min(len(m.fields), len(content)/2))
	}
	return out, rest, m.decode(content, out, depth+1)
}

// encode returns an error.
func (u typelessUnsupported) encode([]byte, reflect.Value, int) ([]byte, error) {
	return nil, fmt.Errorf("typeless codec does not support %ss", reflect.Kind(u))
}

// decode returns an error.
func (u typelessUnsupported) decode([]byte, pdk.WireType, any, int) (any, []byte, error) {
	return nil, nil, fmt.Errorf("typeless codec does not support %ss", reflect.Kind(u))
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
