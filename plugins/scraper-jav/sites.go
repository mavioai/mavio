package main

import (
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/avbase"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/dmm"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/fc2"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/fc2cmadb"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/fc2ppvdb"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/javarchive"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/javbus"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/javdb"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/javten"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/kmib"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/onepondo"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/r18dev"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/seesaa"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// sites returns every site the plugin reads, by name.
func sites() map[string]source.Source {
	out := map[string]source.Source{}
	for _, s := range []source.Source{
		r18dev.New(), dmm.New(), avbase.New(), javbus.New(), javdb.New(), onepondo.New(),
		fc2.New(), fc2cmadb.New(), fc2ppvdb.New(), javten.New(), javarchive.New(),
		seesaa.NewSougouwiki(), seesaa.NewAVNeme(), kmib.New(),
	} {
		out[s.Config().Name] = s
	}
	return out
}
