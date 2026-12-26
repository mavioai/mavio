package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// PluginConfig holds the schema of core.PluginConfig. The configuration is
// kept as the administrator's JSON text, read and written whole.
type PluginConfig struct{ ent.Schema }

// Annotations of PluginConfig.
func (PluginConfig) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "plugin_configs"}}
}

// Fields of PluginConfig.
func (PluginConfig) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.String("plugin_id").Unique().Immutable(),
		field.Text("config").Sensitive(),
		field.Time("updated_at").Default(time.Now),
	}
}

// PluginContainer holds the schema of core.PluginContainer.
type PluginContainer struct{ ent.Schema }

// Annotations of PluginContainer.
func (PluginContainer) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "plugin_containers"}}
}

// Fields of PluginContainer.
func (PluginContainer) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.String("plugin_id").Immutable(),
		field.String("name").Immutable(),
		field.String("mode"),
		field.String("address").Default(""),
		field.JSON("secrets", map[string]string{}).Optional().Sensitive(),
		field.Bool("use_gpu").Default(false),
		field.String("proxy").Default("system"),
		field.JSON("folders", map[string]string{}).Optional(),
		field.Int("peer_port").Default(0),
		field.Time("updated_at").Default(time.Now),
	}
}

// Indexes of PluginContainer.
func (PluginContainer) Indexes() []ent.Index {
	return []ent.Index{index.Fields("plugin_id", "name").Unique()}
}

// PluginAccount holds the schema of core.PluginAccountCredential.
type PluginAccount struct{ ent.Schema }

// Annotations of PluginAccount.
func (PluginAccount) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "plugin_account_credentials"}}
}

// Fields of PluginAccount.
func (PluginAccount) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		field.String("plugin_id").Immutable(),
		field.String("provider").Immutable(),
		field.String("scope").Immutable(),
		field.String("user_id").Default(""),
		field.Text("sealed_credential").Default("").Sensitive(),
		field.Text("profile_json").Default(""),
		field.String("status").Default("connected"),
		field.Text("status_message").Default(""),
		field.Bool("allow_shared_fallback").Default(false),
		field.Bool("renewable").Default(false),
		field.Time("expires_at").Optional().Nillable(),
		field.Time("checked_at").Optional().Nillable(),
		field.Time("created_at").Default(time.Now).Immutable(),
		field.Time("updated_at").Default(time.Now),
	}
}

// Indexes of PluginAccount.
func (PluginAccount) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("plugin_id", "provider", "scope").Unique(),
		index.Fields("user_id"),
		index.Fields("plugin_id"),
	}
}
