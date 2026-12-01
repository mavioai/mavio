package loglevel

import (
	"log/slog"
	"regexp"
	"strings"
)

// The level as the common formats write it: slog's text and JSON handlers
// and logfmt (level=WARN, "level":"warn"), and a line beginning with it,
// after a date and time, as Go's log package with slog's default handler
// and Python's logging write it (2026/11/30 22:00:00 WARN …, WARNING:name:…).
var (
	field   = regexp.MustCompile(`(?i)(?:^|[\s{,])"?level"?\s*[=:]\s*"?([a-z]+)`)
	leading = regexp.MustCompile(`(?i)^(?:[\d/:.T+-]+(?:\s+[\d:.,]+)?\s+)?\[?([a-z]+)\]?[\s:]`)
)

// Of returns the level line is logged at, else def.
func Of(line string, def slog.Level) slog.Level {
	if m := field.FindStringSubmatch(line); m != nil {
		if l, ok := parse(m[1]); ok {
			return l
		}
	}
	if m := leading.FindStringSubmatch(line); m != nil {
		if l, ok := parse(m[1]); ok {
			return l
		}
	}
	return def
}

func parse(s string) (slog.Level, bool) {
	switch strings.ToUpper(s) {
	case "DEBUG", "TRACE":
		return slog.LevelDebug, true
	case "INFO":
		return slog.LevelInfo, true
	case "WARN", "WARNING":
		return slog.LevelWarn, true
	case "ERROR", "ERR", "CRITICAL", "FATAL", "PANIC":
		return slog.LevelError, true
	}
	return 0, false
}
