package pdk

import (
	"bytes"
)

// SignedNumberInlineEncoder appends a signed integer in the form given by its
// wire type. Negative numbers need 10 bytes as a varint; use WireTypeZigzag for
// fields that are often negative.
func SignedNumberInlineEncoder(v int64, w WireType, buffer *bytes.Buffer) {
	switch w {
	case WireTypeI32:
		{
			Fixed32InlineEncode(int32(v), buffer)
		}
	case WireTypeI64:
		{
			Fixed64InlineEncode(v, buffer)
		}
	case WireTypeZigzag:
		{
			ZigzagInlineEncode(v, buffer)
		}
	default:
		{
			UvarintInlineEncode(uint64(v), buffer)
		}
	}
}

// UnsignedNumberDecoder reads an unsigned integer in the form given by its wire
// type.
func UnsignedNumberDecoder(w WireType, bytes *bytes.Buffer) (uint64, error) {
	switch w {
	case WireTypeI32:
		value, err := Fixed32Decode(bytes)
		if err != nil {
			return 0, err
		}
		return uint64(uint32(value)), nil

	case WireTypeI64:
		value, err := Fixed64Decode(bytes)
		if err != nil {
			return 0, err
		}
		return uint64(value), nil

	default:
		return UvarintDecode(bytes)
	}
}

// SignedNumberDecoder reads a signed integer in the form given by its wire type.
func SignedNumberDecoder(w WireType, bytes *bytes.Buffer) (int64, error) {
	switch w {
	case WireTypeI32:
		{
			value, err := Fixed32Decode(bytes)
			if err != nil {
				return 0, err
			}
			return int64(value), nil
		}
	case WireTypeI64:
		{
			return Fixed64Decode(bytes)
		}
	case WireTypeZigzag:
		{
			return ZigzagDecode(bytes)
		}
	default:
		{
			return VarintDecode(bytes)
		}
	}
}

// UnsignedNumberInlineEncoder appends an unsigned integer in the form given by
// its wire type.
func UnsignedNumberInlineEncoder(v uint64, w WireType, buffer *bytes.Buffer) {
	switch w {
	case WireTypeI32:
		{
			Fixed32InlineEncode(int32(v), buffer)
		}
	case WireTypeI64:
		{
			Fixed64InlineEncode(int64(v), buffer)
		}
	default:
		{
			UvarintInlineEncode(v, buffer)
		}
	}
}
