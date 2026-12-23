package rasl

import (
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

// validHost reports whether s is a valid host for an https URL, with an optional port.
// The host is a domain, an IPv4 address, or an IPv6 address in square brackets.
//
// Internationalized domains are allowed, but not fully checked against IDNA.
//
// https://url.spec.whatwg.org/#host-writing
func validHost(s string) bool {
	u, err := url.Parse("https://" + s)
	if err != nil || u.Host != s {
		// Invalid, or contains more than a host
		return false
	}
	if port := u.Port(); port != "" {
		if _, err := strconv.ParseUint(port, 10, 16); err != nil {
			return false
		}
	}
	if strings.HasPrefix(s, "[") {
		addr, err := netip.ParseAddr(u.Hostname())
		// Zones are not allowed in URLs
		return err == nil && addr.Is6() && addr.Zone() == ""
	}
	return validDomain(u.Hostname())
}

// validDomain checks the characters and lengths in a domain. It also accepts IPv4 addresses.
func validDomain(s string) bool {
	// Fully qualified domains can end in a dot
	s = strings.TrimSuffix(s, ".")
	if len(s) > 253 {
		return false
	}
	for _, label := range strings.Split(s, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if r != '-' && !unicode.In(r, unicode.L, unicode.M, unicode.Nd) {
				return false
			}
		}
	}
	return true
}
