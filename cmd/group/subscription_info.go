// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package group

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/output"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/core"
)

// notVisibleHint is the hint get-by-subscription prints (on an interactive
// terminal) when the caller cannot see the subscription's group.
const notVisibleHint = "The Group for this Subscription is not visible to you.\n"

// GetSubscriptionInfoCmd returns "group get-subscription-info SUBSCRIPTION_ID"
// (Python globus-cli 3.45.0), which shows a subscription and the ID of the
// group that provides it.
func GetSubscriptionInfoCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "get-subscription-info SUBSCRIPTION_ID",
		Short: "Show data about a specific Subscription",
		Long:  `Show data about a specific Subscription.`,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			info, err := subscriptionInfo(ctx, args[0])
			if err != nil {
				return err
			}
			f := output.NewFormatter(viper.GetString("format"), cmd.OutOrStdout())
			if f.Format == output.FormatJSON || f.Format == output.FormatUnix {
				return f.FormatOutput(info, nil)
			}
			return output.WriteRecord(cmd.OutOrStdout(), docRecord(info, subscriptionInfoFields))
		},
	}
}

// GetBySubscriptionCmd returns "group get-by-subscription SUBSCRIPTION_ID"
// (Python globus-cli 3.45.0), which shows the group that provides a
// subscription.
func GetBySubscriptionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "get-by-subscription SUBSCRIPTION_ID",
		Short: "Show the group for a specific subscription",
		Long: `Show the group which provides a specific subscription.

If the group is not visible to the current user, only the group ID will be shown.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			info, err := subscriptionInfo(ctx, args[0])
			if err != nil {
				return err
			}
			// As in Python, JSON and unix output show the subscription
			// document and do not look up the group.
			f := output.NewFormatter(viper.GetString("format"), cmd.OutOrStdout())
			if f.Format == output.FormatJSON || f.Format == output.FormatUnix {
				return f.FormatOutput(info, nil)
			}

			group, err := visibleGroup(ctx, info)
			if err != nil {
				return err
			}
			if len(group) > 0 {
				return output.WriteRecord(cmd.OutOrStdout(), docRecord(group, groupFieldsWithSubscription))
			}
			output.PrintCommandHint(cmd.OutOrStdout(), cmd.ErrOrStderr(), notVisibleHint)
			return output.WriteRecord(cmd.OutOrStdout(), docRecord(info, subscriptionInfoFields))
		},
	}
}

// subscriptionInfo validates a SUBSCRIPTION_ID argument and returns the
// subscription's document from GET /subscription_info/{id}: the providing
// group's ID, the subscription ID and the (restricted) subscription_info.
func subscriptionInfo(ctx context.Context, arg string) (map[string]interface{}, error) {
	id, ok := canonicalUUID(arg)
	if !ok {
		return nil, fmt.Errorf("Invalid value for 'SUBSCRIPTION_ID': '%s' is not a valid UUID.", arg)
	}
	info, err := getDoc(ctx, "/subscription_info/"+id, nil)
	if err != nil {
		return nil, fmt.Errorf("error getting subscription info: %w", err)
	}
	return info, nil
}

// visibleGroup returns the document of the group that provides the
// subscription, with the caller's memberships (include=my_memberships), or
// nil if Groups refuses to show it (HTTP 403), as the Python CLI's
// try_resolve_group does.
func visibleGroup(ctx context.Context, info map[string]interface{}) (map[string]interface{}, error) {
	groupID, _ := info["group_id"].(string)
	if groupID == "" {
		return nil, nil
	}
	group, err := getDoc(ctx, "/groups/"+url.PathEscape(groupID), url.Values{"include": {"my_memberships"}})
	var apiErr *core.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("error getting group: %w", err)
	}
	return group, nil
}
