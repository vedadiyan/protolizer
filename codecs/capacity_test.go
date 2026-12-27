package codecs

import (
	"reflect"
	"testing"
)

func TestExtendClearsSpareCapacity(t *testing.T) {
	values := []string{"a", "b", "c"}[:1]
	extend(reflect.ValueOf(&values).Elem(), 2, true)
	if !reflect.DeepEqual(values, []string{"a", "", ""}) {
		t.Fatalf("values = %q", values)
	}
	extend(reflect.ValueOf(&values).Elem(), 5, true)
	if len(values) != 8 || values[0] != "a" || values[7] != "" {
		t.Fatalf("values = %q", values)
	}
}
