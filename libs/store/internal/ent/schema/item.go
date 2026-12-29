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

// Item holds the schema of core.Item. Multi-valued attributes (genres, tags,
// studios, artists) live in ItemValue so they can be filtered portably.
type Item struct{ ent.Schema }

// Annotations of Item.
func (Item) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "items"}}
}

// Fields of Item.
func (Item) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("library_id", core.ID{}),
		field.UUID("parent_id", core.ID{}).Optional().Nillable(),
		field.String("kind"),
		field.String("name"),
		field.String("sort_name"),
		// sort_key is the Jellyfin-style sort key of the sort name (articles
		// and punctuation removed, numbers padded, transliterated); it orders
		// names and matches the sort form of search terms.
		field.String("sort_key"),
		field.String("original_title").Default(""),
		// search_key is the clean form of the name (Jellyfin's CleanName),
		// matched and ranked by search; original_key is the lower-cased
		// original title without diacritics, matched by raw search terms.
		field.String("search_key").Default(""),
		field.String("original_key").Default(""),
		// pinyin_key and initials_key are the compact pinyin and the
		// initials of the name and original title when they are Chinese,
		// each variant enclosed in "|" ("|bawangbie|", "|bwbj|"), matched
		// by search terms typed in Latin letters.
		field.Text("pinyin_key").Default(""),
		field.Text("initials_key").Default(""),
		field.Text("overview").Default(""),
		field.String("tagline").Default(""),
		field.String("path").Default(""),
		field.Int("index_number").Optional().Nillable(),
		field.Int("parent_index_number").Optional().Nillable(),
		field.Int("index_number_end").Optional().Nillable(),
		field.Int("production_year").Default(0),
		field.Time("premiere_date").Optional().Nillable(),
		field.Time("end_date").Optional().Nillable(),
		field.Int64("runtime").GoType(time.Duration(0)).Default(0),
		field.String("official_rating").Default(""),
		field.String("custom_rating").Default(""),
		// parental_rating is NULL for unrated items.
		field.Int("parental_rating").Optional().Nillable(),
		// inherited_rating is parental_rating, or for an unrated item its
		// nearest rated ancestor's; rating filters compare it.
		field.Int("inherited_rating").Optional().Nillable(),
		// tag_keys are the label keys of the item's own tags, and
		// inherited_tags those of the item and its ancestors, each enclosed
		// in tagSep; label filters match the latter.
		field.Text("tag_keys").Default(""),
		field.Text("inherited_tags").Default(""),
		field.Float("community_rating").Default(0),
		field.Float("critic_rating").Default(0),
		field.JSON("external_ids", map[string]string{}).Optional(),
		field.JSON("production_locations", []string{}).Optional(),
		field.JSON("remote_trailers", []string{}).Optional(),
		field.String("collection_name").Default(""),
		field.String("aspect_ratio").Default(""),
		field.String("video_3d_format").Default(""),
		field.String("album").Default(""),
		field.String("release_type").Default(""),
		field.String("release_edition").Default(""),
		field.String("catalog_number").Default(""),
		field.String("disc_subtitle").Default(""),
		field.String("isrc").Default(""),
		field.Text("audio_fingerprint").Default(""),
		field.Float("popularity").Default(0),
		field.Bool("temporary").Default(false),
		field.JSON("palette", &core.CoverPalette{}).Optional(),
		field.String("playlist_mode").Default(""),
		field.JSON("smart_rules", &core.SmartRuleGroup{}).Optional(),
		field.UUID("flow_id", core.ID{}).Optional().Nillable(),
		field.String("series_status").Default(""),
		// air_days are time.Weekday values.
		field.JSON("air_days", []int{}).Optional(),
		field.String("air_time").Default(""),
		field.String("display_order").Default(""),
		field.Int("airs_before_season_number").Optional().Nillable(),
		field.Int("airs_after_season_number").Optional().Nillable(),
		field.Int("airs_before_episode_number").Optional().Nillable(),
		field.String("metadata_language").Default(""),
		field.String("metadata_country").Default(""),
		field.Bool("locked").Default(false),
		field.JSON("locked_fields", []string{}).Optional(),
		field.Float("loudness").Optional().Nillable(),
		field.String("extra").Default(""),
		field.UUID("owner_id", core.ID{}).Optional().Nillable(),
		// user_id is the user a playlist belongs to.
		field.UUID("user_id", core.ID{}).Optional().Nillable(),
		field.Time("date_added"),
		field.Time("file_modified").Optional().Nillable(),
		field.Time("metadata_refreshed_at").Optional().Nillable(),
		field.Int64("scan_generation").Default(0),
		field.Time("missing_since").Optional().Nillable(),
		// virtual items are known from metadata without a file.
		field.Bool("virtual").Default(false),
		field.Bool("monitored").Default(false),
		field.String("series_type").Default(""),
		field.Int("absolute_number").Optional().Nillable(),
		// What movie acquisition knows of a movie: its original language
		// (ISO 639-1), digital and physical releases, other titles and
		// secondary year.
		field.String("original_language").Default(""),
		field.Time("digital_release_date").Optional().Nillable(),
		field.Time("physical_release_date").Optional().Nillable(),
		field.JSON("alternative_titles", []string{}).Optional(),
		field.JSON("translated_titles", []string{}).Optional(),
		field.Int("secondary_year").Default(0),
		// JAV: the code, its key (unique within a library) and its system.
		field.String("code").Default(""),
		field.String("code_key").Default(""),
		field.String("jav_system").Default(""),
		// Adult content, derived on every write from the library's kind,
		// and taken from callers for collections.
		field.Bool("adult").Default(false),
	}
}

