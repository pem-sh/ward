// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"os"

	"github.com/pem-sh/ward/internal/client"
	"github.com/pem-sh/ward/internal/clientconfig"
	"github.com/spf13/cobra"
)

func newSignupCommand() *cobra.Command {
	var email, deviceName, server string

	cmd := &cobra.Command{
		Use:   "signup",
		Short: "Create a ward account and issue this machine's credential",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := clientconfig.Load()
			if err != nil {
				return err
			}
			if server != "" {
				cfg.ServerURL = server
			}

			if deviceName == "" {
				host, err := os.Hostname()
				if err != nil {
					host = "unnamed-device"
				}
				deviceName = host
			}

			result, err := client.New(cfg.ServerURL, "").Signup(cmd.Context(), email, deviceName)
			if err != nil {
				return err
			}

			if err := clientconfig.SaveCredential(result.Credential); err != nil {
				return err
			}
			if err := clientconfig.SaveServerURL(cfg.ServerURL); err != nil {
				return err
			}

			dir, err := clientconfig.Dir()
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Account created for %s\n", result.Email)
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Credential saved to %s\n", dir)
			return nil
		},
	}

	cmd.Flags().StringVar(&email, "email", "", "email address for the account (required)")
	cmd.Flags().StringVar(&deviceName, "device-name", "", "name for this device (defaults to the hostname)")
	cmd.Flags().StringVar(&server, "server", "", "ward server URL (defaults to $WARD_SERVER or "+clientconfig.DefaultServerURL+")")
	_ = cmd.MarkFlagRequired("email")

	return cmd
}
