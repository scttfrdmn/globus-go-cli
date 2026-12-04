// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package gcp

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"
)

// gcpSetSubscriptionAdminVerifiedCmd returns "gcp set-subscription-admin-verified"
// (Python globus-cli 3.45.0).
func gcpSetSubscriptionAdminVerifiedCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "set-subscription-admin-verified ENDPOINT_ID STATUS",
		Short: "Update a GCP collection's subscription verification status",
		Long: `Update a GCP collection's subscription verification status.

This operation requires membership in a Globus subscription group and has
authorization requirements which depend upon the caller's roles on the
subscription group and the collection.

Subscription administrators can grant or revoke verification on a collection
that is associated with their subscription without needing an administrator
role on the collection itself.

Users with the administrator effective role on the collection can revoke
verification on a collection, but must still be a subscription administrator
to grant verification.

STATUS must be a boolean expressing the subscription admin verified status.
A value of 'true' grants the status, and a value of 'false' revokes status.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			verified, err := parseBool(args[1])
			if err != nil {
				return fmt.Errorf("invalid value for STATUS: %w", err)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			client, err := getClient(ctx)
			if err != nil {
				return err
			}
			resp, err := client.SetSubscriptionAdminVerified(ctx, args[0], verified)
			if err != nil {
				return fmt.Errorf("failed to set subscription admin verification: %w", err)
			}
			return renderMessage(cmd.OutOrStdout(), resp)
		},
	}
}
