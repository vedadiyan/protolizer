package pdk

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"testing"
)

// numbersToTest has the limits of every length of a varint.
func numbersToTest() []uint64 {
	out := []uint64{0, 1, math.MaxUint64, math.MaxUint32, math.MaxInt64, math.MaxInt64 + 1}
	for bits := 7; bits < 64; bits += 7 {
		out = append(out, 1<<bits-1, 1<<bits, 1<<bits+1)
	}
	return out
}

// The encoded numbers must be the same as those of the standard library.
func TestNumbers(t *testing.T) {
	rest := []byte{0xff, 1}
	for _, v := range numbersToTest() {
		for _, w := range []WireType{WireTypeVarint, WireTypeI32, WireTypeI64, WireTypeZigzag} {
			signed := int64(v)
			want, bits := binary.AppendUvarint(nil, v), v
			switch w {
			case WireTypeI32:
				{
					signed = int64(int32(v))
					want, bits = binary.LittleEndian.AppendUint32(nil, uint32(v)), uint64(uint32(v))
				}
			case WireTypeI64:
				{
					want = binary.LittleEndian.AppendUint64(nil, v)
				}
			case WireTypeZigzag:
				{
					// The standard library uses zigzag for signed varints.
					want = binary.AppendVarint(nil, signed)
					bits, _ = binary.Uvarint(want)
				}
			}
			if got := AppendNumber(nil, w, FromSigned(w, signed)); !bytes.Equal(got, want) {
				t.Errorf("%d, %d: got %x, want %x", w, v, got, want)
			}
			got, left, err := ReadNumber(w, append(want, rest...))
			if err != nil || got != bits || !bytes.Equal(left, rest) || ToSigned(w, got) != signed {
				t.Errorf("%d, %d: got %d, %x, %v", w, v, got, left, err)
			}
			for n := range len(want) {
				if _, left, err := ReadNumber(w, want[:n]); err == nil || len(left) != n {
					t.Errorf("%d, %d: %d bytes were accepted", w, v, n)
				}
			}
		}
	}
}

func TestZigzag(t *testing.T) {
	for value, bits := range map[int64]uint64{0: 0, -1: 1, 1: 2, -2: 3, math.MaxInt64: math.MaxUint64 - 1, math.MinInt64: math.MaxUint64} {
		if got := ToZigzag(value); got != bits || FromZigzag(got) != value {
			t.Errorf("%d: got %d and %d", value, got, FromZigzag(got))
		}
	}
}

func TestReadUvarintErrors(t *testing.T) {
	overflow := append(bytes.Repeat([]byte{0xff}, 9), 2)
	for name, tt := range map[string]struct {
		data []byte
		want error
	}{
		"empty": {nil, errTruncated}, "truncated": {[]byte{0x80}, errTruncated}, "10 bytes": {bytes.Repeat([]byte{0x80}, 10), errOverflow},
		"too large": {overflow, errOverflow},
	} {
		if _, rest, err := ReadUvarint(tt.data); !errors.Is(err, tt.want) || !bytes.Equal(rest, tt.data) {
			t.Errorf("%s: got %v, want %v", name, err, tt.want)
		}
	}
}

func TestReadFloat(t *testing.T) {
	for _, v := range []float64{0, -1.5, math.MaxFloat32, math.Inf(1), math.SmallestNonzeroFloat64} {
		if got, rest, err := ReadFloat64(append(AppendFloat64(nil, v), 7)); err != nil || got != v || len(rest) != 1 {
			t.Errorf("got %v, %x, %v", got, rest, err)
		}
		if got, rest, err := ReadFloat32(append(AppendFloat32(nil, float32(v)), 7)); err != nil || got != float32(v) || len(rest) != 1 {
			t.Errorf("got %v, %x, %v", got, rest, err)
		}
	}
	if _, _, err := ReadFloat64(make([]byte, 7)); !errors.Is(err, errFloat64) {
		t.Errorf("got %v", err)
	}
	if _, _, err := ReadFloat32(make([]byte, 3)); !errors.Is(err, errFloat32) {
		t.Errorf("got %v", err)
	}
	if v, rest, err := ReadFixed32([]byte{1, 0, 0, 0}); err != nil || v != 1 || len(rest) != 0 {
		t.Errorf("got %d, %x, %v", v, rest, err)
	}
	if v, rest, err := ReadFixed64([]byte{1, 0, 0, 0, 0, 0, 0, 0}); err != nil || v != 1 || len(rest) != 0 {
		t.Errorf("got %d, %x, %v", v, rest, err)
	}
}

