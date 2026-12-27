package codecs

import (
	"testing"

	"github.com/vedadiyan/protolizer/metadata"
)

type benchFlat struct {
	ID      uint64            `protobuf:"varint,1,opt,name=id,proto3"`
	Name    string            `protobuf:"bytes,2,opt,name=name,proto3"`
	Count   int32             `protobuf:"varint,3,opt,name=count,proto3"`
	Active  bool              `protobuf:"varint,4,opt,name=active,proto3"`
	Score   float64           `protobuf:"fixed64,5,opt,name=score,proto3"`
	Tags    []string          `protobuf:"bytes,6,rep,name=tags,proto3"`
	Numbers []int64           `protobuf:"varint,7,rep,packed,name=numbers,proto3"`
	Labels  map[string]string `protobuf:"bytes,8,rep,name=labels,proto3" protobuf_key:"bytes,1,opt,name=key" protobuf_val:"bytes,2,opt,name=value"`
}

func BenchmarkTypeless(b *testing.B) {
	metadata.RegisterTypeFor[benchFlat]()
	typ := metadata.CaptureTypeFor[benchFlat]()
	tl := NewTypeless()
	tl.Register(typ)
	in := map[string]any{
		"ID": uint64(300), "Name": "name", "Count": int64(7), "Active": true, "Score": 1.5,
		"Tags": []any{"a", "b", "c"}, "Numbers": []any{int64(1), int64(200), int64(3)}, "Labels": map[any]any{"a": "b"},
	}
	data, err := tl.Marshal(in, typ)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("marshal", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if _, err := tl.Marshal(in, typ); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("unmarshal", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if _, err := tl.Unmarshal(data, typ); err != nil {
				b.Fatal(err)
			}
		}
	})
}
