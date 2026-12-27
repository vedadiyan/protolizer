// Package metadata describes message types. The descriptions are created from
// struct tags, kept in a registry, and can be encoded as messages themselves.
package metadata

import (
	"fmt"
	"maps"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/vedadiyan/protolizer/pdk"
	"github.com/vedadiyan/protolizer/util"
)

type (
	// Tags holds the content of the tags of a struct field.
	Tags struct {
		// Protobuf is the content of the protobuf tag, or nil if there is none.
		Protobuf *ProtobufInfo `protobuf:"bytes,1,opt,name=protobuf,proto3"`
		// JsonName is the whole content of the json tag, including options.
		JsonName string `protobuf:"bytes,2,opt,name=json_name,proto3"`
		// MapKey is the wire type of the keys of a map, from the protobuf_key tag.
		MapKey pdk.WireType `protobuf:"varint,3,opt,name=map_key,proto3,enum"`
		// MapValue is the wire type of the values of a map, from the protobuf_val tag.
		MapValue pdk.WireType `protobuf:"varint,4,opt,name=map_value,proto3,enum"`
	}

	// ProtobufInfo is the content of a protobuf tag.
	ProtobufInfo struct {
		// WireType is the wire type of the field.
		WireType pdk.WireType `protobuf:"varint,1,opt,name=wire_type,proto3,enum"`
		// FieldNum is the number of the field.
		FieldNum int `protobuf:"varint,2,opt,name=field_num,proto3"`
		// Label is the third part of the tag, such as "opt" or "rep".
		Label string `protobuf:"bytes,3,opt,name=label,proto3"`
		// Name is the name of the field in the message definition.
		Name string `protobuf:"bytes,4,opt,name=name,proto3"`
		// Syntax is the fifth part of the tag, such as "proto3".
		Syntax string `protobuf:"bytes,5,opt,name=syntax,proto3"`
		// OneOf is set if the tag has exactly six parts.
		OneOf bool `protobuf:"varint,6,opt,name=one_of,proto3"`
	}

	// Field describes a field of a message type.
	Field struct {
		// Name is the name of the field in Go.
		Name string `protobuf:"bytes,1,opt,name=name,proto3"`
		// Kind is the kind of the field, without a pointer in front of it.
		Kind reflect.Kind `protobuf:"varint,2,opt,name=kind,proto3,enum"`
		// Key is the kind of the keys of a map.
		Key reflect.Kind `protobuf:"varint,3,opt,name=key,proto3,enum"`
		// Index is the kind of the elements of a list, or of the values of a map,
		// without a pointer.
		Index reflect.Kind `protobuf:"varint,4,opt,name=index,proto3"`
		// KeyType is the name of the type of the keys of a map.
		KeyType string `protobuf:"bytes,5,opt,name=key_type,proto3,enum"`
		// IndexType is the name of the type of the elements of a list, or of the values
		// of a map.
		IndexType string `protobuf:"bytes,6,opt,name=index_type,proto3,enum"`
		// FieldIndex is the index of the field for reflect.Value.FieldByIndex.
		FieldIndex []int `protobuf:"varint,7,rep,packed,name=field_index,proto3"`
		// IsPointer is set if the field is a pointer.
		IsPointer bool `protobuf:"varint,8,opt,name=is_pointer,proto3"`
		// TypeName is the name of the type of the field, without pointers in front of
		// it.
		TypeName string `protobuf:"bytes,9,opt,name=type_name,proto3"`
		// ConcreteTypeName is the name of the type of the field or, for a list, of its
		// elements.
		ConcreteTypeName string `protobuf:"bytes,10,opt,name=type_name,proto3"`
		// Tags holds the content of the struct tags.
		Tags *Tags `protobuf:"bytes,11,opt,name=tags,proto3"`
		// Tag is the encoded tag that is written in front of the value.
		Tag []byte `protobuf:"bytes,12,opt,name=tag,proto3"`
		// KeyTag is the encoded tag of the keys of a map.
		KeyTag []byte `protobuf:"bytes,13,opt,name=key_tags,proto3"`
		// ValueTag is the encoded tag of the values of a map.
		ValueTag []byte `protobuf:"bytes,14,opt,name=value_tags,proto3"`
	}

	// Type describes a message type.
	Type struct {
		// Name is the name under which the type is registered.
		Name string `protobuf:"bytes,1,opt,name=name,proto3"`
		// Fields lists the fields with a protobuf tag, ordered by number.
		Fields []*Field `protobuf:"bytes,2,rep,name=fields,proto3"`
		// FieldsIndexer maps field numbers to fields.
		FieldsIndexer map[int]*Field `protobuf:"bytes,3,rep,name=fields_indexer,proto3" protobuf_key:"varint,1,opt,name=key" protobuf_val:"bytes,2,opt,name=value"`

		pointer reflect.Type
		plain   bool
		lists   []int
		others  []int
		layout  Layout
	}

	// registry holds the registered types by their name and by their Go type. Generated code
	// asks for a name for every message, so slots gives a fast answer for most of them.
	registry struct {
		names map[string]*Type
		types map[reflect.Type]*Type
		slots [slotCount]*Type
	}

	// Module is a set of message types.
	Module struct {
		// Types maps type names to types.
		Types map[string]*Type `protobuf:"bytes,1,rep,name=types,proto3" protobuf_key:"bytes,1,opt,name=key" protobuf_val:"bytes,2,opt,name=value"`
	}
)

