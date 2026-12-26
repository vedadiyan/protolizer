// Package protolizer encodes and decodes protocol buffer messages without the
// official Go library.
//
// There are three codecs. The static codec uses generated code, the dynamic
// codec uses reflection on registered struct types, and the typeless codec
// works with maps.
package protolizer

import (
	"reflect"

	"github.com/vedadiyan/protolizer/codecs"
	"github.com/vedadiyan/protolizer/metadata"
)

var (
	// _static is the codec returned by StaticCodec.
	_static *codecs.Static
	// _dynamic is the codec returned by DynamicCodec.
	_dynamic *codecs.Dynamic
	// _typeless is the codec returned by TypelessCodec.
	_typeless *codecs.Typeless
)

// init creates the shared codecs. The dynamic codec knows the types that describe
// messages, so that they can be exported and imported.
func init() {
	_static = new(codecs.Static)
	_dynamic = codecs.NewDynamic()
	_typeless = codecs.NewTypeless()
	_dynamic.Register(reflect.TypeFor[metadata.Module]())
}

// StaticCodec returns the shared codec for types with generated code.
func StaticCodec() *codecs.Static {
	return _static
}

// DynamicCodec returns the shared codec for struct types. A type must be
// registered with its Register method first.
func DynamicCodec() *codecs.Dynamic {
	return _dynamic
}

// TypelessCodec returns the shared codec for maps. A type must be registered
// with its Register method first.
func TypelessCodec() *codecs.Typeless {
	return _typeless
}
