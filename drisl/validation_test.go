package drisl_test

import (
	"bytes"
	"testing"

	"github.com/hyphacoop/cbor/v2"
	"github.com/hyphacoop/go-dasl/cid"
	"github.com/hyphacoop/go-dasl/drisl"
)

// These tests make sure that DRISL is fully validated in places where it's not decoded
// into Go values, or doesn't come from Go values.

const zeroDigest = "0000000000000000000000000000000000000000000000000000000000000000"

var invalidDrisl = []struct {
	name string
	data string
}{
	{"utf8", "61ff"},
	{"utf8 in array", "8161ff"},
	{"utf8 key", "a161ff00"},
	{"utf8 surrogate", "63eda080"},
	{"duplicate key", "a2616100616100"},
	{"duplicate empty key", "a260006000"},
	{"duplicate last key", "a3616100616200616200"},
	{"nested duplicate key", "81a16161a2616200616200"},
	{"cid empty", "d82a40"},
	{"cid only prefix", "d82a4100"},
	{"cid as text", "d82a6161"},
	{"cid as int", "d82a00"},
	{"cid as array", "d82a80"},
	{"cid without prefix", "d82a582401551220" + zeroDigest},
	{"cid wrong prefix", "d82a58250101551220" + zeroDigest},
	{"cid bad version", "d82a58250002551220" + zeroDigest},
	{"cid bad codec", "d82a58250001701220" + zeroDigest},
	{"cid bad hash type", "d82a58250001551320" + zeroDigest},
	{"cid bad hash size", "d82a58250001551221" + zeroDigest},
	{"cid too long", "d82a58260001551220" + zeroDigest + "00"},
	{"cid nested tag", "d82ad82a58250001551220" + zeroDigest},
}

var validDrisl = []struct {
	name string
	data string
}{
	{"utf8", "62c3bc"},
	{"utf8 key", "a162c3bc00"},
	{"bytes that are not utf8", "41ff"},
	{"replacement character", "63efbfbd"},
	{"same key at different levels", "a16161a16161a1616100"},
	{"same key in different maps", "82a1616100a1616100"},
	{"cid raw sha256", "d82a58250001551220" + zeroDigest},
	{"cid drisl sha256", "d82a58250001711220" + zeroDigest},
	{"cid raw blake3", "d82a58250001551e20" + zeroDigest},
	{"cid drisl blake3", "d82a58250001711e20" + zeroDigest},
}

// rawUnmarshaler stores the data it's given.
type rawUnmarshaler []byte

func (u *rawUnmarshaler) UnmarshalCBOR(b []byte) error {
	*u = bytes.Clone(b)
	return nil
}

// rawMarshaler outputs the data it contains.
type rawMarshaler []byte

func (m rawMarshaler) MarshalCBOR() ([]byte, error) {
	return m, nil
}

// inField returns a map where the key "a" has the given value.
func inField(data []byte) []byte {
	return append(hexDecode("a16161"), data...)
}

// undecoded has all the ways to decode data without fully parsing it into Go values.
var undecoded = []struct {
	name   string
	decode func(dec drisl.DecMode, data []byte) error
}{
	{"any", func(dec drisl.DecMode, data []byte) error {
		var v any
		return dec.Unmarshal(data, &v)
	}},
	{"RawMessage", func(dec drisl.DecMode, data []byte) error {
		var v drisl.RawMessage
		return dec.Unmarshal(data, &v)
	}},
	{"Unmarshaler", func(dec drisl.DecMode, data []byte) error {
		var v rawUnmarshaler
		return dec.Unmarshal(data, &v)
	}},
	{"unknown field", func(dec drisl.DecMode, data []byte) error {
		var v struct{ Other int }
		return dec.Unmarshal(inField(data), &v)
	}},
	{"RawMessage field", func(dec drisl.DecMode, data []byte) error {
		var v struct {
			A drisl.RawMessage `cbor:"a"`
		}
		return dec.Unmarshal(inField(data), &v)
	}},
	{"Decoder", func(dec drisl.DecMode, data []byte) error {
		var v drisl.RawMessage
		return dec.NewDecoder(bytes.NewReader(data)).Decode(&v)
	}},
}