// slotCount is the number of slots of the registry.
const slotCount = 64

var (
	// _registry holds the registered types. It is replaced as a whole, so that it
	// can be read without a lock.
	_registry atomic.Pointer[registry]
	// _mut allows one registration at a time.
	_mut sync.Mutex
)

// init registers the types of this package.
func init() {
	_registry.Store(&registry{})
	RegisterTypeFor[Tags]()
	RegisterTypeFor[ProtobufInfo]()
	RegisterTypeFor[Field]()
	RegisterTypeFor[Type]()
	RegisterTypeFor[Module]()
}

// RegisterTypeFor registers T and the struct types of its fields. It is safe for
// concurrent use, as are the other functions of this package.
func RegisterTypeFor[T any]() {
	t := reflect.TypeFor[T]()
	registerType(t, TypeName(t))
}

// RegisterTypeAs registers T under the given name, and the struct types of its
// fields under their own names.
func RegisterTypeAs[T any](name string) {
	registerType(reflect.TypeFor[T](), name)
}

// RegisterType registers t and the struct types of its fields. Types that do not
// lead to a struct are ignored.
func RegisterType(t reflect.Type) {
	registerType(t, TypeName(t))
}

// registerType registers t under name. It panics if a protobuf tag is invalid.
func registerType(t reflect.Type, name string) {
	elemType := util.GetElemenType(t)
	if elemType.Kind() != reflect.Struct {
		return
	}

	_mut.Lock()
	defer _mut.Unlock()

	current := _registry.Load()
	if _, ok := current.names[name]; ok {
		if _, ok := current.types[elemType]; ok {
			return
		}
	}
	next := &registry{names: maps.Clone(current.names), types: maps.Clone(current.types)}
	if next.names == nil {
		next.names = make(map[string]*Type)
		next.types = make(map[reflect.Type]*Type)
	}
	next.add(elemType, name)
	for name, t := range next.names {
		if i := slot(name); next.slots[i] == nil && t.Name == name {
			next.slots[i] = t
		}
	}
	_registry.Store(next)
}

// add registers a struct type and the struct types of its fields, unless they are
// already registered. If two types have the same name, the name leads to the first
// one.
func (r *registry) add(t reflect.Type, name string) {
	_, named := r.names[name]
	out, known := r.types[t]
	if named && known {
		return
	}
	if !known || !named && out.Name != name {
		out = newType(t, name)
	}
	if !known {
		r.types[t] = out
	}
	if !named {
		r.names[name] = out
	}

	for i := range t.NumField() {
		elemType := util.GetElemenType(t.Field(i).Type)
		if elemType.Kind() != reflect.Struct {
			continue
		}
		if _, ok := r.types[elemType]; !ok {
			r.add(elemType, TypeName(elemType))
		}
	}
}

