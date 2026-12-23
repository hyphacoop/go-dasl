package cid_test

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/hyphacoop/go-dasl/cid"
)

// More CID tests are in drisl_test.go

var (
	cidStr    = "bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4"
	cidBytes  = hexDecode("01551220adee2e8fb5459c9bcf07d7d78d1183bf40a7f60f57a54a19194801c9a27ead87")
	cidDigest = *(*[32]byte)(hexDecode("adee2e8fb5459c9bcf07d7d78d1183bf40a7f60f57a54a19194801c9a27ead87"))
	cidCid    = MustCid(cidStr)
)

func MustCid(s string) cid.Cid {
	c, err := cid.NewCidFromString(s)
	if err != nil {
		panic(err)
	}
	return c
}

func hexDecode(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

func TestNewCidFromString(t *testing.T) {
	c, err := cid.NewCidFromString(cidStr)
	if err != nil {
		t.Fatal(err)
	}
	if c.String() != cidStr {
		t.Fatalf("want %s, got %s", cidStr, c.String())
	}
	if !bytes.Equal(c.Bytes()[:], cidBytes) {
		t.Fatalf("want %x, got %x", cidBytes, c.Bytes())
	}
}

func TestNewCidFromBytes(t *testing.T) {
	c, err := cid.NewCidFromBytes(cidBytes)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(c.Bytes(), cidBytes) {
		t.Fatalf("want %x, got %x", cidBytes, c.Bytes())
	}
	if c.String() != cidStr {
		t.Fatalf("want %s, got %s", cidStr, c.String())
	}
}

func TestCidWithInvalidMultibase(t *testing.T) {
	s := "zb2rhiMENf9e7DtGrsW46yLSw743GN1T6g7QFjUvXCxmvNnSr"
	c, err := cid.NewCidFromString(s)
	if err == nil {
		t.Fatalf("invalid CID was parsed from string: %v", c)
	}
	t.Log(err)
}

func TestNewCidFromReader(t *testing.T) {
	r := bytes.NewReader(append(cidBytes, []byte("foobar")...))
	c, err := cid.NewCidFromReader(r)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(c.Bytes(), cidBytes) {
		t.Fatalf("want %x, got %x", cidBytes, c.Bytes())
	}
	if b, _ := r.ReadByte(); b != 'f' {
		t.Fatalf("can't read later data")
	}
}

func TestNewCidFromReader2(t *testing.T) {
	f, err := os.Open("testdata/cid_file")
	if err != nil {
		panic(err)
	}
	defer f.Close()
	br := bufio.NewReader(f)
	c, err := cid.NewCidFromReader(br)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(c.Bytes(), cidBytes) {
		t.Fatalf("want %x, got %x", cidBytes, c.Bytes())
	}
	trailer, err := io.ReadAll(br)
	if err != nil {
		t.Fatalf("can't read later data, got error: %v", err)
	}
	if !bytes.Equal(trailer, []byte("foobar")) {
		t.Fatalf("trailing data: want %x got %x", []byte("foobar"), trailer)
	}
}

func TestNewCidFromInfo(t *testing.T) {
	c, err := cid.NewCidFromInfo(cid.CodecRaw, cid.HashTypeSha256, cidDigest)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(c.Bytes(), cidBytes) {
		t.Fatalf("want %x, got %x", cidBytes, c.Bytes())
	}
}

func TestDigest(t *testing.T) {
	digest := cidCid.Digest()
	if digest != cidDigest {
		t.Errorf(".Digest() = %x, want %x", cidCid.Digest(), cidDigest)
	}
}

func TestEmptyCid(t *testing.T) {
	if !bytes.Equal(cid.EmptyCid.Bytes()[:], hexDecode("01551220e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855")) {
		t.Errorf("EmptyCid has bad data")
	}
}

func TestUnmarshalText(t *testing.T) {
	var c cid.Cid
	err := c.UnmarshalText([]byte(cidStr))
	if err != nil {
		t.Error(err)
	} else if c.String() != cidStr {
		t.Fatalf("want %s, got %s", cidStr, c.String())
	}
}

func TestBinary(t *testing.T) {
	b, _ := cidCid.MarshalBinary()
	b2, _ := cidCid.AppendBinary(nil)
	if !bytes.Equal(b, b2) {
		t.Errorf("MarshalBinary and AppendBinary are not equal: %x - %x", b, b2)
	}
}

func TestJson(t *testing.T) {
	j, err := json.Marshal(cidCid)
	if err != nil {
		t.Fatal(err)
	}
	if string(j) != `{"$link":"bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4"}` {
		t.Fatalf("bad json: %s", j)
	}
}

func TestMarshalJSON(t *testing.T) {
	j, _ := cidCid.MarshalJSON()
	t.Log(string(j))
	if len(j) != cap(j) {
		t.Fatalf("len %d, cap %d", len(j), cap(j))
	}
}

func TestUnmarshalJSON(t *testing.T) {
	jsonData := `{"$link":"bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4"}`
	var c cid.Cid
	err := json.Unmarshal([]byte(jsonData), &c)
	if err != nil {
		t.Fatal(err)
	}
	if c.String() != cidStr {
		t.Fatalf("want %s, got %s", cidStr, c.String())
	}

	// Test with missing $link field
	invalidJSON := `{"other":"value"}`
	var c2 cid.Cid
	err = json.Unmarshal([]byte(invalidJSON), &c2)
	if err == nil {
		t.Fatal("expected error for missing $link field")
	}

	// Test with invalid CID
	invalidCidJSON := `{"$link":"invalid-cid"}`
	var c3 cid.Cid
	err = json.Unmarshal([]byte(invalidCidJSON), &c3)
	if err == nil {
		t.Fatal("expected error for invalid CID")
	}
}

func TestDefined(t *testing.T) {
	var c cid.Cid
	if c.Defined() {
		t.Errorf("Defined = true for zero value Cid")
	}
	if _, err := c.MarshalCBOR(); err == nil {
		t.Errorf("MarshalCBOR succeeded for zero value Cid")
	}
	if _, err := c.MarshalJSON(); err == nil {
		t.Errorf("MarshalJSON succeeded for zero value Cid")
	}
	if _, err := c.MarshalText(); err == nil {
		t.Errorf("MarshalText succeeded for zero value Cid")
	}
	if _, err := c.MarshalBinary(); err == nil {
		t.Errorf("MarshalBinary succeeded for zero value Cid")
	}
}

func TestVerifyBytes(t *testing.T) {
	if !cid.HashBytes([]byte("foo")).VerifyBytes([]byte("foo")) {
		t.Errorf("HashBytes -> VerifyBytes is broken")
	}
}

func TestErrors(t *testing.T) {
	var fce *cid.ForbiddenCidError

	_, err := cid.NewCidFromString("")
	if !errors.As(err, &fce) {
		t.Fatalf("expected ForbiddenCidError for empty string")
	}
	_, err = cid.NewCidFromString("bafkreifn5yxi7nkftsn46b6x26grda57ict7md2x..................")
	if !errors.As(err, &fce) {
		t.Fatalf("expected ForbiddenCidError for non-base32 data")
	}
	_, err = cid.NewCidFromString("88fkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4")
	if !errors.As(err, &fce) {
		t.Fatalf("expected ForbiddenCidError for unexpected prefix")
	}
}
