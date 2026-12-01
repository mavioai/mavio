package activity

import (
	"maps"
	"strings"

	"github.com/mavioai/mavio/libs/core"
)

// The attributes naming an activity's title in the clients' strings
// (docs/clients.md §6.6): the key, the arguments, and the arguments that
// are themselves strings, looked up with the same arguments.
const (
	AttrTitleKey    = "titleKey"
	AttrTitleArg    = "titleArg."
	AttrTitleArgKey = "titleArgKey."
)

// Titled returns a with its title named by the clients' string
// activityTitle.<key> with args, besides its English title.
func Titled(a core.Activity, key string, args map[string]string) core.Activity {
	attrs := make(map[string]string, len(a.Attributes)+len(args)+1)
	maps.Copy(attrs, a.Attributes)
	attrs[AttrTitleKey] = "activityTitle." + key
	for name, v := range args {
		attrs[AttrTitleArg+name] = v
	}
	a.Attributes = attrs
	return a
}

// WithArgKey returns a with its title's argument name being the clients'
// string key, of the full key given, such as a task's name.
func WithArgKey(a core.Activity, name, key string) core.Activity {
	attrs := make(map[string]string, len(a.Attributes)+1)
	maps.Copy(attrs, a.Attributes)
	attrs[AttrTitleArgKey+name] = key
	a.Attributes = attrs
	return a
}

// KindKey returns a job or task kind as a key of the clients' strings: its
// underscores read as camelCase, as "library.scanFolder" of
// "library.scan_folder".
func KindKey(kind string) string {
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

// TaskNameKey returns the key of the clients' string of a server task's
// name, of its kind.
func TaskNameKey(kind string) string { return "taskName." + KindKey(kind) }

// TaskDescriptionKey returns the key of the clients' string of a server
// task's description, of its kind.
func TaskDescriptionKey(kind string) string { return "taskDescription." + KindKey(kind) }
