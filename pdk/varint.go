package pdk

import (
	"encoding/binary"
	"errors"
)

var (
	// errTruncated is returned if the data ends inside a varint.
	errTruncated = errors.New("truncated varint")
	// errOverflow is returned if a varint has more than 64 bits.
	errOverflow = errors.New("varint overflows uint64")
)

// uvarint returns the value and the length of the varint at the front of data. The
// length is 0 if the varint is invalid. Everything that reads a varint uses it, so it is
// kept small enough to be inlined.
func uvarint(data []byte) (uint64, int) {
	var value uint64
	for i, b := range data {
		if i == binary.MaxVarintLen64-1 && b > 1 {
			break
		}
		value |= uint64(b&0x7f) << (7 * i & 63)
		if b < 0x80 {
			return value, i + 1
		}
	}
	return 0, 0
}

// uvarintError returns the error for data at whose front uvarint has not found a varint.
func uvarintError(data []byte) error {
	if len(data) < binary.MaxVarintLen64 {
		return errTruncated
	}
	return errOverflow
}

// ReadUvarint reads a varint. It returns its value and the remaining data.
func ReadUvarint(data []byte) (uint64, []byte, error) {
	value, n := uvarint(data)
	if n == 0 {
		return 0, data, uvarintError(data)
	}
	return value, data[n:], nil
}

// AppendUvarint appends an unsigned integer as a varint.
func AppendUvarint(out []byte, value uint64) []byte {
	return binary.AppendUvarint(out, value)
}
