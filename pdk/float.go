package pdk

import (
	"errors"
	"math"
)

var (
	// errFloat32 is returned if there are less than 4 bytes.
	errFloat32 = errors.New("insufficient bytes for float32")
	// errFloat64 is returned if there are less than 8 bytes.
	errFloat64 = errors.New("insufficient bytes for float64")
)

// ReadFloat32 reads a floating-point number with 4 bytes. It returns the number and
// the remaining data.
func ReadFloat32(data []byte) (float32, []byte, error) {
	bits, rest, err := ReadFixed32(data)
	if err != nil {
		return 0, data, errFloat32
	}
	return math.Float32frombits(bits), rest, nil
}

// ReadFloat64 reads a floating-point number with 8 bytes. It returns the number and
// the remaining data.
func ReadFloat64(data []byte) (float64, []byte, error) {
	bits, rest, err := ReadFixed64(data)
	if err != nil {
		return 0, data, errFloat64
	}
	return math.Float64frombits(bits), rest, nil
}

// AppendFloat32 appends a floating-point number with 4 bytes.
func AppendFloat32(out []byte, value float32) []byte {
	return AppendFixed32(out, math.Float32bits(value))
}

// AppendFloat64 appends a floating-point number with 8 bytes.
func AppendFloat64(out []byte, value float64) []byte {
	return AppendFixed64(out, math.Float64bits(value))
}
