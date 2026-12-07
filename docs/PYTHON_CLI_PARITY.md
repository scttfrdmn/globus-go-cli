<!-- SPDX-License-Identifier: Apache-2.0 -->
<!-- SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors -->

# Parity with the upstream Python Globus CLI

This tracks the Go CLI's command coverage against the reference
[Globus CLI (Python)](https://github.com/globus/globus-cli).

As of **Phase 3**, the Go CLI uses a **flat command structure matching the
Python CLI**: auth and transfer operations are top-level commands, not nested
under `auth`/`transfer` groups. So `globus login`, `globus logout`,
`globus whoami`, `globus get-identities`, `globus ls`, `globus mkdir`,
`globus rm`, `globus transfer SRC DEST`, `globus task show`, and
`globus endpoint search` are all invoked exactly as in the Python CLI.
`group`, `search`, `flows`, and `timer` remain command groups (the Python CLI
groups these too); `compute` is a Go-only extension group.

- **Python globus-cli compared:** 3.45.0 (latest as of 2026-12-04). Its
  `list-commands` lists 168 leaf commands, and the Go CLI has all of them
  (165 at 4.10.0-2).
  See the [Open gaps vs 3.45.0](#open-gaps-vs-python-globus-cli-3450) section below.
- **Go CLI:** 308 command paths (groups included) across auth, transfer, GCS,
  search, groups, flows, streams, timer, compute, project and config.

Note the version numbers are independent: the Go CLI tracks the Globus **SDK**,
while the Python **CLI** versions separately (3.45.0).

## SDK backing: v4 migration (Phase 2b)

The backable service command groups — **transfer, groups, search, flows,
compute, timer** — now build on the **v4 Go SDK** (`globus-go-sdk/v4`, now v4.10.0-3 tracking
Python globus-sdk 4.10.0) with per-resource-server GlobusApp tokens, replacing
the previous v3 SDK + single-combined-token model. Each package has a
`client.go` `getClient(ctx)` helper over `pkg/globusauth`.

The v4 models differ from v3 in places, so a few flags are retained for
command-surface stability but are currently **no-ops** (they do not map to a v4
request field):

- `flows update --public`; `flows` create/update auth-policy flags
  (`--high-assurance`, `--required-mfa`, `--session-policies`) and run-list
  `--orderby` (v4 run list has no server-side orderby; `--status` is filtered
  client-side).
- `search` index create/update `--monitored` / `--active` (v4 `IndexCreate`/
  `IndexUpdate` carry only display name + description).

As of **Phase 2c**, the auth package (`login`, `device`, `logout`, `refresh`,
`tokens`, `whoami`, `identities`) and `root.go` are also on v4, and the
transitional legacy-token bridge has been removed. The CLI now depends solely
on the v4 SDK (v3 dropped from `go.mod`). `device` runs a real OAuth2
device-code flow and `identities lookup` performs a real `GetIdentities` call
(both were previously stubs).

## Coverage by area

| Area | Python CLI | Go CLI | Status |
|------|-----------|--------|--------|
| Login / logout / whoami | ✅ | ✅ (`login`/`logout`/`whoami`) | Covered |
| Identity lookup | `get-identities` | ✅ (`get-identities`) | Covered |
| Transfer submit / ls / mkdir / rename / rm / stat | ✅ | ✅ — `transfer`, `ls`, `mkdir`, `rm`, `rename`, `stat`, `delete` | Covered (Phase 4) |
| Tasks (show/list/cancel/wait/event-list/pause-info/update/generate-submission-id) | ✅ (8) | ✅ — all 8 | Covered |
| Endpoint search / show / update / delete | ✅ | ✅ — search/show/list/update/delete | Covered (Phase 4) |
| Endpoint roles | ✅ (create/delete/list/show) | ✅ (`endpoint role list/show/create/delete`) | Covered (Phase 4) |
| Endpoint permissions (ACLs) | ✅ (5) | ✅ (`endpoint permission list/show/create/update/delete`) | Covered (Phase 4) |
| Bookmarks | ✅ (5) | ✅ (`bookmark list/show/create/rename/delete`) | Covered (Phase 4) |
| Collections / GCS management | ✅ (`collection`, `gcs`, `endpoint storage-gateway/user-credential`; 39 cmds) | ✅ — `gcs collection` / `collection` list/show/create guest\|mapped/update/delete/role, `gcs endpoint` show/update/set-subscription-id/role, `gcs`/`endpoint` storage-gateway and user-credential, plus Go-only `gcs info` and `collection cat` | Covered |
| GCP (Connect Personal) | ✅ (6) | ✅ (`gcp create mapped/guest`, `gcp update mapped/guest`, `gcp set-subscription-id`, `gcp set-subscription-admin-verified`, `endpoint local-id`) | Covered — cloud-API mgmt (not local-agent control, same as Python) |
| Streams / tunnels | ✅ (8, under `streams`) | ✅ `streams tunnel create/list/show/update/stop/delete/events`, `streams access-point show` (+ Go-only `list`), with the Python argument shapes. The older top-level `tunnel` / `stream-access-point` groups still work but are deprecated | Covered |
| Search (index/query/ingest/task/role/subject/delete-by-query) | ✅ (15) | ✅ — incl. `index role list/create/delete`, `task list` and `delete-by-query` | Covered |
| Groups (member/role/policy/invite/join/leave/subscription) | ✅ (19) | ✅ — create/delete/list/show/update, member add/invite/list/remove/approve/reject (+ Go-only accept/decline), `invite accept/decline`, join/leave, `set-policies` (+ `policies show/set`), `set-subscription-admin-verified`, `get-by-subscription`, `get-subscription-info` | Covered |
| Flows (create/run/list/show/update/validate/logs) | ✅ (20) | ✅ comparable — incl. `validate`, `run delete`, `run resume`, `web-input list/show/respond` (3.43), `registered-api list/show` (3.42) | Covered |
| Timers | ✅ (7) | ✅ (create/list/show/pause/resume/delete) | Covered |
| `api` raw passthrough | ✅ (7 services) | ✅ (`api auth/transfer/groups/search/flows/timers/gcs`, + Go-only `compute`) | Covered |
| `session` (consent/show/update) | ✅ (3) | ✅ — `session show` (via `include=session_info`), `session update` (step-up re-auth), `session consent` (scoped consent) | Covered (Phase 8) |
| Endpoint-manager (admin) | ✅ | ✅ (`endpoint-manager` — monitored-endpoints, task-list/show/cancel/pause/resume, pause-rule, ...) | Covered (Phase 6) |
| Endpoint set-subscription-id / my-shared-endpoint-list | ✅ | ✅ | Covered (Phase 6) |
| `list-commands` / `version` / `cli-profile-list` / `update` | ✅ | ✅ | Covered |
| Compute | ❌ (not in Python CLI) | ✅ (endpoint/function/task) | Go-only extension |
| Project / client / credential management | ❌ (console-only in Python CLI) | ✅ (`project`, `project client`, `project credential` incl. rotation) | Go-only extension |

**JSON output shape (Phase 6):** list commands emit the enveloped service
document under `-F json` (`{"DATA_TYPE": ..., "DATA": [...]}`), matching the
Python CLI, rather than a bare array. (Groups list is a bare array in both CLIs.)

## Gap classification

Two kinds of gap, important to distinguish:

### A. CLI gaps the Go SDK already supports (exposing them is CLI-only work)

**Phase 4 wired up most of these** — now covered: bookmarks
(`bookmark list/show/create/rename/delete`), endpoint roles
(`endpoint role list/show/create/delete`), endpoint ACLs
(`endpoint permission list/show/create/update/delete`), endpoint
`update`/`delete`, transfer `rename`/`stat`/`delete`, task
`event-list`/`pause-info`/`update`, and group membership actions
(`member accept/decline/approve/reject`, real `join`/`leave`/`invite`) plus
`group policies show/set`.

Endpoint `set-subscription-id`, `my-shared-endpoint-list` and the
`endpoint-manager` admin surface followed in Phase 6.

`session show/update/consent` is now DONE (Phase 8): `show` reads
`include=session_info`; `update` re-runs the login flow with
`session_required_*` params (SDK v4.8.1-4), taking Python's IDENTITY
arguments, `--all` and `--policy`; `consent` runs a scoped login.

### B. Gaps with no v3 SDK support (need SDK work first, or are out of scope)

- **`api` raw passthrough** — DONE (Phase 5). `globus api <service> METHOD PATH`
  for auth/transfer/groups/search/flows/timer/compute, over the core client.
- **Streams / tunnels** — DONE (Phase 5). The v4 transfer client's
  tunnel/stream-access-point methods now back real `tunnel` and
  `stream-access-point` commands (the "unavailable" stubs are gone).
- **GCS / collections management** (`collection`, `gcs`) — DONE (Phase 7). The
  two former blockers were resolved with SDK support:
  1. the endpoint's **GCS Manager URL** is now on the transfer `Endpoint`
     (`gcs_manager_url`, SDK v4.8.1-2), so the CLI resolves the manager address
     from the endpoint ID via the Transfer API; and
  2. **dynamic consents** — as in Python, `globus login --gcs
     ENDPOINT_ID[:MAPPED_COLLECTION_ID]` requests the endpoint's
     `manage_collections` scope (with a dependent `data_access` scope on the
     mapped collection), and the commands read that token
     (`pkg/globusauth.GCSConfig`, #120). Without it they fail, as Python's
     `get_gcs_client` does, with a MissingLoginError naming the `globus login
     --gcs` command to run.
  The `gcs collection` / `collection`, `gcs endpoint`, storage-gateway and
  user-credential trees follow Python 3.45.0's shape (#55, #56), and
  `gcs endpoint set-subscription-id` (#79) completes them on SDK v4.10.0-4,
  which also lets updates send explicit nulls and empty lists. Collection
  commands take a COLLECTION_ID and find the owning endpoint and GCS Manager
  through Transfer; the older `ENDPOINT_ID COLLECTION_ID` forms still work.
  `collection cat ENDPOINT_ID COLLECTION_ID PATH` (Go-only) reads a file over
  the collection's HTTPS data plane, using the collection's `https` scope (a
  separate per-collection data-access consent, escalated on first use).
- **GCP (Globus Connect Personal)** — DONE. Like the Python CLI, the `gcp`
  commands manage GCP endpoints/collections through the **Globus service API**,
  not the local agent: `gcp create mapped` registers an endpoint (via the new
  SDK `transfer.CreateEndpoint`, SDK v4.8.1-5) and prints a setup key;
  `gcp create guest` creates a guest collection; `gcp set-subscription-id`. The
  one genuinely local piece, `endpoint local-id`, reads
  `~/.globusonline/lta/client-id.txt` (no network, mirroring
  `globus_sdk.LocalGlobusConnectPersonal`). Neither the Python CLI nor this one
  installs/starts/stops the local GCP agent.

## Compute is a Go-only extension

The Go CLI exposes a `compute` command tree; the Python CLI has **no** compute
commands (Globus Compute has its own separate `globus-compute` CLI). The Go
compute commands are limited by the Compute web API (no list/cancel/run of tasks
or functions server-side — those require the Globus Compute serialization SDK).

## Project / client / credential management is a Go-only extension

The Go CLI's `project` command tree manages Globus Auth **projects**, their
registered **clients** (service accounts / app registrations), and client
**secret credentials** — the developer-console administrative surface. The
Python `globus-cli` has **no** commands for this (it is web-console only); the
capability is ported from the standalone `globus-project-manager` tool onto the
v4 SDK. Highlights:

- `project list/show/create/update/delete` and `project admin list/add/remove`.
- `project client list/show/create/update/delete` plus `update-redirect-uris`
  and `update-metadata`.
- `project credential list/create/delete` plus **rotation** (`rotate`,
  `list-age`, `process-deletions`) with a transition period. The Globus Auth API
  has no rotation primitive, so rotation state (linked new/old credentials +
  scheduled-deletion dates) is tracked in a per-profile local file
  `~/.globus-cli/credential-state-<profile>.json`.

These commands require the `manage_projects` scope, which the standard `globus
login` scope set omits; the CLI obtains it via a one-time consent (escalated on
first use), stored under a dedicated token namespace so it never collides with
the login token (both live on `auth.globus.org`).

## Open gaps vs Python globus-cli 3.45.0

None in command coverage: a `globus list-commands` diff against an installed
globus-cli 3.45.0 finds all 168 of its leaf commands in the Go CLI.

Behavior gaps:

- **Logins made by earlier releases.** Like Python, the Go CLI now logs in
  through a per-profile templated confidential client
  (`~/.globus-cli/clients/<profile>.json`, created from the configured native
  client on first use): `login`, `session update`, `session consent` and the
  scoped consents of the `project` and `collection` commands run Python's
  confidential authorization-code flow as it (no PKCE, `access_type=offline`,
  `prompt=login`, Basic auth on the code exchange), and each stored token is
  refreshed, revoked and introspected as the client it was issued to (#69).
  Python has no earlier login to carry over; the Go CLI's logins from before
  this change were made as the native client, and keep refreshing and
  revoking as it until the next `globus login`. Until then `session show` and
  `tokens introspect` fail with a MissingLoginError telling the user to log
  in again, and `globus login` does not report such a login as already done.
  The Go CLI's `device` flow, which Python lacks, also runs as the templated
  client. `logout --delete-client` deletes it after revoking the tokens,
  where Python deletes it first.

`whoami --linked-identities` reads userinfo `identity_set`, as Python does.

Upstream 3.40–3.45 changes already matched: `flows create/update
--authentication-policy-id` (3.40), `session update --scope` (3.40),
`api transfer` `/v0.10` prefixing with `/v2/` paths left alone (3.42),
Domain in `endpoint search/show` and Subscription ID in `group list` (3.42),
the Flows `all` login scope (3.41), the `streams` group (3.41/3.42), fish
completion (3.44, via
`globus completion fish`), and 3.45's `logout` credential fix with `--yes` /
`--ignore-errors`. The Python 3.41 timer-name and 3.43
`get-identities` case-folding fixes don't apply here: the Go CLI requires
`timer create --name` and prints identities as returned by Auth.

## Summary

The Go CLI is a **functional drop-in replacement** for the most-used parts of
the Python CLI (see the open gaps above), all on the v4 SDK: flat command paths,
matching global flags and JSON output (enveloped `DATA`), per-resource-server
GlobusApp auth, and command coverage spanning auth (incl. `session
show/update/consent`), transfer + endpoint administration + endpoint-manager,
streams/tunnels, groups, search, flows, timers, GCS `collection`/`gcs`, `api`
raw passthrough, and the `list-commands`/`version` meta commands — plus a
compute extension the Python CLI lacks.

The CLI covers the core Python `globus` command surface, including GCP
endpoint/collection management (`gcp ...`, cloud-API — matching Python, not
local-agent control) and `endpoint local-id`. GCS data-plane file access is
started (`collection cat`); more data-plane operations (e.g. HTTPS directory
listing) could follow using the same per-collection `https`-scope consent.
Installing/starting/stopping the local GCP agent is deliberately out of scope
(the Python CLI does not do it either).

## Per-command flag parity

Each command's flags were audited against the installed Python `globus` CLI and
the gaps closed wherever the v4 SDK backs the underlying request field (flat
transfer ops, task, endpoint + collection/gcs admin, groups, search, flows,
timer, auth/session). Flags that the v4 SDK cannot express are intentionally
**not** added (no silent no-ops); the notable SDK-blocked flags are:

- **Auth provisioning** — `endpoint role/permission create --provision-identity`
  (needs Auth identity provisioning, not in the Transfer SDK).
- **`endpoint update --managed`** — requires resolving the caller's subscription
  ID; use `--subscription-id`.
- **The local-server login flow** — `login` and `session update` always use
  the paste-code flow, which Python's `--no-local-server` selects; both
  accept `--no-local-server`. (`session update --all` is no longer blocked:
  like Python, it reads the identity set from userinfo.)
- **`login --timer flow:FLOW_ID`** — not yet ported (not SDK-blocked): the
  Timers scope with a dependent flow scope, which Python's `timer create
  flow` check suggests. Timers is selectable via `login --scopes timers`
  (opt-in because its client-specific scope isn't requestable by a generic
  client — see #40); that login scope (`.../timers.api`) is not Python's
  (`.../524230d7-.../timer`), which `session consent --timer-data-access`
  requests. (`login --gcs`, `login --flow` and `session consent
  --timer-data-access` are no longer gaps, #120.)
- **`timer create transfer --notify/--skip-source-errors/--fail-on-quota-errors`**
  — transfer-body extras not modeled by the timers schedule/body types.
- **Granular `task list --filter-task-id/type/label/date`** — absent from the
  SDK options. (`search query --bypass-visible-to/--filter-principal-sets`
  are no longer blocked: `search query` sends its request and query document
  as given, without the SDK's typed options.)
- **`flows list --limit`** (marker-paginated).

These are tracked so the absence is intentional and discoverable; each becomes
addable if/when the SDK grows the corresponding field.
