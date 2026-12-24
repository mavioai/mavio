package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// viewApp is the App currently building on the main thread, captured by
// package-level widget helpers so their handlers mark the right App dirty.
var viewApp *App

// currentDirty returns a function that marks the currently building App dirty.
func currentDirty() func() {
	app := viewApp
	return func() {
		if app != nil {
			app.dirty()
		}
	}
}

// dirty signals the reactive view to rebuild.
func (a *App) dirty() {
	if a != nil && a.rev != nil {
		a.rev.Set(a.rev.Peek() + 1)
	}
}

// act wraps fn so that after it runs, the reactive view rebuilds.
func (a *App) act(fn func()) func() {
	return func() {
		fn()
		a.dirty()
	}
}

// bindSignal returns a signal initialized from *ptr that writes changes back
// to *ptr and optionally invokes onChange.
func bindSignal[T comparable](ptr *T, onChange func(T)) *ui.Signal[T] {
	sig := ui.NewSignal(*ptr)
	first := true
	ui.Watch(sig.Get, func(v, _ T) {
		if first {
			first = false
			return
		}
		*ptr = v
		if onChange != nil {
			onChange(v)
		}
	})
	return sig
}

// bindString binds *ptr to a signal without triggering a view rebuild on each
// keystroke so focused inputs keep their caret and selection.
func bindString(ptr *string) *ui.Signal[string] {
	return bindSignal(ptr, nil)
}

// bindStringDirty binds *ptr to a signal and marks the view dirty on changes.
func bindStringDirty(ptr *string) *ui.Signal[string] {
	dirty := currentDirty()
	return bindSignal(ptr, func(string) { dirty() })
}

// bindBool binds *ptr to a signal and marks the view dirty on changes.
func bindBool(ptr *bool) *ui.Signal[bool] {
	dirty := currentDirty()
	return bindSignal(ptr, func(bool) { dirty() })
}

// bindBoolChange binds *ptr to a signal, calls onChange, and marks the view dirty.
func bindBoolChange(ptr *bool, onChange func(bool)) *ui.Signal[bool] {
	dirty := currentDirty()
	return bindSignal(ptr, func(v bool) {
		if onChange != nil {
			onChange(v)
		}
		dirty()
	})
}

// bindInt binds *ptr to a signal and marks the view dirty on changes.
func bindInt(ptr *int) *ui.Signal[int] {
	dirty := currentDirty()
	return bindSignal(ptr, func(int) { dirty() })
}

// bindFloat binds *ptr to a signal and marks the view dirty on changes.
func bindFloat(ptr *float64) *ui.Signal[float64] {
	dirty := currentDirty()
	return bindSignal(ptr, func(float64) { dirty() })
}

// windowSize returns the current window width and height from c.
func windowSize(c *ui.Context) (float32, float32) {
	sz := c.Size().Get()
	return sz.Width, sz.Height
}

// afterDirty schedules a view rebuild after d (clamped to at least 16ms so
// zero-duration timers cannot spin inside runTimers) and cancels the timer
// automatically when the current reactive owner rebuilds or disposes.
func afterDirty(c *ui.Context, d time.Duration) {
	if d < 16*time.Millisecond {
		d = 16 * time.Millisecond
	}
	dirty := currentDirty()
	cancel := c.After(d, dirty)
	ui.OnCleanup(cancel)
}

// hoverStyle returns a Dynamic style attribute that applies attr while
// hovered is true.
func hoverStyle(hovered *ui.Signal[bool], attr s.Attr) s.Attr {
	return s.Dynamic(func() s.Attr {
		if hovered.Get() {
			return attr
		}
		return s.Attr{}
	})
}
