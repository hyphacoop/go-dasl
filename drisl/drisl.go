/*
Package drisl is an implementation of DRISL, the CBOR flavor from DASL.

https://dasl.ing/drisl.html
*/
package drisl

import (
	"crypto/sha256"
	"errors"
	"io"
	"math"
	"reflect"

	"github.com/hyphacoop/cbor/v2"
	"github.com/hyphacoop/go-dasl/cid"
)

var (
	drislDecMode DecMode
	validDecMode cbor.DecMode // for Valid
	drislEncMode EncMode
	cidTag       cbor.TagSet // For decoding and encoding
	rawCidTag    cbor.TagSet // For decoding with UseRawCid
	encRawCidTag cbor.TagSet // For encoding with AllowRawCid
	svr          *cbor.SimpleValueRegistry
	svrUndefined *cbor.SimpleValueRegistry
)

// CidTagNumber is the number of the tag used to encode a CID in CBOR.
const CidTagNumber = 42

func newCidTagSet(contentType reflect.Type, validate func([]byte) error) cbor.TagSet {
	tags := cbor.NewTagSet()
	err := tags.Add(
		cbor.TagOptions{
			EncTag:   cbor.EncTagRequired,
			DecTag:   cbor.DecTagRequired,
			Validate: validate,
		},
		contentType,
		CidTagNumber,
	)
	if err != nil {
		panic(err)
	}
	return tags
}

// cidTagBytes returns the binary CID from the encoded content of a CID tag.
// It only checks how the CID is stored, not the CID itself.
func cidTagBytes(content []byte) ([]byte, error) {
	const (
		majorTypeMask       = 0b111_00000
		majorTypeByteString = 0b010_00000
	)
	if content[0]&majorTypeMask != majorTypeByteString {
		return nil, errors.New("invalid cid: tag content is not a byte string")
	}
	// The content is known to be well-formed, so only the size of the length is needed
	headLen := 1
	if info := content[0] &^ majorTypeMask; info >= 24 {
		headLen += 1 << (info - 24)
	}
	data := content[headLen:]
	if len(data) == 0 || data[0] != 0x00 {
		return nil, errors.New("invalid cid: tag content doesn't start with 0x00")
	}
	return data[1:], nil
}

func validateCidTag(content []byte) error {
	b, err := cidTagBytes(content)
	if err != nil {
		return err
	}
	_, err = cid.NewCidFromBytes(b)
	return err
}

func validateRawCidTag(content []byte) error {
	_, err := cidTagBytes(content)
	return err
}

func init() {
	cidTag = newCidTagSet(reflect.TypeOf(cid.Cid{}), validateCidTag)
	rawCidTag = newCidTagSet(reflect.TypeOf(cid.RawCid{}), validateRawCidTag)
	encRawCidTag = newCidTagSet(reflect.TypeOf(cid.Cid{}), validateRawCidTag)

	svr = cbor.NewSimpleValueRegistryStrict()
	svrUndefined = cbor.NewSimpleValueRegistryStrictUndefined()

	var err error
	drislDecMode, err = DecOptions{}.DecMode()
	if err != nil {
		panic(err)
	}
	dm, err := DecOptions{
		MaxNestedLevels:  65535,
		MaxArrayElements: math.MaxInt32,
		MaxMapPairs:      math.MaxInt32,
	}.DecMode()
	if err != nil {
		panic(err)
	}
	validDecMode = dm.(cbor.DecMode)
	drislEncMode, err = EncOptions{}.EncMode()
	if err != nil {
		panic(err)
	}
}

