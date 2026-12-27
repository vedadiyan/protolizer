package pdk

// AppendBool appends a boolean as a varint.
func AppendBool(out []byte, value bool) []byte {
	if value {
		return append(out, 1)
	}
	return append(out, 0)
}
