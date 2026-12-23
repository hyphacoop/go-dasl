package drisl_test

import (
	"bytes"
	"encoding/hex"
	"math"
	"math/big"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/hyphacoop/cbor/v2"
	"github.com/hyphacoop/go-dasl/cid"
	"github.com/hyphacoop/go-dasl/drisl"
	"pgregory.net/rapid"
)

func seeds() [][]byte {
	b, err := os.ReadFile("testdata/fuzz/cbor_seeds")
	if err != nil {
		panic(err)
	}
	hexSeeds := bytes.Split(b, []byte("\n"))
	seeds := make([][]byte, len(hexSeeds))
	for i, hs := range hexSeeds {
		seeds[i] = make([]byte, hex.DecodedLen(len(hs)))
		hex.Decode(seeds[i], hs)
	}
	return seeds
}

func FuzzUnmarshal(f *testing.F) {
	for _, seed := range seeds() {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, val []byte) {
		var v any
		err := drisl.Unmarshal(val, &v)
		// Valid doesn't have the same limits
		if valid := drisl.Valid(val); valid != (err == nil) &&
			(err == nil || !strings.HasPrefix(err.Error(), "cbor: exceeded max")) {
			t.Errorf("Valid: %v | Unmarshal: %v", valid, err)
		}
		if err == nil {
			result, err := drisl.Marshal(v)
			if err != nil {
				t.Errorf("Example %x produced marshaling error %v", val, err)
			} else if !bytes.Equal(result, val) {
				t.Errorf("got %x, want %x", result, val)
			}
		}
	})
}

// Make sure Decoder performs the same as Unmarshal
func FuzzDecoder(f *testing.F) {
	for _, seed := range seeds() {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, val []byte) {
		var v any
		decoder := drisl.NewDecoder(bytes.NewReader(val))
		err := decoder.Decode(&v)
		if err == nil && decoder.NumBytesRead() == len(val) {
			// No error and it wasn't an extra data test, just one cbor value
			// So marshal can match it
			result, err := drisl.Marshal(v)
			if err != nil {
				t.Errorf("Example %x produced marshaling error %v", val, err)
			} else if !bytes.Equal(result, val) {
				t.Errorf("got %x, want %x", result, val)
			}
		} else if err != nil {
			// Make sure it's a normal error unmarshal would also have
			err2 := drisl.Unmarshal(val, &v)
			if err2 == nil {
				t.Errorf("Decode: %v | Unmarshal: nil", err)
			}
		}
	})
}

type marshaler struct{ val []byte }

func (m marshaler) MarshalCBOR() ([]byte, error) {
	return m.val, nil
}

// FuzzMarshaler tests that cbor.Marshaler won't be accepted by drisl.Marshal unless it
// outputs valid DRISL.
func FuzzMarshaler(f *testing.F) {
	for _, seed := range seeds() {
		f.Add(seed)
	}
	// Marshalers are allowed to output non-DASL CIDs, like cid.RawCid does
	dec, err := drisl.DecOptions{UseRawCid: true}.DecMode()
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, val []byte) {
		b, err := drisl.Marshal(marshaler{val})
		var v any
		if err == nil {
			err = dec.Unmarshal(b, &v)
			// Marshaler is allowed to output things that are too large for the default
			// unmarshaller. That's not invalid by any spec.
			if err != nil && !strings.HasPrefix(err.Error(), "cbor: exceeded max") {
				t.Errorf("Marshal produced invalid DRISL: %x -> %x -> %v", val, b, err)
			} else if !bytes.Equal(b, val) {
				t.Errorf("Marshal changed input: %x -> %x", val, b)
			}
		}
	})
}

type unmarshaler struct {
	t   *testing.T
	val []byte
}

func (u *unmarshaler) UnmarshalCBOR([]byte) error {
	u.t.Errorf("invalid data hit unmarshaler: %x", u.val)
	return nil
}

// FuzzUnmarshaler tests that cbor.Unmarshaler won't be called for invalid DRISL.
func FuzzUnmarshaler(f *testing.F) {
	for _, seed := range seeds() {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, val []byte) {
		var v any
		err := drisl.Unmarshal(val, &v)
		if err == nil {
			// Valid so ignore
			return
		}
		u := unmarshaler{t, val}
		drisl.Unmarshal(val, &u)
		t.Logf("first unmarshal error: %v", err)
		// If UnmarshalCBOR gets called the test will fail
	})
}

const (
	// Limits for generated values. Without them the values are often huge, and very
	// few of them can be tested.
	maxTreeDepth = 3
	maxTreeItems = 5
)

