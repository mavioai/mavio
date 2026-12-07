package core

import (
	"errors"
	"slices"
	"testing"
	"time"
)

// validator is a domain value with invariants.
type validator interface{ Validate() error }

func TestAcquisitionValidate(t *testing.T) {
	id := NewID()
	profile := func(change func(*QualityProfile)) validator {
		p := QualityProfile{ID: id, Kind: KindMovie, Name: "HD", Cutoff: 7, Items: []QualityProfileItem{{Quality: 7, Allowed: true}}}
		change(&p)
		return &p
	}
	delay := func(change func(*DelayProfile)) validator {
		p := DelayProfile{ID: id, Default: true, EnableUsenet: true, EnableTorrent: true, PreferredProtocol: ProtocolUsenet}
		change(&p)
		return &p
	}
	settings := func(change func(*AcquisitionSettings)) validator {
		s := DefaultAcquisitionSettings()
		change(&s)
		return &s
	}
	tests := []struct {
		name string
		v    validator
		ok   bool
	}{
		{"definition", &QualityDefinition{Kind: KindMovie, Quality: 7, Title: "Bluray-1080p", MinSize: 2, MaxSize: 100, PreferredSize: 95}, true},
		{"definition of JAV works", &QualityDefinition{Kind: KindJAV, Quality: 0, Title: "Unknown", PreferredSize: 95}, true},
		{"definition of an episode", &QualityDefinition{Kind: KindEpisode, Quality: 7, Title: "Bluray-1080p"}, false},
		{"definition above maximum", &QualityDefinition{Kind: KindMovie, Quality: 7, Title: "Bluray-1080p", MinSize: 10, MaxSize: 5}, false},
		{"definition preferring outside", &QualityDefinition{Kind: KindSeries, Quality: 7, Title: "Bluray-1080p", MaxSize: 5, PreferredSize: 6}, false},
		{"profile", profile(func(*QualityProfile) {}), true},
		{"profile of JAV works", profile(func(p *QualityProfile) { p.Kind = KindJAV }), true},
		{"profile without a name", profile(func(p *QualityProfile) { p.Name = " " }), false},
		{"profile without items", profile(func(p *QualityProfile) { p.Items = nil }), false},
		{"profile scoring twice", profile(func(p *QualityProfile) {
			f := NewID()
			p.FormatScores = []FormatScore{{FormatID: f, Score: 1}, {FormatID: f, Score: 2}}
		}), false},
		{"custom format", &CustomFormat{ID: id, Name: "x265", Specifications: []CustomFormatSpec{{Kind: SpecReleaseTitle, Name: "x265", Value: `x265`}}}, true},
		{"custom format of unknown kind", &CustomFormat{ID: id, Name: "x265", Specifications: []CustomFormatSpec{{Kind: "codec", Name: "x265"}}}, false},
		{"default delay profile", delay(func(*DelayProfile) {}), true},
		{"default delay profile with tags", delay(func(p *DelayProfile) { p.Tags = []string{"anime"} }), false},
		{"delay profile without tags", delay(func(p *DelayProfile) { p.Default = false }), false},
		{"delay profile without protocols", delay(func(p *DelayProfile) { p.EnableUsenet, p.EnableTorrent = false, false }), false},
		{"delay profile with a negative delay", delay(func(p *DelayProfile) { p.UsenetDelay = -time.Minute }), false},
		{"release profile", &ReleaseProfile{ID: id, Required: []string{"/WEB\\b/i"}}, true},
		{"release profile without terms", &ReleaseProfile{ID: id}, false},
		{"release profile with an empty term", &ReleaseProfile{ID: id, Ignored: []string{" "}}, false},
		{"wanted", &Wanted{ItemID: id, QualityProfileID: id, MinimumAvailability: AvailabilityReleased}, true},
		{"wanted without a profile", &Wanted{ItemID: id}, false},
		{"wanted with unknown availability", &Wanted{ItemID: id, QualityProfileID: id, MinimumAvailability: "tba"}, false},
		{"download", &Download{ID: id, ItemID: id, PluginID: "p", ClientID: "c", DownloadID: "d", Protocol: ProtocolTorrent, State: DownloadDownloading}, true},
		{"download without a client", &Download{ID: id, ItemID: id, Protocol: ProtocolTorrent, State: DownloadDownloading}, false},
		{"download of unknown state", &Download{ID: id, ItemID: id, PluginID: "p", ClientID: "c", DownloadID: "d", Protocol: ProtocolTorrent, State: "paused"}, false},
		{"history event", &HistoryEvent{ID: id, ItemID: id, Type: HistoryGrabbed, Date: time.Now()}, true},
		{"history event of unknown type", &HistoryEvent{ID: id, ItemID: id, Type: "searched", Date: time.Now()}, false},
		{"blocklist entry", &BlocklistEntry{ID: id, ItemID: id, SourceTitle: "Movie.2024", Date: time.Now(), Protocol: ProtocolUsenet}, true},
		{"blocklist entry without a title", &BlocklistEntry{ID: id, ItemID: id, Date: time.Now(), Protocol: ProtocolUsenet}, false},
		{"pending release", &PendingRelease{ID: id, ItemID: id, Added: time.Now(), Reason: PendingDelay, Release: []byte(`{}`)}, true},
		{"pending release without a release", &PendingRelease{ID: id, ItemID: id, Added: time.Now(), Reason: PendingDelay}, false},
		{"download path mapping", &DownloadPathMapping{ID: id, PluginID: "p", ClientID: "c", RemotePath: "/downloads/", LocalPath: `D:\downloads`}, true},
		{"download path mapping to a remote", &DownloadPathMapping{ID: id, PluginID: "p", ClientID: "c", RemotePath: "/downloads/", LocalPath: "remote:nas:downloads"}, true},
		{"download path mapping to a remote's root", &DownloadPathMapping{ID: id, PluginID: "p", ClientID: "c", RemotePath: "/downloads/", LocalPath: "remote:nas:"}, true},
		{"download path mapping out of a remote", &DownloadPathMapping{ID: id, PluginID: "p", ClientID: "c", RemotePath: "/downloads/", LocalPath: "remote:nas:a/../.."}, false},
		{"download path mapping without a client", &DownloadPathMapping{ID: id, PluginID: "p", RemotePath: "/downloads/", LocalPath: "/mnt"}, false},
		{"download path mapping to a relative path", &DownloadPathMapping{ID: id, PluginID: "p", ClientID: "c", RemotePath: "/downloads/", LocalPath: "downloads"}, false},
		{"acquisition settings", settings(func(*AcquisitionSettings) {}), true},
		{"RSS sync disabled", settings(func(s *AcquisitionSettings) { s.RSSSyncInterval = 0 }), true},
		{"RSS sync too often", settings(func(s *AcquisitionSettings) { s.RSSSyncInterval = 5 }), false},
		{"relative recycle bin", settings(func(s *AcquisitionSettings) { s.RecycleBin = "trash" }), false},
		{"unknown propers setting", settings(func(s *AcquisitionSettings) { s.Propers = "always" }), false},
		{"no movie file format", settings(func(s *AcquisitionSettings) { s.Naming.StandardMovieFormat = "" }), false},
		{"default episode formats", settings(func(s *AcquisitionSettings) { s.Naming.StandardEpisodeFormat, s.Naming.MultiEpisodeStyle = "", "" }), true},
		{"unknown multi-episode style", settings(func(s *AcquisitionSettings) { s.Naming.MultiEpisodeStyle = "triple" }), false},
		{"unknown episode title requirement", settings(func(s *AcquisitionSettings) { s.EpisodeTitleRequired = "sometimes" }), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.v.Validate()
			if (err == nil) != tt.ok || err != nil && !errors.Is(err, ErrInvalid) {
				t.Errorf("Validate() = %v, want ok = %v", err, tt.ok)
			}
		})
	}
}

