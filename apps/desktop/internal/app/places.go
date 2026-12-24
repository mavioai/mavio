package app

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	design "github.com/mavioai/mavio/libs/design/gen/go"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// places are the sidebar's places (docs/clients.md §4.1), each keeping
// the pages opened from it, as the web UI's and the Apple TV app's do:
// choosing another place and coming back returns to the page last shown
// there, scrolled where it was left; choosing the place shown returns to
// its top. Back steps back through the place's pages alone.
type places struct {
	// stacks are each place's pages, from the place to the page last
	// shown, by the place's path.
	stacks map[string][]string
	// locations are the location each page was last shown at, its
	// query among it, which the page returns to as the web UI's do.
	locations map[string]string
	// current is the place shown, and shown the page seen last.
	current, shown string
	// history follows the router's: the locations of its entries, at
	// being the one shown, so that Back goes back through the history to
	// a page the router keeps rather than opening it anew.
	history []string
	at      int
	// replacing tells that the next location takes the place of the one
	// shown.
	replacing bool
	// tv tells that the places are the TV mode's tabs (docs/tv.md §3),
	// among which a library is not.
	tv bool
}

// maxHistory is how many entries the router's history holds.
const maxHistory = 100

// follow follows the router to location loc: in place of the entry shown
// when replacing, one entry back or forward when it is that entry's, else
// a new entry after the one shown.
func (p *places) follow(loc string, replacing bool) {
	h := p.history
	switch {
	case len(h) == 0:
		h, p.at = []string{loc}, 0
	case replacing:
		h[p.at] = loc
	case p.at > 0 && h[p.at-1] == loc:
		p.at--
	case p.at+1 < len(h) && h[p.at+1] == loc:
		p.at++
	default:
		h = append(h[:p.at+1], loc)
		p.at++
		if n := len(h) - maxHistory; n > 0 {
			h, p.at = h[n:], p.at-n
		}
	}
	p.history = h
}

// isPlace reports whether path is a place's: a page the sidebar, or the
// TV mode's tabs, open.
func (p *places) isPlace(path string) bool {
	switch path {
	case "/home", "/search", "/discover":
		return true
	case "/libraries":
		return p.tv
	}
	if p.tv {
		return false
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	return len(parts) == 3 && parts[0] == "library" || len(parts) == 2 && parts[0] == "tools"
}

// visitPlaces follows the router to the page shown, adding it to its
// place's pages.
func (a *App) visitPlaces() {
	p := &a.places
	loc := a.router.Location()
	if len(p.history) > 0 && p.history[p.at] == loc {
		return
	}
	replacing := p.replacing
	p.replacing = false
	p.follow(loc, replacing)
	path := a.router.Path()
	if p.locations == nil {
		p.locations = map[string]string{}
	}
	p.locations[path] = loc
	if path == p.shown {
		return
	}
	p.shown = path
	defer a.prunePageScrolls()
	if p.stacks == nil {
		p.stacks = map[string][]string{}
	}
	if p.isPlace(path) {
		p.current = path
		p.stacks[path] = []string{path}
		return
	}
	stack, ok := p.stacks[p.current]
	if !ok {
		// A page opened directly is its parent's, Back returning there.
		p.current = "/home"
		p.stacks[p.current] = []string{"/home", path}
		if p.tv {
			parents := parentsOf(path)
			p.current = parents[0]
			p.stacks[p.current] = append(parents, path)
		}
		return
	}
	// A page among the place's ends them, as Back returns to it.
	switch i := slices.Index(stack, path); {
	case i >= 0:
		stack = stack[:i+1]
	case replacing:
		stack[len(stack)-1] = path
	default:
		stack = append(stack, path)
	}
	p.stacks[p.current] = stack
}

// parentsOf returns the pages above a page opened directly in the TV mode,
// from its place (docs/tv.md §4): a title's cast or crew lies in the title,
// a library in Libraries, a discovered title, a catalog or the requests in
// Discover, anything else in Home.
func parentsOf(path string) []string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case (parts[0] == "credits" || parts[0] == "crew") && len(parts) == 3:
		return []string{"/home", "/item/" + parts[1] + "/" + parts[2]}
	case parts[0] == "title" && len(parts) == 5 && parts[4] == "crew":
		return []string{"/discover", "/" + strings.Join(parts[:4], "/")}
	case parts[0] == "library":
		return []string{"/libraries"}
	case parts[0] == "title" || parts[0] == "catalog" || parts[0] == "requests" || parts[0] == "discover":
		return []string{"/discover"}
	}
	return []string{"/home"}
}