// Marshal returns the DRISL encoding of v using default encoding options.
// See EncOptions for encoding options.
//
// Marshal uses the following encoding rules:
//
// If value implements the Marshaler interface, Marshal calls its
// MarshalCBOR method. Invalid DRISL will still be rejected.
//
// If value implements encoding.BinaryMarshaler, Marhsal calls its
// MarshalBinary method and encode it as CBOR byte string.
//
// Boolean values encode as CBOR booleans (type 7).
//
// Positive integer values encode as CBOR positive integers (type 0).
//
// Negative integer values encode as CBOR negative integers (type 1).
//
// Floating point values encode as CBOR floating points (type 7).
// They are always 64 bits wide, even if a float32 type is used.
//
// String values encode as CBOR text strings (type 3).
//
// []byte values encode as CBOR byte strings (type 2).
//
// Array and slice values encode as CBOR arrays (type 4).
//
// Map values encode as CBOR maps (type 5).
//
// Struct values encode as CBOR maps (type 5).  Each exported struct field
// becomes a pair with field name encoded as CBOR text string (type 3) and
// field value encoded based on its type.
// See struct tag option "toarray" for special field "_" to encode struct values as
// CBOR array (type 4).
//
// Marshal supports format string stored under the "cbor" key in the struct
// field's tag.  CBOR format string can specify the name of the field,
// "omitempty", "omitzero", and special case "-" for
// field omission. If "cbor" key is absent, Marshal uses "json" key.
// When using the "json" key, the "omitzero" option is honored when building
// with Go 1.24+ to match stdlib encoding/json behavior.
//
// Special struct field "_" is used to specify struct level options, such as
// "toarray". "toarray" option enables Go struct to be encoded as CBOR array.
// "omitempty" and "omitzero" are disabled by "toarray" to ensure that the
// same number of elements are encoded every time.
//
// Anonymous struct fields are marshaled as if their exported fields
// were fields in the outer struct.  Marshal follows the same struct fields
// visibility rules used by JSON encoding package.
//
// time.Time encode as RFC3339 strings with nanosecond precision by default.
//
// big.Int values encode as CBOR integers (type 0 and 1) if values fit.
// Otherwise, an error is returned.
//
// Pointer values encode as the value pointed to.
//
// Interface values encode as the value stored in the interface.
//
// Nil slice/map/pointer/interface values encode as CBOR nulls (type 7).
//
// Values of other types cannot be encoded in CBOR.  Attempting
// to encode such a value causes Marshal to return an UnsupportedTypeError.
func Marshal(v any) ([]byte, error) {
	return drislEncMode.Marshal(v)
}

// NewEncoder returns a new encoder that writes to w using the default encoding options.
//
// That encoder has methods for creating indefinite length items, but they will
// all return an error because indefinite items are disabled in DRISL.
func NewEncoder(w io.Writer) *cbor.Encoder {
	return drislEncMode.NewEncoder(w)
}

// Unmarshal parses the DRISL-encoded data into the value pointed to by v
// using default decoding options.  If v is nil, not a pointer, or
// a nil pointer, Unmarshal returns an error.
//
// To unmarshal DRISL into a value implementing the Unmarshaler interface,
// Unmarshal calls that value's UnmarshalCBOR method with a valid
// CBOR value.
//
// To unmarshal CBOR byte string into a value implementing the
// encoding.BinaryUnmarshaler interface, Unmarshal calls that value's
// UnmarshalBinary method with decoded CBOR byte string.
//
// To unmarshal DRISL into a pointer, Unmarshal sets the pointer to nil
// if data is null (0xf6).  Otherwise, Unmarshal
// unmarshals into the value pointed to by the pointer.  If the
// pointer is nil, Unmarshal creates a new value for it to point to.
//
// To unmarshal DRISL into an empty interface value, Unmarshal uses the
// following rules:
//
//	CBOR booleans decode to bool.
//	CBOR positive integers decode to uint64.
//	CBOR negative integers decode to int64 (big.Int if value overflows).
//	CBOR floating points decode to float64.
//	CBOR byte strings decode to []byte.
//	CBOR text strings decode to string.
//	CBOR arrays decode to []interface{}.
//	CBOR maps decode to map[string]interface{}.
//	CBOR null values decode to nil.
//
// To unmarshal a CBOR array into a slice, Unmarshal allocates a new slice
// if the CBOR array is empty or slice capacity is less than CBOR array length.
// Otherwise Unmarshal overwrites existing elements, and sets slice length
// to CBOR array length.
//
// To unmarshal a CBOR array into a Go array, Unmarshal decodes CBOR array
// elements into Go array elements.  If the Go array is smaller than the
// CBOR array, the extra CBOR array elements are discarded.  If the CBOR
// array is smaller than the Go array, the extra Go array elements are
// set to zero values.
//
// To unmarshal a CBOR array into a struct, struct must have a special field "_"
// with struct tag `cbor:",toarray"`.  Go array elements are decoded into struct
// fields.  Any "omitempty" struct field tag option is ignored in this case.
//
// To unmarshal a CBOR map into a map, Unmarshal allocates a new map only if the
// map is nil.  Otherwise Unmarshal reuses the existing map and keeps existing
// entries.  Unmarshal stores key-value pairs from the CBOR map into Go map.
//
// To unmarshal a CBOR map into a struct, Unmarshal matches CBOR map keys to the
// keys in the following priority:
//
//  1. "cbor" key in struct field tag,
//  2. "json" key in struct field tag,
//  3. struct field name.
//
// Unmarshal tries an exact match for field name, then a case-insensitive match.
// Map key-value pairs without corresponding struct fields are ignored.
//
// To unmarshal a CBOR text string into a time.Time value, Unmarshal parses text
// string formatted in RFC3339.  To unmarshal a CBOR integer/float into a
// time.Time value, Unmarshal creates an unix time with integer/float as seconds
// and fractional seconds since January 1, 1970 UTC. As a special case, Infinite
// and NaN float values decode to time.Time's zero value.
//
// To unmarshal CBOR null (0xf6) values into a
// slice/map/pointer, Unmarshal sets Go value to nil.  Because null is often
// used to mean "not present", unmarshaling CBOR null value
// into any other Go type has no effect and returns no error.
//
// Unmarshal returns ExtraneousDataError error (without decoding into v)
// if there are any remaining bytes following the first valid CBOR data item.
func Unmarshal(data []byte, v any) error {
	return drislDecMode.Unmarshal(data, v)
}

