package pdk

import "errors"

// MaxFieldNumber is the highest number a field can have.
const MaxFieldNumber = 1<<29 - 1

// errFieldNumber is returned if a tag has a field number that is not allowed.
var errFieldNumber = errors.New("invalid field number")

// ReadTag reads a tag. It returns its field number and wire type, and the remaining
// data.
func ReadTag(data []byte) (int32, WireType, []byte, error) {
	value, rest, err := ReadUvarint(data)
	if err != nil {
		return 0, 0, data, err
	}
	number := value >> 3
	if number < 1 || number > MaxFieldNumber {
		return 0, 0, data, errFieldNumber
	}
	return int32(number), TagWireType(byte(value)), rest, nil
}

// TagWireType returns the wire type of a tag, which is in its first byte.
func TagWireType(first byte) WireType {
	return WireType(first & 7)
}

// HasTag returns whether data starts with an encoded tag. This is faster than reading
// the tag if it is known which one is next.
func HasTag(data []byte, tag []byte) bool {
	return len(data) >= len(tag) && len(tag) != 0 && data[0] == tag[0] && (len(tag) == 1 || string(data[1:len(tag)]) == string(tag[1:]))
}

// AppendTag appends a tag, whose field number and wire type must be valid.
func AppendTag(out []byte, fieldNumber int32, wireType WireType) []byte {
	return AppendUvarint(out, uint64(fieldNumber)<<3|uint64(wireType))
}
