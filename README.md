# Gitea Plus

Gitea Plus is an **experimental, unfinished** companion. Do not deploy it to
production yet. OAuth, settings, profile banners, account age, and public
statistics have initial implementations, but OAuth and frontend integration
have not been tested against the live instance. Invitation redemption and
several administration and integration features remain incomplete. See
`GITEA_PLUS_CODEX_PROMPT.md` for the functional requirements.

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
hooks are installed. `doctor --config ./config.toml` checks only the upstream
version endpoint; it does **not** certify compatibility. The reported Gitea
version has been verified, but OAuth, registration, and template contracts have
not been fully verified.

Statistics are collected anonymously, on demand, with a fixed scan budget.
Incomplete histories and missing commit facts are marked partial. Results are
not cached and are withheld if source visibility changes during collection.
Large instances or histories may hit the time and page limits.
