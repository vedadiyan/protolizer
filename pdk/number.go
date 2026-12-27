package pdk

// ReadNumber reads the bits of an integer in the form given by its wire type. It
// returns them and the remaining data.
func ReadNumber(w WireType, data []byte) (uint64, []byte, error) {
	switch w {
	case WireTypeI32:
		{
			bits, rest, err := ReadFixed32(data)
			return uint64(bits), rest, err
		}
	case WireTypeI64:
		{
			return ReadFixed64(data)
		}
	default:
		{
			return ReadUvarint(data)
		}
	}
}

// AppendNumber appends the bits of an integer in the form given by its wire type.
func AppendNumber(out []byte, w WireType, bits uint64) []byte {
	switch w {
	case WireTypeI32:
		{
			return AppendFixed32(out, uint32(bits))
		}
	case WireTypeI64:
		{
			return AppendFixed64(out, bits)
		}
	default:
		{
			return AppendUvarint(out, bits)
		}
	}
}

// ToSigned returns the signed integer for the bits that ReadNumber has read.
func ToSigned(w WireType, bits uint64) int64 {
	switch w {
	case WireTypeI32:
		{
			return int64(int32(bits))
		}
	case WireTypeZigzag:
		{
			return FromZigzag(bits)
		}
	default:
		{
			return int64(bits)
		}
	}
}

// FromSigned returns the bits of a signed integer for AppendNumber.
func FromSigned(w WireType, value int64) uint64 {
	if w == WireTypeZigzag {
		return ToZigzag(value)
	}
	return uint64(value)
}
