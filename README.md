# Gitea Plus

A single Go binary that adds public contribution statistics to Gitea profiles:

- Contribution calendar (last 365 UTC days)
- Repository language breakdown
- Weekly additions and deletions

It runs periodically and writes static JSON, CSS, and JavaScript into Gitea's
own custom assets directory. Gitea serves those files natively. There is no
companion server, OAuth flow, database, or proxy configuration, and every
public user gets statistics automatically.

Requires Gitea served at the domain root (not under a sub-path).

## Build

Requires Go 1.27 or newer.

```sh
go test ./...
CGO_ENABLED=0 go build -trimpath -buildvcs=false -o gitea-plus ./cmd/gitea-plus
```

## Installation

All commands below run on the Gitea host and use `sudo`. The example uses
`/var/lib/gitea/custom`; check Gitea's **Site Administration → Configuration**
page or run `gitea help` to confirm the effective `CustomPath`.

### 1. Install the binary and configuration

```sh
sudo install -m 0755 -o root -g root gitea-plus /usr/local/bin/gitea-plus
sudo install -d -m 0755 /etc/gitea-plus
sudo install -m 0644 config.example.toml /etc/gitea-plus/config.toml
```

Edit the configuration with `sudoedit /etc/gitea-plus/config.toml`:

```toml
[gitea]
base_url = "http://127.0.0.1:3000"
custom_dir = "/var/lib/gitea/custom"
```

That is the only configuration. It contains no secrets.

### 2. Install the frontend and Gitea hook

```sh
sudo /usr/local/bin/gitea-plus install --config /etc/gitea-plus/config.toml
```

This creates `$CUSTOM/public/assets/gitea-plus/` (CSS, JavaScript, and a marker
file), and appends a managed block to `$CUSTOM/templates/custom/header.tmpl`.
Existing template content is preserved. If the file already has a different
Gitea Plus block, the command stops instead of overwriting it.

Give the service write access to the generated asset directory:

```sh
sudo chown -R gitea:gitea /var/lib/gitea/custom/public/assets/gitea-plus
```

If you use a different `custom_dir`, adjust the ownership command.

### 3. Install the systemd timer

Adjust `User=`, `Group=`, and `ReadWritePaths=` in `contrib/gitea-plus.service`
if Gitea runs as another user or uses a different `CustomPath`. Then:

```sh
sudo install -m 0644 contrib/gitea-plus.service /etc/systemd/system/gitea-plus.service
sudo install -m 0644 contrib/gitea-plus.timer /etc/systemd/system/gitea-plus.timer
sudo systemctl daemon-reload
sudo systemctl start gitea-plus.service
sudo systemctl enable --now gitea-plus.timer
```

The first run happens immediately, then every 30 minutes and two minutes after
boot. Generate once by hand with:

```sh
sudo -u gitea /usr/local/bin/gitea-plus generate --config /etc/gitea-plus/config.toml
```

### 4. Restart Gitea once

Gitea reads `header.tmpl` only at startup:

```sh
sudo systemctl restart gitea
```

Statistics assets themselves do not require a restart.

## Verify

```sh
sudo journalctl -u gitea-plus.service -n 50
curl -s http://127.0.0.1:3000/assets/gitea-plus/index.json
curl -s http://127.0.0.1:3000/assets/gitea-plus/u-1.json
```

Then open a public profile. The calendar, language breakdown, and weekly chart
appear below the native profile content. If generation fails, old statistics
are removed rather than served stale.

## Behaviour

- Only public users and their public, non-fork, non-mirror repositories on the
  default branch are read, using unauthenticated API requests.
- Attribution order: linked Gitea account, then public email, then login or
  public display name. This is informal and does not verify signatures.
- Each run deletes the previous index and generated files, regenerates them,
  and re-checks visibility before writing the index. If Gitea is unavailable,
  no index is published.
- Emails are used in memory only and are never written to generated files.
- Limits are not configurable; pagination continues until Gitea reports an
  empty page.

## Rollback

```sh
sudo systemctl disable --now gitea-plus.timer
sudo systemctl stop gitea-plus.service
sudo rm -f /etc/systemd/system/gitea-plus.service /etc/systemd/system/gitea-plus.timer
sudo systemctl daemon-reload
sudo rm -rf /var/lib/gitea/custom/public/assets/gitea-plus
sudo rm -rf /etc/gitea-plus
sudo rm -f /usr/local/bin/gitea-plus
```

Remove the `<!-- BEGIN GITEA PLUS MANAGED -->` … `<!-- END GITEA PLUS MANAGED -->`
block from `$CUSTOM/templates/custom/header.tmpl`, then restart Gitea.

## License

MIT. See `LICENSE`.
