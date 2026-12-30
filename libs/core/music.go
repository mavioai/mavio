package core

import (
	"fmt"
	"slices"
	"time"
)

// CoverPalette stores cover-driven theme colors extracted from artwork.
type CoverPalette struct {
	Dominant     string `json:"dominant,omitempty"`
	Vibrant      string `json:"vibrant,omitempty"`
	Muted        string `json:"muted,omitempty"`
	DarkSurface  string `json:"dark_surface,omitempty"`
	LightSurface string `json:"light_surface,omitempty"`
	Accent       string `json:"accent,omitempty"`
}

// MusicLibraryScope controls whether a user's default Music Library view shows
// their personal shelf or the entire shared server catalog.
type MusicLibraryScope string

// Music library scopes.
const (
	MusicScopeServer   MusicLibraryScope = ""
	MusicScopePersonal MusicLibraryScope = "personal"
)

// Valid reports whether s is a known music library scope.
func (s MusicLibraryScope) Valid() bool {
	return s == MusicScopeServer || s == MusicScopePersonal
}

// PlaylistMode distinguishes manual playlists, rule-driven smart playlists, and
// managed rotating Flows.
type PlaylistMode string

// Playlist modes.
const (
	PlaylistManual PlaylistMode = ""
	PlaylistSmart  PlaylistMode = "smart"
	PlaylistFlow   PlaylistMode = "flow"
)

// Valid reports whether m is a known playlist mode.
func (m PlaylistMode) Valid() bool {
	return m == PlaylistManual || m == PlaylistSmart || m == PlaylistFlow
}

// SmartRule is a single predicate in a smart playlist rule tree (compatible
// with Aurral smart playlists and Navidrome .nsp files).
type SmartRule struct {
	// Field names the track attribute, e.g. "genre", "artist", "album",
	// "year", "bpm", "energy", "valence", "danceability", "acousticness",
	// "play_count", "rating", "favorite", "last_played_days", "date_added_days",
	// "format", "lossless", "key", "duration_sec".
	Field string `json:"field"`
	// Operator: "is", "is_not", "contains", "not_contains", "starts_with",
	// "gt", "gte", "lt", "lte", "in_range", "in_last_days", "not_in_last_days".
	Operator string `json:"operator"`
	// Value is the comparison scalar or lower bound (as string/number/bool).
	Value string `json:"value"`
	// Value2 is the optional upper bound for "in_range".
	Value2 string `json:"value2,omitempty"`
}

// SmartRuleGroup combines rules and nested groups with "all" (AND) or "any" (OR).
type SmartRuleGroup struct {
	Match  string           `json:"match"` // "all" or "any"
	Rules  []SmartRule      `json:"rules,omitempty"`
	Groups []SmartRuleGroup `json:"groups,omitempty"`
	SortBy string           `json:"sort_by,omitempty"`
	Order  string           `json:"order,omitempty"` // "asc" or "desc"
	Limit  int              `json:"limit,omitempty"`
}

// AudioAnalysis holds acoustic features extracted from a track by the in-core
// DSP WASM analyzer and (optionally) neural embeddings from audio-analysis.
type AudioAnalysis struct {
	ItemID         ID
	LoudnessLUFS   float64
	TruePeakDBTP   float64
	FadeIn         time.Duration
	FadeOut        time.Duration
	BPM            float64
	BPMConfidence  float64
	Key            string
	KeyConfidence  float64
	Energy         float64
	Danceability   float64
	Valence        float64
	Acousticness   float64
	WaveformPeaks  []uint8
	Fingerprint    string
	Embedding      []float32
	EmbeddingModel string
	AnalyzedAt     time.Time
}

// Validate checks AudioAnalysis invariants.
func (a *AudioAnalysis) Validate() error {
	if a.ItemID.IsZero() {
		return fmt.Errorf("%w: audio analysis requires item ID", ErrInvalid)
	}
	if a.BPM < 0 || a.FadeIn < 0 || a.FadeOut < 0 {
		return fmt.Errorf("%w: audio analysis %s has negative BPM or fade timestamp", ErrInvalid, a.ItemID)
	}
	return nil
}

