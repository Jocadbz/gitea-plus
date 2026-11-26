# Gitea Plus

Gitea Plus is an **early implementation foundation**, not yet a usable extension.
The selected profile, statistics, social, authentication, administration and
invitation features are not implemented. Do not deploy this version to production.
See `GITEA_PLUS_CODEX_PROMPT.md` for the full implementation specification.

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
`/-/plus/readyz`, a minimal anonymous public-profile identity endpoint, and
two placeholder embedded assets. Readiness checks the direct peer address:
a loopback reverse proxy must explicitly block public access to that route.
No template
hooks are installed. `doctor --config ./config.toml` checks only the upstream
version endpoint; it does **not** certify compatibility. The reported Gitea
version and actual API, registration, and template contracts are unverified.
