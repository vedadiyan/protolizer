package pdk

// CountEntries returns the number of entries of a list or a map that follow each
// other in data. The tag of the first entry was already read. An entry that is
// cut off is counted too, so that decoding it reports the error.
func CountEntries(tag []byte, data []byte) int {
	out := 0
	for {
		out++
		_, end := span(data)
		if end == 0 || !HasTag(data[end:], tag) {
			return out
		}
		data = data[end+len(tag):]
	}
}

// CountPacked returns the number of integers or floating-point numbers in a packed
// list. A value that is cut off at the end is counted too, so that decoding it
// reports the error.
func CountPacked(wireType WireType, data []byte) int {
	switch wireType {
	case WireTypeI32:
		{
			return (len(data) + 3) / 4
		}
	case WireTypeI64:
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