// newType returns the description of a struct type.
func newType(t reflect.Type, name string) *Type {
	out := new(Type)
	out.Name = name
	out.Fields = make([]*Field, 0)
	for i := range t.NumField() {
		f := newField(t.Field(i))
		if !f.Tags.isProtobuf() {
			continue
		}
		out.Fields = append(out.Fields, f)
	}
	sort.Slice(out.Fields, func(i, j int) bool {
		return out.Fields[i].Tags.Protobuf.FieldNum < out.Fields[j].Tags.Protobuf.FieldNum
	})

	out.FieldsIndexer = make(map[int]*Field)
	for _, i := range out.Fields {
		out.FieldsIndexer[i.Tags.Protobuf.FieldNum] = i
	}
	for _, f := range out.Fields {
		out.layout.Add(f.Tags.Protobuf.FieldNum, f.form())
		i := f.FieldIndex[0]
		switch {
		case !t.Field(i).IsExported():
			{
			}
		case f.Kind == reflect.Slice && !f.IsPointer && f.Index != reflect.Uint8:
			{
				out.lists = append(out.lists, i)
			}
		default:
			{
				out.others = append(out.others, i)
			}
		}
	}
	out.pointer = reflect.PointerTo(t)
	out.plain = isPlain(t, out.Fields)
	return out
}

// isPlain returns whether t has only fields of the message, and no lists.
func isPlain(t reflect.Type, fields []*Field) bool {
	for _, f := range fields {
		if f.Kind == reflect.Slice && f.Index != reflect.Uint8 {
			return false
		}
	}
	return t.NumField() == len(fields)
}

// IsPointer returns whether pointer is the pointer to the Go type that is described. It
// is always false for a description that was not created from a Go type.
func (t *Type) IsPointer(pointer reflect.Type) bool {
	return t.pointer != nil && t.pointer == pointer
}

// MessageOf returns the description of the message in a field of this type: the one of
// the field itself, of the items of its list, or of the values of its map. It returns
// nil for other fields, and for a description that was not created from a Go type.
func (t *Type) MessageOf(f *Field) *Type {
	if t.pointer == nil {
		return nil
	}
	return CaptureType(util.GetElemenType(t.pointer.Elem().FieldByIndex(f.FieldIndex).Type))
}

// Layout finds the fields of the message in encoded data. The indexes are those of Fields. It
// is empty for a description that was not created from a Go type.
func (t *Type) Layout() *Layout {
	return &t.layout
}

// Indexes returns the indexes in the Go type of the fields that are lists, and of all
// others. Fields that are not exported are left out. Both are empty for a description that
// was not created from a Go type.
func (t *Type) Indexes() (lists []int, others []int) {
	return t.lists, t.others
}

// IsPlain returns whether the type has only fields of the message, and no lists.
// Its values can then be reset as a whole. It is always false for a description
// that was not created from a Go type.
func (t *Type) IsPlain() bool {
	return t.plain
}

// TypeName returns the name of t without pointers in front of it, including the
// name of the package.
func TypeName(t reflect.Type) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t.String()
}

// ConcreteTypeName returns the name of the type that pointers, arrays and
// slices in t lead to.
func ConcreteTypeName(t reflect.Type) string {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Array || t.Kind() == reflect.Slice {
		t = t.Elem()
	}
	return t.String()
}

// slot returns the index of a name in the slots of the registry. Names with the same slot
// are found in the map.
func slot(name string) int {
	if name == "" {
		return 0
	}
	return (len(name)*31 + int(name[len(name)-1])*7 + int(name[len(name)/2])) % slotCount
}

// CaptureTypeFor returns the description of T, or nil if it is not registered.
func CaptureTypeFor[T any]() *Type {
	return CaptureType(reflect.TypeFor[T]())
}

// CaptureType returns the description of t, or nil if it is not registered.
func CaptureType(t reflect.Type) *Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return _registry.Load().types[t]
}

// CaptureTypeByName returns the description registered under typeName, or nil
// if there is none.
func CaptureTypeByName(typeName string) *Type {
	r := _registry.Load()
	if out := r.slots[slot(typeName)]; out != nil && out.Name == typeName {
		return out
	}
	return r.names[typeName]
}