func TestDownloadStateFinished(t *testing.T) {
	for _, s := range DownloadStates {
		want := s == DownloadImported || s == DownloadFailed || s == DownloadIgnored
		if got := s.Finished(); got != want {
			t.Errorf("%s.Finished() = %v, want = %v", s, got, want)
		}
	}
}

func TestWorkingFolders(t *testing.T) {
	tests := []struct {
		setting string
		want    []string
	}{
		{"", []string{"_UNPACK_", "_FAILED_"}},
		{"  ", []string{"_UNPACK_", "_FAILED_"}},
		{"_TMP_", []string{"_TMP_"}},
		{" _TMP_ || .partial ", []string{"_TMP_", ".partial"}},
	}
	for _, tt := range tests {
		s := AcquisitionSettings{DownloadClientWorkingFolders: tt.setting}
		if got := s.WorkingFolders(); !slices.Equal(got, tt.want) {
			t.Errorf("WorkingFolders(%q) = %q, want = %q", tt.setting, got, tt.want)
		}
	}
}

func TestTitleRuleValidate(t *testing.T) {
	ok := TitleRule{ID: NewID(), Line: "旧名 => 新名", Kind: TitleRuleReplace, Enabled: true}
	for _, tt := range []struct {
		name   string
		change func(r *TitleRule)
		valid  bool
	}{
		{"valid", func(*TitleRule) {}, true},
		{"no id", func(r *TitleRule) { r.ID = ID{} }, false},
		{"empty", func(r *TitleRule) { r.Line = " " }, false},
		{"comment", func(r *TitleRule) { r.Line = "# note" }, false},
		{"two lines", func(r *TitleRule) { r.Line = "a\nb" }, false},
		{"unknown kind", func(r *TitleRule) { r.Kind = "x" }, false},
		{"negative position", func(r *TitleRule) { r.Position = -1 }, false},
	} {
		r := ok
		tt.change(&r)
		if err := r.Validate(); (err == nil) != tt.valid {
			t.Errorf("%s: Validate() = %v, want valid = %v", tt.name, err, tt.valid)
		}
	}
}

