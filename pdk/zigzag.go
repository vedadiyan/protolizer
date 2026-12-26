package pdk

import "bytes"

// ZigzagEncode encodes a signed integer as a varint in which small negative
// numbers are short.
func ZigzagEncode(value int64) *bytes.Buffer {
	encoded := uint64((value << 1) ^ (value >> 63))
	return UvarintEncode(encoded)
}

// ZigzagInlineEncode appends a signed integer in the zigzag encoding.
func ZigzagInlineEncode(value int64, buffer *bytes.Buffer) {
	encoded := uint64((value << 1) ^ (value >> 63))
	UvarintInlineEncode(encoded, buffer)
}

// ZigzagDecode reads a signed integer in the zigzag encoding.
func ZigzagDecode(data *bytes.Buffer) (int64, error) {
	encoded, err := UvarintDecode(data)
	if err != nil {
		return 0, err
	}
	value := int64((encoded >> 1) ^ uint64((int64(encoded&1)<<63)>>63))
	return value, nil
}
