package pdk

import (
	"bytes"
	"fmt"

	aloc "github.com/vedadiyan/protolizer/memory"
)

// BytesEncode encodes bytes with their length in front.
func BytesEncode(value []byte) *bytes.Buffer {
	memory := aloc.Alloc(0)
	uvarint(uint64(len(value)), memory)
	memory.Write(value)
	return memory
}

// BytesInlineEncode appends bytes with their length in front.
func BytesInlineEncode(value []byte, dest *bytes.Buffer) {
	uvarint(uint64(len(value)), dest)
	dest.Write(value)
}

// BufferEncode encodes the content of a buffer with its length in front, and
// empties the buffer.
func BufferEncode(value *bytes.Buffer) *bytes.Buffer {
	memory := aloc.Alloc(0)
	uvarint(uint64(value.Len()), memory)
	value.WriteTo(memory)
	return memory
}

// BufferInlineEncode appends the content of value with its length in front, and
// empties value.
func BufferInlineEncode(value *bytes.Buffer, dest *bytes.Buffer) {
	uvarint(uint64(value.Len()), dest)
	value.WriteTo(dest)
}

// StringEncode encodes a string with its length in front.
func StringEncode(value string) *bytes.Buffer {
	return BytesEncode([]byte(value))
}

// StringInlineEncode appends a string with its length in front.
func StringInlineEncode(value string, buffer *bytes.Buffer) {
	uvarint(uint64(len(value)), buffer)
	buffer.WriteString(value)
}

// BytesDecode reads bytes with their length in front. The result is a part of
// the buffer and only valid until the buffer is changed or returned to the
// pool.
func BytesDecode(data *bytes.Buffer) ([]byte, error) {
	if b := data.Bytes(); len(b) != 0 && b[0] < 0x80 && int(b[0]) < len(b) {
		end := 1 + int(b[0])
		data.Next(end)
		return b[1:end:end], nil
	}
	length, err := VarintDecode(data)
	if err != nil {
		return nil, err
	}

	if length < 0 {
		return nil, fmt.Errorf("negative length")
	}

	if int64(data.Len()) < length {
		return nil, fmt.Errorf("insufficient bytes for length-prefixed data")
	}
	value := data.Next(int(length))
	return value[:len(value):len(value)], nil
}

// StringDecode reads a string with its length in front.
func StringDecode(data *bytes.Buffer) (string, error) {
	bytes, err := BytesDecode(data)
	if err != nil {
		return "", err
	}
	return string(bytes), nil
}
