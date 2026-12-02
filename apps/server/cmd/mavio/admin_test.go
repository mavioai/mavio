package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/store"
)

func TestAdminResetPassword(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	dsn := "sqlite:" + filepath.Join(home, "mavio.db")
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Settings().PutAccounts(ctx, &core.AccountSettings{Mode: core.AccountModeStandalone}); err != nil {
		t.Fatal(err)
	}
	admin := core.User{Name: "root", Kind: core.UserAdmin}
	if err := st.Users().Create(ctx, &admin); err != nil {
		t.Fatal(err)
	}

	resetPassword := func(stdin string) (string, error) {
		cmd := newCommand()
		var out bytes.Buffer
		cmd.SetIn(strings.NewReader(stdin))
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs([]string{"admin", "reset-password", "--home", home})
		err := cmd.ExecuteContext(ctx)
		return out.String(), err
	}
	if _, err := resetPassword("\n"); err == nil {
		t.Error("an empty password was accepted")
	}
	out, err := resetPassword("hunter2\n")
	if err != nil || !strings.Contains(out, "administrator root") {
		t.Fatalf("reset-password = %q, %v", out, err)
	}
	password, err := st.Credentials().Get(ctx, admin.ID, core.CredentialPassword)
	if err != nil {
		t.Fatal(err)
	}
	if ok, _, err := auth.VerifyPassword(password.Data, "hunter2"); err != nil || !ok {
		t.Errorf("the new password does not verify: %v", err)
	}
}

func TestAdminUnclaim(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	st, err := store.Open(ctx, "sqlite:"+filepath.Join(home, "mavio.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Settings().PutAccounts(ctx, &core.AccountSettings{Mode: core.AccountModeMavioDev, Administrator: "acct-1"}); err != nil {
		t.Fatal(err)
	}
	if err := st.Users().Create(ctx, &core.User{Name: "alice", Kind: core.UserAdmin, AccountID: "acct-1"}); err != nil {
		t.Fatal(err)
	}
	cmd := newCommand()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"admin", "unclaim", "--home", home})
	if err := cmd.ExecuteContext(ctx); err != nil || !strings.Contains(out.String(), "alice is now a member") {
		t.Fatalf("unclaim = %q, %v", out.String(), err)
	}
	if a, _ := st.Settings().Accounts(ctx); a.Claimed() {
		t.Errorf("settings = %+v, want unclaimed", a)
	}
}

func TestAdminBackup(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	st, err := store.Open(ctx, "sqlite:"+filepath.Join(home, "mavio.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Users().Create(ctx, &core.User{Name: "root", Kind: core.UserAdmin}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "plugins", "x"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "plugins", "x", "manifest.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := newCommand()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"admin", "backup", "--home", home})
	if err := cmd.ExecuteContext(ctx); err != nil {
		t.Fatalf("backup: %v", err)
	}
	file := strings.TrimSpace(out.String())
	if filepath.Dir(file) != filepath.Join(home, "backups") {
		t.Fatalf("backup = %q, want a file in %s", file, filepath.Join(home, "backups"))
	}
	zr, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	for _, want := range []string{"manifest.json", "db/users.jsonl", "plugins/x/manifest.json"} {
		if !slices.Contains(names, want) {
			t.Errorf("backup files = %v, want = %s among them", names, want)
		}
	}
}
