package pdk

import (
	"bytes"
	"encoding/binary"
	"fmt"

	aloc "github.com/vedadiyan/protolizer/memory"
)

// VarintEncode encodes a signed integer as a varint. Negative numbers need 10
// bytes.
func VarintEncode(value int64) *bytes.Buffer {
	return UvarintEncode(uint64(value))
}

// UvarintEncode encodes an unsigned integer as a varint.
func UvarintEncode(value uint64) *bytes.Buffer {
	memory := aloc.Alloc(0)
	uvarint(value, memory)
	return memory
}

// UvarintInlineEncode appends an unsigned integer as a varint.
func UvarintInlineEncode(value uint64, buffer *bytes.Buffer) {
	uvarint(value, buffer)
}

// uvarint appends value with 7 bits in each byte, starting with the lowest.
func uvarint(value uint64, buffer *bytes.Buffer) {
	if value < 0x80 {
		buffer.WriteByte(byte(value))
		return
	}
	buffer.Write(binary.AppendUvarint(buffer.AvailableBuffer(), value))
}

// VarintDecode reads a varint as a signed integer.
func VarintDecode(data *bytes.Buffer) (int64, error) {
	value, err := UvarintDecode(data)
	return int64(value), err
}

// UvarintDecode reads a varint as an unsigned integer.
func UvarintDecode(data *bytes.Buffer) (uint64, error) {
	b := data.Bytes()
	if len(b) != 0 && b[0] < 0x80 {
		data.Next(1)
		return uint64(b[0]), nil
	}
	n, value, err := UvarintPeek(data)
	if err != nil {
		return 0, err
	}
	data.Next(n)
	return value, nil
}

// UvarintPeek returns the length and the value of the next varint without
// reading it.
func UvarintPeek(data *bytes.Buffer) (int, uint64, error) {
	var result uint64
	var shift uint
	bytes := data.Bytes()

	l := 0

	for i := range bytes {
		b := bytes[i]
		if shift == 63 && b > 1 {
			return 0, 0, fmt.Errorf("varint overflows uint64")
		}
		result |= uint64(b&0x7f) << shift
		l++
		if b&0x80 == 0 {
			return l, result, nil
		}

		shift += 7
	}
	return 0, 0, fmt.Errorf("truncated varint")
}
