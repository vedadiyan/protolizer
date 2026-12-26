package pdk

import (
	"bytes"
	"testing"
)

func TestValueLength(t *testing.T) {
	deep := bytes.Repeat([]byte{0x0b}, maxGroupDepth+1)
	tests := []struct {
		name  string
		wire  WireType
		input []byte
		want  int
	}{
		{"varint", WireTypeVarint, []byte{0x80, 0x01, 0xff}, 2},
		{"broken varint", WireTypeVarint, []byte{0x80}, -1},
		{"fixed64", WireTypeI64, make([]byte, 9), 8},
		{"short fixed64", WireTypeI64, make([]byte, 7), -1},
		{"fixed32", WireTypeI32, make([]byte, 5), 4},
		{"short fixed32", WireTypeI32, make([]byte, 3), -1},
		{"bytes", WireTypeLen, []byte{2, 1, 2, 3}, 3},
		{"short bytes", WireTypeLen, []byte{2, 1}, -1},
		{"group", WireTypeSGroup, []byte{0x10, 0x01, 0x0c, 0xff}, 3},
		{"nested group", WireTypeSGroup, []byte{0x13, 0x14, 0x0c}, 3},
		{"group with another end", WireTypeSGroup, []byte{0x14}, -1},
		{"group without end", WireTypeSGroup, []byte{0x10, 0x01}, -1},
		{"group with an invalid field", WireTypeSGroup, []byte{0x00}, -1},
		{"end without start", WireTypeEGroup, nil, -1},
		{"too many groups", WireTypeSGroup, deep, -1},
		{"invalid wire type", 6, []byte{0}, -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ValueLength(tt.input, 1, tt.wire)
			if (err != nil) != (tt.want < 0) || err == nil && got != tt.want {
				t.Fatalf("got %d, %v, want %d", got, err, tt.want)
			}
			buffer := bytes.NewBuffer(tt.input)
			if err := Skip(buffer, 1, tt.wire); (err != nil) != (tt.want < 0) {
				t.Fatalf("Skip() = %v", err)
			}
			if tt.want >= 0 && buffer.Len() != len(tt.input)-tt.want {
				t.Fatalf("%d bytes left", buffer.Len())
			}
		})
	}
}
