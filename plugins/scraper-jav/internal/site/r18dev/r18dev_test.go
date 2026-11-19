package r18dev

import (
	"testing"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/replay"
)

func TestReplay(t *testing.T) { replay.Run(t, replay.Dir(), New()) }
