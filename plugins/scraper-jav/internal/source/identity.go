package source

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/mavioai/mavio/libs/jav"
)

var shape = regexp.MustCompile(`^(?:\d{3,6})?([A-Z]{2,8})-?(\d{2,5})([A-Z]{0,2})$`)

// Identifies reports whether a site's writings of a work (its code, its
// product ID, its URL's path) are the code, as Peach's identifies_code: a
// site searched for one code may return another, which must be read as
// not found. A product ID counts in its DMM form (118abw220 is ABW-220).
func Identifies(code string, writings ...string) bool {
	want, ok := jav.Parse(code)
	for _, w := range writings {
		if w == "" {
			continue
		}
		if jav.SameRelease(code, w) {
			return true
		}
		if c, found := jav.FromProduct(w); ok && found && c.Key == want.Key {
			return true
		}
	}
	m := shape.FindStringSubmatch(strings.ToUpper(code))
	if m == nil {
		return false
	}
	n, _ := strconv.Atoi(m[2])
	re := regexp.MustCompile(`(?:^|[^a-z])` + strings.ToLower(m[1]) + `[-_]?0*` + strconv.Itoa(n) + strings.ToLower(m[3]) + `(?:$|[^a-z0-9])`)
	for _, w := range writings {
		if re.MatchString(strings.ToLower(w)) {
			return true
		}
	}
	return false
}
