package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// RechargeBonusGrant is one user's allowance from a recharge promotion.
type RechargeBonusGrant struct{ ent.Schema }

func (RechargeBonusGrant) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("user_id").Immutable(),
		field.Int("percent").Positive().Immutable(),
		field.Int("total_uses").Positive().Immutable(),
		field.Int("remaining_uses").NonNegative(),
		field.Time("expires_at").Immutable().SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Time("revoked_at").Optional().Nillable().SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Time("created_at").Immutable().Default(time.Now).SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
	}
}

func (RechargeBonusGrant) Indexes() []ent.Index {
	return []ent.Index{index.Fields("user_id", "expires_at").StorageKey("recharge_bonus_grants_user_expiry")}
}
