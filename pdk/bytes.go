package pdk

import (
	"encoding/binary"
	"errors"
	"math"
)

var (
	// errLength is returned if a value is longer than the data.
	errLength = errors.New("insufficient bytes for length-prefixed data")
	// errNegative is returned for a length that is negative as a signed integer.
	errNegative = errors.New("negative length")
)

// span returns where the value at the front of data, which has its length in front,
// starts and ends. The end is 0 if there is no such value.
func span(data []byte) (int, int) {
	length, n := uvarint(data)
	if n == 0 || length > uint64(len(data)-n) {
		return 0, 0
	}
	return n, n + int(length)
}

// spanError returns the error for data at whose front span has not found a value.
func spanError(data []byte) error {
	length, n := uvarint(data)
	switch {
	case n == 0:
		{
			return uvarintError(data)
		}
	case length > math.MaxInt64:
		{
			return errNegative
		}
	default:
		{
			return errLength
		}
	}
}

// ReadBytes reads a value with its length in front. It returns the value, which is a
// part of data, and the remaining data.
func ReadBytes(data []byte) ([]byte, []byte, error) {
	start, end := span(data)
	if end == 0 {
		return nil, data, spanError(data)
	}
	return data[start:end:end], data[end:], nil
}

// AppendBytes appends bytes or a string with their length in front.
func AppendBytes[T []byte | string](out []byte, value T) []byte {
	return append(AppendUvarint(out, uint64(len(value))), value...)
}

// AppendLength inserts the length of everything in out after index start+1 at
// index start, where one byte was reserved for it.
func AppendLength(out []byte, start int) []byte {
	length := len(out) - start - 1
	// The reserved byte holds 7 bits, and every further one 7 more.
	missing := 0
	for rest := length >> 7; rest != 0; rest >>= 7 {
		missing++
	}
	if missing != 0 {
		var space [binary.MaxVarintLen64]byte
		out = append(out, space[:missing]...)
		copy(out[start+1+missing:], out[start+1:])
	}
	AppendUvarint(out[:start], uint64(length))
	return out
}
