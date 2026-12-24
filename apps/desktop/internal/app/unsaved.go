package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// Leaving a form whose changes are not saved asks first, as in the web UI
// (docs/clients.md §3): a page's form, by a link, Back, Forward or another
// section of the settings; a dialog's or a sheet's, by Escape, its close
// button or a click outside it. Cancel stays, Discard leaves; a form's own
// Cancel, and the page its save replaces, leave without asking.

// unsavedGuard is the guard of the page whose form has unsaved changes.
// The router moves first: a page can be left from anywhere, the router's
// own keys among them, so the guard turns the router back to the page at
// the start of the next frame and asks, going on once the changes are
// discarded.
type unsavedGuard struct {
	// loc is the location whose page's form had unsaved changes as the
	// last frame built it, "" for none, and discard drops them.
	loc     string
	discard func()
	// frameLoc is the location the frame being built started at, which a
	// page reporting its changes stands for.
	frameLoc string
	// history follows the router's history, which tells how far back or
	// forward a move went.
	history places
	// replaced is the location the app's last replace showed; a page
	// replaced, as after a save or a removal, is left without asking.
	replaced string
	// asking shows the question, and redo makes the move it turned back.
	asking bool
	redo   func()
	// leaving lets the next move through.
	leaving bool
}

// followUnsaved starts a frame: a move away from a page whose form has
// unsaved changes is turned back, and asked about.
func (a *App) followUnsaved() {
	g := &a.unsaved
	left := g.loc
	g.loc, g.discard = "", nil
	loc := a.router.Location()
	if left != "" && loc != left && loc != g.replaced && !g.leaving {
		back, redo := g.turnBack(a.router, loc)
		back()
		if a.router.Location() == left {
			// The page reports its changes again as it is built.
			g.asking, g.redo = true, redo
			g.frameLoc, g.replaced = left, ""
			return
		}
		// The history held no way back.
		redo()
	}
	if len(g.history.history) == 0 || g.history.history[g.history.at] != loc {
		g.history.follow(loc, loc == g.replaced)
		g.leaving = false
	}
	g.replaced = ""
	g.frameLoc = loc
}

// turnBack returns what returns the router to the page it left for loc,
// and what makes that move again: one back after going to a new page, or
// the way back through the history it went.
func (g *unsavedGuard) turnBack(r *ui.Router, loc string) (back, redo func()) {
	if !r.CanGoForward() {
		// A new page, or forward to the last one.
		return r.Back, r.Forward
	}
	h, at := g.history.history, g.history.at
	if at+1 < len(h) && h[at+1] == loc && (at == 0 || h[at-1] != loc) {
		return r.Back, r.Forward
	}
	for k := at - 1; k >= 0; k-- {
		if h[k] == loc {
			n := at - k
			return func() { r.Go(n) }, func() { r.Go(-n) }
		}
	}
	return r.Forward, r.Back
}

// guardUnsaved guards a form of the page being built while changed:
// leaving the page asks first, and discard, which leaving drops the
// changes with, makes the form show what was saved again. A page may have
// several forms.
func (a *App) guardUnsaved(changed bool, discard func()) {
	if !changed {
		return
	}
	g := &a.unsaved
	all := discard
	if prev := g.discard; prev != nil {
		all = func() { prev(); discard() }
	}
	g.loc, g.discard = g.frameLoc, all
}

// leaveUnsaved lets the next move through without asking, as after a
// save.
func (a *App) leaveUnsaved() {
	a.unsaved.leaving = true
}

// unsavedDialog asks, while a move was turned back, whether to discard the
// changes: Cancel stays, Discard drops them and moves on.
func (a *App) unsavedDialog() {
	g := &a.unsaved
	if !g.asking {
		return
	}
	sig := bindBoolChange(&g.asking, func(open bool) {
		if !open {
			g.redo = nil
		}
	})
	ui.AlertDialog(sig, style.T("unsaved.title"), style.T("unsaved.message"),
		ui.AlertButton{Label: style.T("action.cancel"), OnClick: func() {
			g.asking = false
			g.redo = nil
			a.dirty()
		}},
		ui.AlertButton{Label: style.T("unsaved.discard"), OnClick: func() {
			a.discardUnsaved()
			a.dirty()
		}},
	)
}

// discardUnsaved drops the changes of the page asked about, and makes the
// move turned back.
func (a *App) discardUnsaved() {
	g := &a.unsaved
	if g.discard != nil {
		g.discard()
	}
	redo := g.redo
	g.asking = false
	g.loc, g.discard, g.redo, g.leaving = "", nil, nil, true
	if redo != nil {
		redo()
	}
}

// closeGuard guards a dialog or a sheet whose form has unsaved changes:
// changed tells that its form has unsaved changes, set before it closes,
// and asking shows the question. A form that compares its draft with the
// one it opened with (compare) keeps that in from, once started.
type closeGuard struct {
	changed, asking bool
	from            any
	started         bool
	// open and shown track the guarded dialog across reactive rebuilds;
	// discarded is set by the Discard button so the next frame closes *open.
	open, shown, discarded bool
}

// compare sets changed by whether draft, a comparable value, differs from
// the one the form first showed.
func (g *closeGuard) compare(draft any) {
	if !g.started {
		g.from, g.started = draft, true
	}
	g.changed = draft != g.from
}

// guardClose builds a dialog or a sheet open while *open with build,
// given what it closes: closing it other than by setting *open, as by
// Escape, a click outside it or its close button, asks first while
// guard's form has unsaved changes. A nil guard closes at once.
func guardClose(open *bool, guard *closeGuard, build func(open *bool)) {
	dirty := currentDirty()
	if guard == nil {
		build(open)
		return
	}
	if !*open {
		*guard = closeGuard{}
		build(open)
		return
	}
	if guard.discarded {
		*open = false
		*guard = closeGuard{}
		build(open)
		return
	}
	if !guard.open {
		guard.open = true
		guard.shown = true
	} else if !guard.shown {
		if guard.asking {
			guard.shown = true
		} else if guard.changed {
			guard.asking = true
			guard.shown = true
		} else {
			*open = false
			*guard = closeGuard{}
			build(open)
			return
		}
	}
	asked := guard.asking
	build(&guard.shown)
	if !guard.shown && *open && !asked {
		if guard.changed {
			guard.asking = true
			guard.shown = true
		} else {
			*open = false
			*guard = closeGuard{}
		}
	}
	if *open {
		ui.AlertDialog(bindBool(&guard.asking), style.T("unsaved.title"), style.T("unsaved.message"),
			ui.AlertButton{Label: style.T("action.cancel")},
			ui.AlertButton{Label: style.T("unsaved.discard"), OnClick: func() {
				guard.discarded = true
				guard.asking = false
				dirty()
			}},
		)
	}
}