// NewDecoder returns a new decoder that reads and decodes from r using the default decoding options.
//
// Use this to decode streams of concatenated DRISL items. For single DRISL items
// (even those stored in an io.Reader), read the data into a byte slice and use Unmarshal.
// Unmarshal will not ignore if extra data has been incorrectly appended to the data item.
func NewDecoder(r io.Reader) *cbor.Decoder {
	return drislDecMode.NewDecoder(r)
}

// Valid reports whether data is a single valid DRISL item, with no extra data after it.
// It doesn't decode the data, so it's faster than Unmarshal.
//
// The limits in DecOptions aren't part of DRISL, so Valid uses the highest ones possible. This
// means Unmarshal can still reject valid data for being too large or too deeply nested. Data
// with more than 65535 nested levels is always reported as invalid.
//
// To validate using specific options, or to get an error, Unmarshal into a RawMessage.
func Valid(data []byte) bool {
	return validDecMode.Wellformed(data) == nil
}

// DecOptions specifies decoding options.
type DecOptions struct {
	// MaxNestedLevels specifies the max nested levels allowed for any combination of CBOR array, maps, and tags.
	// Default is 32 levels and it can be set to [4, 65535]. Note that higher maximum levels of nesting can
	// require larger amounts of stack to deserialize. Don't increase this higher than you require.
	MaxNestedLevels int

	// MaxArrayElements specifies the max number of elements for CBOR arrays.
	// Default is 128*1024=131072 and it can be set to [16, 2147483647]
	MaxArrayElements int

	// MaxMapPairs specifies the max number of key-value pairs for CBOR maps.
	// Default is 128*1024=131072 and it can be set to [16, 2147483647]
	MaxMapPairs int

	// Int64RangeOnly reduces the range of valid integers when decoding to the range
	// supported by the int64 type: [-(2^63), 2^63-1].
	Int64RangeOnly bool

	// AllowUndefined accepts CBOR's 'undefined' simple value when decoding, silently
	// turning it into Go's nil.
	AllowUndefined bool

	// UseRawCid decodes CIDs into cid.RawCid instead of cid.Cid. This means CIDs will
	// not be validated as strict DASL CIDs. This can be useful if you are decoding
	// a document from the IPFS ecosystem.
	UseRawCid bool

	// NoFloats disallows floats entirely.
	NoFloats bool

	// DisallowUnknownFields causes an error to be returned when the destination
	// is a Go struct which doesn't have a field matching a key in the provided CBOR map.
	DisallowUnknownFields bool

	// CaseSensitiveFields only matches map keys to Go struct fields when the name is
	// exactly equal. By default a case-insensitive match is used as a fallback.
	CaseSensitiveFields bool
}

// DecMode is the main interface for decoding.
type DecMode interface {
	// Unmarshal parses the CBOR-encoded data into the value pointed to by v
	// using the decoding mode.  If v is nil, not a pointer, or a nil pointer,
	// Unmarshal returns an error.
	//
	// See the documentation for Unmarshal for details.
	Unmarshal(data []byte, v any) error

	// NewDecoder returns a new decoder that reads from r.
	//
	// Use this to decode streams of concatenated DRISL items. For single DRISL items
	// (even those stored in an io.Reader), read the data into a byte slice and use Unmarshal.
	// Unmarshal will not ignore if extra data has been incorrectly appended to the data item.
	NewDecoder(r io.Reader) *cbor.Decoder
}

