package activity

import (
	"maps"
	"testing"

	"github.com/mavioai/mavio/libs/core"
)

func TestKindKey(t *testing.T) {
	for _, tt := range []struct{ kind, want string }{
		{"library.scan", "library.scan"},
		{"library.scan_folder", "library.scanFolder"},
		{"user.password_reset_started", "user.passwordResetStarted"},
		{"acquisition.recycle_bin", "acquisition.recycleBin"},
	} {
		if got := KindKey(tt.kind); got != tt.want {
			t.Errorf("KindKey(%q) = %q, want = %q", tt.kind, got, tt.want)
		}
	}
}

func TestTitled(t *testing.T) {
	a := core.Activity{Type: "task.failed", Title: "Scan Films failed", Attributes: map[string]string{"task": "library.scan:1"}}
	got := WithArgKey(Titled(a, "task.failed", map[string]string{"library": "Films"}), "task", TaskNameKey("library.scan"))
	want := map[string]string{
		"task": "library.scan:1", "titleKey": "activityTitle.task.failed",
		"titleArg.library": "Films", "titleArgKey.task": "taskName.library.scan",
	}
	if !maps.Equal(got.Attributes, want) {
		t.Errorf("attributes = %v, want = %v", got.Attributes, want)
	}
	if len(a.Attributes) != 1 {
		t.Errorf("the original's attributes = %v, want = unchanged", a.Attributes)
	}
}
