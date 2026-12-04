// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Scott Friedman and Project Contributors
package group

import (
	"context"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
)

// SetSubscriptionAdminVerifiedCmd returns "group set-subscription-admin-verified"
// (Python globus-cli 3.45.0), which marks a group as verified by a
// subscription, or clears the verification with the special value "null".
func SetSubscriptionAdminVerifiedCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "set-subscription-admin-verified GROUP_ID [SUBSCRIPTION_ID|null]",
		Short: "Mark a group as a subscription-verified resource",
		Long: `Mark a group as a subscription-verified resource.

SUBSCRIPTION_ID is the ID of the subscription to which this group shall belong,
or "null" to mark the group as non-verified.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			groupID := args[0]
			subscriptionID, err := parseSubscriptionIDOrNull(args[1])
			if err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			client, err := getClient(ctx)
			if err != nil {
				return err
			}
			if err := client.SetSubscriptionAdminVerified(ctx, groupID, subscriptionID); err != nil {
				return fmt.Errorf("error setting group subscription verification: %w", err)
			}

			formatter := output.NewFormatter(viper.GetString("format"), cmd.OutOrStdout())
			if formatter.Format == output.FormatJSON {
				// The SDK method returns no body, so emit the document the
				// service echoes back: the group and its verifying
				// subscription (null when cleared).
				return formatter.FormatOutput(map[string]interface{}{
					"group_id":                       groupID,
					"subscription_admin_verified_id": subscriptionID,
				}, nil)
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Group subscription verification updated successfully")
			return nil
		},
	}
}

// parseSubscriptionIDOrNull parses a SUBSCRIPTION_ID argument that may be the
// special value "null" (case-insensitive), which yields nil. Otherwise the
// value must be a UUID, returned in canonical lowercase hyphenated form.
func parseSubscriptionIDOrNull(value string) (*string, error) {
	if strings.EqualFold(value, "null") {
		return nil, nil
	}
	id, ok := canonicalUUID(value)
	if !ok {
		return nil, fmt.Errorf(`%s is invalid. Expected either a UUID or the special value "null"`, value)
	}
	return &id, nil
}

// canonicalUUID accepts the forms Python's uuid.UUID does (hyphenated or not,
// optionally braced or "urn:uuid:"-prefixed, any case) and returns the
// canonical lowercase hyphenated string.
func canonicalUUID(value string) (string, bool) {
	s := strings.ReplaceAll(value, "urn:", "")
	s = strings.ReplaceAll(s, "uuid:", "")
	s = strings.Trim(s, "{}")
	s = strings.ReplaceAll(s, "-", "")
	if len(s) != 32 {
		return "", false
	}
	if _, err := hex.DecodeString(s); err != nil {
		return "", false
	}
	s = strings.ToLower(s)
	return s[0:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:32], true
}
