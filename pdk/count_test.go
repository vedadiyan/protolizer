package pdk

import "testing"

func TestCountPacked(t *testing.T) {
	tests := []struct {
		wireType WireType
		data     []byte
		want     int
	}{
		{WireTypeVarint, nil, 0},
		{WireTypeVarint, []byte{1, 0x80, 1, 3}, 3},
		{WireTypeVarint, []byte{1, 0x80}, 2},
		{WireTypeI32, make([]byte, 8), 2},
		{WireTypeI32, make([]byte, 9), 3},
		{WireTypeI64, make([]byte, 16), 2},
		{WireTypeI64, make([]byte, 1), 1},
	}
	for _, tt := range tests {
		if got := CountPacked(tt.wireType, tt.data); got != tt.want {
			t.Errorf("CountPacked(%d, %v) = %d, want %d", tt.wireType, tt.data, got, tt.want)
		}
	}
}

func TestCountEntries(t *testing.T) {
	tag := []byte{0x0a}
	tests := []struct {
		data []byte
		want int
	}{
		{nil, 1},
		{[]byte{0}, 1},
		{[]byte{1, 'a', 0x0a, 0, 0x0a, 1, 'b'}, 3},
		{[]byte{1, 'a', 0x12, 1, 'b'}, 1},
		{[]byte{1, 'a', 0x0a, 9, 'b'}, 2},
		{[]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}, 1},
	}
	for _, tt := range tests {
		if got := CountEntries(tag, tt.data); got != tt.want {
			t.Errorf("CountEntries(%v) = %d, want %d", tt.data, got, tt.want)
		}
	}
}