// DecMode returns a DecMode to decode with the given options.
func (opts DecOptions) DecMode() (DecMode, error) {
	thisSvr := svr
	if opts.AllowUndefined {
		thisSvr = svrUndefined
	}
	extra := cbor.ExtraDecErrorNone
	if opts.DisallowUnknownFields {
		extra = cbor.ExtraDecErrorUnknownField
	}
	fieldMatching := cbor.FieldNameMatchingPreferCaseSensitive
	if opts.CaseSensitiveFields {
		fieldMatching = cbor.FieldNameMatchingCaseSensitive
	}
	do := cbor.DecOptions{
		// All these options combine to form valid DRISL decoding.
		DupMapKey:          cbor.DupMapKeyEnforcedAPF,
		IndefLength:        cbor.IndefLengthForbidden,
		DefaultMapType:     reflect.TypeOf(map[string]any{}),
		MapKeyByteString:   cbor.MapKeyByteStringForbidden,
		SimpleValues:       thisSvr,
		NaN:                cbor.NaNDecodeForbidden,
		Inf:                cbor.InfDecodeForbidden,
		BignumTag:          cbor.BignumTagForbidden,
		Float64Only:        true,
		TagsMd:             cbor.TagsLimited,
		EnforceIntPrefEnc:  true,
		MapKeyTypeStrict:   true,
		DisableKeyAsInt:    true,
		EnforceSort:        true,
		KeepFloatPrecision: true,
		MaxNestedLevels:    opts.MaxNestedLevels,
		MaxArrayElements:   opts.MaxArrayElements,
		MaxMapPairs:        opts.MaxMapPairs,
		Int64RangeOnly:     opts.Int64RangeOnly,
		NoFloats:           opts.NoFloats,
		NoNegativeZero:     true,
		EnforceUTF8:        true,
		ExtraReturnErrors:  extra,
		FieldNameMatching:  fieldMatching,
	}
	if opts.UseRawCid {
		return do.DecModeWithSharedTags(rawCidTag)
	}
	return do.DecModeWithSharedTags(cidTag)
}

// TimeMode specifies how to encode time.Time values
type TimeMode int

// I use a custom type instead of cbor.TimeMode so that I can change the order and
// make TimeRFC3339Nano the default because I think it's obviously a better choice.

const (
	// TimeRFC3339Nano causes time.Time to encode to a CBOR string with content
	// representing the time using 1-nanosecond precision in RFC3339 format.  If the time.Time has a
	// non-UTC timezone then a "localtime - UTC" numeric offset will be included as specified in RFC3339.
	// NOTE: User applications can avoid including the RFC3339 numeric offset by:
	// - providing a time.Time value set to UTC, or
	// - using the TimeUnix, TimeUnixMicro, or TimeUnixDynamic option instead of TimeRFC3339Nano.
	//
	// This is the default.
	TimeRFC3339Nano TimeMode = iota

	// TimeUnix causes time.Time to encode to a CBOR integer with content
	// representing seconds elapsed (with 1-second precision) since UNIX Epoch UTC.
	// The TimeUnix option is location independent and has a clear precision guarantee.
	TimeUnix

	// TimeUnixMicro causes time.Time to encode to a CBOR float with content
	// representing seconds elapsed (with up to 1-microsecond precision) since UNIX Epoch UTC.
	// NOTE: The floating point content is encoded to the shortest floating-point encoding that preserves
	// the 64-bit floating point value. I.e., the floating point encoding can be IEEE 764:
	// binary64, binary32, or binary16 depending on the content's value.
	TimeUnixMicro

	// TimeUnixDynamic causes time.Time to encode to a CBOR item with either an integer content or
	// a floating point content, depending on the content's value.  This option is equivalent to dynamically
	// choosing TimeUnix if time.Time doesn't have fractional seconds, and using TimeUnixMicro if time.Time
	// has fractional seconds.
	TimeUnixDynamic

	// TimeRFC3339 causes time.Time to encode to a CBOR string with content
	// representing the time using 1-second precision in RFC3339 format.  If the time.Time has a
	// non-UTC timezone then a "localtime - UTC" numeric offset will be included as specified in RFC3339.
	// NOTE: User applications can avoid including the RFC3339 numeric offset by:
	// - providing a time.Time value set to UTC, or
	// - using the TimeUnix, TimeUnixMicro, or TimeUnixDynamic option instead of TimeRFC3339.
	TimeRFC3339

	// TimeModeReject returns an UnsupportedTypeError instead of marshaling a time.Time.
	TimeModeReject
)

