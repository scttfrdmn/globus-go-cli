// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package cmd

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/scttfrdmn/globus-go-cli/pkg/globusauth"
)

// pythonRequiredLogins lists the commands that the Python CLI (3.45.0)
// declares with LoginManager.requires_login, grouped by the services they
// declare. Commands are named by their path below "globus". Commands the
// Python CLI does not have, and requirements that depend on a command's
// arguments (GCS endpoints and collections, a flow's own scope), are not
// listed: those are checked when the command builds its client, as
// Python's get_gcs_client and get_specific_flow_client check them (see
// globusauth.Authorizer, globusauth.GCSConfig and globusauth.FlowConfig).
var pythonRequiredLogins = []struct {
	services []globusauth.Service
	commands []string
}{
	{[]globusauth.Service{globusauth.ServiceAuth}, []string{
		"api auth",
		"get-identities",
		"session show",
		"session update",
		"whoami",
	}},
	{[]globusauth.Service{globusauth.ServiceAuth, globusauth.ServiceFlows}, []string{
		"flows registered-api show",
		"flows web-input show",
	}},
	{[]globusauth.Service{globusauth.ServiceAuth, globusauth.ServiceFlows, globusauth.ServiceSearch}, []string{
		"flows delete",
		"flows run cancel",
		"flows run delete",
		"flows run resume",
		"flows run show",
		"flows run show-definition",
		"flows run update",
		"flows show",
		"flows start",
		"flows update",
	}},
	{[]globusauth.Service{globusauth.ServiceAuth, globusauth.ServiceFlows, globusauth.ServiceTimers}, []string{
		"timer create flow",
	}},
	{[]globusauth.Service{globusauth.ServiceAuth, globusauth.ServiceSearch}, []string{
		"search index role create",
		"search index role list",
		"search subject show",
	}},
	{[]globusauth.Service{globusauth.ServiceAuth, globusauth.ServiceTimers, globusauth.ServiceTransfer}, []string{
		"timer create transfer",
	}},
	{[]globusauth.Service{globusauth.ServiceAuth, globusauth.ServiceTransfer}, []string{
		"api gcs",
		"collection create guest",
		"collection create mapped",
		"collection list",
		"collection show",
		"collection update",
		"endpoint permission create",
		"endpoint permission list",
		"endpoint permission show",
		"endpoint role create",
		"endpoint role list",
		"endpoint role show",
		"endpoint search",
		"endpoint storage-gateway list",
		"endpoint user-credential create from-json",
		"endpoint user-credential create posix",
		"endpoint user-credential create s3",
		"endpoint user-credential delete",
		"endpoint user-credential list",
		"endpoint user-credential show",
		"gcs collection create guest",
		"gcs collection create mapped",
		"gcs collection list",
		"gcs collection show",
		"gcs collection update",
		"gcs storage-gateway list",
		"gcs user-credential create from-json",
		"gcs user-credential create posix",
		"gcs user-credential create s3",
		"gcs user-credential delete",
		"gcs user-credential list",
		"gcs user-credential show",
		"streams access-point show",
		"streams tunnel create",
		"streams tunnel delete",
		"streams tunnel events",
		"streams tunnel list",
		"streams tunnel show",
		"streams tunnel stop",
		"streams tunnel update",
	}},
	{[]globusauth.Service{globusauth.ServiceFlows}, []string{
		"api flows",
		"flows create",
		"flows list",
		"flows registered-api list",
		"flows run list",
		"flows run show-logs",
		"flows validate",
		"flows web-input list",
		"flows web-input respond",
	}},
	{[]globusauth.Service{globusauth.ServiceGroups}, []string{
		"api groups",
		"group create",
		"group delete",
		"group get-by-subscription",
		"group get-subscription-info",
		"group invite accept",
		"group invite decline",
		"group join",
		"group leave",
		"group list",
		"group member add",
		"group member approve",
		"group member invite",
		"group member list",
		"group member reject",
		"group member remove",
		"group set-policies",
		"group set-subscription-admin-verified",
		"group show",
		"group update",
	}},
	{[]globusauth.Service{globusauth.ServiceSearch}, []string{
		"api search",
		"search delete-by-query",
		"search index create",
		"search index delete",
		"search index list",
		"search index role delete",
		"search index show",
		"search index update",
		"search ingest",
		"search query",
		"search subject delete",
		"search task list",
		"search task show",
	}},
	{[]globusauth.Service{globusauth.ServiceTimers}, []string{
		"api timers",
		"timer delete",
		"timer list",
		"timer pause",
		"timer resume",
		"timer show",
	}},
	{[]globusauth.Service{globusauth.ServiceTransfer}, []string{
		"api transfer",
		"bookmark create",
		"bookmark delete",
		"bookmark list",
		"bookmark rename",
		"bookmark show",
		"collection delete",
		"collection role delete",
		"collection role list",
		"collection role show",
		"delete",
		"endpoint delete",
		"endpoint my-shared-endpoint-list",
		"endpoint permission delete",
		"endpoint permission update",
		"endpoint role delete",
		"endpoint set-subscription-id",
		"endpoint show",
		"endpoint update",
		"gcp create guest",
		"gcp create mapped",
		"gcp set-subscription-admin-verified",
		"gcp set-subscription-id",
		"gcp update guest",
		"gcp update mapped",
		"gcs collection delete",
		"gcs collection role delete",
		"gcs collection role list",
		"gcs collection role show",
		"gcs endpoint role create",
		"gcs endpoint role delete",
		"gcs endpoint role list",
		"gcs endpoint role show",
		"gcs endpoint set-subscription-id",
		"gcs endpoint show",
		"gcs endpoint update",
		"ls",
		"mkdir",
		"rename",
		"rm",
		"stat",
		"task cancel",
		"task event-list",
		"task generate-submission-id",
		"task list",
		"task pause-info",
		"task show",
		"task update",
		"task wait",
		"transfer",
	}},
}

// requiredLogins maps a command's path below the root to the services it
// requires a login for (see pythonRequiredLogins).
var requiredLogins = indexRequiredLogins()

// indexRequiredLogins builds requiredLogins from pythonRequiredLogins.
func indexRequiredLogins() map[string][]globusauth.Service {
	index := map[string][]globusauth.Service{}
	for _, group := range pythonRequiredLogins {
		for _, path := range group.commands {
			index[path] = group.services
		}
	}
	return index
}

// commandPath is cmd's path below the root, e.g. "endpoint permission list".
func commandPath(cmd *cobra.Command) string {
	return strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()+" ")
}

// requireLogins is the Python CLI's requires_login check, made before cmd
// runs: a MissingLoginError naming, together, every service cmd requires
// that the profile has no login for (no stored token, or one without every
// login scope), or nil. Like the rest of the CLI's login checks, it reads
// only the token store: unlike Python, it does not ask Globus Auth whether
// the refresh token is still valid.
func requireLogins(cmd *cobra.Command) error {
	services := requiredLogins[commandPath(cmd)]
	if len(services) == 0 {
		return nil
	}
	return globusauth.RequireLogin(viper.GetString("profile"), services...)
}