// treeGenerator generates maps with only valid values. The depth is how many more levels of
// maps can be inside of it.
func treeGenerator(depth int) *rapid.Generator[map[string]any] {
	terminatorGens := []*rapid.Generator[any]{
		rapid.Bool().AsAny(),
		rapid.String().AsAny(),
		rapid.Float64().Filter(notNegativeZero[float64]).AsAny(),
		rapid.Float32().Filter(notNegativeZero[float32]).AsAny(),
		rapid.Byte().AsAny(),
		rapid.Int8().AsAny(),
		rapid.Int16().AsAny(),
		rapid.Int32().AsAny(),
		rapid.Int64().AsAny(),
		rapid.Int().AsAny(),
		rapid.Uint8().AsAny(),
		rapid.Uint16().AsAny(),
		rapid.Uint32().AsAny(),
		rapid.Uint64().AsAny(),
		rapid.Uint().AsAny(),
		rapid.Rune().AsAny(),
		rapid.Custom(func(t *rapid.T) cid.Cid {
			return cid.HashBytes(rapid.SliceOfN(rapid.Byte(), 0, 4).Draw(t, "cid"))
		}).AsAny(),
	}
	generators := []*rapid.Generator[any]{}
	for _, terminator := range terminatorGens {
		sliceGen := rapid.SliceOfN(terminator, 0, maxTreeItems)
		generators = append(generators, terminator, sliceGen.AsAny())
	}
	if depth > 0 {
		subtree := treeGenerator(depth - 1)
		generators = append(generators,
			subtree.AsAny(),
			rapid.SliceOfN(subtree, 0, maxTreeItems).AsAny(),
		)
	}
	return rapid.MapOfN(rapid.String(), rapid.OneOf(generators...), 0, maxTreeItems)
}

func FuzzMarshal(f *testing.F) {
	treeGen := treeGenerator(maxTreeDepth)
	f.Fuzz(rapid.MakeFuzz(func(t *rapid.T) {
		value := treeGen.Draw(t, "value")
		bz, err := drisl.Marshal(value)
		if err == nil {
			unmarshaled := map[string]any{}
			err := drisl.Unmarshal(bz, &unmarshaled)
			if err != nil {
				if strings.HasPrefix(err.Error(), "cbor: exceeded max") {
					// This error is okay
					return
				}
				t.Errorf("Struct %+v produced unmarshal error %v", value, err)
			} else if !deepEqualWithNumericConversion(value, unmarshaled) {
				t.Errorf("Expected %#v got %#v, (bz: %x)", value, unmarshaled, bz)
			}
		} else {
			t.Errorf("struct %+v couldn't be marshalled: %v", value, err)
		}
	}))
}

// deepEqualWithNumericConversion compares two values with special handling for integer/float types
func deepEqualWithNumericConversion(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}

	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)

	// Handle integer conversions
	if isInteger(va) && isInteger(vb) {
		return integerEqual(va, vb)
	}
	// Floats
	if isFloat(va) && isFloat(vb) {
		return floatEqual(va, vb)
	}

	// Handle slices recursively
	if va.Kind() == reflect.Slice && vb.Kind() == reflect.Slice {
		if va.Len() != vb.Len() {
			return false
		}
		for i := 0; i < va.Len(); i++ {
			if !deepEqualWithNumericConversion(va.Index(i).Interface(), vb.Index(i).Interface()) {
				return false
			}
		}
		return true
	}

	// Handle maps recursively
	if va.Kind() == reflect.Map && vb.Kind() == reflect.Map {
		if va.Len() != vb.Len() {
			return false
		}
		for _, key := range va.MapKeys() {
			aVal := va.MapIndex(key)
			bVal := vb.MapIndex(key)
			if !bVal.IsValid() {
				return false
			}
			if !deepEqualWithNumericConversion(aVal.Interface(), bVal.Interface()) {
				return false
			}
		}
		return true
	}

	// For all other types use standard reflection comparison
	return reflect.DeepEqual(a, b)
}

func isInteger(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return true
	}
	return false
}

func isFloat(v reflect.Value) bool {
	return v.Kind() == reflect.Float32 || v.Kind() == reflect.Float64
}

func integerEqual(a, b reflect.Value) bool {
	// Convert both to int64 for comparison, handling signed/unsigned conversions
	aInt, aOk := toInt(a)
	bInt, bOk := toInt(b)
	if !aOk || !bOk {
		return false
	}
	return aInt.Cmp(bInt) == 0
}

func floatEqual(a, b reflect.Value) bool {
	return a.Float() == b.Float()
}

func toInt(v reflect.Value) (*big.Int, bool) {
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return big.NewInt(v.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		var i big.Int
		return i.SetUint64(v.Uint()), true
	}
	return nil, false
}

// notNegativeZero filters out -0.0, which is forbidden in DRISL.
func notNegativeZero[T float32 | float64](f T) bool {
	return f != 0 || !math.Signbit(float64(f))
}

// marshalerKey is a map key that can encode to anything.
type marshalerKey string

func (k marshalerKey) MarshalCBOR() ([]byte, error) {
	return []byte(k), nil
}

