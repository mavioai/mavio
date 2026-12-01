package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
	systemv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/system/v1"
)

// The strings the server names by key (docs/clients.md §6.6), each falling
// back to what the server gives, in English.

// activityTitle returns an activity's title in the app's language.
func activityTitle(c *ui.Context, a *systemv1.Activity) string {
	attrs := a.GetAttributes()
	key := attrs["titleKey"]
	if key == "" {
		return a.GetTitle()
	}
	args := map[string]string{}
	nested := map[string]string{}
	for k, v := range attrs {
		if name, ok := strings.CutPrefix(k, "titleArg."); ok {
			args[name] = v
		} else if name, ok := strings.CutPrefix(k, "titleArgKey."); ok {
			nested[name] = v
		}
	}
	for name, k := range nested {
		if s, ok := style.Keyed(c, k, args); ok {
			args[name] = s
		}
	}
	if s, ok := style.Keyed(c, key, args); ok {
		return s
	}
	return a.GetTitle()
}

// kindKey returns a job's or task's kind as a key of the strings, its
// underscores read as camelCase.
func kindKey(kind string) string {
	var b strings.Builder
	for i, part := range strings.Split(kind, "_") {
		if i > 0 && part != "" {
			b.WriteString(strings.ToUpper(part[:1]))
			part = part[1:]
		}
		b.WriteString(part)
	}
	return b.String()
}

// taskName returns a task's name in the app's language: a plugin's as the
// server gives it, the server's own by its kind.
func taskName(c *ui.Context, t *systemv1.Task) string {
	if t.GetPluginId() == "" {
		if s, ok := style.Keyed(c, "taskName."+kindKey(t.GetKind()), t.GetArgs()); ok {
			return s
		}
	}
	return t.GetName()
}

// taskDescription returns a task's description in the app's language, as
// taskName.
func taskDescription(c *ui.Context, t *systemv1.Task) string {
	if t.GetPluginId() == "" {
		if s, ok := style.Keyed(c, "taskDescription."+kindKey(t.GetKind()), t.GetArgs()); ok {
			return s
		}
	}
	return t.GetDescription()
}

// jobKind returns a job's kind in the app's language.
func jobKind(c *ui.Context, kind string) string {
	if s, ok := style.Keyed(c, "jobKind."+kindKey(kind), nil); ok {
		return s
	}
	return kind
}
