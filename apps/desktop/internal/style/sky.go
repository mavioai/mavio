package style

import (
	"sync"

	"github.com/egoist/mygo/ui"

	design "github.com/mavioai/mavio/libs/design/gen/go"
)

// SkyStickers returns the SVGs of the sky's stickers, from
// libs/design/stickers, one for each of design.SkyStickers, in order; nil
// for one that does not parse.
func SkyStickers() []*ui.SVG { return skyStickers() }

var skyStickers = sync.OnceValue(func() []*ui.SVG {
	parsed := map[string]*ui.SVG{}
	out := make([]*ui.SVG, len(design.SkyStickers))
	for i, s := range design.SkyStickers {
		svg, ok := parsed[s.SVG]
		if !ok {
			if p, err := ui.ParseSVG([]byte(s.SVG)); err == nil {
				svg = p
			}
			parsed[s.SVG] = svg
		}
		out[i] = svg
	}
	return out
})
