// Package jav reads JAV codes (番号): from file names, release titles and
// sites' product IDs, into a canonical display form, a key that is the
// work's identity, and a publishing system; and from the names, the
// variant (Chinese hard subtitles, an uncensored leak or crack) and the
// part. It is a pure library with no I/O.
//
// The rules are Peach's (https://github.com/peach-mitao/peach), ported at
// the commit tools/testport/upstreams.toml records, and are tested against
// goldens Peach computed at that commit (testdata, docs/jav.md §16).
// Its Python expressions run on regexp where RE2 expresses them, and on
// github.com/dlclark/regexp2 where they need lookaround.
package jav
