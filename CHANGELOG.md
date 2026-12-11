# Changelog

All notable changes to the Globus Go CLI will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- **Flows auth requirements errors also request the flow's own scope, as in
  Python** (#117). Python wraps 11 flows commands in its `FlowScopeInjector`:
  `flows show`, `delete`, `update` and `start`, and `flows run show`,
  `show-definition`, `update`, `cancel`, `delete`, `show-logs` and `resume`.
  When one of them gets an auth requirements error (a GARE, or a legacy
  `ConsentRequired`), the suggested `globus session consent` or `globus
  session update` command now requests the flow's `flow_<id>_user` scope
  first, unless a required scope already starts with it, so it also renews
  the flow's own token. The message is the default one. A run command looks
  the run's flow up in Search's Flows run index, and if that lookup fails the
  error prints as before; `flows run resume` uses the run's flow once it has
  the run, and `show-logs` covers its first page of log entries and its final
  check of the run. As in Python, `-F json` still prints the error document,
  and `--map-http-status` no longer maps these errors.

### Changed
- **`flows start` and `flows run resume` use the flow's own token, as in
  Python** (#117). Like Python's `SpecificFlowClient`, they start or resume
  the run with the token for the flow's `flow_<id>_user` scope that `globus
  login --flow FLOW_ID` stores, not the Flows token. Without that token they
  fail with Python's MissingLoginError, `Missing 'user' consent for a flow.`,
  and the `globus login --flow FLOW_ID` command to run (exit status 4).
  `flows run resume` first gets the run with the Flows token, for its flow
  ID, and fails before its inactive-reason check. `start --wait` still polls
  the run with the Flows token.

### Fixed
- **Flows commands use FLOW_ID and RUN_ID in canonical form, as in Python**
  (#117). The 11 commands above treat a UUID argument as `click.UUID` does:
  lowercase and hyphenated, without braces, a `urn:uuid:` prefix or
  surrounding spaces. That form goes into request paths, the Search lookup,
  the `globus login --flow` hint and the `globus flows run resume
  --skip-inactive-reason-check RUN_ID` epilog. An argument that is not a UUID
  is still sent as given.

## [4.11.0-1] - 2026-12-11

Dynamic dependent scopes: `login --gcs`/`--flow`, `session consent
--timer-data-access`, and Python's Timers scope in every login. Go SDK
v4.11.0-1 (Python globus-sdk 4.11.0), with a 401 refreshing the token and
retrying.

### Added
- **`login --gcs ENDPOINT_ID[:COLLECTION_ID]`, `login --flow FLOW_ID` and
  `session consent --timer-data-access COLLECTION_ID`, as in Python** (#120).
  `--gcs` requests the endpoint's `manage_collections` scope, with a
  dependent `data_access` scope on the mapped collection when one is given;
  `--flow` requests the flow's `flow_<id>_user` scope. Both may be repeated,
  and the login also requests the services' scopes. The tokens are stored,
  and recorded as issued to the CLI's templated client, where the commands
  read them, so `gcs`, `collection` and `api gcs` commands for the endpoint
  ask for no other consent, and `logout` revokes and removes them. `login`
  runs when any of them is missing; `--force` logs in again regardless, so
  the `globus login --gcs ... --force` hint for a timed-out session works.
  `--timer-data-access` requests Python's Timers scope with a dependent
  Transfer scope carrying each collection's optional `data_access` scope;
  like Python, `session consent` now also requests the Globus Auth login
  scopes, and takes no SCOPES when an option gives one.

### Changed
- **GCS commands without the endpoint's consent fail as in Python** (#120).
  `gcs`, `collection` and `api gcs` commands no longer start a consent login
  on first use. Like Python's `get_gcs_client`, they fail with a
  MissingLoginError: `Missing 'manage_collections' consent on an endpoint.`
  (or `Missing 'data_access' consent on a mapped collection.`) and the
  `globus login --gcs ENDPOINT_ID[:COLLECTION_ID]` command to run. Tokens
  that earlier consents stored are still read.
- **Go SDK v4.11.0-1, which ports Python globus-sdk 4.11.0** (#129). GCS
  output names the new Gfarm connector, which was `UNKNOWN (2aba8e4c-…)`
  before.

### Fixed
- **A plain `globus login` now includes Timers, as in Python** (#127). The
  CLI requested Timers with `https://auth.globus.org/scopes/a1a171d5-…/timers.api`,
  which is not a Timers scope, so #40 took Timers out of the default login.
  The CLI now requests Python's `TIMER_SCOPE_WITH_DEPENDENCIES`,
  `https://auth.globus.org/scopes/524230d7-ea86-4a52-8312-86065a9e0417/timer[urn:globus:auth:scope:transfer.api.globus.org:all]`,
  in every login, `session update` and `device` login, after Search and
  before Flows as Python orders them. As in Python's `has_login`, the login
  checks compare scope strings without their dependencies, since Globus
  Auth grants the token `.../timer` alone. A token from `session consent
  --timer-data-access` now satisfies the timer commands. A missing Timers
  login suggests plain `globus login` instead of `globus login --scopes
  timers`. The first `globus login` after upgrading logs in again, to get
  the Timers token.
- **A 401 refreshes the token and resends the request, as in Python**
  (#129). A token revoked before its recorded expiry used to fail the
  command. Now the CLI refreshes it as the client it was issued to, stores
  it, and retries once. If the refresh fails, the command reports the token
  endpoint's error (e.g. `invalid_grant`), as Python does, not the 401.
  `globus api --no-retry` turns the retry off.


## [4.10.0-4] - 2026-12-06

Python globus-cli 3.45.0 output and error parity: `-F json`, tables and
records, Python's exception hooks and usage errors, login checks, and the
templated client for `session show`/`tokens introspect`. Go SDK v4.10.0-6.

### Added
- **`flows run resume` and `timer resume` check the inactive reason, and
  take `--skip-inactive-reason-check`** (#115). As in Python, they get the
  run or timer first. When it is inactive for Globus Auth requirements, a
  consent you haven't granted (checked against your Auth consents) or a
  session requirement prints the `globus session consent`/`update` command
  to run (and, for a session requirement, how to resume afterwards) and
  exits with status 4 without resuming. `--skip-inactive-reason-check`
  skips the check. `timer resume` now sends `update_credentials` (true for a
  timer inactive for auth requirements) and prints the service's message,
  or with `-F json` its response, instead of a "Timer resumed successfully!"
  summary.
- **The CLI logs in through a templated client, as Python does** (#69).
  With no client secret configured, `login`, `session update`, `session
  consent`, the consents the `project` and `collection` commands ask for,
  and `device` run as a per-profile templated confidential client (a native
  app instance named "Globus CLI", made from the configured native client),
  created the first time one is needed. As in Python's confidential flow,
  the authorize URL has no PKCE challenge and carries `access_type=offline`
  and `prompt=login`, and the code is exchanged with HTTP Basic auth. The
  client's ID, secret and template are stored in
  `~/.globus-cli/clients/<profile>.json` (mode 0600), outside the tokens
  directory that `cli-profile-list` reads, with the resource servers, per
  token namespace, whose stored tokens were issued to it. Every stored token
  is refreshed (by any command and by `refresh`), revoked (`logout`, `tokens
  revoke`) and introspected as the client it was issued to, and refreshed
  tokens are now stored. A stored client made from a different
  `GLOBUS_CLIENT_ID` is replaced. With `GLOBUS_CLIENT_SECRET` set, the
  configured client logs in as before; it now refreshes with HTTP Basic
  auth, as Python's confidential clients do.
- **`session show` and `tokens introspect` work with the default native
  client** (#69): they introspect as the client the tokens were issued to,
  after refreshing an expired access token, as Python's `session show` does.
  A login made by an earlier release, as the native client, keeps refreshing
  and revoking as that client, but cannot be introspected: both commands
  print `MissingLoginError: Your login cannot be introspected: its tokens
  were issued to the CLI's native client. Log in again to enable
  introspection.` and `Please run: globus login` (exit status 4), and
  `globus login` no longer reports such a login as already logged in. A
  token Auth reports as not active (`{"active": false}`) is a
  MissingLoginError suggesting `globus login --force`, never an empty session
  or token. If Auth rejects the templated client (HTTP 401) while
  introspecting, a new one is created and the call retried once; while
  refreshing, the client is forgotten and the command fails with Python's
  `MissingLoginError: Missing login for ...`, so `globus login` creates a new
  one.
- `logout --delete-client` (hidden, as in Python) also deletes the templated
  client at Globus Auth, authenticated as itself, after revoking the tokens,
  and removes its stored credentials. Plain `logout` keeps it. If Auth cannot
  delete it, logout fails and keeps the credentials, unless
  `--ignore-errors` is given, which warns and removes them anyway. It does
  nothing when no templated client is stored or a client secret is
  configured. `logout --yes` skips the confirmation prompt, as before.

### Changed
- **Usage errors print and exit as Python's** (#122): an unknown or invalid
  option, a missing or extra argument, a missing required option, mutually
  exclusive options, an unknown command, or a group run without one exit
  with status 2 (was 1) and print click's format on stderr instead of
  cobra's usage block, e.g. `Usage: globus ls [OPTIONS]
  ENDPOINT_ID[:PATH]`, a blank line, and `Error: No such option '--foo'.
  Did you mean '--format'?`. As in Python, a command run with nothing that
  misses an argument prints what is missing and its help, a group run with
  nothing prints its help (on stderr), and only `globus api` suggests close
  command names.
- **`-F json` output matches Python's** (#98): keys are sorted (struct
  fields too), non-ASCII text is escaped as `\uXXXX`, `&`, `<` and `>` are
  no longer escaped, and floats print as Python prints them (`1.50` is
  `1.5`, `1e-7` is `1e-07`). The JSON shown in `collection show` and
  `user-credential` text output follows the same rules.
- **GCS text output shows usernames, as in Python** (#87). `collection list`,
  `show` and `create` (Owner), `collection role list`/`show` and `gcs
  endpoint role list`/`show`/`create` (Principal), and `user-credential
  list`/`show` (Globus Identity) look identities up in Auth, in batches of
  up to 100 IDs, and print their usernames. An identity Auth doesn't know
  prints as its ID, and a group principal as `Globus Group (GROUP_ID)`. An
  Auth error fails the command, as in Python. `-F json` (and `-F unix`)
  still print the IDs and URNs as returned, without asking Auth.
- **GCS commands explain session-timeout errors like Python** (#88) instead
  of printing the raw API error. An error with `authorization_parameters`
  (e.g. a high-assurance collection's authentication timeout) prints that
  you must re-authenticate, the service's `session_message`, and the
  `globus session update IDENTITY...` (or `--policy '...'`) command for the
  required identities, domains or policies, and exits with status 4 (or the
  `--map-http-status` code). `collection create guest` reports a timed-out
  session as `MissingLoginError` with `globus login --gcs ENDPOINT_ID
  --force` (`ENDPOINT_ID:MAPPED_COLLECTION_ID` when data_access applies).
- **API errors from every service print as in Python** (#104). Python's
  exception hooks run for every command, in Python's order, not only the GCS
  trees. `-F json` prints the error document on stderr. A `ConsentRequired`
  error suggests `globus session consent SCOPE...`, and
  `authorization_parameters` or a Flows auth requirement `globus session
  update ...`, on stdout, with exit status 4. Other API errors print
  Python's `Globus CLI Error: A Transfer API Error Occurred.` block (HTTP
  status, request_id, code, message; Flows validation details, Search
  error_data) instead of `Error: Globus API error [...]`; Auth
  `UNAUTHORIZED` and Transfer `AuthenticationFailed` say to run `globus
  login`; a failed connection prints a `Globus Error` block. Exit status is
  1, and `--map-http-status` still wins.
- **Login errors print as in Python** (#113). A command run without a
  stored login prints Python's `MissingLoginError: Missing login for Globus
  Transfer.` (Auth, Groups, Search, Flows, Timers, Compute, or the resource
  server's ID) and `Please run: globus login` (`globus login --scopes
  timers` for Timers, which a plain login doesn't request), with exit
  status 4, instead of `Error: not logged in: ...`. `session update` checks
  the Auth login first, as Python's does. `whoami` prints Python's "Unable
  to get user information. Please try logging in again." when userinfo
  fails with an Auth error (a failed token refresh too) and exits 1. An
  endpoint or collection of the wrong type for a `collection` or `gcs`
  command prints Python's two-line explanation and the command to run
  instead (`globus endpoint show ID`, `globus gcp update mapped ID`, ...) or
  that the operation isn't supported, with exit status 3.
  `collection create guest` checks that the ID is a collection before
  checking that it is a mapped one, as Python does.
- **Commands check their logins first, as Python's `requires_login` does**
  (#119). Each command checks the services Python declares for it (e.g.
  Auth and Transfer for `endpoint permission list`) before running, and
  names every missing one together: `MissingLoginError: Missing logins for
  Globus Auth and Globus Transfer.`, exit status 4. A stored token that
  wasn't granted every login scope of its service (such as an Auth login
  from before `view_identity_set`) counts as no login there and when a
  command builds its client. The check reads only the token store; unlike
  Python, it doesn't ask Globus Auth whether the refresh token still works.
- SDK pinned to **globus-go-sdk v4.10.0-6** (#119), whose API errors keep
  the response body as sent and which reports a refused token refresh, and
  a 429 or 5xx that outlasts its retries, as the API error the service
  returned.

### Fixed
- **`session show` prints Python's table** (#124): Username, ID and Auth
  Time (local time, `YYYY-MM-DD HH:MM TZ`) for each identity in the session,
  usernames looked up in Auth (`None` for one Auth doesn't know), after
  Python's hint pointing at `globus whoami`, instead of a Session ID line
  and IdentityID/AuthenticatedAt/MFA columns. `-F json` still prints the
  session_info document.
- **Text tables line up and use Python's layout** (#102). Tables printed
  through the shared formatter aligned the header separately from the data,
  so columns didn't line up. They now print as Python does: each cell padded
  to its column width and joined with ` | `, under a `-+-` rule (a ` | `
  rule with `GLOBUS_CLI_FOLD_TABLES=false`), folded only on a narrow
  interactive terminal.
- **`group show` prints Python's group record** (#96) instead of Groups v1
  fields that v2 doesn't return (Identity ID, Member Count, Is Group Admin,
  Public Group, timestamps), which printed zero values. Like Python, it asks
  for your memberships (`include=my_memberships`) and shows Group ID, Name,
  Description, Type, Visibility, Membership Visibility, Session Enforcement,
  Join Requests Allowed, Signup Fields, your Roles and Terms and Conditions,
  plus Subscription ID, BAA and High Assurance for a group with a
  subscription. `-F json` prints the group document as returned, and an
  invalid `GROUP_ID` is refused before any request.
- **JSON in flows, search and compute text output matches Python's** (#105).
  `flows run show-definition` prints the run's `GET /runs/{id}/definition`
  document (not the flow's current definition) as Python's
  `sort_json_keys=False` does, in text and `-F json`: indented, keys in the
  service's order. `search subject show` prints the subject's entry (or its
  entries) with keys in the service's order, and `-F json` prints the whole
  document as returned. `search query` text output is the subject of each
  result, one per line. `flows run show-logs` prints Python's Time, Code,
  Description table and gains `--details` (one record per entry, details as
  compact JSON in the service's key order) and `--reverse`; `-F json`
  prints `{"entries": [...]}`. The JSON block of `compute task show` is
  written as Python's JSON printer writes JSON.
- **`search query` sends and prints what Python does** (#110).
  `--query-document` is POSTed as given, so fields the SDK doesn't model are
  no longer dropped, with `--limit`, `--advanced` and the new
  `--bypass-visible-to` and `--filter-principal-sets` merged over the
  document's values. `-q` sends Python's query parameters (`limit=10` unless
  `--limit`, `advanced=True|False`), and `--offset` is sent only when
  given. `-q` and `--query-document` are mutually exclusive, and
  `--query-document -` reads stdin (in `delete-by-query` too). `-F json`
  and `--jmespath` work on the whole response document (facets, totals,
  paging) instead of the `gmeta` list.
- **Flows commands print Python's flow and run records** (#109). `flows
  show`, `create`, `update` and `delete` print the fields of Python's
  `flow_format_fields` (`delete` adds Deleted), and `flows start`, `run
  show`, `run update`, `run cancel`, `run resume` and `run delete` those of
  `flow_run_format_fields`, in Python's order, instead of their own layouts.
  Principals (owner, administrators, viewers, starters, run owner, managers
  and monitors) are usernames looked up in Auth in batches (an identity Auth
  doesn't know prints as its ID, a group as `Globus Group (GROUP_ID)`), dates
  are in local time as `YYYY-MM-DD HH:MM:SS`, and missing values print
  `None`. As in Python, text output no longer includes the flow's definition
  and input schema or the run's details. `-F json` prints the response
  document as returned, without asking Auth (`flows start` ignored `-F
  json`). `run show` gains `--include-flow-description`, `start --wait`
  prints the run once it has ended, and `create` sends an empty input schema
  when no `--schema-file` is given, as Python does, instead of failing.
- **`session update` works as Python's** (#103), so the `globus session
  update IDENTITY...` that session-timeout errors suggest now runs. It
  takes identity IDs, usernames or domains as arguments, `--all` (every
  identity in your identity set, from userinfo), `--policy`
  (comma-separated), `--scope` and `--no-local-server`. IDs and usernames
  must be in your identity set (each one that isn't is named, and the
  command exits 1); domains can't be mixed with them. Using none, or more
  than one, of IDENTITY values, `--all` and `--policy` is a usage error
  (exit 2), checked before any request. The flow sends Python's
  `session_message`, requests a full login's scopes, and ends with
  Python's "You have successfully updated your CLI session." `--identity`,
  `--domain` and `--mfa` still work but are deprecated, and `--policy`
  given twice uses the last value, as in Python.
- **API errors print through Python's hooks in more cases** (#119). `-F
  json` prints the error document with the service's key order for every
  service; Transfer, GCS and Search documents with a `message` printed
  sorted. A token refresh that Globus Auth refuses is Python's
  `AuthAPIError`: `MissingLoginError: No Authentication provided.` when its
  message is `invalid_grant`, otherwise an `Auth API Error` block, instead
  of an `Error: ... network error during get_auth_header ...` line. A 429
  or 5xx that persists through the retries prints that response's API
  error block (e.g. `A Transfer API Error Occurred.`) instead of an
  `Error: ... retry attempts exhausted ...` line. `--map-http-status` maps
  both.

## [4.10.0-3] - 2026-12-06

Python globus-cli 3.45.0 command parity: all 168 commands. Go SDK v4.10.0-4.

### Added
- `gcs endpoint set-subscription-id ENDPOINT_ID {SUBSCRIPTION_ID|DEFAULT|null}`
  (#79): set an endpoint's subscription, let GCS assign your only one with
  `DEFAULT`, or clear it with `null` (both case-insensitive). Text output is
  the service's message; `-F json` prints the response document.

- `group get-subscription-info SUBSCRIPTION_ID` (#57): the subscription's
  group ID, BAA and High Assurance flags. `-F json` prints the document
  Groups returns.
- `group get-by-subscription SUBSCRIPTION_ID` (#57): shows the group that
  provides a subscription with Python's `group show` fields (subscription,
  session enforcement, signup fields, your roles, terms and conditions). If
  you can't see the group, it shows the subscription record instead.
  `-F json` prints the subscription document without looking up the group,
  as in Python.

- **`globus api` takes Python globus-cli 3.45.0's request options** (#91):
  `-H/--header`, `--body-file` (`-` reads stdin), `--content-type
  json|form|text|none|auto` (the default, `auto`, detects JSON and form
  bodies), `--allow-errors`, `-L/--allow-redirects` (or `--location`),
  `--no-retry` and `-Q/--query-param` (`--query` still works).
  `--scope-string` is accepted but, as in Python without a client-credentials
  login (which the Go CLI does not have), always rejected. Python has no
  `-i/--include-response-headers`; `-v` prints the headers instead.

### Changed
- **`globus api` requests and output follow Python** (#91). `--body` is sent
  as given instead of being re-encoded, so it no longer has to be JSON. Text
  output is the raw response body; `-F json` pretty-prints it (`null` when it
  is not JSON), and `-v` first prints the HTTP status line and the response
  headers. Redirects are no longer followed unless `-L` is given, and `HEAD`
  prints an empty line. Auth, Groups and Search paths that already start with
  their API version (`/v2/...`, `/v1/...`, as Python CLI paths do) are no
  longer prefixed twice.
- **`whoami --linked-identities` works with the default native client**
  (#69). Like Python, it reads userinfo's `identity_set` instead of
  introspecting the token, so it no longer needs
  `GLOBUS_CLIENT_ID`/`GLOBUS_CLIENT_SECRET`. The Auth login now also
  requests `view_identity_set`, which Auth needs to return `identity_set`.
  **Log in again** to get it: `globus login` now notices a stored login that
  lacks one of its scopes and runs again (`globus device` needs `--force`).
  Until then, `whoami --linked-identities` prints Python's message asking you
  to log in again.
- **`whoami` output matches Python** (#69): the preferred username alone; with
  `-v` a Username/Name/ID/Email record (with `--linked-identities`, a table);
  with `-F json` the userinfo document (with `--linked-identities`, the
  identity set). The "Using profile" and token-expiry lines are gone.
- `logout` and `tokens revoke` revoke tokens with the SDK's Auth client
  (`auth.NewNativeAppClient`, or Basic auth for a confidential client)
  instead of a hand-built request (#91). The requests are unchanged: one
  attempt per token, `client_id` in the body for a native client.
- SDK pinned to **globus-go-sdk v4.10.0-4** (#91), which fixes globus-go-sdk
  #86–#92. GCS booleans the service leaves out now print `None` (or are
  hidden, as in Python, on `collection show`) instead of `False`.
  `group set-policies -F json` prints the policies Groups returns, and
  `group set-subscription-admin-verified -F json` prints the document Groups
  echoes back.
- **GCS records show all of Python's fields** (#91). `gcs endpoint show` and
  `update` add Allow UDT, Contact Info, Department, Earliest Last Access,
  GridFTP Control Channel Port, Info Link, and `Preferred: N, Max: M` for a
  custom network use; Allow UDT and Public print `False` when unset, as in
  Python. `collection show` and `create` add Disable Anonymous Writes,
  Multi-factor Authentication, User Message and User Message Link, plus
  Sharing Allowed/Denied Users with `--include-private-policies`.
- **GCS deletes, updates and creates print what the service returns** (#91)
  instead of text the CLI made up: the code for `collection delete`,
  `collection role delete` and `collection update`, and the message for
  `gcs endpoint role delete` and `user-credential create`/`delete`. With
  `-F json`, deletes print the response document, and creates and updates
  the object GCS returned, as sent.
- `user-credential create from-json` sends the document as given instead of
  refusing fields the SDK does not model (#91).
- GCS commands read the entity type from Transfer's `entity_type`, so a
  wrong-type error names a GCP or GCSv4 endpoint as Python does, and take
  connector names from the SDK's connector table (#91).
- **The command reference is generated from the CLI** (#89). `make docs`
  (`tools/gendocs`) writes `docs/reference/` from the command tree, and a
  test fails when those pages are stale. The reference gains GCS/GCP, Project
  and CLI pages and drops its outdated nested command paths. It also had the
  default format and the exit codes wrong.
- `group show` text output gains Python's `Session Enforcement` and
  `Terms and Conditions` fields (#57).
- **`group join` and `group leave` no longer require `--identity`** (#86).
  As in Python, `join` defaults to your own identity (the userinfo `sub`),
  and `leave` leaves with every identity that has an active membership in the
  group, failing with `You have no memberships in GROUP_ID` if none does.
  `--identity` still picks one identity.

### Fixed
- `flows create`, `flows update`, `flows start` and `flows run update` help
  examples showed `\\` instead of `\` at line continuations.
- `gcs endpoint update --subscription-id null` and
  `--gridftp-control-channel-port null` clear the setting (sent as JSON null)
  instead of being refused (#91). `--keywords ""` sends `[]`, and `""` for
  the text options is sent instead of dropped.
- `collection update` and `create`: `""` for `--description`, `--info-link`,
  `--contact-info`, `--contact-email`, `--organization`, `--department`,
  `--default-directory`, `--user-message` and `--user-message-link` sends
  null, as in Python, and `--keywords ""`, `--sharing-user-allow ""` and
  `--sharing-user-deny ""` send `[]` (#91). They were sent as `""` or
  dropped.

## [4.10.0-2] - 2026-12-05

Python globus-cli 3.45.0 parity: 165 of its 168 commands; the other 3 are
blocked on the Go SDK (#57, #79).

### Added
- **Folded table output** (Python CLI 3.42/3.43, #54). In text format on an
  interactive terminal, a table wider than the terminal folds each row into
  halves, thirds, or a single column inside a box-drawn grid.
  `GLOBUS_CLI_FOLD_TABLES=0` turns folding off; `=1` forces it (output that
  isn't a terminal then counts as 80 columns). Headers are bold on a terminal.
  Tables that don't fold, and JSON/unix/CSV output, are unchanged.
- `group set-subscription-admin-verified GROUP_ID SUBSCRIPTION_ID|null` (#57):
  mark a group as verified by a subscription, or clear it with `null`.
- `group set-policies GROUP_ID`, the Python path for `group policies set`
  (#57). Both now accept `--no-high-assurance` and `--no-join-requests`, and
  check `--visibility`, `--members-visibility` and `--signup-fields` against
  Python's allowed values.
- `gcp update mapped COLLECTION_ID` and `gcp update guest COLLECTION_ID`
  with Python's options, and `gcp set-subscription-admin-verified ENDPOINT_ID
  STATUS` (#57).
- `task generate-submission-id` (#58). Text output is the bare UUID, so
  `sub_id="$(globus task generate-submission-id)"` works.
- `search delete-by-query INDEX_ID` with `-q`, `--query-document` and
  `--advanced` (#58).
- `cli-profile-list` (#58): lists the profiles with stored login tokens and
  marks the current one with `->`.
- `update` (#58): compares the running version with the newest GitHub
  release (pre-releases included) and prints how to upgrade (`brew`/`scoop`
  if installed that way, otherwise the release page). It never downloads or
  replaces the binary.
- `api gcs ENDPOINT_ID METHOD PATH` (#58): resolves the endpoint's GCS Manager
  URL via Transfer and uses the endpoint's manage_collections consent.
- **`gcs collection` / `collection` trees with the Python CLI's shape**
  (Python CLI 3.45.0, #55): `list`, `show`, `create guest`, `create mapped`,
  `update`, `delete` and `role list/show/delete`. Commands take COLLECTION_ID
  and find the owning endpoint and GCS Manager through Transfer. An ID of the
  wrong type is rejected with Python's message. The older two-ID forms
  (`show|update|delete|cat ENDPOINT_ID COLLECTION_ID`, `collection create
  ENDPOINT_ID --type ...`) still work. `create mapped` picks the endpoint's
  only storage gateway. `create guest` picks your only user credential (or
  `--local-username`) and asks for `data_access` consent on
  non-high-assurance mapped collections. `list` follows pagination up to
  `--limit` (default 25).
- **`gcs endpoint show/update` and `gcs endpoint role
  list/show/create/delete`** (#55). `role create ENDPOINT_ID ROLE PRINCIPAL
  [--principal-type identity|group]` turns usernames into identity URNs.
  `update` takes all of Python's options, including
  `--subscription-id UUID|DEFAULT`.
- **`endpoint storage-gateway list`** (#55), the same tree as
  `gcs storage-gateway`.
- **`gcs user-credential` / `endpoint user-credential`** (#56): `list
  [--storage-gateway ID]`, `show`, `delete`, `create posix`, `create s3` and
  `create from-json` (inline JSON, a file path, `file:PATH` or `-`).
  GLOBUS_IDENTITY can be a username.
- `group invite accept GROUP_ID` and `group invite decline GROUP_ID` (#57).
  Without `--identity`, they answer every pending invitation your identities
  have for the group. Output is `Accepted invitation as ID (username)`.

### Fixed
- **`globus logout` works again (#67).** With any stored token it failed with
  `failed to create auth client: ... explicit scopes are required`, revoked
  nothing and left the tokens on disk. Logout now revokes each access and
  refresh token itself: the default native client sends `client_id` in the
  form body, and Basic auth is used only for a confidential client. That is
  the credential bug Python globus-cli 3.45.0 fixed. It also covers tokens in
  every namespace (login, `manage_projects`, collection consents), not just
  the login tokens.
- `logout` gains Python's `--yes` (skip the confirmation prompt, which is
  shown only on an interactive terminal) and `--ignore-errors`. If Globus
  Auth can't be reached, logout is cancelled and the tokens are kept, unless
  `--ignore-errors` is passed.
- `tokens revoke` uses the same corrected revocation.
- `session show`, `tokens introspect` and `whoami --linked-identities` no
  longer fail with an SDK validation error. With the default native client
  they now explain that introspection needs a confidential client
  (`GLOBUS_CLIENT_ID`/`GLOBUS_CLIENT_SECRET`, #69).
- **Text and CSV output no longer panic on map-shaped responses (#76).**
  Commands that render a raw service document, such as `task pause-info`,
  crashed in `--format text` and `csv`, and `unix` rejected them. A map with
  no column list now prints as sorted `key: value` lines (`key<TAB>value` for
  `unix`, one header row plus one data row for `csv`). A list of maps gets
  the sorted union of its keys as columns. Map keys match column headers
  case-insensitively, ignoring `_`, `-` and spaces. Nested maps print in key
  order, whole JSON numbers print without `.00`, and nil pointers print empty.
- **`group member` actions, `group join` and `group leave` no longer report
  success when Groups rejected them (#74).** Groups returns HTTP 200 with an
  `errors` map for a failed action. These commands now exit 1 with the
  service's error detail (or Python's fallback message, e.g. `Could not add
  user to group`). On success, text output is Python's record (`Group ID`,
  `Added User ID`, `Added User Username`, ...), and `--format json` prints
  the full response. The USER argument and `--identity` accept a username as
  well as an identity ID, and `member invite` gains `--provision-identity`.
- Errors print once (#82). A failing command used to print `Error: ...`
  twice on stderr with its full usage in between. Usage is now shown only
  for flag and argument errors, as in the Python CLI.

### Changed
- **`collection` output now matches the Python CLI** (#55):
  - `collection list` shows `ID/DisplayName/Owner/CollectionType/StorageGatewayID`.
    It follows pagination, and `-F json` prints `{"DATA": [...]}` rather than
    the first page's raw envelope.
  - `collection show` prints Python's aligned record.
  - `collection update` prints `code: success` and sends a version-matched
    `DATA_TYPE`.
  - `collection delete` prints `success`; with `-F json` it prints
    `{"code": "success"}`.
  - `gcs storage-gateway list` shows `ID/DisplayName/HighAssurance/AllowedDomains`.
- ENDPOINT_ID and COLLECTION_ID arguments must be UUIDs of the right GCSv5
  entity type (#55). Previously a collection ID given as an endpoint ID
  reached the GCS Manager under the wrong consent scope.
- `api timers` is now the command name and `api timer` its alias, matching
  the Python CLI. All `api` subcommands reject methods other than
  HEAD/GET/PUT/POST/PATCH/DELETE before sending, `HEAD` requests succeed, and
  text output prints the JSON response instead of failing on JSON objects
  (#58).
- **Flows login scope is now `.../flows/all`** (was `manage_flows`), matching
  Python globus-cli since 3.41.0 (#52). `manage_flows` doesn't cover flow runs
  or web inputs. Log in again (`globus logout && globus login`) to pick up the
  new scope.
- Toolchain go1.27.4 (#68).

## [4.10.0-1] - 2026-11-02

Catch-up with Go SDK v4.10.0-3 (Python globus-sdk 4.10.0) and Python
globus-cli 3.40–3.44. Version tracks Python globus-sdk 4.10.0; `-1` is this
project's release number.

### Added
- **`flows web-input list/show/respond`** (Python CLI 3.43.0, #47): list,
  inspect and answer the prompts a running flow raises. `list` takes
  `--filter-role`, `--filter-state`, `--filter-flow-id`, `--filter-run-id`,
  `--orderby FIELD:ASC|DESC` and `--limit`, and follows marker pagination.
- **`flows registered-api list/show`** (Python CLI 3.42.0, #48), with
  `--filter-role`, `--orderby` and `--limit`.
- **Domain** column/field in `endpoint search` and `endpoint show` (Python CLI
  3.42.0, #51), derived from `tlsftp_server` / `gcs_manager_url` as Python
  does.
- **`streams` command group** (Python CLI 3.41/3.42, #49):
  `streams tunnel create/list/show/update/stop/delete/events` and
  `streams access-point show` (plus a `list`), with the Python argument shapes.
  For example, `streams tunnel create INITIATOR_STREAM_AP_ID
  LISTENER_STREAM_AP_ID [--label] [--lifetime-minutes] [--restartable]`.
  `stop` is new: it stops a tunnel but keeps its data.
- **Type** and **Subscription ID** columns in `group list` (Python CLI 3.42.0, #51).
- `api timers` alias for `api timer` (the Python CLI's name, #58).

### Fixed
- **`api transfer` paths now resolve like the Python CLI (#50).** PATH is
  relative to `/v0.10`, so `globus api transfer GET /endpoint_search` works.
  Paths starting with `/v2/` (Streams) and paths that already start with
  `/v0.10` are sent unchanged. Previously every unversioned path 404'd.
- **`ls` on non-empty directories and `tunnel events`** decode real
  responses again, via SDK v4.10.0-2 (SDK #65, #66).
- **Tunnel and stream access point output is no longer blank.** `tunnel
  show/list` and `stream-access-point show` printed empty fields because the
  SDK dropped most of the JSON:API document. SDK v4.10.0-3 decodes them
  (SDK #82), and the output now uses Python's fields: label, state, status,
  and the listener/initiator access points, IPs and ports.

### Changed
- **Go 1.26+ required. Releases are built with Go 1.27** (#61). CI tests 1.26
  and 1.27, the supported releases; it previously tested 1.22/1.23 and built
  releases with Go 1.22. The Docker image builds with `golang:1.27-alpine`.
- **Dependencies updated** (#62): cobra 1.10, viper 1.21, fatih/color 1.19,
  golang.org/x/{sys,term,text} current. govulncheck is clean (it previously
  flagged GO-2026-5970, GO-2026-6629 and GO-2026-5024 in x/text and x/sys).
- SDK pinned to **v4.10.0-3** (#46; v4.10.0-3 adds SDK #82 and #84).
- The top-level `tunnel` and `stream-access-point` groups are deprecated in
  favour of `streams tunnel` / `streams access-point`. They keep working
  (with their flag-based `create`) and print a deprecation notice.
- README and `docs/PYTHON_CLI_PARITY.md` now compare against Python
  globus-cli 3.44.0 and list the remaining gaps as issues (#53).

## [4.8.1-8] - 2026-07-23

### Fixed
- **`project` auth-policy retry now actually fires (SDK #63).** The
  `session_required_policies` handling added in 4.8.1-7 was correct but inert at
  runtime: the SDK's `APIError.Details` was always nil (it re-read an
  already-drained response body), so the CLI never saw the 403's
  `authorization_parameters` and never re-authenticated. Pinning SDK **v4.8.1-8**
  populates `Details` from the response body, so administering a
  policy-protected project (e.g. `project client create` — epic #42) now
  triggers the policy-scoped re-consent and succeeds.

## [4.8.1-7] - 2026-07-23

Clears the last two out-of-box blockers in the public-client registration path
(epic #42): full `login` and administering policy-protected projects.

### Fixed
- **`login` no longer fails with `UNKNOWN_SCOPE_ERROR` out of the box (#40).**
  The default login set no longer requests the Timers scope, whose
  client-specific `.../timers.api` value a generic native/public client (the
  CLI's default client included) can't request — which previously made Globus
  reject the entire login. Timers is now opt-in: `login --scopes timers` (the
  `--scopes` flag, previously a no-op, now selects services by name:
  `auth,transfer,groups,search,flows,compute,timers`).
- **`project` commands satisfy `session_required_policies` (#41).** Project
  operations against a project protected by an authentication policy previously
  failed with an unhandled 403. The CLI now detects the 403's
  `authorization_parameters.session_required_policies`, re-drives the
  `manage_projects` consent (in its isolated token namespace) with those
  policies as `session_required_policies`, and retries the operation once —
  mirroring the Python globus-cli. Applies to `project create/update/delete`,
  `project client create/update/delete`, `project admin add/remove`, and
  `project credential create/delete`. Unblocks registering a client in a
  policy-protected project (epic #42).

### Internal
- Added unit coverage for the `project admin` ID flattening (`collectAdminIDs`)
  introduced in 4.8.1-6.

## [4.8.1-6] - 2026-07-23

### Fixed
- **`project list`/`show` now decode projects with an expanded `admins` object
  (SDK #61).** The SDK typed `admins.identities`/`admins.groups` as `[]string`,
  but the Globus Auth Projects API returns them as arrays of objects, so any
  project carrying `admins` failed to decode right after auth — blocking the
  whole `project` command tree (including `project client create`). Fixed by
  pinning SDK **v4.8.1-7** (adds `ProjectAdminIdentity`/`ProjectAdminGroup`) and
  reading admin identity/group IDs from the object fields in `project admin`.

## [4.8.1-5] - 2026-07-23

Makes the `project`/`collection`/`session` consent flows work out of the box.
Builds on the v4 SDK (v4.8.1-6). Version tracks upstream Python globus-sdk
4.8.1; `-5` is this project's patch release.

### Fixed
- **Auth consent now works with the shipped default client (#30, #32).** The
  login flow now uses PKCE (via SDK v4.8.1-6), and the default client is
  globus-go-cli's own registered native/public client
  (`ccc07ea1-…`, registered for the `.../v2/web/auth-code` redirect). The
  previous default could not complete the `manage_projects` consent, so
  `project`/`collection`/`session` commands failed at the browser step out of
  the box; they now succeed without a `GLOBUS_CLIENT_ID` override.
- Clearer error when a consent-escalation login fails (points at the client /
  `GLOBUS_CLIENT_ID` fix).

### Added
- `PRIVACY.md` — privacy policy (the CLI runs locally, talks only to Globus
  services, stores tokens under `~/.globus-cli/`, sends no telemetry).

### CI
- `workflow_dispatch` added to the build/tests/security workflows so PR checks
  can be re-run manually when GitHub Actions scheduling lags.

## [4.8.1-4] - 2026-07-23

Adds Globus Connect Personal (GCP) support, completing coverage of the Python
Globus CLI command surface. Builds on the v4 SDK (v4.8.1-5). Version tracks
upstream Python globus-sdk 4.8.1; `-4` is this project's patch release.

### Added — Globus Connect Personal (`gcp`) + `endpoint local-id`
Matching the Python CLI, `gcp` commands manage GCP endpoints/collections through
the Globus service API — they do not install, start, or stop a local GCP agent.
- `gcp create mapped DISPLAY_NAME` — registers a GCP endpoint (via
  `transfer.CreateEndpoint`) and prints the `globus_connect_setup_key` used to
  configure an installed agent.
- `gcp create guest DISPLAY_NAME HOST_ENDPOINT_ID:PATH` — creates a guest
  collection on a GCP host.
- `gcp set-subscription-id ENDPOINT_ID SUBSCRIPTION_ID`.
- Both `create` subcommands carry the shared endpoint/collection metadata flags
  (description, organization, contact-*, keywords, verify, force-encryption,
  user-message, default-directory; `mapped` adds public/private/subscription-id).
- `endpoint local-id` — prints the local Globus Connect Personal endpoint ID by
  reading `~/.globusonline/lta/client-id.txt` (no network).

### Notes
- Requires v4 SDK v4.8.1-5 (`transfer.CreateEndpoint`).

## [4.8.1-3] - 2026-07-23

Flag parity with the Python Globus CLI across the command tree. Builds on the v4
SDK (v4.8.1-4). Version tracks upstream Python globus-sdk 4.8.1; `-3` is this
project's patch release.

### Added — per-command flags matching the Python `globus` CLI
Audited every command's flags against the reference Python CLI and added the
missing ones wherever the v4 SDK backs the underlying request field. Highlights:
- **transfer file ops**: `ls` `--filter`/`--orderby`/`--local-user`; `transfer`
  `--encrypt-data`, `--notify`, `--skip-source-errors`, `--fail-on-quota-errors`,
  `--delete-destination-extra`, `--external-checksum`, `--checksum-algorithm`,
  `--source-local-user`/`--dest-local-user`; `rm`/`delete` `--label`,
  `--deadline`, `--notify`, `--ignore-missing`, `--enable-globs`, `--local-user`;
  `mkdir`/`rename`/`stat` `--local-user`; `task list` `--filter-status`/
  `--orderby`; `task wait` `--polling-interval`/`-H,--heartbeat`.
- **endpoint / collection / gcs**: endpoint search filters; the full
  `endpoint update` field set; role/permission `--identity`/`--group`/
  `--all-authenticated`/`--anonymous`/notify/expiration; the full
  `CollectionDocument` field set on `collection create`/`update`.
- **groups/search/flows/timer/auth**: group `--parent-id`/`--request`/policy
  fields; `search query --query-document`; flows administrators/starters/viewers/
  run-managers/monitors + subtitle/subscription/auth-policy/owner; timer
  `--stop-after-runs`/`--label`; `get-identities --provision`;
  `whoami --linked-identities`; `session update --scope`.

### Notes
- Flags the v4 SDK cannot express are intentionally **not** added as no-ops; the
  SDK-blocked flags are listed in `docs/PYTHON_CLI_PARITY.md`.

## [4.8.1-2] - 2026-07-22

Adds Globus Auth project/console management and the first GCS data-plane
command. Builds on the v4 SDK (v4.8.1-4). Version tracks upstream Python
globus-sdk 4.8.1; `-2` is this project's patch release.

### Added — project / client / credential management (Go-only extension)
Ports the standalone `globus-project-manager` tool into the CLI. The Python
`globus-cli` has no project-management commands (it is web-console only).
- `project list/show/create/update/delete` and `project admin list/add/remove`
  (admin add resolves a username to an identity).
- `project client list/show/create/update/delete` plus `update-redirect-uris`
  and `update-metadata` — manage a project's registered clients (service
  accounts / app registrations).
- `project credential list/create/delete` plus rotation: `rotate`, `list-age`,
  `process-deletions`. Rotation creates a replacement credential with a
  transition window; state (linked credentials + scheduled-deletion dates) is
  tracked in a per-profile local file `~/.globus-cli/credential-state-<profile>.json`.
- These require the `manage_projects` scope (not in the default login scope
  set); the CLI escalates a one-time consent stored under a dedicated token
  namespace so it never collides with the login token.

### Added — GCS data-plane file read
- `collection cat ENDPOINT_ID COLLECTION_ID PATH` reads a file over an
  HTTPS-enabled collection's data plane, using the collection's `https` scope (a
  separate per-collection data-access consent, escalated on first use).

## [4.8.1-1] - 2026-07-21

Drop-in replacement release: the CLI now matches the Python Globus CLI's command
surface and behavior, built entirely on the v4 Go SDK (v4.8.1-4). Version tracks
the upstream Python globus-sdk the CLI builds against (4.8.1); `-1` is this
project's patch release.

### Changed — flat command structure (breaking)
- Auth and transfer commands are now **top-level**, matching the Python CLI:
  `globus login/logout/whoami/get-identities`, `globus ls/mkdir/rm/rename/stat/
  delete/transfer`, `globus task ...`, `globus endpoint ...`. Nested invocations
  (`globus auth login`, `globus transfer ls`) no longer exist.
- `-F/--format unix|json|text`, `--jmespath/--jq`, `--map-http-status`,
  `--quiet`, and `GLOBUS_PROFILE` now match the Python CLI's global flags.
- `-F json` on list commands emits the enveloped `{"DATA_TYPE":...,"DATA":[...]}`
  document, matching the Python CLI.

### Added — v4 SDK migration + GlobusApp auth
- All services build on the v4 SDK with per-resource-server GlobusApp tokens.
  `login` uses the OAuth2 authorization-code flow; the legacy single-token
  bridge was removed. `device` runs a real device-code flow.
- **auth**: `session show/update/consent`, real `get-identities`.
- **transfer**: `rename`, `stat`, `delete`, `task event-list/pause-info/update`;
  `endpoint update/delete/role/permission`, `set-subscription-id`,
  `my-shared-endpoint-list`; `bookmark` group; `endpoint-manager` admin group;
  real `tunnel`/`stream-access-point` (Streams) commands.
- **groups**: real `join/leave/invite`, `member accept/decline/approve/reject`,
  `policies show/set`.
- **GCS**: `collection list/show/create/update/delete` and `gcs info` +
  `storage-gateway`/`role` subcommands, with dynamic per-endpoint consent
  escalation.
- **api**: raw passthrough (`globus api <service> METHOD PATH`).
- **meta**: `list-commands`, `version`.
- **search**: `index role list/create/delete`, `task list`. **flows**: `validate`,
  `run delete`, `run resume` (previously placeholders).

### Notes
- Out of scope: GCP (Globus Connect Personal) — a local agent with no SDK API.
- `docs/PYTHON_CLI_PARITY.md` tracks command coverage vs Python globus-cli 3.42.0.

## [4.5.0-1] - 2026-04-03

### Added
- **Transfer: Globus Streams Tunnels** (`globus transfer tunnel`) — new subcommand group tracking Python SDK v4.3.0/v4.4.0:
  - `tunnel create` — create a new streaming tunnel (`--name`, `--source-endpoint`, `--source-path`, `--expires-in`)
  - `tunnel list` — list tunnels owned by the current user
  - `tunnel show TUNNEL_ID` — show tunnel details
  - `tunnel update TUNNEL_ID` — update tunnel display name
  - `tunnel delete TUNNEL_ID` — permanently delete a tunnel
  - `tunnel events TUNNEL_ID` — list events for a tunnel (Python SDK v4.4.0)
- **Transfer: Globus Streams Access Points** (`globus transfer stream-access-point`) — new subcommand group:
  - `stream-access-point show ACCESS_POINT_ID` — show stream access point details and URL
- **Search: Index Reopen** (`globus search index reopen INDEX_ID`) — reopen a previously deleted index (Python SDK v4.0.0)
- **Flows: Authentication Policy** — `globus flows create` and `globus flows update` now accept:
  - `--high-assurance` — require high-assurance authentication for flow runs
  - `--required-mfa` — require multi-factor authentication for flow runs
  - `--session-policies` — specify named session policies (Python SDK v4.1.0)

### Changed
- CLI version bumped to `4.5.0-1`, aligned with Go SDK tracking of Python SDK v4.5.0
- Copyright year updated to 2025-2026 across all source files
- `go.work` updated to reference local SDK for workspace-mode development

### Technical
- SDK dependency: `github.com/scttfrdmn/globus-go-sdk/v3` — local workspace at Python SDK v4.5.0 parity
- New files: `cmd/transfer/tunnel.go`, `cmd/transfer/stream_access_point.go`, `cmd/search/index_reopen.go`

## [3.39.0-1] - 2025-10-25

### Added - Major Feature Release
- **Complete Groups Service** (12 commands, 80% coverage)
  - Group management: create, list, show, update, delete
  - Membership management: add/remove members, list members
  - Policy management: view and update group policies
  - Role management commands as placeholders (pending SDK support)
- **Complete Timers Service** (8 commands, 100% coverage)
  - Timer job management: create, list, show, update, delete
  - Support for one-time, recurring, and cron-based schedules
  - Pause and resume timer functionality
- **Complete Search Service** (18 commands, 100% coverage)
  - Index management: create, list, show, update, delete indices
  - Document operations: query and ingest documents
  - Subject management: show and delete subjects
  - Task monitoring: show task status
  - Index role management placeholders (pending SDK support)
- **Complete Flows Service** (15 commands, 100% coverage)
  - Flow management: create, list, show, update, delete flows
  - Flow execution: start flows with input and monitoring
  - Run management: list, show, cancel, update runs
  - Run log viewing and flow definition inspection
  - Validation and resume commands as placeholders (pending SDK support)
- **Complete Compute Service** (14 commands, 100% coverage) **NEW - Not in Python CLI!**
  - Endpoint management: list and view compute endpoints
  - Function management: register, list, show, update, delete functions
  - Task execution: run functions, monitor status, cancel tasks
  - List task history
- Enhanced shell completion with all new services
- Comprehensive help documentation for all commands

### Changed
- Updated service coverage from 29% (2/7) to 100% (7/7)
- Total commands increased from ~30 to ~79 commands
- **Now exceeds Python Globus CLI feature parity with exclusive Compute support**

### Technical Improvements
- All services follow consistent command structure and patterns
- Unified error handling and authentication flows
- Support for text, JSON, and CSV output formats across all services
- Comprehensive SDK integration with Globus Go SDK v3.65.0-1

## [3.39.0-1] - 2025-10-25

### Changed
- Updated version alignment to match upstream Globus CLI v3.39.0
- Updated to Globus Go SDK v3.65.0-1 with latest improvements
- Maintained backward compatibility with existing functionality

### Added (SDK-level)
- FlowTimer helper methods for simplified timer creation
  - `CreateFlowTimerOnce()` for one-time flow executions
  - `CreateFlowTimerRecurring()` for ISO 8601 interval-based scheduling
  - `CreateFlowTimerCron()` for cron-based flow scheduling
- Groups status filtering support in `ListGroups()` method
- Enhanced SDK capabilities for future Groups and Timers command implementation

### Technical Improvements
- All unit tests continue to pass with new SDK version
- Integration tests compile successfully with SDK v3.65.0-1
- Enhanced compatibility with upstream project versioning
- SDK update enables future implementation of Groups and Timers commands

### Notes
- This release tracks upstream CLI v3.39.0 for versioning alignment
- Auth and Transfer commands remain fully implemented and tested
- Groups and Timers commands remain in planned stage for future releases
- SDK v3.65.0-1 provides all necessary capabilities for future service implementations

## [3.37.0-1] - 2025-09-18

### Changed
- Updated version alignment to match upstream Globus CLI v3.37.0
- Updated to Globus Go SDK v3.63.0-1 with latest improvements
- Maintained backward compatibility with existing functionality

### Technical Improvements
- All unit tests continue to pass with new SDK version
- Integration tests compile successfully with SDK v3.63.0-1
- Enhanced compatibility with upstream project versioning

## [3.36.0-1] - 2025-09-01

### Changed
- Updated version alignment to match upstream Globus CLI v3.36.0
- Changed version to v3.36.0-1 following established versioning pattern
- Updated SDK to v3.62.0-3 with improved integration testing support

### Fixed
- Resolved Integration Test compilation errors for SDK v3.62.0-3
- Fixed auth client initialization using separate WithClientID/WithClientSecret options
- Updated GetClientCredentialsToken to use individual string parameters
- Fixed transfer client initialization using proper authorizer pattern
- Updated ListDirectory and SubmitTransfer method signatures for SDK v3.62.0-3

### Technical Improvements
- Applied comprehensive code formatting with go fmt
- All unit tests pass with no regressions
- All integration tests compile successfully
- Enhanced GitHub Actions CI/CD pipeline compatibility

## [3.62.0-1] - 2025-08-09

### Changed
- Updated to Globus Go SDK v3.62.0-1
- Aligned with Python SDK v3.62.0 feature additions
- Maintained full backward compatibility with existing CLI functionality

### Added (SDK-level)
- Groups service subscription_id support
- SetSubscriptionAdminVerifiedID() method
- GetGroupSubscription() method  
- GroupSubscription type

### Fixed
- No code changes required - CLI benefits from enhanced Groups service features
- All tests pass with zero breaking changes
- Seamless upgrade from v3.61.0-1

## [3.61.0-1] - 2025-08-09

### Changed
- Updated to Globus Go SDK v3.61.0-1 
- Aligned with Python SDK v3.61.0 deprecation timeline
- Maintained full backward compatibility with existing CLI functionality

### Deprecated (SDK-level)
- Globus Connect Server v4 support deprecated in SDK
- ComputeClient alias deprecated in favor of compute.Client
- Legacy GCS v4 server methods deprecated

### Fixed
- No code changes required - CLI does not use deprecated APIs
- All tests pass with zero breaking changes
- Seamless upgrade from v3.60.0-1

## [3.60.0-1] - 2025-07-27

### Changed
- Updated to Globus Go SDK v3.60.0-1 with major version bump
- Migrated to v3 module path: github.com/scttfrdmn/globus-go-sdk/v3
- Aligned with Python SDK v3.60.0 versioning using hybrid format
- All SDK packages now marked as STABLE API

### Added
- Support for Globus Auth Requirements Error (GARE) for dependent consent handling
- Enhanced error handling matching Python SDK behavior
- Comprehensive stability indicators across all components
- Full Python SDK v3.x compatibility patterns

### Fixed
- Zero breaking changes - seamless migration from v0.9.17
- Maintained all existing CLI functionality and test coverage
- Preserved backward compatibility with all commands and options

## [0.9.17] - 2025-05-10

### Changed
- Updated to Globus Go SDK v0.9.17
- Successfully preserved compatibility with API stability changes
- Updated CLI version to match SDK version
- Significantly improved test coverage across all packages
- Enhanced cross-platform compatibility with explicit handling for Windows, macOS, and Linux

### Added
- Support for SDK stability indicators with clear component compatibility
- Improved error handling based on SDK v0.9.17 enhancements
- Comprehensive integration testing with real Globus credentials
- Proper mock implementations for all service clients
- Cross-platform test workflows in GitHub Actions
- Detailed documentation for integration testing setup
- Cross-platform compatibility guide for developers

### Fixed
- Maintained backwards compatibility with all SDK v0.9.15 functionality
- Fixed file path handling for cross-platform compatibility
- Improved test helpers for better test isolation
- Updated linting configuration to use staticcheck

## [0.9.15] - 2025-05-09

### Changed
- Updated to Globus Go SDK v0.9.15
- Successfully resolved SDK compatibility issues reported in GitHub issue #13
- Updated CLI version to match SDK version

### Fixed
- Fixed connection pool initialization issues with EnableDefaultConnectionPool function
- Maintained compatibility with all API changes from v0.9.10 to v0.9.15
- Ensured all tests pass with the updated SDK

## [0.9.10+1] - 2025-05-08

### Changed
- Maintained compatibility with Globus Go SDK v0.9.10
- Investigated compatibility issues with SDK v0.9.11, v0.9.12, and v0.9.13
- Created bug report for the SDK (Issue #13)

### Known Issues
- Unable to update to SDK v0.9.11-v0.9.14 due to persistent compilation errors
- Remaining on v0.9.10 until upstream SDK issues are properly resolved
- Despite v0.9.13 and v0.9.14 claiming to fix the issue, the problem persists
- Verified that v0.9.14 tag improperly points to the same commit as v0.9.11
- Reported detailed findings to upstream project for resolution

## [0.9.10] - 2025-05-07

### Changed
- Updated to Globus Go SDK v0.9.10
- Modified DeleteItem handling to use CreateDeleteTask instead of Delete
- Updated CLI version to match SDK version
- Refactored auth package for compatibility with SDK v0.9.10:
  - Updated refresh.go - Token refresh compatible with SDK v0.9.10
  - Updated tokens.go - Proper field references and client initialization
  - Updated whoami.go - Fixed Subject field reference (was Sub)
  - Updated logout.go - Updated for new client initialization pattern
  - Updated identities.go - Added temporary stub implementation
  - Updated device.go - Added placeholder implementation
- Refactored transfer package for compatibility with SDK v0.9.10:
  - Updated cp.go - Updated transfer client initialization and authorizer
  - Updated ls.go - Fixed field references from DATA to Data 
  - Updated endpoint.go - Simplified endpoint display formatting
  - Updated mkdir.go - Updated client initialization and authorizer
  - Updated rm.go - Replaced Delete with CreateDeleteTask
  - Updated task.go - Fixed time handling and field references

### Fixed
- Integration with SDK v0.9.10 which fixes connection pool initialization issues
- Improved compatibility with Globus API v0.10
- Fixed token introspection field references (Subject vs Sub)
- Fixed identity set handling in token introspection
- Fixed task time handling (RequestTime is now time.Time, CompletionTime is *time.Time)
- Fixed field name changes in transfer models (SourceEndpointDisplay vs SourceEndpointDisplayName)
- Updated CancelTask to correctly handle multiple return values
- Improved output formatting for tabular display

### Known Issues
- Device authentication flow implementation pending SDK support

## [0.9.1] - 2025-05-07

### Changed
- Maintained Globus Go SDK v0.9.1 due to compatibility issues with newer SDK versions
- Submitted bug reports for SDK v0.9.5 issues (github.com/scttfrdmn/globus-go-sdk/issues/9)
- Submitted bug reports for SDK v0.9.6 issues (github.com/scttfrdmn/globus-go-sdk/issues/10)
- Improved code reliability and stability

### Known Issues
- Unable to update to SDK v0.9.7 due to compilation errors
- Import cycle issues in SDK affecting all versions
- Multiple bug reports submitted (github.com/scttfrdmn/globus-go-sdk/issues/8, /issues/9, and /issues/10)
- Waiting for SDK fixes before proceeding with CLI update

## [0.1.0] - 2023-05-01

### Added
- Initial project setup
- Basic CLI framework with Cobra and Viper
- Documentation structure