package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/mavioai/mavio/libs/core"
)

// Studio holds the schema of core.Studio. Items reference studios by
// ItemValue rows of kind "studio_id"; its names are in StudioName for
// matching.
type Studio struct{ ent.Schema }

// Annotations of Studio.
func (Studio) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "studios"}}
}

// Fields of Studio.
func (Studio) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.String("kind"),
		field.String("name").NotEmpty(),
		field.String("original_name").Default(""),
		// sort_key orders studios by name.
		field.String("sort_key").Default(""),
		field.JSON("aliases", []string{}).Optional(),
		field.JSON("external_ids", map[string]string{}).Optional(),
		field.Time("created_at"),
	}
}

// Edges of Studio.
func (Studio) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("names", StudioName.Type).Annotations(cascade()),
		edge.To("images", Image.Type).Annotations(cascade()),
	}
}

// Indexes of Studio.
func (Studio) Indexes() []ent.Index {
	return []ent.Index{index.Fields("kind", "sort_key"), index.Fields("sort_key")}
}

// StudioName is a name of a studio in the lower-cased form names are
// matched in: its name and original name (alias false) or an alias.
type StudioName struct{ ent.Schema }

// Annotations of StudioName.
func (StudioName) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "studio_names"}}
}

// Fields of StudioName.
func (StudioName) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("studio_id", core.ID{}),
		field.String("name_key"),
		field.Bool("alias"),
	}
}

// Edges of StudioName.
func (StudioName) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("studio", Studio.Type).Ref("names").Field("studio_id").Unique().Required(),
	}
}

// Indexes of StudioName.
func (StudioName) Indexes() []ent.Index {
	return []ent.Index{index.Fields("name_key", "alias"), index.Fields("studio_id")}
}

// Genre holds the schema of core.Genre, keyed by its canonical key.
type Genre struct{ ent.Schema }

// Annotations of Genre.
func (Genre) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "genres"}}
}

// Fields of Genre.
func (Genre) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").NotEmpty().Immutable(),
		field.JSON("names", map[string]string{}),
	}
}

// Edges of Genre.
func (Genre) Edges() []ent.Edge {
	return []ent.Edge{edge.To("aliases", GenreAlias.Type).Annotations(cascade())}
}

// GenreAlias is a word that maps to a genre: one of its aliases, or one
// of its names (name true), lower-cased in alias_key.
type GenreAlias struct{ ent.Schema }

// Annotations of GenreAlias.
func (GenreAlias) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "genre_aliases"}}
}

// Fields of GenreAlias.
func (GenreAlias) Fields() []ent.Field {
	return []ent.Field{
		field.String("genre_id"),
		field.String("alias"),
		field.String("alias_key"),
		field.Bool("name").Default(false),
		field.Int("ord").Default(0),
	}
}

// Edges of GenreAlias.
func (GenreAlias) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("genre", Genre.Type).Ref("aliases").Field("genre_id").Unique().Required(),
	}
}

// Indexes of GenreAlias.
func (GenreAlias) Indexes() []ent.Index {
	return []ent.Index{index.Fields("alias_key"), index.Fields("genre_id", "ord")}
}

// PersonAlias holds a core.PersonAlias of a person.
type PersonAlias struct{ ent.Schema }

// Annotations of PersonAlias.
func (PersonAlias) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "person_aliases"}}
}

// Fields of PersonAlias.
func (PersonAlias) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("person_id", core.ID{}),
		field.String("name"),
		// name_key is the lower-cased name for case-insensitive matching.
		field.String("name_key"),
		field.String("language").Default(""),
		field.Int("ord"),
	}
}

// Edges of PersonAlias.
func (PersonAlias) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("person", Person.Type).Ref("aliases").Field("person_id").Unique().Required(),
	}
}

// Indexes of PersonAlias.
func (PersonAlias) Indexes() []ent.Index {
	return []ent.Index{index.Fields("name_key"), index.Fields("person_id", "ord")}
}

// ImportList holds the schema of core.ImportList.
type ImportList struct{ ent.Schema }

// Annotations of ImportList.
func (ImportList) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "import_lists"}}
}

// Fields of ImportList.
func (ImportList) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.String("kind"),
		field.String("name"),
		field.String("plugin"),
		field.String("list"),
		field.JSON("params", map[string]string{}).Optional(),
		// subject is the person, studio or collection followed; NULL for
		// lists that follow none.
		field.UUID("subject", core.ID{}).Optional().Nillable(),
		field.UUID("library_id", core.ID{}),
		field.UUID("quality_profile_id", core.ID{}).Optional().Nillable(),
		field.JSON("tags", []string{}).Optional(),
		field.String("monitor"),
		field.Bool("search_on_add").Default(false),
		field.Time("after").Optional().Nillable(),
		field.JSON("filters", map[string]string{}).Optional(),
		field.Bool("enabled").Default(true),
		field.Time("last_synced_at").Optional().Nillable(),
		field.String("last_error").Default(""),
		field.Time("created_at"),
	}
}

// Edges of ImportList.
func (ImportList) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("library", Library.Type).Ref("import_lists").Field("library_id").Unique().Required(),
	}
}

// Indexes of ImportList.
func (ImportList) Indexes() []ent.Index {
	return []ent.Index{index.Fields("subject"), index.Fields("name")}
}

// MetadataCandidate holds the schema of core.MetadataCandidate.
type MetadataCandidate struct{ ent.Schema }

// Annotations of MetadataCandidate.
func (MetadataCandidate) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "metadata_candidates"}}
}

// Fields of MetadataCandidate.
func (MetadataCandidate) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.UUID("item_id", core.ID{}),
		field.String("field"),
		field.Text("value"),
		field.JSON("sources", []string{}).Optional(),
		field.JSON("matches", []core.ID{}).Optional(),
		field.String("status"),
		field.String("reason").Default(""),
		field.Time("created_at"),
	}
}

// Edges of MetadataCandidate.
func (MetadataCandidate) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("item", Item.Type).Ref("candidates").Field("item_id").Unique().Required(),
	}
}

// Indexes of MetadataCandidate.
func (MetadataCandidate) Indexes() []ent.Index {
	return []ent.Index{index.Fields("item_id", "status"), index.Fields("status", "created_at")}
}
