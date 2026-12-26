package pdk

import (
	"bytes"
	"fmt"
	"io"
)

// TagEncode encodes a tag, which consists of a field number and a wire type. It
// returns an error if one of them is invalid.
func TagEncode(fieldNumber int32, wireType WireType) (*bytes.Buffer, error) {
	if fieldNumber < 1 {
		return nil, fmt.Errorf("field number must be positive")
	}
	if wireType > 5 {
		return nil, fmt.Errorf("invalid wire type")
	}

	tag := (int64(fieldNumber) << 3) | int64(wireType)
	return UvarintEncode(uint64(tag)), nil
}

// TagInlineEncode appends a tag. It returns an error if the field number or the
// wire type is invalid.
func TagInlineEncode(fieldNumber int32, wireType WireType, buffer *bytes.Buffer) error {
	if fieldNumber < 1 {
		return fmt.Errorf("field number must be positive")
	}
	if wireType > 5 {
		return fmt.Errorf("invalid wire type")
	}

	tag := (int64(fieldNumber) << 3) | int64(wireType)
	UvarintInlineEncode(uint64(tag), buffer)
	return nil
}

// TagDecode reads a tag and returns its field number and wire type.
func TagDecode(data *bytes.Buffer) (int32, WireType, error) {
	tag, err := UvarintDecode(data)
	if err != nil {
		return 0, 0, err
	}

	fieldNumber := int32(tag >> 3)
	wireType := WireType(tag & 0x7)

	if fieldNumber < 1 {
		return 0, 0, fmt.Errorf("invalid field number")
	}

	return fieldNumber, wireType, nil
}

// TagPeek returns the field number and wire type of the next tag without
// reading it. The returned function removes the tag from the buffer. The error
// is io.EOF if the buffer is empty.
func TagPeek(data *bytes.Buffer) (int32, WireType, func(), error) {
	if data.Len() == 0 {
		return 0, 0, nil, io.EOF
	}
	l, tag, err := UvarintPeek(data)
	if err != nil {
		return 0, 0, nil, err
	}

	fieldNumber := int32(tag >> 3)
	wireType := WireType(tag & 0x7)

	if fieldNumber < 1 {
		return 0, 0, nil, fmt.Errorf("invalid field number")
	}

	return fieldNumber, wireType, func() { data.Next(l) }, nil
}
