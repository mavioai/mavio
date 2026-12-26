package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/store"
)

func TestPluginAccounts(t *testing.T) {
	eachBackend(t, func(t *testing.T, s *store.Store) {
		ctx := t.Context()
		r := s.PluginAccounts()
		uid := core.NewID()
		const pluginID = "dev.mavio.music-netease"
		const provider = "netease"

		if _, err := r.Get(ctx, pluginID, provider, uid.String()); !errors.Is(err, core.ErrNotFound) {
			t.Fatalf("Get before Put = %v, want ErrNotFound", err)
		}

		exp := time.Now().Add(2 * time.Hour).Truncate(time.Second)
		chk := time.Now().Truncate(time.Second)
		personal := core.PluginAccountCredential{
			PluginID:         pluginID,
			Provider:         provider,
			Scope:            uid.String(),
			UserID:           uid,
			SealedCredential: "sealed-v1",
			ProfileJSON:      `{"displayName":"Alice","tier":"VIP"}`,
			Status:           core.PluginAccountConnected,
			Renewable:        true,
			ExpiresAt:        &exp,
			CheckedAt:        &chk,
		}
		if err := r.Put(ctx, &personal); err != nil {
			t.Fatalf("Put personal: %v", err)
		}

		shared := core.PluginAccountCredential{
			PluginID:            pluginID,
			Provider:            provider,
			Scope:               core.SharedAccountScope,
			SealedCredential:    "sealed-shared",
			ProfileJSON:         `{"displayName":"Family"}`,
			Status:              core.PluginAccountConnected,
			AllowSharedFallback: true,
		}
		if err := r.Put(ctx, &shared); err != nil {
			t.Fatalf("Put shared: %v", err)
		}

		// Upsert replaces sealed credential and clears nullable expires_at when nil.
		personal.SealedCredential = "sealed-v2"
		personal.ExpiresAt = nil
		if err := r.Put(ctx, &personal); err != nil {
			t.Fatalf("Put personal update: %v", err)
		}
		got, err := r.Get(ctx, pluginID, provider, uid.String())
		if err != nil {
			t.Fatalf("Get personal: %v", err)
		}
		if got.SealedCredential != "sealed-v2" || got.ExpiresAt != nil || got.UserID != uid {
			t.Errorf("got = %+v, want sealed-v2 and nil ExpiresAt", got)
		}

		// ListForScopes returns both personal and shared rows.
		list, err := r.ListForScopes(ctx, uid.String(), core.SharedAccountScope)
		if err != nil || len(list) != 2 {
			t.Fatalf("ListForScopes = %d, %v; want 2", len(list), err)
		}

		// ListRenewable returns expiring renewable accounts.
		soon := time.Now().Add(10 * time.Minute)
		shared.Renewable = true
		shared.ExpiresAt = &soon
		if err := r.Put(ctx, &shared); err != nil {
			t.Fatalf("Put shared renewable: %v", err)
		}
		due, err := r.ListRenewable(ctx, time.Now().Add(time.Hour))
		if err != nil || len(due) != 1 || due[0].Scope != core.SharedAccountScope {
			t.Fatalf("ListRenewable = %+v, %v; want 1 shared row", due, err)
		}

		// DeleteByUser removes only the user's rows.
		if err := r.DeleteByUser(ctx, uid); err != nil {
			t.Fatalf("DeleteByUser: %v", err)
		}
		if _, err := r.Get(ctx, pluginID, provider, uid.String()); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("Get after DeleteByUser = %v, want ErrNotFound", err)
		}
		if _, err := r.Get(ctx, pluginID, provider, core.SharedAccountScope); err != nil {
			t.Errorf("shared row removed by DeleteByUser: %v", err)
		}

		// DeleteByPlugin removes all remaining rows for that plugin.
		if err := r.DeleteByPlugin(ctx, pluginID); err != nil {
			t.Fatalf("DeleteByPlugin: %v", err)
		}
		if rem, err := r.ListByPlugin(ctx, pluginID); err != nil || len(rem) != 0 {
			t.Errorf("ListByPlugin after DeleteByPlugin = %+v, %v; want empty", rem, err)
		}
	})
}
