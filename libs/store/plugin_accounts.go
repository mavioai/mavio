package store

import (
	"context"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/store/internal/ent"
	"github.com/mavioai/mavio/libs/store/internal/ent/pluginaccount"
)

type pluginAccounts struct{ s *Store }

// PluginAccounts returns the repository of encrypted plugin account credentials.
func (s *Store) PluginAccounts() core.PluginAccountRepository { return pluginAccounts{s} }

func toPluginAccount(row *ent.PluginAccount) core.PluginAccountCredential {
	var uid core.ID
	if row.UserID != "" {
		uid, _ = core.ParseID(row.UserID)
	}
	return core.PluginAccountCredential{
		PluginID:            row.PluginID,
		Provider:            row.Provider,
		Scope:               row.Scope,
		UserID:              uid,
		SealedCredential:    row.SealedCredential,
		ProfileJSON:         row.ProfileJSON,
		Status:              core.PluginAccountStatus(row.Status),
		StatusMessage:       row.StatusMessage,
		AllowSharedFallback: row.AllowSharedFallback,
		Renewable:           row.Renewable,
		ExpiresAt:           row.ExpiresAt,
		CheckedAt:           row.CheckedAt,
		CreatedAt:           row.CreatedAt,
		UpdatedAt:           row.UpdatedAt,
	}
}

func (r pluginAccounts) Get(ctx context.Context, pluginID, provider, scope string) (core.PluginAccountCredential, error) {
	row, err := r.s.read.PluginAccount.Query().
		Where(
			pluginaccount.PluginID(pluginID),
			pluginaccount.Provider(provider),
			pluginaccount.Scope(scope),
		).Only(ctx)
	if err != nil {
		return core.PluginAccountCredential{}, mapErr(err, "get plugin account")
	}
	return toPluginAccount(row), nil
}

func (r pluginAccounts) ListForScopes(ctx context.Context, scopes ...string) ([]core.PluginAccountCredential, error) {
	q := r.s.read.PluginAccount.Query()
	if len(scopes) > 0 {
		q = q.Where(pluginaccount.ScopeIn(scopes...))
	}
	rows, err := q.Order(pluginaccount.ByPluginID(), pluginaccount.ByProvider(), pluginaccount.ByScope()).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list plugin accounts")
	}
	out := make([]core.PluginAccountCredential, len(rows))
	for i, row := range rows {
		out[i] = toPluginAccount(row)
	}
	return out, nil
}

func (r pluginAccounts) ListByPlugin(ctx context.Context, pluginID string, scopes ...string) ([]core.PluginAccountCredential, error) {
	q := r.s.read.PluginAccount.Query().Where(pluginaccount.PluginID(pluginID))
	if len(scopes) > 0 {
		q = q.Where(pluginaccount.ScopeIn(scopes...))
	}
	rows, err := q.Order(pluginaccount.ByProvider(), pluginaccount.ByScope()).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list plugin accounts by plugin")
	}
	out := make([]core.PluginAccountCredential, len(rows))
	for i, row := range rows {
		out[i] = toPluginAccount(row)
	}
	return out, nil
}

func (r pluginAccounts) ListRenewable(ctx context.Context, before time.Time) ([]core.PluginAccountCredential, error) {
	rows, err := r.s.read.PluginAccount.Query().
		Where(
			pluginaccount.Renewable(true),
			pluginaccount.SealedCredentialNEQ(""),
			pluginaccount.StatusIn(string(core.PluginAccountConnected), string(core.PluginAccountExpiring)),
			pluginaccount.ExpiresAtNotNil(),
			pluginaccount.ExpiresAtLTE(before),
		).
		Order(pluginaccount.ByExpiresAt()).
		All(ctx)
	if err != nil {
		return nil, mapErr(err, "list renewable plugin accounts")
	}
	out := make([]core.PluginAccountCredential, len(rows))
	for i, row := range rows {
		out[i] = toPluginAccount(row)
	}
	return out, nil
}

func (r pluginAccounts) Put(ctx context.Context, cred *core.PluginAccountCredential) error {
	if err := cred.Validate(); err != nil {
		return err
	}
	now := time.Now()
	if cred.CreatedAt.IsZero() {
		cred.CreatedAt = now
	}
	cred.UpdatedAt = now
	uid := ""
	if !cred.UserID.IsZero() {
		uid = cred.UserID.String()
	}
	b := r.s.write.PluginAccount.Create().
		SetPluginID(cred.PluginID).
		SetProvider(cred.Provider).
		SetScope(cred.Scope).
		SetUserID(uid).
		SetSealedCredential(cred.SealedCredential).
		SetProfileJSON(cred.ProfileJSON).
		SetStatus(string(cred.Status)).
		SetStatusMessage(cred.StatusMessage).
		SetAllowSharedFallback(cred.AllowSharedFallback).
		SetRenewable(cred.Renewable).
		SetNillableExpiresAt(cred.ExpiresAt).
		SetNillableCheckedAt(cred.CheckedAt).
		SetCreatedAt(cred.CreatedAt).
		SetUpdatedAt(cred.UpdatedAt)
	err := b.OnConflictColumns(pluginaccount.FieldPluginID, pluginaccount.FieldProvider, pluginaccount.FieldScope).
		Update(func(u *ent.PluginAccountUpsert) {
			u.SetUserID(uid)
			u.SetSealedCredential(cred.SealedCredential)
			u.SetProfileJSON(cred.ProfileJSON)
			u.SetStatus(string(cred.Status))
			u.SetStatusMessage(cred.StatusMessage)
			u.SetAllowSharedFallback(cred.AllowSharedFallback)
			u.SetRenewable(cred.Renewable)
			if cred.ExpiresAt != nil {
				u.SetExpiresAt(*cred.ExpiresAt)
			} else {
				u.ClearExpiresAt()
			}
			if cred.CheckedAt != nil {
				u.SetCheckedAt(*cred.CheckedAt)
			} else {
				u.ClearCheckedAt()
			}
			u.SetUpdatedAt(cred.UpdatedAt)
		}).
		Exec(ctx)
	return mapErr(err, "put plugin account")
}

func (r pluginAccounts) Delete(ctx context.Context, pluginID, provider, scope string) error {
	_, err := r.s.write.PluginAccount.Delete().
		Where(
			pluginaccount.PluginID(pluginID),
			pluginaccount.Provider(provider),
			pluginaccount.Scope(scope),
		).Exec(ctx)
	return mapErr(err, "delete plugin account")
}

func (r pluginAccounts) DeleteByPlugin(ctx context.Context, pluginID string) error {
	_, err := r.s.write.PluginAccount.Delete().Where(pluginaccount.PluginID(pluginID)).Exec(ctx)
	return mapErr(err, "delete plugin accounts by plugin")
}

func (r pluginAccounts) DeleteByUser(ctx context.Context, userID core.ID) error {
	_, err := r.s.write.PluginAccount.Delete().Where(pluginaccount.UserID(userID.String())).Exec(ctx)
	return mapErr(err, "delete plugin accounts by user")
}
