package pdk

import (
	"encoding/binary"
	"errors"
)

var (
	// errFixed32 is returned if there are less than 4 bytes.
	errFixed32 = errors.New("insufficient bytes for fixed32")
	// errFixed64 is returned if there are less than 8 bytes.
	errFixed64 = errors.New("insufficient bytes for fixed64")
)

// ReadFixed32 reads an integer with 4 bytes. It returns its value and the remaining
// data.
func ReadFixed32(data []byte) (uint32, []byte, error) {
	if len(data) < 4 {
		return 0, data, errFixed32
	}
	return binary.LittleEndian.Uint32(data), data[4:], nil
}

// ReadFixed64 reads an integer with 8 bytes. It returns its value and the remaining
// data.
func ReadFixed64(data []byte) (uint64, []byte, error) {
	if len(data) < 8 {
		return 0, data, errFixed64
	}
	return binary.LittleEndian.Uint64(data), data[8:], nil
}

// AppendFixed32 appends an integer with 4 bytes.
func AppendFixed32(out []byte, value uint32) []byte {
	return binary.LittleEndian.AppendUint32(out, value)
}

// AppendFixed64 appends an integer with 8 bytes.
func AppendFixed64(out []byte, value uint64) []byte {
	return binary.LittleEndian.AppendUint64(out, value)
}
