package codecs

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"reflect"

	"github.com/vedadiyan/protolizer/pdk"
)

const (
	// maxDepth is the number of messages that can be nested in each other. It keeps
	// malicious input and cyclic values from exhausting the stack.
	maxDepth = 10000

	// maxFieldNumber is the highest number a field can have.
	maxFieldNumber = 1<<29 - 1
)

var (
	// errTruncated is returned if a value is longer than the data.
	errTruncated = errors.New("unexpected end of data")
	// errOverflow is returned if a varint has more than 64 bits.
	errOverflow = errors.New("varint overflows uint64")
	// errTooDeep is returned if messages are nested deeper than maxDepth.
	errTooDeep = errors.New("messages are nested too deeply")
)

// readUvarint reads a varint. It returns its value and the remaining data.
func readUvarint(data []byte) (uint64, []byte, error) {
	if len(data) != 0 && data[0] < 0x80 {
		return uint64(data[0]), data[1:], nil
	}
	value, n := binary.Uvarint(data)
	if n > 0 {
		return value, data[n:], nil
	}
	if n == 0 {
		return 0, nil, errTruncated
	}
	return 0, nil, errOverflow
}

// readTag reads a tag. It returns its field number and wire type, and the
// remaining data.
func readTag(data []byte) (int, pdk.WireType, []byte, error) {
	tag, rest, err := readUvarint(data)
	if err != nil {
		return 0, 0, nil, err
	}
	number := tag >> 3
	if number == 0 || number > maxFieldNumber {
		return 0, 0, nil, fmt.Errorf("invalid field number %d", number)
	}
	return int(number), pdk.WireType(tag & 7), rest, nil
}

// readBytes reads a value with its length in front. It returns the value, which
// is a part of data, and the remaining data.
func readBytes(data []byte) ([]byte, []byte, error) {
	length, rest, err := readUvarint(data)
	if err != nil {
		return nil, nil, err
	}
	if length > uint64(len(rest)) {
		return nil, nil, errTruncated
	}
	return rest[:length:length], rest[length:], nil
}

// readNumber reads the bits of a number in the form given by its wire type. It
// returns them and the remaining data.
func readNumber(wireType pdk.WireType, data []byte) (uint64, []byte, error) {
	switch wireType {
	case pdk.WireTypeI32:
		{
			if len(data) < 4 {
				return 0, nil, errTruncated
			}
			return uint64(binary.LittleEndian.Uint32(data)), data[4:], nil
		}
	case pdk.WireTypeI64:
		{
			if len(data) < 8 {
				return 0, nil, errTruncated
			}
			return binary.LittleEndian.Uint64(data), data[8:], nil
		}
	}
	return readUvarint(data)
}

// toSigned converts the bits of a number to a signed integer.
func toSigned(wireType pdk.WireType, bits uint64) int64 {
	switch wireType {
	case pdk.WireTypeI32:
		{
			return int64(int32(bits))
		}
	case pdk.WireTypeZigzag:
		{
			return int64(bits>>1) ^ -int64(bits&1)
		}
	}
	return int64(bits)
}

// signedMask returns the bits that are used of a number of the given kind. Zigzag
// numbers must be cut to their size before they are converted.
func signedMask(wireType pdk.WireType, kind reflect.Kind) uint64 {
	if wireType == pdk.WireTypeZigzag && kind == reflect.Int32 {
		return math.MaxUint32
	}
	return math.MaxUint64
}

// fromSigned converts a signed integer to the bits of a number.
func fromSigned(wireType pdk.WireType, value int64) uint64 {
	if wireType == pdk.WireTypeZigzag {
		return uint64(value<<1) ^ uint64(value>>63)
	}
	return uint64(value)
}

// appendNumber appends the bits of a number in the form given by its wire type.
func appendNumber(out []byte, wireType pdk.WireType, bits uint64) []byte {
	switch wireType {
	case pdk.WireTypeI32:
		{
			return binary.LittleEndian.AppendUint32(out, uint32(bits))
		}
	case pdk.WireTypeI64:
		{
			return binary.LittleEndian.AppendUint64(out, bits)
		}
	}
	return binary.AppendUvarint(out, bits)
}

// appendLength inserts the length of everything in out after index start+1 at
// index start, where one byte was reserved for it.
func appendLength(out []byte, start int) []byte {
	length := len(out) - start - 1
	if length < 0x80 {
		out[start] = byte(length)
		return out
	}

	var prefix [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(prefix[:], uint64(length))
	out = append(out, prefix[1:n]...)
	copy(out[start+n:], out[start+1:start+1+length])
	copy(out[start:], prefix[:n])
	return out
}

// skipValue skips the value of a field that is not known. It returns the
// remaining data.
func skipValue(data []byte, number int, wireType pdk.WireType) ([]byte, error) {
	n, err := pdk.ValueLength(data, int32(number), wireType)
	if err != nil {
		return nil, err
	}
	return data[n:], nil
}

// encodedType returns the wire type that is used in tags. Zigzag numbers are
// encoded as varints.
func encodedType(wireType pdk.WireType) pdk.WireType {
	if wireType == pdk.WireTypeZigzag {
		return pdk.WireTypeVarint
	}
	return wireType
}

// readFloat32 reads a floating-point number with 4 bytes. It returns the number
// and the remaining data.
func readFloat32(data []byte) (float32, []byte, error) {
	if len(data) < 4 {
		return 0, nil, errTruncated
	}
	return math.Float32frombits(binary.LittleEndian.Uint32(data)), data[4:], nil
}

// readFloat64 reads a floating-point number with 8 bytes. It returns the number
// and the remaining data.
func readFloat64(data []byte) (float64, []byte, error) {
	if len(data) < 8 {
		return 0, nil, errTruncated
	}
	return math.Float64frombits(binary.LittleEndian.Uint64(data)), data[8:], nil
}

// appendFloat32 appends a floating-point number with 4 bytes.
func appendFloat32(out []byte, value float32) []byte {
	return binary.LittleEndian.AppendUint32(out, math.Float32bits(value))
}

// appendFloat64 appends a floating-point number with 8 bytes.
func appendFloat64(out []byte, value float64) []byte {
	return binary.LittleEndian.AppendUint64(out, math.Float64bits(value))
}
