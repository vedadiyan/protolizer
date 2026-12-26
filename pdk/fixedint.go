package pdk

import (
	"bytes"
	"encoding/binary"
	"fmt"

	aloc "github.com/vedadiyan/protolizer/memory"
)

// Fixed32Encode encodes an integer with 4 bytes.
func Fixed32Encode(value int32) *bytes.Buffer {
	memory := aloc.Alloc(4)
	buf := memory.AvailableBuffer()[:4]
	binary.LittleEndian.PutUint32(buf, uint32(value))
	memory.Write(buf)
	return memory
}

// Fixed32InlineEncode appends an integer with 4 bytes.
func Fixed32InlineEncode(value int32, buffer *bytes.Buffer) {
	buffer.Grow(4)
	buf := buffer.AvailableBuffer()[:4]
	binary.LittleEndian.PutUint32(buf, uint32(value))
	buffer.Write(buf)
}

// Fixed64Encode encodes an integer with 8 bytes.
func Fixed64Encode(value int64) *bytes.Buffer {
	memory := aloc.Alloc(8)
	buf := memory.AvailableBuffer()[:8]
	binary.LittleEndian.PutUint64(buf, uint64(value))
	memory.Write(buf)
	return memory
}

// Fixed64InlineEncode appends an integer with 8 bytes.
func Fixed64InlineEncode(value int64, buffer *bytes.Buffer) {
	buffer.Grow(8)
	buf := buffer.AvailableBuffer()[:8]
	binary.LittleEndian.PutUint64(buf, uint64(value))
	buffer.Write(buf)
}

// Fixed32Decode reads an integer with 4 bytes.
func Fixed32Decode(data *bytes.Buffer) (int32, error) {
	if data.Len() < 4 {
		return 0, fmt.Errorf("insufficient bytes for fixed32")
	}
	value := binary.LittleEndian.Uint32(data.Next(4))
	return int32(value), nil
}

// Fixed64Decode reads an integer with 8 bytes.
func Fixed64Decode(data *bytes.Buffer) (int64, error) {
	if data.Len() < 8 {
		return 0, fmt.Errorf("insufficient bytes for fixed64")
	}
	value := binary.LittleEndian.Uint64(data.Next(8))
	return int64(value), nil
}