func (tm TimeMode) toCborTimeMode() cbor.TimeMode {
	switch tm {
	case TimeRFC3339Nano:
		return cbor.TimeRFC3339Nano
	case TimeUnix:
		return cbor.TimeUnix
	case TimeUnixMicro:
		return cbor.TimeUnixMicro
	case TimeUnixDynamic:
		return cbor.TimeUnixDynamic
	case TimeRFC3339:
		return cbor.TimeRFC3339
	case TimeModeReject:
		return cbor.TimeModeReject
	default:
		// Shouldn't be here
		return cbor.TimeRFC3339Nano
	}
}

// EncOptions specifies encoding options.
type EncOptions struct {
	// Time specifies how to encode time.Time.
	// Note the default is RFC3339 string with nanosecond precision.
	Time TimeMode

	// Int64RangeOnly reduces the range of valid integers when encoding to the range
	// supported by the int64 type: [-(2^63), 2^63-1]
	Int64RangeOnly bool

	// NoFloats disallows floats entirely.
	NoFloats bool

	// SkipUTF8Check allows encoding text strings that aren't valid UTF-8. This makes encoding
	// faster, mostly for non-ASCII text. Invalid UTF-8 is invalid DRISL and can't be decoded by
	// this package, so only use this if your strings are known to be valid.
	SkipUTF8Check bool

	// AllowRawCid allows encoding CIDs that aren't valid DASL CIDs, by using cid.RawCid or
	// already encoded data. This can be useful if you are encoding a document for the IPFS
	// ecosystem. The result isn't valid DRISL, and can only be decoded with
	// DecOptions.UseRawCid.
	AllowRawCid bool
}

// EncMode is the main interface for encoding.
type EncMode interface {
	Marshal(v any) ([]byte, error)

	// NewEncoder returns a new encoder that writes to w.
	//
	// That encoder has methods for creating indefinite length items, but they will
	// all return an error because indefinite items are disabled in DRISL.
	NewEncoder(w io.Writer) *cbor.Encoder
}

// EncMode returns an EncMode to encode with the given options.
func (opts EncOptions) EncMode() (EncMode, error) {
	eo := cbor.EncOptions{
		// All these options combine to form valid DRISL encoding.
		Sort:             cbor.SortBytewiseLexical,
		ShortestFloat:    cbor.ShortestFloatNone,
		NaNConvert:       cbor.NaNConvertReject,
		InfConvert:       cbor.InfConvertReject,
		BigIntConvert:    cbor.BigIntConvertOnly,
		Time:             opts.Time.toCborTimeMode(),
		TimeTag:          cbor.EncTagNone,
		IndefLength:      cbor.IndefLengthForbidden,
		MapKeyStringOnly: true,
		SimpleValues:     svr,
		Float64Only:      true,
		DisableKeyAsInt:  true,
		TagsMd:           cbor.TagsLimited,
		Int64RangeOnly:   opts.Int64RangeOnly,
		NoFloats:         opts.NoFloats,
		NoNegativeZero:   true,
		EnforceUTF8:      !opts.SkipUTF8Check,
		// I think this is more intuitive
		OmitEmpty: cbor.OmitEmptyGoValue,
	}
	if opts.AllowRawCid {
		return eo.EncModeWithSharedTags(encRawCidTag)
	}
	return eo.EncModeWithSharedTags(cidTag)
}

// Marshaler is the interface implemented by types that can marshal themselves
// into valid CBOR.
//
// If the CBOR is not DRISL-compliant it will be rejected. drisl.Marshal should
// be used to get output for this function.
type Marshaler interface {
	MarshalCBOR() ([]byte, error)
}

// Unmarshaler is the interface implemented by types that wish to unmarshal
// CBOR data themselves. The input is a valid CBOR value. UnmarshalCBOR
// must copy the CBOR data if it needs to use it after returning.
//
// Only DRISL-compliant CBOR will be provided to this function. drisl.Unmarshal
// should be used to decode it.
type Unmarshaler interface {
	UnmarshalCBOR([]byte) error
}

// CidForValue calculates the DRISL SHA-256 CID for the given Go value.
// This is achieved by marshalling it into DRISL and then hashing those bytes.
// An error is returned if the value could not be marshalled.
func CidForValue(v any) (cid.Cid, error) {
	b, err := Marshal(v)
	if err != nil {
		return cid.Cid{}, err
	}
	digest := sha256.Sum256(b)
	return cid.NewCidFromInfo(cid.CodecDrisl, cid.HashTypeSha256, digest)
}

// RawMessage is a raw encoded DRISL value.
// The underlying type is []byte.
//
// Like json.RawMessage, the RawMessage type can be used to delay DRISL
// decoding or precompute DRISL encoding.
type RawMessage = cbor.RawMessage
