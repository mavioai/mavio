package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/mavioai/mavio/apps/server/internal/backup"
	"github.com/mavioai/mavio/apps/server/internal/buildinfo"
	"github.com/mavioai/mavio/apps/server/internal/recovery"
	"github.com/mavioai/mavio/libs/store"
)

// newAdminCommand returns the admin command, which recovers the
// administrator (docs/accounts.md §3.2, §4.5) and backs the server up.
func newAdminCommand() *cobra.Command {
	admin := &cobra.Command{
		Use:   "admin",
		Short: "Recover the administrator and back the server up",
		Args:  cobra.NoArgs,
	}
	reset := &cobra.Command{
		Use:   "reset-password",
		Short: "Set a new password for the administrator",
		Long: `reset-password sets a new password for the administrator of a standalone
server, turns off its TOTP and signs it out everywhere, then prints its
name. It works on the database the server's settings name, whether or not
the server runs. The password is asked for twice on a terminal, else read
as the first line of standard input.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			o, err := load(cmd.Flags())
			if err != nil {
				return err
			}
			password, err := readPassword(cmd.InOrStdin(), cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			st, err := store.Open(cmd.Context(), o.Server.Database)
			if err != nil {
				return fmt.Errorf("open database: %w", err)
			}
			defer st.Close()
			u, err := recovery.ResetPassword(cmd.Context(), st, password, time.Now())
			if err != nil {
				return err
			}
			cmd.Printf("Reset the password of the administrator %s.\n", u.Name)
			return nil
		},
	}
	defineFlags(reset.Flags())
	unclaim := &cobra.Command{
		Use:   "unclaim",
		Short: "Return a server in mavio.dev mode to the unclaimed state",
		Long: `unclaim returns a server in mavio.dev mode to the unclaimed state when its
administrator's account is lost: the administrator becomes a member and is
signed out everywhere, and users and their data stay. Another account then
claims the server from its setup or with a claim code. It works on the
database the server's settings name, whether or not the server runs.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			o, err := load(cmd.Flags())
			if err != nil {
				return err
			}
			st, err := store.Open(cmd.Context(), o.Server.Database)
			if err != nil {
				return fmt.Errorf("open database: %w", err)
			}
			defer st.Close()
			u, err := recovery.Unclaim(cmd.Context(), st, time.Now())
			if err != nil {
				return err
			}
			if u.Name != "" {
				cmd.Printf("Unclaimed the server; %s is now a member.\n", u.Name)
			} else {
				cmd.Println("Unclaimed the server.")
			}
			return nil
		},
	}
	defineFlags(unclaim.Flags())
	backupCmd := &cobra.Command{
		Use:   "backup",
		Short: "Make a backup of the server",
		Long: `backup makes a backup of the server into its backup folder, as Backups in
its settings do, and prints its path: the database, chosen artwork,
plugins and their data. Run it while the server is stopped, so that the
folders do not change while they are copied; --restore restores the
backup into the empty database of a new server, of either database.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			o, err := load(cmd.Flags())
			if err != nil {
				return err
			}
			cfg := o.Server
			if cfg.BackupDir == "" {
				return errors.New("backups are off: backup-dir is empty")
			}
			metadataDir, err := filepath.Abs(cfg.MetadataDir)
			if err != nil {
				return err
			}
			st, err := store.Open(cmd.Context(), cfg.Database)
			if err != nil {
				return fmt.Errorf("open database: %w", err)
			}
			defer st.Close()
			b, err := backup.New(backup.Config{
				Store: st, Dir: cfg.BackupDir, Version: buildinfo.Version(),
				Folders: backup.Folders{Metadata: metadataDir, Plugins: cfg.PluginDir, PluginData: cfg.PluginDataDir},
			}).Create(cmd.Context())
			if err != nil {
				return err
			}
			cmd.Println(filepath.Join(cfg.BackupDir, b.Name))
			return nil
		},
	}
	defineFlags(backupCmd.Flags())
	admin.AddCommand(reset, unclaim, backupCmd)
	return admin
}

// readPassword asks for a new password twice when in is a terminal, and
// otherwise reads its first line.
func readPassword(in io.Reader, prompt io.Writer) (string, error) {
	if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		ask := func(label string) (string, error) {
			fmt.Fprint(prompt, label)
			b, err := term.ReadPassword(int(f.Fd()))
			fmt.Fprintln(prompt)
			return string(b), err
		}
		first, err := ask("New password: ")
		if err != nil {
			return "", err
		}
		again, err := ask("Again: ")
		if err != nil {
			return "", err
		}
		if first != again {
			return "", errors.New("the passwords differ")
		}
		return nonEmpty(first)
	}
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read password: %w", err)
	}
	return nonEmpty(strings.TrimRight(line, "\r\n"))
}

func nonEmpty(password string) (string, error) {
	if password == "" {
		return "", errors.New("the password is empty")
	}
	return password, nil
}
