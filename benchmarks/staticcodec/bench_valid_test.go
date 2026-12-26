package staticcodec

import (
	"reflect"
	"testing"

	"github.com/vedadiyan/protolizer"
	"github.com/vedadiyan/protolizer/codecs"
)

// The benchmarks are only valid if they decode what they encoded, also when they
// use the same message again.
func TestBenchmarkMessages(t *testing.T) {
	tests := []struct {
		name string
		in   codecs.Reflected
		out  codecs.Reflected
	}{
		{"simple", createSimplePersonPB(), new(SimplePerson)},
		{"complex", createComplexMessagePB(), new(ComplexMessage)},
		{"nested", createNestedMessagePB(), new(NestedMessage)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := protolizer.StaticCodec().Marshal(tt.in)
			if err != nil {
				t.Fatal(err)
			}
			for range 3 {
				if err := protolizer.StaticCodec().Unmarshal(data, tt.out); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(tt.in, tt.out) {
					t.Fatalf("got %+v, want %+v", tt.out, tt.in)
				}
			}
		})
	}
}
