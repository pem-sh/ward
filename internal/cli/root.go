// Package cli implements the ward command-line interface.
package cli

import (
	"fmt"

	"github.com/pem-sh/ward/internal/client"
	"github.com/pem-sh/ward/internal/clientconfig"
	"github.com/spf13/cobra"
)

// Execute runs the ward CLI.
func Execute() error {
	root := &cobra.Command{
		Use:           "ward",
		Short:         "Super simple backups",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.AddCommand(newSignupCommand(), newBackupCommand(), newRestoreCommand())
	return root.Execute()
}

// authenticatedClient builds a client from saved configuration, failing
// clearly when the machine has not been signed up yet.
func authenticatedClient() (*client.Client, error) {
	cfg, err := clientconfig.Load()
	if err != nil {
		return nil, err
	}
	if cfg.Credential == "" {
		return nil, fmt.Errorf("no credential found: run `ward signup --email you@example.com` first, or set WARD_API_KEY")
	}
	return client.New(cfg.ServerURL, cfg.Credential), nil
}

// Temporary stubs, replaced in Tasks 11 and 12.
func newBackupCommand() *cobra.Command {
	return &cobra.Command{Use: "backup", Hidden: true, RunE: func(*cobra.Command, []string) error { return nil }}
}

func newRestoreCommand() *cobra.Command {
	return &cobra.Command{Use: "restore", Hidden: true, RunE: func(*cobra.Command, []string) error { return nil }}
}