// UserLibraryEntry records an artist, album, or track saved to a user's
// personal music shelf without duplicating media files on disk.
type UserLibraryEntry struct {
	ID      ID
	UserID  ID
	ItemID  ID
	Kind    ItemKind
	Pinned  bool
	AddedAt time.Time
}

// Validate checks UserLibraryEntry invariants.
func (e *UserLibraryEntry) Validate() error {
	switch {
	case e.ID.IsZero() || e.UserID.IsZero() || e.ItemID.IsZero():
		return fmt.Errorf("%w: user library entry requires ID, user ID and item ID", ErrInvalid)
	case !slices.Contains([]ItemKind{KindMusicArtist, KindMusicAlbum, KindTrack, KindMusicVideo}, e.Kind):
		return fmt.Errorf("%w: user library entry %s has unsupported kind %q", ErrInvalid, e.ID, e.Kind)
	}
	return nil
}

// Track media types for TrackSourceMapping, MixedPlaylistEntry, and QueueEntry.
const (
	TrackMediaTypeAudio = "audio"
	TrackMediaTypeVideo = "video"
	// LocalMusicVideoPluginID is the reserved plugin_id sentinel for local/cloud
	// KindMusicVideo items bound inside TrackSourceMapping (media_type = "video").
	LocalMusicVideoPluginID = "local"
)

// NormalizeTrackMediaType normalizes an empty or unknown media type to "audio".
func NormalizeTrackMediaType(mt string) string {
	if mt == TrackMediaTypeVideo {
		return TrackMediaTypeVideo
	}
	return TrackMediaTypeAudio
}

// PlayEvent content kinds distinguish regular audio plays from short MVs and
// long-form concerts (>15 min).
const (
	PlayContentTrack   = "track"
	PlayContentMV      = "mv"
	PlayContentConcert = "concert"
)

// NormalizePlayContentKind normalizes an empty or unknown content kind to "track".
func NormalizePlayContentKind(k string) string {
	switch k {
	case PlayContentMV, PlayContentConcert:
		return k
	default:
		return PlayContentTrack
	}
}

// Queue playback modes preserve whether a queue originated from an MV
// channel/playlist or a regular audio queue.
const (
	QueuePlaybackAudio = "audio"
	QueuePlaybackMV    = "mv"
)

// NormalizeQueuePlaybackMode normalizes an empty or unknown playback mode to "audio".
func NormalizeQueuePlaybackMode(mode string) string {
	if mode == QueuePlaybackMV {
		return QueuePlaybackMV
	}
	return QueuePlaybackAudio
}

// PlayEvent is an append-only listening record powering 30-day top plays,
// On Repeat, Year in Review, Taste Groups, cross-source Recently Played, and
// external scrobbling. Either ItemID (local/cloud item) or ExternalKey
// (streaming track) must be set.
type PlayEvent struct {
	ID             ID
	UserID         ID
	ItemID         ID
	AlbumID        ID
	ArtistName     string
	PlayedAt       time.Time
	DurationPlayed time.Duration
	TrackDuration  time.Duration
	Completed      bool
	Source         string // "library", "flow", "radio", "jam", "subsonic", "streaming"
	ContentKind    string // "track" (default), "mv", or "concert"
	Scrobbled      bool
	Imported       bool
	// Online/streaming track identity and snapshot metadata (empty for pure local plays).
	ExternalKey   string
	PluginID      string
	PluginName    string
	ExternalIDKey string
	ExternalID    string
	Title         string
	AlbumName     string
	CoverURL      string
	ArtistID      string
	AlbumExtID    string
}

// Validate checks PlayEvent invariants.
func (e *PlayEvent) Validate() error {
	if e.ID.IsZero() || e.UserID.IsZero() || (e.ItemID.IsZero() && e.ExternalKey == "") {
		return fmt.Errorf("%w: play event requires ID, user ID and item ID or external key", ErrInvalid)
	}
	if e.DurationPlayed < 0 || e.TrackDuration < 0 {
		return fmt.Errorf("%w: play event %s has negative duration", ErrInvalid, e.ID)
	}
	return nil
}

