package codecs

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/vedadiyan/protolizer/metadata"
)

type (
	benchItem struct {
		ID   uint64 `protobuf:"varint,1,opt,name=id,proto3"`
		Name string `protobuf:"bytes,2,opt,name=name,proto3"`
	}
	benchVarints struct {
		Values []int64 `protobuf:"varint,1,rep,packed,name=values,proto3"`
	}
	benchDoubles struct {
		Values []float64 `protobuf:"fixed64,1,rep,packed,name=values,proto3"`
	}
	benchStrings struct {
		Values []string `protobuf:"bytes,1,rep,name=values,proto3"`
	}
	benchItems struct {
		Values []benchItem `protobuf:"bytes,1,rep,name=values,proto3"`
	}
	benchMap struct {
		Values map[string]string `protobuf:"bytes,1,rep,name=values,proto3" protobuf_key:"bytes,1,opt,name=key" protobuf_val:"bytes,2,opt,name=value"`
	}
)

func BenchmarkDynamicUnmarshalLists(b *testing.B) {
	for _, n := range []int{1, 10, 1000} {
		varints, doubles, texts, items := &benchVarints{}, &benchDoubles{}, &benchStrings{}, &benchItems{}
		entries := &benchMap{Values: make(map[string]string)}
		for i := range n {
			varints.Values = append(varints.Values, int64(i*37))
			doubles.Values = append(doubles.Values, float64(i))
			texts.Values = append(texts.Values, "value")
			items.Values = append(items.Values, benchItem{ID: uint64(i + 1), Name: "item"})
			entries.Values[fmt.Sprint(i)] = "value"
		}
		benchmarkDynamic(b, fmt.Sprintf("varints/%d", n), varints)
		benchmarkDynamic(b, fmt.Sprintf("doubles/%d", n), doubles)
		benchmarkDynamic(b, fmt.Sprintf("strings/%d", n), texts)
		benchmarkDynamic(b, fmt.Sprintf("messages/%d", n), items)
		benchmarkDynamic(b, fmt.Sprintf("map/%d", n), entries)
	}
}

func benchmarkDynamic[T any](b *testing.B, name string, in *T) {
	d := NewDynamic()
	d.Register(reflect.TypeFor[T]())
	data, err := d.Marshal(in)
	if err != nil {
		b.Fatal(err)
	}
	b.Run(name, func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if err := d.Unmarshal(data, new(T)); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkTypelessUnmarshalList(b *testing.B) {
	in := &benchVarints{}
	for i := range 1000 {
		in.Values = append(in.Values, int64(i*37))
	}
	d := NewDynamic()
	d.Register(reflect.TypeFor[benchVarints]())
	data, err := d.Marshal(in)
	if err != nil {
		b.Fatal(err)
	}
	typ := metadata.CaptureTypeFor[benchVarints]()
	tl := NewTypeless()
	tl.Register(typ)
	b.ReportAllocs()
	for range b.N {
		if _, err := tl.Unmarshal(data, typ); err != nil {
			b.Fatal(err)
		}
	}
}
