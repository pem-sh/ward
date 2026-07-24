// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"

	"github.com/pem-sh/ward/internal/restore"
	"github.com/spf13/cobra"
)

func newRestoreCommand() *cobra.Command {
	var snapshotID, out string

	cmd := &cobra.Command{
		Use:   "restore",
		Short: "Restore a snapshot",
		RunE: func(cmd *cobra.Command, args []string) error {
			api, err := authenticatedClient()
			if err != nil {
				return err
			}

			snap, err := restore.Run(cmd.Context(), api, nil, snapshotID, out)
			if err != nil {
				return err
			}

			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Restored snapshot %s to %s\n", snap.SnapshotID, out)
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "  original path %s\n", snap.SourcePath)
			return nil
		},
	}

	cmd.Flags().StringVar(&snapshotID, "snapshot", "", "snapshot to restore (defaults to the most recent)")
	cmd.Flags().StringVar(&out, "out", ".", "directory to restore into")

	return cmd
}