// MixedPlaylistEntry represents an ordered entry inside a Mavio playlist that
// can reference either a local/cloud library ItemID or an online streaming
// track (or both when matched).
type MixedPlaylistEntry struct {
	ID            ID
	PlaylistID    ID
	Position      int
	ItemID        ID
	PluginID      string
	PluginName    string
	ExternalIDKey string
	ExternalID    string
	Title         string
	Artist        string
	ArtistID      string
	Album         string
	AlbumID       string
	CoverURL      string
	DurationMs    int64
	MediaType     string // "audio" (default) or "video"
	MvID          string
	AddedAt       time.Time
}

// Validate checks MixedPlaylistEntry invariants.
func (e *MixedPlaylistEntry) Validate() error {
	if e.ID.IsZero() || e.PlaylistID.IsZero() {
		return fmt.Errorf("%w: mixed playlist entry requires ID and playlist ID", ErrInvalid)
	}
	if e.ItemID.IsZero() && (e.PluginID == "" || e.ExternalID == "") {
		return fmt.Errorf("%w: mixed playlist entry %s requires item ID or plugin track reference", ErrInvalid, e.ID)
	}
	if e.Position < 0 || e.DurationMs < 0 {
		return fmt.Errorf("%w: mixed playlist entry %s has negative position or duration", ErrInvalid, e.ID)
	}
	return nil
}

// RepeatMode is a queue's repeat behavior.
type RepeatMode string

// Repeat modes.
const (
	RepeatOff RepeatMode = ""
	RepeatAll RepeatMode = "all"
	RepeatOne RepeatMode = "one"
)

// Valid reports whether r is a known repeat mode.
func (r RepeatMode) Valid() bool {
	return r == RepeatOff || r == RepeatAll || r == RepeatOne
}

// QueueEntry represents a single item inside a persistent cross-device PlayQueue,
// supporting both local/cloud library items and online streaming tracks.
type QueueEntry struct {
	ItemID        ID     `json:"item_id,omitempty"`
	PluginID      string `json:"plugin_id,omitempty"`
	PluginName    string `json:"plugin_name,omitempty"`
	ExternalIDKey string `json:"external_id_key,omitempty"`
	ExternalID    string `json:"external_id,omitempty"`
	Title         string `json:"title,omitempty"`
	Artist        string `json:"artist,omitempty"`
	ArtistID      string `json:"artist_id,omitempty"`
	Album         string `json:"album,omitempty"`
	AlbumID       string `json:"album_id,omitempty"`
	CoverURL      string `json:"cover_url,omitempty"`
	DurationMs    int64  `json:"duration_ms,omitempty"`
	LocalItemID   string `json:"local_item_id,omitempty"`
	MediaType     string `json:"media_type,omitempty"`
	MvID          string `json:"mv_id,omitempty"`
}

// PlayQueue is a user's persistent cross-device playback queue.
type PlayQueue struct {
	ID           ID
	UserID       ID
	DeviceID     string
	ItemIDs      []ID
	Entries      []QueueEntry
	PlaybackMode string // "audio" (default) or "mv"
	CurrentIndex int
	Position     time.Duration
	Shuffle      bool
	Repeat       RepeatMode
	UpdatedAt    time.Time
}

// Validate checks PlayQueue invariants.
func (q *PlayQueue) Validate() error {
	if q.ID.IsZero() || q.UserID.IsZero() {
		return fmt.Errorf("%w: play queue requires ID and user ID", ErrInvalid)
	}
	if q.CurrentIndex < 0 || q.Position < 0 {
		return fmt.Errorf("%w: play queue %s has negative index or position", ErrInvalid, q.ID)
	}
	if !q.Repeat.Valid() {
		return fmt.Errorf("%w: play queue %s has unknown repeat mode %q", ErrInvalid, q.ID, q.Repeat)
	}
	return nil
}

// FlowSeedKind describes what seeds a managed rotating Flow playlist.
type FlowSeedKind string

