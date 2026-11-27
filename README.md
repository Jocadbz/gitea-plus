# Gitea Plus

Gitea Plus is an **experimental, unfinished** companion. Do not deploy it to
production yet. OAuth, settings, profile banners, account age, and public
statistics have initial implementations, but OAuth and frontend integration
have not been tested against the live instance. Invitation redemption is
disabled by default and has only been tested against mocks; several
administration and integration features remain incomplete. See
`GITEA_PLUS_CODEX_PROMPT.md` for the functional requirements.
See `docs/operations.md` for the experimental setup and recovery checklist.
See `docs/api.md` for the routes currently implemented.

## Local development

Requires Go and access to the pinned Go modules. Create a local config based on
`config.example.toml`, changing the database to a path in a private writable
directory. Then:

```sh
go test ./...
CGO_ENABLED=0 go build -o gitea-plus ./cmd/gitea-plus
./gitea-plus migrate --config ./config.toml
./gitea-plus serve --config ./config.toml
```

The current server exposes liveness at `/-/plus/healthz`, readiness at
`/-/plus/readyz`, public profile and statistics endpoints, and embedded
frontend assets. Readiness checks the direct peer address:
a loopback reverse proxy must explicitly block public access to that route.
No template
hooks are installed. `doctor --config ./config.toml` checks the upstream
version and selected API routes; it does **not** certify compatibility. The reported Gitea
version has been verified, but OAuth, registration, and template contracts have
not been fully verified.

Plus rechecks Gitea identity for authenticated requests. OAuth access tokens
are encrypted in SQLite and are not refreshed automatically; when one
expires or is revoked, the user must connect again. Plus logout is separate
from Gitea logout.

Statistics are collected anonymously, on demand, with a configurable scan budget.
Incomplete histories and missing commit facts are marked partial. Results are
not cached and are withheld if source visibility changes during collection.
Large instances or histories may hit the time and page limits.
The defaults scan at most 10 repositories and three pages per repository in
25 seconds. Raising the limits increases load and may require a longer proxy
timeout; incomplete scans remain explicitly marked partial.
Badges are currently shown with statistics and are therefore suppressed when
statistics are disabled, even if the separate badge setting is enabled.

Invitations require explicit configuration and a separate administrator token.
Before enabling them, an operator must verify that native self-registration
and external auto-provisioning are disabled and that Gitea's administrator
creation API is compatible with the instance's activation, email, and password
policies. A supplied email is not proof of mailbox ownership. Gitea Plus never
enables native registration. A provisioning failure leaves an invitation
uncertain; inspect Gitea before resolving or revoking it in the admin page.
See `SECURITY.md`; do not enable this against production until the complete
flow has been verified in an isolated instance.
