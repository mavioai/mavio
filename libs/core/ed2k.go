package core

import (
	"encoding/hex"
	"net/url"
	"strconv"
	"strings"
)

// Ed2kLink is an eD2k file link, ed2k://|file|name|size|hash|/.
type Ed2kLink struct {
	Name string
	Size int64
	// Hash is the file's eD2k hash, 32 hexadecimal digits in upper case.
	Hash string
}

// IsEd2kLink reports whether s is an eD2k file link.
func IsEd2kLink(s string) bool {
	_, ok := ParseEd2kLink(s)
	return ok
}

// ParseEd2kLink parses an eD2k file link; the parts after the hash, such
// as its sources and part hashes, are ignored.
func ParseEd2kLink(s string) (Ed2kLink, bool) {
	s = strings.TrimSpace(s)
	const scheme = "ed2k://"
	if len(s) < len(scheme) || !strings.EqualFold(s[:len(scheme)], scheme) {
		return Ed2kLink{}, false
	}
	parts := strings.Split(s[len(scheme):], "|")
	// "", "file", name, size, hash, …
	if len(parts) < 5 || parts[0] != "" || !strings.EqualFold(parts[1], "file") {
		return Ed2kLink{}, false
	}
	name := parts[2]
	if n, err := url.PathUnescape(name); err == nil {
		name = n
	}
	size, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil || size <= 0 || name == "" {
		return Ed2kLink{}, false
	}
	hash := parts[4]
	if len(hash) != 32 {
		return Ed2kLink{}, false
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return Ed2kLink{}, false
	}
	return Ed2kLink{Name: name, Size: size, Hash: strings.ToUpper(hash)}, true
}
