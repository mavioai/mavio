package indexer

import (
	"encoding/hex"
	"strconv"
	"strings"
)

// Ed2kLink returns an eD2k file link, ed2k://|file|name|size|hash|/, with
// the file's size, and whether s is one.
func Ed2kLink(s string) (link string, size int64, ok bool) {
	s = strings.TrimSpace(s)
	const scheme = "ed2k://"
	if len(s) < len(scheme) || !strings.EqualFold(s[:len(scheme)], scheme) {
		return "", 0, false
	}
	parts := strings.Split(s[len(scheme):], "|")
	if len(parts) < 5 || parts[0] != "" || !strings.EqualFold(parts[1], "file") || parts[2] == "" || len(parts[4]) != 32 {
		return "", 0, false
	}
	size, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil || size <= 0 {
		return "", 0, false
	}
	if _, err := hex.DecodeString(parts[4]); err != nil {
		return "", 0, false
	}
	return s, size, true
}

// toEd2k makes a release of a torrent indexer whose link is an eD2k file
// link an ed2k release, as sites such as Chinese forums list them beside
// magnet links.
func toEd2k(r *Release) bool {
	for _, s := range []string{r.DownloadURL, r.MagnetURL} {
		link, size, ok := Ed2kLink(s)
		if !ok {
			continue
		}
		r.Protocol, r.DownloadURL, r.MagnetURL, r.InfoHash = ProtocolEd2k, link, "", ""
		if r.Size == nil {
			r.Size = &size
		}
		return true
	}
	return false
}