func TestUnmarshalUndecoded(t *testing.T) {
	dec, err := drisl.DecOptions{}.DecMode()
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range undecoded {
		for _, tt := range invalidDrisl {
			t.Run(u.name+"/invalid "+tt.name, func(t *testing.T) {
				if err := u.decode(dec, hexDecode(tt.data)); err == nil {
					t.Errorf("decoding %s: wanted error", tt.data)
				}
			})
		}
		for _, tt := range validDrisl {
			t.Run(u.name+"/valid "+tt.name, func(t *testing.T) {
				if err := u.decode(dec, hexDecode(tt.data)); err != nil {
					t.Errorf("decoding %s: %v", tt.data, err)
				}
			})
		}
	}
}

// TestUnmarshalUndecodedRawCid tests that UseRawCid allows any CID, but still requires
// it to be stored correctly.
func TestUnmarshalUndecodedRawCid(t *testing.T) {
	dec, err := drisl.DecOptions{UseRawCid: true}.DecMode()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		data  string
		valid bool
	}{
		{"dasl cid", "d82a58250001551220" + zeroDigest, true},
		{"non-dasl cid", "d82a58250001701320" + zeroDigest, true},
		{"empty", "d82a40", false},
		{"text", "d82a6161", false},
		{"wrong prefix", "d82a4101", false},
	}
	for _, u := range undecoded {
		for _, tt := range tests {
			t.Run(u.name+"/"+tt.name, func(t *testing.T) {
				if err := u.decode(dec, hexDecode(tt.data)); (err == nil) != tt.valid {
					t.Errorf("decoding %s: got error %v, want valid = %v", tt.data, err, tt.valid)
				}
			})
		}
	}
}

// TestMarshalPreEncoded tests that already encoded data is validated when marshaling.
func TestMarshalPreEncoded(t *testing.T) {
	wrappers := []struct {
		name string
		wrap func([]byte) any
	}{
		{"RawMessage", func(b []byte) any { return drisl.RawMessage(b) }},
		{"Marshaler", func(b []byte) any { return rawMarshaler(b) }},
		{"field", func(b []byte) any { return struct{ A drisl.RawMessage }{b} }},
	}
	for _, w := range wrappers {
		for _, tt := range invalidDrisl {
			t.Run(w.name+"/invalid "+tt.name, func(t *testing.T) {
				if b, err := drisl.Marshal(w.wrap(hexDecode(tt.data))); err == nil {
					t.Errorf("got %x, wanted error", b)
				}
			})
		}
		for _, tt := range validDrisl {
			t.Run(w.name+"/valid "+tt.name, func(t *testing.T) {
				b, err := drisl.Marshal(w.wrap(hexDecode(tt.data)))
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.HasSuffix(b, hexDecode(tt.data)) {
					t.Errorf("got %x, want it to end with %s", b, tt.data)
				}
			})
		}
	}
}

type binaryKey string

func (k binaryKey) MarshalBinary() ([]byte, error) {
	return []byte(k), nil
}

type intKey string

func (k intKey) MarshalCBOR() ([]byte, error) {
	return []byte{0x01}, nil
}

type constantKey string

func (k constantKey) MarshalCBOR() ([]byte, error) {
	return []byte{0x61, 'a'}, nil
}

func TestMarshalInvalidValues(t *testing.T) {
	type unknown struct {
		A       int
		Unknown map[string]any `cbor:",unknown"`
	}
	tests := []struct {
		name string
		in   any
	}{
		{"utf8", "\xff"},
		{"utf8 in slice", []string{"a", "\xff"}},
		{"utf8 in struct", struct{ A string }{"\xff"}},
		{"utf8 map key", map[string]int{"\xff": 1}},
		{"utf8 field name", struct {
			A int `cbor:"\xff"`
		}{1}},
		{"utf8 unknown field name", unknown{Unknown: map[string]any{"\xff": 1}}},
		{"ByteString map key", map[cbor.ByteString]int{"a": 1}},
		{"BinaryMarshaler map key", map[binaryKey]int{"a": 1}},
		{"Marshaler map key", map[intKey]int{"a": 1}},
		{"duplicate Marshaler map key", map[constantKey]int{"x": 1, "y": 1}},
		{"duplicate unknown field", unknown{Unknown: map[string]any{"A": 1}}},
		{"cid tag text", cbor.Tag{Number: drisl.CidTagNumber, Content: "x"}},
		{"cid tag nil", cbor.Tag{Number: drisl.CidTagNumber}},
		{"cid tag empty", cbor.Tag{Number: drisl.CidTagNumber, Content: []byte{}}},
		{"cid tag wrong prefix", cbor.Tag{Number: drisl.CidTagNumber, Content: []byte{1}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if b, err := drisl.Marshal(tt.in); err == nil {
				t.Errorf("got %x, wanted error", b)
			}
		})
	}
}

