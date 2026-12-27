package codecs

import (
	"reflect"
)

// extend adds n elements to the slice v, with at most one allocation. The elements can
// then be decoded in place. If clear is set, they are zero. Otherwise, they can hold
// values that were in use before.
func extend(v reflect.Value, n int, clear bool) {
	start := v.Len()
	if v.Cap()-start < n {
		v.Grow(n)
		v.SetLen(start + n)
		return
	}

	v.SetLen(start + n)
	if !clear {
		return
	}
	for i := start; i < start+n; i++ {
		v.Index(i).SetZero()
	}
}
