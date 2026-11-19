package javten

import (
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// The FC2 chain's helpers, from Peach's sources/fc2.py.

// fc2Studio is the studio every FC2 work is recorded under; the seller is
// the label.
const fc2Studio = "FC2-PPV"

// fc2PageLimit caps the FC2 chain's pages.
const fc2PageLimit = 2 << 20

var (
	videoPattern     = regexp.MustCompile(`(?i)^FC2(?:[-_. ]?PPV)?[-_. ]?(\d{5,})$`)
	runtimePattern   = regexp.MustCompile(`^(?:(\d{1,2}):)?(\d{1,2}):(\d{2})$`)
	thumbnailWrapper = regexp.MustCompile(`(?i)^https?://contents-thumbnail\d*\.fc2\.com/w\d+/(storage[\w.-]+\.fc2\.com/.+)$`)
	noImage          = regexp.MustCompile(`(?i)/no-image\.\w+$`)
)

// videoID is the FC2 product number of a code, empty when the code is not
// one (a collection part like FC2-PPV-3312576-1 is not).
func videoID(code string) string {
	if m := videoPattern.FindStringSubmatch(strings.TrimSpace(code)); m != nil {
		return m[1]
	}
	return ""
}

func canonicalCode(video string) string { return "FC2-PPV-" + video }

// runtimeMinutes reads 41:50 and 1:23:45 as minutes, 0 when unreadable.
func runtimeMinutes(raw string) float64 {
	m := runtimePattern.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return 0
	}
	h, _ := strconv.Atoi(m[1])
	mins, _ := strconv.Atoi(m[2])
	secs, _ := strconv.Atoi(m[3])
	total := float64(h*60+mins) + float64(secs)/60
	return math.Round(total*100) / 100
}

// storageOriginal is the original of a thumbnail address; empty for the
// sites' placeholder.
func storageOriginal(address string) string {
	address = strings.TrimSpace(address)
	if u, err := url.Parse(address); err == nil && noImage.MatchString(u.Path) {
		return ""
	}
	if m := thumbnailWrapper.FindStringSubmatch(address); m != nil {
		return "https://" + m[1]
	}
	return address
}

// stripCode removes the code in front of a title, however it is written.
func stripCode(title, wanted string) string {
	re := regexp.MustCompile(`(?i)^\s*\[?\s*FC2[-_. ]?(?:PPV)?[-_. ]?` + regexp.QuoteMeta(wanted) + `\s*\]?\s*[-—:：]?\s*`)
	return re.ReplaceAllString(title, "")
}

func unrecognised() *source.Failure {
	return source.Fail(source.ReasonNotFound, "the code is not an FC2 product number")
}

// fc2Record is the FC2 chain's record shape.
func fc2Record(wanted, sourceURL, title, releaseDate string, runtime float64, label string, tags, covers []string) source.Record {
	t := source.Dedupe(tags)
	if t == nil {
		t = []string{}
	}
	return source.Record{
		Source: Config.Name, Code: canonicalCode(wanted), URL: sourceURL, Title: title,
		Studio: fc2Studio, Label: label, ReleaseDate: releaseDate, Runtime: runtime,
		Tags: t, Covers: source.Dedupe(covers), IDs: map[string]string{"fc2": wanted},
	}
}