// openPlace opens the place of path: another place at the page last shown
// there, the place shown at its top.
func (a *App) openPlace(path string) {
	p := &a.places
	stack := p.stacks[path]
	if len(stack) == 0 {
		a.router.Push(path)
		return
	}
	page := stack[len(stack)-1]
	if p.current == path {
		page = stack[0]
	}
	if page == a.router.Path() {
		return
	}
	p.current = path
	a.router.Push(p.location(page))
}

// location returns the location the page at path was last shown at.
func (p *places) location(path string) string {
	if loc, ok := p.locations[path]; ok {
		return loc
	}
	return path
}

// replace shows path in place of the page shown, in the router's history
// and in its place's pages.
func (a *App) replace(path string) {
	before := a.router.Location()
	a.router.Replace(path)
	a.places.replacing = a.router.Location() != before
	a.unsaved.replaced = a.router.Location()
}

// goBack goes back from a page of a place to the page it was opened from,
// else to the place: back through the history to its latest entry, where
// the router keeps the page as it was left, else to it anew.
func (a *App) goBack() {
	p := &a.places
	stack := p.stacks[p.current]
	i := slices.Index(stack, a.router.Path())
	if i > 0 {
		for k := p.at - 1; k >= 0; k-- {
			if path, _, _ := strings.Cut(p.history[k], "?"); path == stack[i-1] {
				a.router.Go(k - p.at)
				return
			}
		}
	}
	switch {
	case i > 0:
		a.router.Push(p.location(stack[i-1]))
	case p.current != "":
		a.router.Push(p.location(p.current))
	default:
		a.router.Push("/home")
	}
}

// pageScroll returns the scroll state of the page at path, which keeps
// where the page was scrolled while it is among its place's pages.
func (a *App) pageScroll(path string) *ui.ScrollState {
	return a.shelfScroll("page:" + path)
}

// prunePageScrolls forgets where the pages no place keeps were scrolled,
// and their locations.
func (a *App) prunePageScrolls() {
	for k := range a.scrolls {
		path, ok := strings.CutPrefix(k, "page:")
		if !ok {
			continue
		}
		kept := false
		for _, stack := range a.places.stacks {
			kept = kept || slices.Contains(stack, path)
		}
		if !kept {
			delete(a.scrolls, k)
		}
	}
	for path := range a.places.locations {
		kept := false
		for _, stack := range a.places.stacks {
			kept = kept || slices.Contains(stack, path)
		}
		if !kept {
			delete(a.places.locations, path)
		}
	}
}

// backRow is the height a page opened from another leaves at its top for
// Back, where it has no hero for Back to float over.
const backRow = 60

// pageTop returns the room a page leaves at its top: Back's row on a
// page opened from another, else the window's controls'.
func (a *App) pageTop() float32 {
	c := ui.Current()
	if !a.places.isPlace(a.router.Path()) {
		return backRow
	}
	return max(c.TitleBar().Get().Height, 12)
}

// backButton builds Back over a page opened from another: a round button
// of glass 12 points from the content's top and left edges.
func (a *App) backButton() {
	c := ui.Current()
	if a.places.isPlace(a.router.Path()) {
		return
	}
	colors := style.Colors()
	glassColor, shadow := s.RGBA(255, 255, 255, 0.35), s.RGBA(0, 0, 0, 0.12)
	if c.Theme().Dark {
		glassColor, shadow = s.RGBA(37, 37, 40, 0.38), s.RGBA(0, 0, 0, 0.45)
	}
	label := style.T("action.back")
	// An element's background takes the place of its material, so the
	// glass's tint goes on a box of its own over the blur.
	b := ui.ButtonBase().Style(s.Position(s.Absolute), s.Top(12), s.Left(12), s.Width(36), s.Height(36), s.Radius(design.RadiusFull), s.Shadow(s.BoxShadow{X: 0, Y: 10, Blur: 30, Spread: 0, Color: shadow})).Material(glass.Blur{Radius: 12}).Label(label).Tooltip(label)
	hovered := ui.NewSignal(false)
	b.OnHover(hovered.Set)
	hoverTint := s.RGBA(128, 128, 128, 0.1).Over(glassColor)
	b.Children(func() {
		ui.Box().Style(s.Width(36), s.Height(36), s.Radius(design.RadiusFull), s.Background(glassColor), hoverStyle(hovered, s.Background(hoverTint)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(style.Icon("back", false)).Style(s.Width(18), s.Height(18), s.TextColor(style.Color(colors.TextPrimary)))
		})
	})
	b.OnClick(func() {
		a.goBack()
		a.dirty()
	})
}
