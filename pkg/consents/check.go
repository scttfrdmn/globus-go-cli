// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package consents

import (
	"context"
	"errors"
	"fmt"

	"github.com/scttfrdmn/globus-go-cli/pkg/errhooks"
	"github.com/scttfrdmn/globus-go-sdk/v4/pkg/services/auth"
)

// AuthClientFunc returns the Auth client consents are looked up with.
type AuthClientFunc func(ctx context.Context) (*auth.Client, error)

// HasRequiredConsent is the Python CLI's _has_required_consent: whether the
// current user's consents meet the scope strings requiredScopes. It looks
// up the user's identity ID (the userinfo sub; Python reads it from the
// stored login) and the user's consents with the Auth client from
// authClient.
func HasRequiredConsent(ctx context.Context, authClient AuthClientFunc, requiredScopes []string) (bool, error) {
	ac, err := authClient(ctx)
	if err != nil {
		return false, err
	}
	info, err := ac.GetUserInfo(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to determine the current identity: %w", err)
	}
	if info.Sub == "" {
		return false, errors.New("failed to determine the current identity: userinfo has no sub")
	}
	list, err := ac.GetConsents(ctx, info.Sub, false)
	if err != nil {
		return false, fmt.Errorf("failed to get consents: %w", err)
	}
	forest, err := NewForest(list)
	if err != nil {
		return false, fmt.Errorf("failed to check consents: %w", err)
	}
	met, err := forest.MeetsScopeRequirements(requiredScopes)
	if err != nil {
		return false, fmt.Errorf("failed to check consents: %w", err)
	}
	return met, nil
}

// CheckInactiveReason is the Python CLI's check_inactive_reason, shared by
// flows run resume and timer resume, for a run or timer that is inactive
// because of gare (nothing is checked when gare is nil). entity ("run" or
// "timer") names it in the messages.
//
// When gare requires scopes the user has not consented to (see
// HasRequiredConsent), it returns an *errhooks.AuthRequirementsError saying
// a consent is missing. Otherwise, when gare has requirements besides
// scopes (see errhooks.AuthorizationParameters.OtherRequirements), it
// returns one saying so, with epilog. The root error hooks print the
// "globus session" command that meets gare's requirements and exit with
// status 4.
func CheckInactiveReason(ctx context.Context, gare *errhooks.GARE, authClient AuthClientFunc, entity, epilog string) error {
	if gare == nil {
		return nil
	}
	if scopes := gare.AuthorizationParameters.RequiredScopes; len(scopes) > 0 {
		met, err := HasRequiredConsent(ctx, authClient, scopes)
		if err != nil {
			return err
		}
		if !met {
			return &errhooks.AuthRequirementsError{
				Message: fmt.Sprintf("This %s is missing a necessary consent in order to resume.", entity),
				GARE:    gare,
			}
		}
	}
	// The scopes may have been checked and met; anything else the GARE
	// requires (a session requirement, say) is left for the user to meet.
	if len(gare.AuthorizationParameters.OtherRequirements()) > 0 {
		return &errhooks.AuthRequirementsError{
			Message: fmt.Sprintf("This %s has additional authentication requirements that must be met in order to resume.", entity),
			GARE:    gare,
			Epilog:  epilog,
		}
	}
	return nil
}
