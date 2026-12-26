package codecs

import (
	"reflect"
	"testing"

	"github.com/vedadiyan/protolizer/pdk"
)

func TestExtendClearsSpareCapacity(t *testing.T) {
	values := []string{"a", "b", "c"}[:1]
	extend(reflect.ValueOf(&values).Elem(), 2)
	if !reflect.DeepEqual(values, []string{"a", "", ""}) {
		t.Fatalf("values = %q", values)
	}
	extend(reflect.ValueOf(&values).Elem(), 5)
	if len(values) != 8 || values[0] != "a" || values[7] != "" {
		t.Fatalf("values = %q", values)
	}
}

func TestCountPacked(t *testing.T) {
	tests := []struct {
		wireType pdk.WireType
		data     []byte
		want     int
	}{
		{pdk.WireTypeVarint, nil, 0},
		{pdk.WireTypeVarint, []byte{1, 0x80, 1, 3}, 3},
		{pdk.WireTypeVarint, []byte{1, 0x80}, 2},
		{pdk.WireTypeI32, make([]byte, 8), 2},
		{pdk.WireTypeI32, make([]byte, 9), 3},
		{pdk.WireTypeI64, make([]byte, 16), 2},
		{pdk.WireTypeI64, make([]byte, 1), 1},
	}
	for _, tt := range tests {
		if got := countPacked(tt.wireType, tt.data); got != tt.want {
			t.Errorf("countPacked(%d, %v) = %d, want %d", tt.wireType, tt.data, got, tt.want)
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
		if got := pdk.CountEntries(tag, tt.data); got != tt.want {
			t.Errorf("CountEntries(%v) = %d, want %d", tt.data, got, tt.want)
		}
	}
}
