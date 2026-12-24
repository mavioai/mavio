package style

import (
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/ui"

	design "github.com/mavioai/mavio/libs/design/gen/go"
)

var (
	locales    sync.Map     // the app's language → the strings' locale
	activeLang atomic.Value // string: last language reported by the window
)

// SetLocale records the window's active language for T and Keyed so they also
// work in asynchronous main-thread callbacks outside a view build.
func SetLocale(language string) {
	activeLang.Store(language)
}

func windowLocale() (lang string, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	return ui.Current().Locale(), true
}

func currentLocale() string {
	if lang, ok := windowLocale(); ok {
		activeLang.Store(lang)
		return locale(lang)
	}
	if v, ok := activeLang.Load().(string); ok {
		return locale(v)
	}
	return locale("")
}

// T returns the string key in the language the app shows, with args given
// as names followed by their values.
func T(key string, args ...any) string {
	return Format(currentLocale(), key, args...)
}

// Format returns the string key of locale, one of design.Locales, with args
// given as names followed by their values.
func Format(locale, key string, args ...any) string {
	var m map[string]any
	if len(args) > 0 {
		m = make(map[string]any, len(args)/2)
		for i := 0; i+1 < len(args); i += 2 {
			m[args[i].(string)] = args[i+1]
		}
	}
	return design.Format(locale, key, m)
}

func locale(language string) string {
	if l, ok := locales.Load(language); ok {
		return l.(string)
	}
	l := design.Match(language)
	locales.Store(language, l)
	return l
}

// Keyed returns the string the server names by key in the language the app
// shows, with its arguments by name; false when there is no such string or
// an argument is missing (docs/clients.md §6.6).
func Keyed(key string, args map[string]string) (string, bool) {
	return design.Keyed(currentLocale(), key, args)
}
