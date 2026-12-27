package typelesscodec

import (
	"reflect"
	"testing"
	"time"

	"github.com/vedadiyan/protolizer"
	"github.com/vedadiyan/protolizer/benchmarks/staticcodec"
	"github.com/vedadiyan/protolizer/codecs"
	"github.com/vedadiyan/protolizer/metadata"
)

var (
	simplePerson   = register[staticcodec.SimplePerson]()
	complexMessage = register[staticcodec.ComplexMessage]()
	nestedMessage  = register[staticcodec.NestedMessage]()
)

// register returns the description of a message after it was registered.
func register[T any]() *metadata.Type {
	metadata.RegisterTypeFor[T]()
	t := metadata.CaptureTypeFor[T]()
	protolizer.TypelessCodec().Register(t)
	return t
}

// ----- Test data generators -----

func createSimplePerson() map[string]any {
	return map[string]any{
		"Name": "John Doe",
		"Age":  int64(30),
		"Id":   uint64(12345),
	}
}

func createComplexMessage() map[string]any {
	return map[string]any{
		"Id":       uint64(67890),
		"Name":     "Complex Test Message",
		"Email":    "test@example.com",
		"Score":    95.5,
		"IsActive": true,
		"Tags":     []any{"important", "urgent", "customer", "vip"},
		"Numbers":  []any{int64(1), int64(2), int64(3), int64(4), int64(5), int64(10), int64(20), int64(30), int64(40), int64(50)},
		"Metadata": map[any]any{
			"source":      "api",
			"version":     "1.2.3",
			"environment": "production",
			"region":      "us-west-2",
		},
		"Timestamp": time.Now().Unix(),
	}
}

func createNestedMessage() map[string]any {
	return map[string]any{
		"Person": map[string]any{"Name": "Jane Smith", "Age": int64(25), "Id": uint64(54321)},
		"Address": map[string]any{
			"Street":  "123 Main Street",
			"City":    "New York",
			"Zipcode": "10001",
			"Country": "USA",
		},
		"Phones": []any{"+1-555-1234", "+1-555-5678", "+1-555-9999"},
		"Extra": map[string]any{
			"Notes":    "This is a test message",
			"Priority": int64(1),
			"Flags":    []any{true, false, true},
			"Config":   []any{30.5, 3.0, 100.0},
		},
		"PersonArray": []any{
			map[string]any{"Name": "Ok", "Age": int64(100), "Id": uint64(12345)},
		},
	}
}

// ----- Tests -----

// The benchmarks are only useful if the maps have the same content as the messages of
// the other codecs, so nothing may get lost on the way through the static codec.
func TestMessages(t *testing.T) {
	for _, tt := range []struct {
		in  map[string]any
		typ *metadata.Type
		out codecs.Reflected
	}{
		{createSimplePerson(), simplePerson, new(staticcodec.SimplePerson)},
		{createComplexMessage(), complexMessage, new(staticcodec.ComplexMessage)},
		{createNestedMessage(), nestedMessage, new(staticcodec.NestedMessage)},
	} {
		t.Run(tt.typ.Name, func(t *testing.T) {
			data, err := protolizer.TypelessCodec().Marshal(tt.in, tt.typ)
			if err != nil {
				t.Fatal(err)
			}
			if err := protolizer.StaticCodec().Unmarshal(data, tt.out); err != nil {
				t.Fatal(err)
			}
			for _, field := range tt.typ.Fields {
				if tt.out.IsZero(field) {
					t.Errorf("%s is missing", field.Name)
				}
			}
			if data, err = protolizer.StaticCodec().Marshal(tt.out); err != nil {
				t.Fatal(err)
			}
			got, err := protolizer.TypelessCodec().Unmarshal(data, tt.typ)
			if err != nil || !reflect.DeepEqual(got, tt.in) {
				t.Fatalf("got %v, %v, want %v", got, err, tt.in)
			}
		})
	}
}

// ----- Benchmarks -----

func benchmarkMarshal(b *testing.B, in map[string]any, t *metadata.Type) {
	for i := 0; i < b.N; i++ {
		if _, err := protolizer.TypelessCodec().Marshal(in, t); err != nil {
			b.Fatal(err)
		}
	}
}

func benchmarkUnmarshal(b *testing.B, in map[string]any, t *metadata.Type) {
	data, err := protolizer.TypelessCodec().Marshal(in, t)
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := protolizer.TypelessCodec().Unmarshal(data, t); err != nil {
			b.Fatal(err)
		}
	}
}

func benchmarkRoundTrip(b *testing.B, in map[string]any, t *metadata.Type) {
	for i := 0; i < b.N; i++ {
		data, err := protolizer.TypelessCodec().Marshal(in, t)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := protolizer.TypelessCodec().Unmarshal(data, t); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPBMarshal_Simple(b *testing.B) {
	benchmarkMarshal(b, createSimplePerson(), simplePerson)
}

func BenchmarkPBUnmarshal_Simple(b *testing.B) {
	benchmarkUnmarshal(b, createSimplePerson(), simplePerson)
}

func BenchmarkPBMarshal_Complex(b *testing.B) {
	benchmarkMarshal(b, createComplexMessage(), complexMessage)
}

func BenchmarkPBUnmarshal_Complex(b *testing.B) {
	benchmarkUnmarshal(b, createComplexMessage(), complexMessage)
}

func BenchmarkPBMarshal_Nested(b *testing.B) {
	benchmarkMarshal(b, createNestedMessage(), nestedMessage)
}

func BenchmarkPBUnmarshal_Nested(b *testing.B) {
	benchmarkUnmarshal(b, createNestedMessage(), nestedMessage)
}

func BenchmarkPBRoundTrip_Simple(b *testing.B) {
	benchmarkRoundTrip(b, createSimplePerson(), simplePerson)
}

func BenchmarkPBRoundTrip_Complex(b *testing.B) {
	benchmarkRoundTrip(b, createComplexMessage(), complexMessage)
}

func BenchmarkPBRoundTrip_Nested(b *testing.B) {
	benchmarkRoundTrip(b, createNestedMessage(), nestedMessage)
}
