package staticcodec

import (
	"reflect"
	"testing"

	"github.com/vedadiyan/protolizer"
	"github.com/vedadiyan/protolizer/codecs"
)

// Generated code must decode and encode everything like the dynamic codec does.
func FuzzStatic(f *testing.F) {
	for _, in := range []codecs.Reflected{createSimplePersonPB(), createComplexMessagePB(), createNestedMessagePB()} {
		protolizer.DynamicCodec().Register(reflect.TypeOf(in))
		data, err := protolizer.StaticCodec().Marshal(in)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, create := range []func() codecs.Reflected{
			func() codecs.Reflected { return new(SimplePerson) },
			func() codecs.Reflected { return new(ComplexMessage) },
			func() codecs.Reflected { return new(NestedMessage) },
		} {
			got, want := create(), create()
			err := protolizer.StaticCodec().Unmarshal(data, got)
			wantErr := protolizer.DynamicCodec().Unmarshal(data, want)
			if (err != nil) != (wantErr != nil) {
				t.Fatalf("got %v, want %v", err, wantErr)
			}
			if err != nil {
				continue
			}
			first, err := protolizer.StaticCodec().Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			second, err := protolizer.DynamicCodec().Marshal(want)
			if err != nil {
				t.Fatal(err)
			}
			// The order of the entries in a map is random.
			if len(first) != len(second) {
				t.Fatalf("%T: got %x, want %x", got, first, second)
			}
			again := create()
			if err := protolizer.DynamicCodec().Unmarshal(first, again); err != nil {
				t.Fatal(err)
			}
			third, err := protolizer.StaticCodec().Marshal(again)
			if err != nil || len(third) != len(first) {
				t.Fatalf("%T: got %x, %v, want %x", got, third, err, first)
			}
		}
	})
}
