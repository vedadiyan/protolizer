// Package pdk contains the functions for encoding and decoding single values.
//
// Functions whose names start with Append add an encoded value to the end of a slice.
// Those that start with Read take a value from the front of a slice, and return the
// remaining data. There is one function for each operation, and all codecs and
// generated code use it.
package pdk

// WireType determines how a value is encoded.
type WireType uint8

const (
	// WireTypeVarint is used for integers of variable length, booleans and enums.
	WireTypeVarint WireType = 0
	// WireTypeI64 is used for values with 8 bytes.
	WireTypeI64 WireType = 1
	// WireTypeLen is used for values with their length in front: strings, bytes,
	// messages, and packed lists.
	WireTypeLen WireType = 2
	// WireTypeSGroup marks the start of a group, which is deprecated in protocol
	// buffers.
	WireTypeSGroup WireType = 3
	// WireTypeEGroup marks the end of a group, which is deprecated in protocol
	// buffers.
	WireTypeEGroup WireType = 4
	// WireTypeI32 is used for values with 4 bytes.
	WireTypeI32 WireType = 5

	// WireTypeZigzag marks a varint in the zigzag encoding, which the types sint32
	// and sint64 use. It is only used in descriptions: the encoded wire type is
	// WireTypeVarint.
	WireTypeZigzag WireType = 8
)

// Encoded returns the wire type that is used in tags. Zigzag numbers are encoded as
// varints.
func (w WireType) Encoded() WireType {
	if w == WireTypeZigzag {
		return WireTypeVarint
	}
	return w
}
