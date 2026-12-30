package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/mavioai/mavio/libs/core"
)

// AudioAnalysis holds per-track acoustic features extracted by DSP WASM and
// optionally neural embeddings from plugins/audio-analysis.
type AudioAnalysis struct{ ent.Schema }

// Annotations of AudioAnalysis.
func (AudioAnalysis) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "audio_analyses"}}
}

// Fields of AudioAnalysis.
func (AudioAnalysis) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("item_id", core.ID{}).Unique(),
		field.Float("loudness_lufs").Default(-18.0),
		field.Float("true_peak_dbtp").Default(-1.0),
		field.Int64("fade_in").GoType(time.Duration(0)).Default(0),
		field.Int64("fade_out").GoType(time.Duration(0)).Default(0),
		field.Float("bpm").Default(0),
		field.Float("bpm_confidence").Default(0),
		field.String("musical_key").Default(""),
		field.Float("key_confidence").Default(0),
		field.Float("energy").Default(0),
		field.Float("danceability").Default(0),
		field.Float("valence").Default(0),
		field.Float("acousticness").Default(0),
		field.Bytes("waveform_peaks").Optional(),
		field.Text("fingerprint").Default(""),
		field.JSON("embedding", []float32{}).Optional(),
		field.String("embedding_model").Default(""),
		field.Time("analyzed_at").Default(time.Now),
	}
}

// Edges of AudioAnalysis.
func (AudioAnalysis) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("item", Item.Type).Ref("audio_analysis").Field("item_id").Unique().Required(),
	}
}

// UserLibraryEntry holds a user's personal music library shelf entry.
type UserLibraryEntry struct{ ent.Schema }

// Annotations of UserLibraryEntry.
func (UserLibraryEntry) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "user_library_entries"}}
}

// Fields of UserLibraryEntry.
func (UserLibraryEntry) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("user_id", core.ID{}),
		field.UUID("item_id", core.ID{}),
		field.String("kind"),
		field.Bool("pinned").Default(false),
		field.Time("added_at").Default(time.Now),
	}
}

// Edges of UserLibraryEntry.
func (UserLibraryEntry) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("user", User.Type).Ref("music_library_entries").Field("user_id").Unique().Required(),
		edge.From("item", Item.Type).Ref("user_library_entries").Field("item_id").Unique().Required(),
	}
}

// Indexes of UserLibraryEntry.
func (UserLibraryEntry) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "item_id").Unique(),
		index.Fields("user_id", "kind", "added_at"),
	}
}

// PlayEvent stores an append-only listening history event.
type PlayEvent struct{ ent.Schema }

// Annotations of PlayEvent.
func (PlayEvent) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "play_events"}}
}

// Fields of PlayEvent.
func (PlayEvent) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("user_id", core.ID{}),
		field.UUID("item_id", core.ID{}).Optional().Nillable(),
		field.UUID("album_id", core.ID{}).Optional().Nillable(),
		field.String("artist_name").Default(""),
		field.Time("played_at").Default(time.Now),
		field.Int64("duration_played").GoType(time.Duration(0)).Default(0),
		field.Int64("track_duration").GoType(time.Duration(0)).Default(0),
		field.Bool("completed").Default(false),
		field.String("source").Default("library"),
		field.String("content_kind").Default("track"),
		field.Bool("scrobbled").Default(false),
		field.Bool("imported").Default(false),
		field.String("external_key").Default(""),
		field.String("plugin_id").Default(""),
		field.String("plugin_name").Default(""),
		field.String("external_id_key").Default(""),
		field.String("external_id").Default(""),
		field.String("title").Default(""),
		field.String("album_name").Default(""),
		field.String("cover_url").Default(""),
		field.String("artist_id").Default(""),
		field.String("album_ext_id").Default(""),
	}
}

// Edges of PlayEvent.
func (PlayEvent) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("user", User.Type).Ref("play_events").Field("user_id").Unique().Required(),
	}
}

// Indexes of PlayEvent.
func (PlayEvent) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "played_at"),
		index.Fields("user_id", "item_id", "played_at"),
		index.Fields("user_id", "external_key", "played_at"),
		index.Fields("completed", "scrobbled", "played_at"),
	}
}

// PlayQueue stores a user's persistent cross-device play queue.
type PlayQueue struct{ ent.Schema }

// Annotations of PlayQueue.
func (PlayQueue) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "play_queues"}}
}

// Fields of PlayQueue.
func (PlayQueue) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("user_id", core.ID{}),
		field.String("device_id").Default(""),
		field.JSON("item_ids", []core.ID{}).Optional(),
		field.JSON("entries", []core.QueueEntry{}).Optional(),
		field.String("playback_mode").Default("audio"),
		field.Int("current_index").Default(0),
		field.Int64("position").GoType(time.Duration(0)).Default(0),
		field.Bool("shuffle").Default(false),
		field.String("repeat_mode").Default(""),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Edges of PlayQueue.
