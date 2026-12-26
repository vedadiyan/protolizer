package protolizer_test

import (
	"fmt"
	"reflect"

	"github.com/vedadiyan/protolizer"
	"github.com/vedadiyan/protolizer/metadata"
)

type Person struct {
	Name   string            `protobuf:"bytes,1,opt,name=name,proto3"`
	Age    int32             `protobuf:"varint,2,opt,name=age,proto3"`
	Phones []string          `protobuf:"bytes,3,rep,name=phones,proto3"`
	Labels map[string]string `protobuf:"bytes,4,rep,name=labels,proto3" protobuf_key:"bytes,1,opt,name=key" protobuf_val:"bytes,2,opt,name=value"`
}

func ExampleDynamicCodec() {
	codec := protolizer.DynamicCodec()
	codec.Register(reflect.TypeFor[Person]())

	data, err := codec.Marshal(&Person{Name: "Ann", Age: 30, Phones: []string{"1", "2"}})
	if err != nil {
		panic(err)
	}

	var out Person
	if err := codec.Unmarshal(data, &out); err != nil {
		panic(err)
	}
	fmt.Println(out.Name, out.Age, out.Phones)
	// Output: Ann 30 [1 2]
}

func ExampleTypelessCodec() {
	metadata.RegisterTypeFor[Person]()
	typ := metadata.CaptureTypeFor[Person]()

	codec := protolizer.TypelessCodec()
	codec.Register(typ)

	data, err := codec.Marshal(map[string]any{"Name": "Ann", "Age": int64(30)}, typ)
	if err != nil {
		panic(err)
	}

	out, err := codec.Unmarshal(data, typ)
	if err != nil {
		panic(err)
	}
	fmt.Println(out)
	// Output: map[Age:30 Name:Ann]
}

func ExampleExportModule() {
	metadata.RegisterTypeFor[Person]()

	data, err := protolizer.ExportModule[Person]()
	if err != nil {
		panic(err)
	}
	module, err := protolizer.ImportModule(data)
	if err != nil {
		panic(err)
	}
	for name, typ := range module.Types {
		fmt.Println(name, len(typ.Fields))
	}
	// Output: protolizer_test.Person 4
}