// Edges of Item.
func (Item) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("library", Library.Type).Ref("items").Field("library_id").Unique().Required(),
		edge.To("children", Item.Type).Annotations(cascade()).
			From("parent").Field("parent_id").Unique(),
		edge.To("extras", Item.Type).Annotations(cascade()).
			From("owner").Field("owner_id").Unique(),
		edge.To("values", ItemValue.Type).Annotations(cascade()),
		edge.To("media_sources", MediaSource.Type).Annotations(cascade()),
		edge.To("images", Image.Type).Annotations(cascade()),
		edge.To("trickplay", Trickplay.Type).Annotations(cascade()),
		edge.To("segments", MediaSegment.Type).Annotations(cascade()),
		edge.To("localizations", ItemLocalization.Type).Annotations(cascade()),
		edge.To("candidates", MetadataCandidate.Type).Annotations(cascade()),
		edge.To("credits", Credit.Type).Annotations(cascade()),
		edge.To("user_data", UserData.Type).Annotations(cascade()),
		edge.From("user", User.Type).Ref("playlists").Field("user_id").Unique(),
		// links are the entries of a collection or playlist; linked_in the
		// entries linking an item.
		edge.To("links", ItemLink.Type).Annotations(cascade()),
		edge.To("linked_in", ItemLink.Type).Annotations(cascade()),
		// Acquisition state goes with its movie, series or episode.
		edge.To("wanted", Wanted.Type).Annotations(cascade()).Unique(),
		edge.To("title_rules", TitleRule.Type).Annotations(cascade()),
		edge.To("episode_states", EpisodeState.Type).Annotations(cascade()),
		edge.To("downloads", Download.Type).Annotations(cascade()),
		edge.To("history", HistoryEvent.Type).Annotations(cascade()),
		edge.To("blocklist", BlocklistEntry.Type).Annotations(cascade()),
		edge.To("pending_releases", PendingRelease.Type).Annotations(cascade()),
		edge.To("extra_files", ExtraFile.Type).Annotations(cascade()),
		edge.To("issues", Issue.Type).Annotations(cascade()),
		edge.To("subtitle_profile", SubtitleProfileAssignment.Type).Annotations(cascade()).Unique(),
		edge.To("subtitle_history", SubtitleHistoryEvent.Type).Annotations(cascade()),
		edge.To("subtitle_blocklist", SubtitleBlocklistEntry.Type).Annotations(cascade()),
		edge.To("subtitle_search_attempts", SubtitleSearchAttempt.Type).Annotations(cascade()),
		edge.To("subtitle_wanted", SubtitleWanted.Type).Annotations(cascade()).Unique(),
		edge.To("audio_analysis", AudioAnalysis.Type).Annotations(cascade()).Unique(),
		edge.To("user_library_entries", UserLibraryEntry.Type).Annotations(cascade()),
		edge.To("mixed_entries", MixedPlaylistEntry.Type).Annotations(cascade()),
	}
}

// Indexes of Item.
func (Item) Indexes() []ent.Index {
	return []ent.Index{
		// A path resolves to at most one item per library; virtual items have
		// no path.
		index.Fields("library_id", "path").Unique().
			Annotations(entsql.IndexWhere("path <> ''")),
		index.Fields("parent_id", "sort_key"),
		index.Fields("library_id", "kind", "sort_key"),
		index.Fields("owner_id"),
		index.Fields("date_added"),
		index.Fields("library_id", "scan_generation"),
		// A code resolves to at most one JAV work per library.
		index.Fields("library_id", "code_key").Unique().
			Annotations(entsql.IndexWhere("code_key <> ''")),
	}
}

// ItemValue is one value of a multi-valued item attribute.
type ItemValue struct{ ent.Schema }

// Annotations of ItemValue.
func (ItemValue) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "item_values"}}
}

// Fields of ItemValue.
func (ItemValue) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("item_id", core.ID{}),
		// "genre", "tag", "studio", "artist" or "album_artist"; or
		// "studio_id" and "genre_key", the Studio entities and canonical
		// genres of the item.
		field.String("kind"),
		field.String("value"),
		// value_key is the clean form of the value (Jellyfin's CleanValue),
		// for search, filters and grouping; sort_key is its sort form.
		field.String("value_key").Default(""),
		field.String("sort_key").Default(""),
		// Position within the item's list, to preserve order.
		field.Int("ord"),
	}
}

// Edges of ItemValue.
func (ItemValue) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("item", Item.Type).Ref("values").Field("item_id").Unique().Required(),
	}
}

// Indexes of ItemValue.
func (ItemValue) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("item_id", "kind", "ord").Unique(),
		index.Fields("kind", "value_key"),
	}
}

// ItemLink is an entry of a collection or playlist.
type ItemLink struct{ ent.Schema }

// Annotations of ItemLink.
func (ItemLink) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "item_links"}}
}

// Fields of ItemLink.
func (ItemLink) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("container_id", core.ID{}),
		field.UUID("item_id", core.ID{}),
		// Position within the container.
		field.Int("ord"),
	}
}

// Edges of ItemLink.
func (ItemLink) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("container", Item.Type).Ref("links").Field("container_id").Unique().Required(),
		edge.From("item", Item.Type).Ref("linked_in").Field("item_id").Unique().Required(),
	}
}

// Indexes of ItemLink.
func (ItemLink) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("container_id", "ord"),
		index.Fields("item_id"),
	}
}