// Flow seed kinds.
const (
	FlowSeedArtist FlowSeedKind = "artist"
	FlowSeedGenre  FlowSeedKind = "genre"
	FlowSeedMood   FlowSeedKind = "mood"
	FlowSeedTaste  FlowSeedKind = "taste"
	FlowSeedTrack  FlowSeedKind = "track"
)

// Valid reports whether k is a known flow seed kind.
func (k FlowSeedKind) Valid() bool {
	return slices.Contains([]FlowSeedKind{FlowSeedArtist, FlowSeedGenre, FlowSeedMood, FlowSeedTaste, FlowSeedTrack}, k)
}

// FlowConfig configures a managed rotating music discovery playlist (Flow).
type FlowConfig struct {
	ID               ID
	UserID           ID
	LibraryID        ID
	Name             string
	SeedKind         FlowSeedKind
	SeedValue        string
	TargetCount      int
	RotateEveryHours int
	DownloadBudgetMB int
	PlaylistID       ID
	Enabled          bool
	LastRotatedAt    *time.Time
	NextRotateAt     *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Validate checks FlowConfig invariants.
func (f *FlowConfig) Validate() error {
	switch {
	case f.ID.IsZero() || f.UserID.IsZero():
		return fmt.Errorf("%w: flow requires ID and user ID", ErrInvalid)
	case f.Name == "":
		return fmt.Errorf("%w: flow %s has no name", ErrInvalid, f.ID)
	case !f.SeedKind.Valid():
		return fmt.Errorf("%w: flow %s has unknown seed kind %q", ErrInvalid, f.ID, f.SeedKind)
	case f.TargetCount < 0 || f.RotateEveryHours < 0 || f.DownloadBudgetMB < 0:
		return fmt.Errorf("%w: flow %s has negative limits", ErrInvalid, f.ID)
	}
	return nil
}

// TasteGroup is one automatically clustered Sound Group in a user's taste profile.
type TasteGroup struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	SeedTags    []string `json:"seed_tags,omitempty"`
	TrackIDs    []ID     `json:"track_ids,omitempty"`
	MeanBPM     float64  `json:"mean_bpm,omitempty"`
	MeanEnergy  float64  `json:"mean_energy,omitempty"`
	MeanValence float64  `json:"mean_valence,omitempty"`
}

// MusicTasteProfile caches a user's computed listening taste & Sound Groups.
type MusicTasteProfile struct {
	UserID     ID
	TopGenres  []string
	Groups     []TasteGroup
	ComputedAt time.Time
}

// TrackSourceMapping persistently binds a canonical track identity (local
// library ItemID, ISRC, MusicBrainz ID, or normalized canonical key) to a
// streaming platform track so source switches, lyrics, and comments stay
// aligned across sessions without re-searching external APIs.
type TrackSourceMapping struct {
	ID ID
	// UserScope isolates per-user manual source pins (user UUID string) from
	// global admin/archiver mappings ("").
	UserScope    string
	CanonicalKey string
	// MediaType partitions audio bindings ("audio", default) from music video
	// bindings ("video") so the same external ID (e.g. YouTube videoId) never
	// collides between audio and MV rows.
	MediaType     string
	ItemID        ID
	ISRC          string
	MusicBrainzID string
	PluginID      string
	ExternalIDKey string
	ExternalID    string
	Title         string
	Artist        string
	Album         string
	CoverURL      string
	DurationMs    int64
	Confidence    float64
	Pinned        bool
	UpdatedAt     time.Time
}

// Validate checks TrackSourceMapping invariants.
func (m *TrackSourceMapping) Validate() error {
	m.MediaType = NormalizeTrackMediaType(m.MediaType)
	if m.CanonicalKey == "" && m.ItemID.IsZero() && m.ISRC == "" {
		return fmt.Errorf("%w: track source mapping requires canonical_key, item_id, or isrc", ErrInvalid)
	}
	if m.PluginID == "" || m.ExternalID == "" {
		return fmt.Errorf("%w: track source mapping requires plugin_id and external_id", ErrInvalid)
	}
	return nil
}
