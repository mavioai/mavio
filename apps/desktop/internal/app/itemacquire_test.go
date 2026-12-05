package app

import (
	"slices"
	"testing"

	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
)

func TestDetailsValueLinks(t *testing.T) {
	h := newHarness(t, true, 1280, 2600)
	server := h.core.s.Server.ID
	library := h.core.s.Items["orbit"].Library
	for _, tc := range []struct {
		click, path, pill string
	}{
		{"Northlight Pictures", "/library/" + server + "/" + library + "?studio=Northlight+Pictures", "Studio: Northlight Pictures"},
		{"space station", "/library/" + server + "/" + library + "?tag=space+station", "Keyword: space station"},
	} {
		h.app.router.Push("/item/" + server + "/orbit")
		h.settle()
		if err := h.tt.Click(tc.click); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if got := h.app.router.Location(); got != tc.path {
			t.Errorf("location = %q, want = %q", got, tc.path)
		}
		h.app.libraryStates[key(server, library)].tab = 1
		h.settle()
		if !h.tt.HasText(tc.pill) {
			t.Errorf("library has no %q; texts = %q", tc.pill, h.tt.Texts())
		}
		h.core.mu.Lock()
		var tag, studio string
		for _, r := range h.core.requests {
			if r.HasListLibraryItems() {
				tag, studio = r.GetListLibraryItems().GetFilter().GetTag(), r.GetListLibraryItems().GetFilter().GetStudio()
			}
		}
		h.core.mu.Unlock()
		if got := tag + studio; got != tc.click {
			t.Errorf("filter = %q, want = %q", got, tc.click)
		}
		if err := h.tt.Click(tc.pill); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if got, want := h.app.router.Location(), "/library/"+server+"/"+library; got != want {
			t.Errorf("location = %q, want = %q", got, want)
		}
	}
}

