# Gitea Plus

A single Go binary that generates public contribution statistics for Gitea profiles:

- Contribution calendar (last 365 UTC days).
- Repository language breakdown.
- Weekly additions and deletions.

Gitea itself serves the generated JSON, CSS, and JavaScript from its native custom assets directory. There is no companion HTTP server, OAuth flow, SQLite database, or reverse-proxy route.

## Build

```sh
go test ./...
CGO_ENABLED=0 go build -trimpath -o gitea-plus ./cmd/gitea-plus
```

## Deployment Guide

### 1. Verify Gitea's CustomPath

On the Gitea host, confirm Gitea's effective `CustomPath` (for example `/var/lib/gitea/custom` on the Gitea Administration -> Configuration page). Back up any existing `$GITEA_CUSTOM/templates/custom/header.tmpl` before continuing.

### 2. Install the binary and configuration

As root on the Gitea host:

```sh
install -m 0755 -o root -g root gitea-plus /usr/local/bin/gitea-plus
install -d -m 0750 -o root -g root /etc/gitea-plus
install -m 0600 -o root -g root config.example.toml /etc/gitea-plus/config.toml
```

Edit `/etc/gitea-plus/config.toml` and verify `base_url` and `custom_dir`. Add optional `[[attribution]]` entries if needed. Keep `/etc/gitea-plus/config.toml` private if it contains private email addresses.

### 3. Install frontend assets and template hook

```sh
/usr/local/bin/gitea-plus install --config /etc/gitea-plus/config.toml
```

This writes:

- `$GITEA_CUSTOM/public/assets/gitea-plus/extension.css`
- `$GITEA_CUSTOM/public/assets/gitea-plus/extension.js`
- A managed block in `$GITEA_CUSTOM/templates/custom/header.tmpl`

Ensure the `gitea-plus` service user can write to `$GITEA_CUSTOM/public/assets/gitea-plus` and that Gitea can read the files (for example, by running the generator under the `gitea` service user or a dedicated `gitea-plus` user with `UMask=0022` and directory ownership granted to that user).

Restart Gitea once so it loads the updated `header.tmpl`.

### 4. Run once and enable the systemd timer

Adjust `User=`, `Group=`, `UMask=0022`, and `ReadWritePaths=` in `contrib/gitea-plus.service` to match your host's Gitea user and `CustomPath`, then install the units:

```sh
install -m 0644 contrib/gitea-plus.service /etc/systemd/system/gitea-plus.service
install -m 0644 contrib/gitea-plus.timer /etc/systemd/system/gitea-plus.timer
systemctl daemon-reload
systemctl start gitea-plus.service
systemctl enable --now gitea-plus.timer
```

### 5. Rollback

1. Disable the timer: `systemctl disable --now gitea-plus.timer`.
2. Remove the `<!-- BEGIN GITEA PLUS MANAGED --> ... <!-- END GITEA PLUS MANAGED -->` block from `$GITEA_CUSTOM/templates/custom/header.tmpl` and restart Gitea.
3. Remove `$GITEA_CUSTOM/public/assets/gitea-plus`, `/etc/systemd/system/gitea-plus.service`, `/etc/systemd/system/gitea-plus.timer`, `/etc/gitea-plus`, and `/usr/local/bin/gitea-plus`.