func (PlayQueue) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("user", User.Type).Ref("play_queues").Field("user_id").Unique().Required(),
	}
}

// Indexes of PlayQueue.
func (PlayQueue) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "device_id").Unique(),
		index.Fields("user_id", "updated_at"),
	}
}

// FlowConfig stores a managed rotating discovery playlist configuration.
type FlowConfig struct{ ent.Schema }

// Annotations of FlowConfig.
func (FlowConfig) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "flow_configs"}}
}

// Fields of FlowConfig.
func (FlowConfig) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("user_id", core.ID{}),
		field.UUID("library_id", core.ID{}).Optional().Nillable(),
		field.String("name"),
		field.String("seed_kind"),
		field.String("seed_value").Default(""),
		field.Int("target_count").Default(25),
		field.Int("rotate_every_hours").Default(24),
		field.Int("download_budget_mb").Default(500),
		field.UUID("playlist_id", core.ID{}).Optional().Nillable(),
		field.Bool("enabled").Default(true),
		field.Time("last_rotated_at").Optional().Nillable(),
		field.Time("next_rotate_at").Optional().Nillable(),
		field.Time("created_at").Default(time.Now).Immutable(),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Edges of FlowConfig.
func (FlowConfig) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("user", User.Type).Ref("flows").Field("user_id").Unique().Required(),
	}
}

// Indexes of FlowConfig.
func (FlowConfig) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "created_at"),
		index.Fields("enabled", "next_rotate_at"),
	}
}

// MusicTasteProfile caches a user's computed Sound Groups and taste summary.
type MusicTasteProfile struct{ ent.Schema }

// Annotations of MusicTasteProfile.
func (MusicTasteProfile) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "music_taste_profiles"}}
}

// Fields of MusicTasteProfile.
func (MusicTasteProfile) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("user_id", core.ID{}).Unique(),
		field.JSON("top_genres", []string{}).Optional(),
		field.JSON("groups", []core.TasteGroup{}).Optional(),
		field.Time("computed_at").Default(time.Now),
	}
}

// Edges of MusicTasteProfile.
func (MusicTasteProfile) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("user", User.Type).Ref("music_taste").Field("user_id").Unique().Required(),
	}
}

// MixedPlaylistEntry holds an ordered cross-source track entry inside a Mavio
// playlist, referencing a local library Item, an online streaming track, or both.
type MixedPlaylistEntry struct{ ent.Schema }

// Annotations of MixedPlaylistEntry.
func (MixedPlaylistEntry) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "music_playlist_entries"}}
}

// Fields of MixedPlaylistEntry.
func (MixedPlaylistEntry) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("playlist_id", core.ID{}),
		field.Int("position").Default(0),
		field.UUID("item_id", core.ID{}).Optional().Nillable(),
		field.String("plugin_id").Default(""),
		field.String("plugin_name").Default(""),
		field.String("external_id_key").Default(""),
		field.String("external_id").Default(""),
		field.String("title").Default(""),
		field.String("artist").Default(""),
		field.String("artist_id").Default(""),
		field.String("album").Default(""),
		field.String("album_id").Default(""),
		field.String("cover_url").Default(""),
		field.Int64("duration_ms").Default(0),
		field.String("media_type").Default("audio"),
		field.String("mv_id").Default(""),
		field.Time("added_at").Default(time.Now),
	}
}

// Edges of MixedPlaylistEntry.
func (MixedPlaylistEntry) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("playlist", Item.Type).Ref("mixed_entries").Field("playlist_id").Unique().Required(),
	}
}

// Indexes of MixedPlaylistEntry.
func (MixedPlaylistEntry) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("playlist_id", "position"),
	}
}

// TrackSourceMapping persistently links a canonical track identity (local
// ItemID, ISRC, MBID, or normalized canonical key) to a streaming source track.
type TrackSourceMapping struct{ ent.Schema }

// Annotations of TrackSourceMapping.
func (TrackSourceMapping) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "track_source_mappings"}}
}

// Fields of TrackSourceMapping.
func (TrackSourceMapping) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.String("user_scope").Default(""),
		field.String("canonical_key").Default(""),
		field.String("media_type").Default("audio"),
		field.UUID("item_id", core.ID{}).Optional().Nillable(),
		field.String("isrc").Default(""),
		field.String("musicbrainz_id").Default(""),
		field.String("plugin_id"),
		field.String("external_id_key").Default(""),
		field.String("external_id"),
		field.String("title").Default(""),
		field.String("artist").Default(""),
		field.String("album").Default(""),
		field.String("cover_url").Default(""),
		field.Int64("duration_ms").Default(0),
		field.Float("confidence").Default(1.0),
		field.Bool("pinned").Default(false),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Indexes of TrackSourceMapping.
func (TrackSourceMapping) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_scope", "canonical_key", "media_type", "plugin_id", "external_id").Unique(),
		index.Fields("item_id"),
		index.Fields("plugin_id", "external_id"),
		index.Fields("isrc"),
	}
}
