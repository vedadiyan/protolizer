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

	// encoder appends a value.
	encoder interface {
		encode(out []byte, v reflect.Value, depth int) ([]byte, error)
	}

	// decoder reads a value to v and returns the rest of the data. If reset is set, v
	// holds an old value that must be replaced completely.
	decoder interface {
		decode(data []byte, wireType pdk.WireType, v reflect.Value, reset bool, depth int) ([]byte, error)
	}

	// valueCodec encodes and decodes a single value without its tag.
	valueCodec interface {
		encoder
		decoder
	}

	// field encodes and decodes a field of a struct type. The encoder also writes the
	// tag, and the decoder expects that it was already read.
	field struct {
		index   int
		encoder encoder
		decoder decoder
	}

	// value encodes and decodes a single value without its tag. Its decoder has the
	// same form as the one of a field, so that a field can use it directly.
	value struct {
		wireType pdk.WireType
		// merges is set if decoding adds to the old value instead of replacing it.
		merges bool
		codec  valueCodec
	}

	// tagged writes a tag in front of a value.
	tagged struct {
		tag  []byte
		item encoder
	}

	// packedList is a list of numbers, which are written one after the other behind a
	// single tag.
	packedList struct {
		tag  []byte
		item value
	}

	// taggedList is a list whose items have a tag each.
	taggedList struct {
		tag  []byte
		item value
	}

	// entries is a map. Each entry is a message with the key as field 1 and the value as
	// field 2.
	entries struct {
		tag       []byte
		keyTag    []byte
		valueTag  []byte
		typ       reflect.Type
		keyType   reflect.Type
		valueType reflect.Type
		key       value
		val       value
	}

	// boolValue is a bool.
	boolValue struct{}

	// signedValue is a signed integer.
	signedValue struct {
		format   pdk.WireType
		wireType pdk.WireType
		mask     uint64
	}

	// unsignedValue is an unsigned integer.
	unsignedValue struct{ wireType pdk.WireType }

	// float32Value is a number with single precision.
	float32Value struct{}

	// float64Value is a number with double precision.
	float64Value struct{}

	// stringValue is a text.
	stringValue struct{}

	// bytesValue is a slice or an array of bytes.
	bytesValue struct{ typ reflect.Type }

	// pointerValue is a pointer. A nil pointer is encoded like the zero value of its
	// type.
	pointerValue struct {
		elem valueCodec
		typ  reflect.Type
		zero reflect.Value
	}

	// nestedValue is a message in another message.
	nestedValue struct{ message *message }

	// unsupportedValue is a value of a type that has no form in protobuf.
	unsupportedValue struct{ typ reflect.Type }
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
		if out, err = f.encoder.encode(out, fieldValue, depth); err != nil {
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
		if data, err = f.decoder.decode(rest, wireType, v.Field(f.index), reset && first, depth); err != nil {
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

// newField returns the codec for a field of type t, and how it is encoded.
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
	return field{encoder: &tagged{tag: tag, item: val.codec}, decoder: val.codec}, metadata.Form{Tag: tag, WireType: val.wireType}
}

// newPackedList returns a list of numbers, and how it is encoded.
func newPackedList(tag []byte, item value) (field, metadata.Form) {
	codec := &packedList{tag: tag, item: item}
	return field{encoder: codec, decoder: codec}, metadata.Form{Tag: tag, WireType: item.wireType, Packable: true}
}

// newList returns a list whose items have a tag each, and how it is encoded.
func newList(tag []byte, item value) (field, metadata.Form) {
	codec := &taggedList{tag: tag, item: item}
	return field{encoder: codec, decoder: codec}, metadata.Form{Tag: tag, WireType: pdk.WireTypeLen}
}

// encode appends the tag and the value.
func (t *tagged) encode(out []byte, v reflect.Value, depth int) ([]byte, error) {
	return t.item.encode(append(out, t.tag...), v, depth)
}

// encode appends the tag and all items.
func (l *packedList) encode(out []byte, v reflect.Value, depth int) ([]byte, error) {
	n := v.Len()
	if n == 0 {
		return out, nil
	}
	out = append(out, l.tag...)
	start := len(out)
	out = append(out, 0)
	var err error
	for i := range n {
		if out, err = l.item.codec.encode(out, v.Index(i), depth); err != nil {
			return nil, err
		}
	}
	return pdk.AppendLength(out, start), nil
}

// decode reads the items, which can also have a tag each.
func (l *packedList) decode(data []byte, wireType pdk.WireType, v reflect.Value, reset bool, depth int) ([]byte, error) {
	values, n := data, 1
	var err error
	if wireType == pdk.WireTypeLen {
		if values, data, err = pdk.ReadBytes(data); err != nil {
			return nil, err
		}
		n = pdk.CountPacked(l.item.wireType, values)
	}
	start, err := prepareList(v, n, reset, l.item.merges)
	if err != nil {
		return nil, err
	}
	for i := range n {
		if values, err = l.item.codec.decode(values, l.item.wireType, v.Index(start+i), false, depth); err != nil {
			dropItems(v, start+i)
			return nil, err
		}
	}
	if wireType != pdk.WireTypeLen {
		return values, nil
	}
	return data, nil
}

// encode appends every item with the tag.
func (l *taggedList) encode(out []byte, v reflect.Value, depth int) ([]byte, error) {
	var err error
	for i := range v.Len() {
		if out, err = l.item.codec.encode(append(out, l.tag...), v.Index(i), depth); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// decode reads the items until another tag comes.
func (l *taggedList) decode(data []byte, _ pdk.WireType, v reflect.Value, reset bool, depth int) ([]byte, error) {
	n := pdk.CountEntries(l.tag, data)
	start, err := prepareList(v, n, reset, l.item.merges)
	if err != nil {
		return nil, err
	}
	for i := range n {
		if i != 0 {
			data = data[len(l.tag):]
		}
		if data, err = l.item.codec.decode(data, l.item.wireType, v.Index(start+i), false, depth); err != nil {
			dropItems(v, start+i)
			return nil, err
		}
	}
	return data, nil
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

// newMap returns a map, and how it is encoded.
func newMap(tag []byte, t reflect.Type, key value, val value) (field, metadata.Form) {
	codec := &entries{
		tag:       tag,
		keyTag:    pdk.AppendTag(nil, 1, key.wireType),
		valueTag:  pdk.AppendTag(nil, 2, val.wireType),
		typ:       t,
		keyType:   t.Key(),
		valueType: t.Elem(),
		key:       key,
		val:       val,
	}
	return field{encoder: codec, decoder: codec}, metadata.Form{Tag: tag, WireType: pdk.WireTypeLen}
}

// encode appends every entry with the tag.
func (m *entries) encode(out []byte, v reflect.Value, depth int) ([]byte, error) {
	if v.Len() == 0 {
		return out, nil
	}
	var err error
	k, e := reflect.New(m.keyType).Elem(), reflect.New(m.valueType).Elem()
	for iter := v.MapRange(); iter.Next(); {
		k.SetIterKey(iter)
		e.SetIterValue(iter)
		out = append(out, m.tag...)
		start := len(out)
		out = append(append(out, 0), m.keyTag...)
		if out, err = m.key.codec.encode(out, k, depth); err != nil {
			return nil, err
		}
		if out, err = m.val.codec.encode(append(out, m.valueTag...), e, depth); err != nil {
			return nil, err
		}
		out = pdk.AppendLength(out, start)
	}
	return out, nil
}

// decode reads the entries until another tag comes.
func (m *entries) decode(data []byte, _ pdk.WireType, v reflect.Value, reset bool, depth int) ([]byte, error) {
	n := pdk.CountEntries(m.tag, data)
	if reset || v.IsNil() {
		v.Set(reflect.MakeMapWithSize(m.typ, n))
	}
	k, e := reflect.New(m.keyType).Elem(), reflect.New(m.valueType).Elem()
	for i := range n {
		if i != 0 {
			data = data[len(m.tag):]
			k.SetZero()
			e.SetZero()
		}
		entry, rest, err := pdk.ReadBytes(data)
		if err != nil {
			return nil, err
		}
		if err := decodeEntry(entry, m.key, m.val, k, e, depth); err != nil {
			return nil, err
		}
		v.SetMapIndex(k, e)
		data = rest
	}
	return data, nil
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
				entry, err = key.codec.decode(rest, wireType, k, false, depth)
			}
		case number == 2 && wireType == val.wireType:
			{
				entry, err = val.codec.decode(rest, wireType, e, false, depth)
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

// newValue returns the codec for a single value of type t. The format is the wire type
// given by the protobuf tag.
func newValue(types map[reflect.Type]*message, t reflect.Type, format pdk.WireType) value {
	switch t.Kind() {
	case reflect.Pointer:
		{
			elem := newValue(types, t.Elem(), format)
			return value{wireType: elem.wireType, merges: true, codec: &pointerValue{elem: elem.codec, typ: t, zero: reflect.Zero(t.Elem())}}
		}
	case reflect.Struct:
		{
			return value{wireType: pdk.WireTypeLen, merges: true, codec: &nestedValue{message: addMessage(types, t)}}
		}
	case reflect.Bool:
		{
			return value{wireType: pdk.WireTypeVarint, codec: &boolValue{}}
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		{
			format = numberFormat(format)
			wireType := format.Encoded()
			return value{wireType: wireType, codec: &signedValue{format: format, wireType: wireType, mask: signedMask(format, t.Kind())}}
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		{
			wireType := numberFormat(format).Encoded()
			return value{wireType: wireType, codec: &unsignedValue{wireType: wireType}}
		}
	case reflect.Float32:
		{
			return value{wireType: pdk.WireTypeI32, codec: &float32Value{}}
		}
	case reflect.Float64:
		{
			return value{wireType: pdk.WireTypeI64, codec: &float64Value{}}
		}
	case reflect.String:
		{
			return value{wireType: pdk.WireTypeLen, codec: &stringValue{}}
		}
	case reflect.Slice, reflect.Array:
		{
			if t.Elem().Kind() == reflect.Uint8 {
				return value{wireType: pdk.WireTypeLen, codec: &bytesValue{typ: t}}
			}
		}
	}
	return value{wireType: pdk.WireTypeLen, codec: &unsupportedValue{typ: t}}
}

// encode appends a bool.
func (*boolValue) encode(out []byte, v reflect.Value, _ int) ([]byte, error) {
	return pdk.AppendBool(out, v.Bool()), nil
}

// decode reads a bool.
func (*boolValue) decode(data []byte, _ pdk.WireType, v reflect.Value, _ bool, _ int) ([]byte, error) {
	bits, rest, err := pdk.ReadUvarint(data)
	if err != nil {
		return nil, err
	}
	v.SetBool(bits != 0)
	return rest, nil
}

// encode appends a signed integer.
func (n *signedValue) encode(out []byte, v reflect.Value, _ int) ([]byte, error) {
	return pdk.AppendNumber(out, n.wireType, pdk.FromSigned(n.format, v.Int())), nil
}

// decode reads a signed integer.
func (n *signedValue) decode(data []byte, _ pdk.WireType, v reflect.Value, _ bool, _ int) ([]byte, error) {
	bits, rest, err := pdk.ReadNumber(n.wireType, data)
	if err != nil {
		return nil, err
	}
	v.SetInt(pdk.ToSigned(n.format, bits&n.mask))
	return rest, nil
}

// encode appends an unsigned integer.
func (n *unsignedValue) encode(out []byte, v reflect.Value, _ int) ([]byte, error) {
	return pdk.AppendNumber(out, n.wireType, v.Uint()), nil
}

// decode reads an unsigned integer.
func (n *unsignedValue) decode(data []byte, _ pdk.WireType, v reflect.Value, _ bool, _ int) ([]byte, error) {
	bits, rest, err := pdk.ReadNumber(n.wireType, data)
	if err != nil {
		return nil, err
	}
	v.SetUint(bits)
	return rest, nil
}

// encode appends a number.
func (*float32Value) encode(out []byte, v reflect.Value, _ int) ([]byte, error) {
	return pdk.AppendFloat32(out, float32(v.Float())), nil
}

// decode reads a number.
func (*float32Value) decode(data []byte, _ pdk.WireType, v reflect.Value, _ bool, _ int) ([]byte, error) {
	f, rest, err := pdk.ReadFloat32(data)
	if err != nil {
		return nil, err
	}
	v.SetFloat(float64(f))
	return rest, nil
}

// encode appends a number.
func (*float64Value) encode(out []byte, v reflect.Value, _ int) ([]byte, error) {
	return pdk.AppendFloat64(out, v.Float()), nil
}

// decode reads a number.
func (*float64Value) decode(data []byte, _ pdk.WireType, v reflect.Value, _ bool, _ int) ([]byte, error) {
	f, rest, err := pdk.ReadFloat64(data)
	if err != nil {
		return nil, err
	}
	v.SetFloat(f)
	return rest, nil
}

// encode appends a text.
func (*stringValue) encode(out []byte, v reflect.Value, _ int) ([]byte, error) {
	s := v.String()
	return pdk.AppendBytes(out, s), nil
}

// decode reads a text.
func (*stringValue) decode(data []byte, _ pdk.WireType, v reflect.Value, _ bool, _ int) ([]byte, error) {
	content, rest, err := pdk.ReadBytes(data)
	if err != nil {
		return nil, err
	}
	v.SetString(string(content))
	return rest, nil
}

// encode appends the bytes.
func (b *bytesValue) encode(out []byte, v reflect.Value, _ int) ([]byte, error) {
	n := v.Len()
	out = pdk.AppendUvarint(out, uint64(n))
	if v.Kind() == reflect.Slice {
		return append(out, v.Bytes()...), nil
	}
	for i := range n {
		out = append(out, byte(v.Index(i).Uint()))
	}
	return out, nil
}

// decode reads the bytes.
func (b *bytesValue) decode(data []byte, _ pdk.WireType, v reflect.Value, _ bool, _ int) ([]byte, error) {
	content, rest, err := pdk.ReadBytes(data)
	if err != nil {
		return nil, err
	}
	if v.Kind() == reflect.Slice {
		v.SetBytes(content)
		return rest, nil
	}
	if len(content) > v.Len() {
		return nil, fmt.Errorf("%d bytes do not fit in %s", len(content), b.typ)
	}
	v.SetZero()
	reflect.Copy(v, reflect.ValueOf(content))
	return rest, nil
}

// encode appends the value that v points to.
func (p *pointerValue) encode(out []byte, v reflect.Value, depth int) ([]byte, error) {
	if v.IsNil() {
		return p.elem.encode(out, p.zero, depth)
	}
	return p.elem.encode(out, v.Elem(), depth)
}

// decode reads the value that v points to. It creates the value if there is none.
func (p *pointerValue) decode(data []byte, wireType pdk.WireType, v reflect.Value, reset bool, depth int) ([]byte, error) {
	if v.IsNil() {
		v.Set(reflect.New(p.typ.Elem()))
		reset = false
	}
	return p.elem.decode(data, wireType, v.Elem(), reset, depth)
}

// encode appends the message with its length.
func (n *nestedValue) encode(out []byte, v reflect.Value, depth int) ([]byte, error) {
	start := len(out)
	out, err := n.message.encode(append(out, 0), v, depth+1)
	if err != nil {
		return nil, err
	}
	return pdk.AppendLength(out, start), nil
}

// decode reads the message.
func (n *nestedValue) decode(data []byte, _ pdk.WireType, v reflect.Value, reset bool, depth int) ([]byte, error) {
	content, rest, err := pdk.ReadBytes(data)
	if err != nil {
		return nil, err
	}
	return rest, n.message.decode(content, v, reset, depth+1)
}

// encode returns an error.
func (u *unsupportedValue) encode([]byte, reflect.Value, int) ([]byte, error) {
	return nil, fmt.Errorf("type %s is not supported", u.typ)
}

// decode returns an error.
func (u *unsupportedValue) decode([]byte, pdk.WireType, reflect.Value, bool, int) ([]byte, error) {
	return nil, fmt.Errorf("type %s is not supported", u.typ)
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
