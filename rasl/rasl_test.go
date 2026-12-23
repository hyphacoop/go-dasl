package rasl_test

import (
	"net/url"
	"reflect"
	"testing"

	"github.com/hyphacoop/go-dasl/cid"
	"github.com/hyphacoop/go-dasl/rasl"
)

var parseTests = []struct {
	name   string
	in     string
	out    *rasl.URL
	outStr string // Leave blank for equal to in
}{
	{
		"regular",
		"rasl://bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4/?hint=berjon.com&hint=bsky.app",
		&rasl.URL{
			Cid:   cid.MustNewCidFromString("bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4"),
			Hints: []string{"berjon.com", "bsky.app"},
			Path:  "/",
		},
		"",
	}, {
		"no hints",
		"rasl://bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4/",
		&rasl.URL{
			Cid:  cid.MustNewCidFromString("bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4"),
			Path: "/",
		},
		"",
	}, {
		"no hints no path",
		"rasl://bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4",
		&rasl.URL{
			Cid: cid.MustNewCidFromString("bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4"),
		},
		"",
	}, {
		"many hints",
		"rasl://bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4/?hint=berjon.com&hint=1.1.1.1&hint=1.2.3.4%3A1234&hint=%5B%3A%3A1%5D&hint=%5B%3A%3A1%5D%3A1234",
		&rasl.URL{
			Cid: cid.MustNewCidFromString("bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4"),
			Hints: []string{
				"berjon.com", "1.1.1.1", "1.2.3.4:1234", "[::1]", "[::1]:1234",
			},
			Path: "/",
		},
		"",
	},
	{
		"blank hint",
		"rasl://bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4/?hint=",
		&rasl.URL{
			Cid:  cid.MustNewCidFromString("bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4"),
			Path: "/",
		},
		"rasl://bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4/",
	},
	{
		"non-host hint",
		"rasl://bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4/?hint=user%3Apass@example.com",
		&rasl.URL{
			Cid:  cid.MustNewCidFromString("bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4"),
			Path: "/",
		},
		"rasl://bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4/",
	}, {
		"other query string elements",
		"rasl://bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4/?foo=bar",
		&rasl.URL{
			Cid:  cid.MustNewCidFromString("bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4"),
			Path: "/",
		},
		"rasl://bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4/",
	},
	{
		"uppercase scheme",
		"RASL://bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4/",
		&rasl.URL{
			Cid:  cid.MustNewCidFromString("bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4"),
			Path: "/",
		},
		"rasl://bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4/",
	},
	{
		"malformed query elements are ignored",
		"rasl://bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4/?hint=%zz&a;b&hint=a.com",
		&rasl.URL{
			Cid:   cid.MustNewCidFromString("bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4"),
			Hints: []string{"a.com"},
			Path:  "/",
		},
		"rasl://bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4/?hint=a.com",
	},
}

func TestParse(t *testing.T) {
	for _, tt := range parseTests {
		t.Run(tt.name, func(t *testing.T) {
			u, err := rasl.Parse(tt.in)
			if err != nil || !reflect.DeepEqual(tt.out, u) {
				t.Errorf("Parse(%s) = %#v, %v - want %#v", tt.in, u, err, tt.out)
			}
			if (tt.outStr == "" && u.String() != tt.in) || (tt.outStr != "" && u.String() != tt.outStr) {
				t.Errorf("String: got %s - want %s", u, tt.in)
			}
		})
	}
}

var badParseTests = []struct {
	name string
	in   string
}{
	{
		"port",
		"rasl://bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4:80",
	},
	{
		"fragment",
		"rasl://bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4/#foo",
	},
}

func TestParseBad(t *testing.T) {
	for _, tt := range badParseTests {
		t.Run(tt.name, func(t *testing.T) {
			u, err := rasl.Parse(tt.in)
			if err == nil {
				t.Errorf("Parse(%s) = %#v - want error", tt.in, u)
			}
		})
	}
}

func TestParseHintValidation(t *testing.T) {
	tests := []struct {
		hint  string
		valid bool
	}{
		{"example.com", true},
		{"example.com.", true},
		{"localhost:8080", true},
		{"example.com:", true},
		{"xn--bcher-kva.example", true},
		{"bücher.example", true},
		{"3com.example", true},
		{"[2001:db8::1]:443", true},

		{"", false},
		{".", false},
		{"a..com", false},
		{"-a.com", false},
		{"a<b", false},
		{"\"x\"", false},
		{"a b", false},
		{"a_b.com", false},
		{"a.com/path", false},
		{"user@a.com", false},
		{"a.com:99999", false},
		{"a.com:x", false},
		{"[zz]", false},
		{"[::1", false},
		{"[::1]x", false},
		{"[1.2.3.4]", false},
		{"[fe80::1%25en0]", false},
		{"::1", false},
		{"\xff.com", false},
	}
	for _, tt := range tests {
		t.Run(tt.hint, func(t *testing.T) {
			u, err := rasl.Parse("rasl://bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4/?hint=" + url.QueryEscape(tt.hint))
			if err != nil {
				t.Fatal(err)
			}
			if got := len(u.Hints) == 1 && u.Hints[0] == tt.hint; got != tt.valid {
				t.Errorf("got hints %q, want valid = %v", u.Hints, tt.valid)
			}
		})
	}
}

func TestURL_EscapedPathRoundTrip(t *testing.T) {
	const base = "rasl://bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4"
	tests := []struct {
		in   string
		path string
	}{
		{"/a%3Fb", "/a?b"},
		{"/a%23b", "/a#b"},
		{"/a%25b", "/a%b"},
		{"/a%2541", "/a%41"},
		{"/a%20b", "/a b"},
		{"/caf%C3%A9", "/café"},
		{"/a;b", "/a;b"},
		{"/a/b.html", "/a/b.html"},
		{"/a%3Fb?hint=example.com", "/a?b"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			u, err := rasl.Parse(base + tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if u.Path != tt.path {
				t.Errorf("got path %q, want %q", u.Path, tt.path)
			}
			if got := u.String(); got != base+tt.in {
				t.Errorf("got %q, want %q", got, base+tt.in)
			}
		})
	}
}