type structWithUnknown struct {
	A       any            `cbor:"a,omitempty"`
	B       any            `cbor:"b"`
	Unknown map[string]any `cbor:",unknown"`
}

// uncheckedGenerator generates values that might not be possible to encode as DRISL.
// The depth is how many more levels of values can be inside of it.
func uncheckedGenerator(depth int) *rapid.Generator[any] {
	anyBytes := rapid.SliceOfN(rapid.Byte(), 0, 8)
	// Short strings with few options, so that keys are often duplicated
	anyString := rapid.OneOf(
		rapid.SampledFrom([]string{"", "a", "b", "\xff", "ü"}),
		rapid.Map(anyBytes, func(b []byte) string { return string(b) }),
	)
	// Encoded CBOR, that's often almost valid
	encoded := rapid.OneOf(
		rapid.SampledFrom(seeds()),
		rapid.SampledFrom([][]byte{
			{0x01}, {0x61, 'a'}, {0x61, 0xff}, {0x41, 'a'}, {0xd8, 0x2a, 0x40},
			{0xd8, 0x2a, 0x41, 0x00}, {0xa2, 0x61, 'a', 0x00, 0x61, 'a', 0x00},
		}),
		anyBytes,
	)

	generators := []*rapid.Generator[any]{
		rapid.Just[any](nil),
		anyString.AsAny(),
		anyBytes.AsAny(),
		rapid.Int64().AsAny(),
		rapid.Uint64().AsAny(),
		rapid.Float64().AsAny(),
		rapid.SampledFrom([]float64{math.NaN(), math.Inf(1), math.Copysign(0, -1)}).AsAny(),
		rapid.Map(rapid.Byte(), func(b byte) any { return cbor.SimpleValue(b) }),
		rapid.Map(anyString, func(s string) any { return cbor.ByteString(s) }),
		rapid.Map(encoded, func(b []byte) any { return drisl.RawMessage(b) }),
		rapid.Map(encoded, func(b []byte) any { return marshaler{b} }),
		rapid.Map(anyBytes, func(b []byte) any { return cid.RawCid(b) }),
	}
	if depth > 0 {
		value := uncheckedGenerator(depth - 1)
		encodedKey := rapid.Map(encoded, func(b []byte) marshalerKey { return marshalerKey(b) })
		byteKey := rapid.Map(anyString, func(s string) cbor.ByteString { return cbor.ByteString(s) })
		fields := rapid.MapOfN(anyString, value, 0, maxTreeItems)
		generators = append(generators,
			rapid.SliceOfN(value, 0, maxTreeItems).AsAny(),
			fields.AsAny(),
			rapid.MapOfN(encodedKey, value, 0, maxTreeItems).AsAny(),
			rapid.MapOfN(byteKey, value, 0, maxTreeItems).AsAny(),
			rapid.MapOfN(rapid.Int(), value, 0, maxTreeItems).AsAny(),
			rapid.Custom(func(t *rapid.T) any {
				return cbor.Tag{
					Number:  rapid.SampledFrom([]uint64{0, 1, 2, 42, 55799}).Draw(t, "tag number"),
					Content: value.Draw(t, "tag content"),
				}
			}),
			rapid.Custom(func(t *rapid.T) any {
				return structWithUnknown{value.Draw(t, "a"), value.Draw(t, "b"), fields.Draw(t, "unknown")}
			}),
		)
	}
	return rapid.OneOf(generators...)
}

// checkMarshalUnchecked returns a property that Marshal returns either an error or valid
// DRISL, no matter what it's given.
func checkMarshalUnchecked(tb testing.TB) func(*rapid.T) {
	// It's allowed to encode non-DASL CIDs with cid.RawCid
	dec, err := drisl.DecOptions{UseRawCid: true}.DecMode()
	if err != nil {
		tb.Fatal(err)
	}
	gen := uncheckedGenerator(maxTreeDepth)
	return func(t *rapid.T) {
		value := gen.Draw(t, "value")
		b, err := drisl.Marshal(value)
		if err != nil {
			return
		}
		var v any
		err = dec.Unmarshal(b, &v)
		// Marshaler is allowed to output things that are too large for the default
		// unmarshaller. That's not invalid by any spec.
		if err != nil && !strings.HasPrefix(err.Error(), "cbor: exceeded max") {
			t.Fatalf("Marshal produced invalid DRISL: %#v -> %x -> %v", value, b, err)
		}
	}
}

func FuzzMarshalUnchecked(f *testing.F) {
	f.Fuzz(rapid.MakeFuzz(checkMarshalUnchecked(f)))
}

// TestMarshalUnchecked does the same as the fuzz test, but with random values. This is quick
// enough to always run.
func TestMarshalUnchecked(t *testing.T) {
	// Each check is only 100 values by default, which misses rare combinations
	for range 200 {
		rapid.Check(t, checkMarshalUnchecked(t))
	}
}
