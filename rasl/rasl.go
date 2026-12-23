// Package rasl implements the RASL URL scheme for retrieving content-addressed resources.
//
// Example:
//
//	rasl://bafkreifn5yxi7nkftsn46b6x26grda57ict7md2xuvfbsgkiahe2e7vnq4/?hint=berjon.com&hint=bsky.app
//
// https://dasl.ing/rasl.html
package rasl

import (
	"errors"
	"net/url"
	"strings"

	"github.com/hyphacoop/go-dasl/cid"
)

// URL stores all the information about a RASL URL.
// You can construct this manually or use Parse to get it from a string.
//
// If constructed manually, you are responsible for making sure it is valid.
type URL struct {
	// Cid represents the content.
	Cid cid.Cid

	// Hints is a slice of hosts.
	// Examples: domain.com, 1.2.3.4, 1.2.3.4:1234.
	//
	// Do not modify Hints while fetching data.
	Hints []string

	// Path is the optional URL path, without any percent-encoding.
	// This can be used if the CID resolves to MASL data.
	Path string
}

// Parse parses out the information from a RASL URL, if it's valid.
//
// Invalid hints are ignored.
func Parse(rawUrl string) (*URL, error) {
	u, err := url.Parse(rawUrl)
	if err != nil {
		return nil, err
	}
	// Schemes are case-insensitive, url.Parse has lowercased it
	if u.Scheme != "rasl" {
		return nil, errors.New("invalid scheme")
	}
	// Validate
	if u.User != nil {
		return nil, errors.New("user info not allowed")
	}
	if u.Fragment != "" {
		return nil, errors.New("fragment not allowed")
	}

	var ru URL
	ru.Path = u.Path
	ru.Cid, err = cid.NewCidFromString(u.Host)
	if err != nil {
		return nil, err
	}

	// Query drops malformed elements instead of failing
	for _, hint := range u.Query()["hint"] {
		// Required to ignore invalid hints
		if validHost(hint) {
			ru.Hints = append(ru.Hints, hint)
		}
	}
	return &ru, nil
}

// String creates a RASL URL from the struct data.
// It does not do validation.
func (ru *URL) String() string {
	var sb strings.Builder
	sb.WriteString("rasl://")
	sb.WriteString(ru.Cid.String())
	sb.WriteString((&url.URL{Path: ru.Path}).EscapedPath())
	if len(ru.Hints) > 0 {
		sb.WriteByte('?')
		query := url.Values{"hint": ru.Hints}
		sb.WriteString(query.Encode())
	}
	return sb.String()
}