// TestMarshalNonDaslCid tests that non-DASL CIDs can only be encoded with AllowRawCid, and
// that malformed CIDs are never allowed.
func TestMarshalNonDaslCid(t *testing.T) {
	enc, err := drisl.EncOptions{AllowRawCid: true}.EncMode()
	if err != nil {
		t.Fatal(err)
	}
	const (
		dasl    = "01551220" + zeroDigest
		nonDasl = "01701320" + zeroDigest
	)
	tests := []struct {
		name      string
		in        any
		wantValid bool // without AllowRawCid
		wantRaw   bool // with AllowRawCid
	}{
		{"RawCid dasl", cid.RawCid(hexDecode(dasl)), true, true},
		{"RawCid non-dasl", cid.RawCid(hexDecode(nonDasl)), false, true},
		{"RawMessage non-dasl", drisl.RawMessage(hexDecode("d82a582500" + nonDasl)), false, true},
		{"Tag non-dasl", cbor.Tag{Number: drisl.CidTagNumber, Content: hexDecode("00" + nonDasl)}, false, true},
		{"RawMessage malformed", drisl.RawMessage(hexDecode("d82a4101")), false, false},
		{"Tag malformed", cbor.Tag{Number: drisl.CidTagNumber, Content: "x"}, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := drisl.Marshal(tt.in); (err == nil) != tt.wantValid {
				t.Errorf("Marshal: got error %v, want valid = %v", err, tt.wantValid)
			}
			b, err := enc.Marshal(tt.in)
			if (err == nil) != tt.wantRaw {
				t.Errorf("AllowRawCid: got error %v, want valid = %v", err, tt.wantRaw)
			}
			if err == nil && !bytes.HasPrefix(b, hexDecode("d82a582500")) {
				t.Errorf("AllowRawCid: got %x, want a CID tag", b)
			}
		})
	}
}

// TestMarshalUnknownFieldNotDuplicate tests that an unknown field can have the same name as
// a struct field, if that field is omitted.
func TestMarshalUnknownFieldNotDuplicate(t *testing.T) {
	v := struct {
		A       int            `cbor:"a,omitempty"`
		Unknown map[string]any `cbor:",unknown"`
	}{Unknown: map[string]any{"a": 1, "b": 2}}
	b, err := drisl.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if want := hexDecode("a2616101616202"); !bytes.Equal(b, want) {
		t.Errorf("got %x, want %x", b, want)
	}
}

func TestValid(t *testing.T) {
	for _, tt := range invalidDrisl {
		if drisl.Valid(hexDecode(tt.data)) {
			t.Errorf("%s: %s: got true, want false", tt.name, tt.data)
		}
	}
	for _, tt := range validDrisl {
		if !drisl.Valid(hexDecode(tt.data)) {
			t.Errorf("%s: %s: got false, want true", tt.name, tt.data)
		}
	}
	if drisl.Valid(nil) {
		t.Error("no data: got true, want false")
	}
	if drisl.Valid([]byte{0x01, 0x01}) {
		t.Error("extra data: got true, want false")
	}

	// Larger than the default limits of Unmarshal
	nested := append(bytes.Repeat([]byte{0x81}, 60000), 0x01)
	if !drisl.Valid(nested) {
		t.Error("60000 nested arrays: got false, want true")
	}
	if drisl.Valid(append(bytes.Repeat([]byte{0x81}, 1000000), 0x01)) {
		t.Error("1000000 nested arrays: got true, want false")
	}
	long := append([]byte{0x9a, 0x00, 0x03, 0x0d, 0x40}, make([]byte, 200000)...)
	if !drisl.Valid(long) {
		t.Error("array with 200000 items: got false, want true")
	}
}

func TestMarshalSkipUTF8Check(t *testing.T) {
	enc, err := drisl.EncOptions{SkipUTF8Check: true}.EncMode()
	if err != nil {
		t.Fatal(err)
	}
	b, err := enc.Marshal("\xff")
	if err != nil {
		t.Fatal(err)
	}
	if want := hexDecode("61ff"); !bytes.Equal(b, want) {
		t.Errorf("got %x, want %x", b, want)
	}
}

func TestUnknownFieldNamedKeyType(t *testing.T) {
	type key string
	type S struct {
		Unknown map[key]any `cbor:",unknown"`
	}
	data := hexDecode("a1616101")
	var v S
	if err := drisl.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	if b, err := drisl.Marshal(v); err != nil {
		t.Error(err)
	} else if !bytes.Equal(b, data) {
		t.Errorf("got %x, want %x", b, data)
	}
}
