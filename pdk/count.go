package pdk

import (
	"bytes"
	"encoding/binary"
)

// CountEntries returns the number of entries of a list or a map that follow each
// other in data. The tag of the first entry was already read. An entry that is
// cut off is counted too, so that decoding it reports the error.
func CountEntries(tag []byte, data []byte) int {
	out := 0
	for {
		out++
		length, n := binary.Uvarint(data)
		if n <= 0 || length > uint64(len(data)-n) {
			return out
		}
		data = data[n+int(length):]
		if !bytes.HasPrefix(data, tag) {
			return out
		}
		data = data[len(tag):]
	}
}
