// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"

	"github.com/pem-sh/ward/internal/backup"
	"github.com/spf13/cobra"
)

func newBackupCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "backup <path>",
		Short: "Back up a file now",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, err := authenticatedClient()
			if err != nil {
				return err
			}

			snap, err := backup.Run(cmd.Context(), api, nil, args[0])
			if err != nil {
				return err
			}

			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Backed up %s\n", args[0])
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "  snapshot %s (%d bytes)\n", snap.SnapshotID, snap.SizeBytes)
			return nil
		},
	}
}