// newField returns the description of a struct field.
func newField(f reflect.StructField) *Field {
	out := new(Field)
	out.Name = f.Name
	out.Kind = f.Type.Kind()

	if f.Type.Kind() == reflect.Ptr {
		out.IsPointer = true
		out.Kind = f.Type.Elem().Kind()
	}
	out.FieldIndex = f.Index
	out.Tags = newTags(f.Tag)
	switch out.Kind {
	case reflect.Array, reflect.Slice:
		{
			elem := f.Type.Elem()
			if elem.Kind() == reflect.Pointer {
				elem = elem.Elem()
			}
			out.Index = elem.Kind()
			out.IndexType = TypeName(elem)
		}
	case reflect.Map:
		{
			elem := f.Type.Elem()
			if elem.Kind() == reflect.Pointer {
				elem = elem.Elem()
			}
			out.Key = f.Type.Key().Kind()
			out.KeyType = TypeName(f.Type.Key())
			out.Index = elem.Kind()
			out.IndexType = TypeName(elem)
		}
	}
	if out.IsPointer {
		out.TypeName = TypeName(f.Type.Elem())
		out.ConcreteTypeName = ConcreteTypeName(f.Type.Elem())
	} else {
		out.TypeName = TypeName(f.Type)
		out.ConcreteTypeName = ConcreteTypeName(f.Type)
	}

	if out.Tags.Protobuf == nil {
		return out
	}
	w := out.Tags.Protobuf.WireType
	if out.Kind == reflect.Slice || out.Kind == reflect.Array || out.Kind == reflect.Map {
		w = pdk.WireTypeLen
	}
	out.Tag = newTag(out.Tags.Protobuf.FieldNum, w)
	out.KeyTag = newTag(1, out.Tags.MapKey)
	out.ValueTag = newTag(2, out.Tags.MapValue)
	return out
}

// newTag returns an encoded tag. It panics if the field number is not allowed.
func newTag(number int, wireType pdk.WireType) []byte {
	if number < 1 || number > pdk.MaxFieldNumber {
		panic(fmt.Errorf("invalid field number: %d", number))
	}
	return pdk.AppendTag(nil, int32(number), wireType.Encoded())
}

// form returns how the field is encoded. The wire type of a list of numbers is the one of
// its items.
func (f *Field) form() Form {
	wireType := f.Tags.Protobuf.WireType.Encoded()
	if f.Kind == reflect.Slice && wireType != pdk.WireTypeLen {
		return Form{Tag: f.Tag, WireType: wireType, Packable: true}
	}
	return Form{Tag: f.Tag, WireType: pdk.TagWireType(f.Tag[0])}
}

// newTags returns the content of the tags of a struct field.
func newTags(t reflect.StructTag) *Tags {
	out := new(Tags)
	if tag, ok := t.Lookup("protobuf"); ok {
		out.Protobuf = parseProtoTag(tag)
	}
	if tag, ok := t.Lookup("protobuf_key"); ok {
		out.MapKey = parseProtoTag(tag).WireType
	}
	if tag, ok := t.Lookup("protobuf_val"); ok {
		out.MapValue = parseProtoTag(tag).WireType
	}
	out.JsonName = t.Get("json")
	return out
}

// getWireType returns the wire type for its name in a protobuf tag. Unknown
// names stand for a varint.
func getWireType(str string) pdk.WireType {
	switch str {
	case "varint":
		{
			return pdk.WireTypeVarint
		}
	case "zigzag32", "zigzag64":
		{
			return pdk.WireTypeZigzag
		}
	case "fixed64":
		{
			return pdk.WireTypeI64
		}
	case "bytes", "string":
		{
			return pdk.WireTypeLen
		}
	case "start_group":
		{
			return pdk.WireTypeSGroup
		}
	case "end_group":
		{
			return pdk.WireTypeEGroup
		}
	case "fixed32":
		{
			return pdk.WireTypeI32
		}
	}
	return 0
}

// parseProtoTag parses a protobuf tag. It returns nil if the tag has no field
// number, and panics if the number is invalid.
func parseProtoTag(tag string) *ProtobufInfo {
	tag = strings.Trim(tag, "\"")
	if strings.HasPrefix(tag, "protobuf:") {
		tag = strings.TrimPrefix(tag, "protobuf:")
		tag = strings.Trim(tag, "\"")
	}

	segments := strings.Split(tag, ",")
	l := len(segments)

	if l < 2 {
		return nil
	}

	fieldNum, err := strconv.Atoi(segments[1])
	if err != nil {
		panic(fmt.Errorf("invalid field number: %w", err))
	}

	out := new(ProtobufInfo)
	if l > 0 {
		out.WireType = getWireType(segments[0])
	}
	if l > 1 {
		out.FieldNum = fieldNum
	}
	if l > 2 {
		out.Label = segments[2]
	}
	if l > 3 {
		out.Name = strings.TrimPrefix(segments[3], "name=")
	}
	if l > 4 {
		out.Syntax = segments[4]
	}
	if len(segments) == 6 {
		out.OneOf = true
	}

	return out
}

// isProtobuf returns whether the field has a protobuf tag.
func (t *Tags) isProtobuf() bool {
	return t.Protobuf != nil
}
