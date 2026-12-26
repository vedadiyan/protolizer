package codecs

import (
	"reflect"

	"github.com/vedadiyan/protolizer/pdk"
)

// extend adds n zero elements to the slice v, with at most one allocation. The
// elements can then be decoded in place.
func extend(v reflect.Value, n int) {
	start := v.Len()
	if v.Cap()-start < n {
		v.Grow(n)
		v.SetLen(start + n)
		return
	}

	// The spare capacity can hold values that were in use before.
	v.SetLen(start + n)
	for i := start; i < start+n; i++ {
		v.Index(i).SetZero()
	}
}

// countPacked returns the number of values in a packed list. A value that is cut
// off at the end is counted too, so that decoding it reports the error.
func countPacked(wireType pdk.WireType, data []byte) int {
	switch wireType {
	case pdk.WireTypeI32:
		{
			return (len(data) + 3) / 4
		}
	case pdk.WireTypeI64:
		{
			return (len(data) + 7) / 8
		}
	}

	out := 0
	for _, b := range data {
		if b < 0x80 {
			out++
		}
	}
	if l := len(data); l > 0 && data[l-1] >= 0x80 {
		out++
	}
	return out
}
