package pdk

// ToZigzag returns the bits of a signed integer in the zigzag encoding, in which small
// negative numbers are small too.
func ToZigzag(value int64) uint64 {
	return uint64(value<<1) ^ uint64(value>>63)
}

// FromZigzag returns the signed integer for bits in the zigzag encoding.
func FromZigzag(bits uint64) int64 {
	return int64(bits>>1) ^ -int64(bits&1)
}
