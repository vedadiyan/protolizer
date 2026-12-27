package pdk

import (
	"errors"
	"fmt"
)

// maxGroupDepth is the number of groups that can be nested in each other.
const maxGroupDepth = 10000

var (
	// errTooDeep is returned if groups are nested deeper than maxGroupDepth.
	errTooDeep = errors.New("groups are nested too deeply")
	// errGroupEnd is returned if a group ends that has not started.
	errGroupEnd = errors.New("unexpected end of group")
)

// SkipValue returns the data behind a value, whose tag was already read. For a group,
// this is the data behind the tag at its end.
func SkipValue(data []byte, fieldNumber int32, wireType WireType) ([]byte, error) {
	groups := make([]int32, 0)
	for {
		var err error
		switch wireType {
		case WireTypeVarint, WireTypeI64, WireTypeI32:
			{
				_, data, err = ReadNumber(wireType, data)
			}
		case WireTypeLen:
			{
				_, data, err = ReadBytes(data)
			}
		case WireTypeSGroup:
			{
				if len(groups) == maxGroupDepth {
					return nil, errTooDeep
				}
				groups = append(groups, fieldNumber)
			}
		case WireTypeEGroup:
			{
				if len(groups) == 0 || groups[len(groups)-1] != fieldNumber {
					return nil, errGroupEnd
				}
				groups = groups[:len(groups)-1]
			}
		default:
			{
				return nil, fmt.Errorf("invalid wire type %d", wireType)
			}
		}
		if err != nil || len(groups) == 0 {
			return data, err
		}
		if fieldNumber, wireType, data, err = ReadTag(data); err != nil {
			return nil, err
		}
	}
}
