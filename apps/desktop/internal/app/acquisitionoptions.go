package app

import (
	"context"
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/proto"

	acquisitionv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/acquisition/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// optionsForm is the Options page's draft: the settings loaded, those as
// the draft started (with naming settings), and as edited, the lists as
// the text typed.
type optionsForm struct {
	loaded, from, draft     *acquisitionv1.AcquisitionSettings
	extensions, whitelisted string
}

// namingDefaults are the episode and folder templates' defaults, which
// empty ones use.
var namingDefaults = map[string]string{
	"standard": "{Series Title} - S{season:00}E{episode:00} - {Episode Title} {Quality Full}",
	"daily":    "{Series Title} - {Air-Date} - {Episode Title} {Quality Full}",
	"anime":    "{Series Title} - S{season:00}E{episode:00} - {Episode Title} {Quality Full}",
	"series":   "{Series Title}",
	"season":   "Season {season}",
	"specials": "Specials",
}

// enumChoice is a value of an enumeration and its label, a key of the
// strings (with a dot) or the label itself.
type enumChoice[E ~int32] struct {
	value E
	label string
}

var (
	colonChoices = []enumChoice[acquisitionv1.ColonReplacement]{
		{acquisitionv1.ColonReplacement_COLON_REPLACEMENT_SMART, "options.colonSmart"},
		{acquisitionv1.ColonReplacement_COLON_REPLACEMENT_DELETE, "options.colonDelete"},
		{acquisitionv1.ColonReplacement_COLON_REPLACEMENT_DASH, "options.colonDash"},
		{acquisitionv1.ColonReplacement_COLON_REPLACEMENT_SPACE_DASH, "options.colonSpaceDash"},
		{acquisitionv1.ColonReplacement_COLON_REPLACEMENT_SPACE_DASH_SPACE, "options.colonSpaceDashSpace"},
	}
	// The multi-episode styles, shown for episodes 6 to 8 of season 15.
	multiEpisodeChoices = []enumChoice[acquisitionv1.MultiEpisodeStyle]{
		{acquisitionv1.MultiEpisodeStyle_MULTI_EPISODE_STYLE_PREFIXED_RANGE, "S15E06-E08"},
		{acquisitionv1.MultiEpisodeStyle_MULTI_EPISODE_STYLE_RANGE, "S15E06-08"},
		{acquisitionv1.MultiEpisodeStyle_MULTI_EPISODE_STYLE_EXTEND, "S15E06-07-08"},
		{acquisitionv1.MultiEpisodeStyle_MULTI_EPISODE_STYLE_SCENE, "S15E06-E07-E08"},
		{acquisitionv1.MultiEpisodeStyle_MULTI_EPISODE_STYLE_REPEAT, "S15E06E07E08"},
		{acquisitionv1.MultiEpisodeStyle_MULTI_EPISODE_STYLE_DUPLICATE, "S15E06 - S15E07 - S15E08"},
	}
	titleChoices = []enumChoice[acquisitionv1.EpisodeTitleRequired]{
		{acquisitionv1.EpisodeTitleRequired_EPISODE_TITLE_REQUIRED_ALWAYS, "options.titleAlways"},
		{acquisitionv1.EpisodeTitleRequired_EPISODE_TITLE_REQUIRED_BULK_SEASON_RELEASES, "options.titleBulk"},
		{acquisitionv1.EpisodeTitleRequired_EPISODE_TITLE_REQUIRED_NEVER, "options.titleNever"},
	}
	properChoices = []enumChoice[acquisitionv1.ProperDownload]{
		{acquisitionv1.ProperDownload_PROPER_DOWNLOAD_PREFER_AND_UPGRADE, "options.propersUpgrade"},
		{acquisitionv1.ProperDownload_PROPER_DOWNLOAD_DO_NOT_UPGRADE, "options.propersNoUpgrade"},
		{acquisitionv1.ProperDownload_PROPER_DOWNLOAD_DO_NOT_PREFER, "options.propersNoPrefer"},
	}
)

// chooseEnum builds a choice among an enumeration's values, the unset
// value showing as fallback, and calls onChange when a new one is chosen.
func chooseEnum[E ~int32](label string, value *E, fallback E, list []enumChoice[E], onChange ...func(E)) {
	labels := make([]string, len(list))
	i := 0
	for j, x := range list {
		labels[j] = x.label
		if strings.Contains(x.label, ".") {
			labels[j] = style.T(x.label)
		}
		if x.value == *value || (*value == 0 && x.value == fallback) {
			i = j
		}
	}
	choose(label, &i, labels, func(i int) {
		*value = list[i].value
		if len(onChange) > 0 && onChange[0] != nil {
			onChange[0](*value)
		}
	})
}

// acquisitionOptionsPage builds the Options: how the server names what it
// imports, how it imports finished downloads, how often it checks
// download clients, which releases it takes, and the recycle bin.
func (a *App) acquisitionOptionsPage() {
	st := &a.settingsState.admin.acquisition
	f := &st.options
	a.backTo(style.T("settings.acquisition"), acquisitionPath("", ""))
	sectionHeader(style.T("options.options"), style.T("options.optionsMessage"))
	t := adminTask(a, &st.settings, "acquisition-settings", func(ctx context.Context, s string) (*acquisitionv1.AcquisitionSettings, error) {
		res, err := a.profileService(s).GetAcquisitionSettings(ctx, &acquisitionv1.GetAcquisitionSettingsRequest{})
		return res.GetSettings(), err
	})
	if taskStatus(t, func() { st.settings.key = "" }, nil) {
		return
	}
	// The settings saved: the draft with its lists, the text fields
	// trimmed, set even when empty.
	saved := func() *acquisitionv1.AcquisitionSettings {
		s := proto.CloneOf(f.draft)
		s.SetExtraFileExtensions(splitList(f.extensions, ","))
		s.SetWhitelistedHardcodedSubs(splitList(f.whitelisted, ","))
		s.SetRecycleBin(strings.TrimSpace(s.GetRecycleBin()))
		s.SetDownloadClientWorkingFolders(strings.TrimSpace(s.GetDownloadClientWorkingFolders()))
		return s
	}
	if t.value != f.loaded && (f.loaded == nil || proto.Equal(saved(), f.from)) {
		f.loaded, f.draft = t.value, proto.CloneOf(t.value)
		if !f.draft.HasNaming() {
			f.draft.SetNaming(&acquisitionv1.NamingSettings{})
		}
		f.extensions = strings.Join(t.value.GetExtraFileExtensions(), ", ")
		f.whitelisted = strings.Join(t.value.GetWhitelistedHardcodedSubs(), ", ")
		f.from = saved()
	}
	s, n := f.draft, f.draft.GetNaming()
	changed := !proto.Equal(saved(), f.from)
	if changed {
		st.notice = ""
	}
	toggle := func(g *settingsGroup, label, detail string, get func() bool, set func(bool)) {
		on := get()
		g.switchRow(label, detail, &on, set)
	}
	number := func(g *settingsGroup, label, detail string, value int32, lo, hi float64, set func(int32)) {
		g.row(label, detail, nil, func() {
			numberField(label, float64(value), lo, hi, 1, func(v float64) { set(int32(v)) })
		})
	}
	text := func(g *settingsGroup, label, detail, placeholder string, value *string, width float32) {
		g.row(label, detail, nil, func() {
			ui.TextInput(bindStringDirty(value)).Placeholder(placeholder).Style(mygostyle.Width(width)).Label(label)
		})
	}
	textFunc := func(g *settingsGroup, label, detail, placeholder string, get func() string, set func(string), width float32) {
		g.row(label, detail, nil, func() {
			v := get()
			ui.TextInput(bindSignal(&v, func(val string) {
				set(val)
				a.dirty()
			})).Placeholder(placeholder).Style(mygostyle.Width(width)).Label(label)
		})
	}
	template := func(g *settingsGroup, label, placeholder string, get func() string, set func(string)) {
		textFunc(g, label, "", placeholder, get, set, 384)
	}
	enum := func(g *settingsGroup, label, detail string, control func()) {
		g.row(label, detail, nil, control)
	}
	group("naming", style.T("options.naming"), "", func(g *settingsGroup) {
		toggle(g, style.T("options.replaceIllegal"), style.T("options.replaceIllegalDetail"), n.GetReplaceIllegalCharacters, n.SetReplaceIllegalCharacters)
		enum(g, style.T("options.colon"), "", func() {
			v := n.GetColonReplacement()
			chooseEnum(style.T("options.colon"), &v, acquisitionv1.ColonReplacement_COLON_REPLACEMENT_SMART, colonChoices, n.SetColonReplacement)
		})
	})
	group("movies", style.T("options.movieNaming"), "", func(g *settingsGroup) {
		toggle(g, style.T("options.renameMovies"), style.T("options.renameMoviesDetail"), n.GetRenameMovies, n.SetRenameMovies)
		template(g, style.T("options.movieFolder"), "", n.GetMovieFolderFormat, n.SetMovieFolderFormat)
		template(g, style.T("options.movieFile"), "", n.GetStandardMovieFormat, n.SetStandardMovieFormat)
	})
	group("episodes", style.T("options.episodeNaming"), style.T("options.namingFooter"), func(g *settingsGroup) {
		toggle(g, style.T("options.renameEpisodes"), style.T("options.renameMoviesDetail"), n.GetRenameEpisodes, n.SetRenameEpisodes)
		template(g, style.T("options.standardEpisode"), namingDefaults["standard"], n.GetStandardEpisodeFormat, n.SetStandardEpisodeFormat)
		template(g, style.T("options.dailyEpisode"), namingDefaults["daily"], n.GetDailyEpisodeFormat, n.SetDailyEpisodeFormat)
		template(g, style.T("options.animeEpisode"), namingDefaults["anime"], n.GetAnimeEpisodeFormat, n.SetAnimeEpisodeFormat)
		template(g, style.T("options.seriesFolder"), namingDefaults["series"], n.GetSeriesFolderFormat, n.SetSeriesFolderFormat)
		template(g, style.T("options.seasonFolder"), namingDefaults["season"], n.GetSeasonFolderFormat, n.SetSeasonFolderFormat)
		template(g, style.T("options.specialsFolder"), namingDefaults["specials"], n.GetSpecialsFolderFormat, n.SetSpecialsFolderFormat)
		enum(g, style.T("options.multiEpisode"), "", func() {
			v := n.GetMultiEpisodeStyle()
			chooseEnum(style.T("options.multiEpisode"), &v, acquisitionv1.MultiEpisodeStyle_MULTI_EPISODE_STYLE_PREFIXED_RANGE, multiEpisodeChoices, n.SetMultiEpisodeStyle)
		})
	})
	group("importing", style.T("options.importing"), "", func(g *settingsGroup) {
		toggle(g, style.T("options.completedHandling"), style.T("options.completedHandlingDetail"), s.GetCompletedDownloadHandling, s.SetCompletedDownloadHandling)
		toggle(g, style.T("options.hardlinks"), style.T("options.hardlinksDetail"), s.GetCopyUsingHardlinks, s.SetCopyUsingHardlinks)
		toggle(g, style.T("options.extraFiles"), "", s.GetImportExtraFiles, s.SetImportExtraFiles)
		if s.GetImportExtraFiles() {
			text(g, style.T("options.extensions"), style.T("options.extensionsDetail"), "srt", &f.extensions, 288)
		}
		toggle(g, style.T("options.deleteEmpty"), "", s.GetDeleteEmptyFolders, s.SetDeleteEmptyFolders)
		toggle(g, style.T("options.skipFreeSpace"), "", s.GetSkipFreeSpaceCheck, s.SetSkipFreeSpaceCheck)
		if !s.GetSkipFreeSpaceCheck() {
			number(g, style.T("options.minimumFreeSpace"), style.T("options.minimumFreeSpaceDetail"), s.GetMinimumFreeSpace(), 0, 1e9, s.SetMinimumFreeSpace)
		}
		enum(g, style.T("options.episodeTitle"), style.T("options.episodeTitleDetail"), func() {
			v := s.GetEpisodeTitleRequired()
			chooseEnum(style.T("options.episodeTitle"), &v, acquisitionv1.EpisodeTitleRequired_EPISODE_TITLE_REQUIRED_ALWAYS, titleChoices, s.SetEpisodeTitleRequired)
		})
		toggle(g, style.T("options.unmonitorMissing"), style.T("options.unmonitorMissingDetail"),
			s.GetAutoUnmonitorPreviouslyDownloadedEpisodes, s.SetAutoUnmonitorPreviouslyDownloadedEpisodes)
		textFunc(g, style.T("options.workingFolders"), style.T("options.workingFoldersDetail"), "_UNPACK_|_FAILED_", s.GetDownloadClientWorkingFolders, s.SetDownloadClientWorkingFolders, 288)
	})
	group("clients", style.T("options.downloadClients"), "", func(g *settingsGroup) {
		number(g, style.T("options.checkInterval"), style.T("options.checkIntervalDetail"), s.GetCheckFinishedInterval(), 1, 120, s.SetCheckFinishedInterval)
		toggle(g, style.T("options.redownload"), "", s.GetAutoRedownloadFailed, s.SetAutoRedownloadFailed)
		if s.GetAutoRedownloadFailed() {
			toggle(g, style.T("options.redownloadInteractive"), "", s.GetAutoRedownloadFailedFromInteractiveSearch, s.SetAutoRedownloadFailedFromInteractiveSearch)
		}
	})
	group("releases", style.T("options.releasesGroup"), "", func(g *settingsGroup) {
		enum(g, style.T("options.propers"), "", func() {
			v := s.GetPropers()
			chooseEnum(style.T("options.propers"), &v, acquisitionv1.ProperDownload_PROPER_DOWNLOAD_PREFER_AND_UPGRADE, properChoices, s.SetPropers)
		})
		toggle(g, style.T("options.indexerFlags"), "", s.GetPreferIndexerFlags, s.SetPreferIndexerFlags)
		toggle(g, style.T("options.selectPackFiles"), style.T("options.selectPackFilesDetail"), s.GetSelectPackFiles, s.SetSelectPackFiles)
		number(g, style.T("options.rssInterval"), style.T("options.rssIntervalDetail"), s.GetRssSyncInterval(), 0, 120, s.SetRssSyncInterval)
		number(g, style.T("options.maximumSize"), style.T("options.maximumSizeDetail"), s.GetMaximumSize(), 0, 1e9, s.SetMaximumSize)
		number(g, style.T("options.minimumAge"), style.T("options.minimumAgeDetail"), s.GetMinimumAge(), 0, 1e9, s.SetMinimumAge)
		number(g, style.T("options.retention"), style.T("options.retentionDetail"), s.GetRetention(), 0, 1e9, s.SetRetention)
		number(g, style.T("options.availabilityDelay"), style.T("options.availabilityDelayDetail"), s.GetAvailabilityDelay(), -365, 365, s.SetAvailabilityDelay)
		toggle(g, style.T("options.hardcodedSubs"), "", s.GetAllowHardcodedSubs, s.SetAllowHardcodedSubs)
		if !s.GetAllowHardcodedSubs() {
			text(g, style.T("options.whitelistedSubs"), style.T("options.whitelistedSubsDetail"), "kor, chi", &f.whitelisted, 288)
		}
	})
	group("recycle", style.T("options.recycleBin"), "", func(g *settingsGroup) {
		textFunc(g, style.T("options.recycleBin"), style.T("options.recycleBinDetail"), "/data/recycle", s.GetRecycleBin, s.SetRecycleBin, 288)
		if strings.TrimSpace(s.GetRecycleBin()) != "" {
			number(g, style.T("options.cleanupDays"), style.T("options.cleanupDaysDetail"), s.GetRecycleBinCleanupDays(), 0, 1e9, s.SetRecycleBinCleanupDays)
		}
	})
	a.acquisitionSave(style.T("action.save"), changed, changed, func() {
		settings := saved()
		a.acquisitionAction("save", func(ctx context.Context, server string) error {
			_, err := a.profileService(server).UpdateAcquisitionSettings(ctx, acquisitionv1.UpdateAcquisitionSettingsRequest_builder{Settings: settings}.Build())
			return err
		}, func() {
			f.loaded, st.notice = nil, "acquisition.saved"
		})
	})
}