func TestDetailsAcquisition(t *testing.T) {
	h := newHarness(t, true, 1280, 3200)
	server := h.core.s.Server.ID
	w := h.core.wanted
	w.movies = append(w.movies, acquisitionv1.WantedMovie_builder{
		ItemId: new("orbit"), Name: new("Orbit"), Wanted: acquisitionv1.Wanted_builder{ItemId: new("orbit"), Monitored: new(true), QualityProfileId: new("hd")}.Build(),
	}.Build())
	d := h.core.downloads
	d.queue = append(d.queue, acquisitionv1.QueueItem_builder{
		Id: new("q-orbit"), ItemId: new("orbit"), ItemName: new("Orbit"), Title: new("Orbit.2024.2160p.WEB-DL"), Size: new(int64(8_000_000_000)),
		RemainingSize: new(int64(6_000_000_000)), State: new(acquisitionv1.DownloadState_DOWNLOAD_STATE_DOWNLOADING),
	}.Build())
	h.app.router.Push("/item/" + server + "/orbit")
	h.settle()
	for _, want := range []string{"Downloading 25%", "Acquisition", "Monitored", "Quality Profile", "HD-1080p", "Orbit.2024.2160p.WEB-DL", "Title Rules", "No title rules."} {
		if !h.tt.HasText(want) {
			t.Errorf("details have no %q; texts = %q", want, h.tt.Texts())
		}
	}
	if h.tt.HasText("Dune.2021.1080p.BluRay.x265-GRP") {
		t.Errorf("details show another item's download")
	}
	h.save(shots, "details-acquisition")

	if err := h.tt.Click("Automatic Search"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !slices.Contains(w.searched, "orbit") {
		t.Errorf("searched = %q, want = orbit", w.searched)
	}

	if err := h.tt.Click("Interactive Search"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	for _, want := range []string{"Releases of The Long Orbit", "Orbit.2024.1080p.BluRay.x265-GRP", "CAM is not wanted in profile", "x265 · Score 10", "2 failed: timed out"} {
		if !h.tt.HasText(want) {
			t.Errorf("releases have no %q; texts = %q", want, h.tt.Texts())
		}
	}
	h.save(shots, "details-releases")
	if err := h.tt.Click("Grab"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got, want := d.grabbed, []string{"orbit Orbit.2024.1080p.BluRay.x265-GRP"}; !slices.Equal(got, want) {
		t.Errorf("grabbed = %q, want = %q", got, want)
	}
	if !h.tt.HasText("Grabbed") {
		t.Errorf("the release grabbed shows no Grabbed")
	}
	if err := h.tt.Click("Done"); err != nil {
		t.Fatal(err)
	}
	h.settle()

	if err := h.tt.Click("Monitored"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if n := len(w.updated); n == 0 || w.updated[n-1].GetMonitored() || w.updated[n-1].GetQualityProfileId() != "hd" {
		t.Errorf("updated = %v, want = orbit unmonitored, its profile kept", w.updated)
	}
	if !h.tt.HasText("Not wanted: the server doesn't acquire it.") {
		t.Errorf("details do not tell orbit is not wanted; texts = %q", h.tt.Texts())
	}
}

func TestDetailsSubtitles(t *testing.T) {
	h := newHarness(t, true, 1280, 3600)
	server := h.core.s.Server.ID
	subs := h.core.subtitles
	calls := func() []string {
		subs.mu.Lock()
		defer subs.mu.Unlock()
		return slices.Clone(subs.calls)
	}
	h.app.router.Push("/item/" + server + "/orbit")
	h.settle()
	for _, want := range []string{"Subtitles", "Subtitle Profile", "French", "French (Forced)", "Present", "Orbit.en.srt · SRT", "SDH · Embedded #3 · SUBRIP · Not counted", "Embedded #5 · ASS · Not counted", "Extract"} {
		if !h.tt.HasText(want) {
			t.Errorf("details have no %q; texts = %q", want, h.tt.Texts())
		}
	}
	// The subtitle on cloud storage is neither extracted nor translated;
	// each button's label is a text as well as its text.
	for _, label := range []string{"Extract", "Translate"} {
		want := map[string]int{"Extract": 2, "Translate": 4}[label]
		if got := countText(h.tt.Texts(), label); got != want {
			t.Errorf("%d %q, want %d", got, label, want)
		}
	}
	h.save(shots, "details-subtitles")

	for _, step := range []struct {
		clicks []string
		want   string
	}{
		{[]string{"Extract"}, "extract 3"},
		{[]string{"Sync", "Sync, English"}, "sync /media/Orbit/Orbit.en.srt "},
		{[]string{"Delete", "Delete"}, "delete /media/Orbit/Orbit.en.srt"},
	} {
		for _, label := range step.clicks {
			if err := h.tt.Click(label); err != nil {
				t.Fatal(err)
			}
			h.settle()
		}
		if got := calls(); !slices.Contains(got, step.want) {
			t.Errorf("calls = %q, want %q", got, step.want)
		}
	}
	if h.tt.HasText("Orbit.en.srt · SRT") {
		t.Errorf("the subtitle deleted still shows")
	}

	// The sidebar's Search comes first.
	h.app.detailStates[key(server, "orbit")].subs.searching = true
	h.settle()
	for _, want := range []string{"Subtitles for The Long Orbit", "Orbit.2024.1080p.BluRay", "French (Forced) · 92% match · opensubtitles · ana · SRT", "Not matched: source", "podnapisi failed"} {
		if !h.tt.HasText(want) {
			t.Errorf("search has no %q; texts = %q", want, h.tt.Texts())
		}
	}
	h.save(shots, "details-subtitle-search")
	if err := h.tt.Click("Download"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got, want := "download orbit opensubtitles/os-1 fr", calls(); !slices.Contains(want, got) {
		t.Errorf("calls = %q, want %q", want, got)
	}
	if !h.tt.HasText("Downloaded") {
		t.Errorf("the subtitle downloaded shows no Downloaded")
	}
}

// TestDetailsNotDownloaded checks that a monitored movie the library has
// no file for says so on its details, an administrator searching for it
// there.
func TestDetailsNotDownloaded(t *testing.T) {
	h := newHarness(t, true, 1280, 900)
	server := h.core.s.Server.ID
	h.core.missing = "orbit"
	h.app.router.Push("/item/" + server + "/orbit")
	h.settle()
	for _, want := range []string{"Not downloaded", "Automatic Search"} {
		if !h.tt.HasText(want) {
			t.Errorf("details have no %q; texts = %q", want, h.tt.Texts())
		}
	}
	if slices.Contains(h.tt.Texts(), "Play") {
		t.Errorf("details of a missing movie show Play; texts = %q", h.tt.Texts())
	}
	if err := h.tt.Click("Automatic Search"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	w := h.core.wanted
	w.mu.Lock()
	defer w.mu.Unlock()
	if !slices.Contains(w.searched, "orbit") {
		t.Errorf("searched = %q, want = orbit", w.searched)
	}
}

func TestJAVAcquirable(t *testing.T) {
	jav := libraryv1.Item_builder{Kind: libraryv1.ItemKind_ITEM_KIND_JAV.Enum(), Code: new("SSIS-001"), Name: new("Title")}.Build()
	if !acquirable(jav.GetKind()) || !whole(jav.GetKind()) {
		t.Errorf("acquirable, whole = %v, %v, want = a JAV work wanted on its own", acquirable(jav.GetKind()), whole(jav.GetKind()))
	}
	for _, tc := range []struct {
		it   *libraryv1.Item
		want string
	}{
		{jav, "SSIS-001 Title"},
		{libraryv1.Item_builder{Kind: libraryv1.ItemKind_ITEM_KIND_JAV.Enum(), Code: new("SSIS-001"), Name: new("SSIS-001")}.Build(), "SSIS-001"},
		{libraryv1.Item_builder{Kind: libraryv1.ItemKind_ITEM_KIND_MOVIE.Enum(), Code: new("X-1"), Name: new("Orbit")}.Build(), "Orbit"},
	} {
		if got := itemTitle(tc.it); got != tc.want {
			t.Errorf("itemTitle(%v) = %q, want = %q", tc.it.GetName(), got, tc.want)
		}
	}
}

// countText counts the texts that are text.
func countText(texts []string, text string) int {
	n := 0
	for _, t := range texts {
		if t == text {
			n++
		}
	}
	return n
}
