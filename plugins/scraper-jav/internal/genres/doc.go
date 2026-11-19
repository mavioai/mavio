// Package genres is JAV's genre vocabulary (docs/jav.md §3.7 and §8.5): the
// genres keyed jav:<slug>, named in ja, zh-Hans, zh-Hant and en, and the raw
// words the sites give mapped onto them. A word is content (a genre's key),
// not content (picture quality, release, promotion and casting words, which
// are dropped) or unknown (returned as a candidate for review).
//
// The data is ported from Peach's genre taxonomy and its JavDB category table.
package genres
