package metadata

import "github.com/vedadiyan/protolizer/pdk"

type (
	// Layout finds the fields of a message in encoded data.
	Layout struct {
		forms   []Form
		numbers map[int32]int
	}

	// Form is how a field is encoded.
	Form struct {
		// Tag is the encoded tag.
		Tag []byte
		// WireType is the wire type of the value.
		WireType pdk.WireType
		// Packable is set for lists of numbers, which can be packed or not.
		Packable bool
	}
)

// Add adds a field with the given number.
func (l *Layout) Add(number int, form Form) {
	if l.numbers == nil {
		l.numbers = make(map[int32]int)
	}
	l.numbers[int32(number)] = len(l.forms)
	l.forms = append(l.forms, form)
}

// Find returns the index of the field at the front of data, the wire type of its value,
// and the data behind its tag. Fields are usually in order, so next is tried first. If
// the field is not known or has another wire type, it is skipped, and the index is -1.
func (l *Layout) Find(data []byte, next int) (int, pdk.WireType, []byte, error) {
	if next < len(l.forms) && pdk.HasTag(data, l.forms[next].Tag) {
		tag := l.forms[next].Tag
		return next, pdk.TagWireType(tag[0]), data[len(tag):], nil
	}
	number, wireType, rest, err := pdk.ReadTag(data)
	if err != nil {
		return 0, 0, nil, err
	}
	i, ok := l.numbers[number]
	if ok && (l.forms[i].WireType == wireType || l.forms[i].Packable && wireType == pdk.WireTypeLen) {
		return i, wireType, rest, nil
	}
	rest, err = pdk.SkipValue(rest, number, wireType)
	return -1, 0, rest, err
}

// Form returns how the field with the given index is encoded.
func (l *Layout) Form(i int) *Form {
	return &l.forms[i]
}
