package cid_test

import (
	"errors"
	"testing"

	"github.com/hyphacoop/go-dasl/cid"
)

func TestNewCidFromString_TrailingBits(t *testing.T) {
	const alphabet = "abcdefghijklmnopqrstuvwxyz234567"
	prefix := cid.EmptyCid.String()[:cid.CidStrLength-1]

	for i, char := range alphabet {
		s := prefix + string(char)
		c, err := cid.NewCidFromString(s)
		if i%4 == 0 {
			// Lowest 2 bits are zero
			if err != nil {
				t.Errorf("%q: unexpected error: %v", char, err)
			} else if c.String() != s {
				t.Errorf("%q: doesn't round-trip, got %s", char, c)
			}
			continue
		}
		var forbidden *cid.ForbiddenCidError
		if !errors.As(err, &forbidden) {
			t.Errorf("%q: got error %v, want ForbiddenCidError", char, err)
		}
	}
}