func TestReadBytes(t *testing.T) {
	for _, n := range []int{0, 1, 127, 128, 20000} {
		value := bytes.Repeat([]byte{'x'}, n)
		data := AppendBytes(nil, value)
		if !bytes.Equal(data, AppendBytes(nil, string(value))) || !bytes.Equal(data, append(binary.AppendUvarint(nil, uint64(n)), value...)) {
			t.Errorf("%d: wrong data", n)
		}
		if got := AppendLength(append([]byte{0}, value...), 0); !bytes.Equal(got, data) {
			t.Errorf("%d: wrong length", n)
		}
		got, rest, err := ReadBytes(append(data, 7))
		if err != nil || !bytes.Equal(got, value) || !bytes.Equal(rest, []byte{7}) || cap(got) != n {
			t.Errorf("%d: got %d bytes with a capacity of %d, %x, %v", n, len(got), cap(got), rest, err)
		}
	}
	for want, data := range map[error][]byte{
		errTruncated: {0x80}, errOverflow: bytes.Repeat([]byte{0xff}, 11), errLength: {2, 1}, errNegative: binary.AppendUvarint(nil, math.MaxUint64),
	} {
		if _, rest, err := ReadBytes(data); !errors.Is(err, want) || !bytes.Equal(rest, data) {
			t.Errorf("%x: got %v, want %v", data, err, want)
		}
	}
}

func TestReadTag(t *testing.T) {
	for _, number := range []int32{1, 15, 16, MaxFieldNumber} {
		data := AppendTag(nil, number, WireTypeLen)
		if got, w, rest, err := ReadTag(append(data, 7)); err != nil || got != number || w != WireTypeLen || len(rest) != 1 {
			t.Errorf("%d: got %d, %d, %x, %v", number, got, w, rest, err)
		}
		if !HasTag(append(data, 7), data) || HasTag(data[:len(data)-1], data) || HasTag(AppendTag(nil, number, WireTypeI32), data) || HasTag(nil, nil) {
			t.Errorf("%d: wrong comparison", number)
		}
	}
	for _, data := range [][]byte{nil, {0x02}, AppendUvarint(nil, (MaxFieldNumber+1)<<3)} {
		if _, _, rest, err := ReadTag(data); err == nil || !bytes.Equal(rest, data) {
			t.Errorf("%x was accepted", data)
		}
	}
	if WireTypeZigzag.Encoded() != WireTypeVarint || WireTypeLen.Encoded() != WireTypeLen {
		t.Error("wrong wire type")
	}
	if !bytes.Equal(AppendBool(AppendBool(nil, true), false), []byte{1, 0}) {
		t.Error("wrong boolean")
	}
}

// uvarint must read exactly what the standard library reads.
func FuzzUvarint(f *testing.F) {
	for _, v := range numbersToTest() {
		f.Add(binary.AppendUvarint(nil, v))
	}
	f.Add([]byte{0x80, 0})
	f.Add(bytes.Repeat([]byte{0x80}, 11))
	f.Fuzz(func(t *testing.T, data []byte) {
		value, n := uvarint(data)
		want, wantN := binary.Uvarint(data)
		if value != want && wantN > 0 || n != max(wantN, 0) {
			t.Fatalf("%x: got %d, %d, want %d, %d", data, value, n, want, wantN)
		}
		if _, _, err := ReadUvarint(data); (err == nil) != (wantN > 0) {
			t.Fatalf("%x: got %v", data, err)
		}
	})
}
