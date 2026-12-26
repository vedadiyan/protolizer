package protolizer

import (
	"fmt"
	"reflect"

	"github.com/vedadiyan/protolizer/metadata"
	"github.com/vedadiyan/protolizer/util"
)

// ExportType encodes the description of T, which ImportType can read. It panics
// if T is not registered in the metadata package.
func ExportType[T any]() ([]byte, error) {
	t := metadata.CaptureTypeFor[T]()
	if t == nil {
		panic(fmt.Errorf("type %s has not been registered", metadata.TypeName(reflect.TypeFor[T]())))
	}
	return DynamicCodec().Marshal(t)
}

// ImportType decodes a description created by ExportType. It does not register
// the type.
func ImportType(bytes []byte) (*metadata.Type, error) {
	t := new(metadata.Type)
	if err := DynamicCodec().Unmarshal(bytes, t); err != nil {
		return nil, err
	}
	return t, nil
}

// exportTypes adds the descriptions of a struct type and the struct types of its
// fields to a module.
func exportTypes(module *metadata.Module, t reflect.Type) error {
	name := metadata.TypeName(t)
	if _, ok := module.Types[name]; ok {
		return nil
	}
	typ := metadata.CaptureType(t)
	if typ == nil {
		return fmt.Errorf("type %s has not been registered", name)
	}
	module.Types[name] = typ

	for i := range t.NumField() {
		fieldType := util.GetElemenType(t.Field(i).Type)
		if fieldType.Kind() != reflect.Struct {
			continue
		}
		if err := exportTypes(module, fieldType); err != nil {
			return err
		}
	}
	return nil
}

// ExportModule encodes the descriptions of T and the struct types of its fields,
// which ImportModule can read. T must be a struct that is registered in the
// metadata package. If several types have the same name, only one is included.
func ExportModule[T any]() ([]byte, error) {
	t := reflect.TypeFor[T]()
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("type %s is not a struct", t)
	}
	module := &metadata.Module{Types: make(map[string]*metadata.Type)}
	if err := exportTypes(module, t); err != nil {
		return nil, err
	}
	return DynamicCodec().Marshal(module)
}

// ImportModule decodes descriptions created by ExportModule. It does not register
// the types.
func ImportModule(bytes []byte) (*metadata.Module, error) {
	module := new(metadata.Module)
	err := DynamicCodec().Unmarshal(bytes, module)
	if err != nil {
		return nil, err
	}
	return module, nil
}
