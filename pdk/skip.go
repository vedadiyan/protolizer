package pdk

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

// maxGroupDepth is the number of groups that can be nested in each other.
const maxGroupDepth = 10000

// ValueLength returns the length of the encoded value at the front of data, whose
// tag was already read. For a group, this includes the tag at its end.
func ValueLength(data []byte, fieldNumber int32, wireType WireType) (int, error) {
	pos := 0
	groups := make([]int32, 0)

	for {
		rest := data[pos:]
		switch wireType {
		case WireTypeVarint:
			{
				_, n := binary.Uvarint(rest)
				if n <= 0 {
					return 0, fmt.Errorf("invalid varint")
				}
				pos += n
			}
		case WireTypeI64:
			{
				pos += 8
			}
		case WireTypeI32:
			{
				pos += 4
			}
		case WireTypeLen:
			{
				length, n := binary.Uvarint(rest)
				if n <= 0 || length > uint64(len(rest)-n) {
					return 0, fmt.Errorf("insufficient bytes for length-prefixed data")
				}
				pos += n + int(length)
			}
		case WireTypeSGroup:
			{
				if len(groups) == maxGroupDepth {
					return 0, fmt.Errorf("groups are nested too deeply")
				}
				groups = append(groups, fieldNumber)
			}
		case WireTypeEGroup:
			{
				if len(groups) == 0 || groups[len(groups)-1] != fieldNumber {
					return 0, fmt.Errorf("unexpected end of group")
				}
				groups = groups[:len(groups)-1]
			}
		default:
			{
				return 0, fmt.Errorf("invalid wire type %d", wireType)
			}
		}
		if pos > len(data) {
			return 0, fmt.Errorf("insufficient bytes for value")
		}
		if len(groups) == 0 {
			return pos, nil
		}

		tag, n := binary.Uvarint(data[pos:])
		if n <= 0 || tag>>3 == 0 || tag>>3 > 1<<29-1 {
			return 0, fmt.Errorf("invalid tag in group")
		}
		pos += n
		fieldNumber, wireType = int32(tag>>3), WireType(tag&7)
	}
}

// Skip removes the value of a field, whose tag was already read, from the front
// of a buffer.
func Skip(data *bytes.Buffer, fieldNumber int32, wireType WireType) error {
	n, err := ValueLength(data.Bytes(), fieldNumber, wireType)
	if err != nil {
		return err
	}
	data.Next(n)
	return nil
}
