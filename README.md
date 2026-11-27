# Gitea Plus

A small Go companion that adds public contribution statistics to Gitea
profiles: a contribution calendar, repository languages, and weekly additions
and deletions. Gitea remains untouched; the companion uses its public API,
SQLite, and embedded JavaScript and CSS.

This is under development and has not been deployed. OAuth and native template
integration have not been tested on the target server.

## Attribution

For each commit, use Gitea's resolved author account first. If unresolved,
match a known author email; if still unresolved, match the Git author name
against the username or a configured alias. Otherwise leave it unattributed.
Never override a commit linked to another account. These are informal statistics,
not proof of authorship or signature verification.

An owner can connect using Gitea OAuth to configure one author email and one
alias. Verified Gitea emails are imported on login; public Gitea email can
also be used. Private and configured emails are stored only as keyed hashes,
never returned by the statistics API. Rotating the session key invalidates
those hashes, so owners must reconnect and re-enter custom emails.

Only public personal profiles and their public owned repositories are read.
Forks, pull mirrors, and `.profile` are excluded. The first visit queues a
background scan; recently viewed profiles are refreshed periodically. Unchanged
repositories reuse an in-memory history cache keyed by their default-branch
HEAD. The cache is rebuilt on restart and stores keyed email hashes rather than
email addresses. Data is rechecked for public visibility before it is
returned. Results can be partial when an API request fails or a scan limit is
reached. Configure limits in `config.example.toml`.

## Development

```sh
go test ./...
go test -race ./...
CGO_ENABLED=0 go build -o gitea-plus ./cmd/gitea-plus
```

Copy `config.example.toml` to a local configuration file and set a writable,
private SQLite path. `./gitea-plus serve --config config.toml` listens only on
loopback. OAuth is optional; without it, matching uses linked accounts,
publicly visible email, and username only.

`./install.sh --plan` is read-only. The installer does not configure or start
Gitea Plus or change Gitea. Before using `--apply`, review the installer,
configure a reverse-proxy route for `/-/plus/`, block public access to
`/-/plus/readyz`, and verify the template hook in `contrib/header.tmpl`.
Do not deploy without an operator's explicit approval.

`gitea-plus backup --config CONFIG --output NEW_FILE` creates a consistent
SQLite backup. Protect database and key backups. The migration history still
creates or retains some unused tables from earlier development versions for
compatibility; the application does not use or delete their data.