func TestLibraryRule(t *testing.T) {
	lib := NewID()
	cnAnime := LibraryRule{
		ID: NewID(), Name: "国漫", Kind: KindSeries, Enabled: true, LibraryID: lib,
		Genres: []string{"tmdb:16"}, Countries: []string{"CN", "TW", "HK"},
	}
	western := LibraryRule{
		ID: NewID(), Name: "欧美剧", Kind: KindSeries, Enabled: true, LibraryID: lib, Position: 1,
		Genres: []string{"!tmdb:16", "!tmdb:99"}, Countries: []string{"US", "GB", "FR"},
	}
	recent := LibraryRule{ID: NewID(), Name: "Recent", Kind: KindMovie, Enabled: true, LibraryID: lib, YearFrom: 2020}
	tests := []struct {
		name    string
		rule    LibraryRule
		subject LibraryRuleSubject
		want    bool
	}{
		{"genre and country", cnAnime, LibraryRuleSubject{Kind: KindSeries, Countries: []string{"cn"}, GenreKeys: []string{"tmdb:16", "tmdb:18"}}, true},
		{"country missing", cnAnime, LibraryRuleSubject{Kind: KindSeries, Countries: []string{"JP"}, GenreKeys: []string{"tmdb:16"}}, false},
		{"other kind", cnAnime, LibraryRuleSubject{Kind: KindMovie, Countries: []string{"CN"}, GenreKeys: []string{"tmdb:16"}}, false},
		{"negated genres absent", western, LibraryRuleSubject{Kind: KindSeries, Countries: []string{"US"}, GenreKeys: []string{"tmdb:18"}}, true},
		{"negated genre present", western, LibraryRuleSubject{Kind: KindSeries, Countries: []string{"US"}, GenreKeys: []string{"tmdb:16"}}, false},
		{"year in range", recent, LibraryRuleSubject{Kind: KindMovie, Year: 2024}, true},
		{"year before", recent, LibraryRuleSubject{Kind: KindMovie, Year: 2019}, false},
		{"year unknown", recent, LibraryRuleSubject{Kind: KindMovie}, false},
		{"disabled", LibraryRule{Kind: KindMovie, LibraryID: lib}, LibraryRuleSubject{Kind: KindMovie}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.rule.Matches(tt.subject); got != tt.want {
				t.Errorf("Matches() = %v, want = %v", got, tt.want)
			}
		})
	}
	got, ok := MatchLibraryRule([]LibraryRule{cnAnime, western}, LibraryRuleSubject{Kind: KindSeries, Countries: []string{"GB"}})
	if !ok || got.ID != western.ID {
		t.Errorf("MatchLibraryRule() = %v, %v; want the western rule", got.Name, ok)
	}
	for _, bad := range []LibraryRule{
		{ID: NewID(), Kind: KindMovie, LibraryID: lib},
		{ID: NewID(), Name: "x", Kind: KindSeason, LibraryID: lib},
		{ID: NewID(), Name: "x", Kind: KindMovie},
		{ID: NewID(), Name: "x", Kind: KindMovie, LibraryID: lib, YearFrom: 2020, YearTo: 2010},
		{ID: NewID(), Name: "x", Kind: KindMovie, LibraryID: lib, Genres: []string{"!"}},
	} {
		if err := bad.Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("Validate(%+v) = %v, want ErrInvalid", bad, err)
		}
	}
	if err := cnAnime.Validate(); err != nil {
		t.Errorf("Validate() = %v", err)
	}
}
