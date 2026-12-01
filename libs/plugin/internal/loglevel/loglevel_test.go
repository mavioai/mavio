package loglevel

import (
	"log/slog"
	"testing"
)

func TestOf(t *testing.T) {
	tests := []struct {
		line string
		want slog.Level
	}{
		{`time=2026-11-30T22:00:00.000+08:00 level=WARN msg="indexer failed" err=timeout`, slog.LevelWarn},
		{`time=2026-11-30T22:00:00Z level=ERROR msg=x`, slog.LevelError},
		{`time=2026-11-30T22:00:00Z level=DEBUG msg=x`, slog.LevelDebug},
		{`{"time":"2026-11-30T22:00:00Z","level":"warn","msg":"x"}`, slog.LevelWarn},
		{`2026/11/30 22:00:00 WARN indexer failed`, slog.LevelWarn},
		{`2026/11/30 22:00:00 ERROR boom`, slog.LevelError},
		{`WARNING:pipecat:slow`, slog.LevelWarn},
		{`2026-11-30 22:00:00,123 ERROR something`, slog.LevelError},
		{`[error] plugin panicked`, slog.LevelError},
		{`listening on :8080`, slog.LevelInfo},
		{`an ERROR in the middle is not a level`, slog.LevelInfo},
		{`level=verbose msg=x`, slog.LevelInfo},
		{``, slog.LevelInfo},
	}
	for _, tt := range tests {
		if got := Of(tt.line, slog.LevelInfo); got != tt.want {
			t.Errorf("Of(%q) = %v, want = %v", tt.line, got, tt.want)
		}
	}
}
